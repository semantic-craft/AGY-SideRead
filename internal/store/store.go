package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	db          database
	readOnly    bool
	legacyIndex bool // opened read-only before the v3 source mapping exists
}

type database interface {
	cardQuerier
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	Exec(string, ...any) (sql.Result, error)
	QueryRow(string, ...any) *sql.Row
	Conn(context.Context) (*sql.Conn, error)
	Close() error
}

// CapSessionProcs is only for a dedicated MCP process, never a batch command.
func CapSessionProcs() {
	if _, explicit := os.LookupEnv("GOMAXPROCS"); !explicit && os.Getenv("SIDEREAD_NO_GOMAXPROCS_CAP") != "1" {
		runtime.GOMAXPROCS(min(runtime.NumCPU(), 2))
	}
}

// Defer even sql.Open (and its pool goroutine) until the first SQL operation,
// including direct app calls and OCR lookups outside MCP tool middleware.
func OpenSession(dir string) (*Store, error) {
	if os.Getenv("SIDEREAD_NO_LAZY_STORE") == "1" {
		return Open(dir)
	}
	return &Store{db: &sessionDB{dir: dir}}, nil
}

type sessionDB struct {
	once sync.Once
	dir  string
	db   database
}

func (d *sessionDB) get() database {
	d.once.Do(func() {
		s, err := Open(d.dir)
		if err != nil {
			d.db = sql.OpenDB(openFailure{err})
		} else {
			d.db = s.db
		}
	})
	if d.db == nil {
		// Close won the race before first use.
		db := sql.OpenDB(openFailure{sql.ErrConnDone})
		db.Close()
		return db
	}
	return d.db
}

// Preserve the original open error even for QueryRow, which defers it to Scan.
type openFailure struct{ err error }

func (f openFailure) Connect(context.Context) (driver.Conn, error) { return nil, f.err }
func (f openFailure) Driver() driver.Driver                        { return nil }

func (d *sessionDB) Close() error {
	d.once.Do(func() {})
	if d.db == nil {
		return nil
	}
	return d.db.Close()
}

func (d *sessionDB) QueryRowContext(ctx context.Context, q string, a ...any) *sql.Row {
	return d.get().QueryRowContext(ctx, q, a...)
}
func (d *sessionDB) QueryContext(ctx context.Context, q string, a ...any) (*sql.Rows, error) {
	return d.get().QueryContext(ctx, q, a...)
}
func (d *sessionDB) ExecContext(ctx context.Context, q string, a ...any) (sql.Result, error) {
	return d.get().ExecContext(ctx, q, a...)
}
func (d *sessionDB) BeginTx(ctx context.Context, o *sql.TxOptions) (*sql.Tx, error) {
	return d.get().BeginTx(ctx, o)
}
func (d *sessionDB) Exec(q string, a ...any) (sql.Result, error) { return d.get().Exec(q, a...) }
func (d *sessionDB) QueryRow(q string, a ...any) *sql.Row        { return d.get().QueryRow(q, a...) }
func (d *sessionDB) Conn(ctx context.Context) (*sql.Conn, error) { return d.get().Conn(ctx) }

type SourceStamp struct {
	MTime int64
	Size  int64
}

func Stamp(path string) (SourceStamp, error) {
	info, err := os.Stat(path)
	if err != nil {
		return SourceStamp{}, err
	}
	if !info.Mode().IsRegular() {
		return SourceStamp{}, fmt.Errorf("not a regular file: %s", path)
	}
	return SourceStamp{info.ModTime().UnixNano(), info.Size()}, nil
}

const (
	schemaVersion       = 4
	readOnlyInitTimeout = 2 * time.Second
)

var (
	ErrNotInitialized = errors.New("reader database is not initialized")
	ErrInvalidInput   = errors.New("invalid input")
)

