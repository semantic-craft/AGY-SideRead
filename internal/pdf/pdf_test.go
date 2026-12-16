package pdf

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agy-sideread/internal/epub"
)

func buildTestPDF(t *testing.T) []byte {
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

	writeObj(1, "<< /Type /Catalog /Pages 2 0 R /Outlines 8 0 R >>")
	writeObj(2, "<< /Type /Pages /Kids [3 0 R 4 0 R 5 0 R] /Count 3 >>")
	writeObj(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 6 0 R >> >> /Contents 7 0 R >>")
	writeObj(4, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 6 0 R >> >> /Contents 10 0 R >>")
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
	c := NewCache(4)
	c.Close()
	if c.pool != nil || c.inst != nil {
		t.Fatal("expected lazy PDF cache not to initialize WASM pool when unused")
	}
}

func TestPDFPipelineStructuredTextBookmarksAndAssets(t *testing.T) {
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
	r0 := ch1.PDFPage.Blocks[0].Rect
	if r0[0] <= 0 || r0[2] <= r0[0] || r0[2] > 1 || r0[1] <= 0 || r0[1] >= 0.25 || r0[3] <= r0[1] {
		t.Fatalf("expected top-left normalized rect near top of page, got %+v", r0)
	}
	if !strings.HasPrefix(ch1.HTML, `<article class="pdf-flow"><p data-block-id="b0">`) {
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
