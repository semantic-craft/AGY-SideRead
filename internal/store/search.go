package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type BlockText struct {
	BlockID string `json:"blockId"`
	Text    string `json:"text"`
}

type IndexedChapter struct {
	Href   string
	Title  string
	Blocks []BlockText
}

type SearchMatch struct {
	ChapterHref  string `json:"chapterHref"`
	ChapterTitle string `json:"chapterTitle"`
	BlockID      string `json:"blockId"`
	Snippet      string `json:"snippet"`
}

func (s *Store) BookIndexed(ctx context.Context, id string, stamp SourceStamp) (bool, error) {
	var found bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM chapter_index_meta
	WHERE doc_id=? AND source_mtime=? AND source_size=? AND indexed_at > 0)`,
		id, stamp.MTime, stamp.Size).Scan(&found)
	return found, err
}

func (s *Store) IndexChapter(ctx context.Context, id string, stamp SourceStamp, chapter IndexedChapter) error {
	return s.index(ctx, id, stamp, []IndexedChapter{chapter}, false)
}

func (s *Store) IndexBook(ctx context.Context, id string, stamp SourceStamp, chapters []IndexedChapter) error {
	return s.index(ctx, id, stamp, chapters, true)
}

func (s *Store) index(ctx context.Context, id string, stamp SourceStamp, chapters []IndexedChapter, full bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var existing SourceStamp
	var indexedAt int64
	err = tx.QueryRowContext(ctx, "SELECT source_mtime,source_size,indexed_at FROM chapter_index_meta WHERE doc_id=?", id).
		Scan(&existing.MTime, &existing.Size, &indexedAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	sameSource := err == nil && existing == stamp
	if sameSource && indexedAt > 0 {
		if full || len(chapters) != 1 || !slices.ContainsFunc(chapters[0].Blocks, func(b BlockText) bool { return b.Text != "" }) {
			return nil
		}
		// OCR can populate a previously empty page. A partial write below
		// also schedules the other pages for the next full-book search.
		var populated bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM chapter_blocks
			WHERE doc_id=? AND chapter_href=? AND text<>'')`, id, chapters[0].Href).Scan(&populated)
		if err != nil || populated {
			return err
		}
	}

	deleteFilter := " WHERE doc_id=?"
	args := []any{id}
	if sameSource && !full {
		deleteFilter += " AND chapter_href=?"
		args = append(args, chapters[0].Href)
	}
	for _, table := range []string{"chapter_blocks", "chapter_fts"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+deleteFilter, args...); err != nil {
			return err
		}
	}
	blocks, err := tx.PrepareContext(ctx, "INSERT INTO chapter_blocks VALUES(?,?,?,?,?)")
	if err != nil {
		return err
	}
	defer blocks.Close()
	fts, err := tx.PrepareContext(ctx, "INSERT INTO chapter_fts VALUES(?,?,?,?)")
	if err != nil {
		return err
	}
	defer fts.Close()
	for _, chapter := range chapters {
		for _, block := range chapter.Blocks {
			if _, err := blocks.ExecContext(ctx, id, chapter.Href, chapter.Title, block.BlockID, block.Text); err != nil {
				return err
			}
			if _, err := fts.ExecContext(ctx, id, chapter.Href, block.BlockID, block.Text); err != nil {
				return err
			}
		}
	}

	// A zero timestamp records the fingerprint of a partial chapter index.
	indexedAt = 0
	if full {
		indexedAt = time.Now().UnixMilli()
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO chapter_index_meta VALUES(?,?,?,?) ON CONFLICT(doc_id)
	DO UPDATE SET source_mtime=excluded.source_mtime,source_size=excluded.source_size,indexed_at=excluded.indexed_at`,
		id, stamp.MTime, stamp.Size, indexedAt); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Search(ctx context.Context, id, href, query string) ([]SearchMatch, bool, error) {
	matches := []SearchMatch{}
	query = strings.TrimSpace(query)
	if query == "" || strings.ContainsRune(query, 0) {
		return matches, false, nil
	}
	sqlQuery := `SELECT b.chapter_href,b.chapter_title,b.block_id,b.text FROM chapter_blocks b WHERE b.doc_id=? AND b.text LIKE ? ESCAPE '\'`
	args := []any{id, "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(query) + "%"}
	order := "b.rowid"
	if utf8.RuneCountInString(query) >= 3 {
		sqlQuery = `SELECT b.chapter_href,b.chapter_title,b.block_id,b.text
		FROM chapter_fts JOIN chapter_blocks b ON b.doc_id=chapter_fts.doc_id
		AND b.chapter_href=chapter_fts.chapter_href AND b.block_id=chapter_fts.block_id
		WHERE b.doc_id=? AND chapter_fts MATCH ?`
		args[1] = `"` + strings.ReplaceAll(query, `"`, `""`) + `"`
		order = "rank,b.rowid"
	}
	if href != "" {
		sqlQuery += " AND b.chapter_href=?"
		args = append(args, href)
	}
	rows, err := s.db.QueryContext(ctx, sqlQuery+" ORDER BY "+order+" LIMIT 101", args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var m SearchMatch
		var content string
		if err := rows.Scan(&m.ChapterHref, &m.ChapterTitle, &m.BlockID, &content); err != nil {
			return nil, false, err
		}
		m.Snippet = searchSnippet(content, query)
		matches = append(matches, m)
	}
	truncated := len(matches) > 100
	if truncated {
		matches = matches[:100]
	}
	return matches, truncated, rows.Err()
}

func searchSnippet(content, query string) string {
	lower := strings.ToLower(content)
	index := strings.Index(lower, strings.ToLower(query))
	position := 0
	if index >= 0 {
		position = utf8.RuneCountInString(lower[:index])
	}
	text := []rune(content)
	start := max(0, position-42)
	end := min(len(text), max(start+110, position+min(utf8.RuneCountInString(query), 100)+42))
	snippet := strings.TrimSpace(string(text[start:end]))
	if start > 0 {
		snippet = "…" + snippet
	}
	if end < len(text) {
		snippet += "…"
	}
	return snippet
}
