package epub

import (
	"bytes"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const inlineImageBudget = 256 * 1024

type Heading struct {
	Title, Anchor string
	Level         int
}

type Cleaned struct {
	HTML, Title string
	Blocks      []BlockText
	Headings    []Heading
}

func CleanHTML(data []byte, chapterHref string, readImage func(string) ([]byte, error)) (Cleaned, error) {
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return Cleaned{}, err
	}
	result := Cleaned{}
	for n := range doc.Descendants() {
		if n.DataAtom == atom.Title && n.Parent.DataAtom == atom.Head {
			result.Title = plainText(n)
			break
		}
	}
	root := element(atom.Div)
	c := cleaner{chapter: chapterHref, image: readImage, remaining: inlineImageBudget, ids: map[string]bool{}}
	body := bodyOf(doc)
	if attr(body, "id") != "" {
		wrapper := element(atom.Div)
		c.anchor(wrapper, body)
		root.AppendChild(wrapper)
		root = wrapper
	}
	for n := range body.ChildNodes() {
		c.append(root, n)
	}

	listText := wrapListText(root)
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if len(n.Data) == 2 && n.Data[0] == 'h' && n.Data[1] >= '1' && n.Data[1] <= '6' {
			result.Headings = append(result.Headings, Heading{plainText(n), attr(n, "data-anchor"), int(n.Data[1] - '0')})
		}
		if !listText[n] && (!blockTag(n.DataAtom) || !leafBlock(n)) {
			continue
		}
		text := plainText(n)
		if text == "" {
			continue
		}
		id := "b" + strconv.Itoa(len(result.Blocks))
		setAttr(n, "data-block-id", id)
		result.Blocks = append(result.Blocks, BlockText{BlockID: id, Text: text})
	}
	var output strings.Builder
	if root.Parent != nil {
		err = html.Render(&output, root)
	} else {
		for n := range root.ChildNodes() {
			if err = html.Render(&output, n); err != nil {
				break
			}
		}
	}
	result.HTML = output.String()
	return result, err
}

type cleaner struct {
	chapter   string
	image     func(string) ([]byte, error)
	remaining int
	ids       map[string]bool
}

func (c *cleaner) append(parent, source *html.Node) {
	if source.Type == html.TextNode {
		parent.AppendChild(&html.Node{Type: html.TextNode, Data: source.Data})
		return
	}
	if source.Type != html.ElementNode {
		return
	}

	switch source.DataAtom {
	case atom.Script, atom.Style, atom.Link, atom.Iframe, atom.Form, atom.Object, atom.Embed,
		atom.Template, atom.Noscript, atom.Meta, atom.Base, atom.Audio, atom.Video, atom.Canvas, atom.Math:
		return
	case atom.Svg:
		for image := range source.Descendants() {
			if image.Namespace == "svg" && image.Data == "image" && c.appendImage(parent, image) {
				if attr(source, "id") != "" {
					if attr(parent.LastChild, "data-anchor") == "" {
						c.anchor(parent.LastChild, source)
					} else {
						wrapper := element(atom.Span)
						c.anchor(wrapper, source)
						parent.InsertBefore(wrapper, parent.LastChild)
					}
				}
				return
			}
		}
		return
	case atom.Img:
		c.appendImage(parent, source)
		return
	}
	if source.Namespace != "" {
		return
	}

	n := element(source.DataAtom)
	switch source.DataAtom {
	case atom.A:
		c.link(n, attr(source, "href"))
	case atom.Input:
		if attr(source, "type") != "checkbox" {
			return
		}
		setAttr(n, "type", "checkbox")
		setAttr(n, "disabled", "")
		for _, attr := range source.Attr {
			if attr.Key == "checked" && attr.Namespace == "" {
				setAttr(n, "checked", "")
			}
		}
	case atom.Table:
		wrapper := element(atom.Div)
		setAttr(wrapper, "class", "sr-table-wrap")
		parent.AppendChild(wrapper)
		parent = wrapper
	case atom.Td, atom.Th:
		for _, key := range []string{"colspan", "rowspan"} {
			if num, err := strconv.Atoi(attr(source, key)); err == nil && num > 0 && num <= 1000 {
				setAttr(n, key, strconv.Itoa(num))
			}
		}
		if scope := attr(source, "scope"); scope == "row" || scope == "col" || scope == "rowgroup" || scope == "colgroup" {
			setAttr(n, "scope", scope)
		}
	case atom.Ol, atom.Li:
		key := "start"
		if source.DataAtom == atom.Li {
			key = "value"
		}
		if num, err := strconv.Atoi(attr(source, key)); err == nil {
			setAttr(n, key, strconv.Itoa(num))
		}
	case atom.Article, atom.Section, atom.Aside, atom.Header, atom.Footer, atom.Main, atom.Nav,
		atom.Div, atom.Span, atom.P, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6,
		atom.Blockquote, atom.Pre, atom.Code, atom.Ul, atom.Dl, atom.Dt, atom.Dd, atom.Figure, atom.Figcaption,
		atom.Tbody, atom.Thead, atom.Tfoot, atom.Tr, atom.Caption, atom.Col, atom.Colgroup,
		atom.Em, atom.Strong, atom.B, atom.I, atom.U, atom.S, atom.Del, atom.Ins, atom.Mark, atom.Abbr, atom.Cite,
		atom.Small, atom.Sup, atom.Sub, atom.Ruby, atom.Rt, atom.Rp, atom.Kbd, atom.Samp, atom.Var, atom.Q,
		atom.Hr, atom.Br, atom.Wbr:
	default:
		if attr(source, "id") == "" {
			for child := range source.ChildNodes() {
				c.append(parent, child)
			}
			return
		}
		n = element(atom.Span)
	}

	markNote(n, source)
	c.anchor(n, source)
	if lang := attr(source, "lang"); lang != "" {
		setAttr(n, "lang", lang)
	}
	if title := attr(source, "title"); title != "" {
		setAttr(n, "title", title)
	}
	if dir := attr(source, "dir"); dir == "ltr" || dir == "rtl" || dir == "auto" {
		setAttr(n, "dir", dir)
	}
	parent.AppendChild(n)
	for child := range source.ChildNodes() {
		c.append(n, child)
	}
}