const schema = `
CREATE TABLE IF NOT EXISTS recent_docs (
	doc_id TEXT PRIMARY KEY, kind TEXT NOT NULL, source_path TEXT NOT NULL,
	title TEXT NOT NULL, authors TEXT NOT NULL, parent_item_key TEXT NOT NULL,
	attachment_key TEXT NOT NULL, last_opened_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS reading_progress (
	doc_id TEXT PRIMARY KEY, chapter_href TEXT NOT NULL, spine_index INTEGER NOT NULL,
	block_id TEXT NOT NULL, offset_ratio REAL NOT NULL, percent REAL NOT NULL, updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS highlights (
	id TEXT PRIMARY KEY, doc_id TEXT NOT NULL, item_key TEXT NOT NULL, chapter_href TEXT NOT NULL,
	block_id TEXT NOT NULL, exact TEXT NOT NULL, prefix TEXT NOT NULL, suffix TEXT NOT NULL,
	color TEXT NOT NULL, note TEXT NOT NULL, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS highlights_doc_chapter ON highlights(doc_id, chapter_href);
CREATE TABLE IF NOT EXISTS prefs (
	key TEXT PRIMARY KEY, value_json TEXT NOT NULL, updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS cover_cache (
	doc_id TEXT PRIMARY KEY, source_mtime INTEGER NOT NULL, source_size INTEGER NOT NULL, data_uri TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS chapter_index_meta (
	doc_id TEXT PRIMARY KEY, source_mtime INTEGER NOT NULL, source_size INTEGER NOT NULL, indexed_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS chapter_blocks (
	doc_id TEXT NOT NULL, chapter_href TEXT NOT NULL, chapter_title TEXT NOT NULL,
	block_id TEXT NOT NULL, text TEXT NOT NULL, PRIMARY KEY(doc_id, chapter_href, block_id)
);
CREATE VIRTUAL TABLE IF NOT EXISTS chapter_fts USING fts5(
	doc_id UNINDEXED, chapter_href UNINDEXED, block_id UNINDEXED, text, tokenize='trigram'
);
CREATE TABLE IF NOT EXISTS cards (
	id TEXT PRIMARY KEY,
	doc_id TEXT NOT NULL,
	item_key TEXT NOT NULL,
	board_id TEXT NOT NULL,
	group_id TEXT NOT NULL,
	sort_order INTEGER NOT NULL,
	role TEXT NOT NULL,
	color TEXT NOT NULL,
	title TEXT NOT NULL,
	body_markdown TEXT NOT NULL,
	source_origin TEXT NOT NULL,
	pin_json TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS cards_doc_sort ON cards(doc_id, sort_order, created_at);
CREATE INDEX IF NOT EXISTS cards_board_sort ON cards(board_id, sort_order, created_at);
CREATE TABLE IF NOT EXISTS card_anchors (
	card_id TEXT NOT NULL REFERENCES cards(id) ON DELETE CASCADE,
	position INTEGER NOT NULL,
	id TEXT NOT NULL,
	doc_id TEXT NOT NULL,
	chapter_href TEXT NOT NULL,
	kind TEXT NOT NULL,
	start_block_id TEXT NOT NULL,
	end_block_id TEXT NOT NULL,
	exact TEXT NOT NULL,
	prefix TEXT NOT NULL,
	suffix TEXT NOT NULL,
	page_index INTEGER NOT NULL,
	page_label TEXT NOT NULL,
	rects_json TEXT NOT NULL,
	crop_asset_href TEXT NOT NULL,
	PRIMARY KEY(card_id, position)
);
CREATE INDEX IF NOT EXISTS card_anchors_doc_chapter ON card_anchors(doc_id, chapter_href);
CREATE TABLE IF NOT EXISTS doc_reader_state (
	doc_id TEXT PRIMARY KEY,
	pdf_mode TEXT NOT NULL,
	context_window INTEGER NOT NULL,
	highlight_squeeze INTEGER NOT NULL,
	folds_json TEXT NOT NULL,
	dog_ears_json TEXT NOT NULL,
	groups_json TEXT NOT NULL,
	updated_at INTEGER NOT NULL
);
`

func sqliteTuning() bool { return os.Getenv("SIDEREAD_NO_SQLITE_TUNING") != "1" }

func sqliteDSN(dsn url.URL) string {
	if sqliteTuning() {
		dsn.RawQuery += "&_pragma=synchronous(NORMAL)&_pragma=cache_size(-1024)&_pragma=journal_size_limit(4194304)&_pragma=temp_store(MEMORY)"
	}
	return dsn.String()
}

