package markdown

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"agy-sideread/internal/epub"
	"agy-sideread/internal/store"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	goldhtml "github.com/yuin/goldmark/renderer/html"
	"go.yaml.in/yaml/v3"
)

const (
	ChapterHref      = "document.md"
	maxDocumentBytes = 8 << 20
)

type Document struct {
	Path    string
	Stamp   store.SourceStamp
	Chapter epub.ChapterContent
	TOC     []epub.TOCNode
	Blocks  []epub.BlockText
	assets  map[string]string
}

func Open(filename string) (*Document, error) {
	if filename == "~" || strings.HasPrefix(filename, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		filename = filepath.Join(home, strings.TrimPrefix(filename[1:], "/"))
	}
	path, err := filepath.Abs(filename)
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown":
	default:
		return nil, errors.New("expected a .md or .markdown file")
	}
	stamp, err := store.Stamp(path)
	if err != nil {
		return nil, err
	}
	if stamp.Size > maxDocumentBytes {
		return nil, errors.New("Markdown file exceeds reading limit")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxDocumentBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxDocumentBytes {
		return nil, errors.New("Markdown file exceeds reading limit")
	}

	body, title := frontmatter(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}))
	var rendered bytes.Buffer
	md := goldmark.New(goldmark.WithExtensions(extension.GFM), goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		goldmark.WithRendererOptions(goldhtml.WithUnsafe()))
	if err := md.Convert(body, &rendered); err != nil {
		return nil, err
	}
	doc := &Document{Path: path, Stamp: stamp, assets: make(map[string]string)}
	clean, err := epub.CleanHTML(rendered.Bytes(), ChapterHref, doc.readImage)
	if err != nil {
		return nil, err
	}
	for _, heading := range clean.Headings {
		if heading.Level == 1 && heading.Title != "" {
			title = heading.Title
			break
		}
	}
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	hash := sha256.Sum256([]byte(path))
	doc.Chapter = epub.ChapterContent{DocID: "md:" + hex.EncodeToString(hash[:8]), ChapterHref: ChapterHref,
		SpineCount: 1, Title: title, HTML: clean.HTML, Highlights: []store.Highlight{}}
	doc.TOC = headingsTOC(clean.Headings, 0)
	doc.Blocks = clean.Blocks
	return doc, nil
}

func frontmatter(data []byte) ([]byte, string) {
	open, rest, found := bytes.Cut(data, []byte("\n"))
	if !found || !bytes.Equal(bytes.TrimSuffix(open, []byte("\r")), []byte("---")) {
		return data, ""
	}
	for offset := 0; offset < len(rest); {
		line, tail, _ := bytes.Cut(rest[offset:], []byte("\n"))
		trimmed := string(bytes.TrimSpace(line))
		if trimmed == "---" || trimmed == "..." {
			var meta map[string]any
			if err := yaml.Unmarshal(rest[:offset], &meta); err != nil {
				return data, ""
			}
			title, _ := meta["title"].(string)
			return tail, strings.TrimSpace(title)
		}
		offset += len(line) + 1
	}
	return data, ""
}

func headingsTOC(headings []epub.Heading, parentLevel int) []epub.TOCNode {
	var toc = []epub.TOCNode{}
	for i := 0; i < len(headings); {
		h := headings[i]
		if h.Level > 4 || h.Level <= parentLevel || h.Anchor == "" || h.Title == "" {
			i++
			continue
		}
		end := i + 1
		for end < len(headings) && headings[end].Level > h.Level {
			end++
		}
		toc = append(toc, epub.TOCNode{ID: "md-" + strconv.Itoa(h.Level) + "-" + h.Anchor, Title: h.Title,
			Href: ChapterHref, Fragment: h.Anchor, Level: h.Level, Children: headingsTOC(headings[i+1:end], h.Level)})
		i = end
	}
	return toc
}

func (d *Document) readImage(href string) ([]byte, error) {
	path, err := url.PathUnescape(href)
	relative := filepath.FromSlash(path)
	if err != nil || filepath.IsAbs(relative) || relative == "." {
		return nil, errors.New("invalid relative Markdown image path")
	}
	path = filepath.Join(filepath.Dir(d.Path), relative)
	data, err := epub.ReadImageFile(path)
	if err == nil && epub.ImageMIME(data) != "" {
		d.assets[href] = path
	}
	return data, err
}

func (d *Document) Asset(href string) (string, string, error) {
	f, ok := d.assets[href]
	if !ok {
		return "", "", errors.New("image is not referenced by this Markdown document")
	}
	data, err := epub.ReadImageFile(f)
	if err != nil {
		return "", "", err
	}
	return epub.AssetData(data)
}
