package pdf

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"agy-sideread/internal/epub"
)

func resolveDarklineBin() (string, error) {
	if os.Getenv("AGY_SIDEREAD_DISABLE_DARKLINE") == "1" {
		return "", exec.ErrNotFound
	}
	bin := os.Getenv("AGY_SIDEREAD_DARKLINE_BIN")
	if bin == "" {
		bin = "darkline"
	}
	return exec.LookPath(bin)
}

// ActiveEngine reports availability. Individual pages can still need PDFium.
func ActiveEngine() string {
	if _, err := resolveDarklineBin(); err == nil {
		return "darkline"
	}
	return "builtin"
}

type flowSpan struct {
	Text                    string
	Bold, Italic, Code, Sup bool
	Note                    *int
	Link                    *struct {
		URI  string
		Page int
	}
}

type flowCell struct {
	Row, Rows, At, Cols int
	Text                string
}

type flowBlock struct {
	Kind     string
	Page     int
	Empty    bool
	Reflows  *bool
	Level, N int
	Mark     string
	Spans    []flowSpan
	Lines    []string
	Ordered  bool
	Items    []struct {
		Depth, Number int
		Spans         []flowSpan
	}
	Alt        string
	HeaderRows int `json:"header_rows"`
	Rows       [][]string
	Cells      []flowCell
	Region     struct {
		Page int
		Rect [4]float64
	}
	Source []struct {
		Page  int
		Rects [][4]float64
	}
}

// The JSON and note destinations are one-based. Only window starts and
// SideRead page indices are zero-based.
type flowPage struct {
	blocks    []*flowBlock
	notes     map[int]int
	fixed     bool
	straddled bool
}

type flowWindow struct {
	bin   string
	start int
	pages map[int]*flowPage
}

func (d *document) darklinePage(ctx context.Context, index int) *flowPage {
	if !filepath.IsAbs(d.path) {
		return nil
	}
	bin, err := resolveDarklineBin()
	if err != nil {
		return nil
	}
	const windowSize = 6
	start := index / windowSize * windowSize
	for i, w := range d.flowWindows {
		if w.start == start && w.bin == bin {
			copy(d.flowWindows[1:i+1], d.flowWindows[:i])
			d.flowWindows[0] = w
			return w.pages[index+1]
		}
	}
	pages := exportFlow(ctx, bin, d.path, start+1, min(start+windowSize, d.info.PageCount))
	if ctx.Err() != nil {
		return nil
	}
	// Keep failures too: a broken executable must not stall every page of a
	// full-book index. Bound retention independently of document length.
	const maxWindows = 4
	if len(d.flowWindows) < maxWindows {
		d.flowWindows = append(d.flowWindows, flowWindow{})
	}
	copy(d.flowWindows[1:], d.flowWindows)
	d.flowWindows[0] = flowWindow{bin: bin, start: start, pages: pages}
	return pages[index+1]
}

// Bound stdout before decoding. A six-page export can include substantially
// more source geometry than the final chapter payload.
type flowOutput struct{ data bytes.Buffer }

func (o *flowOutput) Write(p []byte) (int, error) {
	if len(p) > (16<<20)-o.data.Len() {
		return 0, io.ErrShortWrite
	}
	return o.data.Write(p)
}

func exportFlow(ctx context.Context, bin, path string, first, last int) map[int]*flowPage {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "export", "--to", "json", "--pages", fmt.Sprintf("%d-%d", first, last), "--", path)
	cmd.WaitDelay = time.Second
	var out flowOutput
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil || ctx.Err() != nil {
		return nil
	}
	var root struct {
		Schema string
		Blocks []flowBlock
	}
	if json.Unmarshal(out.data.Bytes(), &root) != nil || root.Schema != "reader.flow/1" {
		return nil
	}
	return groupFlow(root.Blocks, first, last)
}

