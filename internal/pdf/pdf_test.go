package pdf

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"image"
	_ "image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"agy-sideread/internal/epub"

	"github.com/klippa-app/go-pdfium/responses"
)

func buildTestPDF(t testing.TB, pages ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")

	offsets := make([]int, 11)
	writeObj := func(id int, body string) {
		offsets[id] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", id, body)
	}

	s1 := "BT\n/F1 18 Tf\n72 720 Td\n(Chapter One: Active Reading) Tj\n/F1 12 Tf\n0 -36 Td\n(Liquid workspace anchors quotes to coordinates.) Tj\n0 -16 Td\n(Second line of the opening paragraph.) Tj\nET"
	s2 := "BT\n/F1 16 Tf\n72 710 Td\n(Chapter Two: Synthesis) Tj\n/F1 12 Tf\n0 -34 Td\n(Pragmatic theorem verification in pure Go.) Tj\nET"

	if len(pages) == 2 {
		s1, s2 = pages[0], pages[1]
	}
	writeObj(1, "<< /Type /Catalog /Pages 2 0 R /Outlines 8 0 R >>")
	writeObj(2, "<< /Type /Pages /Kids [3 0 R 4 0 R 5 0 R] /Count 3 >>")
	writeObj(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 6 0 R /F2 << /Type /Font /Subtype /Type1 /BaseFont /Courier >> >> >> /Contents 7 0 R >>")
	writeObj(4, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 6 0 R /F2 << /Type /Font /Subtype /Type1 /BaseFont /Courier >> >> >> /Contents 10 0 R >>")
	writeObj(5, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>")
	writeObj(6, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	writeObj(7, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(s1), s1))
	writeObj(8, "<< /Type /Outlines /First 9 0 R /Last 9 0 R /Count 1 >>")
	writeObj(9, "<< /Title (Opening Chapter) /Parent 8 0 R /Dest [3 0 R /XYZ 0 792 0] >>")
	writeObj(10, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(s2), s2))

	xrefStart := buf.Len()
	buf.WriteString("xref\n0 11\n0000000000 65535 f \n")
	for id := 1; id <= 10; id++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[id])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size 11 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xrefStart)
	return buf.Bytes()
}

func TestLazyCacheCloseWithoutPDF(t *testing.T) {
	var zero Cache
	zero.Close()
	if !zero.closed {
		t.Fatal("zero-value cache did not close")
	}
	c := NewCache(4)
	c.Close()
	if c.pool != nil || c.inst != nil {
		t.Fatal("expected lazy PDF cache not to initialize WASM pool when unused")
	}
}

