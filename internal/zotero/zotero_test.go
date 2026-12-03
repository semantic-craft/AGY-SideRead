package zotero

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"testing"

	_ "modernc.org/sqlite"
)

func TestSnapshotCatalog(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	file := filepath.Join(dir, "zotero.sqlite")
	db, err := sql.Open("sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`
		PRAGMA journal_mode = WAL;
		CREATE TABLE items(itemID INTEGER PRIMARY KEY, key TEXT, libraryID INTEGER);
		CREATE TABLE itemAttachments(itemID INTEGER, parentItemID INTEGER, contentType TEXT, path TEXT);
		CREATE TABLE deletedItems(itemID INTEGER);
		CREATE TABLE fields(fieldID INTEGER, fieldName TEXT);
		CREATE TABLE itemData(itemID INTEGER, fieldID INTEGER, valueID INTEGER);
		CREATE TABLE itemDataValues(valueID INTEGER, value TEXT);
		CREATE TABLE itemCreators(itemID INTEGER, creatorID INTEGER, creatorTypeID INTEGER, orderIndex INTEGER);
		CREATE TABLE creatorTypes(creatorTypeID INTEGER, creatorType TEXT);
		CREATE TABLE creators(creatorID INTEGER, firstName TEXT, lastName TEXT);
		CREATE TABLE collections(collectionID INTEGER, collectionName TEXT, parentCollectionID INTEGER, key TEXT);
		CREATE TABLE collectionItems(collectionID INTEGER, itemID INTEGER);
		CREATE TABLE deletedCollections(collectionID INTEGER);
		INSERT INTO items VALUES (1,'PARENT',1),(2,'CN',1),(3,'EN',1),(4,'SOLO',1),
		 (5,'TRASH',1),(6,'CHILD',1),(7,'TRASHATT',1),(8,'ZIP',1);
		INSERT INTO itemAttachments VALUES (2,1,'application/epub+zip','storage:书 中文版.epub'),
		 (3,1,'','/linked/Book Original.EPUB'), (4,NULL,'application/epub+zip','attachments:solo.epub'),
		 (6,5,'application/epub+zip','storage:child.epub'),(7,1,'application/epub+zip','storage:trash.epub'),
		 (8,NULL,'application/zip','storage:archive.zip');
		INSERT INTO deletedItems VALUES(5),(7);
		INSERT INTO fields VALUES (1,'title'),(2,'language');
		INSERT INTO itemData VALUES (1,1,1),(1,2,2);
		INSERT INTO itemDataValues VALUES (1,'A Book'),(2,'zh-CN');
		INSERT INTO creators VALUES (1,'Ada','Lovelace'),(2,'','Example Company');
		INSERT INTO creatorTypes VALUES (1,'author'),(2,'editor');
		INSERT INTO itemCreators VALUES (1,2,2,0),(1,1,1,1);
		INSERT INTO collections VALUES (1,'Root',NULL,'ROOT'),(2,'Branch',1,'BRANCH'),
		 (3,'Empty',NULL,'EMPTY'),(4,'Deleted',NULL,'DELETED'),(5,'Other Branch',1,'OTHER');
		INSERT INTO collectionItems VALUES (1,1),(2,1),(2,4),(4,1),(5,1);
		INSERT INTO deletedCollections VALUES (4);
	`)
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(dir, "linked")
	t.Setenv("AGY_SIDEREAD_ZOTERO_LINKED_DIR", base)
	before := sourceTimes(t, file)
	library := New(dir, t.TempDir())
	t.Cleanup(func() { library.Close() })
	catalog, err := library.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Books) != 3 || len(catalog.Collections) != 1 {
		t.Fatalf("books=%d collections=%d", len(catalog.Books), len(catalog.Collections))
	}
	root := catalog.Collections[0]
	if root.Key != "ROOT" || root.EPUBCount != 3 || len(root.Children) != 2 || root.Children[0].EPUBCount != 3 {
		t.Fatalf("collection tree: %+v", root)
	}
	cn, ok := catalog.Lookup("zotero:CN")
	if !ok || cn.Title != "A Book" || cn.Authors != "Ada Lovelace" || cn.EditionLabel != "中文版" ||
		cn.SourcePath != filepath.Join(dir, "storage", "CN", "书 中文版.epub") ||
		!slices.Equal(cn.CollectionIDs, []string{"BRANCH", "OTHER", "ROOT"}) {
		t.Fatalf("Chinese attachment: %+v", cn)
	}
	en, ok := catalog.Lookup("EN")
	if !ok || en.SourcePath != "/linked/Book Original.EPUB" || en.EditionLabel != "英文原版" {
		t.Fatalf("linked attachment: %+v", en)
	}
	if book, ok := catalog.Lookup("PARENT"); !ok || book.AttachmentKey != "CN" {
		t.Fatalf("parent lookup: %+v", book)
	}
	solo, ok := catalog.Lookup("SOLO")
	if !ok || solo.ParentItemKey != "" || solo.SourcePath != filepath.Join(base, "solo.epub") {
		t.Fatalf("standalone attachment: %+v", solo)
	}
	if _, err := library.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if after := sourceTimes(t, file); after != before {
		t.Fatalf("source mtimes changed: %v -> %v", before, after)
	}
	if _, err := db.Exec("INSERT INTO deletedItems VALUES(4)"); err != nil {
		t.Fatal(err)
	}
	updated, err := library.Load(ctx)
	if err != nil || len(updated.Books) != 2 {
		t.Fatalf("WAL refresh: %+v %v", updated.Books, err)
	}
}

func sourceTimes(t *testing.T, file string) [3]int64 {
	t.Helper()
	var result [3]int64
	for i, suffix := range []string{"", "-wal", "-shm"} {
		info, err := os.Stat(file + suffix)
		if os.IsNotExist(err) && suffix != "" {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		result[i] = info.ModTime().UnixNano()
	}
	return result
}

func TestRealZoteroSnapshot(t *testing.T) {
	if os.Getenv("AGY_SIDEREAD_REAL_ZOTERO_TEST") != "1" {
		t.Skip("set AGY_SIDEREAD_REAL_ZOTERO_TEST=1 to run against a local Zotero library")
	}
	dir := os.Getenv("AGY_SIDEREAD_ZOTERO_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Skip(err)
		}
		dir = filepath.Join(home, "Zotero")
	}
	file := filepath.Join(dir, "zotero.sqlite")
	if _, err := os.Stat(file); os.IsNotExist(err) {
		t.Skip("local Zotero database is absent")
	} else if err != nil {
		t.Fatal(err)
	}
	before := sourceTimes(t, file)
	library := New(dir, t.TempDir())
	catalog, err := library.Load(context.Background())
	library.Close()
	if err != nil {
		t.Fatal(err)
	}
	if after := sourceTimes(t, file); after != before {
		t.Fatalf("source mtimes changed: %v -> %v", before, after)
	}
	checked := 0
	for _, book := range catalog.Books {
		if book.SourcePath == "" {
			continue
		}
		if _, err := os.Stat(book.SourcePath); err == nil {
			checked++
			if checked >= 3 {
				break
			}
		}
	}
	t.Logf("live database/WAL/SHM mtimes unchanged, %d EPUBs (%d sampled readable) and %d root collections", len(catalog.Books), checked, len(catalog.Collections))
}
