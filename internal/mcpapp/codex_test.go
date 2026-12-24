package mcpapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodexReferenceRoundTrip(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	opts := Options{DataDir: filepath.Join(dir, "prefs"), ZoteroDir: filepath.Join(dir, "none"), Codex: true}
	app, err := NewWithOptions(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	file := filepath.Join(dir, "private.md")
	if err := os.WriteFile(file, []byte("# Notes\n\nA very private passage."), 0600); err != nil {
		t.Fatal(err)
	}
	open, err := app.OpenSideRead(ctx, OpenSideReadInput{MarkdownPath: file})
	if err != nil {
		t.Fatal(err)
	}
	b, err := app.lookup(ctx, open.TargetDocID)
	if err != nil {
		t.Fatal(err)
	}
	ch, blocks, err := app.chapter(ctx, b, "", nil)
	if err != nil || len(blocks) == 0 {
		t.Fatal(err)
	}
	target := referenceInput{open.TargetDocID, ch.ChapterHref, blocks[len(blocks)-1].BlockID}
	link, err := app.makeReference(ctx, target)
	if err != nil || strings.Contains(link.URL, "private") || strings.Contains(link.URL, file) {
		t.Fatal(link, err)
	}
	result, err := app.openCodex(ctx, codexOpenInput{URL: link.URL})
	if err != nil || !result.Reference || result.TargetDocID != target.DocID || result.TargetBlockID != target.BlockID {
		t.Fatal(result, err)
	}
	shelf, err := app.openCodex(ctx, codexOpenInput{})
	if err != nil || shelf.InitialView != "shelf" {
		t.Fatal(shelf, err)
	}
	for _, bad := range []string{link.URL + "?extra", linkRoot + "../x", strings.Replace(link.URL, token(b.DocID), token("other"), 1)} {
		if _, err := app.resolveLink(ctx, linkInput{bad}); err == nil {
			t.Fatal("accepted invalid URL", bad)
		}
	}
	if err := os.WriteFile(file, []byte("# Notes\n\nA different document."), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.resolveLink(ctx, linkInput{link.URL}); err == nil {
		t.Fatal("accepted stale reference")
	}
}
