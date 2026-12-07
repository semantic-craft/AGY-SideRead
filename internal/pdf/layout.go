package pdf

import (
	"fmt"
	"html"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"agy-sideread/internal/epub"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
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
}

func (r pdfRun) height() float64 {
	return max(1.0, r.top-r.bottom)
}

func (r pdfRun) midY() float64 {
	return (r.top + r.bottom) * 0.5
}

func extractPageContent(inst pdfium.Pdfium, doc references.FPDF_DOCUMENT, meta PageMeta) (string, *epub.PDFPageLayout, []epub.BlockText, error) {
	structured, err := inst.GetPageTextStructured(&requests.GetPageTextStructured{
		Page: requests.Page{ByIndex: &requests.PageByIndex{Document: doc, Index: meta.Index}},
		Mode: requests.GetPageTextStructuredModeBoth,
	})
	if err != nil {
		return "", nil, nil, fmt.Errorf("extract PDF page %d text: %w", meta.Index+1, err)
	}

	runs := collectRuns(structured)
	lines := coalesceLines(runs)
	paras := coalesceParagraphs(lines)
	flowHTML, layout, blocks := buildPageContent(paras, meta)
	return flowHTML, layout, blocks, nil
}

func buildPageContent(paras []pdfRun, meta PageMeta) (string, *epub.PDFPageLayout, []epub.BlockText) {
	layout := &epub.PDFPageLayout{
		PageIndex: meta.Index,
		PageLabel: meta.PageLabel,
		WidthPt:   meta.WidthPt,
		HeightPt:  meta.HeightPt,
		AssetHref: fmt.Sprintf("pdf:page:%d", meta.Index),
		Blocks:    make([]epub.PDFTextBlock, 0, len(paras)),
	}

	if len(paras) == 0 {
		emptyHTML := `<article class="pdf-flow"><p class="pdf-empty-note" data-block-id="b0">` + html.EscapeString(scannedEmptyNote) + `</p></article>`
		return emptyHTML, layout, []epub.BlockText{}
	}

	var b strings.Builder
	b.WriteString(`<article class="pdf-flow">`)
	blocks := make([]epub.BlockText, 0, len(paras))
	totalBlocksJSONBytes := 0
	for i, p := range paras {
		id := fmt.Sprintf("b%d", i)
		text := p.text
		escaped := html.EscapeString(text)
		htmlBytes := len(escaped) + 56
		blockJSONBytes := max(len(text), len(escaped)) + 96
		if i == 0 && b.Len()+htmlBytes+blockJSONBytes > maxPageHTMLBytes {
			runes := []rune(text)
			limit := min(len(runes), 96000)
			for limit > 0 {
				text = string(runes[:limit]) + "…"
				escaped = html.EscapeString(text)
				htmlBytes = len(escaped) + 56
				blockJSONBytes = max(len(text), len(escaped)) + 96
				if b.Len()+htmlBytes+blockJSONBytes <= maxPageHTMLBytes {
					break
				}
				limit /= 2
			}
		}
		if b.Len()+htmlBytes+totalBlocksJSONBytes+blockJSONBytes > maxPageHTMLBytes {
			break
		}
		totalBlocksJSONBytes += blockJSONBytes
		b.WriteString(`<p data-block-id="`)
		b.WriteString(id)
		b.WriteString(`">`)
		b.WriteString(escaped)
		b.WriteString(`</p>`)

		rect := normalizePDFRect(p.left, p.top, p.right, p.bottom, meta.WidthPt, meta.HeightPt)
		layout.Blocks = append(layout.Blocks, epub.PDFTextBlock{
			BlockID: id,
			Text:    text,
			Rect:    rect,
		})
		blocks = append(blocks, epub.BlockText{
			BlockID: id,
			Text:    text,
		})
	}
	b.WriteString(`</article>`)
	return b.String(), layout, blocks
}

