package pdf

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	xdraw "golang.org/x/image/draw"
)

func (c *Cache) Cover(ctx context.Context, filename string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, inst, err := c.get(ctx, filename)
	if err != nil {
		return "", err
	}
	rendered, err := inst.RenderPageInDPI(&requests.RenderPageInDPI{
		Page: requests.Page{ByIndex: &requests.PageByIndex{Document: d.ref, Index: 0}},
		DPI:  96,
	})
	if err != nil {
		return "", fmt.Errorf("render PDF cover: %w", err)
	}
	defer rendered.Cleanup()

	data, err := encodeJPEGWithinBudget(onWhite(rendered.Result.Image, rendered.Result.HasTransparency), 160, coverBudget, 78)
	if err != nil {
		return "", err
	}
	return jpegDataURI(data), nil
}

type assetSpec struct {
	kind       string
	index, dpi int
	rect       [4]float64
	dark       bool
}

func parseAsset(href string, pageCount int) (assetSpec, error) {
	var spec assetSpec
	path, query, hasQuery := strings.Cut(href, "?")
	if hasQuery && query != "theme=dark" && query != "theme=light" {
		return spec, errors.New("invalid PDF asset theme query")
	}
	spec.dark = query == "theme=dark"
	path, ok := strings.CutPrefix(path, "pdf:")
	kind, rest, sep := strings.Cut(path, ":")
	if !ok || !sep {
		return spec, errors.New("unsupported PDF asset href")
	}
	spec.kind = kind
	idx, args, hasArgs := strings.Cut(rest, ":")
	index, err := strconv.Atoi(idx)
	if err != nil || index < 0 || index >= pageCount {
		return spec, errors.New("PDF asset page index out of bounds")
	}
	spec.index = index
	switch kind {
	case "page":
		if hasArgs {
			return spec, errors.New("invalid PDF page asset href")
		}
		spec.dpi = 144
		return spec, nil
	case "crop":
		spec.dpi = 180
	case "tile":
		dpi, coords, ok := strings.Cut(args, ":")
		spec.dpi, err = strconv.Atoi(dpi)
		if !ok || err != nil || spec.dpi < 144 || spec.dpi > 360 {
			return spec, errors.New("PDF tile DPI must be between 144 and 360")
		}
		args = coords
	default:
		return spec, errors.New("unsupported PDF asset href")
	}
	parts := strings.SplitN(args, ",", 5)
	if len(parts) != 4 {
		return spec, errors.New("PDF region requires 4 normalized coordinates")
	}
	for i, p := range parts {
		v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil || !(0 <= v && v <= 1) {
			return spec, errors.New("invalid PDF region coordinate")
		}
		spec.rect[i] = v
	}
	if spec.rect[0] >= spec.rect[2] || spec.rect[1] >= spec.rect[3] {
		return spec, errors.New("empty or reversed PDF region")
	}
	return spec, nil
}

// go-pdfium rounds both crop edges to pixels. Snap tile boundaries on
// the same grid, even when adjacent requests arrive independently.
// Excerpts retain the original outward rounding to include all pixels.
func (a assetSpec) crop(meta PageMeta) *requests.RenderPageCrop {
	if a.kind == "page" {
		return nil
	}
	scale := float64(a.dpi) / 72
	edges := func(points, from, to float64) (float64, float64) {
		size := math.Ceil(points * scale)
		start, end := math.Round(from*size), math.Round(to*size)
		if a.kind == "crop" {
			start, end = math.Floor(from*size), math.Ceil(to*size)
		}
		start = min(start, size-1)
		return start / scale, max(1, end-start) / scale
	}
	x, w := edges(meta.WidthPt, a.rect[0], a.rect[2])
	y, h := edges(meta.HeightPt, a.rect[1], a.rect[3])
	return &requests.RenderPageCrop{X: x, Y: y, Width: w, Height: h}
}

// A tile may contain only a figure or shadow. Classify the whole page
// at a fixed resolution even when the first request is a zoomed tile.
// PDFium gives every open document a unique reference. Keep only a
// bounded set of decisions, never a bitmap or an open document.
type pageProfile struct {
	doc   references.FPDF_DOCUMENT
	index int
	mode  nightMode
}

var pageProfiles [64]atomic.Pointer[pageProfile]

func pageNight(inst pdfium.Pdfium, page requests.Page) (nightMode, error) {
	key := page.ByIndex
	slot := &pageProfiles[key.Index%len(pageProfiles)]
	if p := slot.Load(); p != nil && p.doc == key.Document && p.index == key.Index {
		return p.mode, nil
	}
	preview, err := inst.RenderPageInPixels(&requests.RenderPageInPixels{Page: page, Width: 256, Height: 256})
	if err != nil {
		return nightOff, fmt.Errorf("sample PDF page: %w", err)
	}
	defer preview.Cleanup()
	img := onWhite(preview.Result.Image, preview.Result.HasTransparency)
	mode := classifyNight(img)
	slot.Store(&pageProfile{key.Document, key.Index, mode})
	return mode, nil
}

