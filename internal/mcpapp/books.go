package mcpapp

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"agy-sideread/internal/epub"
	"agy-sideread/internal/markdown"
	"agy-sideread/internal/pdf"
	"agy-sideread/internal/store"
	"agy-sideread/internal/zotero"
)

type OpenSideReadInput struct {
	DocID        string `json:"docId,omitempty" jsonschema:"SideRead document ID to open (zotero:<key>, md:<hash>, or pdf:<hash>)."`
	ZoteroKey    string `json:"zoteroKey,omitempty" jsonschema:"Zotero parent or attachment item key to open."`
	MarkdownPath string `json:"markdownPath,omitempty" jsonschema:"Local Markdown file path to open."`
	PDFPath      string `json:"pdfPath,omitempty" jsonschema:"Local PDF file path to open."`
	ChapterHref  string `json:"chapterHref,omitempty" jsonschema:"Optional chapter or PDF page href to jump to."`
	BlockID      string `json:"blockId,omitempty" jsonschema:"Optional block ID to focus within the target chapter."`
	Query        string `json:"query,omitempty" jsonschema:"Optional shelf filter query when opening the shelf view."`
}

type OpenSideReadOutput struct {
	Reference         bool   `json:"reference,omitempty"`
	Resume            bool   `json:"resume,omitempty"`
	InitialView       string `json:"initialView"`
	TargetDocID       string `json:"targetDocId,omitempty"`
	TargetChapterHref string `json:"targetChapterHref,omitempty"`
	TargetBlockID     string `json:"targetBlockId,omitempty"`
	TargetQuery       string `json:"targetQuery,omitempty"`
}

type ListLibraryInput struct {
	Query         string `json:"query,omitempty" jsonschema:"Case-insensitive keyword filter matching title, authors, path, or Zotero keys."`
	CollectionKey string `json:"collectionKey,omitempty" jsonschema:"Optional Zotero collection key filter."`
	Filter        string `json:"filter,omitempty" jsonschema:"Document kind filter: all, recent, epub, pdf, or markdown."`
	Limit         int    `json:"limit,omitempty" jsonschema:"Maximum items to return (default 24, max 100)."`
}

type ListBooksInput struct {
	ListLibraryInput
	Offset int `json:"offset,omitempty"`
}

type ListBooksOutput struct {
	Items        []zotero.BookItem `json:"items"`
	Total        int               `json:"total"`
	ContentTrust string            `json:"contentTrust,omitempty"`
}

type BootstrapOutput struct {
	DeepLinks       bool                     `json:"deepLinks,omitempty"`
	PassageProvider bool                     `json:"passageProvider,omitempty"`
	Passages        bool                     `json:"passages,omitempty"`
	Prefs           store.ReaderPrefs        `json:"prefs"`
	Collections     []zotero.CollectionNode  `json:"collections"`
	Recent          []zotero.BookItem        `json:"recent"`
	ActiveDocID     string                   `json:"activeDocId,omitempty"`
	Recommendations *store.RecommendationSet `json:"recommendations,omitempty"`
	ZoteroAvailable bool                     `json:"zoteroAvailable"`
	ZoteroError     string                   `json:"zoteroError,omitempty"`
}

type OpenBookInput struct {
	DocID        string `json:"docId,omitempty"`
	MarkdownPath string `json:"markdownPath,omitempty"`
	PDFPath      string `json:"pdfPath,omitempty"`
}

type OpenBookOutput struct {
	ReusePattern    string                `json:"reusePattern,omitempty"`
	Book            zotero.BookItem       `json:"book"`
	TOC             []epub.TOCNode        `json:"toc"`
	SpineCount      int                   `json:"spineCount"`
	Progress        store.ReadingProgress `json:"progress"`
	ReaderState     store.DocReaderState  `json:"readerState"`
	HighlightsCount int                   `json:"highlightsCount"`
	CardsCount      int                   `json:"cardsCount"`
	InitialChapter  epub.ChapterContent   `json:"initialChapter"`
}

func markdownItem(doc *markdown.Document) zotero.BookItem {
	return zotero.BookItem{DocID: doc.Chapter.DocID, Kind: "markdown", Title: doc.Chapter.Title,
		FilePath: doc.Path, SourcePath: doc.Path}
}

