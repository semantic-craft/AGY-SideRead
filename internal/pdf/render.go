package pdf

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"strconv"
	"strings"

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

	data, err := encodeJPEGWithinBudget(rendered.Result.Image, 160, coverBudget, 78)
	if err != nil {
		return "", err
	}
	return jpegDataURI(data), nil
}

func (c *Cache) Asset(ctx context.Context, filename, assetHref string) (string, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, inst, err := c.get(ctx, filename)
	if err != nil {
		return "", "", err
	}
	if pagePart, ok := strings.CutPrefix(assetHref, "pdf:page:"); ok {
		pageIdx, err := strconv.Atoi(pagePart)
		if err != nil || pageIdx < 0 || pageIdx >= d.info.PageCount {
			return "", "", errors.New("invalid PDF page asset href")
		}
		rendered, err := inst.RenderPageInDPI(&requests.RenderPageInDPI{
			Page: requests.Page{ByIndex: &requests.PageByIndex{Document: d.ref, Index: pageIdx}},
			DPI:  144,
		})
		if err != nil {
			return "", "", fmt.Errorf("render PDF page %d: %w", pageIdx+1, err)
		}
		defer rendered.Cleanup()

		src := rendered.Result.Image
		data, err := encodeJPEGWithinBudget(src, src.Bounds().Dx(), pageAssetBudget, 82)
		if err != nil {
			return "", "", err
		}
		return jpegDataURI(data), "image/jpeg", nil
	}

	if cropPart, ok := strings.CutPrefix(assetHref, "pdf:crop:"); ok {
		pageIdx, rect, err := parseCropSpec(cropPart, d.info.PageCount)
		if err != nil {
			return "", "", err
		}
		return renderCroppedAsset(inst, d.ref, pageIdx, rect)
	}

	return "", "", errors.New("unsupported PDF asset href")
}

func parseCropSpec(spec string, pageCount int) (int, [4]float64, error) {
	var zero [4]float64
	idxPart, coordsPart, ok := strings.Cut(spec, ":")
	if !ok {
		return 0, zero, errors.New("invalid PDF crop asset href")
	}
	pageIdx, err := strconv.Atoi(idxPart)
	if err != nil || pageIdx < 0 || pageIdx >= pageCount {
		return 0, zero, errors.New("crop page index out of bounds")
	}
	parts := strings.Split(coordsPart, ",")
	if len(parts) != 4 {
		return 0, zero, errors.New("PDF crop asset requires 4 normalized coordinates")
	}
	var rect [4]float64
	for i, p := range parts {
		v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, zero, errors.New("invalid PDF crop coordinate")
		}
		rect[i] = v
	}
	if rect[0] < 0 || rect[0] >= rect[2] || rect[2] > 1 || rect[1] < 0 || rect[1] >= rect[3] || rect[3] > 1 {
		return 0, zero, errors.New("PDF crop coordinates must satisfy 0 <= x0 < x1 <= 1 and 0 <= y0 < y1 <= 1")
	}
	return pageIdx, rect, nil
}

func renderCroppedAsset(inst pdfium.Pdfium, doc references.FPDF_DOCUMENT, pageIdx int, norm [4]float64) (string, string, error) {
	rendered, err := inst.RenderPageInDPI(&requests.RenderPageInDPI{
		Page: requests.Page{ByIndex: &requests.PageByIndex{Document: doc, Index: pageIdx}},
		DPI:  180,
	})
	if err != nil {
		return "", "", fmt.Errorf("render PDF page %d for crop: %w", pageIdx+1, err)
	}
	defer rendered.Cleanup()

	src := rendered.Result.Image
	b := src.Bounds()
	bw, bh := float64(b.Dx()), float64(b.Dy())
	if bw < 1 || bh < 1 {
		return "", "", errors.New("rendered PDF page has empty dimensions")
	}
	px0 := max(b.Min.X, min(b.Max.X-1, b.Min.X+int(math.Floor(norm[0]*bw))))
	py0 := max(b.Min.Y, min(b.Max.Y-1, b.Min.Y+int(math.Floor(norm[1]*bh))))
	px1 := max(px0+1, min(b.Max.X, b.Min.X+int(math.Ceil(norm[2]*bw))))
	py1 := max(py0+1, min(b.Max.Y, b.Min.Y+int(math.Ceil(norm[3]*bh))))

	cropRect := image.Rect(0, 0, px1-px0, py1-py0)
	cropped := image.NewRGBA(cropRect)
	draw.Draw(cropped, cropRect, image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(cropped, cropRect, src, image.Point{X: px0, Y: py0}, draw.Over)

	data, err := encodeJPEGWithinBudget(cropped, cropRect.Dx(), cropAssetBudget, 84)
	if err != nil {
		return "", "", err
	}
	return jpegDataURI(data), "image/jpeg", nil
}

func encodeJPEGWithinBudget(img image.Image, maxWidth, maxBytes, initialQuality int) ([]byte, error) {
	b := img.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW < 1 || srcH < 1 {
		return nil, errors.New("empty image bounds")
	}
	w := min(srcW, max(1, maxWidth))
	h := max(1, srcH*w/srcW)
	if h > max(1, maxWidth)*4 {
		h = max(1, maxWidth) * 4
		w = max(1, srcW*h/srcH)
	}
	quality := initialQuality
	for {
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
		if w == srcW && h == srcH {
			draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Over)
		} else {
			xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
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
