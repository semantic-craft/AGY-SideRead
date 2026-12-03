package epub

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	MaxImageBytes = 32 << 20
	assetBudget   = 700 * 1024
	coverBudget   = 12 * 1024
)

func ImageMIME(data []byte) string {
	if _, format, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
		switch format {
		case "png", "jpeg", "gif", "webp":
			return "image/" + format
		}
	}
	return ""
}

func dataURI(data []byte, contentType string) string {
	return fmt.Sprintf("data:%s;base64,%s", contentType, base64.StdEncoding.EncodeToString(data))
}

func AssetData(data []byte) (string, string, error) {
	contentType := ImageMIME(data)
	if contentType == "" {
		return "", "", errors.New("asset is not a supported raster image")
	}
	if len(data) > assetBudget {
		var err error
		data, err = resizeJPEG(data, 960, assetBudget)
		if err != nil {
			return "", "", err
		}
		contentType = "image/jpeg"
	}
	return dataURI(data, contentType), contentType, nil
}

func resizeJPEG(data []byte, maxWidth, maxBytes int) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 50_000_000 {
		return nil, errors.New("image dimensions exceed decoding limit")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	w := min(cfg.Width, maxWidth)
	h := max(1, cfg.Height*w/cfg.Width)
	if h > maxWidth*3 {
		h = maxWidth * 3
		w = max(1, cfg.Width*h/cfg.Height)
	}
	for {
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
		xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Over, nil)
		var b bytes.Buffer
		if err := jpeg.Encode(&b, dst, &jpeg.Options{Quality: 78}); err != nil {
			return nil, err
		}
		if b.Len() <= maxBytes {
			return b.Bytes(), nil
		}
		w, h = max(1, w*3/4), max(1, h*3/4)
	}
}

func ReadImageFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > MaxImageBytes {
		return nil, errors.New("image file exceeds reading limits or is not a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxImageBytes+1))
	if err == nil && len(data) > MaxImageBytes {
		err = errors.New("image file exceeds reading limit")
	}
	return data, err
}
