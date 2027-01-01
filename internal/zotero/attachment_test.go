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

func attachmentDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, dbName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(`
		CREATE TABLE items(itemID INTEGER PRIMARY KEY, key TEXT, libraryID INTEGER, itemTypeID INTEGER, dateModified TEXT);
		CREATE TABLE itemTypes(itemTypeID INTEGER, typeName TEXT);
		CREATE TABLE itemAttachments(itemID INTEGER, parentItemID INTEGER, contentType TEXT, path TEXT);
		CREATE TABLE deletedItems(itemID INTEGER);
		CREATE TABLE fields(fieldID INTEGER, fieldName TEXT);
		CREATE TABLE itemData(itemID INTEGER, fieldID INTEGER, valueID INTEGER);
		CREATE TABLE itemDataValues(valueID INTEGER, value TEXT);
		CREATE TABLE itemCreators(itemID INTEGER, creatorID INTEGER, creatorTypeID INTEGER, orderIndex INTEGER);
		CREATE TABLE creatorTypes(creatorTypeID INTEGER, creatorType TEXT);
		CREATE TABLE creators(creatorID INTEGER, firstName TEXT, lastName TEXT);
		INSERT INTO itemTypes VALUES(1,'attachment');`)
	if err != nil {
		t.Fatal(err)
	}
	return db, dir
}

func TestCatalogAttachmentName(t *testing.T) {
	db, dir := attachmentDB(t)
	t.Setenv("AGY_SIDEREAD_ZOTERO_LINKED_DIR", dir)
	paths := []string{
		`C:\Users\Alice\book.pdf`, `\\server\share\book.pdf`, `C:/Users/Alice\book.pdf`,
		`storage:folder\book.pdf`, `attachments:C:book.pdf`,
	}
	for i, raw := range paths {
		if _, err := db.Exec(`INSERT INTO items VALUES(?1,?1,1,1,'');
			INSERT INTO itemAttachments VALUES(?1,NULL,'application/pdf',?2)`, i+1, raw); err != nil {
			t.Fatal(err)
		}
	}
	books, err := readBooks(t.Context(), db, dir)
	if err != nil || len(books) != len(paths) {
		t.Fatalf("books=%d err=%v", len(books), err)
	}
	for _, b := range books {
		if b.FilePath != "book.pdf" || b.Title != "book" {
			t.Errorf("filename=%q title=%q", b.FilePath, b.Title)
		}
	}
}

func TestAttachmentPathRejectsDot(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct{ key, raw string }{
		{".", "storage:book.pdf"}, {"KEY", "storage:."}, {"KEY", "attachments:."}, {"KEY", "."},
		{"./.", "attachments:book.pdf"}, {"KEY", "storage:./."}, {"KEY", "attachments:./."}, {"KEY", "./."},
	} {
		if path := attachmentPath(dir, tc.key, tc.raw, &dir); path != "" {
			t.Errorf("attachmentPath(%q, %q) = %q", tc.key, tc.raw, path)
		}
	}
}
