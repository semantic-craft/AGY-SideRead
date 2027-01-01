package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"unicode/utf8"

	"agy-sideread/internal/epub"
	"agy-sideread/internal/markdown"
	"agy-sideread/internal/pdf"

	"golang.org/x/text/unicode/norm"
)

func (r headlessRequest) markdown(doc documentHeader, path string) (any, *headlessError) {
	if r.Action == "read" && r.Locator.Kind != "line" {
		return nil, invalid
	}
	lines, headings, err := markdown.SourceLines(path)
	if err != nil {
		return nil, unavailable
	}
	switch r.Action {
	case "toc":
		toc := tocResult{doc, []tocEntry{}}
		var stack []tocEntry
		for i := range lines {
			h, ok := headings[i]
			if !ok {
				continue
			}
			for len(stack) > 0 && stack[len(stack)-1].Level >= h.Level {
				stack = stack[:len(stack)-1]
			}
			entry := tocEntry{ID: "line-" + strconv.Itoa(i+1), Title: h.Title, Level: h.Level, Locator: locator{Kind: "line", StartLine: new(i + 1)}}
			if len(stack) > 0 {
				entry.ParentID = new(stack[len(stack)-1].ID)
			}
			stack = append(stack, entry)
			toc.TOC = append(toc.TOC, entry)
		}
		return toc, nil
	case "search":
		result := searchResult{doc, false, []hit{}}
		title := ""
		for i, line := range lines {
			if h, ok := headings[i]; ok {
				title = h.Title
			}
			if result.add(r, line, title, locator{Kind: "line", StartLine: new(i + 1), EndLine: new(i + 1)}, nil) {
				break
			}
		}
		return result, nil
	}
	start := *r.Locator.StartLine - 1
	if start >= len(lines) {
		return nil, invalid
	}
	end := start + 120
	if r.Locator.EndLine != nil {
		end = *r.Locator.EndLine
	}
	end = min(end, len(lines))
	result := readResult{documentHeader: doc, Footnotes: []footnote{}, StartLine: new(start + 1), TotalLines: new(len(lines))}
	last := start + result.window(lines[start:end], r.MaxChars)
	result.EndLine = &last
	if last < len(lines) {
		if last == end {
			end = min(len(lines), last+end-start)
		}
		result.NextLocator = &locator{Kind: "line", StartLine: new(last + 1), EndLine: &end}
	}
	return result, nil
}

func flattenTOC(doc documentHeader, nodes []epub.TOCNode, locate func(epub.TOCNode) locator) tocResult {
	toc := tocResult{doc, []tocEntry{}}
	var walk func([]epub.TOCNode, *string, int)
	walk = func(nodes []epub.TOCNode, parent *string, level int) {
		for _, n := range nodes {
			target := locate(n)
			if target.Kind == "spine" && target.SpineHref == "" {
				walk(n.Children, parent, level)
				continue
			}
			toc.TOC = append(toc.TOC, tocEntry{n.ID, parent, n.Title, level, target})
			walk(n.Children, &n.ID, level+1)
		}
	}
	walk(nodes, nil, 1)
	return toc
}

// Only the first page or block can be split. If a later block doesn't fit,
// window stops at a block boundary and the next read starts at offset zero.
func (r headlessRequest) readWindow(result *readResult, parts []string) (int, *int, *headlessError) {
	offset := 0
	if r.Locator.CharOffset != nil {
		offset = *r.Locator.CharOffset
	}
	if offset > 0 {
		if len(parts) == 0 {
			return 0, nil, invalid
		}
		runes := []rune(parts[0])
		if offset >= len(runes) {
			return 0, nil, invalid
		}
		parts[0] = string(runes[offset:])
	}
	consumed := result.window(parts, r.MaxChars)
	if result.Truncated && consumed == 1 && len(result.Text) < len(parts[0]) {
		return consumed, new(offset + utf8.RuneCountInString(result.Text)), nil
	}
	return consumed, nil, nil
}

