package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const pdfOCRSchema = `
CREATE TABLE IF NOT EXISTS pdf_ocr_cache (
	source_key TEXT NOT NULL,
	page_index INTEGER NOT NULL,
	source_mtime INTEGER NOT NULL,
	source_size INTEGER NOT NULL,
	engine TEXT NOT NULL,
	lines_json TEXT NOT NULL,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (source_key, page_index)
);`

type PDFOCRLine struct {
	Text       string     `json:"text"`
	Rect       [4]float64 `json:"rect"` // Normalized x0, y0, x1, y1 from the top left.
	Confidence float64    `json:"confidence,omitempty"`
}

// ReadOnlyOCRCache looks up just the requested page in an existing host store.
// A normal mode=ro connection can create -wal and -shm on a closed WAL database.
type ReadOnlyOCRCache string

func (dir ReadOnlyOCRCache) GetPDFOCRPage(ctx context.Context, key string, stamp SourceStamp, page int) ([]PDFOCRLine, string, bool, error) {
	path, err := filepath.Abs(filepath.Join(string(dir), "sideread.sqlite"))
	if err != nil || dir == "" {
		return nil, "", false, err
	}
	query := "mode=ro"
	if _, err := os.Stat(path + "-wal"); err == nil {
		// A running host may have just recognized this page. Read its committed
		// WAL, never an immutable view that would ignore those rows.
		if _, err := os.Stat(path + "-shm"); err != nil {
			return nil, "", false, err
		}
	} else if errors.Is(err, os.ErrNotExist) {
		query += "&immutable=1"
	} else {
		return nil, "", false, err
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: query}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, "", false, err
	}
	defer db.Close()
	s := Store{db: db, readOnly: true}
	return s.GetPDFOCRPage(ctx, key, stamp, page)
}

func (ReadOnlyOCRCache) PutPDFOCRPage(context.Context, string, SourceStamp, int, string, []PDFOCRLine) error {
	return nil
}

func (s *Store) GetPDFOCRPage(ctx context.Context, sourceKey string, stamp SourceStamp, pageIndex int) ([]PDFOCRLine, string, bool, error) {
	var engine, data string
	err := s.db.QueryRowContext(ctx, `SELECT engine, lines_json FROM pdf_ocr_cache
		WHERE source_key=? AND page_index=? AND source_mtime=? AND source_size=?`,
		sourceKey, pageIndex, stamp.MTime, stamp.Size).Scan(&engine, &data)
	if err != nil {
		// A read-only CLI can open a v1 database before a writer upgrades it.
		if errors.Is(err, sql.ErrNoRows) || strings.Contains(err.Error(), "no such table: pdf_ocr_cache") {
			return nil, "", false, nil
		}
		return nil, "", false, err
	}
	var lines []PDFOCRLine
	if err := json.Unmarshal([]byte(data), &lines); err != nil {
		return nil, "", false, err
	}
	return lines, engine, true, nil
}

func (s *Store) PutPDFOCRPage(ctx context.Context, sourceKey string, stamp SourceStamp, pageIndex int, engine string, lines []PDFOCRLine) error {
	if s.readOnly {
		return nil
	}
	if lines == nil {
		lines = []PDFOCRLine{}
	}
	data, err := json.Marshal(lines)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO pdf_ocr_cache
		(source_key,page_index,source_mtime,source_size,engine,lines_json,updated_at)
		VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(source_key,page_index) DO UPDATE SET
		source_mtime=excluded.source_mtime, source_size=excluded.source_size,
		engine=excluded.engine, lines_json=excluded.lines_json, updated_at=excluded.updated_at`,
		sourceKey, pageIndex, stamp.MTime, stamp.Size, engine, string(data), time.Now().UnixMilli())
	if err == nil && len(lines) > 0 {
		// Newly recognized OCR text invalidates any prior pre-OCR full-book FTS index for this file stamp.
		_, _ = s.db.ExecContext(ctx, `UPDATE chapter_index_meta SET indexed_at=0
			WHERE source_mtime=? AND (source_size=? OR source_size=?) AND indexed_at > 0`, stamp.MTime, stamp.Size, -stamp.Size)
	}
	return err
}
