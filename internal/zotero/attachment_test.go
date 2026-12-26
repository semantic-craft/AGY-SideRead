package zotero

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAttachmentReadOnly(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, dbName)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`
 PRAGMA journal_mode=WAL;
 CREATE TABLE items(itemID INTEGER PRIMARY KEY,key TEXT);
 CREATE TABLE itemAttachments(itemID INTEGER,parentItemID INTEGER,contentType TEXT,path TEXT);
 CREATE TABLE deletedItems(itemID INTEGER);
 INSERT INTO items VALUES(1,'PARENT'),(2,'PAPER'),(3,'DOUBLE'),(4,'DOUBLE'),(5,'GONE');
 INSERT INTO itemAttachments VALUES(2,1,'application/pdf','storage:paper.pdf'),
 (3,NULL,'','a.pdf'),(4,NULL,'','b.pdf'),(5,NULL,'','gone.pdf');
 INSERT INTO deletedItems VALUES(5);`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LookupAttachment(t.Context(), dir, "PAPER"); err == nil {
		t.Fatal("ignored live WAL")
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	b, err := LookupAttachment(t.Context(), dir, "PAPER")
	if err != nil || b.ItemKey() != "PARENT" || b.SourcePath != filepath.Join(dir, "storage", "PAPER", "paper.pdf") {
		t.Fatal(b, err)
	}
	for key, want := range map[string]error{"DOUBLE": ErrAmbiguousAttachment, "PARENT": sql.ErrNoRows, "GONE": sql.ErrNoRows} {
		if _, err := LookupAttachment(t.Context(), dir, key); !errors.Is(err, want) {
			t.Fatal(key, err)
		}
	}
	after, err := os.Stat(path)
	if err != nil || after.ModTime() != before.ModTime() || after.Size() != before.Size() {
		t.Fatal("modified database", err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatal("unexpected SQLite sidecars", files, err)
	}
}
