package pdf

import (
	"encoding/json"
	"fmt"
	"html"
	"strings"
	"unicode/utf8"

	"agy-sideread/internal/epub"
)

func (r pdfRun) rect(meta PageMeta) [4]float64 {
	return normalizePDFRect(r.left, r.top, r.right, r.bottom, meta.WidthPt, meta.HeightPt)
}

func jsonSize(v any) int {
	// Only strings and normalized, finite coordinates are serialized here.
	raw, _ := json.Marshal(v)
	return len(raw)
}

func blockHTML(p pdfRun, id string, meta PageMeta, notes map[string]bool) string {
	attr := ` data-block-id="` + id + `"`
	switch p.kind {
	case "figure":
		r := p.rect(meta)
		return fmt.Sprintf(`<figure class="pdf-figure"%s><img class="sr-deferred-img" data-sr-asset="pdf:crop:%d:%g,%g,%g,%g" alt="Figure"></figure>`, attr, meta.Index, r[0], r[1], r[2], r[3])
	case "table":
		var b strings.Builder
		b.WriteString("<table" + attr + "><tbody>")
		for i, row := range strings.Split(p.text, "\n") {
			if i > 0 {
				b.WriteByte('\n')
			}
			b.WriteString("<tr>")
			for j, cell := range strings.Split(row, "\t") {
				if j > 0 {
					b.WriteByte('\t')
				}
				b.WriteString("<td>" + html.EscapeString(cell) + "</td>")
			}
			b.WriteString("</tr>")
		}
		b.WriteString("</tbody></table>")
		return b.String()
	case "aside":
		frag := fmt.Sprintf("fn-p%d-%s", meta.Index+1, p.note)
		return `<aside data-sr-note="1" data-anchor="` + frag + `" id="sr-a-` + frag + `"` + attr + ">" + html.EscapeString(p.text) + "</aside>"
	case "pre":
		return "<pre" + attr + "><code>" + html.EscapeString(p.text) + "</code></pre>"
	}
	tag := "p"
	switch p.kind {
	case "h2", "h3":
		tag = p.kind
	case "ol", "ul":
		tag = "li"
	}
	content := html.EscapeString(p.text)
	if len(notes) > 0 {
		content = noteRef.ReplaceAllStringFunc(content, func(ref string) string {
			n := noteNumber(ref)
			if !notes[n] {
				return ref
			}
			page := meta.Index + 1
			return fmt.Sprintf(`<a href="#sr-a-fn-p%d-%s" data-sr-href="page:%d" data-sr-fragment="fn-p%d-%s" data-sr-noteref="1">%s</a>`, page, n, page, page, n, ref)
		})
	}
	return "<" + tag + attr + ">" + content + "</" + tag + ">"
}

func (p pdfRun) listTag() string {
	if p.kind == "ul" || p.kind == "ol" {
		return p.kind
	}
	return ""
}

func (p pdfRun) openList() string {
	if p.kind == "ol" && p.ordinal != "1" {
		return `<ol start="` + p.ordinal + `">`
	}
	return "<" + p.kind + ">"
}

func buildPageContent(paras []pdfRun, meta PageMeta) (string, *epub.PDFPageLayout, []epub.BlockText) {
	layout := &epub.PDFPageLayout{PageIndex: meta.Index, PageLabel: meta.PageLabel, WidthPt: meta.WidthPt, HeightPt: meta.HeightPt, AssetHref: fmt.Sprintf("pdf:page:%d", meta.Index), Blocks: []epub.PDFTextBlock{}}
	const open = `<article class="pdf-flow">`
	const closeTag = "</article>"
	if len(paras) == 0 {
		return open + `<p class="pdf-empty-note" data-block-id="b0">` + html.EscapeString(scannedEmptyNote) + "</p>" + closeTag, layout, []epub.BlockText{}
	}
	notes := map[string]bool{}
	for _, p := range paras {
		if p.note != "" {
			notes[p.note] = true
		}
	}

	// JSON string escaping is additive across fragments (minus the quotes).
	// Reserve the list closing tag as soon as the list opens.
	remaining := maxPageHTMLBytes - jsonSize(open+closeTag) - len("[]")
	var fragments []string
	var blocks []epub.BlockText
	var list string
	for i, p := range paras {
		id := fmt.Sprintf("b%d", i)
		block := epub.PDFTextBlock{BlockID: id, Text: p.text, Rect: p.rect(meta)}
		next := p.listTag()
		overhead := 0
		if i != 0 {
			overhead++
		} // JSON array comma
		if next != list && next != "" {
			overhead += jsonSize(p.openList()+"</"+next+">") - 2
		}
		fragment := blockHTML(p, id, meta, notes)
		cost := overhead + jsonSize(fragment) - 2 + jsonSize(block)
		if cost > remaining {
			if i != 0 {
				break
			}
			// Emit a plain, UTF-8-safe prefix. Its original line boxes no
			// longer represent it, even if some geometry would still fit.
			end := min(len(p.text), remaining/2)
			for cost > remaining {
				for end > 0 && end < len(p.text) && !utf8.RuneStart(p.text[end]) {
					end--
				}
				block.Text = p.text[:end] + "…"
				fragment = blockHTML(pdfRun{text: block.Text}, id, meta, nil)
				cost = jsonSize(fragment) - 2 + jsonSize(block)
				end /= 2
			}
			remaining = 0
		} else {
			remaining -= cost
		}
		list = next
		layout.Blocks = append(layout.Blocks, block)
		blocks = append(blocks, epub.BlockText{BlockID: id, Text: block.Text})
		fragments = append(fragments, fragment)
		if remaining == 0 {
			break
		}
	}

	// Prefer retaining searchable text to optional geometry. Add multi-line
	// boxes first, charging the exact extra cost of the omitted JSON field.
	for _, multi := range []bool{true, false} {
		for i := range layout.Blocks {
			lines := paras[i].lines
			if len(lines) == 0 || (len(lines) > 1) != multi || remaining < len(lines)*20 {
				continue
			}
			ll := make([]epub.PDFTextLine, len(lines))
			for j, l := range lines {
				ll[j] = epub.PDFTextLine{Text: l.text, Rect: l.rect(meta)}
			}
			if extra := len(`,"lines":`) + jsonSize(ll); extra <= remaining {
				layout.Blocks[i].Lines = ll
				remaining -= extra
			}
		}
	}

	// A dropped definition must never leave a dead popover link.
	trimmed := false
	for _, p := range paras[len(blocks):] {
		if p.note != "" {
			delete(notes, p.note)
			trimmed = true
		}
	}
	var b strings.Builder
	b.WriteString(open)
	list = ""
	for i, fragment := range fragments {
		p := paras[i]
		if trimmed && strings.Contains(fragment, "data-sr-noteref") {
			fragment = blockHTML(p, blocks[i].BlockID, meta, notes)
		}
		next := p.listTag()
		if p.text != blocks[i].Text {
			next = ""
		}
		if next != list {
			if list != "" {
				b.WriteString("</" + list + ">")
			}
			if next != "" {
				b.WriteString(p.openList())
			}
			list = next
		}
		b.WriteString(fragment)
	}
	if list != "" {
		b.WriteString("</" + list + ">")
	}
	b.WriteString(closeTag)
	return b.String(), layout, blocks
}