func collectRuns(s *responses.GetPageTextStructured) []pdfRun {
	if s == nil {
		return nil
	}
	var runs []pdfRun
	for _, r := range s.Rects {
		if r == nil {
			continue
		}
		txt := cleanRunText(r.Text)
		if txt == "" {
			continue
		}
		pos := r.PointPosition
		if !validBox(pos) {
			continue
		}
		runs = append(runs, pdfRun{
			text:   txt,
			left:   min(pos.Left, pos.Right),
			right:  max(pos.Left, pos.Right),
			bottom: min(pos.Bottom, pos.Top),
			top:    max(pos.Bottom, pos.Top),
		})
	}
	if len(runs) > 0 || len(s.Chars) == 0 {
		return runs
	}
	var cur *pdfRun
	for _, ch := range s.Chars {
		if ch == nil || ch.Text == "" || ch.Text == "\x00" {
			continue
		}
		if ch.Text == "\r" || ch.Text == "\n" {
			if cur != nil {
				if trimmed := cleanRunText(cur.text); trimmed != "" {
					cur.text = trimmed
					runs = append(runs, *cur)
				}
				cur = nil
			}
			continue
		}
		pos := ch.PointPosition
		if !validBox(pos) {
			continue
		}
		l, r := min(pos.Left, pos.Right), max(pos.Left, pos.Right)
		b, t := min(pos.Bottom, pos.Top), max(pos.Bottom, pos.Top)
		if cur == nil {
			cur = &pdfRun{text: ch.Text, left: l, right: r, bottom: b, top: t}
			continue
		}
		h := max(cur.height(), max(1.0, t-b))
		if math.Abs(((t+b)*0.5)-cur.midY()) <= 0.5*h && l >= cur.left-h && l-cur.right <= 2.5*h {
			cur.text += ch.Text
			cur.left = min(cur.left, l)
			cur.right = max(cur.right, r)
			cur.bottom = min(cur.bottom, b)
			cur.top = max(cur.top, t)
		} else {
			if trimmed := cleanRunText(cur.text); trimmed != "" {
				cur.text = trimmed
				runs = append(runs, *cur)
			}
			cur = &pdfRun{text: ch.Text, left: l, right: r, bottom: b, top: t}
		}
	}
	if cur != nil {
		if trimmed := cleanRunText(cur.text); trimmed != "" {
			cur.text = trimmed
			runs = append(runs, *cur)
		}
	}
	return runs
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
	if len(runs) == 0 {
		return nil
	}
	lines := []pdfRun{runs[0]}
	for _, r := range runs[1:] {
		prev := &lines[len(lines)-1]
		h := max(prev.height(), r.height())
		sameBaseline := math.Abs(r.midY()-prev.midY()) <= 0.45*h
		horizGap := r.left - prev.right
		if sameBaseline && horizGap >= -0.8*h && horizGap <= 3.0*h {
			prev.text = joinInlineText(prev.text, r.text, horizGap > 0.16*h)
			prev.left = min(prev.left, r.left)
			prev.right = max(prev.right, r.right)
			prev.bottom = min(prev.bottom, r.bottom)
			prev.top = max(prev.top, r.top)
			continue
		}
		lines = append(lines, r)
	}
	return lines
}

func coalesceParagraphs(lines []pdfRun) []pdfRun {
	if len(lines) == 0 {
		return nil
	}
	type paraState struct {
		pdfRun
		lastLine pdfRun
	}
	states := []paraState{{pdfRun: lines[0], lastLine: lines[0]}}
	for _, line := range lines[1:] {
		cur := &states[len(states)-1]
		prevH := cur.lastLine.height()
		curH := line.height()
		vGap := cur.lastLine.bottom - line.top
		sameScale := curH >= 0.75*prevH && curH <= 1.35*prevH
		belowPrev := vGap >= -0.35*prevH && vGap <= 0.85*prevH
		sameColumn := math.Abs(line.left-cur.left) <= 2.5*prevH
		prevShort := (cur.right-cur.left) > 8*prevH && cur.lastLine.right < cur.right-3.5*prevH
		underCap := utf8.RuneCountInString(cur.text)+utf8.RuneCountInString(line.text) <= maxBlockRunes

		if sameScale && belowPrev && sameColumn && !prevShort && underCap {
			cur.text = joinLineBreakText(cur.text, line.text)
			cur.left = min(cur.left, line.left)
			cur.right = max(cur.right, line.right)
			cur.bottom = min(cur.bottom, line.bottom)
			cur.top = max(cur.top, line.top)
			cur.lastLine = line
			continue
		}
		states = append(states, paraState{pdfRun: line, lastLine: line})
	}
	out := make([]pdfRun, len(states))
	for i, s := range states {
		out[i] = s.pdfRun
	}
	return out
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
