package zotero

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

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
	if anns, err := library.Annotations(ctx, "CN"); err != nil || len(anns) != 0 {
		t.Fatalf("annotations without itemAnnotations table: %+v %v", anns, err)
	}
}

func TestPDFCatalogEditionsAndAnnotations(t *testing.T) {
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
		CREATE TABLE itemAnnotations(itemID INTEGER PRIMARY KEY, parentItemID INTEGER, type INTEGER, authorName TEXT, text TEXT, comment TEXT, color TEXT, pageLabel TEXT, sortIndex TEXT, position TEXT, isExternal INT);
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
		INSERT INTO items VALUES
			(10,'MIXED',1),(11,'APDF',1),(12,'ZEPUB',1),
			(20,'PDFONLY',1),(21,'DOCPDF',1),
			(30,'ANN1',1),(31,'ANN2',1),(32,'ANNDEL',1);
		INSERT INTO itemAttachments VALUES
			(11,10,'application/pdf','storage:paper.pdf'),
			(12,10,'application/epub+zip','storage:paper.epub'),
			(21,20,'','storage:scan.PDF');
		INSERT INTO fields VALUES (1,'title');
		INSERT INTO itemData VALUES (10,1,1),(20,1,2);
		INSERT INTO itemDataValues VALUES (1,'Mixed Format Work'),(2,'Scanned Monograph');
		INSERT INTO itemAnnotations VALUES
			(30,11,1,'','Key theorem','Important step','#5fb236','4','00003|000100|000200','{"pageIndex":3,"rects":[[72,500,300,516]]}',0),
			(31,11,3,'','','Figure 2 diagram','#ff6666','5','00004|000050|000100','{"pageIndex":4,"rects":[[100,200,400,450]]}',0),
			(32,11,1,'','Deleted','','','','','',0);
		INSERT INTO deletedItems VALUES (32);
	`)
	if err != nil {
		t.Fatal(err)
	}
	before := sourceTimes(t, file)
	library := New(dir, t.TempDir())
	t.Cleanup(func() { library.Close() })

	catalog, err := library.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Books) != 3 {
		t.Fatalf("expected 3 books, got %+v", catalog.Books)
	}
	pdfBook, ok := catalog.Lookup("zotero:APDF")
	if !ok || pdfBook.Kind != "pdf" || pdfBook.EditionLabel != "PDF" {
		t.Fatalf("unexpected PDF sibling: %+v", pdfBook)
	}
	epubBook, ok := catalog.Lookup("zotero:ZEPUB")
	if !ok || epubBook.Kind != "epub" || epubBook.EditionLabel != "EPUB" {
		t.Fatalf("unexpected EPUB sibling: %+v", epubBook)
	}
	if pref, ok := catalog.Lookup("MIXED"); !ok || pref.AttachmentKey != "ZEPUB" || pref.Kind != "epub" {
		t.Fatalf("parent lookup did not prefer epub over pdf: %+v", pref)
	}
	if soloPDF, ok := catalog.Lookup("PDFONLY"); !ok || soloPDF.AttachmentKey != "DOCPDF" || soloPDF.Kind != "pdf" {
		t.Fatalf("PDF-only parent lookup failed: %+v", soloPDF)
	}

	anns, err := library.Annotations(ctx, "APDF")
	if err != nil || len(anns) != 2 {
		t.Fatalf("annotations: %+v %v", anns, err)
	}
	if anns[0].Key != "ANN1" || anns[0].Color != "sage" || anns[0].PageIndex != 3 || len(anns[0].Rects) != 1 || anns[0].Text != "Key theorem" {
		t.Fatalf("first annotation: %+v", anns[0])
	}
	if anns[1].Key != "ANN2" || anns[1].Type != 3 || anns[1].Color != "rose" || anns[1].PageIndex != 4 || anns[1].Comment != "Figure 2 diagram" {
		t.Fatalf("second annotation: %+v", anns[1])
	}
	if after := sourceTimes(t, file); after != before {
		t.Fatalf("source mtimes changed: %v -> %v", before, after)
	}
}

func TestParsePositionInkPaths2DAnd3D(t *testing.T) {
	page2D, rects2D := parsePosition(`{"pageIndex":2,"paths":[[10,20,40,60]]}`)
	if page2D != 2 || !slices.Equal(rects2D, [][4]float64{{10, 20, 40, 60}}) {
		t.Fatalf("2D paths: page=%d rects=%+v", page2D, rects2D)
	}

	pageMulti2D, rectsMulti2D := parsePosition(`{"pageIndex":1,"paths":[[30,40,10,80],[5,25,35,50]]}`)
	if pageMulti2D != 1 || !slices.Equal(rectsMulti2D, [][4]float64{{5, 25, 35, 80}}) {
		t.Fatalf("multi-stroke 2D paths: page=%d rects=%+v", pageMulti2D, rectsMulti2D)
	}

	page3D, rects3D := parsePosition(`{"pageIndex":5,"paths":[[[15,25]]]}`)
	if page3D != 5 || !slices.Equal(rects3D, [][4]float64{{15, 25, 15, 25}}) {
		t.Fatalf("1-point 3D paths: page=%d rects=%+v", page3D, rects3D)
	}

	pageFallback, rectsFallback := parsePosition(`{"pageIndex":6,"rects":[[1,2,3,4]],"paths":"unexpected-shape"}`)
	if pageFallback != 6 || !slices.Equal(rectsFallback, [][4]float64{{1, 2, 3, 4}}) {
		t.Fatalf("unexpected paths shape broke position unmarshal: page=%d rects=%+v", pageFallback, rectsFallback)
	}
}

func findDeadPID(t *testing.T) int {
	t.Helper()
	for pid := 99998; pid > 10000; pid-- {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return pid
		}
	}
	t.Fatal("could not find an unused PID for orphan sweep test")
	return 0
}

func TestSnapshotSweepsOrphanedReaders(t *testing.T) {
	ctx := context.Background()
	zoteroDir := t.TempDir()
	dbFile := filepath.Join(zoteroDir, "zotero.sqlite")
	db, err := sql.Open("sqlite", dbFile)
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
	`)
	if err != nil {
		t.Fatal(err)
	}

	dataDir := t.TempDir()
	cacheDir := filepath.Join(dataDir, "zotero-cache")
	if err := os.MkdirAll(cacheDir, 0700); err != nil {
		t.Fatal(err)
	}

	deadPID := findDeadPID(t)
	oldTime := time.Now().Add(-30 * time.Minute)
	freshTime := time.Now().Add(-1 * time.Minute)

	mkEntry := func(name string, modTime time.Time) string {
		p := filepath.Join(cacheDir, name)
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "marker"), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, modTime, modTime); err != nil {
			t.Fatal(err)
		}
		return p
	}

	deadStale := mkEntry(fmt.Sprintf("reader-%d-stale", deadPID), oldTime)
	deadFresh := mkEntry(fmt.Sprintf("reader-%d-fresh", deadPID), freshTime)
	selfStale := mkEntry(fmt.Sprintf("reader-%d-self", os.Getpid()), oldTime)
	initStale := mkEntry("reader-1-init", oldTime)
	nonMatchBadPID := mkEntry("reader-notapid-old", oldTime)
	nonMatchLegacy := mkEntry("reader-999999", oldTime)
	nonMatchOther := mkEntry("other-cache", oldTime)

	library := New(zoteroDir, dataDir)
	t.Cleanup(func() { library.Close() })
	if _, err := library.Load(ctx); err != nil {
		t.Fatal(err)
	}

	wantPrefix := fmt.Sprintf("reader-%d-", os.Getpid())
	if !strings.HasPrefix(filepath.Base(library.workspace), wantPrefix) {
		t.Fatalf("workspace %q does not have prefix %q", library.workspace, wantPrefix)
	}

	if _, err := os.Stat(deadStale); !os.IsNotExist(err) {
		t.Fatalf("expected dead stale orphan %q to be swept, stat err=%v", deadStale, err)
	}
	for _, kept := range []string{deadFresh, selfStale, initStale, nonMatchBadPID, nonMatchLegacy, nonMatchOther, library.workspace} {
		if _, err := os.Stat(kept); err != nil {
			t.Fatalf("expected %q to be preserved, stat err=%v", kept, err)
		}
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
