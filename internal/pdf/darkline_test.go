package pdf

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"agy-sideread/internal/store"
)

func fakeDarkline(t *testing.T, body string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "darkline")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$0.calls\"\n"+body+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGY_SIDEREAD_DARKLINE_BIN", bin)
	t.Setenv("AGY_SIDEREAD_DISABLE_DARKLINE", "")
	return bin
}

func darklinePDF(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "-sample book.pdf")
	// Keep xref offsets intact while removing the fixture's trailing blank page.
	pdf := bytes.Replace(buildTestPDF(t), []byte("5 0 R] /Count 3"), []byte("     ] /Count 2"), 1)
	if err := os.WriteFile(path, pdf, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

const richFlow = `{"schema":"reader.flow/1","first_page":1,"page_count":2,"body_size":10.5,"blocks":[
 {"kind":"page","page":1,"empty":false,"reflows":true},
 {"kind":"title","spans":[{"text":"Reader <flow>"}],"source":[{"page":1,"rects":[[153,99,306,198],[120,198,459,297]],"chars":[0,13]}]},
 {"kind":"heading","level":1,"spans":[{"text":"Section"}]},
 {"kind":"heading","level":3,"spans":[{"text":"Detail"}]},
 {"kind":"heading","level":6,"spans":[{"text":"Example"}]},
 {"kind":"para","spans":[{"text":"A","bold":true},{"text":"B","italic":true},{"text":"<&","code":true},
 {"text":"x","sup":true},{"text":"web","link":{"uri":"https://example.org/?a=1&b=2"}},
 {"text":"next","link":{"page":2,"top":120}},{"text":"1","note":1,"link":{"page":1}},
 {"text":"bad","link":{"uri":"javascript:alert(1)"}},{"text":"far","link":{"page":3}}]},
 {"kind":"caption","spans":[{"text":"Caption"}]},
 {"kind":"list","ordered":true,"items":[{"depth":0,"number":4,"spans":[{"text":"One"}]},{"depth":0,"number":5,"spans":[{"text":"Two"}]}]},
 {"kind":"list","ordered":false,"items":[{"depth":0,"spans":[{"text":"Bullet"}]}]},
 {"kind":"code","lines":["x < y","z"]},
 {"kind":"table","header_rows":1,"rows":[["stale",""],["",""],["",""]],"kept":[0,1],"cells":[
 {"row":0,"rows":1,"at":0,"cols":2,"text":"Header"},
 {"row":1,"rows":1,"at":1,"cols":1,"text":"R"},
 {"row":1,"rows":2,"at":0,"cols":1,"text":"L"},
 {"row":2,"rows":1,"at":1,"cols":1,"text":"<end>"}],"region":{"page":1,"rect":[0,0,612,396]}},
 {"kind":"table","rows":[["A","B"],["C","D"]]},
 {"kind":"figure","alt":"Fig \"1\"","region":{"page":1,"rect":[153,99,459,396]},"source":[{"page":2,"rects":[[1,2,3,4]]}]},
 {"kind":"para","spans":[{"text":"Bottom paragraph on page one"}],"source":[{"page":1,"rects":[[0,396,306,792]],"chars":[0,28]}]},
 {"kind":"page","page":2},
 {"kind":"footnote","n":1,"mark":"1","spans":[{"text":"Definition"}],"source":[{"page":2,"rects":[[0,700,612,792]]}]}
]}`

func TestDarklineFlow(t *testing.T) {
	path := darklinePDF(t)
	bin := fakeDarkline(t, `[ "$#" = 7 ] && [ "$7" = "$EXPECTED_PDF" ] || exit 1
echo 'diagnostic' >&2
cat <<'JSON'
`+richFlow+`
JSON`)
	t.Setenv("EXPECTED_PDF", path)
	c := NewCache(1)
	defer c.Close()
	for i := range 2 {
		ch, blocks, err := c.Chapter(t.Context(), path, DocID(path), PageHref(i), nil)
		if err != nil {
			t.Fatal(err)
		}
		indexed, err := c.IndexPage(t.Context(), path, i)
		if err != nil || !slices.Equal(indexed.Blocks, blocks) || len(ch.PDFPage.Blocks) != len(blocks) {
			t.Fatalf("index/page mismatch: %v %v", indexed, err)
		}
		checkLines(t, ch.PDFPage, false)
		for j, b := range blocks {
			l := ch.PDFPage.Blocks[j]
			if l.BlockID != b.BlockID || l.Text != b.Text || strings.Count(ch.HTML, `data-block-id="`+b.BlockID+`"`) != 1 {
				t.Fatalf("anchor mismatch: %+v %+v", b, l)
			}
		}
		if i == 1 {
			if len(blocks) != 1 || blocks[0].Text != "Definition" || !strings.Contains(ch.HTML, `<aside data-sr-note="1" data-anchor="fn-df-1" id="sr-a-fn-df-1" data-block-id="b0">`) {
				t.Fatalf("page 2: %s", ch.HTML)
			}
			continue
		}
		if len(blocks) != 13 {
			t.Fatalf("expected 13 flow blocks: %s", ch.HTML)
		}
		for _, want := range []string{
			`<h2 data-block-id="b0">Reader &lt;flow&gt;</h2>`, `<h2 data-block-id="b1">Section`, `<h3 data-block-id="b2">Detail`, `<h4 data-block-id="b3">Example`,
			`<strong>A</strong><em>B</em><code>&lt;&amp;</code><sup>x</sup>`,
			`<a href="https://example.org/?a=1&amp;b=2" rel="noopener noreferrer" target="_blank">web</a>`,
			`<a href="#" data-sr-href="page:2">next</a>`,
			`<a href="#sr-a-fn-df-1" data-sr-href="page:2" data-sr-fragment="fn-df-1" data-sr-noteref="1">1</a>`,
			`<p class="pdf-caption" data-block-id="b5">Caption`, `<ol start="4" data-block-id="b6">`, `<ul data-block-id="b7">`,
			"<pre data-block-id=\"b8\"><code>x &lt; y\nz</code></pre>",
			`<table data-block-id="b9"><thead><tr><th colspan="2">Header</th>`, `<tbody><tr><td rowspan="2">L</td>`, `<td>&lt;end&gt;</td>`,
			`<table data-block-id="b10"><tbody><tr><td>A</td>`,
			`<figure class="pdf-figure" data-block-id="b11"><img class="sr-deferred-img" data-sr-asset="pdf:crop:0:0.25,0.125,0.75,0.5" alt="Fig &#34;1&#34;">`,
		} {
			if !strings.Contains(ch.HTML, want) {
				t.Errorf("missing %q in %s", want, ch.HTML)
			}
		}
		if strings.Contains(ch.HTML, "javascript:") || strings.Contains(ch.HTML, "page:3") || strings.Contains(ch.HTML, "stale") {
			t.Errorf("unexpected markup: %s", ch.HTML)
		}
		for j, want := range map[int]string{4: "AB<&xwebnext1badfar", 6: "One\nTwo", 8: "x < y\nz", 9: "Header\nL\tR\n<end>", 10: "A\tB\nC\tD", 11: "", 12: "Bottom paragraph on page one"} {
			if blocks[j].Text != want {
				t.Errorf("block %d: %q", j, blocks[j].Text)
			}
		}
		for j, want := range map[int][4]float64{0: {120.0 / 612, .125, .75, .375}, 11: {.25, .125, .75, .5}, 12: {0, .5, .5, 1}} {
			if got := ch.PDFPage.Blocks[j].Rect; got != want {
				t.Errorf("block %d rect %v want %v", j, got, want)
			}
		}
	}
	calls, err := os.ReadFile(bin + ".calls")
	if err != nil || string(calls) != "export --to json --pages 1-2 -- "+path+"\n" {
		t.Fatalf("export calls: %s %v", calls, err)
	}
}

func TestDarklineFallback(t *testing.T) {
	c := NewCache(1)
	defer c.Close()
	for _, tc := range []struct{ name, body string }{
		{"absent", ""},
		{"disabled", ""},
		{"exit", "exit 7"},
		{"invalid", "echo '{'"},
		{"missing-text", `echo '{"schema":"reader.flow/1","blocks":[{"kind":"page","page":1},{"kind":"para"}]}'`},
		{"empty-span", `echo '{"schema":"reader.flow/1","blocks":[{"kind":"page","page":1},{"kind":"para","spans":[{},{"text":" "}]}]}'`},
		{"schema", "echo '" + strings.Replace(richFlow, "reader.flow/1", "reader.flow/2", 1) + "'"},
		{"fixed", "echo '" + strings.Replace(richFlow, `"reflows":true`, `"reflows":false`, 1) + "'"},
		{"empty", "echo '" + strings.Replace(richFlow, `"empty":false`, `"empty":true`, 1) + "'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := darklinePDF(t)
			bin := fakeDarkline(t, tc.body)
			switch tc.name {
			case "absent":
				t.Setenv("AGY_SIDEREAD_DARKLINE_BIN", "")
				t.Setenv("PATH", t.TempDir())
			case "disabled":
				t.Setenv("AGY_SIDEREAD_DISABLE_DARKLINE", "1")
			}
			ch, blocks, err := c.Chapter(t.Context(), path, DocID(path), "page:1", nil)
			if err != nil || !strings.Contains(ch.HTML, "Active Reading") {
				t.Fatalf("fallback: %s %v", ch.HTML, err)
			}
			indexed, err := c.IndexPage(t.Context(), path, 0)
			if err != nil || !slices.Equal(indexed.Blocks, blocks) {
				t.Fatalf("fallback index: %v %v", indexed, err)
			}
			calls, _ := os.ReadFile(bin + ".calls")
			if (len(calls) == 0) != (tc.name == "absent" || tc.name == "disabled") {
				t.Errorf("calls %q", calls)
			}
		})
	}
}