func TestPDFPipelineStructuredTextBookmarksAndAssets(t *testing.T) {
	t.Setenv("AGY_SIDEREAD_DISABLE_DARKLINE", "1")
	ctx := context.Background()
	dir := t.TempDir()
	pdfPath := filepath.Join(dir, "sample.PDF")
	if err := os.WriteFile(pdfPath, buildTestPDF(t), 0600); err != nil {
		t.Fatal(err)
	}

	resolved, err := ResolvePath(pdfPath)
	if err != nil || resolved != pdfPath {
		t.Fatalf("ResolvePath: %q %v", resolved, err)
	}
	docID := DocID(resolved)
	if !strings.HasPrefix(docID, "pdf:") || len(docID) != 20 {
		t.Fatalf("unexpected docID %q", docID)
	}

	notPDF := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(notPDF, []byte("text"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolvePath(notPDF); err == nil {
		t.Fatal("ResolvePath accepted non-PDF file")
	}

	c := NewCache(2)
	defer c.Close()

	info, err := c.Info(ctx, resolved)
	if err != nil {
		t.Fatal(err)
	}
	if info.PageCount != 3 || len(info.Pages) != 3 {
		t.Fatalf("unexpected page count: %+v", info)
	}
	if len(info.TOC) != 1 || info.TOC[0].Title != "Opening Chapter" || info.TOC[0].Href != "page:1" {
		t.Fatalf("unexpected bookmark TOC: %+v", info.TOC)
	}
	if info.Pages[0].WidthPt != 612 || info.Pages[0].HeightPt != 792 || info.Pages[0].Title != "Opening Chapter" {
		t.Fatalf("unexpected page 0 meta: %+v", info.Pages[0])
	}

	ch1, blocks1, err := c.Chapter(ctx, resolved, docID, "page:1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if ch1.ChapterHref != "page:1" || ch1.NextHref != "page:2" || ch1.PrevHref != "" || ch1.PDFPage == nil {
		t.Fatalf("unexpected chapter 1 metadata: %+v", ch1)
	}
	if len(blocks1) < 2 || !strings.Contains(blocks1[0].Text, "Chapter One") ||
		!strings.Contains(blocks1[1].Text, "Liquid workspace") || !strings.Contains(blocks1[1].Text, "Second line") {
		t.Fatalf("expected heading + coalesced 2-line paragraph, got %+v", blocks1)
	}
	// A stock installation uses PDFium without an external flow provider.
	// The transparent text layer must follow the PDF's character widths.
	lines := ch1.PDFPage.Blocks[1].Lines
	if len(lines) != 2 || !strings.HasPrefix(lines[0].Text, "Liquid") {
		t.Fatalf("missing physical paragraph lines: %+v", lines)
	}
	for _, line := range lines {
		if len(line.Ends) == 0 || len(line.Ends) != len([]rune(line.Text)) ||
			!slices.IsSorted(line.Ends) || line.Ends[len(line.Ends)-1] != 10000 {
			t.Fatalf("missing PDFium character positions for %q: %v", line.Text, line.Ends)
		}
	}
	if lines[0].Text+lines[1].Text != blocks1[1].Text {
		t.Fatalf("physical selection offsets diverged from index text: %+v", lines)
	}
	r0 := ch1.PDFPage.Blocks[0].Rect
	if r0[0] <= 0 || r0[2] <= r0[0] || r0[2] > 1 || r0[1] <= 0 || r0[1] >= 0.25 || r0[3] <= r0[1] {
		t.Fatalf("expected top-left normalized rect near top of page, got %+v", r0)
	}
	if !strings.HasPrefix(ch1.HTML, `<article class="pdf-flow"><h2 data-block-id="b0">`) {
		t.Fatalf("unexpected reflow HTML: %s", ch1.HTML)
	}

	ch3, blocks3, err := c.Chapter(ctx, resolved, docID, "page:3", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks3) != 0 || len(ch3.PDFPage.Blocks) != 0 || !strings.Contains(ch3.HTML, `class="pdf-empty-note"`) {
		t.Fatalf("expected scanned page placeholder on page 3, got blocks=%+v html=%s", blocks3, ch3.HTML)
	}

	idx2, err := c.IndexPage(ctx, resolved, 1)
	if err != nil || idx2.Href != "page:2" || len(idx2.Blocks) == 0 || !strings.Contains(idx2.Blocks[len(idx2.Blocks)-1].Text, "Pragmatic theorem") {
		t.Fatalf("IndexPage(1): %+v %v", idx2, err)
	}

	cover, err := c.Cover(ctx, resolved)
	if err != nil || !strings.HasPrefix(cover, "data:image/jpeg;base64,") {
		t.Fatalf("Cover: %q %v", cover, err)
	}
	coverRaw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(cover, "data:image/jpeg;base64,"))
	if err != nil || len(coverRaw) > coverBudget {
		t.Fatalf("cover bytes=%d err=%v", len(coverRaw), err)
	}
	coverCfg, _, err := image.DecodeConfig(bytes.NewReader(coverRaw))
	if err != nil || coverCfg.Width > 160 {
		t.Fatalf("cover dimensions=%+v err=%v", coverCfg, err)
	}

	pageURI, mime, err := c.Asset(ctx, resolved, "pdf:page:0")
	if err != nil || mime != "image/jpeg" || !strings.HasPrefix(pageURI, "data:image/jpeg;base64,") {
		t.Fatalf("page asset: mime=%q err=%v", mime, err)
	}
	pageRaw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(pageURI, "data:image/jpeg;base64,"))
	if err != nil || len(pageRaw) > pageAssetBudget {
		t.Fatalf("page asset size=%d err=%v", len(pageRaw), err)
	}

	cropURI, cropMIME, err := c.Asset(ctx, resolved, "pdf:crop:0:0.1,0.05,0.8,0.25")
	if err != nil || cropMIME != "image/jpeg" {
		t.Fatalf("crop asset: mime=%q err=%v", cropMIME, err)
	}
	cropRaw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(cropURI, "data:image/jpeg;base64,"))
	if err != nil || len(cropRaw) > cropAssetBudget {
		t.Fatalf("crop asset size=%d err=%v", len(cropRaw), err)
	}
	if _, _, err := c.Asset(ctx, resolved, "pdf:crop:0:0.8,0.2,0.4,0.5"); err == nil {
		t.Fatal("accepted inverted crop coordinates")
	}
	// Reuse the WASM engine, with a separate document and cache entry.
	t.Run("StructuredFlow", func(t *testing.T) { testStructuredFlow(t, c) })
}

