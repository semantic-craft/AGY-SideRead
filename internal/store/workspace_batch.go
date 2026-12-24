package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"time"
	"unicode"
)

type WorkspaceChange struct {
	ID     string       `json:"id"`
	Before *ReadingCard `json:"before,omitempty"`
	After  *ReadingCard `json:"after,omitempty"`
}

type WorkspaceBatchInput struct {
	DocID   string            `json:"docId"`
	Changes []WorkspaceChange `json:"changes"`
	// Omission leaves groups untouched. An explicit [] means an empty group list.
	BeforeGroups []CardGroup `json:"beforeGroups,omitzero"`
	AfterGroups  []CardGroup `json:"afterGroups,omitzero"`
}

type WorkspaceBatchOutput struct {
	Cards   []ReadingCard `json:"cards"`
	Deleted []string      `json:"deleted"`
}

var ErrWorkspaceReadOnly = errors.New("cannot modify a read-only workspace or annotation")

func validWorkspaceID(id string) bool {
	return id != "" && strings.TrimSpace(id) == id && strings.IndexFunc(id, unicode.IsControl) == -1
}

func checkWorkspaceSize(value any, limit int) error {
	raw, err := json.Marshal(value)
	if err != nil || len(raw) > limit {
		return fmt.Errorf("%w: invalid workspace data or exceeds %d KiB", ErrInvalidInput, limit>>10)
	}
	return nil
}

// CheckBounds limits work before the app resolves referenced documents.
func (in WorkspaceBatchInput) CheckBounds() error {
	if !validWorkspaceID(in.DocID) || in.Changes == nil || len(in.Changes) > 200 ||
		(in.BeforeGroups == nil) != (in.AfterGroups == nil) ||
		(len(in.Changes) == 0 && in.BeforeGroups == nil) {
		return fmt.Errorf("%w: expected a document, up to 200 changes and paired group snapshots", ErrInvalidInput)
	}
	return checkWorkspaceSize(in, 512<<10)
}

func (in WorkspaceBatchInput) validate() error {
	if err := in.CheckBounds(); err != nil {
		return err
	}
	seen := make(map[string]bool, len(in.Changes))
	for _, change := range in.Changes {
		if IsReadOnlyCardID(change.ID) {
			return ErrWorkspaceReadOnly
		}
		if !validWorkspaceID(change.ID) || seen[change.ID] || (change.Before == nil && change.After == nil) {
			return fmt.Errorf("%w: invalid or repeated card change", ErrInvalidInput)
		}
		seen[change.ID] = true
		for _, card := range []*ReadingCard{change.Before, change.After} {
			if card == nil {
				continue
			}
			if card.SourceOrigin != "local" || IsReadOnlyCardID(card.ID) {
				return ErrWorkspaceReadOnly
			}
			if card.ID != change.ID || card.DocID != in.DocID || card.CreatedAt < 0 || card.UpdatedAt < 0 {
				return fmt.Errorf("%w: card identity does not match workspace change", ErrInvalidInput)
			}
			if err := checkWorkspaceSize(card, 32<<10); err != nil {
				return err
			}
			anchorIDs := map[string]bool{}
			for _, anchor := range card.Anchors {
				if anchor.ID == "" {
					continue // New anchors receive an ID in validateAnchor.
				}
				if !validWorkspaceID(anchor.ID) || anchorIDs[anchor.ID] || IsReadOnlyCardID(anchor.ID) {
					return fmt.Errorf("%w: invalid or repeated anchor ID", ErrInvalidInput)
				}
				anchorIDs[anchor.ID] = true
			}
		}
	}
	return nil
}

// Compare the entire persisted snapshot, including anchors. Millisecond
// timestamps alone cannot distinguish two edits in the same clock tick.
func checkWorkspaceCards(ctx context.Context, tx *sql.Tx, changes []WorkspaceChange) error {
	if len(changes) == 0 {
		return nil
	}
	ids := make([]any, len(changes))
	before := make(map[string]*ReadingCard, len(changes))
	for i, change := range changes {
		ids[i] = change.ID
		before[change.ID] = change.Before
	}
	cards, err := queryCards(ctx, tx, "c.id IN (?"+strings.Repeat(",?", len(ids)-1)+")", ids)
	if err != nil {
		return err
	}
	for _, card := range cards {
		if !reflect.DeepEqual(before[card.ID], &card) {
			return fmt.Errorf("%w: workspace conflict, card changed or ID already exists", ErrInvalidInput)
		}
		delete(before, card.ID)
	}
	for _, expected := range before {
		if expected != nil {
			return fmt.Errorf("%w: workspace conflict, card no longer exists", ErrInvalidInput)
		}
	}
	return nil
}