func groupFlow(blocks []flowBlock, first, last int) map[int]*flowPage {
	pages := make(map[int]*flowPage)
	notes := make(map[int]int)
	fallback := make(map[int]bool)
	current := first
	for i := range blocks {
		b := &blocks[i]
		if b.Kind == "page" {
			current = b.Page
			if b.Empty || b.Reflows != nil && !*b.Reflows {
				fallback[current] = true
			}
			continue
		}
		owner := current
		if b.Region.Page > 0 {
			owner = b.Region.Page
		} else if len(b.Source) > 0 {
			owner = b.Source[0].Page
		}
		if owner < first || owner > last {
			continue
		}
		if !b.hasContent() {
			fallback[owner] = true
			continue
		}
		if pages[owner] == nil {
			pages[owner] = &flowPage{notes: notes}
		}
		pages[owner].blocks = append(pages[owner].blocks, b)
		if b.Kind == "footnote" {
			notes[b.N] = owner
		}
	}
	// A continuation with no other blocks must not be indexed a second time
	// by PDFium. If a paragraph straddles a fixed page, keep both ends in
	// PDFium, since its text cannot be split reliably by the source boxes.
	for changed := true; changed; {
		changed = false
		for owner, p := range pages {
			for _, b := range p.blocks {
				if b.Kind != "para" {
					continue
				}
				for _, s := range b.Source {
					if s.Page <= 0 || s.Page == owner {
						continue
					}
					p.straddled = true
					if s.Page < first || s.Page > last {
						continue
					}
					if fallback[owner] != fallback[s.Page] {
						fallback[owner], fallback[s.Page] = true, true
						changed = true
					}
					if pages[s.Page] == nil {
						pages[s.Page] = &flowPage{notes: notes}
					}
					pages[s.Page].straddled = true
				}
			}
		}
	}
	for page := range fallback {
		if p := pages[page]; p != nil {
			p.fixed = true
		}
	}
	return pages
}

// A fixed page uses PDFium's native note IDs. Keep those IDs for local
// links, and expose the matching flow fragment via the UI's data-anchor
// lookup. The printed mark may differ from darkline's window-wide number.
func (p *flowPage) linkFixedNotes(flow string, layout *epub.PDFPageLayout) string {
	var pairs []string
	for _, b := range p.blocks {
		if b.Kind != "footnote" {
			continue
		}
		mark := noteNumber(b.Mark)
		if mark == "" {
			mark = strconv.Itoa(b.N)
		}
		pairs = append(pairs,
			fmt.Sprintf(`data-anchor="fn-p%d-%s"`, layout.PageIndex+1, mark),
			fmt.Sprintf(`data-anchor="fn-df-%d"`, b.N))
	}
	if len(pairs) > 0 {
		linked := strings.NewReplacer(pairs...).Replace(flow)
		if jsonSize(linked)+jsonSize(layout.Blocks) <= maxPageHTMLBytes {
			return linked
		}
	}
	return flow
}

func hasFlowText(s flowSpan) bool {
	return strings.TrimSpace(s.Text) != ""
}

func (b *flowBlock) hasContent() bool {
	switch b.Kind {
	case "title", "heading", "para", "caption", "footnote":
		return slices.ContainsFunc(b.Spans, hasFlowText)
	case "list":
		for _, item := range b.Items {
			if !slices.ContainsFunc(item.Spans, hasFlowText) {
				return false
			}
		}
		return len(b.Items) > 0
	case "code":
		return len(b.Lines) > 0
	case "figure":
		return b.Region.Page > 0 && b.Region.Rect[2] > b.Region.Rect[0] && b.Region.Rect[3] > b.Region.Rect[1]
	case "table":
		return len(b.Cells) > 0 || len(b.Rows) > 0
	}
	return false
}

func (b *flowBlock) bounds(page int) [4]float64 {
	if b.Region.Page == page {
		return b.Region.Rect
	}
	var r [4]float64
	found := false
	for _, s := range b.Source {
		if s.Page != page {
			continue
		}
		for _, box := range s.Rects {
			if !found {
				r = box
				found = true
				continue
			}
			r = [4]float64{min(r[0], box[0]), min(r[1], box[1]), max(r[2], box[2]), max(r[3], box[3])}
		}
	}
	return r
}

func (b *flowBlock) rect(meta PageMeta) [4]float64 {
	// reader.flow/1 already uses a top-left origin, unlike PDFium.
	r := b.bounds(meta.Index + 1)
	for i, scale := range []float64{meta.WidthPt, meta.HeightPt} {
		lo, hi := clamp01(r[i]/scale), clamp01(r[i+2]/scale)
		r[i] = min(lo, 1-.002)
		r[i+2] = max(hi, r[i]+.002)
	}
	return r
}

// Write visible text and markup together to keep selection offsets and FTS
// aligned, including separators between list items, table rows and cells.
type flowWriter struct {
	markup, plain   strings.Builder
	page, pageCount int
	notes           map[int]int
}

func (w *flowWriter) text(s string) {
	w.plain.WriteString(s)
	w.markup.WriteString(html.EscapeString(s))
}