func pdfItem(absPath string) zotero.BookItem {
	title := strings.TrimSuffix(filepath.Base(absPath), filepath.Ext(absPath))
	if title == "" {
		title = filepath.Base(absPath)
	}
	return zotero.BookItem{DocID: pdf.DocID(absPath), Kind: "pdf", Title: title,
		FilePath: absPath, SourcePath: absPath}
}

func checkMarkdownPayload(out OpenBookOutput) error {
	payload, err := json.Marshal(out)
	if err != nil {
		return err
	}
	if len(payload) > maxPayload-(16<<10) {
		return fmt.Errorf("%w: Markdown file rendered output exceeds the 1 MB SideRead response limit", ErrInvalidInput)
	}
	return nil
}

func itemFromRecent(d store.RecentDoc) zotero.BookItem {
	return zotero.BookItem{DocID: d.DocID, Kind: d.Kind, Title: d.Title, Authors: d.Authors,
		ParentItemKey: d.ParentItemKey, AttachmentKey: d.AttachmentKey, FilePath: d.SourcePath, SourcePath: d.SourcePath,
		LastOpenedAt: d.LastOpenedAt}
}

func (a *App) remember(ctx context.Context, b zotero.BookItem) error {
	return a.store.TouchDoc(ctx, store.RecentDoc{DocID: b.DocID, Kind: b.Kind, SourcePath: b.SourcePath, Title: b.Title,
		Authors: b.Authors, ParentItemKey: b.ParentItemKey, AttachmentKey: b.AttachmentKey})
}

func (a *App) lookup(ctx context.Context, id string) (zotero.BookItem, error) {
	switch {
	case strings.HasPrefix(id, "zotero:"):
		catalog, err := a.library.Load(ctx)
		if err != nil {
			return zotero.BookItem{}, err
		}
		if book, ok := catalog.Lookup(id); ok {
			return book, nil
		}
	case strings.HasPrefix(id, "md:"), strings.HasPrefix(id, "pdf:"):
		doc, err := a.store.Document(ctx, id)
		if err == nil {
			book := itemFromRecent(doc)
			if err := a.checkBookPolicy(book); err != nil {
				return zotero.BookItem{}, err
			}
			return book, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return zotero.BookItem{}, err
		}
	}
	return zotero.BookItem{}, fmt.Errorf("%w: unknown SideRead document %q", ErrNotFound, id)
}

func (a *App) OpenSideRead(ctx context.Context, in OpenSideReadInput) (OpenSideReadOutput, error) {
	return a.openSideRead(ctx, in)
}

func (a *App) openSideRead(ctx context.Context, in OpenSideReadInput) (OpenSideReadOutput, error) {
	out := OpenSideReadOutput{InitialView: "shelf", TargetQuery: in.Query}
	id := in.DocID
	switch {
	case in.MarkdownPath != "":
		doc, err := a.openMarkdown(in.MarkdownPath)
		if err != nil {
			return out, err
		}
		book := markdownItem(doc)
		if err := checkMarkdownPayload(OpenBookOutput{Book: book, TOC: doc.TOC,
			SpineCount: doc.Chapter.SpineCount, InitialChapter: doc.Chapter}); err != nil {
			return out, err
		}
		id = book.DocID
		if err := a.remember(ctx, book); err != nil {
			return out, err
		}
	case in.PDFPath != "":
		absPath, err := a.resolvePDFPath(in.PDFPath)
		if err != nil {
			return out, err
		}
		if _, err := a.pdfs.Info(ctx, absPath); err != nil {
			return out, err
		}
		book := pdfItem(absPath)
		id = book.DocID
		if err := a.remember(ctx, book); err != nil {
			return out, err
		}
	case in.ZoteroKey != "":
		catalog, err := a.library.Load(ctx)
		if err != nil {
			return out, err
		}
		book, ok := catalog.Lookup(in.ZoteroKey)
		if !ok {
			return out, fmt.Errorf("%w: Zotero item %q has no active EPUB or PDF", ErrNotFound, in.ZoteroKey)
		}
		id = book.DocID
	case id != "":
		if _, err := a.lookup(ctx, id); err != nil {
			return out, err
		}
	case strings.TrimSpace(in.Query) == "" || in.ChapterHref != "" || in.BlockID != "":
		active, err := a.activeBook(ctx)
		if err != nil {
			return out, err
		}
		id = active.DocID
	}
	if id == "" {
		return out, nil
	}
	out.InitialView = "reader"
	out.TargetDocID = id
	if in.ChapterHref != "" || in.BlockID != "" {
		out.TargetChapterHref, out.TargetBlockID = in.ChapterHref, in.BlockID
		return out, nil
	}
	// Keep the last known position for clients that display it. The pane can
	// still be saving a page turn, so this is a hint, not an explicit jump.
	progress, err := a.store.Progress(ctx, id)
	if err != nil {
		return out, err
	}
	out.Resume = true
	out.TargetChapterHref, out.TargetBlockID = progress.ChapterHref, progress.BlockID
	return out, nil
}

