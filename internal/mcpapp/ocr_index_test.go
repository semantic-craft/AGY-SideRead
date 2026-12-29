package mcpapp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"agy-sideread/internal/store"
)

func TestOCRInvalidatesBothPDFEntrypoints(t *testing.T) {
	for _, fromZotero := range []bool{false, true} {
		t.Run(fmt.Sprintf("fromZotero=%t", fromZotero), func(t *testing.T) {
			t.Setenv("AGY_SIDEREAD_DISABLE_DARKLINE", "1")
			t.Setenv("AGY_SIDEREAD_DISABLE_OCR", "1")
			ctx := t.Context()
			root, z, otherPath := pdfLibraryFixture(t)
			path := filepath.Join(z, "storage", "ZPDF1", "paper.pdf")
			writeGraphicPDF(t, path, "50 50 10 10 re f")
			writeGraphicPDF(t, otherPath, "60 60 10 10 re f")
			ts := time.Unix(1700000000, 0)
			for _, p := range []string{path, otherPath} {
				if err := os.Chtimes(p, ts, ts); err != nil {
					t.Fatal(err)
				}
			}
			stamp, err := store.Stamp(path)
			if err != nil {
				t.Fatal(err)
			}
			if other, err := store.Stamp(otherPath); err != nil || other != stamp {
				t.Fatal("expected matching file stamps", other, stamp, err)
			}
			open := func() *App {
				a, err := New(z, filepath.Join(root, "data"), "")
				if err != nil {
					t.Fatal(err)
				}
				return a
			}
			a := open()
			defer func() { a.Close() }()
			local := func(p string) string {
				out, err := a.OpenSideRead(ctx, OpenSideReadInput{PDFPath: p})
				if err != nil {
					t.Fatal(err)
				}
				return out.TargetDocID
			}
			first, second, other := local(path), "zotero:ZPDF1", local(otherPath)
			if fromZotero {
				first, second = second, first
			}
			search := func(id string, want int) {
				t.Helper()
				out, err := a.Query(ctx, AgentQueryInput{DocID: id, Action: "search", Scope: "book", Query: "Recognized"})
				if err != nil || out.Indexed == nil || !*out.Indexed || len(out.Matches) != want {
					t.Fatalf("%s: got %d hits, want %d: %v", id, len(out.Matches), want, err)
				}
			}
			// Direct Zotero queries need no shelf entry. The link must survive a restart.
			for _, id := range []string{first, second, other} {
				search(id, 0)
			}
			if err := a.Close(); err != nil {
				t.Fatal(err)
			}
			a = open()
			t.Setenv("AGY_SIDEREAD_DISABLE_OCR", "0")
			calls := 0
			a.pdfs.SetOCREngineForTest(func(_ context.Context, p string, page int, _ func() ([]byte, error)) ([]store.PDFOCRLine, string, error) {
				if p != path {
					t.Errorf("unexpected OCR for %s", p)
				}
				calls++
				return []store.PDFOCRLine{{Text: fmt.Sprintf("Recognized page %d", page+1), Rect: [4]float64{.1, .3, .5, .32}}}, "test", nil
			})
			if out, err := a.Query(ctx, AgentQueryInput{DocID: first, Action: "chapter", ChapterHref: "page:1"}); err != nil || len(out.Blocks) == 0 {
				t.Fatal(err, out.Blocks)
			}
			for _, id := range []string{first, second, other} {
				book, err := a.lookup(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				index, err := a.bookIndex(book, stamp)
				if err != nil {
					t.Fatal(err)
				}
				ready, err := index.Ready(ctx)
				if err != nil || ready != (id == other) {
					t.Errorf("%s indexed=%t after OCR: %v", id, ready, err)
				}
			}
			search(second, 2)
			search(first, 2)
			search(other, 0)
			if calls != 2 {
				t.Fatalf("two pages should need two OCR calls, got %d", calls)
			}
		})
	}
}
