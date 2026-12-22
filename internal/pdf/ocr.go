package pdf

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"weak"

	"agy-sideread/internal/store"
)

type OCRCacheStore interface {
	GetPDFOCRPage(context.Context, string, store.SourceStamp, int) ([]store.PDFOCRLine, string, bool, error)
	PutPDFOCRPage(context.Context, string, store.SourceStamp, int, string, []store.PDFOCRLine) error
}

type ocrEngine = func(context.Context, string, int, func() ([]byte, error)) ([]store.PDFOCRLine, string, error)

type ocrConfig struct {
	mu      sync.Mutex
	store   OCRCacheStore
	dataDir string
	engine  ocrEngine
}

// Chapter and IndexPage already hold Cache.mu. Keep configuration independent
// of that lock and let a discarded Cache release its store and test hooks.
var ocrConfigs sync.Map // weak.Pointer[Cache] -> *ocrConfig

func (c *Cache) ocrConfig() *ocrConfig {
	key := weak.Make(c)
	value, loaded := ocrConfigs.LoadOrStore(key, &ocrConfig{})
	if !loaded {
		runtime.AddCleanup(c, func(k weak.Pointer[Cache]) { ocrConfigs.Delete(k) }, key)
	}
	runtime.KeepAlive(c)
	return value.(*ocrConfig)
}

func (c *Cache) ConfigureOCR(st OCRCacheStore, dataDir string) {
	cfg := c.ocrConfig()
	cfg.mu.Lock()
	defer cfg.mu.Unlock()
	cfg.store, cfg.dataDir = st, dataDir
}

func (c *Cache) SetOCREngineForTest(fn ocrEngine) {
	cfg := c.ocrConfig()
	cfg.mu.Lock()
	defer cfg.mu.Unlock()
	cfg.engine = fn
}

// ExtractOCRRuns is best-effort. Only successful recognition, including a
// genuinely blank page, is cached. Disabling OCR still permits cache reads.
func (c *Cache) ExtractOCRRuns(ctx context.Context, absPath string, stamp store.SourceStamp, meta PageMeta, renderPageImage func() (image.Image, error)) ([]pdfRun, error) {
	cfg := c.ocrConfig()
	cfg.mu.Lock()
	st, dir, engine := cfg.store, cfg.dataDir, cfg.engine
	cfg.mu.Unlock()

	absPath = filepath.Clean(absPath)
	sourceKey := DocID(absPath)
	if st != nil {
		if lines, _, hit, err := st.GetPDFOCRPage(ctx, sourceKey, stamp, meta.Index); err == nil && hit {
			return ocrRuns(lines, meta), nil
		}
	}
	if ctx.Err() != nil || os.Getenv("AGY_SIDEREAD_DISABLE_OCR") == "1" {
		return nil, nil
	}

	renderPNG := func() ([]byte, error) {
		if renderPageImage == nil {
			return nil, errors.New("no PDF page renderer")
		}
		img, err := renderPageImage()
		if err != nil {
			return nil, err
		}
		if img == nil {
			return nil, errors.New("empty PDF page image")
		}
		var buf bytes.Buffer
		err = png.Encode(&buf, img)
		return buf.Bytes(), err
	}
	var lines []store.PDFOCRLine
	var name string
	var err error
	if engine != nil {
		lines, name, err = engine(ctx, absPath, meta.Index, renderPNG)
	} else {
		name = "darkline"
		lines, err = darklineOCR(ctx, absPath, meta.Index)
		if err != nil && ctx.Err() == nil && runtime.GOOS == "darwin" && dir != "" && renderPageImage != nil {
			name = "vision"
			lines, err = visionOCR(ctx, dir, renderPNG)
		}
	}
	if err != nil || ctx.Err() != nil {
		return nil, nil
	}
	if st != nil {
		_ = st.PutPDFOCRPage(ctx, sourceKey, stamp, meta.Index, name, lines)
	}
	return ocrRuns(lines, meta), nil
}

func ocrRuns(lines []store.PDFOCRLine, meta PageMeta) []pdfRun {
	var runs []pdfRun
	for _, line := range lines {
		r := line.Rect
		runs = append(runs, pdfRun{
			text: line.Text, left: r[0] * meta.WidthPt, right: r[2] * meta.WidthPt,
			top: (1 - r[1]) * meta.HeightPt, bottom: (1 - r[3]) * meta.HeightPt,
		})
	}
	return runs
}

func runOCR(ctx context.Context, timeout time.Duration, bin string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.WaitDelay = time.Second
	var out flowOutput
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return out.data.Bytes(), nil
}

func darklineOCR(ctx context.Context, path string, index int) ([]store.PDFOCRLine, error) {
	bin, err := resolveDarklineBin()
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(path) || index < 0 {
		return nil, ErrInvalidInput
	}
	// Cold Vision requests on macOS may compile models for the Neural Engine.
	// Pass --force because PDFium already confirmed this page has 0 text lines
	// and >0 page objects; without --force, darkline skips non-full-page images
	// and emits an empty result that would be cached as a blank page.
	out, err := runOCR(ctx, 90*time.Second, bin, "ocr", "--pages", strconv.Itoa(index+1), "--force", "--json", "--", path)
	if err != nil {
		return nil, err
	}

	// darkline ocr emits one PageOcr per selected page. Its line bboxes
	// are [x0,y0,x1,y1] in points measured from the displayed top left.
	var page struct {
		Page          int
		Width, Height float64
		Lines         []ocrOutputLine
	}
	if err := json.Unmarshal(out, &page); err != nil {
		return nil, err
	}
	if page.Page != index+1 {
		return nil, errors.New("invalid darkline OCR page")
	}
	return normalizeOCRLines(page.Lines, page.Width, page.Height)
}

