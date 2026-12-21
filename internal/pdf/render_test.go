package pdf

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The same RGB image appears as a figure on paper and as a full-bleed page.
// In the first page's top-left coordinate system it spans (36,36)-(108,72).
func renderFixture(t testing.TB) string {
	t.Helper()
	var pixels bytes.Buffer
	for y := range 32 {
		for x := range 64 {
			pixels.Write([]byte{byte(30 + 3*x), byte(40 + 3*y), byte(175 - 2*x)})
		}
	}
	stream := func(dict, data string) string {
		return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(data), data)
	}
	page := func(contents int) string {
		return fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 144 144] /Resources << /XObject << /Im 9 0 R >> /Font << /F1 10 0 R >> >> /Contents %d 0 R >>", contents)
	}
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R 5 0 R] /Count 3 >>",
		page(6), page(7), page(8),
		stream("", `q 72 0 0 36 36 72 cm /Im Do Q
0 0 1 rg 36 48 24 12 re f
1 0 0 rg 60 48 24 12 re f
0 1 0 rg 84 48 24 12 re f
0 g BT /F1 16 Tf 36 20 Td (Night) Tj ET
0 g 18 18 1 12 re f`),
		stream("", "0.87 g 0 0 144 144 re f 0.5 g 36 36 36 36 re f"),
		stream("", "144 0 0 144 0 0 cm /Im Do"),
		stream("/Type /XObject /Subtype /Image /ColorSpace /DeviceRGB /BitsPerComponent 8 /Width 64 /Height 32", pixels.String()),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	var offsets []int
	for i, obj := range objects {
		offsets = append(offsets, buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	path := filepath.Join(t.TempDir(), "render.pdf")
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func rgbAt(img image.Image, x, y int) color.RGBA {
	return color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
}

func checkRGB(t *testing.T, got, want color.RGBA, tolerance int) {
	t.Helper()
	for _, d := range []int{int(got.R) - int(want.R), int(got.G) - int(want.G), int(got.B) - int(want.B)} {
		if d < -tolerance || d > tolerance {
			t.Errorf("got %v, want %v within %d", got, want, tolerance)
			return
		}
	}
}

func TestPDFThemedAssets(t *testing.T) {
	path := renderFixture(t)
	cache := NewCache(1)
	defer cache.Close()
	asset := func(t *testing.T, href, mime string) (image.Image, string) {
		t.Helper()
		uri, got, err := cache.Asset(t.Context(), path, href)
		if err != nil {
			t.Fatalf("%s: %v", href, err)
		}
		payload, ok := strings.CutPrefix(uri, "data:"+mime+";base64,")
		if !ok || got != mime {
			t.Fatalf("%s: unexpected MIME %q or URI", href, got)
		}
		raw, err := base64.StdEncoding.DecodeString(payload)
		if err != nil || len(raw) > cropAssetBudget {
			t.Fatalf("%s: %d bytes, %v", href, len(raw), err)
		}
		img, _, err := image.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		return img, uri
	}
	const jpg = "image/jpeg"
	t.Run("paper and ink", func(t *testing.T) {
		light, original := asset(t, "pdf:page:0", jpg)
		if _, explicit := asset(t, "pdf:page:0?theme=light", jpg); explicit != original {
			t.Fatal("light changed preview")
		}
		dark, _ := asset(t, "pdf:page:0?theme=dark", jpg)
		checkRGB(t, rgbAt(dark, 10, 10), color.RGBA{24, 24, 26, 255}, 2)
		ink := 0
		for y := 215; y < 260; y++ {
			for x := 72; x < 160; x++ {
				if rgbAt(light, x, y).R < 5 && rgbAt(dark, x, y).R > 205 && rgbAt(dark, x, y).R < 226 {
					ink++
				}
			}
		}
		if ink < 100 {
			t.Errorf("only %d soft ink pixels in Night", ink)
		}
	})
	t.Run("aligned tile seam", func(t *testing.T) {
		// The split at row 144 is aligned to JPEG's 16px MCU grid.
		full, _ := asset(t, "pdf:page:0?theme=dark", jpg)
		bottom, _ := asset(t, "pdf:tile:0:144:0,0.5,1,1?theme=dark", jpg)
		for y := range 144 {
			for x := range 288 {
				if rgbAt(bottom, x, y) != rgbAt(full, x, 144+y) {
					t.Fatalf("different pixel at (%d,%d): %v vs %v", x, y, rgbAt(bottom, x, y), rgbAt(full, x, 144+y))
				}
			}
		}
	})
	t.Run("paper crop", func(t *testing.T) {
		const crop = "pdf:crop:0:0,0,1,0.2"
		_, original := asset(t, crop, jpg)
		if _, light := asset(t, crop+"?theme=light", jpg); light != original {
			t.Fatal("light changed crop")
		}
		dark, _ := asset(t, crop+"?theme=dark", jpg)
		checkRGB(t, rgbAt(dark, 12, 12), color.RGBA{24, 24, 26, 255}, 2)
	})
	t.Run("photo guard", func(t *testing.T) {
		for _, href := range []string{"pdf:crop:0:0.25,0.25,0.75,0.5", "pdf:page:2", "pdf:tile:2:300:0,0,0.5,0.5"} {
			_, original := asset(t, href, jpg)
			if _, dark := asset(t, href+"?theme=dark", jpg); dark != original {
				t.Errorf("%s inverted photo", href)
			}
		}
	})
	t.Run("page classification survives zoom", func(t *testing.T) {
		preview, _ := asset(t, "pdf:page:0?theme=dark", jpg)
		tile, _ := asset(t, "pdf:tile:0:288:0.25,0.25,0.75,0.5?theme=dark", jpg)
		if tile.Bounds().Size() != image.Pt(288, 144) {
			t.Fatal(tile.Bounds())
		}
		for _, x := range []int{12, 48, 100, 130} {
			checkRGB(t, rgbAt(tile, x*2, 72), rgbAt(preview, 72+x, 108), 6)
		}
		scan, _ := asset(t, "pdf:page:1?theme=dark", jpg)
		stock, _ := asset(t, "pdf:tile:1:144:0,0,0.25,0.25?theme=dark", "image/png")
		checkRGB(t, rgbAt(stock, 0, 0), color.RGBA{24, 24, 26, 255}, 1)
		checkRGB(t, rgbAt(scan, 16, 16), rgbAt(stock, 0, 0), 2)
		rule, _ := asset(t, "pdf:tile:1:360:0.3,0.55,0.45,0.7?theme=dark", "image/png")
		checkRGB(t, rgbAt(scan, 110, 180), rgbAt(rule, 0, 0), 2)
	})
	t.Run("thin tile and solid margins", func(t *testing.T) {
		// A 1pt rule at (18,114) should span exactly 5 pixels at 360 DPI.
		img, _ := asset(t, "pdf:tile:0:360:0.1,0.5,0.15,1", jpg)
		if img.Bounds().Size() != image.Pt(36, 360) {
			t.Fatal(img.Bounds())
		}
		for x := range 36 {
			want := uint8(255)
			if x >= 18 && x < 23 {
				want = 0
			}
			checkRGB(t, rgbAt(img, x, 240), color.RGBA{want, want, want, 255}, 10)
		}
		for suffix, want := range map[string]color.RGBA{"": {255, 255, 255, 255}, "?theme=light": {255, 255, 255, 255}, "?theme=dark": {24, 24, 26, 255}} {
			blank, uri := asset(t, "pdf:tile:0:300:0,0,1,0.2"+suffix, "image/png")
			if blank.Bounds().Size() != image.Pt(1, 1) || len(uri) > 200 {
				t.Fatalf("blank tile %v, URI length %d", blank.Bounds(), len(uri))
			}
			checkRGB(t, rgbAt(blank, 0, 0), want, 0)
		}
	})
	t.Run("invalid requests", func(t *testing.T) {
		bad := []string{"pdf:tile:-1:144:0,0,1,1", "pdf:tile:3:144:0,0,1,1", "pdf:tile:0:143:0,0,1,1", "pdf:tile:0:361:0,0,1,1", "pdf:tile:0:180.5:0,0,1,1", "pdf:tile:0:180"}
		for _, rect := range []string{"-0.1,0,1,1", "0,0,1,1.1", "0,0,0,1", "0,1,1,0", "0,NaN,1,1", "0,0,+Inf,1", "0,0,1"} {
			bad = append(bad, "pdf:tile:0:300:"+rect)
		}
		for _, href := range []string{"pdf:page:0", "pdf:crop:0:0,0,1,1", "pdf:tile:0:300:0,0,1,1"} {
			for _, q := range []string{"?", "?theme=sepia", "?theme=dark&theme=light", "?other=dark", "?theme=dark&x=1"} {
				bad = append(bad, href+q)
			}
		}
		for _, href := range bad {
			if _, _, err := cache.Asset(t.Context(), path, href); err == nil {
				t.Errorf("accepted %q", href)
			}
		}
	})
}

func TestNightRampAndChartHue(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 256, 2))
	for x := range 256 {
		g := uint8(x)
		img.SetRGBA(x, 0, color.RGBA{g, g, g, 255})
	}
	// Reference angles in degrees for sRGB primaries in Oklab.
	charts := []struct {
		ink              color.RGBA
		angle, lightness float64
	}{
		{color.RGBA{0, 0, 255, 255}, 264.052, 0.605},
		{color.RGBA{255, 0, 0, 255}, 29.234, 0.59},
		{color.RGBA{0, 255, 0, 255}, 142.495, 0.788},
	}
	for i := range 256 {
		img.SetRGBA(i, 1, charts[i%3].ink)
	}
	nightPaper.apply(img)
	for x, want := range map[int]uint8{0: 216, 16: 207, 64: 177, 128: 132, 192: 80, 222: 54, 255: 24} {
		checkRGB(t, img.RGBAAt(x, 0), color.RGBA{want, want, want + 2, 255}, 0)
	}
	for i := range 256 {
		chart := charts[i%3]
		got := img.RGBAAt(i, 1)
		l, a, b := oklab(got.R, got.G, got.B)
		hue := math.Mod(math.Atan2(b, a)*180/math.Pi+360, 360)
		if math.Abs(hue-chart.angle) > 1 || math.Hypot(a, b) < 0.1 || math.Abs(l-chart.lightness) > 0.005 {
			t.Fatalf("%v -> %v: hue %.2f, L %.3f", chart.ink, got, hue, l)
		}
	}
}

