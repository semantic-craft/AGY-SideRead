package mcpapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"agy-sideread/internal/epub"
	"agy-sideread/internal/markdown"
	"agy-sideread/internal/pdf"
	"agy-sideread/internal/store"
	"agy-sideread/internal/zotero"
)

type ChapterInput struct {
	DocID       string `json:"docId"`
	ChapterHref string `json:"chapterHref,omitempty"`
	SpineIndex  *int   `json:"spineIndex,omitempty"`
}

type AssetInput struct {
	DocID     string `json:"docId"`
	AssetHref string `json:"assetHref"`
}

type AssetOutput struct {
	DataURI  string `json:"dataUri"`
	MIMEType string `json:"mimeType"`
}

type OKOutput struct {
	OK bool `json:"ok"`
}

type HighlightQuoteInput struct {
	Exact  string `json:"exact"`
	Prefix string `json:"prefix,omitempty"`
	Suffix string `json:"suffix,omitempty"`
}

type HighlightsInput struct {
	DocID       string `json:"docId"`
	ChapterHref string `json:"chapterHref,omitempty"`
	Limit       int    `json:"limit,omitempty"`
	Offset      int    `json:"offset,omitempty"`
}

type HighlightsOutput struct {
	Highlights []store.Highlight `json:"highlights"`
	HasMore    bool              `json:"hasMore,omitempty"`
}

type SearchInput struct {
	DocID       string `json:"docId"`
	Query       string `json:"query"`
	Scope       string `json:"scope"`
	ChapterHref string `json:"chapterHref,omitempty"`
}

type SearchOutput struct {
	Matches   []store.SearchMatch `json:"matches"`
	Indexed   bool                `json:"indexed"`
	Truncated bool                `json:"truncated,omitempty"`
}

func (a *App) chapter(ctx context.Context, b zotero.BookItem, href string, index *int) (epub.ChapterContent, []epub.BlockText, error) {
	switch b.Kind {
	case "epub":
		ch, blocks, err := a.epubs.Chapter(ctx, b.SourcePath, b.DocID, href, index)
		return ch, blocks, mapErr(err)
	case "pdf":
		path, err := a.pdfPath(b)
		if err != nil {
			return epub.ChapterContent{}, nil, err
		}
		ch, blocks, err := a.pdfs.Chapter(ctx, path, b.DocID, href, index)
		return ch, blocks, mapErr(err)
	default:
		if (href != "" && href != markdown.ChapterHref) || (href == "" && index != nil && *index != 0) {
			return epub.ChapterContent{}, nil, fmt.Errorf("%w: Markdown has a single chapter, document.md", ErrInvalidInput)
		}
		doc, err := a.openMarkdown(b.SourcePath)
		if err != nil {
			return epub.ChapterContent{}, nil, err
		}
		return doc.Chapter, doc.Blocks, nil
	}
}

func (a *App) getChapter(ctx context.Context, in ChapterInput) (epub.ChapterContent, error) {
	book, err := a.lookup(ctx, in.DocID)
	if err != nil {
		return epub.ChapterContent{}, err
	}
	stamp, err := store.Stamp(book.SourcePath)
	if err != nil {
		return epub.ChapterContent{}, err
	}
	chapter, blocks, err := a.chapter(ctx, book, in.ChapterHref, in.SpineIndex)
	if err != nil {
		return chapter, err
	}
	if err := a.inlineAnnotations(ctx, &chapter, chapter); err != nil {
		return chapter, err
	}
	return chapter, a.indexChapter(ctx, book, stamp, chapter, blocks)
}

func (a *App) getAsset(ctx context.Context, in AssetInput) (AssetOutput, error) {
	book, err := a.lookup(ctx, in.DocID)
	if err != nil {
		return AssetOutput{}, err
	}
	var out AssetOutput
	switch book.Kind {
	case "epub":
		out.DataURI, out.MIMEType, err = a.epubs.Asset(ctx, book.SourcePath, in.AssetHref)
	case "pdf":
		path, pathErr := a.pdfPath(book)
		if pathErr != nil {
			return out, pathErr
		}
		out.DataURI, out.MIMEType, err = a.pdfs.Asset(ctx, path, in.AssetHref)
	default:
		doc, openErr := a.openMarkdown(book.SourcePath)
		if openErr != nil {
			return out, openErr
		}
		out.DataURI, out.MIMEType, err = doc.Asset(in.AssetHref)
	}
	return out, err
}

