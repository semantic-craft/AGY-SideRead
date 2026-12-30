package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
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

// Keep v2 index rows intact. Only aliases need a persistent source mapping.
const pdfIndexSchema = `
CREATE TABLE IF NOT EXISTS pdf_index_sources (
	doc_id TEXT PRIMARY KEY REFERENCES chapter_index_meta(doc_id) ON DELETE CASCADE,
	source_key TEXT NOT NULL
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS pdf_indexes_by_source ON pdf_index_sources(source_key);`

// Local PDFs use their OCR key as the document ID. A legacy attachment
// without a verified mapping will miss once, then rebuild under its own ID.
const indexSource = `COALESCE((SELECT source_key FROM pdf_index_sources WHERE doc_id=m.doc_id),m.doc_id)`

func invalidatePDFIndexes(ctx context.Context, tx *sql.Tx, key string, stamp SourceStamp) error {
	query := `UPDATE chapter_index_meta AS m SET indexed_at=0
		WHERE indexed_at>0 AND source_mtime=?1 AND source_size IN (?2,?3)
		AND ` + indexSource + `=?4`
	// Limit the update to candidate IDs. The scan fallback keeps the same
	// source and version checks, even for files with identical timestamps.
	if os.Getenv("SIDEREAD_NO_OCR_INDEX_LOOKUP") != "1" {
		query += `
		AND m.doc_id IN (SELECT ?4 UNION ALL SELECT doc_id FROM pdf_index_sources WHERE source_key=?4)`
	}
	_, err := tx.ExecContext(ctx, query, stamp.MTime, stamp.Size, -stamp.Size, key)
	return err
}

// BookIndex binds the document that owns the search results to the file
// they came from. Document IDs still scope progress, highlights and cards.
type BookIndex struct {
	store     *Store
	id        string
	sourceKey string
	stamp     SourceStamp
}

func (s *Store) Index(id string, stamp SourceStamp) BookIndex {
	return BookIndex{store: s, id: id, sourceKey: id, stamp: stamp}
}

// PDFIndex uses the same source key as the per-page OCR cache. Preserve the
// existing engine marker in SQLite without changing the file's actual stamp.
func (s *Store) PDFIndex(id, sourceKey string, stamp SourceStamp, engine string) BookIndex {
	if engine == "darkline" && stamp.Size > 0 {
		stamp.Size = -stamp.Size
	}
	return BookIndex{store: s, id: id, sourceKey: sourceKey, stamp: stamp}
}

type indexQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (idx BookIndex) state(ctx context.Context, q indexQuerier) (same, ready bool, err error) {
	source := indexSource
	if idx.store.legacyIndex {
		// A v1/v2 reader can verify direct IDs without creating any tables.
		source = "m.doc_id"
	}
	var indexedAt int64
	err = q.QueryRowContext(ctx, `SELECT indexed_at FROM chapter_index_meta AS m
		WHERE doc_id=? AND source_mtime=? AND source_size=? AND `+source+`=?`,
		idx.id, idx.stamp.MTime, idx.stamp.Size, idx.sourceKey).Scan(&indexedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	return err == nil, indexedAt > 0, err
}

func (idx BookIndex) Ready(ctx context.Context) (bool, error) {
	_, ready, err := idx.state(ctx, idx.store.db)
	return ready, err
}

func (idx BookIndex) IndexChapter(ctx context.Context, chapter IndexedChapter) error {
	return idx.index(ctx, []IndexedChapter{chapter}, false)
}

func (idx BookIndex) IndexBook(ctx context.Context, chapters []IndexedChapter) error {
	return idx.index(ctx, chapters, true)
}

func (idx BookIndex) index(ctx context.Context, chapters []IndexedChapter, full bool) error {
	id, stamp := idx.id, idx.stamp
	tx, err := idx.store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	sameSource, ready, err := idx.state(ctx, tx)
	if err != nil {
		return err
	}
	if ready {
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
	// Blocks and FTS rows are written together. Avoid scanning unindexed
	// FTS columns on a first insert into this document or chapter.
	deleted, err := tx.ExecContext(ctx, "DELETE FROM chapter_blocks"+deleteFilter, args...)
	if err != nil {
		return err
	}
	if n, err := deleted.RowsAffected(); err != nil || n != 0 || !sqliteTuning() {
		if _, err := tx.ExecContext(ctx, "DELETE FROM chapter_fts"+deleteFilter, args...); err != nil {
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
	var indexedAt int64
	if full {
		indexedAt = time.Now().UnixMilli()
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO chapter_index_meta VALUES(?,?,?,?) ON CONFLICT(doc_id)
	DO UPDATE SET source_mtime=excluded.source_mtime,source_size=excluded.source_size,indexed_at=excluded.indexed_at`,
		id, stamp.MTime, stamp.Size, indexedAt); err != nil {
		return err
	}
	if !sameSource {
		if idx.sourceKey != id {
			_, err = tx.ExecContext(ctx, `INSERT INTO pdf_index_sources(doc_id,source_key) VALUES(?,?)
				ON CONFLICT(doc_id) DO UPDATE SET source_key=excluded.source_key`, id, idx.sourceKey)
		} else {
			_, err = tx.ExecContext(ctx, "DELETE FROM pdf_index_sources WHERE doc_id=?", id)
		}
		if err != nil {
			return err
		}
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
