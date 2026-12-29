package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

const noteDraftSchema = `
CREATE TABLE IF NOT EXISTS note_drafts (
	doc_id TEXT NOT NULL,
	draft_key TEXT NOT NULL,
	chapter_href TEXT NOT NULL,
	payload_json TEXT NOT NULL,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (doc_id, draft_key)
);
CREATE INDEX IF NOT EXISTS idx_note_drafts_doc_updated ON note_drafts(doc_id, updated_at DESC);`

type NoteDraftRecord struct {
	DocID, DraftKey, ChapterHref, PayloadJSON string
	UpdatedAt                                 int64
}

func (s *Store) ListNoteDrafts(ctx context.Context, docID string) ([]NoteDraftRecord, error) {
	drafts := []NoteDraftRecord{}
	if s.readOnly {
		var missing bool
		if err := s.db.QueryRowContext(ctx, `SELECT user_version < 4 AND NOT EXISTS (
			SELECT 1 FROM sqlite_schema WHERE name = 'note_drafts' COLLATE NOCASE
		) FROM pragma_user_version`).Scan(&missing); err != nil {
			return nil, err
		}
		if missing {
			return drafts, nil
		}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT doc_id, draft_key, chapter_href, payload_json, updated_at
		FROM note_drafts WHERE doc_id=? ORDER BY updated_at DESC, rowid DESC`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var rec NoteDraftRecord
		if err := rows.Scan(&rec.DocID, &rec.DraftKey, &rec.ChapterHref, &rec.PayloadJSON, &rec.UpdatedAt); err != nil {
			return nil, err
		}
		drafts = append(drafts, rec)
	}
	return drafts, rows.Err()
}

func (s *Store) UpsertNoteDraft(ctx context.Context, rec NoteDraftRecord) error {
	if strings.TrimSpace(rec.DocID) == "" || strings.TrimSpace(rec.DraftKey) == "" || strings.TrimSpace(rec.ChapterHref) == "" {
		return fmt.Errorf("%w: note draft requires a document, key and chapter", ErrInvalidInput)
	}
	if len(rec.PayloadJSON) > 32<<10 || !utf8.ValidString(rec.PayloadJSON) || !json.Valid([]byte(rec.PayloadJSON)) {
		return fmt.Errorf("%w: note draft requires valid JSON up to 32 KiB", ErrInvalidInput)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO note_drafts(doc_id, draft_key, chapter_href, payload_json, updated_at)
		VALUES(?,?,?,?,?)
		ON CONFLICT(doc_id, draft_key) DO UPDATE SET chapter_href=excluded.chapter_href,
			payload_json=excluded.payload_json, updated_at=excluded.updated_at
		WHERE excluded.updated_at >= note_drafts.updated_at`,
		rec.DocID, rec.DraftKey, rec.ChapterHref, rec.PayloadJSON, rec.UpdatedAt)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM note_drafts WHERE rowid IN (
		SELECT rowid FROM note_drafts WHERE doc_id=?
		ORDER BY updated_at DESC, rowid DESC LIMIT -1 OFFSET 100
	)`, rec.DocID)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) DeleteNoteDraft(ctx context.Context, docID, draftKey string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM note_drafts WHERE doc_id=? AND draft_key=?", docID, draftKey)
	return err
}
