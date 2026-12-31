package zotero

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	_ "modernc.org/sqlite"
)

const (
	dbName            = "zotero.sqlite"
	staleReaderMaxAge = 10 * time.Minute
)

type fileState struct {
	MTime  int64
	Size   int64
	Exists bool
}

type sourceState [2]fileState

var errSourceChanged = errors.New("Zotero database changed while taking a snapshot")

type Library struct {
	dir, cacheDir       string
	mu                  sync.Mutex
	workspace, snapshot string
	state               sourceState
	catalog             *Catalog
}

func New(dir, dataDir string) *Library {
	return &Library{dir: dir, cacheDir: filepath.Join(dataDir, "zotero-cache")}
}

func (l *Library) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.workspace == "" {
		return nil
	}
	err := os.RemoveAll(l.workspace)
	l.workspace, l.snapshot, l.catalog = "", "", nil
	return err
}

func (l *Library) Load(ctx context.Context) (*Catalog, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.loadLocked(ctx)
}

func (l *Library) loadLocked(ctx context.Context) (*Catalog, error) {
	for range 4 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		state, err := l.sourceState()
		if err != nil {
			return nil, err
		}
		if l.catalog != nil && l.state == state {
			return l.catalog, nil
		}
		path, catalog, err := l.refresh(ctx, state)
		if errors.Is(err, errSourceChanged) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if l.snapshot != "" {
			os.RemoveAll(l.snapshot)
		}
		l.snapshot, l.state, l.catalog = path, state, catalog
		return catalog, nil
	}
	return nil, errSourceChanged
}

func (l *Library) Annotations(ctx context.Context, attachmentKey string) ([]AnnotationItem, error) {
	if attachmentKey == "" {
		return []AnnotationItem{}, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, err := l.loadLocked(ctx); err != nil {
		return nil, err
	}
	db, err := openSnapshotDB(l.snapshot)
	if err != nil {
		return nil, err
	}
	items, err := readAnnotations(ctx, db, attachmentKey)
	closeErr := db.Close()
	if err != nil || closeErr != nil {
		return nil, fmt.Errorf("read Zotero annotations: %w", errors.Join(err, closeErr))
	}
	return items, nil
}

func (l *Library) sourceState() (sourceState, error) {
	var state sourceState
	for i, suffix := range []string{"", "-wal"} {
		info, err := os.Stat(filepath.Join(l.dir, dbName+suffix))
		if i != 0 && os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return state, err
		}
		state[i] = fileState{info.ModTime().UnixNano(), info.Size(), true}
	}
	return state, nil
}

func (l *Library) refresh(ctx context.Context, state sourceState) (string, *Catalog, error) {
	if l.workspace == "" {
		if err := os.MkdirAll(l.cacheDir, 0700); err != nil {
			return "", nil, err
		}
		workspace, err := os.MkdirTemp(l.cacheDir, fmt.Sprintf("reader-%d-*", os.Getpid()))
		if err != nil {
			return "", nil, err
		}
		l.workspace = workspace
	}
	sweepStaleReaders(l.cacheDir, staleReaderMaxAge)
	stage, err := os.MkdirTemp(l.workspace, "staging-")
	if err != nil {
		return "", nil, err
	}
	defer os.RemoveAll(stage)
	if err := l.copySnapshot(stage, state); err != nil {
		return "", nil, err
	}

	// SQLite must only map and lock the private copy of the WAL index.
	db, err := openSnapshotDB(stage)
	if err != nil {
		return "", nil, err
	}
	catalog, err := readCatalog(ctx, db, l.dir)
	closeErr := db.Close()
	if err != nil || closeErr != nil {
		return "", nil, fmt.Errorf("read Zotero snapshot: %w", errors.Join(err, closeErr))
	}
	snapshot := stage + "-ready"
	if err := os.Rename(stage, snapshot); err != nil {
		return "", nil, err
	}
	return snapshot, catalog, nil
}

func (l *Library) copySnapshot(stage string, state sourceState) error {
	for i, suffix := range []string{"", "-wal", "-shm"} {
		if i == 1 && !state[1].Exists {
			continue
		}
		name := dbName + suffix
		if err := copyFile(filepath.Join(l.dir, name), filepath.Join(stage, name)); err != nil {
			if os.IsNotExist(err) && i == 2 {
				continue
			}
			if os.IsNotExist(err) && i == 1 {
				return errSourceChanged
			}
			return err
		}
	}
	after, err := l.sourceState()
	if err != nil {
		return err
	}
	if state != after {
		return errSourceChanged
	}
	return nil
}

func openSnapshotDB(stage string) (*sql.DB, error) {
	path, err := filepath.Abs(filepath.Join(stage, dbName))
	if err != nil {
		return nil, err
	}
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=query_only(ON)"}
	return sql.Open("sqlite", dsn.String())
}

func copyFile(from, to string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	return errors.Join(err, dst.Close())
}

func sweepStaleReaders(cacheDir string, maxAge time.Duration) {
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		return
	}
	now := time.Now()
	selfPID := os.Getpid()
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid, ok := parseReaderPID(entry.Name())
		if !ok || pid == selfPID || !processDead(pid) {
			continue
		}
		info, err := entry.Info()
		if err != nil || now.Sub(info.ModTime()) <= maxAge {
			continue
		}
		_ = os.RemoveAll(filepath.Join(cacheDir, entry.Name()))
	}
}

func parseReaderPID(name string) (int, bool) {
	rest, ok := strings.CutPrefix(name, "reader-")
	if !ok {
		return 0, false
	}
	pidStr, suffix, ok := strings.Cut(rest, "-")
	if !ok || pidStr == "" || suffix == "" {
		return 0, false
	}
	pid, err := strconv.Atoi(pidStr)
	if err != nil || pid <= 0 {
		return 0, false
	}
	return pid, true
}

func processDead(pid int) bool {
	if pid <= 0 || pid == os.Getpid() {
		return false
	}
	// Signal 0 checks existence without delivering a signal; EPERM means the PID is alive.
	return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}
