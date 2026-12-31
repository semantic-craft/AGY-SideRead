package epub

import (
	"context"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

type NoteReference struct {
	Block                  int
	Marker, Href, Fragment string
}

type TextChapter struct {
	Blocks  []BlockText
	Anchors map[string]int
	Notes   []NoteReference
}

// TextChapter preserves the reader's block numbering without loading images.
func (c *Cache) TextChapter(ctx context.Context, filename, href string) (TextChapter, error) {
	ch, blocks, err := c.chapter(ctx, filename, "", href, nil, false)
	if err != nil {
		return TextChapter{}, err
	}
	root, err := html.Parse(strings.NewReader(ch.HTML))
	if err != nil {
		return TextChapter{}, err
	}
	result := TextChapter{Blocks: blocks, Anchors: map[string]int{}}
	next := 0
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if attr(n, "data-block-id") != "" {
			next++
		}
		id := attr(n, "data-anchor")
		note := attr(n, "data-sr-noteref") != ""
		if id == "" && !note {
			continue
		}
		// A section anchor precedes its first block, but an inline anchor
		// belongs to the block that contains it.
		block := min(next, max(0, len(blocks)-1))
		for parent := n; parent != nil; parent = parent.Parent {
			if value, ok := strings.CutPrefix(attr(parent, "data-block-id"), "b"); ok {
				block, _ = strconv.Atoi(value)
				break
			}
		}
		if id != "" {
			result.Anchors[id] = block
		}
		if note {
			result.Notes = append(result.Notes, NoteReference{block, plainText(n), attr(n, "data-sr-href"), attr(n, "data-sr-fragment")})
		}
	}
	return result, nil
}

// NoteTargets may include a non-linear endnotes file. Only read archive
// members referenced by the cleaned chapter, never external links.
func (c *Cache) NoteTargets(ctx context.Context, filename, href string) map[string]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	name, _ := archiveHref(href)
	if name == "" {
		return nil
	}
	p, err := c.get(ctx, filename)
	if err != nil {
		return nil
	}
	data, err := p.read(ctx, name, maxChapterBytes)
	if err != nil {
		return nil
	}
	clean, err := CleanHTML(data, name, nil)
	if err != nil {
		return nil
	}
	root, err := html.Parse(strings.NewReader(clean.HTML))
	if err != nil {
		return nil
	}
	targets := map[string]string{}
	for n := range root.Descendants() {
		if id := attr(n, "data-anchor"); id != "" {
			targets[id] = plainText(n)
		}
	}
	return targets
}
