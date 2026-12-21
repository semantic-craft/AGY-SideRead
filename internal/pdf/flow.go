package pdf

import (
	"cmp"
	"math"
	"regexp"
	"slices"
	"strings"

	"agy-sideread/internal/epub"
)

var (
	digits     = regexp.MustCompile(`[0-9]+`)
	pageNumber = regexp.MustCompile(`^(?i:[-–—]? *(?:page +)?[0-9]{1,5} *[-–—]?)$`)
	bullet     = regexp.MustCompile(`^(?:[•●○▪◦‣◆]|[-*–—] +) *`)
	numbered   = regexp.MustCompile(`^(?:[0-9]{1,3}[.)、]|\([0-9]{1,3}\)) +`)
	noteRef    = regexp.MustCompile(`\[[0-9]{1,3}\]|[⁰¹²³⁴⁵⁶⁷⁸⁹]{1,3}`)
	definition = regexp.MustCompile(`^(\[[0-9]{1,3}\]|[⁰¹²³⁴⁵⁶⁷⁸⁹]{1,3}|[0-9]{1,3}[.)]?)(?: +\S|[^0-9 .])`)
	codeSyntax = regexp.MustCompile(`^(?:func |def |class |return |if |for |while |import |#include |[{}])|:=| => | = |[;{}]$`)
	numberCell = regexp.MustCompile(`^[-+<>=±]?\s*\d+(?:[.,]\d+)?(?:%|\*+)?$`)
)

func noteNumber(marker string) string {
	return strings.Map(func(c rune) rune {
		for i, r := range []rune(superscripts) {
			if c == r {
				return '0' + rune(i)
			}
		}
		if c >= '0' && c <= '9' {
			return c
		}
		return -1
	}, marker)
}

func edgeKey(line pdfRun, meta PageMeta) string {
	y := line.midY() / meta.HeightPt
	if y > .15 && y < .85 {
		return ""
	}
	band := "top:"
	if y < .5 {
		band = "bottom:"
	}
	shape := strings.ToLower(strings.Join(strings.Fields(line.text), ""))
	return band + digits.ReplaceAllString(shape, "#")
}

func outlineTitles(nodes []epub.TOCNode, meta PageMeta, titles map[string]string) {
	for _, n := range nodes {
		if n.Href == meta.Href && n.Title != "Page "+meta.PageLabel {
			tag := "h2"
			if n.Level > 1 {
				tag = "h3"
			}
			titles[strings.ToLower(strings.Join(strings.Fields(n.Title), ""))] = tag
		}
		outlineTitles(n.Children, meta, titles)
	}
}

func sharesRow(lines []pdfRun, i int) bool {
	a := lines[i]
	for j, b := range lines {
		overlap := min(a.top, b.top) - max(a.bottom, b.bottom)
		if i != j && (overlap > .3*min(a.height(), b.height()) || (b.kind != "table" && math.Abs(a.midY()-b.midY()) <= .65*max(a.height(), b.height()))) {
			return true
		}
	}
	return false
}

func structurePage(lines, figures []pdfRun, meta PageMeta, m *Measures, toc []epub.TOCNode) []pdfRun {
	titles := map[string]string{}
	outlineTitles(toc, meta, titles)
	// Protect complete tables before filtering recurring headers and footers.
	lines = groupTables(lines, m.bodySize)
	lines = slices.DeleteFunc(lines, func(line pdfRun) bool {
		return line.kind == "" && m.furniture[edgeKey(line, meta)] && line.size() <= 1.1*m.bodySize &&
			!pageNumber.MatchString(line.text) && titles[strings.ToLower(strings.Join(strings.Fields(line.text), ""))] == ""
	})
	kept := make([]pdfRun, 0, len(lines))
	margin := meta.WidthPt
	refs := map[string]bool{}
	for i, line := range lines {
		key := edgeKey(line, meta)
		heading := titles[strings.ToLower(strings.Join(strings.Fields(line.text), ""))]
		if key != "" && heading == "" && pageNumber.MatchString(line.text) && !sharesRow(lines, i) {
			continue
		}
		if heading != "" {
			line.kind = heading
		}
		kept = append(kept, line)
		margin = min(margin, line.left)
		for _, ref := range noteRef.FindAllString(line.text, -1) {
			if !strings.HasPrefix(line.text, ref) {
				refs[noteNumber(ref)] = true
			}
		}
	}
	lines = readingOrder(append(kept, figures...), meta.WidthPt, m.bodySize)
	notes := map[string]bool{}
	for i := range lines {
		l := &lines[i]
		if l.kind != "" {
			continue
		}
		if l.midY() < .25*meta.HeightPt {
			if match := definition.FindStringSubmatch(l.text); match != nil {
				n := noteNumber(match[1])
				if !notes[n] && (refs[n] || (l.size() < .9*m.bodySize && strings.HasPrefix(match[1], "["))) {
					notes[n] = true
					l.kind, l.note = "aside", n
					continue
				}
			}
		}
		switch {
		case l.mono || (l.left > margin+1.8*m.bodySize && codeSyntax.MatchString(l.text)):
			l.kind = "pre"
		case l.size() > 1.35*m.bodySize:
			l.kind = "h2"
		case l.size() > 1.1*m.bodySize:
			l.kind = "h3"
		case bullet.MatchString(l.text):
			l.kind = "ul"
			l.text = bullet.ReplaceAllString(l.text, "")
		case numbered.MatchString(l.text):
			l.kind = "ol"
			l.ordinal = digits.FindString(l.text)
			l.text = numbered.ReplaceAllString(l.text, "")
		}
	}
	return coalesceParagraphs(lines)
}