func (a *App) saveProgress(ctx context.Context, in store.ReadingProgress) (OKOutput, error) {
	if _, err := a.lookup(ctx, in.DocID); err != nil {
		return OKOutput{}, err
	}
	err := a.store.SaveProgress(ctx, in)
	return OKOutput{OK: err == nil}, mapErr(err)
}

func (a *App) savePrefs(ctx context.Context, in store.ReaderPrefs) (OKOutput, error) {
	err := a.store.SavePrefs(ctx, in)
	return OKOutput{OK: err == nil}, mapErr(err)
}

func (a *App) listHighlights(ctx context.Context, in HighlightsInput) (HighlightsOutput, error) {
	highlights, err := a.store.Highlights(ctx, in.DocID, in.ChapterHref)
	if err != nil {
		return HighlightsOutput{}, err
	}
	page, hasMore := paginateItems(highlights, in.Offset, in.Limit, (512<<10)-len(`{"highlights":[],"hasMore":true}`))
	return HighlightsOutput{Highlights: page, HasMore: hasMore}, nil
}

func paginateItems[T any](items []T, offset, limit, budget int) ([]T, bool) {
	items = items[min(max(0, offset), len(items)):]
	count := len(items)
	if limit > 0 {
		count = min(count, limit)
	}
	if count == 0 {
		return []T{}, false
	}
	n := min(count, max(1, fitItems(items[:count], budget)))
	return items[:n], n < len(items)
}

func fitItems[T any](items []T, budget int) int {
	for i, item := range items {
		payload, _ := json.Marshal(item)
		budget -= len(payload) + 1
		if budget < 0 {
			return i
		}
	}
	return len(items)
}

func chapterEntry(chapter epub.ChapterContent, blocks []epub.BlockText) store.IndexedChapter {
	return store.IndexedChapter{Href: chapter.ChapterHref, Title: chapter.Title, Blocks: blocks}
}

func checkStamp(path string, expected store.SourceStamp) error {
	got, err := store.Stamp(path)
	if err != nil {
		return err
	}
	if got != expected {
		return errors.New("document changed while reading, retry the request")
	}
	return nil
}

func (a *App) bookIndex(b zotero.BookItem, stamp store.SourceStamp) (store.BookIndex, error) {
	if b.Kind != "pdf" {
		return a.store.Index(b.DocID, stamp), nil
	}
	path, err := filepath.Abs(b.SourcePath)
	if err != nil {
		return store.BookIndex{}, err
	}
	return a.store.PDFIndex(b.DocID, pdf.DocID(path), stamp, pdf.ActiveEngine()), nil
}

func (a *App) indexChapter(ctx context.Context, b zotero.BookItem, stamp store.SourceStamp, chapter epub.ChapterContent, blocks []epub.BlockText) error {
	a.indexMu.Lock()
	defer a.indexMu.Unlock()
	if err := checkStamp(b.SourcePath, stamp); err != nil {
		return err
	}
	index, err := a.bookIndex(b, stamp)
	if err != nil {
		return err
	}
	return index.IndexChapter(ctx, chapterEntry(chapter, blocks))
}

