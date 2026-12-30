package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

type CardAnchor struct {
	ID            string       `json:"id"`
	DocID         string       `json:"docId"`
	ChapterHref   string       `json:"chapterHref"`
	Kind          string       `json:"kind"`
	StartBlockID  string       `json:"startBlockId,omitempty"`
	EndBlockID    string       `json:"endBlockId,omitempty"`
	Quote         TextQuote    `json:"quote"`
	PageIndex     int          `json:"pageIndex"`
	PageLabel     string       `json:"pageLabel,omitempty"`
	Rects         [][4]float64 `json:"rects,omitempty"`
	CropAssetHref string       `json:"cropAssetHref,omitempty"`
}

type PinGeometry struct {
	Pinned    bool    `json:"pinned"`
	Minimized bool    `json:"minimized"`
	GlobalPin bool    `json:"globalPin"`
	XRatio    float64 `json:"xRatio"`
	YRatio    float64 `json:"yRatio"`
	Width     int     `json:"width"`
	Height    int     `json:"height"`
}

type ReadingCard struct {
	ID           string       `json:"id"`
	DocID        string       `json:"docId"`
	ItemKey      string       `json:"itemKey,omitempty"`
	BoardID      string       `json:"boardId,omitempty"`
	GroupID      string       `json:"groupId,omitempty"`
	SortOrder    int          `json:"sortOrder"`
	Role         string       `json:"role"`
	Color        string       `json:"color"`
	Title        string       `json:"title,omitempty"`
	BodyMarkdown string       `json:"bodyMarkdown,omitempty"`
	Anchors      []CardAnchor `json:"anchors"`
	SourceOrigin string       `json:"sourceOrigin"`
	Pin          PinGeometry  `json:"pin"`
	CreatedAt    int64        `json:"createdAt"`
	UpdatedAt    int64        `json:"updatedAt"`
}

type CollapseRange struct {
	ID               string `json:"id"`
	ChapterHref      string `json:"chapterHref"`
	FromBlockID      string `json:"fromBlockId"`
	ToBlockID        string `json:"toBlockId"`
	HiddenBlockCount int    `json:"hiddenBlockCount"`
}

type DogEarSlot struct {
	Slot        int             `json:"slot"`
	Label       string          `json:"label,omitempty"`
	ChapterHref string          `json:"chapterHref"`
	BlockID     string          `json:"blockId,omitempty"`
	OffsetRatio float64         `json:"offsetRatio"`
	Folds       []CollapseRange `json:"folds,omitempty"`
}

type CardGroup struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Color     string `json:"color"`
	SortOrder int    `json:"sortOrder"`
	Collapsed bool   `json:"collapsed"`
}

type DocReaderState struct {
	DocID            string          `json:"docId"`
	PDFMode          string          `json:"pdfMode"`
	ContextWindow    int             `json:"contextWindow"`
	HighlightSqueeze bool            `json:"highlightSqueeze"`
	Folds            []CollapseRange `json:"folds"`
	DogEars          []DogEarSlot    `json:"dogEars"`
	Groups           []CardGroup     `json:"groups"`
	UpdatedAt        int64           `json:"updatedAt,omitempty"`
}

type CardsFilter struct {
	DocID               string
	ChapterHref         string
	BoardID             string
	IncludeGlobalPinned bool
}

func IsReadOnlyCardID(id string) bool {
	return strings.HasPrefix(id, "zotero-ann:")
}

func validColor(c string) bool {
	switch c {
	case "amber", "sage", "sky", "rose":
		return true
	default:
		return false
	}
}

func trimQuote(q TextQuote) TextQuote {
	if prefix := []rune(q.Prefix); len(prefix) > 32 {
		q.Prefix = string(prefix[len(prefix)-32:])
	}
	if suffix := []rune(q.Suffix); len(suffix) > 32 {
		q.Suffix = string(suffix[:32])
	}
	return q
}

