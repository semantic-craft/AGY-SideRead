package pdf

import (
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/klippa-app/go-pdfium/responses"
)

const (
	scannedEmptyNote = "(扫描页或无文本层，请在原版页视图查看或框选摘录)"
	maxBlockRunes    = 900
	maxPageHTMLBytes = 380 << 10
)

type pdfRun struct {
	text                     string
	left, top, right, bottom float64
	em                       float64
	mono                     bool
	kind, note               string
	ordinal                  string
	lines                    []pdfRun
}

func (r pdfRun) height() float64 {
	return max(1.0, r.top-r.bottom)
}

func (r pdfRun) midY() float64 {
	return (r.top + r.bottom) * 0.5
}

func (r pdfRun) size() float64 {
	if r.em > 0 {
		return r.em
	}
	return r.height()
}

func (r *pdfRun) include(other pdfRun) {
	r.left = min(r.left, other.left)
	r.right = max(r.right, other.right)
	r.top = max(r.top, other.top)
	r.bottom = min(r.bottom, other.bottom)
}

func runAt(text string, p responses.CharPosition, f *responses.FontInformation) pdfRun {
	r := pdfRun{text: text, left: min(p.Left, p.Right), right: max(p.Left, p.Right), top: max(p.Top, p.Bottom), bottom: min(p.Top, p.Bottom)}
	if f != nil {
		r.em = f.RenderedSize
		if r.em <= 0 {
			r.em = f.Size
		}
		if math.IsInf(r.em, 0) || math.IsNaN(r.em) {
			r.em = 0
		}
		name := strings.ToLower(f.Name)
		r.mono = f.Flags&1 != 0 || strings.Contains(name, "courier") || strings.Contains(name, "mono")
	}
	return r
}

type glyph struct {
	pdfRun
	spaces        int
	explicitSpace bool
}

// Keep glyph gaps until a whole line is available. Rect text alone loses
// both TeX word boundaries and the distinction between tracking and spaces.
func collectRuns(s *responses.GetPageTextStructured) []pdfRun {
	return collectRows(s, nil)
}

func collectRows(s *responses.GetPageTextStructured, visit func([]glyph)) []pdfRun {
	if s == nil {
		return nil
	}
	var runs []pdfRun
	var row []glyph
	var box pdfRun
	spaces := 0
	explicitSpace := false
	flush := func() {
		if len(row) > 0 {
			if visit != nil {
				visit(row)
			}
			box.text = readGlyphs(row, box)
			if box.text != "" {
				runs = append(runs, box)
			}
			row = row[:0]
		}
		spaces = 0
		explicitSpace = false
	}
	for _, ch := range s.Chars {
		if ch == nil || ch.Text == "" {
			continue
		}
		c, _ := utf8.DecodeRuneInString(ch.Text)
		if c == '\n' || c == '\r' {
			flush()
			continue
		}
		if unicode.IsSpace(c) {
			spaces++
			explicitSpace = explicitSpace || ch.PointPosition.Right > ch.PointPosition.Left
			continue
		}
		if unicode.IsControl(c) || c == '\ufffe' || c == '\uffff' || !validBox(ch.PointPosition) {
			continue
		}
		r := runAt(ch.Text, ch.PointPosition, ch.FontInformation)
		if len(row) > 0 {
			prev := row[len(row)-1]
			h := max(box.size(), r.size())
			if r.left < prev.left-.5*h || r.left-prev.right > .95*h || math.Abs(r.midY()-box.midY()) > .62*h {
				flush()
			}
		}
		if len(row) == 0 {
			box = r
		} else {
			box.include(r)
			box.em = max(box.em, r.em)
		}
		row = append(row, glyph{r, spaces, explicitSpace})
		spaces = 0
		explicitSpace = false
	}
	flush()
	if len(runs) == 0 {
		for _, r := range s.Rects {
			if r != nil && validBox(r.PointPosition) {
				if t := cleanRunText(r.Text); t != "" {
					runs = append(runs, runAt(t, r.PointPosition, r.FontInformation))
				}
			}
		}
	}
	return runs
}

