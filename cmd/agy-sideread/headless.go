package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"agy-sideread/internal/zotero"
)

type headlessRequest struct {
	V             int      `json:"v"`
	Action        string   `json:"action"`
	LibraryID     string   `json:"libraryId"`
	ItemKey       string   `json:"itemKey"`
	AttachmentKey string   `json:"attachmentKey"`
	Query         string   `json:"query"`
	Terms         []string `json:"terms"`
	Scope         string   `json:"scope"`
	Locator       locator  `json:"locator"`
	MaxChars      int      `json:"maxChars"`
	Limit         int      `json:"limit"`
}

type locator struct {
	Kind       string `json:"kind"`
	PageIndex  *int   `json:"pageIndex,omitempty"`
	SpineHref  string `json:"spineHref,omitempty"`
	BlockStart *int   `json:"blockStart,omitempty"`
	BlockLimit *int   `json:"blockLimit,omitempty"`
	StartLine  *int   `json:"startLine,omitempty"`
	EndLine    *int   `json:"endLine,omitempty"`
	CharOffset *int   `json:"charOffset,omitempty"`
}

type headlessError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

var (
	invalid         = &headlessError{"INVALID_ARGUMENT", "Invalid v1 request or locator.", false}
	notFound        = &headlessError{"NOT_FOUND", "Item or attachment not found.", false}
	unavailable     = &headlessError{"SOURCE_UNAVAILABLE", "Zotero or attachment content is unavailable.", false}
	needsOCR        = &headlessError{"NEEDS_OCR", "PDF contains no extractable text.", false}
	internalFailure = &headlessError{"INTERNAL", "Cannot query the library snapshot.", false}
)

func runHeadless(ctx context.Context, in io.Reader, out io.Writer) int {
	data, failure := headlessResponse(ctx, in)
	if failure != nil {
		data = nil
	}
	if err := writeJSON(out, map[string]any{"v": 1, "ok": failure == nil, "data": data, "error": failure}); err != nil {
		return exitInternal
	}
	return exitOK
}

func headlessResponse(ctx context.Context, in io.Reader) (any, *headlessError) {
	raw, err := io.ReadAll(io.LimitReader(in, maxCLIInputBytes+1))
	if err != nil || len(raw) > maxCLIInputBytes || !utf8.Valid(raw) {
		return nil, invalid
	}
	req := headlessRequest{MaxChars: 4000, Limit: 12, Scope: "attachment"}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || !req.prepare() {
		return nil, invalid
	}

	dir := os.Getenv("ZOTERO_DATA_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, unavailable
		}
		dir = filepath.Join(home, "Zotero")
	}
	h, err := zotero.OpenHeadless(ctx, dir)
	if err != nil {
		return nil, unavailable
	}
	defer h.Close()
	switch req.Action {
	case "resolve":
		items, err := h.Resolve(ctx, req.ItemKey, req.AttachmentKey, req.Query, req.Limit)
		if err != nil {
			return nil, internalFailure
		}
		return map[string]any{"items": items}, nil
	case "annotations":
		key := req.AttachmentKey
		if req.Scope == "item" {
			key = ""
		}
		records, err := h.Annotations(ctx, req.ItemKey, key, req.Limit)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, notFound
		}
		if err != nil {
			return nil, internalFailure
		}
		return map[string]any{"records": records}, nil
	}
	a, path, err := h.Document(ctx, req.ItemKey, req.AttachmentKey)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, notFound
	}
	if err != nil {
		return nil, unavailable
	}
	doc := documentHeader{a.AttachmentKey, a.ByteSHA256, a.Format}
	switch a.Format {
	case "pdf":
		return req.pdf(ctx, doc, path)
	case "epub":
		return req.epub(ctx, doc, path)
	default:
		return req.markdown(doc, path)
	}
}