func Open(dir string) (*Store, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "sideread.sqlite")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDONLY, 0600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: "_pragma=busy_timeout(15000)&_pragma=foreign_keys(ON)"}
	db, err := sql.Open("sqlite", sqliteDSN(dsn))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	// Also upgrade existing v4 stores without changing the on-disk version.
	err = ensureSchema(db)
	if err == nil && sqliteTuning() {
		_, err = db.Exec(`CREATE INDEX IF NOT EXISTS cards_global_pin ON cards(id) WHERE ` + globalPinPredicate)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func OpenReadOnly(dir string) (*Store, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "sideread.sqlite")
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("open read-only reader database: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("reader database is not a regular file: %s", path)
	}
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=query_only(ON)&_pragma=busy_timeout(15000)"}
	deadline := time.Now().Add(readOnlyInitTimeout)
	var lastErr error
	for {
		db, err := sql.Open("sqlite", sqliteDSN(dsn))
		if err != nil {
			return nil, err
		}
		db.SetMaxOpenConns(1)
		var version int
		err = db.QueryRow("PRAGMA user_version").Scan(&version)
		if err == nil && version >= 1 {
			return &Store{db: db, readOnly: true, legacyIndex: version < 3}, nil
		}
		db.Close()
		if err != nil {
			lastErr = err
		} else {
			lastErr = ErrNotInitialized
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("open read-only reader database: %w", lastErr)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func isSQLiteBusy(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "sqlite_busy") || strings.Contains(msg, "database is locked") || strings.Contains(msg, "database table is locked")
}

func ensureWAL(ctx context.Context, conn *sql.Conn) error {
	deadline := time.Now().Add(15 * time.Second)
	backoff := 2 * time.Millisecond
	for {
		var mode string
		err := conn.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode)
		if err == nil && strings.EqualFold(mode, "wal") {
			return nil
		}
		if err == nil {
			err = conn.QueryRowContext(ctx, "PRAGMA journal_mode = WAL").Scan(&mode)
			if err == nil && strings.EqualFold(mode, "wal") {
				return nil
			}
			if err == nil {
				return fmt.Errorf("enable WAL journal mode: got %q", mode)
			}
		}
		if !isSQLiteBusy(err) || time.Now().After(deadline) {
			return fmt.Errorf("enable WAL journal mode: %w", err)
		}
		time.Sleep(backoff)
		if backoff < 25*time.Millisecond {
			backoff = min(25*time.Millisecond, backoff*2)
		}
	}
}

func queryUserVersion(ctx context.Context, conn *sql.Conn) (int, error) {
	deadline := time.Now().Add(15 * time.Second)
	backoff := 2 * time.Millisecond
	for {
		var version int
		err := conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version)
		if err == nil {
			return version, nil
		}
		if !isSQLiteBusy(err) || time.Now().After(deadline) {
			return 0, fmt.Errorf("read reader database version: %w", err)
		}
		time.Sleep(backoff)
		if backoff < 25*time.Millisecond {
			backoff = min(25*time.Millisecond, backoff*2)
		}
	}
}