func TestDarklineEmptyPageOCR(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scan.pdf")
	writeImageOnlyPDFForOCRTest(t, path)
	t.Setenv("AGY_SIDEREAD_DISABLE_OCR", "")
	bin := fakeDarkline(t, `case "$1" in
 export) echo '{"schema":"reader.flow/1","first_page":1,"page_count":2,"blocks":[{"kind":"page","page":1,"empty":true},{"kind":"para","spans":[{"text":"wrong"}]}]}' ;;
 ocr) echo '{"page":1,"width":612,"height":792,"lines":[{"text":"Recognized scan","bbox":[10,75,300,105]}]}' ;;
esac`)
	c := NewCache(1)
	defer c.Close()
	indexed, err := c.IndexPage(t.Context(), path, 0)
	calls, _ := os.ReadFile(bin + ".calls")
	if err != nil || len(indexed.Blocks) == 0 || indexed.Blocks[0].Text != "Recognized scan" || strings.Count(string(calls), "\n") != 2 {
		t.Fatalf("OCR: %v %v %q", indexed, err, calls)
	}
	t.Setenv("AGY_SIDEREAD_DISABLE_DARKLINE", "1")
	if _, err := darklineOCR(t.Context(), path, 0); err == nil {
		t.Fatal("disabled darkline OCR ran")
	}
}

