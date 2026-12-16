package markdown

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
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

func TestMarkdownAllowedRootsAndImageEscape(t *testing.T) {
	base := t.TempDir()
	allowed := filepath.Join(base, "allowed")
	sub := filepath.Join(allowed, "sub")
	sibling := filepath.Join(base, "allowed-evil")
	outside := filepath.Join(base, "outside")
	for _, d := range []string{sub, sibling, outside} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}

	var imgBuf bytes.Buffer
	if err := png.Encode(&imgBuf, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(allowed, "inside.png"), imgBuf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	outsideImg := filepath.Join(outside, "secret.png")
	if err := os.WriteFile(outsideImg, imgBuf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideImg, filepath.Join(sub, "link-escape.png")); err != nil {
		t.Fatal(err)
	}

	outsideDoc := filepath.Join(outside, "secret.md")
	if err := os.WriteFile(outsideDoc, []byte("# Secret"), 0600); err != nil {
		t.Fatal(err)
	}
	siblingDoc := filepath.Join(sibling, "sibling.md")
	if err := os.WriteFile(siblingDoc, []byte("# Sibling"), 0600); err != nil {
		t.Fatal(err)
	}
	symlinkDoc := filepath.Join(allowed, "escaped.md")
	if err := os.Symlink(outsideDoc, symlinkDoc); err != nil {
		t.Fatal(err)
	}

	notePath := filepath.Join(sub, "note.md")
	noteSource := "# Note\n\n![ok](../inside.png)\n\n![dotdot](../../outside/secret.png)\n\n![sym](link-escape.png)\n"
	if err := os.WriteFile(notePath, []byte(noteSource), 0600); err != nil {
		t.Fatal(err)
	}

	for _, denied := range []string{outsideDoc, siblingDoc, symlinkDoc, filepath.Join(outside, "missing.md")} {
		if _, err := OpenWithRoots(denied, []string{allowed}); !errors.Is(err, ErrPathDenied) {
			t.Fatalf("OpenWithRoots(%q) err = %v, want ErrPathDenied", denied, err)
		}
	}

	t.Setenv("HOME", base)
	doc, err := OpenWithRoots(filepath.Join(sub, "..", "sub", "note.md"), []string{"~/allowed"})
	if err != nil {
		t.Fatalf("OpenWithRoots allowed doc failed: %v", err)
	}
	if got := strings.Count(doc.Chapter.HTML, `<img `); got != 1 {
		t.Fatalf("expected exactly 1 in-root image in HTML, got %d: %s", got, doc.Chapter.HTML)
	}
	if !strings.Contains(doc.Chapter.HTML, `alt="ok"`) ||
		strings.Contains(doc.Chapter.HTML, `alt="dotdot"`) ||
		strings.Contains(doc.Chapter.HTML, `alt="sym"`) {
		t.Fatalf("unexpected image inclusion in HTML: %s", doc.Chapter.HTML)
	}
	if _, mime, err := doc.Asset("../inside.png"); err != nil || mime != "image/png" {
		t.Fatalf("in-root ../ image rejected: mime=%q err=%v", mime, err)
	}
	if _, _, err := doc.Asset("../../outside/secret.png"); err == nil {
		t.Fatal("escaped ../ image was registered in doc.assets")
	}
	if _, _, err := doc.Asset("link-escape.png"); err == nil {
		t.Fatal("symlink-escaped image was registered in doc.assets")
	}
	if _, err := doc.readImage("../../outside/secret.png"); !errors.Is(err, ErrPathDenied) {
		t.Fatalf("readImage(../ escape) err = %v, want ErrPathDenied", err)
	}
	if _, err := doc.readImage("link-escape.png"); !errors.Is(err, ErrPathDenied) {
		t.Fatalf("readImage(symlink escape) err = %v, want ErrPathDenied", err)
	}

	unrestricted, err := OpenWithRoots(notePath, nil)
	if err != nil {
		t.Fatalf("OpenWithRoots with nil roots failed: %v", err)
	}
	if got := strings.Count(unrestricted.Chapter.HTML, `<img `); got != 3 {
		t.Fatalf("expected empty roots to preserve legacy behavior (3 images), got %d", got)
	}
	if _, err := Open(outsideDoc); err != nil {
		t.Fatalf("Open(outsideDoc) failed: %v", err)
	}

	symlinkDir := filepath.Join(base, "allowed-link")
	if err := os.Symlink(allowed, symlinkDir); err != nil {
		t.Fatal(err)
	}
	viaLink := filepath.Join(symlinkDir, "sub", "note.md")
	docNoRoots, err := OpenWithRoots(viaLink, nil)
	if err != nil {
		t.Fatalf("OpenWithRoots(viaLink, nil) failed: %v", err)
	}
	docWithRoots, err := OpenWithRoots(viaLink, []string{allowed})
	if err != nil {
		t.Fatalf("OpenWithRoots(viaLink, allowed) failed: %v", err)
	}
	if docWithRoots.Path != docNoRoots.Path || docWithRoots.Chapter.DocID != docNoRoots.Chapter.DocID {
		t.Fatalf("docId mismatch across allowedRoots on symlinked path: with=(%q, %q) without=(%q, %q)",
			docWithRoots.Path, docWithRoots.Chapter.DocID, docNoRoots.Path, docNoRoots.Chapter.DocID)
	}
}