func ensureSchema(db *sql.DB) error {
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire schema connection: %w", err)
	}
	defer conn.Close()

	// Configure WAL explicitly outside the DSN so concurrent opens on a brand-new
	// 0-byte database retry PRAGMA journal_mode's SHARED->EXCLUSIVE upgrade cleanly
	// instead of deadlocking inside sql.Open before BEGIN IMMEDIATE runs.
	if err := ensureWAL(ctx, conn); err != nil {
		return err
	}
	version, err := queryUserVersion(ctx, conn)
	if err != nil {
		return err
	}
	if version >= schemaVersion {
		return nil
	}

	// BEGIN IMMEDIATE serializes concurrent upgraders via busy_timeout instead of failing a deferred read->write upgrade.
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("begin schema migration: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		}
	}()

	if err := conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read reader database version: %w", err)
	}
	if version < 1 {
		if _, err := conn.ExecContext(ctx, schema); err != nil {
			return fmt.Errorf("initialize reader database: %w", err)
		}
		if err := migrateHighlightsToCards(ctx, conn); err != nil {
			return fmt.Errorf("migrate highlights to cards: %w", err)
		}
	}
	if version < 2 {
		if _, err := conn.ExecContext(ctx, pdfOCRSchema); err != nil {
			return fmt.Errorf("create PDF OCR cache: %w", err)
		}
		if version >= 1 {
			// Reflow changes block IDs even when the source stamp is unchanged.
			if _, err := conn.ExecContext(ctx, `DELETE FROM chapter_index_meta;
				DELETE FROM chapter_blocks; DELETE FROM chapter_fts;`); err != nil {
				return fmt.Errorf("invalidate v1 search index: %w", err)
			}
		}
	}
	if version < 3 {
		if _, err := conn.ExecContext(ctx, pdfIndexSchema); err != nil {
			return fmt.Errorf("create PDF index source links: %w", err)
		}
	}
	if version < 4 {
		if _, err := conn.ExecContext(ctx, noteDraftSchema); err != nil {
			return fmt.Errorf("create note drafts: %w", err)
		}
	}
	if version < schemaVersion {
		if _, err := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
			return fmt.Errorf("set reader database version: %w", err)
		}
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return fmt.Errorf("commit schema migration: %w", err)
	}
	committed = true
	return nil
}

func (s *Store) Close() error { return s.db.Close() }

type RecentDoc struct {
	DocID, Kind, SourcePath, Title, Authors, ParentItemKey, AttachmentKey string
	LastOpenedAt                                                          int64
}

const recentColumns = "doc_id,kind,source_path,title,authors,parent_item_key,attachment_key,last_opened_at"

func (s *Store) TouchDoc(ctx context.Context, d RecentDoc) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO recent_docs(`+recentColumns+`) VALUES(?,?,?,?,?,?,?,MAX(?,COALESCE((SELECT MAX(last_opened_at)+1 FROM recent_docs),0)))
	ON CONFLICT(doc_id) DO UPDATE SET kind=excluded.kind,source_path=excluded.source_path,title=excluded.title,
	authors=excluded.authors,parent_item_key=excluded.parent_item_key,attachment_key=excluded.attachment_key,
	last_opened_at=excluded.last_opened_at`, d.DocID, d.Kind, d.SourcePath, d.Title, d.Authors, d.ParentItemKey, d.AttachmentKey, time.Now().UnixMilli())
	return err
}

func (s *Store) Recent(ctx context.Context) ([]RecentDoc, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+recentColumns+" FROM recent_docs ORDER BY last_opened_at DESC, rowid DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	docs := []RecentDoc{}
	for rows.Next() {
		var d RecentDoc
		if err := rows.Scan(&d.DocID, &d.Kind, &d.SourcePath, &d.Title, &d.Authors, &d.ParentItemKey, &d.AttachmentKey, &d.LastOpenedAt); err != nil {
			return nil, err
		}
		docs = append(docs, d)
	}
	return docs, rows.Err()
}

func (s *Store) Document(ctx context.Context, id string) (RecentDoc, error) {
	var d RecentDoc
	err := s.db.QueryRowContext(ctx, "SELECT "+recentColumns+" FROM recent_docs WHERE doc_id=?", id).
		Scan(&d.DocID, &d.Kind, &d.SourcePath, &d.Title, &d.Authors, &d.ParentItemKey, &d.AttachmentKey, &d.LastOpenedAt)
	return d, err
}

type ReadingProgress struct {
	DocID       string  `json:"docId"`
	ChapterHref string  `json:"chapterHref"`
	SpineIndex  int     `json:"spineIndex"`
	BlockID     string  `json:"blockId"`
	OffsetRatio float64 `json:"offsetRatio"`
	Percent     float64 `json:"percent"`
	UpdatedAt   int64   `json:"updatedAt,omitempty"`
}

func (s *Store) SaveProgress(ctx context.Context, p ReadingProgress) error {
	if p.DocID == "" || p.ChapterHref == "" || p.SpineIndex < 0 ||
		math.IsNaN(p.OffsetRatio) || math.IsInf(p.OffsetRatio, 0) || p.OffsetRatio < 0 || p.OffsetRatio > 1 ||
		math.IsNaN(p.Percent) || math.IsInf(p.Percent, 0) || p.Percent < 0 || p.Percent > 100 || p.UpdatedAt < 0 {
		return fmt.Errorf("%w: invalid reading progress", ErrInvalidInput)
	}
	if p.UpdatedAt == 0 {
		p.UpdatedAt = time.Now().UnixMilli()
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO reading_progress VALUES(?,?,?,?,?,?,?)
	ON CONFLICT(doc_id) DO UPDATE SET chapter_href=excluded.chapter_href,spine_index=excluded.spine_index,
	block_id=excluded.block_id,offset_ratio=excluded.offset_ratio,percent=excluded.percent,updated_at=excluded.updated_at
	WHERE excluded.updated_at >= reading_progress.updated_at`,
		p.DocID, p.ChapterHref, p.SpineIndex, p.BlockID, p.OffsetRatio, p.Percent, p.UpdatedAt)
	return err
}

