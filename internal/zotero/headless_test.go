package zotero

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func headlessAttachment(t *testing.T, path string) *Headless {
	t.Helper()
	db, dir := attachmentDB(t)
	_, err := db.Exec(`
		INSERT INTO items VALUES(1,'KEYA',1,1,'');
		INSERT INTO itemAttachments VALUES(1,NULL,'application/pdf',?)`, path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := OpenHeadless(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	return h
}

func TestHeadlessWindowsFilename(t *testing.T) {
	h := headlessAttachment(t, `C:\Users\Alice\Docs\book.pdf`)
	files, err := h.files(t.Context(), "", "KEYA", false)
	if err != nil || len(files) != 1 || files[0].Available || files[0].Filename != "book.pdf" {
		t.Fatalf("files = %+v, err = %v", files, err)
	}
	data, err := json.Marshal(files)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"C:", "Users", "Alice", "Docs", `\`} {
		if strings.Contains(string(data), private) {
			t.Fatalf("path leaked in %s", data)
		}
	}
}

func TestHeadlessStoredSymlinks(t *testing.T) {
	for _, tc := range []struct{ name, link, target string }{
		{"storage", "storage", "other"},
		{"key-parent", "storage/KEYA", "../KEYB"},
		{"key-sibling", "storage/KEYA", "KEYB"},
		{"directory", "storage/KEYA/docs", "other"},
		{"file", "storage/KEYA/docs/book.pdf", "other.pdf"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := headlessAttachment(t, "storage:docs/book.pdf")
			file := filepath.Join(h.dir, "storage", "KEYA", "docs", "book.pdf")
			if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("private"), 0600); err != nil {
				t.Fatal(err)
			}
			files, err := h.files(t.Context(), "", "KEYA", false)
			if err != nil || len(files) != 1 || !files[0].Available {
				t.Fatalf("regular attachment = %+v, err = %v", files, err)
			}
			link := filepath.Join(h.dir, tc.link)
			if err := os.Rename(link, filepath.Join(filepath.Dir(link), tc.target)); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(tc.target, link); err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(file); err != nil || string(data) != "private" {
				t.Fatalf("broken fixture: %q, %v", data, err)
			}
			files, err = h.files(t.Context(), "", "KEYA", false)
			if err != nil || len(files) != 1 || files[0].Available || files[0].ByteSHA256 != "" {
				t.Errorf("files = %+v, err = %v", files, err)
			}
			if _, path, err := h.Document(t.Context(), "", "KEYA"); !errors.Is(err, os.ErrNotExist) || path != "" {
				t.Errorf("document = %q, err = %v", path, err)
			}
		})
	}
}

func TestHeadlessPersonalLibrary(t *testing.T) {
	db, dir := attachmentDB(t)
	_, err := db.Exec(`
		CREATE TABLE libraries(libraryID INTEGER PRIMARY KEY, type TEXT);
		INSERT INTO libraries VALUES(1,'group'),(42,'user');
		INSERT INTO items VALUES(1,'BOOK',1,1,''),(2,'BOOK',42,1,''),(3,'MARK',42,2,''),(4,'OTHER',1,2,'');
		INSERT INTO itemAttachments VALUES(1,NULL,'application/pdf','storage:group.pdf'),(2,NULL,'application/pdf','storage:personal.pdf');
		CREATE TABLE itemAnnotations(itemID INTEGER,parentItemID INTEGER,type INTEGER,text TEXT,comment TEXT,color TEXT,pageLabel TEXT,sortIndex TEXT,position TEXT);
		INSERT INTO itemAnnotations VALUES(3,2,1,'Personal',NULL,NULL,NULL,'a','{}'),(4,2,1,'Group',NULL,NULL,NULL,'b','{}');`)
	if err != nil {
		t.Fatal(err)
	}
	h, err := OpenHeadless(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	items, err := h.Resolve(t.Context(), "BOOK", "", "", 10)
	if err != nil || len(items) != 1 || len(items[0].Attachments) != 1 || items[0].Attachments[0].Filename != "personal.pdf" {
		t.Errorf("items=%+v err=%v", items, err)
	}
	records, err := h.Annotations(t.Context(), "BOOK", "BOOK", 10)
	if err != nil || len(records) != 1 || records[0].Key != "MARK" {
		t.Errorf("records=%+v err=%v", records, err)
	}
}

func TestHeadlessMissingPersonalLibrary(t *testing.T) {
	db, dir := attachmentDB(t)
	if _, err := db.Exec(`CREATE TABLE libraries(libraryID INTEGER, type TEXT);
		INSERT INTO libraries VALUES(1,'group')`); err != nil {
		t.Fatal(err)
	}
	h, err := OpenHeadless(t.Context(), dir)
	if h != nil {
		h.Close()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected missing personal library, got %v", err)
	}
}
