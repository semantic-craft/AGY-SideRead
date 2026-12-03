package markdown

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMarkdownChapterAndImages(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "notes")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(sub, "notes.MD")
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "my photo.png"), imageData.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "unreferenced.png"), imageData.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	source := "---\ntitle: Frontmatter\n---\n# A *heading*\n\n## Child\n\n- [x] **Mixed**: 法理学与Pragmatic\n\n" +
		"| Key | Value |\n| --- | --- |\n| x | ~~old~~ |\n\n![photo](../my%20photo.png)\n\n![external](https://example.com/1.png)\n\n" +
		"#### Deep\n\n##### Excluded from TOC\n\n## Second child\n"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := Open(filepath.Join(sub, ".", "notes.MD"))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(path))
	if want := "md:" + hex.EncodeToString(sum[:8]); doc.Chapter.DocID != want {
		t.Fatalf("docId = %s want %s", doc.Chapter.DocID, want)
	}
	if doc.Chapter.Title != "A heading" || doc.Chapter.ChapterHref != "document.md" || doc.Chapter.SpineIndex != 0 || doc.Chapter.SpineCount != 1 {
		t.Fatalf("markdown chapter: %+v", doc.Chapter)
	}
	if len(doc.TOC) != 1 || doc.TOC[0].Fragment != "a-heading" || len(doc.TOC[0].Children) != 2 ||
		doc.TOC[0].Children[0].Children[0].Title != "Deep" {
		t.Fatalf("markdown TOC: %+v", doc.TOC)
	}
	for _, want := range []string{`data-block-id="b0"`, `data-anchor="a-heading"`, `class="sr-table-wrap"`,
		`<del>old</del>`, `type="checkbox"`, `checked=""`, `src="data:image/png;base64,`} {
		if !strings.Contains(doc.Chapter.HTML, want) {
			t.Errorf("markdown missing %s", want)
		}
	}
	if strings.Contains(doc.Chapter.HTML, "https://example.com") || strings.Contains(doc.Chapter.HTML, "Frontmatter") {
		t.Errorf("unexpected markdown DOM: %s", doc.Chapter.HTML)
	}
	if len(doc.Blocks) < 7 || doc.Blocks[2].Text != "Mixed: 法理学与Pragmatic" || doc.Blocks[4].Text != "x old" {
		t.Fatalf("markdown block text: %+v", doc.Blocks)
	}
	uri, mime, err := doc.Asset("../my%20photo.png")
	if err != nil || !strings.HasPrefix(uri, "data:image/png;base64,") || mime != "image/png" {
		t.Fatalf("markdown asset: %s %v", mime, err)
	}
	if _, _, err := doc.Asset("../unreferenced.png"); err == nil {
		t.Error("unreferenced image accepted")
	}
}

func TestMarkdownTitleFallbacks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "untitled.markdown")
	for _, tc := range []struct{ source, title string }{
		{"---\ntitle: \"A: quoted title\"\n---\nText", "A: quoted title"},
		{"A paragraph without a heading", "untitled"},
	} {
		if err := os.WriteFile(path, []byte(tc.source), 0600); err != nil {
			t.Fatal(err)
		}
		doc, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if doc.Chapter.Title != tc.title {
			t.Errorf("title = %q want %q", doc.Chapter.Title, tc.title)
		}
	}
}

func TestNestedListKeepsParentTextAddressable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "list.md")
	if err := os.WriteFile(path, []byte("- parent *word*\n  - child word\n"), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Blocks) != 2 || doc.Blocks[0].BlockID != "b0" || doc.Blocks[0].Text != "parent word" ||
		doc.Blocks[1].BlockID != "b1" || doc.Blocks[1].Text != "child word" {
		t.Fatalf("nested list blocks: %+v", doc.Blocks)
	}
}

func TestOpenExpandsHome(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	path := filepath.Join(dir, "home.md")
	if err := os.WriteFile(path, []byte("# Home"), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := Open("~/home.md")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Path != path || doc.Chapter.Title != "Home" {
		t.Fatalf("unexpected home document: %q, %q", doc.Path, doc.Chapter.Title)
	}
}