func sanitizePin(p PinGeometry) (PinGeometry, error) {
	if math.IsNaN(p.XRatio) || math.IsInf(p.XRatio, 0) || math.IsNaN(p.YRatio) || math.IsInf(p.YRatio, 0) {
		return p, fmt.Errorf("%w: invalid card pin coordinates", ErrInvalidInput)
	}
	if p.Width < 0 || p.Height < 0 {
		return p, fmt.Errorf("%w: invalid card pin dimensions", ErrInvalidInput)
	}
	p.XRatio = min(1, max(0, p.XRatio))
	p.YRatio = min(1, max(0, p.YRatio))
	if p.Width > 0 {
		p.Width = min(960, max(120, p.Width))
	}
	if p.Height > 0 {
		p.Height = min(960, max(80, p.Height))
	}
	return p, nil
}

func validateAnchor(defaultDocID string, a CardAnchor) (CardAnchor, error) {
	if a.DocID == "" {
		a.DocID = defaultDocID
	}
	if a.DocID == "" || a.ChapterHref == "" {
		return a, fmt.Errorf("%w: card anchor requires a document and chapter", ErrInvalidInput)
	}
	if a.ID == "" {
		a.ID = rand.Text()
	}
	a.Quote = trimQuote(a.Quote)
	switch a.Kind {
	case "flow":
		if a.StartBlockID == "" || strings.TrimSpace(a.Quote.Exact) == "" {
			return a, fmt.Errorf("%w: flow card anchor requires a block and quote", ErrInvalidInput)
		}
		if a.EndBlockID == "" {
			a.EndBlockID = a.StartBlockID
		}
		if a.PageIndex < 0 {
			return a, fmt.Errorf("%w: invalid anchor page index", ErrInvalidInput)
		}
		a.Rects = nil
	case "pdf-rect":
		if a.PageIndex < 0 || len(a.Rects) == 0 {
			return a, fmt.Errorf("%w: pdf-rect card anchor requires a nonnegative pageIndex and rects", ErrInvalidInput)
		}
		cleaned := make([][4]float64, len(a.Rects))
		for i, r := range a.Rects {
			for _, v := range r {
				if math.IsNaN(v) || math.IsInf(v, 0) {
					return a, fmt.Errorf("%w: invalid pdf-rect coordinates", ErrInvalidInput)
				}
			}
			x0, y0 := min(1, max(0, r[0])), min(1, max(0, r[1]))
			x1, y1 := min(1, max(0, r[2])), min(1, max(0, r[3]))
			if x0 >= x1 || y0 >= y1 {
				return a, fmt.Errorf("%w: pdf-rect coordinates must satisfy 0 <= x0 < x1 <= 1 and 0 <= y0 < y1 <= 1", ErrInvalidInput)
			}
			cleaned[i] = [4]float64{x0, y0, x1, y1}
		}
		a.Rects = cleaned
	default:
		return a, fmt.Errorf("%w: card anchor kind must be flow or pdf-rect", ErrInvalidInput)
	}
	return a, nil
}