func BenchmarkBlankTile(b *testing.B) {
	path := renderFixture(b)
	cache := NewCache(1)
	defer cache.Close()
	const href = "pdf:tile:0:300:0,0,1,0.2?theme=dark"
	if _, _, err := cache.Asset(b.Context(), path, href); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, mime, err := cache.Asset(b.Context(), path, href); err != nil || mime != "image/png" {
			b.Fatal(mime, err)
		}
	}
}

func TestScanPaperWithColorCast(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 128, 128))
	for y := range 128 {
		for x := range 128 {
			img.SetRGBA(x, y, color.RGBA{224, 222, 220, 255})
		}
	}
	img.SetRGBA(0, 0, color.RGBA{222, 222, 222, 255})
	classifyNight(img).apply(img)
	checkRGB(t, img.RGBAAt(0, 0), color.RGBA{24, 24, 26, 255}, 0)
	checkRGB(t, img.RGBAAt(1, 0), img.RGBAAt(0, 0), 5)
}

func TestPDFiumStraightAlphaOnPaper(t *testing.T) {
	// PDFium exposes unassociated channels through an RGBA bitmap.
	src := image.NewRGBA(image.Rect(0, 0, 1, 1))
	copy(src.Pix, []byte{255, 0, 0, 128})
	got := onWhite(src, true).RGBAAt(0, 0)
	if got != (color.RGBA{255, 127, 127, 255}) {
		t.Fatalf("half-transparent red on paper: %v", got)
	}
}

func TestMonochromePhotoGuard(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 256, 64))
	for y := range 64 {
		for x := range 256 {
			g := byte(32 + (x+y)%192)
			img.SetRGBA(x, y, color.RGBA{g, g, g, 255})
		}
	}
	if classifyNight(img) != nightOff {
		t.Error("continuous-tone grayscale photo would invert")
	}
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2] = 120, 120, 120
	}
	if classifyNight(img) != nightPaper {
		t.Error("a single gray swatch is not a photo")
	}
}
