package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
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
	if IsReadOnlyCardID(h.ID) {
		return Highlight{}, errors.New("zotero-readonly annotations cannot be modified")
	}
	if h.DocID == "" || h.ChapterHref == "" || h.BlockID == "" || strings.TrimSpace(h.Quote.Exact) == "" {
		return Highlight{}, errors.New("highlight requires a document, chapter, block and quote")
	}
	if !validColor(h.Color) {
		return Highlight{}, errors.New("invalid highlight color")
	}
	if h.ID == "" {
		h.ID = rand.Text()
	}
	h.Quote = trimQuote(h.Quote)
	defaultPin, err := json.Marshal(PinGeometry{})
	if err != nil {
		return Highlight{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Highlight{}, err
	}
	defer tx.Rollback()

	now := time.Now().UnixMilli()
	err = tx.QueryRowContext(ctx, `INSERT INTO highlights VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(id) DO UPDATE SET item_key=excluded.item_key,chapter_href=excluded.chapter_href,block_id=excluded.block_id,
	exact=excluded.exact,prefix=excluded.prefix,suffix=excluded.suffix,color=excluded.color,note=excluded.note,updated_at=excluded.updated_at
	WHERE highlights.doc_id=excluded.doc_id RETURNING created_at,updated_at`,
		h.ID, h.DocID, h.ItemKey, h.ChapterHref, h.BlockID, h.Quote.Exact, h.Quote.Prefix, h.Quote.Suffix,
		h.Color, h.Note, now, now).Scan(&h.CreatedAt, &h.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Highlight{}, errors.New("highlight ID belongs to another document")
		}
		return Highlight{}, err
	}

	var cardCreated int64
	err = tx.QueryRowContext(ctx, `INSERT INTO cards(id,doc_id,item_key,board_id,group_id,sort_order,role,color,title,body_markdown,source_origin,pin_json,created_at,updated_at)
		VALUES(?,?,?,?, '',0,'highlight',?,'',?,'local',?,?,?)
		ON CONFLICT(id) DO UPDATE SET item_key=excluded.item_key,color=excluded.color,body_markdown=excluded.body_markdown,updated_at=excluded.updated_at
		WHERE cards.doc_id=excluded.doc_id AND cards.source_origin='local' RETURNING created_at`,
		h.ID, h.DocID, h.ItemKey, h.DocID, h.Color, h.Note, string(defaultPin), h.CreatedAt, h.UpdatedAt).Scan(&cardCreated)
	if err != nil {
		return Highlight{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO card_anchors(card_id,position,id,doc_id,chapter_href,kind,start_block_id,end_block_id,exact,prefix,suffix,page_index,page_label,rects_json,crop_asset_href)
		VALUES(?,0,?,?,?,'flow',?,?,?,?,?,0,'','[]','')
		ON CONFLICT(card_id,position) DO UPDATE SET doc_id=excluded.doc_id,chapter_href=excluded.chapter_href,kind='flow',
		start_block_id=excluded.start_block_id,end_block_id=excluded.end_block_id,exact=excluded.exact,prefix=excluded.prefix,
		suffix=excluded.suffix,page_index=0,page_label='',rects_json='[]',crop_asset_href=''`,
		h.ID, h.ID+":0", h.DocID, h.ChapterHref, h.BlockID, h.BlockID, h.Quote.Exact, h.Quote.Prefix, h.Quote.Suffix); err != nil {
		return Highlight{}, err
	}
	if err := tx.Commit(); err != nil {
		return Highlight{}, err
	}
	return h, nil
}

func (s *Store) DeleteHighlight(ctx context.Context, id string) error {
	if IsReadOnlyCardID(id) {
		return errors.New("zotero-readonly annotations cannot be deleted")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM highlights WHERE id=?", id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM cards WHERE id=?", id); err != nil {
		return err
	}
	return tx.Commit()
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
