package epub

import (
	"archive/zip"
	"bytes"
	"container/list"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"agy-sideread/internal/store"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const maxChapterBytes = 8 << 20
const maxDocumentBytes = 32 << 20

var ErrNotFound = errors.New("not found")

type SpineItem struct {
	Href, Title string
}

type BookInfo struct {
	Spine []SpineItem
	TOC   []TOCNode
}

type publication struct {
	path   string
	stamp  store.SourceStamp
	book   *zip.ReadCloser
	files  map[string]*zip.File
	cover  string
	info   BookInfo
	titles map[string]string
}

type Cache struct {
	mu       sync.Mutex
	capacity int
	entries  list.List
}

func NewCache(capacity int) *Cache { return &Cache{capacity: max(1, capacity)} }

func (c *Cache) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for c.entries.Len() > 0 {
		c.evict(c.entries.Back())
	}
}

func (c *Cache) evict(entry *list.Element) {
	c.entries.Remove(entry).(*publication).book.Close()
}

// Callers hold the cache lock until they finish reading archive entries.
func (c *Cache) get(ctx context.Context, filename string) (*publication, error) {
	filename, err := filepath.Abs(filename)
	if err != nil {
		return nil, err
	}
	stamp, err := store.Stamp(filename)
	if err != nil {
		return nil, err
	}
	for entry := c.entries.Front(); entry != nil; entry = entry.Next() {
		p := entry.Value.(*publication)
		if p.path != filename {
			continue
		}
		if p.stamp == stamp {
			c.entries.MoveToFront(entry)
			return p, nil
		}
		c.evict(entry)
		break
	}
	z, err := zip.OpenReader(filename)
	if err != nil {
		if z != nil {
			z.Close()
		}
		return nil, fmt.Errorf("open EPUB: %w", err)
	}
	p := &publication{path: filename, stamp: stamp, book: z}
	if err := p.parse(ctx); err != nil {
		z.Close()
		return nil, fmt.Errorf("parse EPUB: %w", err)
	}
	if len(p.info.Spine) == 0 {
		p.book.Close()
		return nil, errors.New("EPUB has no readable spine")
	}
	c.entries.PushFront(p)
	if c.entries.Len() > c.capacity {
		c.evict(c.entries.Back())
	}
	return p, nil
}

func (c *Cache) Info(ctx context.Context, filename string) (BookInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, err := c.get(ctx, filename)
	if err != nil {
		return BookInfo{}, err
	}
	return p.info, nil
}

// Chapter and asset requests may use a single archive-root slash.
func archiveHref(raw string) (string, string) {
	return resolveArchiveHref("", strings.TrimPrefix(raw, "/"))
}

func resolveArchiveHref(base, raw string) (string, string) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" ||
		strings.ContainsAny(u.Path, "\\\x00") || strings.HasPrefix(u.Path, "/") {
		return "", ""
	}
	if u.Path == "" {
		if u.Fragment != "" {
			return base, u.Fragment
		}
		return "", ""
	}
	// Resolve decoded paths before checking for escapes, including encoded "..".
	parent, _ := url.PathUnescape(base)
	name := path.Join(path.Dir(parent), u.Path)
	if name == "." || name == ".." || strings.HasPrefix(name, "../") {
		return "", ""
	}
	return (&url.URL{Path: name}).EscapedPath(), u.Fragment
}