func TestDarklinePageBudget(t *testing.T) {
	path := darklinePDF(t)
	bin := fakeDarkline(t, `cat "$0.json"`)
	payload := fmt.Sprintf(`{"schema":"reader.flow/1","first_page":1,"page_count":2,"blocks":[{"kind":"page","page":1},{"kind":"para","spans":[{"text":"%s"}]},{"kind":"page","page":2},{"kind":"para","spans":[{"text":"first"}]},{"kind":"para","spans":[{"text":"%s"}]}]}`, strings.Repeat("文<&", 110000), strings.Repeat("&", 200000))
	if err := os.WriteFile(bin+".json", []byte(payload), 0600); err != nil {
		t.Fatal(err)
	}
	c := NewCache(1)
	defer c.Close()
	for i := range 2 {
		ch, b, err := c.Chapter(t.Context(), path, DocID(path), PageHref(i), nil)
		if err != nil {
			t.Fatal(err)
		}
		indexed, err := c.IndexPage(t.Context(), path, i)
		h, _ := json.Marshal(ch.HTML)
		j, _ := json.Marshal(ch.PDFPage.Blocks)
		if err != nil || len(h)+len(j) > 380<<10 || len(b) != 1 || !utf8.ValidString(ch.HTML) || !slices.Equal(indexed.Blocks, b) || b[0].Text != ch.PDFPage.Blocks[0].Text {
			t.Fatalf("page %d: %d bytes, %d blocks, %v", i, len(h)+len(j), len(b), err)
		}
		if i == 0 && (!strings.HasPrefix(b[0].Text, "文<&") || !strings.HasSuffix(b[0].Text, "…")) || i == 1 && b[0].Text != "first" {
			t.Fatal("incorrect truncation")
		}
	}
}