func markNote(n, source *html.Node) {
	switch n.DataAtom {
	case atom.A, atom.Aside, atom.Li, atom.Div, atom.Section, atom.P:
	default:
		return
	}
	var kind string
	for _, a := range source.Attr {
		if (a.Namespace == "" && a.Key == "epub:type") || (a.Namespace == "epub" && a.Key == "type") {
			kind = a.Val
		}
	}
	role := attr(source, "role")
	if n.DataAtom == atom.A {
		class := attr(source, "class")
		if hasToken(kind+" "+role+" "+class, "backlink", "doc-backlink", "backref", "footnote-backref") {
			return
		}
		if hasToken(kind, "noteref") || hasToken(role, "doc-noteref") ||
			hasToken(class, "footnote", "footnote-ref", "noteref", "endnote-ref", "fnref") {
			setAttr(n, "data-sr-noteref", "1")
		}
	} else if hasToken(kind, "footnote", "endnote", "rearnote", "note") || hasToken(role, "doc-footnote", "doc-endnote") {
		setAttr(n, "data-sr-note", "1")
	}
}

func hasToken(value string, tokens ...string) bool {
	for token := range strings.FieldsSeq(value) {
		if slices.Contains(tokens, token) {
			return true
		}
	}
	return false
}

func (c *cleaner) anchor(n, source *html.Node) {
	id := attr(source, "id")
	if id == "" && source.DataAtom == atom.A {
		id = attr(source, "name")
	}
	if id != "" && !c.ids[id] {
		c.ids[id] = true
		setAttr(n, "data-anchor", id)
		setAttr(n, "id", safeAnchor(id))
	}
}

func safeAnchor(id string) string {
	var b strings.Builder
	b.WriteString("sr-a-")
	for _, r := range id {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(&b, ".%x.", r)
		}
	}
	return b.String()
}

func (c *cleaner) link(n *html.Node, raw string) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return
	}
	if (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
		setAttr(n, "href", u.String())
		setAttr(n, "rel", "noopener noreferrer")
		setAttr(n, "target", "_blank")
		return
	}
	href, fragment := resolveHref(c.chapter, raw)
	if href == "" {
		return
	}
	setAttr(n, "data-sr-href", href)
	if fragment != "" {
		setAttr(n, "data-sr-fragment", fragment)
	}
	if href == c.chapter && fragment != "" {
		setAttr(n, "href", "#"+safeAnchor(fragment))
	} else {
		setAttr(n, "href", "#")
	}
}

