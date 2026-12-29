package pdf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"

	"agy-sideread/internal/store"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func newOCRStore(t *testing.T, dir string) *store.Store {
	t.Helper()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestDarklineOCR(t *testing.T) {
	t.Setenv("AGY_SIDEREAD_DISABLE_OCR", "")
	dir := t.TempDir()
	st := newOCRStore(t, dir)
	c := NewCache(1)
	c.ConfigureOCR(st, dir)
	path := filepath.Join(dir, "-scanned book.pdf")
	t.Setenv("EXPECTED_PDF", path)
	bin := filepath.Join(dir, "fake darkline")
	// The CLI returns one PageOcr object in displayed page points.
	script := `#!/bin/sh
[ "$#" = 7 ] && [ "$1" = ocr ] && [ "$2" = --pages ] && [ "$3" = 3 ] &&
[ "$4" = --force ] && [ "$5" = --json ] && [ "$6" = -- ] && [ "$7" = "$EXPECTED_PDF" ] || exit 1
echo '{"page":3,"width":400,"height":800,"lines":[{"text":"Scanned book","bbox":[50,100,300,200],"words":[{"text":"Scanned","quad":[[50,100],[200,100],[200,200],[50,200]],"confidence":0.99},{"text":"book","quad":[[205,100],[300,100],[300,200],[205,200]],"confidence":0.97}]}]}'
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGY_SIDEREAD_DISABLE_DARKLINE", "")
	t.Setenv("AGY_SIDEREAD_DARKLINE_BIN", bin)
	stamp := store.SourceStamp{MTime: 7, Size: 45}
	meta := PageMeta{Index: 2, Href: "page:3", WidthPt: 600, HeightPt: 1000}
	runs, err := c.ExtractOCRRuns(t.Context(), dir+"/./"+filepath.Base(path), stamp, meta, func() (image.Image, error) {
		t.Fatal("darkline should not render the page")
		return nil, nil
	})
	want := []pdfRun{{text: "Scanned book", left: 75, top: 875, right: 450, bottom: 750}}
	if err != nil || !reflect.DeepEqual(runs, want) {
		t.Fatalf("runs: %+v %v", runs, err)
	}
	rect := [4]float64{.125, .125, .75, .25}
	lines, engine, ok, err := st.GetPDFOCRPage(t.Context(), DocID(path), stamp, 2)
	if err != nil || !ok || engine != "darkline" || len(lines) != 1 || lines[0].Rect != rect || lines[0].Confidence != 0.98 {
		t.Fatalf("cache: %+v %q %v %v", lines, engine, ok, err)
	}
	t.Setenv("AGY_SIDEREAD_DISABLE_OCR", "1")
	meta.WidthPt = 400
	meta.HeightPt = 800
	cached, err := c.ExtractOCRRuns(t.Context(), path, stamp, meta, nil)
	if err != nil || len(cached) != 1 || !reflect.DeepEqual(cached[0], pdfRun{text: "Scanned book", left: 50, top: 700, right: 300, bottom: 600}) {
		t.Fatalf("rescaled cache: %+v %v", cached, err)
	}
	_, layout, blocks := buildPageContent(coalesceParagraphs(coalesceLines(cached)), meta)
	if len(layout.Blocks) != 1 || layout.Blocks[0].Rect != rect {
		t.Fatalf("layout: %+v", layout)
	}
	if err := st.PDFIndex("zotero:book", DocID(path), stamp, "builtin").IndexChapter(t.Context(), store.IndexedChapter{Href: meta.Href, Blocks: blocks}); err != nil {
		t.Fatal(err)
	}
	matches, _, err := st.Search(t.Context(), "zotero:book", "", "Scanned")
	if err != nil || len(matches) != 1 || matches[0].BlockID != layout.Blocks[0].BlockID {
		t.Fatalf("FTS results: %+v %v", matches, err)
	}
}

func TestOCRBlankAndFailure(t *testing.T) {
	dir := t.TempDir()
	st := newOCRStore(t, dir)
	c := NewCache(1)
	c.ConfigureOCR(st, dir)
	path := filepath.Join(dir, "scan.pdf")
	meta := PageMeta{WidthPt: 612, HeightPt: 792}
	stamp := store.SourceStamp{MTime: 1}
	calls := 0
	c.SetOCREngineForTest(func(context.Context, string, int, func() ([]byte, error)) ([]store.PDFOCRLine, string, error) {
		calls++
		if calls == 1 {
			return nil, "", errors.New("unavailable")
		}
		return nil, "test", nil
	})
	check := func(wantCalls int) {
		t.Helper()
		runs, err := c.ExtractOCRRuns(t.Context(), path, stamp, meta, nil)
		if err != nil || len(runs) != 0 || calls != wantCalls {
			t.Fatalf("runs: %+v err: %v calls: %d want %d", runs, err, calls, wantCalls)
		}
	}
	t.Setenv("AGY_SIDEREAD_DISABLE_OCR", "1")
	check(0)
	t.Setenv("AGY_SIDEREAD_DISABLE_OCR", "")
	check(1) // Provider errors are retryable.
	check(2)
	check(2) // Successful blank page.
	stamp.Size++
	check(3)
}

func TestVisionOCR(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Apple Vision requires macOS")
	}
	t.Setenv("AGY_SIDEREAD_DISABLE_OCR", "")
	dir := t.TempDir()
	bin := filepath.Join(dir, "darkline")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho '{}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGY_SIDEREAD_DISABLE_DARKLINE", "")
	t.Setenv("AGY_SIDEREAD_DARKLINE_BIN", bin)
	// Concurrent first use must publish one complete executable.
	var wg sync.WaitGroup
	var helpers [3]os.FileInfo
	for i := range helpers {
		wg.Go(func() {
			bin, err := visionHelper(t.Context(), dir)
			if err != nil {
				t.Error(err)
				return
			}
			helpers[i], err = os.Stat(bin)
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if t.Failed() || !os.SameFile(helpers[0], helpers[1]) || !os.SameFile(helpers[0], helpers[2]) {
		t.Fatal("concurrent Vision builds did not share the helper")
	}
	// The cached helper must be usable even without swiftc on PATH.
	t.Setenv("PATH", dir)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := visionOCR(cancelled, dir, func() ([]byte, error) {
		t.Fatal("rendered a page for a cancelled request")
		return nil, nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Vision: %v", err)
	}
	st := newOCRStore(t, dir)
	c := NewCache(1)
	c.ConfigureOCR(st, dir)
	path := filepath.Join(dir, "scan.pdf")
	meta := PageMeta{WidthPt: 600, HeightPt: 400}
	stamp := store.SourceStamp{MTime: 12, Size: 31}
	runs, err := c.ExtractOCRRuns(t.Context(), path, stamp, meta, func() (image.Image, error) {
		f, err := opentype.Parse(goregular.TTF)
		if err != nil {
			t.Fatal(err)
		}
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: 96, DPI: 72})
		if err != nil {
			t.Fatal(err)
		}
		defer face.Close()
		img := image.NewRGBA(image.Rect(0, 0, 1200, 800))
		draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
		d := font.Drawer{Dst: img, Src: image.Black, Face: face, Dot: fixed.P(120, 180)}
		d.DrawString("HELLO WORLD")
		return img, nil
	})
	var words []string
	for _, r := range runs {
		words = append(words, r.text)
		if r.bottom < 270 || r.top <= r.bottom || r.top > 400 || r.left >= r.right {
			t.Fatalf("unexpected upper-page geometry: %+v", r)
		}
	}
	if err != nil || !strings.Contains(strings.ToUpper(strings.Join(words, " ")), "HELLO WORLD") {
		t.Fatalf("Vision runs: %+v %v", runs, err)
	}
	t.Logf("Vision runs: %+v", runs)
	if files, err := os.ReadDir(filepath.Join(dir, "ocr-tmp")); err != nil || len(files) != 0 {
		t.Fatalf("temporary images: %v %v", files, err)
	}
	if bins, err := filepath.Glob(filepath.Join(dir, "bin", "sideread-vision-ocr-*")); err != nil || len(bins) != 1 {
		t.Fatalf("compiled helpers: %v %v", bins, err)
	}
	ro, err := store.OpenReadOnly(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	lines, engine, ok, err := ro.GetPDFOCRPage(t.Context(), DocID(path), stamp, meta.Index)
	if err != nil || !ok || engine != "vision" || len(lines) != len(runs) || lines[0].Confidence <= 0 {
		t.Fatalf("persisted lines: %+v %q %v %v", lines, engine, ok, err)
	}
	reader := NewCache(1)
	reader.ConfigureOCR(ro, dir)
	t.Setenv("AGY_SIDEREAD_DISABLE_OCR", "1")
	cached, err := reader.ExtractOCRRuns(t.Context(), path, stamp, meta, nil)
	if err != nil || !reflect.DeepEqual(runs, cached) {
		t.Fatalf("cached runs: %+v %v", cached, err)
	}
}

func TestScannedPDFChapterAndIndexShareOCRCache(t *testing.T) {
	dir := t.TempDir()
	st := newOCRStore(t, dir)
	c := NewCache(2)
	t.Cleanup(c.Close)
	c.ConfigureOCR(st, dir)

	scanPath := filepath.Join(dir, "image-only.pdf")
	writeImageOnlyPDFForOCRTest(t, scanPath)

	calls := 0
	c.SetOCREngineForTest(func(_ context.Context, _ string, pageIdx int, renderPNG func() ([]byte, error)) ([]store.PDFOCRLine, string, error) {
		calls++
		if pageIdx != 0 {
			return nil, "mock", nil
		}
		pngBytes, err := renderPNG()
		if err != nil || len(pngBytes) < 64 {
			return nil, "", fmt.Errorf("renderPNG failed: len=%d err=%v", len(pngBytes), err)
		}
		return []store.PDFOCRLine{
			{Text: "Scanned Jurisprudence Heading", Rect: [4]float64{0.1, 0.12, 0.82, 0.18}, Confidence: 0.99},
			{Text: "Recognized body line for full-text search.", Rect: [4]float64{0.1, 0.24, 0.85, 0.29}, Confidence: 0.97},
		}, "mock", nil
	})

	idxEntry, err := c.IndexPage(t.Context(), scanPath, 0)
	if err != nil {
		t.Fatalf("IndexPage page 0: %v", err)
	}
	if calls != 1 || len(idxEntry.Blocks) == 0 {
		t.Fatalf("IndexPage OCR calls=%d blocks=%+v", calls, idxEntry.Blocks)
	}
	blankEntry, err := c.IndexPage(t.Context(), scanPath, 1)
	if err != nil {
		t.Fatalf("IndexPage blank page 1: %v", err)
	}
	if calls != 1 || len(blankEntry.Blocks) != 0 {
		t.Fatalf("0-object blank page should not invoke OCR: calls=%d blocks=%+v", calls, blankEntry.Blocks)
	}

	ch, chBlocks, err := c.Chapter(t.Context(), scanPath, "zotero:item1", "page:1", nil)
	if err != nil {
		t.Fatalf("Chapter page 1: %v", err)
	}
	if calls != 1 {
		t.Fatalf("Chapter should hit SQLite OCR cache from IndexPage, got calls=%d", calls)
	}
	if !reflect.DeepEqual(idxEntry.Blocks, chBlocks) {
		t.Fatalf("IndexPage blocks %+v != Chapter blocks %+v", idxEntry.Blocks, chBlocks)
	}
	if !strings.Contains(ch.HTML, "Recognized body line") || ch.PDFPage == nil || len(ch.PDFPage.Blocks) != len(chBlocks) {
		t.Fatalf("unexpected Chapter output: html=%s layout=%+v", ch.HTML, ch.PDFPage)
	}
}

func writeImageOnlyPDFForOCRTest(t *testing.T, path string) {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, 8)
	writeObj := func(id int, body string) {
		offsets[id] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", id, body)
	}
	imgStream := "\xf0\xf0\xf0\x20\x20\x20\x20\x20\x20\xf0\xf0\xf0"
	contentStream := "q 400 0 0 600 72 96 cm /Im1 Do Q"
	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObj(2, "<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>")
	writeObj(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /XObject << /Im1 5 0 R >> >> /Contents 6 0 R >>")
	writeObj(4, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>")
	writeObj(5, fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width 2 /Height 2 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Length %d >>\nstream\n%s\nendstream", len(imgStream), imgStream))
	writeObj(6, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(contentStream), contentStream))
	xrefOffset := buf.Len()
	buf.WriteString("xref\n0 7\n0000000000 65535 f \n")
	for id := 1; id <= 6; id++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[id])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size 7 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xrefOffset)
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestOCRMalformedResultsAreNotBlankPages(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "darkline")
	script := `#!/bin/sh
echo '{"page":1,"width":400,"height":800,"lines":[{"text":"bad","bbox":[null,100,300,200]}]}'
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGY_SIDEREAD_DISABLE_DARKLINE", "")
	t.Setenv("AGY_SIDEREAD_DARKLINE_BIN", bin)
	if lines, err := darklineOCR(t.Context(), filepath.Join(dir, "scan.pdf"), 0); err == nil {
		t.Errorf("accepted malformed Darkline bounds: %+v", lines)
	}
	for _, result := range []string{"null", "[{}]", `[{"text":"bad","bbox":[null,0,1,1]}]`, `[{"text":"inverted","bbox":[0.8,0.2,0.1,0.5]}]`} {
		if lines, err := decodeVisionLines([]byte(result)); err == nil {
			t.Errorf("accepted malformed Vision result %s: %+v", result, lines)
		}
	}
	if lines, err := decodeVisionLines([]byte("[]")); err != nil || len(lines) != 0 {
		t.Fatalf("blank Vision result: %+v %v", lines, err)
	}
	mixedNoise := `[{"text":"   ","bbox":[0.1,0.1,0.4,0.2]},{"text":"|","bbox":[-0.05,0.1,0,0.2]},{"text":"Kept body line","bbox":[0.1,0.2,0.8,0.25],"confidence":0.95}]`
	if lines, err := decodeVisionLines([]byte(mixedNoise)); err != nil || len(lines) != 1 || lines[0].Text != "Kept body line" {
		t.Fatalf("expected degenerate noise lines skipped and valid line kept: %+v %v", lines, err)
	}
}