func (w *flowWriter) spans(spans []flowSpan) {
	for _, s := range spans {
		w.plain.WriteString(s.Text)
		value := html.EscapeString(s.Text)
		if s.Code {
			value = "<code>" + value + "</code>"
		}
		if s.Bold {
			value = "<strong>" + value + "</strong>"
		}
		if s.Italic {
			value = "<em>" + value + "</em>"
		}
		if s.Sup {
			value = "<sup>" + value + "</sup>"
		}
		if s.Note != nil {
			frag := "fn-df-" + strconv.Itoa(*s.Note)
			target := w.notes[*s.Note]
			if target == 0 {
				target = w.page
			}
			value = fmt.Sprintf(`<a href="#sr-a-%s" data-sr-href="page:%d" data-sr-fragment="%s" data-sr-noteref="1">%s</a>`, frag, target, frag, value)
		} else if link := s.Link; link != nil {
			uri := strings.ToLower(link.URI)
			switch {
			case strings.HasPrefix(uri, "https://"), strings.HasPrefix(uri, "http://"):
				value = `<a href="` + html.EscapeString(link.URI) + `" rel="noopener noreferrer" target="_blank">` + value + "</a>"
			case link.Page >= 1 && link.Page <= w.pageCount:
				value = fmt.Sprintf(`<a href="#" data-sr-href="page:%d">%s</a>`, link.Page, value)
			}
		}
		w.markup.WriteString(value)
	}
}

func (w *flowWriter) list(b *flowBlock, attr string) {
	tag := "ul"
	if b.Ordered {
		tag = "ol"
		if len(b.Items) > 0 {
			attr = fmt.Sprintf(` start="%d"`, max(1, b.Items[0].Number)) + attr
		}
	}
	w.markup.WriteString("<" + tag + attr + ">")
	depth := 0
	for i, item := range b.Items {
		if i > 0 {
			if item.Depth > depth {
				w.markup.WriteString("<" + tag + ">")
				depth++
			} else {
				for depth > max(0, item.Depth) {
					w.markup.WriteString("</li></" + tag + ">")
					depth--
				}
				w.markup.WriteString("</li>")
			}
			w.text("\n")
		}
		w.markup.WriteString("<li>")
		w.spans(item.Spans)
	}
	if len(b.Items) > 0 {
		w.markup.WriteString("</li>")
	}
	for range depth {
		w.markup.WriteString("</" + tag + "></li>")
	}
	w.markup.WriteString("</" + tag + ">")
}

func (w *flowWriter) table(b *flowBlock, attr string) {
	rows := make([][]flowCell, len(b.Rows))
	if len(b.Cells) > 0 {
		for _, c := range b.Cells {
			if c.Row < 0 || c.Row > len(b.Rows)+len(b.Cells) {
				continue
			}
			for len(rows) <= c.Row {
				rows = append(rows, nil)
			}
			rows[c.Row] = append(rows[c.Row], c)
		}
		for _, row := range rows {
			slices.SortStableFunc(row, func(a, b flowCell) int { return cmp.Compare(a.At, b.At) })
		}
	} else {
		for i, row := range b.Rows {
			for _, s := range row {
				rows[i] = append(rows[i], flowCell{Text: s})
			}
		}
	}
	w.markup.WriteString("<table" + attr + ">")
	if b.HeaderRows > 0 {
		w.markup.WriteString("<thead>")
	} else {
		w.markup.WriteString("<tbody>")
	}
	for i, row := range rows {
		if i > 0 {
			w.text("\n")
		}
		if i > 0 && i == b.HeaderRows {
			w.markup.WriteString("</thead><tbody>")
		}
		tag := "td"
		if i < b.HeaderRows {
			tag = "th"
		}
		w.markup.WriteString("<tr>")
		for j, c := range row {
			if j > 0 {
				w.text("\t")
			}
			w.markup.WriteString("<" + tag)
			if c.Rows > 1 {
				fmt.Fprintf(&w.markup, ` rowspan="%d"`, c.Rows)
			}
			if c.Cols > 1 {
				fmt.Fprintf(&w.markup, ` colspan="%d"`, c.Cols)
			}
			w.markup.WriteString(">")
			w.text(c.Text)
			w.markup.WriteString("</" + tag + ">")
		}
		w.markup.WriteString("</tr>")
	}
	if b.HeaderRows > 0 && b.HeaderRows >= len(rows) {
		w.markup.WriteString("</thead><tbody>")
	}
	w.markup.WriteString("</tbody></table>")
}