func (r headlessRequest) pdf(ctx context.Context, doc documentHeader, path string) (any, *headlessError) {
	if r.Action == "read" && r.Locator.Kind != "page" {
		return nil, invalid
	}
	cache := pdf.NewCache(1)
	defer cache.Close()
	info, err := cache.Info(ctx, path)
	if err != nil {
		return nil, unavailable
	}
	if r.Action == "toc" {
		return flattenTOC(doc, info.TOC, func(n epub.TOCNode) locator {
			i, _ := pdf.ParsePageHref(n.Href)
			return locator{Kind: "page", PageIndex: &i}
		}), nil
	}
	start, end := 0, info.PageCount
	if r.Action == "read" {
		start = *r.Locator.PageIndex
		if start >= end {
			return nil, invalid
		}
		end = start + 1
	}
	search := searchResult{doc, true, []hit{}}
	for i := start; i < end; i++ {
		text, label, err := cache.PhysicalText(ctx, path, i)
		if err != nil {
			return nil, unavailable
		}
		text = norm.NFC.String(strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")))
		if r.Action == "read" {
			hash := sha256.Sum256([]byte(text))
			result := readResult{documentHeader: doc, Footnotes: []footnote{}, PageIndex: &i, PageLabel: label,
				PageTextSHA256: new(hex.EncodeToString(hash[:])), TotalPages: &info.PageCount, NeedsOCR: text == ""}
			// A blank cover or separator alone is not evidence of a scan.
			if result.NeedsOCR {
				for _, sample := range []int{0, info.PageCount / 2, info.PageCount - 1} {
					if sample == i {
						continue
					}
					other, _, err := cache.PhysicalText(ctx, path, sample)
					if err != nil {
						return nil, unavailable
					}
					if strings.TrimSpace(other) != "" {
						result.NeedsOCR = false
						break
					}
				}
			}
			_, nextOffset, failure := r.readWindow(&result, []string{text})
			if failure != nil {
				return nil, failure
			}
			if nextOffset != nil {
				result.NextLocator = &locator{Kind: "page", PageIndex: &i, CharOffset: nextOffset}
			} else if i+1 < info.PageCount {
				result.NextLocator = &locator{Kind: "page", PageIndex: new(i + 1)}
			}
			return result, nil
		}
		if text != "" {
			search.NeedsOCR = false
			if search.add(r, text, info.Pages[i].Title, locator{Kind: "page", PageIndex: &i}, label) {
				break
			}
		}
	}
	if search.NeedsOCR {
		return nil, needsOCR
	}
	return search, nil
}

func (r headlessRequest) epub(ctx context.Context, doc documentHeader, path string) (any, *headlessError) {
	if r.Action == "read" && r.Locator.Kind != "spine" {
		return nil, invalid
	}
	cache := epub.NewCache(1)
	defer cache.Close()
	info, err := cache.Info(ctx, path)
	if err != nil {
		return nil, unavailable
	}
	switch r.Action {
	case "toc":
		anchors := map[string]map[string]int{}
		return flattenTOC(doc, info.TOC, func(n epub.TOCNode) locator {
			for n.Href == "" && len(n.Children) > 0 {
				n = n.Children[0]
			}
			if _, ok := anchors[n.Href]; !ok && n.Fragment != "" {
				ch, _ := cache.TextChapter(ctx, path, n.Href)
				anchors[n.Href] = ch.Anchors
			}
			return locator{Kind: "spine", SpineHref: n.Href, BlockStart: new(anchors[n.Href][n.Fragment])}
		}), nil
	case "search":
		result := searchResult{doc, false, []hit{}}
		for _, s := range info.Spine {
			ch, err := cache.IndexChapter(ctx, path, s.Href)
			if err != nil {
				return nil, unavailable
			}
			for i, b := range ch.Blocks {
				if result.add(r, b.Text, ch.Title, locator{Kind: "spine", SpineHref: s.Href, BlockStart: &i}, nil) {
					return result, nil
				}
			}
		}
		return result, nil
	}
	l := r.Locator
	for i, s := range info.Spine {
		if s.Href != l.SpineHref {
			continue
		}
		ch, err := cache.TextChapter(ctx, path, s.Href)
		if err != nil {
			return nil, unavailable
		}
		start, limit := 0, 40
		if l.BlockStart != nil {
			start = *l.BlockStart
		}
		if l.BlockLimit != nil {
			limit = *l.BlockLimit
		}
		if start >= len(ch.Blocks) && start != 0 {
			return nil, invalid
		}
		parts := make([]string, min(limit, len(ch.Blocks)-start))
		for j := range parts {
			parts[j] = ch.Blocks[start+j].Text
		}
		result := readResult{documentHeader: doc, Footnotes: []footnote{}, SpineHref: &s.Href, BlockStart: &start, TotalBlocks: new(len(ch.Blocks))}
		consumed, nextOffset, failure := r.readWindow(&result, parts)
		if failure != nil {
			return nil, failure
		}
		next := start + consumed
		if next > start {
			result.BlockEnd = new(next - 1)
		}
		if nextOffset != nil {
			result.NextLocator = &locator{Kind: "spine", SpineHref: s.Href, BlockStart: &start, BlockLimit: &limit, CharOffset: nextOffset}
		} else if next < len(ch.Blocks) {
			result.NextLocator = &locator{Kind: "spine", SpineHref: s.Href, BlockStart: &next, BlockLimit: &limit}
		} else if i+1 < len(info.Spine) {
			result.NextLocator = &locator{Kind: "spine", SpineHref: info.Spine[i+1].Href, BlockStart: new(0), BlockLimit: &limit}
		}
		noteStart := start
		if l.CharOffset != nil && *l.CharOffset > 0 {
			noteStart = start + 1
		}
		targets := map[string]map[string]string{}
		for _, ref := range ch.Notes {
			if ref.Block < noteStart || ref.Block >= next {
				continue
			}
			if _, ok := targets[ref.Href]; !ok {
				targets[ref.Href] = cache.NoteTargets(ctx, path, ref.Href)
			}
			text := targets[ref.Href][ref.Fragment]
			result.Footnotes = append(result.Footnotes, footnote{ref.Marker, text, text != ""})
		}
		return result, nil
	}
	return nil, invalid
}
