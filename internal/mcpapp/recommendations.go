package mcpapp

import (
	"context"
	"slices"
	"strings"

	"agy-sideread/internal/store"
	"agy-sideread/internal/zotero"
)

type RecommendationItemInput struct {
	ID        string `json:"id,omitempty"`
	Kind      string `json:"kind"`
	Title     string `json:"title,omitempty"`
	Authors   string `json:"authors,omitempty"`
	Year      string `json:"year,omitempty"`
	Reason    string `json:"reason"`
	Badge     string `json:"badge,omitempty"`
	ZoteroKey string `json:"zoteroKey,omitempty"`
	DocID     string `json:"docId,omitempty"`
	BookKind  string `json:"bookKind,omitempty"`
	DOI       string `json:"doi,omitempty"`
	URL       string `json:"url,omitempty"`
	Source    string `json:"source,omitempty"`
}

type SetRecommendationsInput struct {
	ProjectLabel string                    `json:"projectLabel,omitempty"`
	Summary      string                    `json:"summary,omitempty"`
	Items        []RecommendationItemInput `json:"items,omitempty"`
	Clear        bool                      `json:"clear,omitempty"`
}

type SetRecommendationsOutput struct {
	Cleared         bool                     `json:"cleared"`
	Recommendations *store.RecommendationSet `json:"recommendations,omitempty"`
}

func (a *App) setRecommendations(ctx context.Context, in SetRecommendationsInput) (SetRecommendationsOutput, error) {
	if in.Clear || len(in.Items) == 0 {
		if err := a.store.ClearRecommendations(ctx); err != nil {
			return SetRecommendationsOutput{}, err
		}
		return SetRecommendationsOutput{Cleared: true}, nil
	}

	items := make([]store.RecommendationItem, len(in.Items))
	for i, item := range in.Items {
		items[i] = store.RecommendationItem(item)
	}
	var catalog *zotero.Catalog
	zoteroLoaded := false
	hasLibrary := slices.ContainsFunc(items, func(item store.RecommendationItem) bool {
		return strings.TrimSpace(item.Kind) == store.RecommendationKindLibrary
	})
	if hasLibrary {
		loaded, err := a.library.Load(ctx)
		if err == nil && loaded != nil {
			catalog = loaded
			zoteroLoaded = true
		}
	}

	for i := range items {
		if strings.TrimSpace(items[i].Kind) != store.RecommendationKindLibrary {
			continue
		}
		a.resolveLibraryRecommendation(ctx, &items[i], catalog, zoteroLoaded)
	}

	saved, err := a.store.SaveRecommendations(ctx, store.RecommendationSet{
		ProjectLabel: in.ProjectLabel,
		Summary:      in.Summary,
		Items:        items,
	})
	if err != nil {
		return SetRecommendationsOutput{}, err
	}
	return SetRecommendationsOutput{Cleared: false, Recommendations: &saved}, nil
}

func (a *App) resolveLibraryRecommendation(ctx context.Context, item *store.RecommendationItem, catalog *zotero.Catalog, zoteroLoaded bool) {
	zkey := strings.TrimSpace(item.ZoteroKey)
	docID := strings.TrimSpace(item.DocID)

	if zkey != "" {
		if !zoteroLoaded {
			return
		}
		if book, ok := lookupRecommendedBook(catalog, zkey, docID); ok {
			applyResolvedBook(item, book)
		} else {
			item.DocID = ""
			item.BookKind = ""
		}
		return
	}

	if strings.HasPrefix(docID, "md:") || strings.HasPrefix(docID, "pdf:") {
		if doc, err := a.store.Document(ctx, docID); err == nil {
			item.DocID = doc.DocID
			item.BookKind = doc.Kind
			if strings.TrimSpace(item.Title) == "" {
				item.Title = doc.Title
			}
			if strings.TrimSpace(item.Authors) == "" {
				item.Authors = doc.Authors
			}
		}
		return
	}

	if docID != "" && zoteroLoaded {
		if book, ok := catalog.Lookup(docID); ok {
			applyResolvedBook(item, book)
		}
	}
}

func lookupRecommendedBook(catalog *zotero.Catalog, zoteroKey, docID string) (zotero.BookItem, bool) {
	if strings.HasPrefix(docID, "zotero:") {
		trimmedKey := strings.TrimPrefix(zoteroKey, "zotero:")
		if book, ok := catalog.Lookup(docID); ok && (book.AttachmentKey == trimmedKey || book.ParentItemKey == trimmedKey) {
			return book, true
		}
	}
	return catalog.Lookup(zoteroKey)
}

func applyResolvedBook(item *store.RecommendationItem, book zotero.BookItem) {
	item.DocID = book.DocID
	item.BookKind = book.Kind
	if strings.TrimSpace(item.Title) == "" {
		item.Title = book.Title
	}
	if strings.TrimSpace(item.Authors) == "" {
		item.Authors = book.Authors
	}
}

func (a *App) clearRecommendations(ctx context.Context, _ struct{}) (OKOutput, error) {
	if err := a.store.ClearRecommendations(ctx); err != nil {
		return OKOutput{}, err
	}
	return OKOutput{OK: true}, nil
}