func wordGap(chars []glyph, em float64) (threshold float64, tracked bool) {
	var gaps, candidates, all []float64
	upper, letters := 0, 0
	for i, g := range chars {
		c, _ := utf8.DecodeRuneInString(g.text)
		if unicode.IsLetter(c) {
			letters++
			if unicode.IsUpper(c) {
				upper++
			}
		}
		if i == 0 {
			continue
		}
		gap := (g.left - chars[i-1].right) / em
		all = append(all, gap)
		if g.spaces != 0 {
			continue
		}
		gaps = append(gaps, gap)
		if gap >= .08-1e-6 && gap <= .18+1e-6 {
			candidates = append(candidates, gap)
		}
	}
	// PDFium can synthesize a space at every tracked letter. Use the
	// physical gap distribution instead of treating these as word breaks.
	if letters >= 4 && upper == letters {
		slices.Sort(all)
		median := all[len(all)/2]
		if median >= .12 && all[len(all)/4] >= .08 {
			return median + .15, true
		}
	}
	if len(gaps) < 3 {
		return .32, false
	}
	slices.Sort(gaps)
	median := gaps[len(gaps)/2]
	// TeX justification often gives every word exactly the same small gap.
	slices.Sort(candidates)
	for i := 2; i < len(candidates); i++ {
		lo, hi := candidates[i-2], candidates[i]
		if hi-lo <= .015 && median < lo/3 {
			return lo - .01, false
		}
	}
	return max(.22, median+.14), false
}

const superscripts = "⁰¹²³⁴⁵⁶⁷⁸⁹"

func readGlyphs(row []glyph, box pdfRun) string {
	var b strings.Builder
	em := box.size()
	threshold, tracked := wordGap(row, em)
	threshold *= em
	var last rune
	for i, g := range row {
		c, _ := utf8.DecodeRuneInString(g.text)
		if c == '\u00ad' {
			if i == len(row)-1 {
				b.WriteByte('-')
			}
			continue
		}
		if c >= '0' && c <= '9' && g.size() < .85*em && g.midY() > box.midY()+.13*em {
			c = []rune(superscripts)[c-'0']
		}
		if i > 0 && !isCJKRune(last) && !isCJKRune(c) && !strings.ContainsRune(superscripts, c) {
			gap := g.left - row[i-1].right
			if box.mono {
				b.WriteString(strings.Repeat(" ", min(80, g.spaces)))
			} else if (g.explicitSpace || (!tracked && g.spaces > 0)) || (gap >= threshold && last != '-' && last != '/' && !strings.ContainsRune(".,;:!?)]}", c)) {
				b.WriteByte(' ')
			}
		}
		b.WriteRune(c)
		last = c
	}
	return b.String()
}

func validBox(p responses.CharPosition) bool {
	for _, v := range []float64{p.Left, p.Top, p.Right, p.Bottom} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

func cleanRunText(raw string) string {
	runes := []rune(raw)
	var b strings.Builder
	b.Grow(len(raw))
	var lastRune rune
	lastSpace := false
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == 0 || r == '\uFFFE' || r == '\uFFFF' {
			continue
		}
		if r == '\u00AD' {
			for i+1 < len(runes) && unicode.IsSpace(runes[i+1]) {
				i++
			}
			continue
		}
		if r == '-' && !lastSpace && unicode.IsLetter(lastRune) {
			j := i + 1
			hasNewline := false
			for j < len(runes) && unicode.IsSpace(runes[j]) {
				if runes[j] == '\r' || runes[j] == '\n' {
					hasNewline = true
				}
				j++
			}
			if hasNewline && j < len(runes) && unicode.IsLower(runes[j]) {
				i = j - 1
				continue
			}
		}
		if unicode.IsSpace(r) {
			if !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
		lastRune = r
		lastSpace = false
	}
	return strings.TrimSpace(b.String())
}

func coalesceLines(runs []pdfRun) []pdfRun {
	var lines []pdfRun
	for _, r := range runs {
		if len(lines) > 0 {
			prev := &lines[len(lines)-1]
			h := max(prev.size(), r.size())
			gap := r.left - prev.right
			if math.Abs(r.midY()-prev.midY()) <= .42*h && gap >= -.5*h && gap <= .95*h {
				prev.text = joinInlineText(prev.text, r.text, gap > .16*h)
				prev.include(r)
				prev.em = max(prev.em, r.em)
				continue
			}
		}
		lines = append(lines, r)
	}
	return lines
}

func coalesceParagraphs(lines []pdfRun) []pdfRun {
	var out []pdfRun
	for _, line := range lines {
		if line.kind == "table" || line.kind == "figure" {
			out = append(out, line)
			continue
		}
		if len(out) > 0 {
			cur := &out[len(out)-1]
			if canContinue(*cur, line) {
				last := &cur.lines[len(cur.lines)-1]
				if line.kind == "pre" {
					last.text += "\n"
					indent := int(math.Round((line.left - cur.left) / (.6 * line.size())))
					line.text = strings.Repeat(" ", min(80, max(0, indent))) + line.text
				} else {
					joined := joinLineBreakText(last.text, line.text)
					last.text = joined[:len(joined)-len(line.text)]
				}
				cur.lines = append(cur.lines, line)
				cur.include(line)
				cur.text = joinLines(cur.lines)
				continue
			}
		}
		line.lines = []pdfRun{line}
		out = append(out, line)
	}
	return out
}

func joinLines(lines []pdfRun) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.text)
	}
	return b.String()
}