func migrateHighlightsToCards(ctx context.Context, conn *sql.Conn) error {
	defaultPin, err := json.Marshal(PinGeometry{})
	if err != nil {
		return err
	}
	rows, err := conn.QueryContext(ctx, `SELECT h.id,h.doc_id,h.item_key,h.chapter_href,h.block_id,h.exact,h.prefix,h.suffix,h.color,h.note,h.created_at,h.updated_at
		FROM highlights h WHERE NOT EXISTS(SELECT 1 FROM cards c WHERE c.id=h.id)`)
	if err != nil {
		return err
	}
	var pending []Highlight
	for rows.Next() {
		var h Highlight
		if err := rows.Scan(&h.ID, &h.DocID, &h.ItemKey, &h.ChapterHref, &h.BlockID, &h.Quote.Exact, &h.Quote.Prefix, &h.Quote.Suffix, &h.Color, &h.Note, &h.CreatedAt, &h.UpdatedAt); err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, h)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, h := range pending {
		if _, err := conn.ExecContext(ctx, `INSERT OR IGNORE INTO cards(id,doc_id,item_key,board_id,group_id,sort_order,role,color,title,body_markdown,source_origin,pin_json,created_at,updated_at)
			VALUES(?,?,?,?,'',0,'highlight',?,'',?,'local',?,?,?)`,
			h.ID, h.DocID, h.ItemKey, h.DocID, h.Color, h.Note, string(defaultPin), h.CreatedAt, h.UpdatedAt); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `INSERT OR IGNORE INTO card_anchors(card_id,position,id,doc_id,chapter_href,kind,start_block_id,end_block_id,exact,prefix,suffix,page_index,page_label,rects_json,crop_asset_href)
			VALUES(?,0,?,?,?,'flow',?,?,?,?,?,0,'','[]','')`,
			h.ID, h.ID+":0", h.DocID, h.ChapterHref, h.BlockID, h.BlockID, h.Quote.Exact, h.Quote.Prefix, h.Quote.Suffix); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) UpsertCard(ctx context.Context, c ReadingCard) (ReadingCard, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ReadingCard{}, err
	}
	defer tx.Rollback()
	saved, err := upsertCardTx(ctx, tx, c, 0)
	if err != nil {
		return ReadingCard{}, err
	}
	if err := tx.Commit(); err != nil {
		return ReadingCard{}, err
	}
	return saved, nil
}