func (a *App) recentBooks(ctx context.Context, catalog *zotero.Catalog) ([]zotero.BookItem, error) {
	docs, err := a.store.Recent(ctx)
	if err != nil {
		return nil, err
	}
	recent := make([]zotero.BookItem, 0, len(docs))
	for _, doc := range docs {
		b := itemFromRecent(doc)
		if strings.HasPrefix(doc.DocID, "zotero:") {
			if catalog == nil {
				continue
			}
			var ok bool
			b, ok = catalog.Lookup(doc.DocID)
			if !ok {
				continue
			}
			b.LastOpenedAt = doc.LastOpenedAt
		} else {
			if !a.bookAllowed(b) {
				continue
			}
			if _, err := store.Stamp(b.SourcePath); err != nil {
				continue
			}
		}
		recent = append(recent, b)
	}
	return recent, nil
}

func (a *App) activeBook(ctx context.Context) (zotero.BookItem, error) {
	catalog, _ := a.library.Load(ctx)
	recent, err := a.recentBooks(ctx, catalog)
	if err != nil {
		return zotero.BookItem{}, err
	}
	return firstAvailable(recent), nil
}

func firstAvailable(recent []zotero.BookItem) zotero.BookItem {
	for _, b := range recent {
		if _, err := store.Stamp(b.SourcePath); err == nil {
			return b
		}
	}
	return zotero.BookItem{}
}

func (a *App) bootstrap(ctx context.Context, _ struct{}) (BootstrapOutput, error) {
	out := BootstrapOutput{Passages: true, DeepLinks: a.links != "", PassageProvider: a.discovery.Provider != nil, Collections: []zotero.CollectionNode{}}
	var err error
	out.Prefs, err = a.store.Prefs(ctx)
	if err != nil {
		return out, err
	}
	catalog, err := a.library.Load(ctx)
	out.ZoteroAvailable = err == nil
	if err != nil {
		out.ZoteroError = err.Error()
	} else {
		out.Collections = catalog.Collections
	}
	recent, err := a.recentBooks(ctx, catalog)
	if err != nil {
		return out, err
	}
	out.ActiveDocID = firstAvailable(recent).DocID
	out.Recent = recent[:min(24, len(recent))]
	out.Recommendations, err = a.store.Recommendations(ctx)
	if err != nil {
		return out, err
	}
	return out, a.attachProgress(ctx, out.Recent)
}

func (a *App) attachProgress(ctx context.Context, books []zotero.BookItem) error {
	progress, err := a.store.AllProgress(ctx)
	if err != nil {
		return err
	}
	for i := range books {
		p, exists := progress[books[i].DocID]
		books[i].HasProgress, books[i].ProgressPct = exists, p.Percent
	}
	return nil
}

func (a *App) ListLibrary(ctx context.Context, in ListLibraryInput) (ListBooksOutput, error) {
	return a.listLibrary(ctx, in)
}

func (a *App) listLibrary(ctx context.Context, in ListLibraryInput) (ListBooksOutput, error) {
	return a.books(ctx, ListBooksInput{ListLibraryInput: in}, false)
}

func (a *App) listBooks(ctx context.Context, in ListBooksInput) (ListBooksOutput, error) {
	return a.books(ctx, in, true)
}