func canContinue(cur, line pdfRun) bool {
	if len(cur.lines) == 0 || line.note != "" || (line.kind != "" && line.kind != "pre") ||
		(cur.kind != "" && cur.kind != "aside" && cur.kind != "pre" && cur.kind != "ol" && cur.kind != "ul") ||
		(cur.kind == "pre") != (line.kind == "pre") {
		return false
	}
	prev := cur.lines[len(cur.lines)-1]
	h := prev.size()
	gap := prev.bottom - line.top
	if gap < -.35*h || gap > 1.05*h || line.size() < .75*h || line.size() > 1.3*h ||
		utf8.RuneCountInString(cur.text)+utf8.RuneCountInString(line.text) > maxBlockRunes {
		return false
	}
	if line.kind == "pre" {
		return math.Abs(line.left-cur.left) <= 12*h
	}
	return math.Abs(line.left-cur.left) <= 2.5*h && !(cur.right-cur.left > 8*h && prev.right < cur.right-3.5*h)
}

func isCJKRune(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r)
}

func joinInlineText(a, b string, hasGap bool) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	lastA, _ := utf8.DecodeLastRuneInString(a)
	firstB, _ := utf8.DecodeRuneInString(b)
	if hasGap && !isCJKRune(lastA) && !isCJKRune(firstB) && lastA != '-' && lastA != '/' {
		return a + " " + b
	}
	return a + b
}

func joinLineBreakText(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	lastA, widthA := utf8.DecodeLastRuneInString(a)
	firstB, _ := utf8.DecodeRuneInString(b)
	if lastA == '-' && len(a) > widthA {
		prevA, _ := utf8.DecodeLastRuneInString(a[:len(a)-widthA])
		if unicode.IsLetter(prevA) && unicode.IsLower(firstB) {
			return a[:len(a)-widthA] + b
		}
	}
	if isCJKRune(lastA) && isCJKRune(firstB) {
		return a + b
	}
	return a + " " + b
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return min(1, max(0, v))
}

func normalizePDFRect(left, top, right, bottom, widthPt, heightPt float64) [4]float64 {
	if widthPt <= 0 {
		widthPt = 612
	}
	if heightPt <= 0 {
		heightPt = 792
	}
	l, r := min(left, right), max(left, right)
	b, t := min(bottom, top), max(bottom, top)
	x0 := clamp01(l / widthPt)
	y0 := clamp01(1.0 - t/heightPt)
	x1 := clamp01(r / widthPt)
	y1 := clamp01(1.0 - b/heightPt)
	if x1 <= x0 {
		if x0+0.002 <= 1 {
			x1 = x0 + 0.002
		} else {
			x0 = max(0, x1-0.002)
		}
	}
	if y1 <= y0 {
		if y0+0.002 <= 1 {
			y1 = y0 + 0.002
		} else {
			y0 = max(0, y1-0.002)
		}
	}
	return [4]float64{
		math.Round(x0*10000) / 10000,
		math.Round(y0*10000) / 10000,
		math.Round(x1*10000) / 10000,
		math.Round(y1*10000) / 10000,
	}
}
