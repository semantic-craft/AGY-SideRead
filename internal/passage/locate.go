package passage

import (
	"cmp"
	"strings"
	"unicode"
	"unicode/utf8"

	"agy-sideread/internal/epub"
)

func compact(text string) string {
	return strings.Join(strings.Fields(text), "")
}

// Locate accepts a candidate in the already version-checked edition. Recheck
// against the active reader engine, allowing only whitespace differences.
// Return a substring of the local block, never the provider text.
func Locate(chapter epub.ChapterContent, text string, terms []string) (blockID, snippet string) {
	source := compact(text)
	if chapter.PDFPage == nil || source == "" {
		return "", ""
	}
	var keywords []string
	lower := strings.ToLower(source)
	for _, term := range terms {
		if t := strings.ToLower(compact(term)); t != "" && strings.Contains(lower, t) {
			keywords = append(keywords, t)
		}
	}

	var best, first, focus int
	var chosen string
	var duplicate bool
	for _, block := range chapter.PDFPage.Blocks {
		content := compact(block.Text)
		if block.BlockID == "" || content == "" {
			continue
		}
		quote := strings.TrimSpace(block.Text)
		if !strings.Contains(source, content) {
			// Some indexers split long local paragraphs into shorter chunks.
			at := strings.Index(content, source)
			if at < 0 {
				continue
			}
			if strings.LastIndex(content, source) != at {
				return "", ""
			}
			quote = excerpt(quote, utf8.RuneCountInString(content[:at]), utf8.RuneCountInString(source))
			content = source
		}
		// Reward different terms, then the earliest query concept. A frequent
		// generic word should not crowd out a specific one later in the page.
		hits, order, pos := 0, len(keywords), 0
		lower := strings.ToLower(content)
		for i, term := range keywords {
			if at := strings.Index(lower, term); at >= 0 {
				if hits == 0 {
					order, pos = i, utf8.RuneCountInString(lower[:at])
				}
				hits++
			}
		}
		if content == chosen {
			duplicate = true
			continue
		}
		if cmp.Or(cmp.Compare(hits, best), cmp.Compare(first, order), cmp.Compare(len(content), len(chosen))) <= 0 {
			continue
		}
		best, first, focus = hits, order, pos
		chosen, blockID, snippet, duplicate = content, block.BlockID, quote, false
	}
	if duplicate || (len(keywords) > 0 && best == 0) {
		return "", ""
	}
	const limit = 360
	if size := utf8.RuneCountInString(chosen); size > limit {
		start := min(size-limit, max(0, focus-limit/3))
		snippet = excerpt(snippet, start, limit)
	}
	return blockID, snippet
}

// Map a range of non-space runes back to the exact local substring.
func excerpt(raw string, start, count int) string {
	from, pos := 0, 0
	for i, r := range raw {
		if unicode.IsSpace(r) {
			continue
		}
		if pos == start {
			from = i
		}
		pos++
		if pos == start+count {
			return raw[from : i+utf8.RuneLen(r)]
		}
	}
	return ""
}

// ContainsAll guards attribution when saved excerpts outlive their edition.
func ContainsAll(chapter epub.ChapterContent, quotes []string) bool {
	if len(quotes) == 0 || chapter.PDFPage == nil {
		return false
	}
	var text strings.Builder
	for _, b := range chapter.PDFPage.Blocks {
		text.WriteString(compact(b.Text))
	}
	page := text.String()
	for _, quote := range quotes {
		q := compact(quote)
		pos := strings.Index(page, q)
		if q == "" || pos < 0 || strings.LastIndex(page, q) != pos {
			return false
		}
	}
	return true
}
