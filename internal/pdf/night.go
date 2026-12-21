package pdf

import (
	"image"
	"math"
)

type nightMode uint8

const (
	nightOff nightMode = iota
	nightPaper
	nightScan
)

func luma(r, g, b byte) int {
	return (77*int(r) + 150*int(g) + 29*int(b) + 128) >> 8
}

// Take one jittered sample per equal-area stratum. A fixed stride can
// repeatedly hit the same column of a halftone or ruled table.
func classifyNight(img *image.RGBA) nightMode {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	total := w * h
	n := min(4096, total)
	var paper, dark, coloured int
	var tones [16]int
	var seed uint32 = 1
	for i := range n {
		seed = seed*1664525 + 1013904223
		start, end := i*total/n, (i+1)*total/n
		j := start + int(uint64(seed)*uint64(end-start)>>32)
		p := img.Pix[(j/w)*img.Stride+(j%w)*4:]
		r, g, b := p[0], p[1], p[2]
		y := luma(r, g, b)
		tones[y/16]++
		if y >= 200 {
			paper++
		} else if y <= 80 {
			dark++
		}
		if max(r, g, b)-min(r, g, b) > 24 {
			coloured++
		}
	}
	if paper*100 < 42*n {
		if coloured*100 > 18*n {
			return nightOff
		}
		// Monochrome photos also need protection. Require substantial
		// midtones across many levels to exclude text and flat fills.
		levels := 0
		for _, count := range tones {
			if count*100 >= n {
				levels++
			}
		}
		if levels >= 10 && (paper+dark)*2 < n {
			return nightOff
		}
	}
	if paper*100 >= 56*n && (paper+dark)*100 >= 78*n && coloured*100 <= 8*n {
		return nightScan
	}
	return nightPaper
}

func scanGray(g int) int {
	return min(255, max(0, (g-16)*255/206))
}

func neutral(g int) byte {
	return byte(216 - (g*(765+g)*192+130050)/260100)
}

// The Oklab lightness of a neutral sRGB triplet is the cube root of
// its linear channel. Precompute the transfer and both paper ramps.
var nightTables = func() (t struct {
	linear, base [256]float64
	paper, scan  [256]byte
}) {
	for g := range 256 {
		v := float64(g) / 255
		if v <= 0.04045 {
			t.linear[g] = v / 12.92
		} else {
			t.linear[g] = math.Pow((v+0.055)/1.055, 2.4)
		}
		t.paper[g] = neutral(g)
		t.scan[g] = neutral(scanGray(g))
	}
	for g, y := range t.paper {
		t.base[g] = math.Cbrt(t.linear[y])
	}
	return
}()

func oklab(r, g, b byte) (lightness, a, blueYellow float64) {
	x, y, z := nightTables.linear[r], nightTables.linear[g], nightTables.linear[b]
	l := math.Cbrt(0.4122214708*x + 0.5363325363*y + 0.0514459929*z)
	m := math.Cbrt(0.2119034982*x + 0.6806995451*y + 0.1073969566*z)
	s := math.Cbrt(0.0883024619*x + 0.2817188376*y + 0.6299787005*z)
	return 0.2104542553*l + 0.7936177850*m - 0.0040720468*s,
		1.9779984951*l - 2.4285922050*m + 0.4505937099*s,
		0.0259040371*l + 0.7827717662*m - 0.8086757660*s
}

func linearRGB(lightness, a, b float64) (float64, float64, float64) {
	l := lightness + 0.3963377774*a + 0.2158037573*b
	m := lightness - 0.1055613458*a - 0.0638541728*b
	s := lightness - 0.0894841775*a - 1.2914855480*b
	l, m, s = l*l*l, m*m*m, s*s*s
	return 4.0767416621*l - 3.3077115913*m + 0.2309699292*s,
		-1.2684380046*l + 2.6097574011*m - 0.3413193965*s,
		-0.0041960863*l - 0.7034186147*m + 1.7076147010*s
}

func srgb(v float64) byte {
	if v <= 0.0031308 {
		return byte(255*12.92*v + 0.5)
	}
	return byte(255*(1.055*math.Pow(v, 1/2.4)-0.055) + 0.5)
}

func (mode nightMode) accentRGB(r, g, b byte) [3]byte {
	l, a, axisB := oklab(r, g, b)
	spread := float64(max(r, g, b)-min(r, g, b)) / 255
	accent := min(1.0, spread*2.5)
	vivid := max(0.93-l*0.72, l*0.91, 0.59)
	gray := luma(r, g, b)
	// Tinted scanner stock must use the same paper peak as exact grays.
	if mode == nightScan {
		gray = scanGray(gray)
	}
	target := (1-accent)*nightTables.base[gray] + accent*vivid

	// Reduce chroma along the original hue ray. Clipping individual
	// channels after lifting lightness would turn deep blues purple.
	lo, hi := 0.0, 1.0
	for range 7 {
		c := (lo + hi) / 2
		x, y, z := linearRGB(target, a*c, axisB*c)
		if min(x, y, z) >= 0 && max(x, y, z) <= 1 {
			lo = c
		} else {
			hi = c
		}
	}
	x, y, z := linearRGB(target, a*lo, axisB*lo)
	return [3]byte{srgb(x), srgb(y), srgb(z)}
}

func (mode nightMode) apply(img *image.RGBA) {
	if mode == nightOff {
		return
	}
	ramp := &nightTables.paper
	if mode == nightScan {
		ramp = &nightTables.scan
	}
	var memo [256]struct{ in, out [3]byte }
	for y := range img.Rect.Dy() {
		row := img.Pix[y*img.Stride:][:img.Rect.Dx()*4]
		for len(row) >= 4 {
			r, g, b := row[0], row[1], row[2]
			// Tiny color casts in scanned paper otherwise show up as
			// speckles where the vivid and neutral ramps diverge.
			if (r == g && g == b) || (mode == nightScan && max(r, g, b)-min(r, g, b) <= 8) {
				v := ramp[luma(r, g, b)]
				row[0], row[1], row[2] = v, v, v+2
			} else {
				slot := &memo[r*31+g*17+b]
				key := [3]byte{r, g, b}
				if slot.in != key {
					slot.in, slot.out = key, mode.accentRGB(r, g, b)
				}
				copy(row, slot.out[:])
			}
			row = row[4:]
		}
	}
}
