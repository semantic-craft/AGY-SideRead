package mcpapp

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Captured from the pre-refactor binary using pdfLibraryFixture. Computing
// both sides with the current encoder would miss broken historical links.
func TestExistingReferenceFormat(t *testing.T) {
	const url = "https://sideread.invalid/read/2e79923c3b9aba3b399261939fda2754/b8124dbe613f04ffc8585581925cfa1f"
	const raw = `{"Target":{"docId":"zotero:ZPDF1","chapterHref":"page:2","blockId":"b1"},"Digest":"33eeb72949927ec01b0de558e5fbbf5c23672a791083b3f563647809e9091f4c","BlockDigest":"c02683d12297f3e47d3556c9350b4130"}`
	root := t.TempDir()
	dir := filepath.Join(root, "references")
	path := filepath.Join(dir, filepath.Base(url))
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	source := newReferenceStore(root)
	ref, err := source.read(url)
	if err != nil || ref.Target != (referenceInput{"zotero:ZPDF1", "page:2", "b1"}) {
		t.Fatal(ref, err)
	}
	if err := source.install(ref); !errors.Is(err, os.ErrExist) {
		t.Fatalf("import must not replace a mapping: %v", err)
	}
	dst := t.TempDir()
	if got, err := newReferenceStore(dst).save(ref); err != nil || got != url {
		t.Fatalf("issued %q instead of the existing link: %v", got, err)
	}
	data, err := os.ReadFile(filepath.Join(dst, "references", filepath.Base(url)))
	if err != nil || string(data) != raw {
		t.Fatalf("unexpected mapping %s: %v", data, err)
	}
}