func (a *App) books(ctx context.Context, in ListBooksInput, covers bool) (ListBooksOutput, error) {
	out := ListBooksOutput{Items: []zotero.BookItem{}}
	switch in.Filter {
	case "", "all", "recent", "epub", "pdf", "markdown":
	default:
		return out, fmt.Errorf("%w: filter must be all, recent, epub, pdf or markdown", ErrInvalidInput)
	}
	if in.Limit < 0 || in.Offset < 0 {
		return out, fmt.Errorf("%w: limit and offset must be nonnegative", ErrInvalidInput)
	}
	limit := in.Limit
	if limit == 0 {
		limit = 24
	}
	limit = min(limit, 100)

	var catalog *zotero.Catalog
	if in.Filter != "markdown" {
		catalog, _ = a.library.Load(ctx)
	}
	recent, err := a.recentBooks(ctx, catalog)
	if err != nil {
		return out, err
	}
	var candidates []zotero.BookItem
	switch in.Filter {
	case "recent":
		candidates = recent
	case "markdown":
		for _, b := range recent {
			if b.Kind == "markdown" {
				candidates = append(candidates, b)
			}
		}
	default:
		items := make(map[string]zotero.BookItem)
		if catalog != nil {
			for _, b := range catalog.Books {
				items[b.DocID] = b
			}
		}
		for _, b := range recent {
			items[b.DocID] = b
		}
		merged := slices.Collect(maps.Values(items))
		slices.SortFunc(merged, func(a, b zotero.BookItem) int {
			if result := strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)); result != 0 {
				return result
			}
			return strings.Compare(a.DocID, b.DocID)
		})
		if in.Filter == "epub" || in.Filter == "pdf" {
			for _, b := range merged {
				if b.Kind == in.Filter {
					candidates = append(candidates, b)
				}
			}
		} else {
			candidates = merged
		}
	}
	var matched []zotero.BookItem
	terms := strings.Fields(strings.ToLower(in.Query))
	for _, b := range candidates {
		if in.CollectionKey != "" && !slices.Contains(b.CollectionIDs, in.CollectionKey) {
			continue
		}
		haystack := strings.ToLower(strings.Join([]string{b.Title, b.Authors, b.EditionLabel, b.FilePath, b.AttachmentKey, b.ParentItemKey}, " "))
		if !slices.ContainsFunc(terms, func(term string) bool { return !strings.Contains(haystack, term) }) {
			matched = append(matched, b)
		}
	}
	out.Total = len(matched)
	if in.Offset >= out.Total {
		return out, nil
	}
	out.Items = matched[in.Offset:min(in.Offset+limit, out.Total)]
	if err := a.attachProgress(ctx, out.Items); err != nil {
		return out, err
	}
	if covers {
		a.attachCovers(ctx, out.Items)
	}
	if len(out.Items) > 0 {
		out.ContentTrust = ContentTrustUntrustedDocument
	}
	return out, nil
}

func (a *App) attachCovers(ctx context.Context, books []zotero.BookItem) {
	budget := 640 << 10
	for i := range books {
		b := &books[i]
		if (b.Kind != "epub" && b.Kind != "pdf") || budget < 17<<10 || ctx.Err() != nil {
			continue
		}
		if !a.bookAllowed(*b) {
			continue
		}
		stamp, err := store.Stamp(b.SourcePath)
		if err != nil {
			continue
		}
		uri, found, err := a.store.Cover(ctx, b.DocID, stamp)
		if err == nil && !found {
			if b.Kind == "pdf" {
				srcPath, pathErr := a.pdfPath(*b)
				if pathErr != nil {
					continue
				}
				uri, err = a.pdfs.Cover(ctx, srcPath)
			} else {
				uri, err = a.epubs.Cover(ctx, b.SourcePath)
			}
			if err == nil {
				err = a.store.SaveCover(ctx, b.DocID, stamp, uri)
			}
		}
		if err == nil && len(uri) <= budget {
			b.CoverDataURI = uri
			budget -= len(uri)
		}
	}
}

