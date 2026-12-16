package epub

import (
	"archive/zip"
	"bytes"
	"container/list"
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"agy-sideread/internal/store"

	"github.com/readium/go-toolkit/pkg/archive"
	"github.com/readium/go-toolkit/pkg/asset"
	"github.com/readium/go-toolkit/pkg/fetcher"
	"github.com/readium/go-toolkit/pkg/manifest"
	"github.com/readium/go-toolkit/pkg/mediatype"
	"github.com/readium/go-toolkit/pkg/parser/epub"
	"github.com/readium/go-toolkit/pkg/pub"
	readiumurl "github.com/readium/go-toolkit/pkg/util/url"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const maxChapterBytes = 8 << 20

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
	book   *pub.Publication
	info   BookInfo
	links  []manifest.Link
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
		return nil, fmt.Errorf("open EPUB: %w", err)
	}
	f := fetcher.NewArchiveFetcher(archive.NewGoZIPArchive(&z.Reader, z.Close, false))
	uri, err := readiumurl.FromFilepath(filename)
	if err != nil {
		f.Close()
		return nil, err
	}
	builder, err := epub.NewParser(nil).Parse(ctx, asset.FileWithMediaType(uri, &mediatype.EPUB), f)
	if err != nil || builder == nil {
		f.Close()
		if err == nil {
			err = errors.New("unrecognized publication")
		}
		return nil, fmt.Errorf("parse EPUB: %w", err)
	}
	p := &publication{path: filename, stamp: stamp, book: builder.Build()}
	p.prepareNavigation()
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

func archiveHref(href string) (string, string) {
	u, err := url.Parse(href)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" ||
		strings.ContainsAny(u.Path, "\\\x00") || u.Path == "" {
		return "", ""
	}
	name := path.Clean(strings.TrimPrefix(u.Path, "/"))
	if name == "." || name == ".." || strings.HasPrefix(name, "../") {
		return "", ""
	}
	return (&url.URL{Path: name}).EscapedPath(), u.Fragment
}

func (p *publication) prepareNavigation() {
	p.titles = map[string]string{}
	id := 0
	var convert func(manifest.LinkList, int) []TOCNode
	convert = func(links manifest.LinkList, level int) []TOCNode {
		nodes := make([]TOCNode, 0, len(links))
		for _, link := range links {
			href, fragment := archiveHref(link.Href.String())
			title := strings.TrimSpace(link.Title)
			if title == "" {
				title = displayHref(href)
			}
			node := TOCNode{ID: "toc-" + strconv.Itoa(id), Title: title, Href: href, Fragment: fragment, Level: level}
			id++
			if href != "" && p.titles[href] == "" {
				p.titles[href] = title
			}
			node.Children = convert(link.Children, level+1)
			nodes = append(nodes, node)
		}
		return nodes
	}
	p.info.TOC = convert(p.book.Manifest.TableOfContents, 1)
	for _, link := range p.book.Manifest.ReadingOrder {
		href, _ := archiveHref(link.Href.String())
		if href == "" {
			continue
		}
		title := strings.TrimSpace(link.Title)
		if title == "" {
			title = p.titles[href]
		}
		if title == "" {
			title = displayHref(href)
		}
		p.info.Spine = append(p.info.Spine, SpineItem{Href: href, Title: title})
		p.links = append(p.links, link)
	}
	if len(p.info.TOC) == 0 {
		for i, spec := range p.info.Spine {
			p.info.TOC = append(p.info.TOC, TOCNode{ID: "toc-" + strconv.Itoa(i), Title: spec.Title, Href: spec.Href, Level: 1})
		}
	}
}

func displayHref(href string) string {
	if href == "" {
		return ""
	}
	name, _ := url.PathUnescape(path.Base(href))
	return strings.TrimSuffix(name, path.Ext(name))
}

func (p *publication) read(ctx context.Context, link manifest.Link, limit int64) ([]byte, error) {
	res := p.book.Get(ctx, link)
	defer res.Close()
	data, err := fetcher.ReadResourceUpTo(ctx, res, limit)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (p *publication) readImage(ctx context.Context, raw string) ([]byte, error) {
	href, _ := archiveHref(raw)
	if href == "" {
		return nil, errors.New("invalid EPUB asset href")
	}
	h, err := manifest.NewHREFFromString(href, false)
	if err != nil {
		return nil, err
	}
	return p.read(ctx, manifest.Link{Href: h}, MaxImageBytes)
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
	if i < 0 || i >= len(p.links) {
		return ChapterContent{}, nil, fmt.Errorf("%w: chapter is outside the EPUB spine", ErrNotFound)
	}
	spec := p.info.Spine[i]
	data, err := p.read(ctx, p.links[i], maxChapterBytes)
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
	chapter := ChapterContent{DocID: docID, ChapterHref: spec.Href, SpineIndex: i, SpineCount: len(p.links),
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
	if i+1 < len(p.links) {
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
	if cover := p.book.LinkWithRel("cover"); cover != nil {
		if data, err := p.read(ctx, *cover, MaxImageBytes); err == nil {
			if uri := thumbnail(data); uri != "" {
				return uri, nil
			}
		}
	}
	data, err := p.read(ctx, p.links[0], maxChapterBytes)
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