func TestDarklineWindowBoundaries(t *testing.T) {
	bin := fakeDarkline(t, `case "$5" in
 1-6) echo '{"schema":"reader.flow/1","first_page":1,"page_count":6,"blocks":[{"kind":"page","page":1},{"kind":"para","spans":[{"text":"first"}]},{"kind":"page","page":6},{"kind":"para","spans":[{"text":"sixth"}]}]}' ;;
 7-8) echo '{"schema":"reader.flow/1","first_page":7,"page_count":2,"blocks":[{"kind":"page","page":7},{"kind":"para","spans":[{"text":"seventh"}]},{"kind":"page","page":8,"reflows":false},{"kind":"para","spans":[{"text":"skip"}]}]}' ;;
 *) exit 1 ;;
esac`)
	t.Setenv("AGY_SIDEREAD_DARKLINE_BIN", "")
	t.Setenv("PATH", filepath.Dir(bin))
	d := document{path: "-relative.pdf", info: BookInfo{PageCount: 8}}
	if d.darklinePage(t.Context(), 0) != nil {
		t.Fatal("used relative path")
	}
	d.path = darklinePDF(t)
	for _, tc := range []struct {
		i    int
		want string
	}{{5, "sixth"}, {7, ""}, {6, "seventh"}, {0, "first"}} {
		page := d.darklinePage(t.Context(), tc.i)
		if tc.want == "" {
			if page != nil && !page.fixed {
				t.Fatal("used fixed page")
			}
			continue
		}
		if page == nil {
			t.Fatalf("missing page %d", tc.i+1)
		}
		_, _, blocks := page.content(PageMeta{Index: tc.i, WidthPt: 612, HeightPt: 792}, 8)
		if len(blocks) != 1 || blocks[0].Text != tc.want {
			t.Errorf("page %d: %v", tc.i+1, blocks)
		}
	}
	t.Setenv("AGY_SIDEREAD_DISABLE_DARKLINE", "1")
	if d.darklinePage(t.Context(), 0) != nil {
		t.Fatal("returned disabled cache entry")
	}
	calls, err := os.ReadFile(bin + ".calls")
	if err != nil || string(calls) != "export --to json --pages 1-6 -- "+d.path+"\nexport --to json --pages 7-8 -- "+d.path+"\n" {
		t.Fatalf("%s %v", calls, err)
	}
}