func (a *App) openBook(ctx context.Context, in OpenBookInput) (OpenBookOutput, error) {
	var out OpenBookOutput
	var doc *markdown.Document
	var err error
	switch {
	case in.MarkdownPath != "":
		doc, err = a.openMarkdown(in.MarkdownPath)
		if err == nil {
			out.Book = markdownItem(doc)
		}
	case in.PDFPath != "":
		var absPath string
		absPath, err = a.resolvePDFPath(in.PDFPath)
		if err == nil {
			out.Book = pdfItem(absPath)
		}
	default:
		out.Book, err = a.lookup(ctx, in.DocID)
		if err == nil && out.Book.Kind == "markdown" {
			doc, err = a.openMarkdown(out.Book.SourcePath)
			if err == nil {
				out.Book.Title = doc.Chapter.Title
			}
		} else if err == nil && out.Book.Kind == "pdf" {
			var absPath string
			absPath, err = a.pdfPath(out.Book)
			if err == nil {
				out.Book.SourcePath = absPath
			}
		}
	}
	if err != nil {
		return out, err
	}
	book := out.Book
	out.Progress, err = a.store.Progress(ctx, book.DocID)
	if err != nil {
		return out, err
	}
	out.ReaderState, err = a.store.ReaderState(ctx, book.DocID)
	if err != nil {
		return out, err
	}
	out.TOC = []epub.TOCNode{}
	var stamp store.SourceStamp
	var blocks []epub.BlockText
	switch {
	case doc != nil:
		stamp = doc.Stamp
		out.TOC, out.InitialChapter, blocks = doc.TOC, doc.Chapter, doc.Blocks
	case book.Kind == "pdf":
		stamp, err = store.Stamp(book.SourcePath)
		if err != nil {
			return out, err
		}
		info, err := a.pdfs.Info(ctx, book.SourcePath)
		if err != nil {
			return out, err
		}
		out.TOC = info.TOC
		href, index := resumePDFPage(out.Progress, info)
		out.InitialChapter, blocks, err = a.pdfs.Chapter(ctx, book.SourcePath, book.DocID, href, index)
		if err != nil {
			return out, err
		}
	default:
		stamp, err = store.Stamp(book.SourcePath)
		if err != nil {
			return out, err
		}
		info, err := a.epubs.Info(ctx, book.SourcePath)
		if err != nil {
			return out, err
		}
		out.TOC = info.TOC
		href, index := resumeChapter(out.Progress, info)
		out.InitialChapter, blocks, err = a.epubs.Chapter(ctx, book.SourcePath, book.DocID, href, index)
		if err != nil {
			return out, err
		}
	}
	out.SpineCount = out.InitialChapter.SpineCount
	if out.Progress.ChapterHref != out.InitialChapter.ChapterHref {
		out.Progress.ChapterHref, out.Progress.SpineIndex = out.InitialChapter.ChapterHref, out.InitialChapter.SpineIndex
		out.Progress.BlockID, out.Progress.OffsetRatio = "", 0
	}
	if doc != nil {
		if err := checkMarkdownPayload(out); err != nil {
			return out, err
		}
	}
	out.HighlightsCount, err = a.store.HighlightCount(ctx, book.DocID)
	if err != nil {
		return out, err
	}
	out.CardsCount, err = a.totalCardCount(ctx, book)
	if err != nil {
		return out, err
	}
	if err := a.inlineAnnotations(ctx, &out.InitialChapter, out); err != nil {
		return out, err
	}
	if err := a.indexChapter(ctx, book, stamp, out.InitialChapter, blocks); err != nil {
		return out, err
	}
	if err := a.remember(ctx, book); err != nil {
		return out, err
	}
	recent, err := a.store.Document(ctx, book.DocID)
	if err != nil {
		return out, err
	}
	if a.links != "" {
		out.ReusePattern = bookPattern(book.DocID)
	}
	out.Book.LastOpenedAt = recent.LastOpenedAt
	out.Book.HasProgress, out.Book.ProgressPct = out.Progress.UpdatedAt != 0, out.Progress.Percent
	return out, nil
}

func resumePDFPage(p store.ReadingProgress, info pdf.BookInfo) (string, *int) {
	if p.ChapterHref != "" && slices.ContainsFunc(info.Pages, func(item pdf.PageMeta) bool { return item.Href == p.ChapterHref }) {
		return p.ChapterHref, nil
	}
	if p.SpineIndex >= 0 && p.SpineIndex < len(info.Pages) {
		return "", &p.SpineIndex
	}
	return "", nil
}

func resumeChapter(p store.ReadingProgress, info epub.BookInfo) (string, *int) {
	if p.ChapterHref != "" && slices.ContainsFunc(info.Spine, func(item epub.SpineItem) bool { return item.Href == p.ChapterHref }) {
		return p.ChapterHref, nil
	}
	if p.SpineIndex >= 0 && p.SpineIndex < len(info.Spine) {
		return "", &p.SpineIndex
	}
	return "", nil
}
