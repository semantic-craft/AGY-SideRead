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
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(`
		CREATE TABLE items(itemID INTEGER, key TEXT, libraryID INTEGER);
		CREATE TABLE itemAttachments(itemID INTEGER, parentItemID INTEGER, contentType TEXT, path TEXT);
		CREATE TABLE deletedItems(itemID INTEGER);
		INSERT INTO items VALUES(1,'KEYA',1);
		INSERT INTO itemAttachments VALUES(1,NULL,'application/pdf',?)`, path)
	if err != nil {
		t.Fatal(err)
	}
	return &Headless{dir: t.TempDir(), stage: t.TempDir(), db: db}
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