func (a *App) searchBook(ctx context.Context, in SearchInput) (SearchOutput, error) {
	out := SearchOutput{Matches: []store.SearchMatch{}}
	if in.Scope != "chapter" && in.Scope != "book" {
		return out, fmt.Errorf("%w: search scope must be chapter or book", ErrInvalidInput)
	}
	if strings.TrimSpace(in.Query) == "" {
		return out, nil
	}
	book, err := a.lookup(ctx, in.DocID)
	if err != nil {
		return out, err
	}
	a.indexMu.Lock()
	defer a.indexMu.Unlock()
	stamp, err := store.Stamp(book.SourcePath)
	if err != nil {
		return out, err
	}
	index, err := a.bookIndex(book, stamp)
	if err != nil {
		return out, err
	}
	out.Indexed, err = index.Ready(ctx)
	if err != nil {
		return out, err
	}

	href := in.ChapterHref
	if in.Scope == "book" {
		href = ""
		if !out.Indexed {
			entries, err := a.readBookIndex(ctx, book)
			if err != nil {
				return out, err
			}
			if err := checkStamp(book.SourcePath, stamp); err != nil {
				return out, err
			}
			if err := index.IndexBook(ctx, entries); err != nil {
				return out, err
			}
			out.Indexed = true
		}
	} else {
		entry, err := a.readChapterIndex(ctx, book, href)
		if err != nil {
			return out, err
		}
		href = entry.Href
		if !out.Indexed || len(entry.Blocks) > 0 {
			if err := checkStamp(book.SourcePath, stamp); err != nil {
				return out, err
			}
			if err := index.IndexChapter(ctx, entry); err != nil {
				return out, err
			}
			if out.Indexed {
				if out.Indexed, err = index.Ready(ctx); err != nil {
					return out, err
				}
			}
		}
	}
	out.Matches, out.Truncated, err = a.store.Search(ctx, book.DocID, href, in.Query)
	return out, err
}

func (a *App) readChapterIndex(ctx context.Context, book zotero.BookItem, href string) (store.IndexedChapter, error) {
	switch book.Kind {
	case "epub":
		if href == "" {
			info, err := a.epubs.Info(ctx, book.SourcePath)
			if err != nil {
				return store.IndexedChapter{}, err
			}
			progress, err := a.store.Progress(ctx, book.DocID)
			if err != nil {
				return store.IndexedChapter{}, err
			}
			resumeHref, index := resumeChapter(progress, info)
			href = resumeHref
			if index != nil {
				href = info.Spine[*index].Href
			}
		}
		return a.epubs.IndexChapter(ctx, book.SourcePath, href)
	case "pdf":
		path, err := a.pdfPath(book)
		if err != nil {
			return store.IndexedChapter{}, err
		}
		info, err := a.pdfs.Info(ctx, path)
		if err != nil {
			return store.IndexedChapter{}, err
		}
		pageIdx := 0
		if href == "" {
			progress, err := a.store.Progress(ctx, book.DocID)
			if err != nil {
				return store.IndexedChapter{}, err
			}
			resumeHref, index := resumePDFPage(progress, info)
			if resumeHref != "" {
				if parsed, ok := pdf.ParsePageHref(resumeHref); ok {
					pageIdx = parsed
				}
			} else if index != nil {
				pageIdx = *index
			}
		} else {
			parsed, ok := pdf.ParsePageHref(href)
			if !ok {
				return store.IndexedChapter{}, fmt.Errorf("%w: invalid PDF page href %q", ErrInvalidInput, href)
			}
			pageIdx = parsed
		}
		return a.pdfs.IndexPage(ctx, path, pageIdx)
	default:
		chapter, blocks, err := a.chapter(ctx, book, href, nil)
		return chapterEntry(chapter, blocks), err
	}
}

func (a *App) readBookIndex(ctx context.Context, book zotero.BookItem) ([]store.IndexedChapter, error) {
	switch book.Kind {
	case "markdown":
		entry, err := a.readChapterIndex(ctx, book, "")
		return []store.IndexedChapter{entry}, err
	case "pdf":
		path, err := a.pdfPath(book)
		if err != nil {
			return nil, err
		}
		info, err := a.pdfs.Info(ctx, path)
		if err != nil {
			return nil, err
		}
		entries := make([]store.IndexedChapter, 0, info.PageCount)
		for i := 0; i < info.PageCount; i++ {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			entry, err := a.pdfs.IndexPage(ctx, path, i)
			if err != nil {
				return nil, err
			}
			entries = append(entries, entry)
		}
		return entries, nil
	default:
		info, err := a.epubs.Info(ctx, book.SourcePath)
		if err != nil {
			return nil, err
		}
		entries := make([]store.IndexedChapter, 0, len(info.Spine))
		for _, item := range info.Spine {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			entry, err := a.epubs.IndexChapter(ctx, book.SourcePath, item.Href)
			if err != nil {
				return nil, err
			}
			entries = append(entries, entry)
		}
		return entries, nil
	}
}