func upsertCardTx(ctx context.Context, tx *sql.Tx, c ReadingCard, createdAt int64) (ReadingCard, error) {
	if c.SourceOrigin == "zotero-readonly" || IsReadOnlyCardID(c.ID) {
		return ReadingCard{}, errors.New("zotero-readonly annotations cannot be modified")
	}
	if c.DocID == "" {
		return ReadingCard{}, fmt.Errorf("%w: card requires docId", ErrInvalidInput)
	}
	switch c.Role {
	case "highlight", "excerpt":
		if len(c.Anchors) == 0 {
			return ReadingCard{}, fmt.Errorf("%w: highlight and excerpt cards require at least one anchor", ErrInvalidInput)
		}
	case "synthesis", "footnote-pin":
	default:
		return ReadingCard{}, fmt.Errorf("%w: invalid card role", ErrInvalidInput)
	}
	if !validColor(c.Color) {
		return ReadingCard{}, fmt.Errorf("%w: invalid card color", ErrInvalidInput)
	}
	pin, err := sanitizePin(c.Pin)
	if err != nil {
		return ReadingCard{}, err
	}
	c.Pin = pin
	c.SourceOrigin = "local"
	if c.ID == "" {
		c.ID = rand.Text()
	}
	if c.BoardID == "" {
		c.BoardID = c.DocID
	}

	cleaned := make([]CardAnchor, len(c.Anchors))
	seenAnchorID := make(map[string]bool, len(c.Anchors))
	for i, a := range c.Anchors {
		va, err := validateAnchor(c.DocID, a)
		if err != nil {
			return ReadingCard{}, err
		}
		if seenAnchorID[va.ID] {
			va.ID = rand.Text()
		}
		seenAnchorID[va.ID] = true
		cleaned[i] = va
	}
	c.Anchors = cleaned

	pinJSON, err := json.Marshal(c.Pin)
	if err != nil {
		return ReadingCard{}, err
	}

	now := time.Now().UnixMilli()
	if createdAt == 0 {
		createdAt = now
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO cards(id,doc_id,item_key,board_id,group_id,sort_order,role,color,title,body_markdown,source_origin,pin_json,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET item_key=excluded.item_key,board_id=excluded.board_id,group_id=excluded.group_id,
		sort_order=excluded.sort_order,role=excluded.role,color=excluded.color,title=excluded.title,
		body_markdown=excluded.body_markdown,source_origin='local',pin_json=excluded.pin_json,updated_at=excluded.updated_at
		WHERE cards.doc_id=excluded.doc_id AND cards.source_origin='local'
		RETURNING created_at,updated_at`,
		c.ID, c.DocID, c.ItemKey, c.BoardID, c.GroupID, c.SortOrder, c.Role, c.Color, c.Title, c.BodyMarkdown,
		c.SourceOrigin, string(pinJSON), createdAt, now).Scan(&c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ReadingCard{}, fmt.Errorf("%w: card ID belongs to another document", ErrInvalidInput)
		}
		return ReadingCard{}, err
	}

	if err := replaceCardAnchorsTx(ctx, tx, c.ID, c.Anchors); err != nil {
		return ReadingCard{}, err
	}

	var flowAnchor *CardAnchor
	if c.Role == "highlight" || c.Role == "excerpt" {
		for i := range c.Anchors {
			a := &c.Anchors[i]
			if a.Kind == "flow" && a.DocID == c.DocID && a.StartBlockID != "" && strings.TrimSpace(a.Quote.Exact) != "" {
				flowAnchor = a
				break
			}
		}
	}
	if flowAnchor != nil {
		if _, err := tx.ExecContext(ctx, `INSERT INTO highlights(id,doc_id,item_key,chapter_href,block_id,exact,prefix,suffix,color,note,created_at,updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(id) DO UPDATE SET item_key=excluded.item_key,chapter_href=excluded.chapter_href,block_id=excluded.block_id,
			exact=excluded.exact,prefix=excluded.prefix,suffix=excluded.suffix,color=excluded.color,note=excluded.note,updated_at=excluded.updated_at
			WHERE highlights.doc_id=excluded.doc_id`,
			c.ID, c.DocID, c.ItemKey, flowAnchor.ChapterHref, flowAnchor.StartBlockID,
			flowAnchor.Quote.Exact, flowAnchor.Quote.Prefix, flowAnchor.Quote.Suffix,
			c.Color, c.BodyMarkdown, c.CreatedAt, c.UpdatedAt); err != nil {
			return ReadingCard{}, err
		}
	} else {
		if _, err := tx.ExecContext(ctx, "DELETE FROM highlights WHERE id=? AND doc_id=?", c.ID, c.DocID); err != nil {
			return ReadingCard{}, err
		}
	}

	return c, nil
}

func replaceCardAnchorsTx(ctx context.Context, tx *sql.Tx, cardID string, anchors []CardAnchor) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM card_anchors WHERE card_id=?", cardID); err != nil {
		return err
	}
	if len(anchors) == 0 {
		return nil
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO card_anchors(card_id,position,id,doc_id,chapter_href,kind,start_block_id,end_block_id,exact,prefix,suffix,page_index,page_label,rects_json,crop_asset_href)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i, a := range anchors {
		rects := a.Rects
		if rects == nil {
			rects = [][4]float64{}
		}
		rectsJSON, err := json.Marshal(rects)
		if err != nil {
			return err
		}
		if _, err := stmt.ExecContext(ctx, cardID, i, a.ID, a.DocID, a.ChapterHref, a.Kind, a.StartBlockID, a.EndBlockID,
			a.Quote.Exact, a.Quote.Prefix, a.Quote.Suffix, a.PageIndex, a.PageLabel, string(rectsJSON), a.CropAssetHref); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) DeleteCard(ctx context.Context, id string) error {
	if IsReadOnlyCardID(id) {
		return errors.New("zotero-readonly annotations cannot be deleted")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := deleteCardTx(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

func deleteCardTx(ctx context.Context, tx *sql.Tx, id string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM cards WHERE id=?", id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM highlights WHERE id=?", id); err != nil {
		return err
	}
	return nil
}

type cardQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Store) Cards(ctx context.Context, f CardsFilter) ([]ReadingCard, error) {
	where, args := cardFilter(f)
	return queryCards(ctx, s.db, where, args)
}

// Legacy stores allow malformed pin_json. Keep the partial index and query identical.
const globalPinPredicate = `CASE WHEN json_valid(pin_json) THEN json_extract(pin_json, '$.globalPin') END = 1`

func cardFilter(f CardsFilter) (string, []any) {
	var anchor string
	var args []any
	switch {
	case f.DocID != "" && f.ChapterHref != "":
		anchor = "doc_id=? AND chapter_href=?"
		args = append(args, f.DocID, f.ChapterHref)
	case f.DocID != "":
		anchor = "doc_id=?"
		args = append(args, f.DocID, f.DocID)
	case f.ChapterHref != "":
		anchor = "chapter_href=?"
		args = append(args, f.ChapterHref)
	}
	if f.BoardID != "" {
		args = append(args, f.BoardID)
	}
	if len(args) == 0 {
		return "", nil
	}

	var clauses []string
	if f.IncludeGlobalPinned && sqliteTuning() {
		if anchor != "" {
			ids := "SELECT card_id FROM card_anchors WHERE " + anchor
			if f.ChapterHref == "" {
				ids = "SELECT id FROM cards WHERE doc_id=? UNION ALL " + ids
			}
			clauses = append(clauses, ids)
		}
		if f.BoardID != "" {
			clauses = append(clauses, "SELECT id FROM cards WHERE board_id=?")
		}
		return "c.id IN (" + strings.Join(clauses, " INTERSECT ") + " UNION ALL SELECT id FROM cards WHERE " + globalPinPredicate + ")", args
	}

	if anchor != "" {
		match := "EXISTS(SELECT 1 FROM card_anchors ca WHERE ca.card_id=c.id AND " + anchor + ")"
		if f.ChapterHref == "" {
			match = "(c.doc_id=? OR " + match + ")"
		}
		clauses = append(clauses, match)
	}
	if f.BoardID != "" {
		clauses = append(clauses, "c.board_id=?")
	}
	where := strings.Join(clauses, " AND ")
	if f.IncludeGlobalPinned {
		where = "(" + where + ") OR " + globalPinPredicate
	}
	return where, args
}

func cardQuery(where string) string {
	query := `SELECT c.id,c.doc_id,c.item_key,c.board_id,c.group_id,c.sort_order,c.role,c.color,c.title,c.body_markdown,c.source_origin,c.pin_json,c.created_at,c.updated_at FROM cards c`
	if where != "" {
		query += " WHERE " + where
	}
	query += " ORDER BY c.sort_order ASC, c.created_at ASC, c.rowid ASC"
	return query
}

func queryCards(ctx context.Context, db cardQuerier, where string, args []any) ([]ReadingCard, error) {
	rows, err := db.QueryContext(ctx, cardQuery(where), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cards := []ReadingCard{}
	indexByID := map[string]int{}
	var ids []any
	for rows.Next() {
		var c ReadingCard
		var pinRaw string
		if err := rows.Scan(&c.ID, &c.DocID, &c.ItemKey, &c.BoardID, &c.GroupID, &c.SortOrder, &c.Role, &c.Color,
			&c.Title, &c.BodyMarkdown, &c.SourceOrigin, &pinRaw, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(pinRaw), &c.Pin); err != nil {
			return nil, err
		}
		c.Anchors = []CardAnchor{}
		indexByID[c.ID] = len(cards)
		cards = append(cards, c)
		ids = append(ids, c.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(cards) == 0 {
		return cards, nil
	}

	const batchSize = 400
	for start := 0; start < len(ids); start += batchSize {
		batch := ids[start:min(start+batchSize, len(ids))]
		placeholders := strings.Repeat("?,", len(batch))
		placeholders = placeholders[:len(placeholders)-1]
		arows, err := db.QueryContext(ctx, `SELECT card_id,id,doc_id,chapter_href,kind,start_block_id,end_block_id,exact,prefix,suffix,page_index,page_label,rects_json,crop_asset_href
			FROM card_anchors WHERE card_id IN (`+placeholders+`) ORDER BY card_id, position ASC`, batch...)
		if err != nil {
			return nil, err
		}
		for arows.Next() {
			var cardID, rectsRaw string
			var a CardAnchor
			if err := arows.Scan(&cardID, &a.ID, &a.DocID, &a.ChapterHref, &a.Kind, &a.StartBlockID, &a.EndBlockID,
				&a.Quote.Exact, &a.Quote.Prefix, &a.Quote.Suffix, &a.PageIndex, &a.PageLabel, &rectsRaw, &a.CropAssetHref); err != nil {
				arows.Close()
				return nil, err
			}
			var rects [][4]float64
			if rectsRaw != "" {
				if err := json.Unmarshal([]byte(rectsRaw), &rects); err != nil {
					arows.Close()
					return nil, err
				}
			}
			if len(rects) > 0 {
				a.Rects = rects
			}
			if idx, ok := indexByID[cardID]; ok {
				cards[idx].Anchors = append(cards[idx].Anchors, a)
			}
		}
		if err := arows.Close(); err != nil {
			return nil, err
		}
		if err := arows.Err(); err != nil {
			return nil, err
		}
	}
	return cards, nil
}

func (s *Store) CardCount(ctx context.Context, docID string) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM cards c
		WHERE c.doc_id=? OR EXISTS(SELECT 1 FROM card_anchors ca WHERE ca.card_id=c.id AND ca.doc_id=?)`,
		docID, docID).Scan(&count)
	return count, err
}

func DefaultReaderState(docID string) DocReaderState {
	return DocReaderState{
		DocID:            docID,
		PDFMode:          "page",
		ContextWindow:    2,
		HighlightSqueeze: false,
		Folds:            []CollapseRange{},
		DogEars:          []DogEarSlot{},
		Groups:           []CardGroup{},
	}
}

func sanitizeFolds(folds []CollapseRange) ([]CollapseRange, error) {
	if len(folds) > 500 {
		return nil, fmt.Errorf("%w: too many collapse ranges", ErrInvalidInput)
	}
	out := make([]CollapseRange, len(folds))
	for i, f := range folds {
		if f.ChapterHref == "" || f.FromBlockID == "" || f.ToBlockID == "" || f.HiddenBlockCount < 0 {
			return nil, fmt.Errorf("%w: invalid collapse range", ErrInvalidInput)
		}
		if f.ID == "" {
			f.ID = rand.Text()
		}
		out[i] = f
	}
	return out, nil
}

func (s *Store) ReaderState(ctx context.Context, docID string) (DocReaderState, error) {
	return readerState(ctx, s.db, docID)
}

func readerState(ctx context.Context, db cardQuerier, docID string) (DocReaderState, error) {
	st := DefaultReaderState(docID)
	var squeeze int
	var foldsRaw, dogEarsRaw, groupsRaw string
	err := db.QueryRowContext(ctx, `SELECT pdf_mode,context_window,highlight_squeeze,folds_json,dog_ears_json,groups_json,updated_at
		FROM doc_reader_state WHERE doc_id=?`, docID).
		Scan(&st.PDFMode, &st.ContextWindow, &squeeze, &foldsRaw, &dogEarsRaw, &groupsRaw, &st.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	st.HighlightSqueeze = squeeze != 0
	if err := json.Unmarshal([]byte(foldsRaw), &st.Folds); err != nil {
		return st, err
	}
	if err := json.Unmarshal([]byte(dogEarsRaw), &st.DogEars); err != nil {
		return st, err
	}
	if err := json.Unmarshal([]byte(groupsRaw), &st.Groups); err != nil {
		return st, err
	}
	if st.Folds == nil {
		st.Folds = []CollapseRange{}
	}
	if st.DogEars == nil {
		st.DogEars = []DogEarSlot{}
	}
	if st.Groups == nil {
		st.Groups = []CardGroup{}
	}
	return st, nil
}

func (s *Store) SaveReaderState(ctx context.Context, st DocReaderState) error {
	if st.DocID == "" || st.UpdatedAt < 0 {
		return fmt.Errorf("%w: invalid document reader state", ErrInvalidInput)
	}
	if st.PDFMode == "" {
		st.PDFMode = "page"
	}
	switch st.PDFMode {
	case "page", "reflow", "flow", "split":
	default:
		return fmt.Errorf("%w: invalid pdfMode", ErrInvalidInput)
	}
	if st.ContextWindow < 0 || st.ContextWindow > 20 {
		return fmt.Errorf("%w: invalid contextWindow", ErrInvalidInput)
	}
	folds, err := sanitizeFolds(st.Folds)
	if err != nil {
		return err
	}
	if len(st.DogEars) > 32 {
		return fmt.Errorf("%w: too many dog-ear slots", ErrInvalidInput)
	}
	dogEars := make([]DogEarSlot, len(st.DogEars))
	for i, d := range st.DogEars {
		if d.Slot < 0 || d.Slot > 32 || d.ChapterHref == "" || math.IsNaN(d.OffsetRatio) || math.IsInf(d.OffsetRatio, 0) {
			return fmt.Errorf("%w: invalid dog-ear slot", ErrInvalidInput)
		}
		d.OffsetRatio = min(1, max(0, d.OffsetRatio))
		if len(d.Folds) > 0 {
			df, err := sanitizeFolds(d.Folds)
			if err != nil {
				return err
			}
			d.Folds = df
		}
		dogEars[i] = d
	}
	groups, err := sanitizeGroups(st.Groups)
	if err != nil {
		return err
	}
	foldsJSON, err := json.Marshal(folds)
	if err != nil {
		return err
	}
	dogEarsJSON, err := json.Marshal(dogEars)
	if err != nil {
		return err
	}
	groupsJSON, err := json.Marshal(groups)
	if err != nil {
		return err
	}
	squeeze := 0
	if st.HighlightSqueeze {
		squeeze = 1
	}
	if st.UpdatedAt == 0 {
		st.UpdatedAt = time.Now().UnixMilli()
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO doc_reader_state(doc_id,pdf_mode,context_window,highlight_squeeze,folds_json,dog_ears_json,groups_json,updated_at)
		VALUES(?,?,?,?,?,?,?,?)
		ON CONFLICT(doc_id) DO UPDATE SET pdf_mode=excluded.pdf_mode,context_window=excluded.context_window,
		highlight_squeeze=excluded.highlight_squeeze,folds_json=excluded.folds_json,dog_ears_json=excluded.dog_ears_json,
		groups_json=excluded.groups_json,updated_at=excluded.updated_at
		WHERE excluded.updated_at >= doc_reader_state.updated_at`,
		st.DocID, st.PDFMode, st.ContextWindow, squeeze, string(foldsJSON), string(dogEarsJSON), string(groupsJSON), st.UpdatedAt)
	return err
}

func sanitizeGroups(input []CardGroup) ([]CardGroup, error) {
	if len(input) > 200 {
		return nil, fmt.Errorf("%w: too many card groups", ErrInvalidInput)
	}
	groups := make([]CardGroup, len(input))
	for i, g := range input {
		g.Title = strings.TrimSpace(g.Title)
		if g.ID == "" {
			g.ID = rand.Text()
		}
		if g.Color == "" {
			g.Color = "amber"
		}
		if !validColor(g.Color) {
			return nil, fmt.Errorf("%w: invalid card group color", ErrInvalidInput)
		}
		groups[i] = g
	}
	return groups, nil
}
