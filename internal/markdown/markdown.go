package markdown

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"agy-sideread/internal/epub"
	"agy-sideread/internal/store"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	goldhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"go.yaml.in/yaml/v3"
)

var (
	ErrPathDenied   = errors.New("path outside allowed roots")
	ErrInvalidInput = errors.New("invalid input")
)

const (
	ChapterHref      = "document.md"
	maxDocumentBytes = 8 << 20
)

type Document struct {
	Path           string
	Stamp          store.SourceStamp
	Chapter        epub.ChapterContent
	TOC            []epub.TOCNode
	Blocks         []epub.BlockText
	assets         map[string]string
	enforceRoots   bool
	canonicalRoots []string
}

func Open(filename string) (*Document, error) {
	return OpenWithRoots(filename, nil)
}

func CheckPathWithRoots(filename string, allowedRoots []string) (string, error) {
	expanded, err := expandHome(filename)
	if err != nil {
		return "", err
	}
	path, err := filepath.Abs(expanded)
	if err != nil {
		return "", err
	}
	path = filepath.Clean(path)
	if len(allowedRoots) > 0 {
		canonicalRoots := resolveCanonicalRoots(allowedRoots)
		if _, err := resolveWithinRoots(path, canonicalRoots); err != nil {
			return "", err
		}
	}
	return path, nil
}

// LinkDestinations parses links without rendering images or registering the manuscript.
func LinkDestinations(filename string, roots []string) ([]string, error) {
	path, err := CheckPathWithRoots(filename, roots)
	if err != nil {
		return nil, err
	}
	body, _, _, err := readMarkdown(path)
	if err != nil {
		return nil, err
	}
	doc := goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser().Parse(text.NewReader(body))
	var links []string
	err = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			switch link := n.(type) {
			case *ast.Image:
				return ast.WalkSkipChildren, nil
			case *ast.Link:
				links = append(links, string(link.Destination))
			case *ast.AutoLink:
				links = append(links, string(link.URL(body)))
			}
		}
		return ast.WalkContinue, nil
	})
	return links, err
}

func readMarkdown(path string) ([]byte, string, store.SourceStamp, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown":
	default:
		return nil, "", store.SourceStamp{}, fmt.Errorf("%w: expected a .md or .markdown file", ErrInvalidInput)
	}
	stamp, err := store.Stamp(path)
	if err != nil {
		return nil, "", store.SourceStamp{}, err
	}
	if stamp.Size > maxDocumentBytes {
		return nil, "", store.SourceStamp{}, fmt.Errorf("%w: Markdown file exceeds reading limit", ErrInvalidInput)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, "", store.SourceStamp{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxDocumentBytes+1))
	if err != nil {
		return nil, "", store.SourceStamp{}, err
	}
	if len(data) > maxDocumentBytes {
		return nil, "", store.SourceStamp{}, fmt.Errorf("%w: Markdown file exceeds reading limit", ErrInvalidInput)
	}

	body, title := frontmatter(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}))
	return body, title, stamp, nil
}

func OpenWithRoots(filename string, allowedRoots []string) (*Document, error) {
	path, err := CheckPathWithRoots(filename, allowedRoots)
	if err != nil {
		return nil, err
	}
	enforceRoots := len(allowedRoots) > 0
	var canonicalRoots []string
	if enforceRoots {
		canonicalRoots = resolveCanonicalRoots(allowedRoots)
	}
	body, title, stamp, err := readMarkdown(path)
	if err != nil {
		return nil, err
	}
	var rendered bytes.Buffer
	md := goldmark.New(goldmark.WithExtensions(extension.GFM), goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		goldmark.WithRendererOptions(goldhtml.WithUnsafe()))
	if err := md.Convert(body, &rendered); err != nil {
		return nil, err
	}
	doc := &Document{
		Path:           path,
		Stamp:          stamp,
		assets:         make(map[string]string),
		enforceRoots:   enforceRoots,
		canonicalRoots: canonicalRoots,
	}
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
	if d.enforceRoots {
		canonical, err := resolveWithinRoots(path, d.canonicalRoots)
		if err != nil {
			return nil, err
		}
		path = canonical
	}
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
	if d.enforceRoots {
		canonical, err := resolveWithinRoots(f, d.canonicalRoots)
		if err != nil {
			return "", "", err
		}
		f = canonical
	}
	data, err := epub.ReadImageFile(f)
	if err != nil {
		return "", "", err
	}
	return epub.AssetData(data)
}

func expandHome(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, strings.TrimPrefix(p[1:], "/")), nil
	}
	return p, nil
}

func resolveCanonicalRoots(allowedRoots []string) []string {
	roots := make([]string, 0, len(allowedRoots))
	for _, raw := range allowedRoots {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		expanded, err := expandHome(trimmed)
		if err != nil {
			continue
		}
		abs, err := filepath.Abs(expanded)
		if err != nil {
			continue
		}
		realRoot, err := filepath.EvalSymlinks(abs)
		if err != nil {
			continue
		}
		roots = append(roots, filepath.Clean(realRoot))
	}
	return roots
}

func resolveWithinRoots(absPath string, canonicalRoots []string) (string, error) {
	realTarget, err := filepath.EvalSymlinks(absPath)
	if err == nil {
		realTarget = filepath.Clean(realTarget)
		if pathWithinRoots(realTarget, canonicalRoots) {
			return realTarget, nil
		}
		return "", fmt.Errorf("%w: %s", ErrPathDenied, absPath)
	}
	if errors.Is(err, os.ErrNotExist) {
		if candidate, ok := resolveExistingAncestor(absPath); !ok || !pathWithinRoots(candidate, canonicalRoots) {
			return "", fmt.Errorf("%w: %s", ErrPathDenied, absPath)
		}
	}
	return "", err
}

func resolveExistingAncestor(absPath string) (string, bool) {
	curr := filepath.Clean(absPath)
	var tail []string
	for {
		real, err := filepath.EvalSymlinks(curr)
		if err == nil {
			parts := make([]string, 0, len(tail)+1)
			parts = append(parts, real)
			for i := len(tail) - 1; i >= 0; i-- {
				parts = append(parts, tail[i])
			}
			return filepath.Clean(filepath.Join(parts...)), true
		}
		parent := filepath.Dir(curr)
		if parent == curr {
			return "", false
		}
		tail = append(tail, filepath.Base(curr))
		curr = parent
	}
}

func pathWithinRoots(target string, canonicalRoots []string) bool {
	for _, root := range canonicalRoots {
		rel, err := filepath.Rel(root, target)
		if err != nil {
			continue
		}
		if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
			return true
		}
	}
	return false
}