func indexGroups(groups []CardGroup) (map[string]CardGroup, error) {
	index := make(map[string]CardGroup, len(groups))
	for _, group := range groups {
		if _, exists := index[group.ID]; exists || !validWorkspaceID(group.ID) {
			return nil, fmt.Errorf("%w: invalid or repeated group ID", ErrInvalidInput)
		}
		group.Title = strings.TrimSpace(group.Title)
		index[group.ID] = group
	}
	return index, nil
}

func applyWorkspaceGroups(ctx context.Context, tx *sql.Tx, in WorkspaceBatchInput) (map[string]CardGroup, error) {
	state, err := readerState(ctx, tx, in.DocID)
	if err != nil {
		return nil, err
	}
	current, err := indexGroups(state.Groups)
	if err != nil || in.BeforeGroups == nil {
		return current, err
	}
	expected, err := indexGroups(in.BeforeGroups)
	if err != nil || !maps.Equal(current, expected) {
		return nil, fmt.Errorf("%w: workspace conflict, groups changed", ErrInvalidInput)
	}
	next, err := indexGroups(in.AfterGroups)
	if err != nil {
		return nil, err
	}
	state.Groups, err = sanitizeGroups(in.AfterGroups)
	if err != nil {
		return nil, err
	}
	state.UpdatedAt = max(state.UpdatedAt, time.Now().UnixMilli())
	if err := checkWorkspaceSize(state, 64<<10); err != nil {
		return nil, err
	}
	if err := checkGroupMembers(ctx, tx, in, current, next); err != nil {
		return nil, err
	}
	groups, err := json.Marshal(state.Groups)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO doc_reader_state(doc_id,pdf_mode,context_window,highlight_squeeze,folds_json,dog_ears_json,groups_json,updated_at)
		VALUES(?,?,?,0,'[]','[]',?,?)
		ON CONFLICT(doc_id) DO UPDATE SET groups_json=excluded.groups_json,updated_at=excluded.updated_at`,
		state.DocID, state.PDFMode, state.ContextWindow, string(groups), state.UpdatedAt)
	return next, err
}

// Unmentioned cards cannot lose or acquire a group as a side effect of
// removing or restoring its ID. Renames and reordering need no member scan.
func checkGroupMembers(ctx context.Context, tx *sql.Tx, in WorkspaceBatchInput, current, next map[string]CardGroup) error {
	args := []any{in.DocID}
	for id := range current {
		if _, ok := next[id]; !ok {
			args = append(args, id)
		}
	}
	for id := range next {
		if _, ok := current[id]; !ok {
			args = append(args, id)
		}
	}
	if len(args) == 1 {
		return nil
	}
	query := `SELECT EXISTS(SELECT 1 FROM cards WHERE doc_id=? AND group_id IN (?` + strings.Repeat(",?", len(args)-2) + ")"
	if len(in.Changes) > 0 {
		query += " AND id NOT IN (?" + strings.Repeat(",?", len(in.Changes)-1) + ")"
		for _, change := range in.Changes {
			args = append(args, change.ID)
		}
	}
	var conflict bool
	if err := tx.QueryRowContext(ctx, query+")", args...).Scan(&conflict); err != nil {
		return err
	}
	if conflict {
		return fmt.Errorf("%w: workspace conflict, group membership changed", ErrInvalidInput)
	}
	return nil
}

// ApplyWorkspaceBatch commits a single optimistic edit. Only its resulting
// cards and groups persist. The caller owns the undo/redo snapshots.
func (s *Store) ApplyWorkspaceBatch(ctx context.Context, in WorkspaceBatchInput) (WorkspaceBatchOutput, error) {
	var empty WorkspaceBatchOutput
	if s.readOnly {
		return empty, ErrWorkspaceReadOnly
	}
	if err := in.validate(); err != nil {
		return empty, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return empty, err
	}
	defer tx.Rollback()
	if err := checkWorkspaceCards(ctx, tx, in.Changes); err != nil {
		return empty, err
	}
	groups, err := applyWorkspaceGroups(ctx, tx, in)
	if err != nil {
		return empty, err
	}
	out := WorkspaceBatchOutput{Cards: []ReadingCard{}, Deleted: []string{}}
	for _, change := range in.Changes {
		if change.After == nil {
			if err := deleteCardTx(ctx, tx, change.ID); err != nil {
				return empty, err
			}
			out.Deleted = append(out.Deleted, change.ID)
			continue
		}
		card := *change.After
		if _, ok := groups[card.GroupID]; card.GroupID != "" && !ok {
			return empty, fmt.Errorf("%w: workspace conflict, unknown target group", ErrInvalidInput)
		}
		saved, err := upsertCardTx(ctx, tx, card, card.CreatedAt)
		if err != nil {
			return empty, err
		}
		if err := checkWorkspaceSize(saved, 32<<10); err != nil {
			return empty, err
		}
		out.Cards = append(out.Cards, saved)
	}
	if err := checkWorkspaceSize(out, 512<<10); err != nil {
		return empty, err
	}
	if err := tx.Commit(); err != nil {
		return empty, err
	}
	return out, nil
}