type ReadingContextInput struct {
	DocID             string `json:"docId,omitempty" jsonschema:"Target document ID; defaults to the active document when omitted."`
	IncludeHighlights bool   `json:"includeHighlights,omitempty" jsonschema:"When true, include saved highlights for the document."`
}

type ReadingContextOutput struct {
	Book           *zotero.BookItem       `json:"book"`
	Progress       *store.ReadingProgress `json:"progress"`
	ChapterExcerpt string                 `json:"chapterExcerpt"`
	Highlights     []store.Highlight      `json:"highlights"`
	ContentTrust   string                 `json:"contentTrust,omitempty"`
}

type BuildContextInput struct {
	DocID       string   `json:"docId"`
	Mode        string   `json:"mode"`
	ChapterHref string   `json:"chapterHref,omitempty"`
	BlockID     string   `json:"blockId,omitempty"`
	Quote       string   `json:"quote,omitempty"`
	Note        string   `json:"note,omitempty"`
	CardIDs     []string `json:"cardIds,omitempty"`
}

type BuildContextOutput struct {
	PillLabel    string `json:"pillLabel"`
	MarkdownText string `json:"markdownText"`
	ContentTrust string `json:"contentTrust,omitempty"`
}

func (a *App) ReadingContext(ctx context.Context, in ReadingContextInput) (ReadingContextOutput, error) {
	return a.readingContext(ctx, in)
}

func (a *App) readingContext(ctx context.Context, in ReadingContextInput) (ReadingContextOutput, error) {
	out := ReadingContextOutput{Highlights: []store.Highlight{}}
	var book zotero.BookItem
	var err error
	if in.DocID == "" {
		book, err = a.activeBook(ctx)
	} else {
		book, err = a.lookup(ctx, in.DocID)
	}
	if err != nil || book.DocID == "" {
		return out, err
	}
	progress, err := a.store.Progress(ctx, book.DocID)
	if err != nil {
		return out, err
	}
	href, index := progress.ChapterHref, &progress.SpineIndex
	switch book.Kind {
	case "epub":
		info, err := a.epubs.Info(ctx, book.SourcePath)
		if err != nil {
			return out, err
		}
		href, index = resumeChapter(progress, info)
	case "pdf":
		path, err := a.pdfPath(book)
		if err != nil {
			return out, err
		}
		info, err := a.pdfs.Info(ctx, path)
		if err != nil {
			return out, err
		}
		href, index = resumePDFPage(progress, info)
	}
	ch, blocks, err := a.chapter(ctx, book, href, index)
	if err != nil {
		return out, err
	}
	if book.Kind == "markdown" {
		book.Title = ch.Title
	}
	book.HasProgress, book.ProgressPct = progress.UpdatedAt != 0, progress.Percent
	out.Book, out.Progress = &book, &progress
	out.ChapterExcerpt = excerpt(blocks, progress.BlockID, 1200)
	out.ContentTrust = ContentTrustUntrustedDocument
	if in.IncludeHighlights {
		out.Highlights, err = a.store.Highlights(ctx, book.DocID, "")
	}
	return out, err
}

func (a *App) buildContext(ctx context.Context, in BuildContextInput) (BuildContextOutput, error) {
	var out BuildContextOutput
	if in.Mode == "cards" {
		return a.buildCardsContext(ctx, in)
	}
	if in.Mode != "selection" && in.Mode != "chapter" {
		return out, fmt.Errorf("%w: context mode must be selection, chapter or cards", ErrInvalidInput)
	}
	book, err := a.lookup(ctx, in.DocID)
	if err != nil {
		return out, err
	}
	ch, blocks, err := a.chapter(ctx, book, in.ChapterHref, nil)
	if err != nil {
		return out, err
	}
	if book.Kind == "markdown" {
		book.Title = ch.Title
	}
	quote := in.Quote
	if in.Mode == "chapter" {
		quote = excerpt(blocks, in.BlockID, 1800)
	} else if strings.TrimSpace(quote) == "" {
		for _, b := range blocks {
			if b.BlockID == in.BlockID {
				quote = b.Text
				break
			}
		}
		if strings.TrimSpace(quote) == "" {
			return out, fmt.Errorf("%w: selection context requires a quote or readable block", ErrInvalidInput)
		}
	}
	var b strings.Builder
	writeBookHeader(&b, book)
	fmt.Fprintf(&b, "\n- Chapter: %s", markdownLabel(ch.Title))
	if in.BlockID != "" {
		fmt.Fprintf(&b, "\n- Block: %s", codeSpan(in.BlockID))
	}
	if quote != "" {
		b.WriteString("\n\n")
		writeBlockquote(&b, quote)
	}
	if note := strings.TrimSpace(in.Note); note != "" {
		b.WriteString("\n\nNote:\n")
		writeBlockquote(&b, note)
	}
	return BuildContextOutput{
		PillLabel:    book.Title,
		MarkdownText: b.String(),
		ContentTrust: ContentTrustUntrustedDocument,
	}, nil
}

