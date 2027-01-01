package zotero

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func cleanAttachmentName(raw string) string {
	// Metadata can come from a different OS. Never return a directory or drive.
	name := strings.TrimPrefix(strings.TrimPrefix(raw, "storage:"), "attachments:")
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	if len(name) >= 2 && name[1] == ':' {
		name = name[2:]
	}
	return name
}

// LookupAttachment reads only a selected attachment, without creating a snapshot,
// WAL index, or any SideRead state. SQLite immutable mode ignores journals, so
// never use its result if there are pending writes or the source changed.
func LookupAttachment(ctx context.Context, dir, key string) (BookItem, error) {
	var b BookItem
	path, err := filepath.Abs(filepath.Join(dir, dbName))
	if err != nil {
		return b, err
	}
	before, err := quietDatabase(path)
	if err != nil {
		return b, err
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&immutable=1&_pragma=temp_store(MEMORY)"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return b, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `SELECT a.key, COALESCE(p.key,''), COALESCE(att.contentType,''), COALESCE(att.path,'')
 FROM itemAttachments att JOIN items a ON a.itemID=att.itemID
 LEFT JOIN items p ON p.itemID=att.parentItemID
 WHERE a.key=? AND NOT EXISTS(SELECT 1 FROM deletedItems d WHERE d.itemID IN (a.itemID,p.itemID))
 LIMIT 2`, key)
	if err != nil {
		return b, err
	}
	defer rows.Close()
	var mime, pathField string
	for rows.Next() {
		if b.AttachmentKey != "" {
			return BookItem{}, ErrAmbiguousAttachment
		}
		if err := rows.Scan(&b.AttachmentKey, &b.ParentItemKey, &mime, &pathField); err != nil {
			return b, err
		}
	}
	if err := rows.Err(); err != nil {
		return b, err
	}
	after, err := quietDatabase(path)
	if err != nil {
		return b, err
	}
	if !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return b, errSourceChanged
	}
	if b.AttachmentKey == "" {
		return b, sql.ErrNoRows
	}
	b.DocID = "zotero:" + b.AttachmentKey
	if isPDF(mime, pathField) {
		b.Kind = "pdf"
	}
	var base string
	if strings.HasPrefix(pathField, "attachments:") {
		base = linkedBase(dir)
	}
	b.SourcePath = attachmentPath(dir, b.AttachmentKey, pathField, &base)
	return b, nil
}

var ErrAmbiguousAttachment = errors.New("ambiguous Zotero attachment key")

func quietDatabase(path string) (os.FileInfo, error) {
	for _, suffix := range []string{"-wal", "-journal"} {
		info, err := os.Stat(path + suffix)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.Size() > 0 {
			return nil, errors.New("Zotero has an active journal. Close Zotero and retry")
		}
	}
	return os.Stat(path)
}