func TestDarklineContinuationAndStamp(t *testing.T) {
	path := darklinePDF(t)
	if err := os.WriteFile(path, buildTestPDF(t,
		"BT /F1 12 Tf 72 120 Td (Physical page one start) Tj ET",
		"BT /F1 12 Tf 72 700 Td (Physical page two continuation) Tj ET",
	), 0600); err != nil {
		t.Fatal(err)
	}
	bin := fakeDarkline(t, `echo '{"schema":"reader.flow/1","first_page":1,"page_count":2,"blocks":[
 {"kind":"page","page":1},{"kind":"para","source":[{"page":1,"rects":[[72,660,300,680]]},{"page":2,"rects":[[72,80,320,100]]}],"spans":[{"text":"Physical page one start Physical page two continuation"}]},
 {"kind":"page","page":2,"reflows":true}]}'`)
	c := NewCache(1)
	defer c.Close()
	next, err := c.IndexPage(t.Context(), path, 1)
	if err != nil || len(next.Blocks) != 0 {
		t.Fatalf("duplicate continuation in FTS index: %v %v", next, err)
	}
	ch1, b1, err := c.Chapter(t.Context(), path, DocID(path), "page:1", nil)
	if err != nil || len(b1) != 1 || b1[0].Text != "Physical page one start Physical page two continuation" {
		t.Fatalf("owner flow/FTS blocks: %v %v", ch1, err)
	}
	// Original Page Mode on page 1 must only expose physical page-1 text (never page-2 text in page-1 crop quotes).
	if len(ch1.PDFPage.Blocks) != 1 || ch1.PDFPage.Blocks[0].Text != "Physical page one start" {
		t.Fatalf("page 1 physical layout leaked page-2 text: %+v", ch1.PDFPage.Blocks)
	}
	// Original Page Mode on page 2 must still expose page-2's physical continuation text for selection/crops,
	// and Flow HTML must render the continuation prose instead of a blank page while FTS blocks stay deduplicated.
	ch2, b2, err := c.Chapter(t.Context(), path, DocID(path), "page:2", nil)
	if err != nil || len(b2) != 0 || len(ch2.PDFPage.Blocks) != 1 || ch2.PDFPage.Blocks[0].Text != "Physical page two continuation" || !strings.Contains(ch2.HTML, "Physical page two continuation") {
		t.Fatalf("page 2 physical layout/flow missing continuation: html=%s flowBlocks=%+v layout=%+v err=%v", ch2.HTML, b2, ch2.PDFPage.Blocks, err)
	}
	if err := os.WriteFile(path, buildTestPDF(t), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.IndexPage(t.Context(), path, 0); err != nil {
		t.Fatal(err)
	}
	calls, err := os.ReadFile(bin + ".calls")
	if err != nil || strings.Count(string(calls), "\n") != 2 || !strings.Contains(string(calls), "--pages 1-3 --") {
		t.Fatalf("stamp refresh: %s %v", calls, err)
	}
}

func TestDarklineFootnoteOnFixedPage(t *testing.T) {
	path := darklinePDF(t)
	data := buildTestPDF(t, "BT /F1 12 Tf 72 500 Td (Original) Tj ET",
		"BT /F1 12 Tf 72 500 Td (Body with [1]) Tj /F1 9 Tf 0 -400 Td ([1] Fixed page definition) Tj ET")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	fakeDarkline(t, `echo '{"schema":"reader.flow/1","first_page":1,"page_count":3,"blocks":[
 {"kind":"page","page":1},{"kind":"para","spans":[{"text":"Reader reference"},{"text":"1","note":7}]},
 {"kind":"page","page":2,"reflows":false},{"kind":"footnote","n":7,"mark":"1","spans":[{"text":"Ignored"}]}]}'`)
	c := NewCache(1)
	defer c.Close()
	ref, _, err := c.Chapter(t.Context(), path, DocID(path), "page:1", nil)
	if err != nil || !strings.Contains(ref.HTML, `data-sr-href="page:2" data-sr-fragment="fn-df-7"`) {
		t.Fatalf("%s %v", ref.HTML, err)
	}
	target, _, err := c.Chapter(t.Context(), path, DocID(path), "page:2", nil)
	if err != nil || !strings.Contains(target.HTML, "Fixed page definition") || !strings.Contains(target.HTML, `id="sr-a-fn-p2-1"`) || !strings.Contains(target.HTML, `data-anchor="fn-df-7"`) {
		t.Fatalf("%s %v", target.HTML, err)
	}
}

func TestRealDarklineBinaryIntegration(t *testing.T) {
	t.Setenv("AGY_SIDEREAD_DISABLE_DARKLINE", "")
	t.Setenv("AGY_SIDEREAD_DISABLE_OCR", "")
	bin, err := resolveDarklineBin()
	if err != nil {
		t.Skip("darkline CLI is not installed on PATH")
	}
	verOut, err := exec.CommandContext(t.Context(), bin, "--version").Output()
	if err != nil || !strings.HasPrefix(strings.TrimSpace(string(verOut)), "darkline ") {
		t.Skipf("skipping real darkline integration: %v (%q)", err, verOut)
	}
	if got := ActiveEngine(); got != "darkline" {
		t.Fatalf("ActiveEngine() = %q, want darkline", got)
	}

	dir := t.TempDir()
	st := newOCRStore(t, dir)
	c := NewCache(2)
	t.Cleanup(c.Close)
	c.ConfigureOCR(st, dir)

	textPDF := filepath.Join(dir, "real-flow.pdf")
	if err := os.WriteFile(textPDF, buildTestPDF(t), 0600); err != nil {
		t.Fatal(err)
	}
	ch, blocks, err := c.Chapter(t.Context(), textPDF, DocID(textPDF), "page:1", nil)
	if err != nil {
		t.Fatalf("real darkline Chapter(page:1): %v", err)
	}
	idx, err := c.IndexPage(t.Context(), textPDF, 0)
	if err != nil || !slices.Equal(idx.Blocks, blocks) || len(blocks) < 2 {
		t.Fatalf("real darkline IndexPage mismatch: idx=%+v blocks=%+v err=%v", idx, blocks, err)
	}
	checkLines(t, ch.PDFPage, false)
	var joined strings.Builder
	for _, b := range blocks {
		joined.WriteString(b.Text)
		joined.WriteByte('\n')
	}
	for _, want := range []string{"Chapter One: Active Reading", "Liquid workspace anchors quotes to coordinates."} {
		if !strings.Contains(joined.String(), want) {
			t.Fatalf("real darkline flow output missing %q: %q", want, joined.String())
		}
	}

	blankPDF := filepath.Join(dir, "blank.pdf")
	textSeedPDF := filepath.Join(dir, "seed.pdf")
	pngPage := filepath.Join(dir, "page.png")
	scannedPDF := filepath.Join(dir, "scanned.pdf")
	for _, args := range [][]string{
		{"create", "-o", blankPDF, "--pages", "1"},
		{"add-text", blankPDF, "--page", "1", "--at", "72,120", "--size", "28", "--text", "SIDEREAD REAL OCR 2026", "-o", textSeedPDF},
		{"render", textSeedPDF, "--pages", "1", "-o", pngPage},
		{"images-to-pdf", pngPage, "-o", scannedPDF},
	} {
		if out, err := exec.CommandContext(t.Context(), bin, args...).CombinedOutput(); err != nil {
			t.Fatalf("darkline %v failed: %v\n%s", args, err, out)
		}
	}
	scanIdx, err := c.IndexPage(t.Context(), scannedPDF, 0)
	if err != nil || len(scanIdx.Blocks) == 0 {
		t.Fatalf("real darkline OCR IndexPage: %+v %v", scanIdx, err)
	}
	scanCh, scanBlocks, err := c.Chapter(t.Context(), scannedPDF, DocID(scannedPDF), "page:1", nil)
	if err != nil || !slices.Equal(scanIdx.Blocks, scanBlocks) || !strings.Contains(strings.ToUpper(scanCh.HTML), "SIDEREAD REAL OCR 2026") {
		t.Fatalf("real darkline OCR Chapter: blocks=%+v html=%s err=%v", scanBlocks, scanCh.HTML, err)
	}
	stamp, err := store.Stamp(scannedPDF)
	if err != nil {
		t.Fatal(err)
	}
	ocrLines, engine, ok, err := st.GetPDFOCRPage(t.Context(), DocID(scannedPDF), stamp, 0)
	if err != nil || !ok || engine != "darkline" || len(ocrLines) == 0 || ocrLines[0].Confidence <= 0 {
		t.Fatalf("real darkline OCR SQLite cache: lines=%+v engine=%q ok=%v err=%v", ocrLines, engine, ok, err)
	}

	// Non-full-page image on a zero-text page requires `darkline ocr --force`;
	// without --force, darkline skips pages lacking a single large image.
	stampSeedPDF := filepath.Join(dir, "stamp-seed.pdf")
	stampPNG := filepath.Join(dir, "stamp.png")
	smallImgPDF := filepath.Join(dir, "small-img.pdf")
	for _, args := range [][]string{
		{"add-text", blankPDF, "--page", "1", "--at", "20,400", "--size", "160", "--text", "STAMP", "-o", stampSeedPDF},
		{"render", stampSeedPDF, "--pages", "1", "-o", stampPNG},
		{"add-image", blankPDF, "--page", "1", "--image", stampPNG, "--box", "72,100,120,150", "-o", smallImgPDF},
	} {
		if out, err := exec.CommandContext(t.Context(), bin, args...).CombinedOutput(); err != nil {
			t.Fatalf("darkline %v failed: %v\n%s", args, err, out)
		}
	}
	smallCh, smallBlocks, err := c.Chapter(t.Context(), smallImgPDF, DocID(smallImgPDF), "page:1", nil)
	if err != nil || len(smallBlocks) == 0 || !strings.Contains(strings.ToUpper(smallCh.HTML), "STAMP") {
		t.Fatalf("real darkline --force small-image OCR failed: blocks=%+v html=%s err=%v", smallBlocks, smallCh.HTML, err)
	}
}

func TestFlowSelectionPreservesIndexAndPhysicalRows(t *testing.T) {
	path := darklinePDF(t)
	fakeDarkline(t, `echo '{"schema":"reader.flow/1","first_page":1,"page_count":2,"blocks":[
 {"kind":"page","page":1},{"kind":"para","spans":[{"text":"Liquid workspace anchors quotes to coordinates.  Second line of the opening paragraph."}],"source":[{"page":1,"rects":[[65,91,380,136]]}]},
 {"kind":"page","page":2},{"kind":"para","spans":[{"text":"Different wording"}],"source":[{"page":2,"rects":[[65,60,380,142]]}]}]}'`)
	c := NewCache(1)
	defer c.Close()
	ch, blocks, err := c.Chapter(t.Context(), path, DocID(path), "page:1", nil)
	if err != nil {
		t.Fatal(err)
	}
	indexed, err := c.IndexPage(t.Context(), path, 0)
	if err != nil || !slices.Equal(indexed.Blocks, blocks) || len(blocks) != 1 || ch.PDFPage.Blocks[0].Text != blocks[0].Text {
		t.Fatalf("index changed: %v %v", indexed, err)
	}
	checkLines(t, ch.PDFPage, true)
	lines := ch.PDFPage.Blocks[0].Lines
	if len(lines) != 2 || strings.TrimSpace(lines[1].Text) != "Second line of the opening paragraph." || lines[0].Rect[3] >= lines[1].Rect[1] {
		t.Fatalf("expected two physical rows: %+v", lines)
	}
	for _, line := range lines {
		if len(line.Ends) != len([]rune(line.Text)) || !slices.IsSorted(line.Ends) || line.Ends[len(line.Ends)-1] != 10000 {
			t.Fatalf("invalid glyph positions: %+v", line)
		}
	}
	other, _, err := c.Chapter(t.Context(), path, DocID(path), "page:2", nil)
	if err != nil || len(other.PDFPage.Blocks[0].Lines) != 0 {
		t.Fatalf("unexpected match: %v %v", other.PDFPage, err)
	}
}
