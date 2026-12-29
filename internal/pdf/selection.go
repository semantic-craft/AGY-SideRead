package pdf

import (
	"math"
	"unicode"

	"agy-sideread/internal/epub"
	"github.com/klippa-app/go-pdfium/responses"
)

// Keep the original rows only for display. Full-text indexing needs just runs.
func pageTextRuns(chars *responses.GetPageTextStructured, needLayout bool) ([]pdfRun, [][]glyph) {
	if !needLayout {
		return collectRuns(chars), nil
	}
	var rows [][]glyph
	runs := collectRows(chars, func(row []glyph) { rows = append(rows, append([]glyph(nil), row...)) })
	return runs, rows
}

// Match by physical location and then by text. A repeated sentence in a
// different paragraph must never lend this paragraph its coordinates.
func attachSelectionGeometry(flow string, layout *epub.PDFPageLayout, rows [][]glyph, meta PageMeta) {
	if len(rows) == 0 {
		return
	}
	remaining := maxPageHTMLBytes - jsonSize(flow) - jsonSize(layout.Blocks)
	for i := range layout.Blocks {
		b := &layout.Blocks[i]
		if b.Text == "" || remaining < len(b.Text) {
			continue
		}
		lines := matchFlowRows(*b, rows, meta)
		if len(lines) == 0 {
			continue
		}
		// For built-in text, line rectangles already count toward the budget.
		// Leave those lines intact if the additional coordinates do not fit.
		cost := jsonSize(lines)
		if len(b.Lines) == 0 {
			cost += len(`,"lines":`)
		} else {
			cost -= jsonSize(b.Lines)
		}
		if cost <= remaining {
			b.Lines = lines
			remaining -= cost
		}
	}
}

func matchFlowRows(b epub.PDFTextBlock, rows [][]glyph, meta PageMeta) []epub.PDFTextLine {
	text := []rune(b.Text)
	n := 0
	var lines []epub.PDFTextLine
	for _, row := range rows {
		start := n
		var box pdfRun
		var ends []float64
		for _, g := range row {
			x, y := (g.left+g.right)/2/meta.WidthPt, 1-g.midY()/meta.HeightPt
			if x < b.Rect[0] || x > b.Rect[2] || y < b.Rect[1] || y > b.Rect[3] {
				continue
			}
			if len(ends) == 0 {
				box = g.pdfRun
			} else {
				if g.left < box.left || g.right <= box.right {
					return nil
				}
				box.include(g.pdfRun)
			}
			for n < len(text) && unicode.IsSpace(text[n]) {
				ends = append(ends, g.left)
				n++
			}
			if n == len(text) || string(text[n]) != g.text {
				return nil
			}
			ends = append(ends, g.right)
			n++
		}
		if n == start {
			continue
		}
		for n < len(text) && unicode.IsSpace(text[n]) {
			ends = append(ends, box.right)
			n++
		}
		r := box.rect(meta)
		for k := range 2 {
			r[k] = max(r[k], b.Rect[k])
			r[k+2] = min(r[k+2], b.Rect[k+2])
			if r[k] >= r[k+2] {
				return nil
			}
		}
		line := epub.PDFTextLine{Text: string(text[start:n]), Rect: r}
		// Normalize in PDF points before the page rectangle is rounded.
		for _, x := range ends {
			edge := uint16(math.Round(10000 * clamp01((x-box.left)/(box.right-box.left))))
			if j := len(line.Ends); j > 0 {
				edge = max(edge, line.Ends[j-1])
			}
			line.Ends = append(line.Ends, edge)
		}
		lines = append(lines, line)
	}
	if n != len(text) {
		return nil
	}
	return lines
}