func TestCleanRunTextDehyphenation(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{in: "meta-\r\nphors", want: "metaphors"},
		{in: "bi\u00AD\nmanual", want: "bimanual"},
		{in: "meta\u00AD\r\n  phors", want: "metaphors"},
		{in: "ar-\n ranging", want: "arranging"},
		{in: "pen-plus-touch", want: "pen-plus-touch"},
		{in: "self-\r\nGovernment", want: "self- Government"},
		{in: "a - \n b", want: "a - b"},
	}
	for _, tc := range cases {
		if got := cleanRunText(tc.in); got != tc.want {
			t.Errorf("cleanRunText(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestBuildPageContentCombinedPayloadCap(t *testing.T) {
	meta := PageMeta{Index: 0, Href: "page:1", PageLabel: "1", Title: "Dense Page", WidthPt: 612, HeightPt: 792}
	chunk := strings.Repeat("Dense technical prose with <escaped> & \"quoted\" tokens. ", 14)
	paras := make([]pdfRun, 2200)
	for i := range paras {
		paras[i] = pdfRun{text: chunk, left: 36, right: 576, bottom: 100, top: 112}
	}

	flowHTML, layout, blocks := buildPageContent(paras, meta)
	if len(blocks) == 0 || len(blocks) >= len(paras) {
		t.Fatalf("expected partial block truncation on dense page, got %d / %d blocks", len(blocks), len(paras))
	}
	blocksJSON, err := json.Marshal(layout.Blocks)
	if err != nil {
		t.Fatal(err)
	}
	if len(flowHTML)+len(blocksJSON) > maxPageHTMLBytes {
		t.Fatalf("combined HTML (%d) + blocks JSON (%d) = %d exceeds %d", len(flowHTML), len(blocksJSON), len(flowHTML)+len(blocksJSON), maxPageHTMLBytes)
	}
	chapterJSON, err := json.Marshal(epub.ChapterContent{
		DocID:       "pdf:dense",
		ChapterHref: "page:1",
		SpineIndex:  0,
		SpineCount:  1,
		Title:       meta.Title,
		HTML:        flowHTML,
		PDFPage:     layout,
	})
	if err != nil {
		t.Fatal(err)
	}
	const maxMCPPayload = (1 << 20) - 1024
	if len(chapterJSON) > maxMCPPayload/2 {
		t.Fatalf("marshaled dense ChapterContent (%d bytes) leaves insufficient headroom under %d", len(chapterJSON), maxMCPPayload)
	}

	giant := []pdfRun{{text: strings.Repeat("monolith ", 80000), left: 36, right: 576, bottom: 100, top: 700}}
	giantHTML, giantLayout, giantBlocks := buildPageContent(giant, meta)
	if len(giantBlocks) != 1 || len(giantLayout.Blocks) != 1 {
		t.Fatalf("expected truncated single block for monolith run, got %d", len(giantBlocks))
	}
	giantChapterJSON, err := json.Marshal(epub.ChapterContent{HTML: giantHTML, PDFPage: giantLayout})
	if err != nil || len(giantChapterJSON) > maxMCPPayload/2 {
		t.Fatalf("monolith ChapterContent bytes=%d err=%v", len(giantChapterJSON), err)
	}
}

func TestPDFAllowedRootsSymlinkEscape(t *testing.T) {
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

	pdfBytes := buildTestPDF(t)
	insidePDF := filepath.Join(allowed, "paper.pdf")
	outsidePDF := filepath.Join(outside, "secret.pdf")
	siblingPDF := filepath.Join(sibling, "sibling.pdf")
	for _, p := range []string{insidePDF, outsidePDF, siblingPDF} {
		if err := os.WriteFile(p, pdfBytes, 0600); err != nil {
			t.Fatal(err)
		}
	}

	escapedLink := filepath.Join(sub, "escape.pdf")
	if err := os.Symlink(outsidePDF, escapedLink); err != nil {
		t.Fatal(err)
	}
	inRootLink := filepath.Join(sub, "local-link.pdf")
	if err := os.Symlink(insidePDF, inRootLink); err != nil {
		t.Fatal(err)
	}

	for _, denied := range []string{outsidePDF, siblingPDF, escapedLink, filepath.Join(outside, "missing.pdf")} {
		if _, err := ResolvePathWithRoots(denied, []string{allowed}); !errors.Is(err, ErrPathDenied) {
			t.Fatalf("ResolvePathWithRoots(%q) err = %v, want ErrPathDenied", denied, err)
		}
	}

	t.Setenv("HOME", base)
	for _, tc := range []struct {
		in   string
		want string
	}{
		{insidePDF, insidePDF},
		{filepath.Join(sub, "..", "paper.pdf"), insidePDF},
		{inRootLink, inRootLink},
		{"~/allowed/sub/../paper.pdf", insidePDF},
	} {
		got, err := ResolvePathWithRoots(tc.in, []string{"~/allowed"})
		if err != nil || got != tc.want {
			t.Fatalf("ResolvePathWithRoots(%q) = (%q, %v), want (%q, nil)", tc.in, got, err, tc.want)
		}
		gotUnrestricted, err := ResolvePathWithRoots(tc.in, nil)
		if err != nil || DocID(got) != DocID(gotUnrestricted) {
			t.Fatalf("DocID mismatch for %q: withRoots=%q withoutRoots=%q err=%v", tc.in, DocID(got), DocID(gotUnrestricted), err)
		}
	}

	symlinkDir := filepath.Join(base, "allowed-link")
	if err := os.Symlink(allowed, symlinkDir); err != nil {
		t.Fatal(err)
	}
	viaLink := filepath.Join(symlinkDir, "paper.pdf")
	gotWithRoots, err := ResolvePathWithRoots(viaLink, []string{allowed})
	if err != nil {
		t.Fatalf("ResolvePathWithRoots(viaLink) failed: %v", err)
	}
	gotWithoutRoots, err := ResolvePathWithRoots(viaLink, nil)
	if err != nil {
		t.Fatalf("ResolvePathWithRoots(viaLink, nil) failed: %v", err)
	}
	if gotWithRoots != gotWithoutRoots || DocID(gotWithRoots) != DocID(gotWithoutRoots) {
		t.Fatalf("symlinked dir DocID mismatch: with=(%q, %q) without=(%q, %q)",
			gotWithRoots, DocID(gotWithRoots), gotWithoutRoots, DocID(gotWithoutRoots))
	}

	if got, err := ResolvePathWithRoots(outsidePDF, nil); err != nil || got != outsidePDF {
		t.Fatalf("empty roots compatibility failed: got=(%q, %v), want=(%q, nil)", got, err, outsidePDF)
	}
	if got, err := ResolvePath(outsidePDF); err != nil || got != outsidePDF {
		t.Fatalf("ResolvePath(%q) = (%q, %v)", outsidePDF, got, err)
	}
}

func testStructuredFlow(t *testing.T, c *Cache) {
	const columns = `
BT /F1 9 Tf 48 770 Td (Journal 9) Tj ET
BT /F1 19 Tf 200 715 Td (A unique title) Tj ET
BT /F1 12 Tf 48 668 Td (Opening Chapter) Tj ET
BT /F1 12 Tf 325 610 Td (Right starts here) Tj ET
BT /F1 12 Tf 48 610 Td (Left starts here) Tj ET
BT /F1 12 Tf 325 594 Td (right ends here.) Tj ET
BT /F1 12 Tf 48 594 Td (left ends here.) Tj ET
0.5 g 50 490 250 75 re f 305 490 250 75 re f
BT /F1 12 Tf 325 440 Td (Right below) Tj ET
BT /F1 12 Tf 48 440 Td (Left below) Tj ET
BT /F1 9 Tf 48 40 Td (Journal footer) Tj ET
BT /F1 9 Tf 300 20 Td (9) Tj ET`
	const semantic = `
1 g 0 0 612 792 re f 0.9 g 48 645 160 32 re f 0 g
BT /F1 9 Tf 48 770 Td (Journal 10) Tj ET
BT /F1 15 Tf 48 700 Td (Results) Tj ET
BT /F1 12 Tf 48 650 Td (The evidence [1] and more) Tj /F1 7 Tf 5 Ts (2) Tj ET
BT /F1 12 Tf 48 625 Td (- First item) Tj 0 -16 Td (- Second item) Tj ET
BT /F1 12 Tf 48 575 Td (1. Alpha) Tj 0 -16 Td (2. Beta) Tj ET
BT /F2 12 Tf 80 515 Td (if x < y:) Tj 15 -15 Td (print x) Tj ET
BT /F1 12 Tf 48 440 Td (Metric) Tj 150 0 Td (Mean) Tj 150 0 Td (SD) Tj ET
BT /F1 12 Tf 48 422 Td (Score) Tj 150 0 Td (12) Tj 150 0 Td (3) Tj ET
q 153 0 0 99 153 198 cm BI /W 1 /H 1 /CS /RGB /BPC 8 /F /AHx ID FF8800> EI Q
0.2 g 20 300 490 1 re f
BT /F1 9 Tf 48 100 Td ([1] Source material.) Tj 0 -13 Td (2 Another source.) Tj ET
BT /F1 9 Tf 48 40 Td (Journal footer) Tj ET
BT /F1 9 Tf 300 20 Td (10) Tj ET`
	path := filepath.Join(t.TempDir(), "flow.pdf")
	if err := os.WriteFile(path, buildTestPDF(t, columns, semantic), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := c.Info(ctx, path); err != nil {
		t.Fatal(err)
	}
	doc := c.entries.Front().Value.(*document)
	if doc.measures != nil {
		t.Fatal("Info triggered reflow sampling")
	}
	read := func(index int) epub.ChapterContent {
		t.Helper()
		ch, blocks, err := c.Chapter(ctx, path, DocID(path), "", &index)
		if err != nil {
			t.Fatal(err)
		}
		t.Log(ch.HTML)
		checkLines(t, ch.PDFPage, true)
		idx, err := c.IndexPage(ctx, path, index)
		if err != nil || len(idx.Blocks) != len(blocks) || len(blocks) != len(ch.PDFPage.Blocks) {
			t.Fatalf("index mismatch %v", err)
		}
		for i, b := range blocks {
			if b != idx.Blocks[i] || b.Text != ch.PDFPage.Blocks[i].Text || b.BlockID != ch.PDFPage.Blocks[i].BlockID || strings.Contains(b.Text, "Journal") || b.Text == "9" || b.Text == "10" {
				t.Errorf("invalid indexed block %+v", b)
			}
		}
		if strings.Count(ch.HTML, "pdf:crop:") != 1 {
			t.Error("expected one figure")
		}
		return ch
	}
	a := read(0)
	measured := doc.measures
	if measured == nil || measured.bodySize != 12 {
		t.Fatalf("wrong body font: %+v", measured)
	}
	for _, want := range []string{`<h2 data-block-id="b0">A unique title</h2>`, `<h2 data-block-id="b1">Opening Chapter</h2>`, "Left starts here left ends here.", "Right starts here right ends here.", "pdf:crop:0:", "Left below", "Right below"} {
		_, rest, ok := strings.Cut(a.HTML, want)
		if !ok {
			t.Errorf("missing or out of order %q", want)
			continue
		}
		a.HTML = rest
	}
	b := read(1)
	if doc.measures != measured {
		t.Fatal("repeated sampling of cached document")
	}
	for _, want := range []string{`<h3 data-block-id="b0">Results</h3>`, `<ul><li`, `<ol><li`, `<pre data-block-id=`, "<code>if x &lt; y:\n  print x</code>", `<table data-block-id=`, `<td>12</td>`, `<a href="#sr-a-fn-p2-1" data-sr-href="page:2" data-sr-fragment="fn-p2-1" data-sr-noteref="1">[1]</a>`, `<aside data-sr-note="1" data-anchor="fn-p2-1" id="sr-a-fn-p2-1" data-block-id=`, `href="#sr-a-fn-p2-2"`, `data-anchor="fn-p2-2"`} {
		if !strings.Contains(b.HTML, want) {
			t.Errorf("missing %s", want)
		}
	}
	const crop = "pdf:crop:1:0.25,0.625,0.5,0.75"
	found := false
	for _, block := range b.PDFPage.Blocks {
		if block.Text == "" && block.Rect == [4]float64{.25, .625, .5, .75} && strings.Contains(b.HTML, `<figure class="pdf-figure" data-block-id="`+block.BlockID+`"><img class="sr-deferred-img" data-sr-asset="`+crop+`" alt="Figure"></figure>`) {
			found = true
		}
	}
	if !found {
		t.Fatal("missing exact image crop or layout anchor")
	}
	if _, mime, err := c.Asset(ctx, path, crop); err != nil || mime != "image/jpeg" {
		t.Fatalf("crop: %q %v", mime, err)
	}
}

func checkLines(t *testing.T, page *epub.PDFPageLayout, required bool) {
	t.Helper()
	for _, b := range page.Blocks {
		if len(b.Lines) == 0 && (!required || b.Text == "") {
			continue
		}
		var joined strings.Builder
		for _, l := range b.Lines {
			joined.WriteString(l.Text)
			if l.Rect[0] < b.Rect[0] || l.Rect[1] < b.Rect[1] || l.Rect[2] > b.Rect[2] || l.Rect[3] > b.Rect[3] || l.Rect[0] >= l.Rect[2] || l.Rect[1] >= l.Rect[3] {
				t.Errorf("line outside block %s: %v in %v", b.BlockID, l.Rect, b.Rect)
			}
		}
		if joined.String() != b.Text {
			t.Errorf("line text mismatch for %s", b.BlockID)
		}
	}
}

func TestGlyphSpacingAndLineOffsets(t *testing.T) {
	s := &responses.GetPageTextStructured{}
	add := func(words string, y, tracking, gap float64) {
		x := 30.
		for _, r := range words {
			if r == ' ' {
				x += gap - tracking
				continue
			}
			s.Chars = append(s.Chars, &responses.GetPageTextStructuredChar{Text: string(r), PointPosition: responses.CharPosition{Left: x, Right: x + 5, Top: y, Bottom: y - 10}})
			x += 5 + tracking
		}
	}
	add("TALL TITLE", 750, 2.4, 6)
	add("one two three four", 700, .1, 1.2)
	add("meta-", 686, .1, 0)
	add("phors", 672, .1, 0)
	add("中文", 620, 2, 0)
	add("重排", 606, 2, 0)
	lines := coalesceLines(collectRuns(s))
	_, layout, blocks := buildPageContent(coalesceParagraphs(lines), PageMeta{WidthPt: 600, HeightPt: 800})
	if len(blocks) != 3 || blocks[0].Text != "TALL TITLE" || blocks[1].Text != "one two three four metaphors" || blocks[2].Text != "中文重排" {
		t.Fatalf("unexpected runs: %+v", blocks)
	}
	checkLines(t, layout, true)
	ll := layout.Blocks[1].Lines
	if len(ll) != 3 || ll[0].Text != "one two three four " || ll[1].Text != "meta" || ll[2].Text != "phors" || ll[0].Rect[1] != .125 || ll[1].Rect[1] != .1425 {
		t.Fatalf("wrong line offsets: %+v", ll)
	}
}

func TestDenseLineBudget(t *testing.T) {
	meta := PageMeta{WidthPt: 600, HeightPt: 800}
	makePara := func(text string) pdfRun {
		return coalesceParagraphs([]pdfRun{{text: text, left: 10, right: 510, top: 600, bottom: 590}, {text: "end", left: 10, right: 100, top: 586, bottom: 576}})[0]
	}
	paras := make([]pdfRun, 2000)
	for i := range paras {
		paras[i] = makePara(strings.Repeat("例<>&\n\"\\", 28))
	}
	for _, input := range [][]pdfRun{paras, {makePara(strings.Repeat("x", 200)), {text: strings.Repeat("x", 180000), left: 10, right: 510, top: 570, bottom: 560}}, {{text: strings.Repeat("漢<&\"\\", 80000), left: 10, right: 510, top: 600, bottom: 590}}} {
		h, l, blocks := buildPageContent(input, meta)
		raw, _ := json.Marshal(h)
		j, _ := json.Marshal(l.Blocks)
		if len(raw)+len(j) > maxPageHTMLBytes || len(blocks) == 0 || len(blocks) != len(l.Blocks) {
			t.Fatalf("html %d blocks %d count %d", len(raw), len(j), len(blocks))
		}
		checkLines(t, l, false)
		var expected strings.Builder
		for i, b := range blocks {
			if b.Text != l.Blocks[i].Text {
				t.Fatal("layout and search diverged")
			}
			fmt.Fprintf(&expected, `<p data-block-id="%s">%s</p>`, b.BlockID, html.EscapeString(b.Text))
		}
		if h != `<article class="pdf-flow">`+expected.String()+"</article>" {
			t.Fatal("HTML diverged from indexed blocks")
		}
		if len(input) == 1 && (l.Blocks[0].Lines != nil || !strings.HasSuffix(blocks[0].Text, "…")) {
			t.Fatal("oversized first block must omit geometry and truncate")
		}
	}
}

func TestOffsetGutterAndSpanningAbstract(t *testing.T) {
	meta := PageMeta{WidthPt: 600, HeightPt: 800}
	var lines []pdfRun
	add := func(text string, x, end, y float64) {
		lines = append(lines, pdfRun{text: text, left: x, right: end, top: y, bottom: y - 10})
	}
	add("A single title", 50, 340, 760)
	add("Abstract across the page", 50, 540, 680)
	add("First left", 50, 245, 610)
	add("First right", 270, 535, 609)
	add("Second left", 50, 246, 584)
	add("Second right", 270, 510, 583)
	add("Below both columns", 50, 520, 520)
	add("17", 297, 310, 32)
	paras := structurePage(lines, nil, meta, &Measures{bodySize: 10}, nil)
	var got []string
	for _, p := range paras {
		got = append(got, p.text)
	}
	if strings.Join(got, "|") != "A single title|Abstract across the page|First left|Second left|First right|Second right|Below both columns" {
		t.Fatalf("column order %v", got)
	}
}

func TestOptionalGeometryDoesNotDisplaceText(t *testing.T) {
	meta := PageMeta{WidthPt: 600, HeightPt: 800}
	var rows []pdfRun
	for range 200 {
		rows = append(rows, pdfRun{text: strings.Repeat("x", 800), left: 10, right: 550, top: 600, bottom: 590})
	}
	paras := coalesceParagraphs(rows)
	h, l, blocks := buildPageContent(paras, meta)
	withLines := 0
	for _, b := range l.Blocks {
		if b.Lines != nil {
			withLines++
		}
	}
	if len(blocks) != 200 || withLines == 0 || withLines >= 200 {
		t.Fatalf("retained %d blocks and %d line arrays", len(blocks), withLines)
	}
	raw, _ := json.Marshal(h)
	j, _ := json.Marshal(l.Blocks)
	if len(raw)+len(j) > maxPageHTMLBytes {
		t.Fatal("geometry exceeded budget")
	}
	checkLines(t, l, false)

	oversized := coalesceParagraphs([]pdfRun{{text: strings.Repeat("長", 90000)}})
	_, l, blocks = buildPageContent(oversized, meta)
	if len(blocks) != 1 || l.Blocks[0].Lines != nil || !strings.HasSuffix(blocks[0].Text, "…") {
		t.Fatal("truncated text retained stale line offsets")
	}
}

func TestTrackedCapitalsWithSyntheticSpaces(t *testing.T) {
	s := &responses.GetPageTextStructured{}
	for i, c := range "T I T L E" {
		x := float64(i/2) * 8
		if c == ' ' {
			x += 6
		}
		w := 5.
		if c == ' ' {
			w = 0
		}
		s.Chars = append(s.Chars, &responses.GetPageTextStructuredChar{Text: string(c), PointPosition: responses.CharPosition{Left: x, Right: x + w, Top: 700, Bottom: 690}})
	}
	if runs := collectRuns(s); len(runs) != 1 || runs[0].text != "TITLE" {
		t.Fatalf("tracked text %+v", runs)
	}
}

func TestFlowEdgeTableAndStandalonePageNumbers(t *testing.T) {
	meta := PageMeta{WidthPt: 612, HeightPt: 792}
	m := &Measures{bodySize: 12, furniture: map[string]bool{"bottom:#": true, "bottom:journal": true, "bottom:issue": true}}
	run := func(text string, x, y float64) pdfRun {
		return pdfRun{text: text, left: x, right: x + 60, top: y + 6, bottom: y - 6}
	}
	for _, y := range []float64{104, 690} {
		lines := []pdfRun{
			run("1", 300, 770),
			run("Region", 48, y+18), run("Revenue", 198, y+18), run("Costs", 348, y+18),
			run("South", 48, y), run("4321", 198, y), run("8765", 348, y),
			run("Journal", 48, 70), run("Issue", 348, 70), run("9", 500, 70),
			run("Page 12", 300, 45), run("- 4 -", 300, 20),
		}
		h, _, blocks := buildPageContent(structurePage(lines, nil, meta, m, nil), meta)
		if len(blocks) != 1 || blocks[0].Text != "Region\tRevenue\tCosts\nSouth\t4321\t8765" ||
			!strings.Contains(h, "<table ") || !strings.Contains(h, "<tr><td>South</td>\t<td>4321</td>\t<td>8765</td></tr>") {
			t.Errorf("y=%g: expected only the intact table, got %s", y, h)
		}
	}
	// A row without a table header still has a numeric value, not a page number.
	lines := []pdfRun{run("Total", 48, 104), run("4321", 198, 98)}
	h, _, _ := buildPageContent(structurePage(lines, nil, meta, m, nil), meta)
	if !strings.Contains(h, "4321") {
		t.Errorf("lost a value sharing the row: %s", h)
	}

	// A tall multi-row table spanning y=600..96 must not prevent stripping an isolated page number at y=30.
	tall := []pdfRun{run("ColA", 48, 600), run("ColB", 198, 600), run("ColC", 348, 600)}
	for rowY := 576.0; rowY >= 96; rowY -= 24 {
		tall = append(tall, run("Row", 48, rowY), run("120", 198, rowY), run("340", 348, rowY))
	}
	tall = append(tall, run("77", 300, 30))
	hTall, _, tallBlocks := buildPageContent(structurePage(tall, nil, meta, m, nil), meta)
	if len(tallBlocks) != 1 || strings.Contains(hTall, ">77<") || strings.HasSuffix(tallBlocks[0].Text, "77") {
		t.Errorf("tall table swallowed isolated bottom page number 77: blocks=%+v html=%s", tallBlocks, hTall)
	}
}

func TestFlowPreservesNumberedContent(t *testing.T) {
	meta := PageMeta{WidthPt: 612, HeightPt: 792}
	m := &Measures{bodySize: 12, furniture: map[string]bool{"top:chapter#": true}}
	lines := []pdfRun{
		{text: "Chapter 2", left: 48, right: 132, top: 742, bottom: 724},
		{text: "See [1]", left: 48, right: 90, top: 510, bottom: 498},
		{text: "7. Alpha", left: 48, right: 120, top: 470, bottom: 458},
		{text: "8. Beta", left: 48, right: 120, top: 452, bottom: 440},
		{text: "[1] 2020 Census.", left: 48, right: 144, top: 95, bottom: 86},
	}
	h, layout, _ := buildPageContent(structurePage(lines, nil, meta, m, nil), meta)
	for _, want := range []string{`>Chapter 2</h2>`, `<ol start="7">`, `data-sr-noteref="1"`, `data-sr-note="1"`} {
		if !strings.Contains(h, want) {
			t.Errorf("missing %q in %s", want, h)
		}
	}
	checkLines(t, layout, true)
}

func TestNarrowGutter(t *testing.T) {
	s := &responses.GetPageTextStructured{}
	for i, c := range "ABCD" {
		x, y := float64(48+266*(i%2)), float64(650-16*(i/2))
		s.Chars = append(s.Chars, &responses.GetPageTextStructuredChar{Text: string(c), PointPosition: responses.CharPosition{Left: x, Right: x + 250, Top: y, Bottom: y - 12}})
	}
	got := structurePage(coalesceLines(collectRuns(s)), nil, PageMeta{WidthPt: 612, HeightPt: 792}, &Measures{bodySize: 12}, nil)
	if len(got) != 2 || got[0].text != "A C" || got[1].text != "B D" {
		t.Errorf("narrow gutter lost: %v", got)
	}
}

func TestTrackedHeadingRealSpace(t *testing.T) {
	s := &responses.GetPageTextStructured{}
	x := 0.
	for _, c := range "NEW WAY" {
		w := 5.
		if c == ' ' {
			w = 2.8
		}
		s.Chars = append(s.Chars, &responses.GetPageTextStructuredChar{Text: string(c), PointPosition: responses.CharPosition{Left: x, Right: x + w, Top: 700, Bottom: 690}})
		if c == ' ' {
			x += 3.1
		} else if c == 'W' && x < 20 {
			x += 5
		} else {
			x += 6.8
		}
	}
	if runs := collectRuns(s); len(runs) != 1 || runs[0].text != "NEW WAY" {
		t.Fatalf("space lost: %v", runs)
	}
}

func TestFlowGlyphEndsBeforePageRounding(t *testing.T) {
	// The physical right edge rounds up in page coordinates. The text layer
	// still has to fill 100% of the rounded rectangle, including on short lines.
	row := []glyph{
		{pdfRun: pdfRun{text: "挑", left: 10, right: 15, top: 90, bottom: 80}},
		{pdfRun: pdfRun{text: "选", left: 15, right: 20.006, top: 90, bottom: 80}},
	}
	lines := matchFlowRows(epub.PDFTextBlock{Text: "挑选", Rect: [4]float64{0, 0, 1, 1}}, [][]glyph{row}, PageMeta{WidthPt: 100, HeightPt: 100})
	if len(lines) != 1 || len(lines[0].Ends) != 2 || lines[0].Ends[1] != 10000 {
		t.Fatalf("incomplete line after rounding: %+v", lines)
	}
}

func TestSelectionGeometryRespectsExistingLineBudget(t *testing.T) {
	meta := PageMeta{WidthPt: 100, HeightPt: 100}
	rows := [][]glyph{{
		{pdfRun: pdfRun{text: "W", left: 10, right: 18, top: 90, bottom: 80}},
		{pdfRun: pdfRun{text: "i", left: 18, right: 20, top: 90, bottom: 80}},
	}}
	rect := [4]float64{.1, .1, .2, .2}
	line := epub.PDFTextLine{Text: "Wi", Rect: rect}
	block := epub.PDFTextBlock{Text: line.Text, Rect: rect, Lines: []epub.PDFTextLine{line}}
	layout := &epub.PDFPageLayout{Blocks: []epub.PDFTextBlock{block}}
	withEnds := line
	withEnds.Ends = []uint16{8000, 10000}
	extra := jsonSize(withEnds) - jsonSize(line)
	flow := strings.Repeat("x", maxPageHTMLBytes-jsonSize("")-jsonSize(layout.Blocks)-extra)

	attachSelectionGeometry(flow+"x", layout, rows, meta)
	if got := layout.Blocks[0].Lines; len(got) != 1 || got[0].Text != line.Text || got[0].Ends != nil {
		t.Fatalf("expected original line when character positions do not fit: %+v", got)
	}
	attachSelectionGeometry(flow, layout, rows, meta)
	if !slices.Equal(layout.Blocks[0].Lines[0].Ends, withEnds.Ends) || jsonSize(flow)+jsonSize(layout.Blocks) != maxPageHTMLBytes {
		t.Fatalf("expected exact character widths within the page budget: %+v", layout.Blocks)
	}
}

func TestPDFIdleReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "idle.pdf")
	if err := os.WriteFile(path, buildTestPDF(t), 0600); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		c := NewCache(1)
		defer c.Close()
		c.idleTimeout = time.Second
		read := func() {
			if info, err := c.Info(t.Context(), path); err != nil || info.PageCount != 3 {
				t.Fatalf("read PDF: %+v %v", info, err)
			}
		}
		t.Setenv("SIDEREAD_NO_PDF_IDLE_CLOSE", "1")
		read()
		file := c.entries.Front().Value.(*document).file
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if _, err := file.Stat(); err != nil {
			t.Fatal(err)
		}
		t.Setenv("SIDEREAD_NO_PDF_IDLE_CLOSE", "")
		read()
		time.Sleep(750 * time.Millisecond)
		read()
		time.Sleep(750 * time.Millisecond)
		synctest.Wait()
		if _, err := file.Stat(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if _, err := file.Stat(); err == nil || c.inst != nil || c.pool != nil || c.entries.Len() != 0 {
			t.Fatal("idle PDF resources retained")
		}
		read()
		c.Close()
		if _, err := c.Info(t.Context(), path); err == nil {
			t.Fatal("reopened closed cache")
		}
	})
}

func BenchmarkPDFCacheReopen(b *testing.B) {
	path := filepath.Join(b.TempDir(), "idle.pdf")
	if err := os.WriteFile(path, buildTestPDF(b), 0600); err != nil {
		b.Fatal(err)
	}
	c := NewCache(1)
	defer c.Close()
	for b.Loop() {
		if _, err := c.Info(b.Context(), path); err != nil {
			b.Fatal(err)
		}
		c.mu.Lock()
		c.release()
		c.mu.Unlock()
	}
}