func (s *Store) Progress(ctx context.Context, id string) (ReadingProgress, error) {
	p := ReadingProgress{DocID: id}
	err := s.db.QueryRowContext(ctx, `SELECT chapter_href,spine_index,block_id,offset_ratio,percent,updated_at
	FROM reading_progress WHERE doc_id=?`, id).Scan(&p.ChapterHref, &p.SpineIndex, &p.BlockID, &p.OffsetRatio, &p.Percent, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return p, err
}

func (s *Store) AllProgress(ctx context.Context) (map[string]ReadingProgress, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT doc_id,percent,updated_at FROM reading_progress")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]ReadingProgress)
	for rows.Next() {
		var p ReadingProgress
		if err := rows.Scan(&p.DocID, &p.Percent, &p.UpdatedAt); err != nil {
			return nil, err
		}
		result[p.DocID] = p
	}
	return result, rows.Err()
}

type ReaderPrefs struct {
	FontFamily string  `json:"fontFamily"`
	FontSize   int     `json:"fontSize"`
	LineHeight float64 `json:"lineHeight"`
	ThemeMode  string  `json:"themeMode"`
}

func (s *Store) Prefs(ctx context.Context) (ReaderPrefs, error) {
	prefs := ReaderPrefs{"serif", 15, 1.82, "host"}
	var data []byte
	err := s.db.QueryRowContext(ctx, "SELECT value_json FROM prefs WHERE key='reader'").Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return prefs, nil
	}
	if err != nil {
		return prefs, err
	}
	err = json.Unmarshal(data, &prefs)
	return prefs, err
}

func (s *Store) SavePrefs(ctx context.Context, prefs ReaderPrefs) error {
	if (prefs.FontFamily != "serif" && prefs.FontFamily != "sans") || prefs.FontSize < 13 || prefs.FontSize > 20 ||
		math.IsNaN(prefs.LineHeight) || math.IsInf(prefs.LineHeight, 0) || prefs.LineHeight < 1.5 || prefs.LineHeight > 2 ||
		(prefs.ThemeMode != "host" && prefs.ThemeMode != "light" && prefs.ThemeMode != "dark") {
		return fmt.Errorf("%w: invalid reader preferences", ErrInvalidInput)
	}
	data, err := json.Marshal(prefs)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO prefs VALUES('reader',?,?)
	ON CONFLICT(key) DO UPDATE SET value_json=excluded.value_json,updated_at=excluded.updated_at`, string(data), time.Now().UnixMilli())
	return err
}

func (s *Store) Cover(ctx context.Context, id string, stamp SourceStamp) (string, bool, error) {
	var uri string
	err := s.db.QueryRowContext(ctx, `SELECT data_uri FROM cover_cache WHERE doc_id=? AND source_mtime=? AND source_size=?`,
		id, stamp.MTime, stamp.Size).Scan(&uri)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return uri, err == nil, err
}

func (s *Store) SaveCover(ctx context.Context, id string, stamp SourceStamp, uri string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO cover_cache VALUES(?,?,?,?)
	ON CONFLICT(doc_id) DO UPDATE SET source_mtime=excluded.source_mtime,source_size=excluded.source_size,data_uri=excluded.data_uri`,
		id, stamp.MTime, stamp.Size, uri)
	return err
}
