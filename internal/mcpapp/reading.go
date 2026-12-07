package mcpapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

type HighlightInput struct {
	ID          string              `json:"id,omitempty"`
	DocID       string              `json:"docId"`
	ItemKey     string              `json:"itemKey,omitempty"`
	ChapterHref string              `json:"chapterHref"`
	BlockID     string              `json:"blockId"`
	Quote       HighlightQuoteInput `json:"quote"`
	Color       string              `json:"color"`
	Note        string              `json:"note,omitempty"`
}

type HighlightQuoteInput struct {
	Exact  string `json:"exact"`
	Prefix string `json:"prefix,omitempty"`
	Suffix string `json:"suffix,omitempty"`
}

type HighlightOutput struct {
	Highlight store.Highlight `json:"highlight"`
}

type HighlightIDInput struct {
	ID string `json:"id"`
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
		return a.epubs.Chapter(ctx, b.SourcePath, b.DocID, href, index)
	case "pdf":
		return a.pdfs.Chapter(ctx, b.SourcePath, b.DocID, href, index)
	default:
		if (href != "" && href != markdown.ChapterHref) || (href == "" && index != nil && *index != 0) {
			return epub.ChapterContent{}, nil, errors.New("Markdown has a single chapter, document.md")
		}
		doc, err := markdown.Open(b.SourcePath)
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
	if err := a.inlineAnnotations(ctx, book, &chapter, chapter); err != nil {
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
		out.DataURI, out.MIMEType, err = a.pdfs.Asset(ctx, book.SourcePath, in.AssetHref)
	default:
		doc, openErr := markdown.Open(book.SourcePath)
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
	return OKOutput{OK: err == nil}, err
}

func (a *App) savePrefs(ctx context.Context, in store.ReaderPrefs) (OKOutput, error) {
	err := a.store.SavePrefs(ctx, in)
	return OKOutput{OK: err == nil}, err
}

func (a *App) upsertHighlight(ctx context.Context, in HighlightInput) (HighlightOutput, error) {
	payload, err := json.Marshal(in)
	if err != nil {
		return HighlightOutput{}, err
	}
	if len(payload) > 16<<10 {
		return HighlightOutput{}, errors.New("highlight quote and note exceed the per-highlight size limit")
	}
	book, err := a.lookup(ctx, in.DocID)
	if err != nil {
		return HighlightOutput{}, err
	}
	if in.ItemKey != "" && in.ItemKey != book.ParentItemKey && in.ItemKey != book.AttachmentKey {
		return HighlightOutput{}, errors.New("highlight itemKey does not belong to this document")
	}
	if in.ItemKey == "" {
		in.ItemKey = book.ItemKey()
	}
	h, err := a.store.UpsertHighlight(ctx, store.Highlight{ID: in.ID, DocID: book.DocID, ItemKey: in.ItemKey,
		ChapterHref: in.ChapterHref, BlockID: in.BlockID, Quote: store.TextQuote(in.Quote), Color: in.Color, Note: in.Note})
	return HighlightOutput{Highlight: h}, err
}

func (a *App) deleteHighlight(ctx context.Context, in HighlightIDInput) (OKOutput, error) {
	if in.ID == "" {
		return OKOutput{}, errors.New("highlight ID is required")
	}
	err := a.store.DeleteHighlight(ctx, in.ID)
	return OKOutput{OK: err == nil}, err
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

func (a *App) indexChapter(ctx context.Context, b zotero.BookItem, stamp store.SourceStamp, chapter epub.ChapterContent, blocks []epub.BlockText) error {
	a.indexMu.Lock()
	defer a.indexMu.Unlock()
	if err := checkStamp(b.SourcePath, stamp); err != nil {
		return err
	}
	return a.store.IndexChapter(ctx, b.DocID, stamp, chapterEntry(chapter, blocks))
}

func (a *App) searchBook(ctx context.Context, in SearchInput) (SearchOutput, error) {
	out := SearchOutput{Matches: []store.SearchMatch{}}
	if in.Scope != "chapter" && in.Scope != "book" {
		return out, errors.New("search scope must be chapter or book")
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
	out.Indexed, err = a.store.BookIndexed(ctx, book.DocID, stamp)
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
			if err := a.store.IndexBook(ctx, book.DocID, stamp, entries); err != nil {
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
		if !out.Indexed {
			if err := checkStamp(book.SourcePath, stamp); err != nil {
				return out, err
			}
			if err := a.store.IndexChapter(ctx, book.DocID, stamp, entry); err != nil {
				return out, err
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
		info, err := a.pdfs.Info(ctx, book.SourcePath)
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
				return store.IndexedChapter{}, fmt.Errorf("invalid PDF page href %q", href)
			}
			pageIdx = parsed
		}
		return a.pdfs.IndexPage(ctx, book.SourcePath, pageIdx)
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
		info, err := a.pdfs.Info(ctx, book.SourcePath)
		if err != nil {
			return nil, err
		}
		entries := make([]store.IndexedChapter, 0, info.PageCount)
		for i := 0; i < info.PageCount; i++ {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			entry, err := a.pdfs.IndexPage(ctx, book.SourcePath, i)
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
	DocID             string `json:"docId,omitempty"`
	IncludeHighlights bool   `json:"includeHighlights,omitempty"`
}

type ReadingContextOutput struct {
	Book           *zotero.BookItem       `json:"book"`
	Progress       *store.ReadingProgress `json:"progress"`
	ChapterExcerpt string                 `json:"chapterExcerpt"`
	Highlights     []store.Highlight      `json:"highlights"`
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
		info, err := a.pdfs.Info(ctx, book.SourcePath)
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
		return out, errors.New("context mode must be selection, chapter or cards")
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
			return out, errors.New("selection context requires a quote or readable block")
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
	if in.Note != "" {
		fmt.Fprintf(&b, "\n\nNote: %s", in.Note)
	}
	return BuildContextOutput{PillLabel: book.Title, MarkdownText: b.String()}, nil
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

func writeBlockquote(b *strings.Builder, quote string) {
	for i, line := range strings.Split(quote, "\n") {
		if i != 0 {
			b.WriteByte('\n')
		}
		b.WriteString("> ")
		b.WriteString(line)
	}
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
		Replace(strings.Join(strings.Fields(text), " "))
}

func codeSpan(text string) string {
	marker := "`"
	for strings.Contains(text, marker) {
		marker += "`"
	}
	if len(marker) > 1 || strings.TrimSpace(text) != text {
		text = " " + text + " "
	}
	return marker + text + marker
}