type ocrOutputLine struct {
	Text       string
	BBox       []*float64 // A JSON null must not become a valid zero coordinate.
	Confidence float64
	Words      []struct {
		Confidence float64
	}
}

func normalizeOCRLines(raw []ocrOutputLine, width, height float64) ([]store.PDFOCRLine, error) {
	if raw == nil || width <= 0 || height <= 0 {
		return nil, errors.New("invalid OCR page")
	}
	lines := make([]store.PDFOCRLine, 0, len(raw))
	for _, line := range raw {
		b := line.BBox
		if len(b) != 4 || slices.Contains(b, nil) {
			return nil, errors.New("invalid OCR line")
		}
		if *b[0] > *b[2] || *b[1] > *b[3] {
			return nil, errors.New("invalid OCR bounds")
		}
		if strings.TrimSpace(line.Text) == "" {
			continue
		}
		r := [4]float64{
			clamp01(*b[0] / width), clamp01(*b[1] / height),
			clamp01(*b[2] / width), clamp01(*b[3] / height),
		}
		if r[0] >= r[2] || r[1] >= r[3] {
			continue
		}
		conf := line.Confidence
		if conf == 0 && len(line.Words) > 0 {
			var sum float64
			for _, w := range line.Words {
				sum += w.Confidence
			}
			conf = sum / float64(len(line.Words))
		}
		lines = append(lines, store.PDFOCRLine{Text: line.Text, Rect: r, Confidence: clamp01(conf)})
	}
	return lines, nil
}

const visionSource = `
import Foundation
import Vision

struct Line: Encodable {
    let text: String
    let bbox: [Double]
    let confidence: Float
}

let url = URL(fileURLWithPath: CommandLine.arguments[1])
let request = VNRecognizeTextRequest()
request.recognitionLevel = .accurate
request.recognitionLanguages = ["zh-Hans", "zh-Hant", "en-US", "ja-JP"]
request.usesLanguageCorrection = true
try VNImageRequestHandler(url: url, options: [:]).perform([request])

func clamp(_ value: CGFloat) -> Double {
    return min(1, max(0, Double(value)))
}

let lines = (request.results ?? []).compactMap { observation -> Line? in
    guard let candidate = observation.topCandidates(1).first else { return nil }
    let b = observation.boundingBox
    // Vision reports normalized bounds from the bottom left.
    let rect = [clamp(b.minX), clamp(1 - b.maxY), clamp(b.maxX), clamp(1 - b.minY)]
    return Line(text: candidate.string, bbox: rect, confidence: candidate.confidence)
}
FileHandle.standardOutput.write(try JSONEncoder().encode(lines))
`

// Serialize cold builds while allowing queued requests to be cancelled.
var visionBuild = make(chan struct{}, 1)

func visionHelper(ctx context.Context, dir string) (string, error) {
	binDir := filepath.Join(dir, "bin")
	hash := sha256.Sum256([]byte(visionSource + runtime.GOARCH))
	bin := filepath.Join(binDir, fmt.Sprintf("sideread-vision-ocr-%x", hash[:8]))
	select {
	case visionBuild <- struct{}{}:
		defer func() { <-visionBuild }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if info, err := os.Lstat(bin); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0100 != 0 {
		return bin, nil
	}
	swiftc, err := exec.LookPath("swiftc")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(binDir, 0700); err != nil {
		return "", err
	}
	// Publish only a finished executable, even across independent processes.
	build, err := os.MkdirTemp(binDir, ".vision-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(build)
	tmp := filepath.Join(build, "ocr")
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, swiftc, "-module-name", "SideReadVisionOCR", "-", "-o", tmp)
	cmd.Stdin = strings.NewReader(visionSource)
	cmd.WaitDelay = time.Second
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("compile Vision helper: %w: %s", err, out)
	}
	return bin, os.Rename(tmp, bin)
}

func visionOCR(ctx context.Context, dir string, renderPNG func() ([]byte, error)) ([]store.PDFOCRLine, error) {
	bin, err := visionHelper(ctx, dir)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, err := renderPNG()
	if err != nil {
		return nil, err
	}
	tmp := filepath.Join(dir, "ocr-tmp")
	if err := os.MkdirAll(tmp, 0700); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(tmp, "page-*.png")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	// Cold Vision requests may compile models for the Neural Engine.
	out, err := runOCR(ctx, 90*time.Second, bin, f.Name())
	if err != nil {
		return nil, err
	}
	return decodeVisionLines(out)
}

func decodeVisionLines(out []byte) ([]store.PDFOCRLine, error) {
	var lines []ocrOutputLine
	if err := json.Unmarshal(out, &lines); err != nil {
		return nil, err
	}
	return normalizeOCRLines(lines, 1, 1)
}