type packageDocument struct {
	XMLName    xml.Name `xml:"package"`
	Title      string   `xml:"metadata>title"`
	Creators   []string `xml:"metadata>creator"`
	Language   string   `xml:"metadata>language"`
	Identifier string   `xml:"metadata>identifier"`
	Meta       []struct {
		Name    string `xml:"name,attr"`
		Content string `xml:"content,attr"`
	} `xml:"metadata>meta"`
	Items []struct {
		ID         string `xml:"id,attr"`
		Href       string `xml:"href,attr"`
		MediaType  string `xml:"media-type,attr"`
		Properties string `xml:"properties,attr"`
	} `xml:"manifest>item"`
	Spine struct {
		TOC  string `xml:"toc,attr"`
		Refs []struct {
			ID     string `xml:"idref,attr"`
			Linear string `xml:"linear,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}

func (p *publication) parse(ctx context.Context) error {
	var container struct {
		XMLName xml.Name `xml:"container"`
		Roots   []struct {
			Path string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if err := p.readXML(ctx, "META-INF/container.xml", &container); err != nil {
		return err
	}
	if len(container.Roots) == 0 {
		return errors.New("missing EPUB rootfile")
	}
	opf, _ := resolveArchiveHref("", container.Roots[0].Path)
	if opf == "" {
		return errors.New("invalid EPUB rootfile path")
	}
	var doc packageDocument
	if err := p.readXML(ctx, opf, &doc); err != nil {
		return err
	}
	items := make(map[string]string, len(doc.Items))
	var nav, ncx string
	for _, item := range doc.Items {
		href, _ := resolveArchiveHref(opf, item.Href)
		if href == "" || item.ID == "" {
			continue
		}
		items[item.ID] = href
		if hasToken(item.Properties, "nav") {
			nav = href
		}
		if item.MediaType == "application/x-dtbncx+xml" {
			ncx = href
		}
		if hasToken(item.Properties, "cover-image") {
			p.cover = href
		}
	}
	for _, meta := range doc.Meta {
		if meta.Name == "cover" && p.cover == "" {
			p.cover = items[meta.Content]
		}
	}
	if href := items[doc.Spine.TOC]; href != "" {
		ncx = href
	}
	p.prepareNavigation(ctx, nav, ncx)
	for _, ref := range doc.Spine.Refs {
		href := items[ref.ID]
		if href == "" || ref.Linear == "no" {
			continue
		}
		title := p.titles[href]
		if title == "" {
			title = displayHref(href)
		}
		p.info.Spine = append(p.info.Spine, SpineItem{Href: href, Title: title})
	}
	if len(p.info.TOC) == 0 {
		for i, spec := range p.info.Spine {
			p.info.TOC = append(p.info.TOC, TOCNode{ID: "toc-" + strconv.Itoa(i), Title: spec.Title, Href: spec.Href, Level: 1})
		}
	}
	return ctx.Err()
}

type navPoint struct {
	Title   string `xml:"navLabel>text"`
	Content struct {
		Src string `xml:"src,attr"`
	} `xml:"content"`
	Children []navPoint `xml:"navPoint"`
}

func parseNav(data []byte) []navPoint {
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	for n := range doc.Descendants() {
		if n.DataAtom == atom.Nav && hasToken(attr(n, "epub:type"), "toc") {
			return navList(n)
		}
	}
	return nil
}

func navList(parent *html.Node) []navPoint {
	var points []navPoint
	for list := range parent.ChildNodes() {
		if list.DataAtom != atom.Ol {
			continue
		}
		for li := range list.ChildNodes() {
			if li.DataAtom != atom.Li {
				continue
			}
			var point navPoint
			for label := range li.ChildNodes() {
				if label.DataAtom == atom.A || label.DataAtom == atom.Span {
					point.Title = plainText(label)
					point.Content.Src = attr(label, "href")
					break
				}
			}
			point.Children = navList(li)
			points = append(points, point)
		}
	}
	return points
}

func (p *publication) prepareNavigation(ctx context.Context, nav, ncx string) {
	var convert func(string, []navPoint, int) []TOCNode
	convert = func(base string, points []navPoint, level int) []TOCNode {
		nodes := make([]TOCNode, 0, len(points))
		for _, point := range points {
			href, fragment := resolveArchiveHref(base, point.Content.Src)
			title := strings.Join(strings.Fields(point.Title), " ")
			children := convert(base, point.Children, level+1)
			if len(children) == 0 && (href == "" || title == "") {
				continue
			}
			if title == "" {
				title = displayHref(href)
			}
			nodes = append(nodes, TOCNode{Title: title, Href: href, Fragment: fragment, Level: level, Children: children})
		}
		return nodes
	}
	if nav != "" {
		if data, err := p.read(ctx, nav, maxDocumentBytes); err == nil {
			p.info.TOC = convert(nav, parseNav(data), 1)
		}
	}
	var toc struct {
		Points []navPoint `xml:"navMap>navPoint"`
	}
	if len(p.info.TOC) == 0 && ncx != "" && p.readXML(ctx, ncx, &toc) == nil {
		p.info.TOC = convert(ncx, toc.Points, 1)
	}

	// Assign IDs and pick the first title for each href in reading order.
	p.titles = map[string]string{}
	id := 0
	var index func([]TOCNode)
	index = func(nodes []TOCNode) {
		for i := range nodes {
			n := &nodes[i]
			n.ID = "toc-" + strconv.Itoa(id)
			id++
			if n.Href != "" && p.titles[n.Href] == "" {
				p.titles[n.Href] = n.Title
			}
			index(n.Children)
		}
	}
	index(p.info.TOC)
}

func displayHref(href string) string {
	if href == "" {
		return ""
	}
	name, _ := url.PathUnescape(path.Base(href))
	return strings.TrimSuffix(name, path.Ext(name))
}

func (p *publication) member(name string) *zip.File {
	if os.Getenv("SIDEREAD_NO_EPUB_ZIP_INDEX") == "1" {
		for _, f := range p.book.File {
			if f.Name == name {
				return f
			}
		}
		return nil
	}
	if p.files == nil {
		p.files = make(map[string]*zip.File, len(p.book.File))
		for _, f := range p.book.File {
			if p.files[f.Name] == nil {
				p.files[f.Name] = f
			}
		}
	}
	return p.files[name]
}

func (p *publication) read(ctx context.Context, href string, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name, err := url.PathUnescape(href)
	if err != nil {
		return nil, err
	}
	f := p.member(name)
	if f == nil {
		return nil, fmt.Errorf("missing EPUB entry %q", name)
	}
	if f.UncompressedSize64 > uint64(limit) {
		return nil, fmt.Errorf("EPUB entry %q exceeds reading limit", name)
	}
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("EPUB entry %q exceeds reading limit", name)
	}
	return data, nil
}

func (p *publication) readXML(ctx context.Context, href string, dest any) error {
	data, err := p.read(ctx, href, maxDocumentBytes)
	if err != nil {
		return err
	}
	if err := xml.Unmarshal(data, dest); err != nil {
		return fmt.Errorf("%s: %w", href, err)
	}
	return nil
}

func (p *publication) readImage(ctx context.Context, raw string) ([]byte, error) {
	href, _ := archiveHref(raw)
	if href == "" {
		return nil, errors.New("invalid EPUB asset href")
	}
	return p.read(ctx, href, MaxImageBytes)
}

func (c *Cache) Chapter(ctx context.Context, filename, docID, href string, index *int) (ChapterContent, []BlockText, error) {
	return c.chapter(ctx, filename, docID, href, index, true)
}

func (c *Cache) IndexChapter(ctx context.Context, filename, href string) (store.IndexedChapter, error) {
	ch, blocks, err := c.chapter(ctx, filename, "", href, nil, false)
	return store.IndexedChapter{Href: ch.ChapterHref, Title: ch.Title, Blocks: blocks}, err
}

func (c *Cache) chapter(ctx context.Context, filename, docID, href string, index *int, images bool) (ChapterContent, []BlockText, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, err := c.get(ctx, filename)
	if err != nil {
		return ChapterContent{}, nil, err
	}
	i := 0
	if index != nil {
		i = *index
	}
	if href != "" {
		want, _ := archiveHref(href)
		i = -1
		for position, item := range p.info.Spine {
			if item.Href == want {
				i = position
				break
			}
		}
	}
	if i < 0 || i >= len(p.info.Spine) {
		return ChapterContent{}, nil, fmt.Errorf("%w: chapter is outside the EPUB spine", ErrNotFound)
	}
	spec := p.info.Spine[i]
	data, err := p.read(ctx, spec.Href, maxChapterBytes)
	if err != nil {
		return ChapterContent{}, nil, fmt.Errorf("read chapter %s: %w", spec.Href, err)
	}
	var readImage func(string) ([]byte, error)
	if images {
		readImage = func(href string) ([]byte, error) { return p.readImage(ctx, href) }
	}
	clean, err := CleanHTML(data, spec.Href, readImage)
	if err != nil {
		return ChapterContent{}, nil, err
	}
	chapter := ChapterContent{DocID: docID, ChapterHref: spec.Href, SpineIndex: i, SpineCount: len(p.info.Spine),
		Title: spec.Title, HTML: clean.HTML, Highlights: []store.Highlight{}}
	if p.titles[spec.Href] == "" {
		if len(clean.Headings) > 0 && clean.Headings[0].Title != "" {
			chapter.Title = clean.Headings[0].Title
		} else if clean.Title != "" {
			chapter.Title = clean.Title
		}
	}
	if i > 0 {
		chapter.PrevHref = p.info.Spine[i-1].Href
	}
	if i+1 < len(p.info.Spine) {
		chapter.NextHref = p.info.Spine[i+1].Href
	}
	return chapter, clean.Blocks, nil
}

func (c *Cache) Asset(ctx context.Context, filename, href string) (string, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, err := c.get(ctx, filename)
	if err != nil {
		return "", "", err
	}
	data, err := p.readImage(ctx, href)
	if err != nil {
		return "", "", err
	}
	return AssetData(data)
}

func (c *Cache) Cover(ctx context.Context, filename string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, err := c.get(ctx, filename)
	if err != nil {
		return "", err
	}
	thumbnail := func(data []byte) string {
		switch ImageMIME(data) {
		case "image/jpeg", "image/png":
			if thumb, err := resizeJPEG(data, 160, coverBudget); err == nil {
				return dataURI(thumb, "image/jpeg")
			}
		}
		return ""
	}
	if p.cover != "" {
		if data, err := p.read(ctx, p.cover, MaxImageBytes); err == nil {
			if uri := thumbnail(data); uri != "" {
				return uri, nil
			}
		}
	}
	data, err := p.read(ctx, p.info.Spine[0].Href, maxChapterBytes)
	if err != nil {
		return "", err
	}
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	for n := range bodyOf(doc).Descendants() {
		if n.DataAtom != atom.Img && !(n.Namespace == "svg" && n.Data == "image") {
			continue
		}
		href := ImageHref(p.info.Spine[0].Href, imageReference(n))
		if href == "" {
			continue
		}
		if image, err := p.readImage(ctx, href); err == nil {
			if uri := thumbnail(image); uri != "" {
				return uri, nil
			}
		}
	}
	return "", nil
}
