package pdf

import (
	"context"
	"errors"
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"runtime"
	"slices"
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
[ "$#" = 5 ] && [ "$1" = ocr ] && [ "$2" = "$EXPECTED_PDF" ] &&
[ "$3" = --pages ] && [ "$4" = 3 ] && [ "$5" = --json ] || exit 1
echo '{"page":3,"width":400,"height":800,"lines":[{"text":"Scanned book","bbox":[50,100,300,200],"words":[{"text":"Scanned","quad":[[50,100],[200,100],[200,200],[50,200]],"confidence":0.98}]}]}'
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGY_SIDEREAD_DARKLINE_BIN", bin)
	stamp := store.SourceStamp{MTime: 7, Size: 45}
	meta := PageMeta{Index: 2, Href: "page:3", WidthPt: 600, HeightPt: 1000}
	runs, err := c.ExtractOCRRuns(t.Context(), dir+"/./"+filepath.Base(path), stamp, meta, func() (image.Image, error) {
		t.Fatal("darkline should not render the page")
		return nil, nil
	})
	want := []pdfRun{{text: "Scanned book", left: 75, top: 875, right: 450, bottom: 750}}
	if err != nil || !slices.Equal(runs, want) {
		t.Fatalf("runs: %+v %v", runs, err)
	}
	rect := [4]float64{.125, .125, .75, .25}
	lines, engine, ok, err := st.GetPDFOCRPage(t.Context(), DocID(path), stamp, 2)
	if err != nil || !ok || engine != "darkline" || len(lines) != 1 || lines[0].Rect != rect {
		t.Fatalf("cache: %+v %q %v %v", lines, engine, ok, err)
	}
	t.Setenv("AGY_SIDEREAD_DISABLE_OCR", "1")
	meta.WidthPt = 400
	meta.HeightPt = 800
	cached, err := c.ExtractOCRRuns(t.Context(), path, stamp, meta, nil)
	if err != nil || len(cached) != 1 || cached[0] != (pdfRun{"Scanned book", 50, 700, 300, 600}) {
		t.Fatalf("rescaled cache: %+v %v", cached, err)
	}
	_, layout, blocks := buildPageContent(coalesceParagraphs(coalesceLines(cached)), meta)
	if len(layout.Blocks) != 1 || layout.Blocks[0].Rect != rect {
		t.Fatalf("layout: %+v", layout)
	}
	if err := st.IndexChapter(t.Context(), "zotero:book", stamp, store.IndexedChapter{Href: meta.Href, Blocks: blocks}); err != nil {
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
	if err != nil || !slices.Equal(runs, cached) {
		t.Fatalf("cached runs: %+v %v", cached, err)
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
	t.Setenv("AGY_SIDEREAD_DARKLINE_BIN", bin)
	if lines, err := darklineOCR(t.Context(), filepath.Join(dir, "scan.pdf"), 0); err == nil {
		t.Errorf("accepted malformed Darkline bounds: %+v", lines)
	}
	for _, result := range []string{"null", "[{}]", `[{"text":"bad","bbox":[null,0,1,1]}]`} {
		if lines, err := decodeVisionLines([]byte(result)); err == nil {
			t.Errorf("accepted malformed Vision result %s: %+v", result, lines)
		}
	}
	if lines, err := decodeVisionLines([]byte("[]")); err != nil || len(lines) != 0 {
		t.Fatalf("blank Vision result: %+v %v", lines, err)
	}
}