func ImageHref(chapter, raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Path == "" {
		return ""
	}
	href, _ := resolveHref(chapter, raw)
	return href
}

func resolveHref(chapter, raw string) (string, string) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" || raw == "" ||
		strings.ContainsAny(u.Path, "\\\x00") {
		return "", ""
	}
	if u.Path == "" {
		return chapter, u.Fragment
	}
	p := u.Path
	if !strings.HasPrefix(p, "/") {
		base, err := url.PathUnescape(chapter)
		if err != nil {
			return "", ""
		}
		p = path.Join(path.Dir(base), p)
	}
	return (&url.URL{Path: path.Clean(p)}).EscapedPath(), u.Fragment
}

func (c *cleaner) appendImage(parent, source *html.Node) bool {
	if c.image == nil {
		return false
	}
	href := ImageHref(c.chapter, imageReference(source))
	if href == "" {
		return false
	}
	data, err := c.image(href)
	mime := ImageMIME(data)
	if err != nil || mime == "" {
		return false
	}
	n := element(atom.Img)
	if len(data) <= c.remaining {
		setAttr(n, "src", dataURI(data, mime))
		c.remaining -= len(data)
	} else {
		setAttr(n, "data-sr-asset", href)
		setAttr(n, "class", "sr-deferred-img")
	}
	alt := attr(source, "alt")
	if alt == "" {
		alt = attr(source, "aria-label")
	}
	setAttr(n, "alt", alt)
	c.anchor(n, source)
	parent.AppendChild(n)
	return true
}

func imageReference(n *html.Node) string {
	if n.DataAtom == atom.Img {
		return attr(n, "src")
	}
	if href := attr(n, "href"); href != "" {
		return href
	}
	for _, a := range n.Attr {
		if (a.Namespace == "xlink" && a.Key == "href") || a.Key == "xlink:href" {
			return a.Val
		}
	}
	return ""
}

func bodyOf(n *html.Node) *html.Node {
	for child := range n.Descendants() {
		if child.DataAtom == atom.Body {
			return child
		}
	}
	return n
}

func element(a atom.Atom) *html.Node {
	return &html.Node{Type: html.ElementNode, DataAtom: a, Data: a.String()}
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			return a.Val
		}
	}
	return ""
}

func setAttr(n *html.Node, key, value string) {
	n.Attr = append(n.Attr, html.Attribute{Key: key, Val: value})
}

func blockTag(a atom.Atom) bool {
	switch a {
	case atom.P, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Blockquote, atom.Pre, atom.Li, atom.Dt, atom.Dd, atom.Figcaption, atom.Tr:
		return true
	}
	return false
}

func leafBlock(n *html.Node) bool {
	for child := range n.Descendants() {
		if child.Type == html.ElementNode && blockTag(child.DataAtom) {
			return false
		}
	}
	return true
}

func plainText(n *html.Node) string {
	var b strings.Builder
	for child := range n.Descendants() {
		if child.Type == html.TextNode {
			b.WriteString(child.Data)
		} else if child.DataAtom == atom.Td || child.DataAtom == atom.Th || child.DataAtom == atom.Br {
			b.WriteByte(' ')
		}
	}
	if n.DataAtom == atom.Pre {
		return strings.TrimSpace(b.String())
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// Tight nested lists can place readable text directly beside the child list.
func wrapListText(root *html.Node) map[*html.Node]bool {
	blocks := map[*html.Node]bool{}
	for n := range root.Descendants() {
		if n.DataAtom != atom.Li || leafBlock(n) {
			continue
		}
		for first := n.FirstChild; first != nil; {
			if listTextBoundary(first) {
				first = first.NextSibling
				continue
			}
			end := first.NextSibling
			for end != nil && !listTextBoundary(end) {
				end = end.NextSibling
			}
			span := element(atom.Span)
			n.InsertBefore(span, first)
			for first != end {
				next := first.NextSibling
				n.RemoveChild(first)
				span.AppendChild(first)
				first = next
			}
			blocks[span] = true
		}
	}
	return blocks
}

func listTextBoundary(n *html.Node) bool {
	switch n.DataAtom {
	case atom.Ul, atom.Ol, atom.Dl, atom.Div, atom.Section, atom.Table, atom.Figure:
		return true
	}
	return blockTag(n.DataAtom) || !leafBlock(n)
}