func writeBookHeader(b *strings.Builder, book zotero.BookItem) {
	fmt.Fprintf(b, "**%s**", markdownLabel(book.Title))
	if book.Authors != "" {
		fmt.Fprintf(b, " — %s", markdownLabel(book.Authors))
	}
	if strings.HasPrefix(book.DocID, "zotero:") {
		fmt.Fprintf(b, "\n\n- Zotero itemKey: %s", codeSpan(book.ItemKey()))
	} else {
		fmt.Fprintf(b, "\n\n- File: %s", codeSpan(book.SourcePath))
	}
}

var (
	citationLineReplacer = strings.NewReplacer("\x00", "", "\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n", "\u0085", "\n")
	inlineLineReplacer   = strings.NewReplacer("\x00", "", "\r\n", " ", "\r", " ", "\n", " ", "\u2028", " ", "\u2029", " ", "\u0085", " ")
)

func sanitizeCitationText(text string) string {
	return defangFences(citationLineReplacer.Replace(text))
}

func defangFences(s string) string {
	if !strings.Contains(s, "```") && !strings.Contains(s, "~~~") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); {
		ch := s[i]
		if ch == '`' || ch == '~' {
			j := i + 1
			for j < len(s) && s[j] == ch {
				j++
			}
			if j-i >= 3 {
				for k := i; k < j; k++ {
					b.WriteByte('\\')
					b.WriteByte(ch)
				}
			} else {
				b.WriteString(s[i:j])
			}
			i = j
			continue
		}
		b.WriteByte(ch)
		i++
	}
	return b.String()
}

func writePrefixedBlockquote(b *strings.Builder, prefix, text string) {
	for i, line := range strings.Split(sanitizeCitationText(text), "\n") {
		if i != 0 {
			b.WriteByte('\n')
		}
		b.WriteString(prefix)
		if line == "" {
			b.WriteByte('>')
		} else {
			b.WriteString("> ")
			b.WriteString(line)
		}
	}
}

func writeBlockquote(b *strings.Builder, quote string) {
	writePrefixedBlockquote(b, "", quote)
}

func excerpt(blocks []epub.BlockText, blockID string, limit int) string {
	if i := slices.IndexFunc(blocks, func(b epub.BlockText) bool { return b.BlockID == blockID }); i >= 0 {
		blocks = blocks[i:]
	}
	var out strings.Builder
	remaining := limit
	for _, block := range blocks {
		if out.Len() > 0 {
			if remaining <= 2 {
				out.WriteString("…")
				break
			}
			out.WriteString("\n\n")
			remaining -= 2
		}
		text := []rune(block.Text)
		if len(text) > remaining {
			out.WriteString(string(text[:remaining]))
			out.WriteString("…")
			break
		}
		out.WriteString(block.Text)
		remaining -= len(text)
	}
	return out.String()
}

func markdownLabel(text string) string {
	return strings.NewReplacer("\\", "\\\\", "*", "\\*", "_", "\\_", "[", "\\[", "]", "\\]", "`", "\\`", "<", "&lt;").
		Replace(strings.Join(strings.Fields(inlineLineReplacer.Replace(text)), " "))
}

func codeSpan(text string) string {
	text = inlineLineReplacer.Replace(text)
	marker := "`"
	for strings.Contains(text, marker) {
		marker += "`"
	}
	if len(marker) > 1 || strings.TrimSpace(text) != text {
		text = " " + text + " "
	}
	return marker + text + marker
}