func topDown(a, b pdfRun) int {
	if a.top != b.top {
		return cmp.Compare(b.top, a.top)
	}
	return compareLeft(a, b)
}

func compareLeft(a, b pdfRun) int {
	return cmp.Compare(a.left, b.left)
}

// Form tables before looking for a gutter. Two aligned prose columns alone
// are ambiguous, so a two-cell row also needs numeric data in the group.
func groupTables(lines []pdfRun, em float64) []pdfRun {
	slices.SortStableFunc(lines, topDown)
	var rows [][]pdfRun
	for len(lines) > 0 {
		n := 1
		for n < len(lines) && math.Abs(lines[0].midY()-lines[n].midY()) < .4*em {
			n++
		}
		row := lines[:n]
		slices.SortStableFunc(row, compareLeft)
		rows = append(rows, row)
		lines = lines[n:]
	}
	var result []pdfRun
	for len(rows) > 0 {
		row := rows[0]
		n := 1
		numeric := false
		if len(row) >= 2 {
			for n < len(rows) && aligned(row, rows[n], em) && rows[n-1][0].midY()-rows[n][0].midY() < 2.6*em {
				for _, cell := range rows[n] {
					if numberCell.MatchString(cell.text) {
						numeric = true
					}
				}
				n++
			}
		}
		if n < 2 || (len(row) == 2 && !numeric) {
			for _, r := range rows[:n] {
				result = append(result, r...)
			}
		} else {
			table := pdfRun{kind: "table", left: row[0].left, right: row[0].right, top: row[0].top, bottom: row[0].bottom}
			for i, r := range rows[:n] {
				line := r[0]
				for _, cell := range r[1:] {
					line.include(cell)
					line.text += "\t" + cell.text
				}
				if i+1 < n {
					line.text += "\n"
				}
				table.include(line)
				table.lines = append(table.lines, line)
			}
			table.text = joinLines(table.lines)
			result = append(result, table)
		}
		rows = rows[n:]
	}
	return result
}

func aligned(a, b []pdfRun, em float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i, c := range a {
		if math.Abs(c.left-b[i].left) > em && math.Abs(c.right-b[i].right) > em {
			return false
		}
	}
	return true
}

// Estimate the gutter from the inner edges of neighboring lines. Short
// last lines can widen the gap, so favor the common interval near center.
func gutter(lines []pdfRun, width, em float64) float64 {
	lo, hi := .3*width, .7*width
	for i := 1; i < len(lines); i++ {
		a, b := lines[i-1], lines[i]
		if math.Abs(a.midY()-b.midY()) > em || a.kind == "figure" || b.kind == "figure" {
			continue
		}
		if a.left > b.left {
			a, b = b, a
		}
		if a.left >= .3*width || b.left < .3*width || b.left > .7*width || a.right+em > b.left {
			continue
		}
		lo = max(lo, a.right)
		hi = min(hi, b.left)
	}
	if lo >= hi {
		return width / 2
	}
	return min(hi, max(lo, width/2))
}

// Full-width content divides the page into independent column bands.
// Require vertical overlap so an indented paragraph isn't a second column.
func readingOrder(lines []pdfRun, width, em float64) []pdfRun {
	slices.SortStableFunc(lines, topDown)
	split := gutter(lines, width, em)
	var left, right, out []pdfRun
	flush := func() {
		if len(left) > 0 && len(right) > 0 && min(left[0].top, right[0].top) >= max(left[len(left)-1].bottom, right[len(right)-1].bottom)-em {
			out = append(out, left...)
			out = append(out, right...)
		} else {
			start := len(out)
			out = append(out, left...)
			out = append(out, right...)
			slices.SortStableFunc(out[start:], topDown)
		}
		left, right = left[:0], right[:0]
	}
	for _, l := range lines {
		switch {
		case l.right <= split:
			left = append(left, l)
		case l.left >= split:
			right = append(right, l)
		default:
			flush()
			out = append(out, l)
		}
	}
	flush()
	return out
}
