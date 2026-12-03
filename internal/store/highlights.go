package store

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"time"
)

type TextQuote struct {
	Exact  string `json:"exact"`
	Prefix string `json:"prefix"`
	Suffix string `json:"suffix"`
}

type Highlight struct {
	ID          string    `json:"id"`
	DocID       string    `json:"docId"`
	ItemKey     string    `json:"itemKey,omitempty"`
	ChapterHref string    `json:"chapterHref"`
	BlockID     string    `json:"blockId"`
	Quote       TextQuote `json:"quote"`
	Color       string    `json:"color"`
	Note        string    `json:"note,omitempty"`
	CreatedAt   int64     `json:"createdAt"`
	UpdatedAt   int64     `json:"updatedAt"`
}

func (s *Store) UpsertHighlight(ctx context.Context, h Highlight) (Highlight, error) {
	if h.DocID == "" || h.ChapterHref == "" || h.BlockID == "" || strings.TrimSpace(h.Quote.Exact) == "" {
		return Highlight{}, errors.New("highlight requires a document, chapter, block and quote")
	}
	switch h.Color {
	case "amber", "sage", "sky", "rose":
	default:
		return Highlight{}, errors.New("invalid highlight color")
	}
	if h.ID == "" {
		h.ID = rand.Text()
	}
	if prefix := []rune(h.Quote.Prefix); len(prefix) > 32 {
		h.Quote.Prefix = string(prefix[len(prefix)-32:])
	}
	if suffix := []rune(h.Quote.Suffix); len(suffix) > 32 {
		h.Quote.Suffix = string(suffix[:32])
	}
	now := time.Now().UnixMilli()
	err := s.db.QueryRowContext(ctx, `INSERT INTO highlights VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(id) DO UPDATE SET item_key=excluded.item_key,chapter_href=excluded.chapter_href,block_id=excluded.block_id,
	exact=excluded.exact,prefix=excluded.prefix,suffix=excluded.suffix,color=excluded.color,note=excluded.note,updated_at=excluded.updated_at
	WHERE highlights.doc_id=excluded.doc_id RETURNING created_at,updated_at`,
		h.ID, h.DocID, h.ItemKey, h.ChapterHref, h.BlockID, h.Quote.Exact, h.Quote.Prefix, h.Quote.Suffix,
		h.Color, h.Note, now, now).Scan(&h.CreatedAt, &h.UpdatedAt)
	return h, err
}

func (s *Store) DeleteHighlight(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM highlights WHERE id=?", id)
	return err
}

func (s *Store) Highlights(ctx context.Context, docID, href string) ([]Highlight, error) {
	query := `SELECT id,doc_id,item_key,chapter_href,block_id,exact,prefix,suffix,color,note,created_at,updated_at
	FROM highlights WHERE doc_id=?`
	args := []any{docID}
	if href != "" {
		query += " AND chapter_href=?"
		args = append(args, href)
	}
	rows, err := s.db.QueryContext(ctx, query+" ORDER BY created_at,rowid", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Highlight{}
	for rows.Next() {
		var h Highlight
		if err := rows.Scan(&h.ID, &h.DocID, &h.ItemKey, &h.ChapterHref, &h.BlockID, &h.Quote.Exact,
			&h.Quote.Prefix, &h.Quote.Suffix, &h.Color, &h.Note, &h.CreatedAt, &h.UpdatedAt); err != nil {
			return nil, err
		}
		result = append(result, h)
	}
	return result, rows.Err()
}

func (s *Store) HighlightCount(ctx context.Context, id string) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM highlights WHERE doc_id=?", id).Scan(&count)
	return count, err
}
