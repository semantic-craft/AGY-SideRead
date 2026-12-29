package mcpapp

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"agy-sideread/internal/store"
)

func TestScannedReferenceTransfer(t *testing.T) {
	t.Setenv("AGY_SIDEREAD_DISABLE_DARKLINE", "1")
	ctx := t.Context()
	fixture := func() ReferenceOptions {
		root, z, _ := pdfLibraryFixture(t)
		writeGraphicPDF(t, filepath.Join(z, "storage", "ZPDF1", "paper.pdf"), "50 50 100 100 re f")
		return ReferenceOptions{ZoteroDir: z, DataDir: filepath.Join(root, "codex")}
	}
	src, dst := fixture(), fixture()
	warm := func(opts ReferenceOptions, second string) *App {
		t.Helper()
		t.Setenv("AGY_SIDEREAD_DISABLE_OCR", "0")
		a, err := NewWithOptions(Options{Host: HostCodex, DataDir: opts.DataDir, ZoteroDir: opts.ZoteroDir})
		if err != nil {
			t.Fatal(err)
		}
		a.pdfs.SetOCREngineForTest(func(_ context.Context, _ string, page int, _ func() ([]byte, error)) ([]store.PDFOCRLine, string, error) {
			text := []string{"Tide-47", second}[page]
			return []store.PDFOCRLine{{Text: text, Rect: [4]float64{.1, .3, .5, .32}}}, "test", nil
		})
		return a
	}
	targets := []referenceInput{{"zotero:ZPDF1", "page:1", "b0"}, {"zotero:ZPDF1", "page:2", "b0"}}
	a := warm(src, "Second passage")
	defer a.Close()
	var urls []string
	for _, target := range targets {
		link, err := a.makeReference(ctx, target)
		if err != nil {
			t.Fatal(err)
		}
		urls = append(urls, link.URL)
	}
	t.Setenv("AGY_SIDEREAD_DISABLE_OCR", "1")
	data, report, err := ExportReferences(ctx, src, urls, "")
	if err != nil || bytes.Contains(data, []byte("Tide-47")) {
		t.Fatal("export error or leaked OCR text", err)
	}
	checkStatuses(t, report, "exported", "exported")
	a.pdfs.ConfigureOCR(nil, "")
	if _, err := a.resolveLink(ctx, linkInput{urls[0]}); !errors.Is(err, errOCRUnavailable) {
		t.Fatal("missing OCR misreported on resolution", err)
	}
	cold, err := ImportReferences(ctx, dst, data, "")
	if err != nil || cold.ConfirmToken != "" {
		t.Fatal(cold, err)
	}
	checkStatuses(t, cold, "ocr_unavailable", "ocr_unavailable")
	if _, err := os.Stat(dst.DataDir); !os.IsNotExist(err) {
		t.Fatal("created data on a cache miss", err)
	}
	b := warm(dst, "Different reading")
	for _, target := range targets {
		if _, err := b.checkedReference(ctx, target); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGY_SIDEREAD_DISABLE_OCR", "1")
	before, err := os.ReadDir(dst.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := ImportReferences(ctx, dst, data, "")
	if err != nil || preview.ConfirmToken == "" {
		t.Fatal(preview, err)
	}
	checkStatuses(t, preview, "importable", "passage_changed")
	if after, err := os.ReadDir(dst.DataDir); err != nil || len(after) != len(before) {
		t.Fatal("preview left SQLite sidecars or mappings", after, err)
	}
}

func TestPortableZoteroReference(t *testing.T) {
	t.Setenv("AGY_SIDEREAD_DISABLE_DARKLINE", "1")
	ctx := t.Context()
	open := func() (*App, ReferenceOptions) {
		dir, z, _ := pdfLibraryFixture(t)
		opts := ReferenceOptions{DataDir: filepath.Join(dir, "codex"), ZoteroDir: z}
		app, err := NewWithOptions(Options{Host: HostCodex, DataDir: opts.DataDir, ZoteroDir: opts.ZoteroDir})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { app.Close() })
		return app, opts
	}
	a, src := open()
	b, dst := open()
	doc := "zotero:ZPDF1"
	book, err := a.lookup(ctx, doc)
	if err != nil {
		t.Fatal(err)
	}
	ch, blocks, err := a.chapter(ctx, book, "page:2", nil)
	if err != nil || len(blocks) == 0 {
		t.Fatal(err)
	}
	target := referenceInput{doc, ch.ChapterHref, blocks[len(blocks)-1].BlockID}
	link, err := a.makeReference(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := b.checkedReference(ctx, target); err != nil {
		t.Fatal(err)
	} else if original, err := a.checkedReference(ctx, target); err != nil || got != original {
		t.Fatal("fixtures differ", err)
	}
	if _, err := b.openCodex(ctx, codexOpenInput{URL: link.URL}); err == nil {
		t.Fatal("unissued link resolved")
	}
	data, report, err := ExportReferences(ctx, src, []string{link.URL}, "")
	if err != nil || len(data) == 0 {
		t.Fatal(report, err)
	}
	if !strings.Contains(blocks[len(blocks)-1].Text, "multi-anchor") {
		t.Fatal("expected the second page passage")
	}
	var manifest struct {
		References []portableReference `json:"references"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil || len(manifest.References) != 1 {
		t.Fatal(string(data), err)
	}
	r := manifest.References[0]
	if r.ItemKey != "PARENT1" || r.URL != link.URL {
		t.Fatal(r)
	}
	t.Run("mixed records", func(t *testing.T) {
		// Recompute the URL for records that are internally consistent but
		// point to a different rendering, missing attachment, or local document.
		change := func(modify func(*portableReference)) portableReference {
			rr := r
			modify(&rr)
			raw, _ := json.Marshal(rr.local())
			rr.URL = linkRoot + token(rr.DocID) + "/" + token(string(raw))
			return rr
		}
		corrupt := r
		corrupt.DocID = "zotero:OTHER"
		wrongParent := r
		wrongParent.ItemKey = "OTHER"
		records := []any{
			r, r, corrupt, wrongParent, 42, nil, map[string]any{"url": r.URL, "note": "private"},
			change(func(v *portableReference) { v.DocID = "zotero:OTHER" }),
			change(func(v *portableReference) { v.DocID = "pdf:1234" }),
			change(func(v *portableReference) { v.BlockDigest = token("another paragraph") }),
			change(func(v *portableReference) { v.BlockID = "b99" }),
			change(func(v *portableReference) { v.ChapterHref = "../x" }),
		}
		raw, _ := json.Marshal(map[string]any{"version": 1, "references": records})
		isolated := dst
		isolated.DataDir = filepath.Join(t.TempDir(), "absent")
		report, err := ImportReferences(ctx, isolated, raw, "")
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"importable", "duplicate", "invalid", "wrong_edition", "invalid", "invalid", "invalid", "missing_attachment", "unsupported", "passage_changed", "passage_changed", "invalid"}
		checkStatuses(t, report, want...)
		if _, err := os.Stat(isolated.DataDir); !os.IsNotExist(err) {
			t.Fatal("preview wrote data", err)
		}
		stale, err := ImportReferences(ctx, isolated, data, report.ConfirmToken)
		if err != nil || stale.Status != "confirmation_required" {
			t.Fatal(stale, err)
		}
		if _, err := os.Stat(isolated.DataDir); !os.IsNotExist(err) {
			t.Fatal("stale confirmation wrote data", err)
		}
		receipt, err := ImportReferences(ctx, isolated, raw, report.ConfirmToken)
		if err != nil {
			t.Fatal(err)
		}
		want[0] = "imported"
		checkStatuses(t, receipt, want...)
		files, err := os.ReadDir(filepath.Join(isolated.DataDir, "references"))
		if err != nil || len(files) != 1 || !strings.HasSuffix(link.URL, "/"+files[0].Name()) {
			t.Fatal(files, err)
		}
	})
	t.Run("same title different attachment", func(t *testing.T) {
		dir, z, _ := pdfLibraryFixture(t)
		db, err := sql.Open("sqlite", filepath.Join(z, "zotero.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.Exec("UPDATE items SET key='OTHER' WHERE key='ZPDF1'")
		if err != nil {
			t.Fatal(err)
		}
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
		writeMinimalPDF(t, filepath.Join(z, "storage", "OTHER", "paper.pdf"))
		report, err := ImportReferences(ctx, ReferenceOptions{DataDir: filepath.Join(dir, "unused"), ZoteroDir: z}, data, "")
		if err != nil {
			t.Fatal(err)
		}
		checkStatuses(t, report, "missing_attachment")
	})
	preview, err := ImportReferences(ctx, dst, data, "")
	if err != nil || preview.ConfirmToken == "" {
		t.Fatal(preview, err)
	}
	checkStatuses(t, preview, "importable")
	other, err := b.lookup(ctx, doc)
	if err != nil || other.SourcePath == book.SourcePath {
		t.Fatal("identical paths", err)
	}
	original, err := os.ReadFile(other.SourcePath)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(other.SourcePath, append(original, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	changed, err := ImportReferences(ctx, dst, data, preview.ConfirmToken)
	if err != nil {
		t.Fatal(err)
	}
	checkStatuses(t, changed, "wrong_edition")
	if _, err = os.Stat(filepath.Join(dst.DataDir, "references")); !os.IsNotExist(err) {
		t.Fatal("wrote stale mapping", err)
	}
	if err = os.WriteFile(other.SourcePath, original, 0600); err != nil {
		t.Fatal(err)
	}
	receipt, err := ImportReferences(ctx, dst, data, preview.ConfirmToken)
	if err != nil || receipt.Results[0].Status != "imported" {
		t.Fatal(receipt, err)
	}
	result, err := b.openCodex(ctx, codexOpenInput{URL: link.URL})
	if err != nil || !result.Reference || result.TargetDocID != doc || result.TargetChapterHref != target.ChapterHref || result.TargetBlockID != target.BlockID {
		t.Fatal(result, err)
	}
	again, err := ImportReferences(ctx, dst, data, preview.ConfirmToken)
	if err != nil {
		t.Fatal(err)
	}
	checkStatuses(t, again, "exists")
	_, id, _ := parseLink(link.URL)
	path := filepath.Join(dst.DataDir, "references", id)
	if err := os.WriteFile(path, []byte("conflict"), 0600); err != nil {
		t.Fatal(err)
	}
	conflict, err := ImportReferences(ctx, dst, data, preview.ConfirmToken)
	if err != nil {
		t.Fatal(err)
	}
	checkStatuses(t, conflict, "invalid")
	if got, _ := os.ReadFile(path); !bytes.Equal(got, []byte("conflict")) {
		t.Fatal("overwrote conflicting mapping")
	}
}

func checkStatuses(t *testing.T, report ReferenceReport, want ...string) {
	t.Helper()
	var got []string
	for _, result := range report.Results {
		got = append(got, result.Status)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestReferenceManifestEnvelope(t *testing.T) {
	for _, raw := range []string{`{"version":2,"references":[{}]}`, `{"version":1,"references":[]}`, `{"version":1,"references":[{}],"extra":1}`, `{"version":1,"version":1,"references":[{}]}`, `{}`, `null`, `[]`, `{bad`} {
		if _, err := ImportReferences(t.Context(), ReferenceOptions{}, []byte(raw), ""); !errors.Is(err, ErrInvalidInput) {
			t.Fatal(raw, err)
		}
	}
}
