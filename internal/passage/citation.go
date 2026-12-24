// Package passage binds search results to a PDF's local text and outline.
// A provider's chunk, query terms or metadata never supply quoted prose or
// attribution directly.
package passage

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"agy-sideread/internal/epub"
	"agy-sideread/internal/pdf"
)

type Citation struct {
	Author      string `json:"author,omitempty"`
	Article     string `json:"article,omitempty"`
	PrintedPage string `json:"printedPage,omitempty"`
	Page        int    `json:"page"` // one-based physical PDF page
}

type Match struct {
	Citation
	ChapterHref string   `json:"chapterHref"`
	BlockID     string   `json:"blockId"`
	Snippet     string   `json:"snippet"`
	Channels    []string `json:"channels"`
}

// Cite follows the path of enclosing bookmarks from the nearest section to
// its parents. Only a matching title and byline on the same opening page can
// establish the article. Never borrow a volume editor or a nearby byline.
func Cite(ctx context.Context, cache *pdf.Cache, path string, page int) Citation {
	info, err := cache.Info(ctx, path)
	if err != nil {
		return Citation{}
	}
	return cite(info, page, func(href string) []epub.PDFTextBlock {
		if ctx.Err() != nil {
			return nil
		}
		opening, _, err := cache.Chapter(ctx, path, "", href, nil)
		if err != nil || opening.PDFPage == nil {
			return nil
		}
		return opening.PDFPage.Blocks
	})
}

func cite(info pdf.BookInfo, page int, read func(string) []epub.PDFTextBlock) Citation {
	if page < 1 || page > len(info.Pages) {
		return Citation{}
	}
	c := Citation{Page: page}
	// PDFium falls back to the physical page when no page label exists.
	if label := info.Pages[page-1].PageLabel; label != strconv.Itoa(page) {
		c.PrintedPage = label
	}
	nodes := containing(info.TOC, page-1)
	for i := len(nodes) - 1; i >= 0; i-- {
		node := nodes[i]
		start, _ := pdf.ParsePageHref(node.Href)
		if node.Title == "" || node.Title == "Page "+strconv.Itoa(start+1) {
			continue
		}
		if author := byline(node.Title, read(node.Href)); author != "" {
			c.Article, c.Author = node.Title, author
			break
		}
	}
	return c
}

func containing(nodes []epub.TOCNode, index int) []epub.TOCNode {
	var path []epub.TOCNode
	for len(nodes) > 0 {
		nearest, pos := -1, -1
		for i, n := range nodes {
			p, valid := pdf.ParsePageHref(n.Href)
			if !valid || p > index || p < nearest {
				continue
			}
			if p == nearest {
				pos = -1 // sibling bookmarks on the same page are ambiguous
				continue
			}
			nearest, pos = p, i
		}
		if pos < 0 {
			break
		}
		path = append(path, nodes[pos])
		nodes = nodes[pos].Children
	}
	return path
}

var (
	subtitle       = regexp.MustCompile(`^[\p{Latin}][^\p{Han}]{0,239}$`)
	translatedName = regexp.MustCompile(`^([\p{Han}]{1,12}(?:·[\p{Han}]{1,12})+)[（(][\p{Latin}\p{M}.·'’\-]{2,100}[）)]`)
	translator     = regexp.MustCompile(`^[\p{Han}·]{2,20}译$`)
	explicitAuthor = regexp.MustCompile(`^作者[：:]\s*([\p{L}\p{M}·\-.'’,、 ]{2,100})$`)
	englishAuthor  = regexp.MustCompile(`^[Bb]y\s+(\p{Lu}[\p{Latin}\p{M}.'’\-]{1,24}(?: +\p{Lu}[\p{Latin}\p{M}.'’\-]{1,24}){1,6})$`)
)

// Engines may split the authors into multiple blocks, or join the translator
// onto the last name. Stop at the first body block, even if a later paragraph
// contains a person with a bilingual name.
func byline(title string, blocks []epub.PDFTextBlock) string {
	// Wrapped titles can span several blocks. A running header may also
	// repeat the title immediately above the real heading.
	heading := compact(title)
	if heading == "" {
		return ""
	}
	for rest := heading; rest != ""; {
		if len(blocks) == 0 {
			return ""
		}
		var ok bool
		rest, ok = strings.CutPrefix(rest, compact(blocks[0].Text))
		if !ok {
			return ""
		}
		blocks = blocks[1:]
	}
	if len(blocks) > 0 && compact(blocks[0].Text) == heading {
		blocks = blocks[1:]
	}
	var authors []string
	for i, b := range blocks {
		raw := strings.TrimSpace(b.Text)
		if len(authors) == 0 {
			if m := explicitAuthor.FindStringSubmatch(raw); m != nil {
				return m[1]
			}
			if m := englishAuthor.FindStringSubmatch(raw); m != nil {
				return m[1]
			}
			// A parallel title in a Latin script can precede the byline.
			if i == 0 && subtitle.MatchString(raw) {
				continue
			}
		}
		full := compact(raw)
		for s := full; s != ""; {
			m := translatedName.FindStringSubmatch(s)
			if m == nil {
				if s != full && !translator.MatchString(s) {
					return ""
				}
				return strings.Join(authors, "、")
			}
			if len(authors) >= 16 {
				return ""
			}
			authors = append(authors, m[1])
			s = s[len(m[0]):]
		}
	}
	return strings.Join(authors, "、")
}