func (r *headlessRequest) prepare() bool {
	if r.V != 1 || r.LibraryID != "personal" || r.Limit < 1 || r.MaxChars < 500 || r.MaxChars > 12000 {
		return false
	}
	r.ItemKey = strings.TrimSpace(r.ItemKey)
	r.AttachmentKey = strings.TrimSpace(r.AttachmentKey)
	r.Query = strings.TrimSpace(r.Query)
	if r.Action == "resolve" {
		return r.ItemKey != "" || r.Query != ""
	}
	if r.ItemKey == "" {
		return false
	}
	if r.Action == "annotations" {
		return r.Scope == "item" || (r.Scope == "attachment" && r.AttachmentKey != "")
	}
	if r.AttachmentKey == "" {
		return false
	}
	switch r.Action {
	case "toc":
		return true
	case "search":
		if r.Query != "" {
			r.Terms = append(r.Terms, r.Query)
		}
		for i, term := range r.Terms {
			term = strings.TrimSpace(term)
			if term == "" {
				return false
			}
			r.Terms[i] = zotero.Fold(term)
		}
		return len(r.Terms) > 0
	case "read":
		l := r.Locator
		if l.CharOffset != nil && *l.CharOffset < 0 {
			return false
		}
		switch l.Kind {
		case "line":
			return l.CharOffset == nil && l.PageIndex == nil && l.SpineHref == "" && l.BlockStart == nil && l.BlockLimit == nil &&
				l.StartLine != nil && *l.StartLine > 0 && (l.EndLine == nil || *l.EndLine >= *l.StartLine)
		case "page":
			return l.StartLine == nil && l.EndLine == nil && l.SpineHref == "" && l.BlockStart == nil && l.BlockLimit == nil &&
				l.PageIndex != nil && *l.PageIndex >= 0
		case "spine":
			return l.PageIndex == nil && l.StartLine == nil && l.EndLine == nil &&
				l.SpineHref != "" && (l.BlockStart == nil || *l.BlockStart >= 0) && (l.BlockLimit == nil || *l.BlockLimit > 0)
		}
	}
	return false
}

type documentHeader struct {
	AttachmentKey string `json:"attachmentKey"`
	ByteSHA256    string `json:"byteSha256"`
	Format        string `json:"format"`
}

type tocEntry struct {
	ID       string  `json:"id"`
	ParentID *string `json:"parentId"`
	Title    string  `json:"title"`
	Level    int     `json:"level"`
	Locator  locator `json:"locator"`
}

type tocResult struct {
	documentHeader
	TOC []tocEntry `json:"toc"`
}

type hit struct {
	Rank         int     `json:"rank"`
	Quote        string  `json:"quote"`
	SectionTitle string  `json:"sectionTitle"`
	Locator      locator `json:"locator"`
	PageIndex    *int    `json:"pageIndex"`
	PageLabel    *string `json:"pageLabel"`
	SpineHref    *string `json:"spineHref"`
	Block        *int    `json:"block"`
	StartLine    *int    `json:"startLine"`
	EndLine      *int    `json:"endLine"`
}

type searchResult struct {
	documentHeader
	NeedsOCR bool  `json:"needsOcr"`
	Hits     []hit `json:"hits"`
}

func (s *searchResult) add(r headlessRequest, text, title string, l locator, label *string) bool {
	folded := zotero.Fold(text)
	for _, term := range r.Terms {
		if !strings.Contains(folded, term) {
			continue
		}
		h := hit{Rank: len(s.Hits) + 1, Quote: text, SectionTitle: title, Locator: l,
			PageIndex: l.PageIndex, PageLabel: label, Block: l.BlockStart, StartLine: l.StartLine, EndLine: l.EndLine}
		if l.SpineHref != "" {
			h.SpineHref = &l.SpineHref
		}
		s.Hits = append(s.Hits, h)
		break
	}
	return len(s.Hits) >= r.Limit
}

type footnote struct {
	Marker   string `json:"marker"`
	Text     string `json:"text"`
	Resolved bool   `json:"resolved"`
}

type readResult struct {
	documentHeader
	NeedsOCR       bool       `json:"needsOcr"`
	Text           string     `json:"text"`
	PageIndex      *int       `json:"pageIndex"`
	PageLabel      *string    `json:"pageLabel"`
	PageTextSHA256 *string    `json:"pageTextSha256"`
	SpineHref      *string    `json:"spineHref"`
	BlockStart     *int       `json:"blockStart"`
	BlockEnd       *int       `json:"blockEnd"`
	TotalPages     *int       `json:"totalPages"`
	TotalBlocks    *int       `json:"totalBlocks"`
	StartLine      *int       `json:"startLine"`
	EndLine        *int       `json:"endLine"`
	TotalLines     *int       `json:"totalLines"`
	Footnotes      []footnote `json:"footnotes"`
	Truncated      bool       `json:"truncated"`
	NextLocator    *locator   `json:"nextLocator"`
}

// Prefer complete lines or blocks. Only split an individual unit when it
// cannot fit even on its own. Return the number of units consumed.
func (s *readResult) window(parts []string, budget int) int {
	var b strings.Builder
	defer func() { s.Text = b.String() }()
	for i, part := range parts {
		n := utf8.RuneCountInString(part)
		if i > 0 {
			budget--
		}
		if n > budget {
			s.Truncated = true
			if i > 0 {
				return i
			}
			b.WriteString(string([]rune(part)[:budget]))
			return 1
		}
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(part)
		budget -= n
	}
	return len(parts)
}