func onWhite(src *image.RGBA, transparent bool) *image.RGBA {
	if !transparent {
		return src
	}
	dst := image.NewRGBA(src.Bounds())
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	// PDFium exposes straight alpha through an image.RGBA buffer.
	straight := &image.NRGBA{Pix: src.Pix, Rect: src.Rect, Stride: src.Stride}
	draw.Draw(dst, dst.Bounds(), straight, straight.Rect.Min, draw.Over)
	return dst
}

func (c *Cache) Asset(ctx context.Context, filename, assetHref string) (string, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, inst, err := c.get(ctx, filename)
	if err != nil {
		return "", "", err
	}
	spec, err := parseAsset(assetHref, d.info.PageCount)
	if err != nil {
		return "", "", err
	}
	page := requests.Page{ByIndex: &requests.PageByIndex{Document: d.ref, Index: spec.index}}
	mode := nightOff
	if spec.dark && spec.kind != "crop" {
		mode, err = pageNight(inst, page)
		if err != nil {
			return "", "", err
		}
	}

	// The WASM backend allocates only the crop bitmap, then calls
	// FPDF_RenderPageBitmap with negative offsets and the full page scale.
	rendered, err := inst.RenderPageInDPI(&requests.RenderPageInDPI{
		Page: page, DPI: spec.dpi, Crop: spec.crop(d.info.Pages[spec.index]),
	})
	if err != nil {
		return "", "", fmt.Errorf("render PDF %s on page %d: %w", spec.kind, spec.index+1, err)
	}
	defer rendered.Cleanup()
	src := onWhite(rendered.Result.Image, rendered.Result.HasTransparency)
	if spec.dark && spec.kind == "crop" {
		mode = classifyNight(src)
	}
	if spec.kind == "tile" && solid(src) {
		one := src.SubImage(image.Rect(0, 0, 1, 1)).(*image.RGBA)
		mode.apply(one)
		return solidPNG(one)
	}
	mode.apply(src)
	if spec.kind == "tile" && mode != nightOff && solid(src) {
		return solidPNG(src.SubImage(image.Rect(0, 0, 1, 1)))
	}
	// Use the same JPEG quantization for the preview and aligned tiles.
	budget, quality := cropAssetBudget, 82
	if spec.kind == "page" {
		budget = pageAssetBudget
	} else if spec.kind == "crop" {
		quality = 84
	}
	data, err := encodeJPEGWithinBudget(src, src.Rect.Dx(), budget, quality)
	if err != nil {
		return "", "", err
	}
	return jpegDataURI(data), "image/jpeg", nil
}

// Both PDFium's RGBA bitmap and image.NewRGBA have tightly packed rows.
func solid(img *image.RGBA) bool {
	p := img.Pix
	return len(p) >= 4 && bytes.Equal(p[4:], p[:len(p)-4])
}

func solidPNG(one image.Image) (string, string, error) {
	var buf bytes.Buffer
	// A deflate dictionary costs far more than the single pixel.
	enc := png.Encoder{CompressionLevel: png.NoCompression}
	if err := enc.Encode(&buf, one); err != nil {
		return "", "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), "image/png", nil
}

func encodeJPEGWithinBudget(img image.Image, maxWidth, maxBytes, initialQuality int) ([]byte, error) {
	b := img.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW < 1 || srcH < 1 {
		return nil, errors.New("empty image bounds")
	}
	w := min(srcW, max(1, maxWidth))
	h := max(1, srcH*w/srcW)
	if maxWidth < srcW && h > max(1, maxWidth)*4 {
		h = max(1, maxWidth) * 4
		w = max(1, srcW*h/srcH)
	}
	quality := initialQuality
	for {
		dst := img
		if w != srcW || h != srcH {
			scaled := image.NewRGBA(image.Rect(0, 0, w, h))
			draw.Draw(scaled, scaled.Bounds(), image.White, image.Point{}, draw.Src)
			xdraw.ApproxBiLinear.Scale(scaled, scaled.Bounds(), img, b, draw.Over, nil)
			dst = scaled
		}
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: quality}); err != nil {
			return nil, err
		}
		if buf.Len() <= maxBytes || (w == 1 && h == 1 && quality <= 50) {
			return buf.Bytes(), nil
		}
		if quality > 64 {
			quality -= 8
			continue
		}
		w, h = max(1, w*3/4), max(1, h*3/4)
	}
}

func jpegDataURI(data []byte) string {
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(data)
}