func (w *flowWriter) block(b *flowBlock, id string, rect [4]float64) {
	attr := ` data-block-id="` + id + `"`
	tag := "p"
	switch b.Kind {
	case "title":
		tag = "h2"
	case "heading":
		tag = "h" + strconv.Itoa(max(2, min(4, b.Level)))
	case "caption":
		attr = ` class="pdf-caption"` + attr
	case "footnote":
		tag = "aside"
		frag := "fn-df-" + strconv.Itoa(b.N)
		attr = ` data-sr-note="1" data-anchor="` + frag + `" id="sr-a-` + frag + `"` + attr
	case "code":
		w.markup.WriteString("<pre" + attr + "><code>")
		w.text(strings.Join(b.Lines, "\n"))
		w.markup.WriteString("</code></pre>")
		return
	case "list":
		w.list(b, attr)
		return
	case "table":
		w.table(b, attr)
		return
	case "figure":
		fmt.Fprintf(&w.markup, `<figure class="pdf-figure"%s><img class="sr-deferred-img" data-sr-asset="pdf:crop:%d:%g,%g,%g,%g" alt="%s"></figure>`, attr, w.page-1, rect[0], rect[1], rect[2], rect[3], html.EscapeString(b.Alt))
		return
	}
	w.markup.WriteString("<" + tag + attr + ">")
	w.spans(b.Spans)
	w.markup.WriteString("</" + tag + ">")
}

func (p *flowPage) content(meta PageMeta, pageCount int) (string, *epub.PDFPageLayout, []epub.BlockText) {
	layout := &epub.PDFPageLayout{PageIndex: meta.Index, PageLabel: meta.PageLabel, WidthPt: meta.WidthPt, HeightPt: meta.HeightPt, AssetHref: fmt.Sprintf("pdf:page:%d", meta.Index), Blocks: []epub.PDFTextBlock{}}
	const open = `<article class="pdf-flow">`
	const closeTag = "</article>"
	var body strings.Builder
	body.WriteString(open)
	var blocks []epub.BlockText
	// As in buildPageContent, charge the JSON-escaped HTML and layout
	// together. A fragment contributes no extra string quotes.
	remaining := maxPageHTMLBytes - jsonSize(open+closeTag) - len("[]")
	for i, b := range p.blocks {
		id := "b" + strconv.Itoa(i)
		block := epub.PDFTextBlock{BlockID: id, Rect: b.rect(meta)}
		w := flowWriter{page: meta.Index + 1, pageCount: pageCount, notes: p.notes}
		w.block(b, id, block.Rect)
		block.Text = w.plain.String()
		fragment := w.markup.String()
		if i > 0 {
			remaining-- // array comma
		}
		cost := jsonSize(fragment) - 2 + jsonSize(block)
		if cost > remaining {
			if i > 0 {
				break
			}
			// Retain a valid plain-text prefix rather than cutting through markup.
			end := min(len(block.Text), remaining/2)
			for cost > remaining {
				for end > 0 && end < len(block.Text) && !utf8.RuneStart(block.Text[end]) {
					end--
				}
				block.Text = block.Text[:end] + "…"
				fragment = blockHTML(pdfRun{text: block.Text}, id, meta, nil)
				cost = jsonSize(fragment) - 2 + jsonSize(block)
				end /= 2
			}
			remaining = 0
		}
		body.WriteString(fragment)
		layout.Blocks = append(layout.Blocks, block)
		blocks = append(blocks, epub.BlockText{BlockID: id, Text: block.Text})
		remaining -= cost
		if remaining <= 0 {
			break
		}
	}
	body.WriteString(closeTag)
	return body.String(), layout, blocks
}

func fitPhysicalLayout(flowHTML string, layout *epub.PDFPageLayout) *epub.PDFPageLayout {
	if layout == nil || jsonSize(flowHTML)+jsonSize(layout.Blocks) <= maxPageHTMLBytes {
		return layout
	}
	for i := range layout.Blocks {
		layout.Blocks[i].Lines = nil
		if jsonSize(flowHTML)+jsonSize(layout.Blocks) <= maxPageHTMLBytes {
			return layout
		}
	}
	for len(layout.Blocks) > 0 && jsonSize(flowHTML)+jsonSize(layout.Blocks) > maxPageHTMLBytes {
		layout.Blocks = layout.Blocks[:len(layout.Blocks)-1]
	}
	return layout
}
