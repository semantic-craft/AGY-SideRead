package mcpapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"agy-sideread/internal/epub"
	"agy-sideread/internal/pdf"
	"agy-sideread/internal/store"
	"agy-sideread/internal/zotero"
)

type CardAnchorInput struct {
	ID            string              `json:"id,omitempty"`
	DocID         string              `json:"docId,omitempty"`
	ChapterHref   string              `json:"chapterHref"`
	Kind          string              `json:"kind"`
	StartBlockID  string              `json:"startBlockId,omitempty"`
	EndBlockID    string              `json:"endBlockId,omitempty"`
	Quote         HighlightQuoteInput `json:"quote,omitempty"`
	PageIndex     int                 `json:"pageIndex,omitempty"`
	PageLabel     string              `json:"pageLabel,omitempty"`
	Rects         [][4]float64        `json:"rects,omitempty"`
	CropAssetHref string              `json:"cropAssetHref,omitempty"`
}

type PinGeometryInput struct {
	Pinned    bool    `json:"pinned,omitempty"`
	Minimized bool    `json:"minimized,omitempty"`
	GlobalPin bool    `json:"globalPin,omitempty"`
	XRatio    float64 `json:"xRatio,omitempty"`
	YRatio    float64 `json:"yRatio,omitempty"`
	Width     int     `json:"width,omitempty"`
	Height    int     `json:"height,omitempty"`
}

type UpsertCardInput struct {
	ID           string            `json:"id,omitempty"`
	DocID        string            `json:"docId,omitempty"`
	ItemKey      string            `json:"itemKey,omitempty"`
	BoardID      string            `json:"boardId,omitempty"`
	GroupID      string            `json:"groupId,omitempty"`
	SortOrder    int               `json:"sortOrder,omitempty"`
	Role         string            `json:"role"`
	Color        string            `json:"color"`
	Title        string            `json:"title,omitempty"`
	BodyMarkdown string            `json:"bodyMarkdown,omitempty"`
	Anchors      []CardAnchorInput `json:"anchors,omitempty"`
	Pin          PinGeometryInput  `json:"pin,omitempty"`
}

type CollapseRangeInput struct {
	ID               string `json:"id,omitempty"`
	ChapterHref      string `json:"chapterHref"`
	FromBlockID      string `json:"fromBlockId"`
	ToBlockID        string `json:"toBlockId"`
	HiddenBlockCount int    `json:"hiddenBlockCount,omitempty"`
}

type DogEarSlotInput struct {
	Slot        int                  `json:"slot"`
	Label       string               `json:"label,omitempty"`
	ChapterHref string               `json:"chapterHref"`
	BlockID     string               `json:"blockId,omitempty"`
	OffsetRatio float64              `json:"offsetRatio,omitempty"`
	Folds       []CollapseRangeInput `json:"folds,omitempty"`
}

type CardGroupInput struct {
	ID        string `json:"id,omitempty"`
	Title     string `json:"title"`
	Color     string `json:"color,omitempty"`
	SortOrder int    `json:"sortOrder,omitempty"`
	Collapsed bool   `json:"collapsed,omitempty"`
}

type SaveReaderStateInput struct {
	DocID            string               `json:"docId"`
	PDFMode          string               `json:"pdfMode,omitempty"`
	ContextWindow    *int                 `json:"contextWindow,omitempty"`
	HighlightSqueeze bool                 `json:"highlightSqueeze,omitempty"`
	Folds            []CollapseRangeInput `json:"folds,omitempty"`
	DogEars          []DogEarSlotInput    `json:"dogEars,omitempty"`
	Groups           []CardGroupInput     `json:"groups,omitempty"`
	UpdatedAt        int64                `json:"updatedAt,omitempty"`
}

type CardOutput struct {
	Card store.ReadingCard `json:"card"`
}

type CardIDInput struct {
	ID string `json:"id"`
}

type ListCardsInput struct {
	DocID               string `json:"docId,omitempty"`
	ChapterHref         string `json:"chapterHref,omitempty"`
	BoardID             string `json:"boardId,omitempty"`
	IncludeGlobalPinned bool   `json:"includeGlobalPinned,omitempty"`
	Limit               int    `json:"limit,omitempty"`
	Offset              int    `json:"offset,omitempty"`
}

type ListCardsOutput struct {
	Cards   []store.ReadingCard `json:"cards"`
	HasMore bool                `json:"hasMore,omitempty"`
}

func cardItemKey(book zotero.BookItem, key string) (string, error) {
	if key == "" {
		return book.ItemKey(), nil
	}
	if key != book.ParentItemKey && key != book.AttachmentKey {
		return "", fmt.Errorf("%w: card itemKey does not belong to this document", ErrInvalidInput)
	}
	return key, nil
}

func (a *App) upsertCard(ctx context.Context, in UpsertCardInput) (CardOutput, error) {
	if store.IsReadOnlyCardID(in.ID) {
		return CardOutput{}, fmt.Errorf("%w: zotero-readonly annotations cannot be modified", ErrPolicyDenied)
	}
	payload, err := json.Marshal(in)
	if err != nil {
		return CardOutput{}, err
	}
	if len(payload) > 32<<10 {
		return CardOutput{}, fmt.Errorf("%w: card exceeds the 32 KiB per-card size limit", ErrInvalidInput)
	}
	book, err := a.lookup(ctx, in.DocID)
	if err != nil {
		return CardOutput{}, err
	}
	in.ItemKey, err = cardItemKey(book, in.ItemKey)
	if err != nil {
		return CardOutput{}, err
	}
	anchors := make([]store.CardAnchor, len(in.Anchors))
	for i, anc := range in.Anchors {
		if anc.DocID != "" && anc.DocID != book.DocID {
			if _, err := a.lookup(ctx, anc.DocID); err != nil {
				return CardOutput{}, err
			}
		}
		anchors[i] = store.CardAnchor{
			ID:            anc.ID,
			DocID:         anc.DocID,
			ChapterHref:   anc.ChapterHref,
			Kind:          anc.Kind,
			StartBlockID:  anc.StartBlockID,
			EndBlockID:    anc.EndBlockID,
			Quote:         store.TextQuote(anc.Quote),
			PageIndex:     anc.PageIndex,
			PageLabel:     anc.PageLabel,
			Rects:         anc.Rects,
			CropAssetHref: anc.CropAssetHref,
		}
	}
	card, err := a.store.UpsertCard(ctx, store.ReadingCard{
		ID:           in.ID,
		DocID:        book.DocID,
		ItemKey:      in.ItemKey,
		BoardID:      in.BoardID,
		GroupID:      in.GroupID,
		SortOrder:    in.SortOrder,
		Role:         in.Role,
		Color:        in.Color,
		Title:        in.Title,
		BodyMarkdown: in.BodyMarkdown,
		Anchors:      anchors,
		Pin:          store.PinGeometry(in.Pin),
	})
	return CardOutput{Card: card}, mapErr(err)
}

func (a *App) deleteCard(ctx context.Context, in CardIDInput) (OKOutput, error) {
	if in.ID == "" {
		return OKOutput{}, fmt.Errorf("%w: card ID is required", ErrInvalidInput)
	}
	if store.IsReadOnlyCardID(in.ID) {
		return OKOutput{}, fmt.Errorf("%w: zotero-readonly annotations cannot be deleted", ErrPolicyDenied)
	}
	err := a.store.DeleteCard(ctx, in.ID)
	return OKOutput{OK: err == nil}, err
}

func (a *App) listCards(ctx context.Context, in ListCardsInput) (ListCardsOutput, error) {
	if in.Limit < 0 || in.Offset < 0 {
		return ListCardsOutput{}, fmt.Errorf("%w: limit and offset must be nonnegative", ErrInvalidInput)
	}
	cards, err := a.collectCards(ctx, store.CardsFilter{
		DocID:               in.DocID,
		ChapterHref:         in.ChapterHref,
		BoardID:             in.BoardID,
		IncludeGlobalPinned: in.IncludeGlobalPinned,
	})
	if err != nil {
		return ListCardsOutput{}, err
	}
	page, hasMore := paginateItems(cards, in.Offset, in.Limit, (512<<10)-len(`{"cards":[],"hasMore":true}`))
	return ListCardsOutput{Cards: page, HasMore: hasMore}, nil
}

func convertFoldsInput(in []CollapseRangeInput) []store.CollapseRange {
	out := make([]store.CollapseRange, len(in))
	for i, f := range in {
		out[i] = store.CollapseRange(f)
	}
	return out
}

func convertDogEarsInput(in []DogEarSlotInput) []store.DogEarSlot {
	out := make([]store.DogEarSlot, len(in))
	for i, d := range in {
		out[i] = store.DogEarSlot{
			Slot:        d.Slot,
			Label:       d.Label,
			ChapterHref: d.ChapterHref,
			BlockID:     d.BlockID,
			OffsetRatio: d.OffsetRatio,
			Folds:       convertFoldsInput(d.Folds),
		}
	}
	return out
}

func convertGroupsInput(in []CardGroupInput) []store.CardGroup {
	out := make([]store.CardGroup, len(in))
	for i, g := range in {
		out[i] = store.CardGroup(g)
	}
	return out
}

func (a *App) saveReaderState(ctx context.Context, in SaveReaderStateInput) (OKOutput, error) {
	payload, err := json.Marshal(in)
	if err != nil {
		return OKOutput{}, err
	}
	if len(payload) > 64<<10 {
		return OKOutput{}, fmt.Errorf("%w: reader state exceeds the 64 KiB limit", ErrInvalidInput)
	}
	if _, err := a.lookup(ctx, in.DocID); err != nil {
		return OKOutput{}, err
	}
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	ctxWin := 2
	if in.ContextWindow != nil {
		ctxWin = *in.ContextWindow
	}
	err = a.store.SaveReaderState(ctx, store.DocReaderState{
		DocID:            in.DocID,
		PDFMode:          in.PDFMode,
		ContextWindow:    ctxWin,
		HighlightSqueeze: in.HighlightSqueeze,
		Folds:            convertFoldsInput(in.Folds),
		DogEars:          convertDogEarsInput(in.DogEars),
		Groups:           convertGroupsInput(in.Groups),
		UpdatedAt:        in.UpdatedAt,
	})
	return OKOutput{OK: err == nil}, mapErr(err)
}

func (a *App) totalCardCount(ctx context.Context, book zotero.BookItem) (int, error) {
	local, err := a.store.CardCount(ctx, book.DocID)
	if err != nil {
		return 0, err
	}
	zoteroCards, err := a.zoteroAnnotationCards(ctx, book, "", "")
	if err != nil {
		return local, nil
	}
	return local + len(zoteroCards), nil
}

func (a *App) collectCards(ctx context.Context, f store.CardsFilter) ([]store.ReadingCard, error) {
	local, err := a.store.Cards(ctx, f)
	if err != nil {
		return nil, err
	}
	targetID := f.DocID
	if targetID == "" && strings.HasPrefix(f.BoardID, "zotero:") {
		targetID = f.BoardID
	}
	if !strings.HasPrefix(targetID, "zotero:") {
		return local, nil
	}
	book, err := a.lookup(ctx, targetID)
	if err != nil || book.Kind != "pdf" {
		return local, nil
	}
	roCards, err := a.zoteroAnnotationCards(ctx, book, f.ChapterHref, f.BoardID)
	if err != nil || len(roCards) == 0 {
		return local, nil
	}
	out := make([]store.ReadingCard, 0, len(roCards)+len(local))
	out = append(out, roCards...)
	out = append(out, local...)
	return out, nil
}

func (a *App) zoteroAnnotationCards(ctx context.Context, book zotero.BookItem, chapterHref, boardID string) ([]store.ReadingCard, error) {
	if book.Kind != "pdf" || !strings.HasPrefix(book.DocID, "zotero:") || book.AttachmentKey == "" {
		return nil, nil
	}
	if boardID != "" && boardID != book.DocID {
		return nil, nil
	}
	anns, err := a.library.Annotations(ctx, book.AttachmentKey)
	if err != nil || len(anns) == 0 {
		return nil, err
	}
	var pages []pdf.PageMeta
	if info, err := a.pdfs.Info(ctx, book.SourcePath); err == nil {
		pages = info.Pages
	}
	cards := make([]store.ReadingCard, 0, len(anns))
	for i, ann := range anns {
		pageIdx := max(0, ann.PageIndex)
		if len(pages) > 0 && pageIdx >= len(pages) {
			pageIdx = len(pages) - 1
		}
		href := pdf.PageHref(pageIdx)
		if chapterHref != "" && href != chapterHref {
			continue
		}
		w, h := 612.0, 792.0
		pageLabel := ann.PageLabel
		if pageIdx < len(pages) {
			if pages[pageIdx].WidthPt > 0 && pages[pageIdx].HeightPt > 0 {
				w, h = pages[pageIdx].WidthPt, pages[pageIdx].HeightPt
			}
			if pageLabel == "" {
				pageLabel = pages[pageIdx].PageLabel
			}
		}
		if pageLabel == "" {
			pageLabel = fmt.Sprintf("%d", pageIdx+1)
		}

		normRects := make([][4]float64, 0, len(ann.Rects))
		ux0, uy0, ux1, uy1 := 1.0, 1.0, 0.0, 0.0
		for _, r := range ann.Rects {
			nr := convertZoteroPDFRect(r, w, h)
			normRects = append(normRects, nr)
			ux0, uy0 = min(ux0, nr[0]), min(uy0, nr[1])
			ux1, uy1 = max(ux1, nr[2]), max(uy1, nr[3])
		}
		role := "highlight"
		var cropHref string
		if ann.Type == 3 {
			role = "excerpt"
			if len(normRects) > 0 && ux0 < ux1 && uy0 < uy1 {
				cropHref = fmt.Sprintf("pdf:crop:%d:%.4f,%.4f,%.4f,%.4f", pageIdx, ux0, uy0, ux1, uy1)
			}
		} else if strings.TrimSpace(ann.Text) == "" && strings.TrimSpace(ann.Comment) != "" {
			role = "excerpt"
		}

		cardID := "zotero-ann:" + ann.Key
		cards = append(cards, store.ReadingCard{
			ID:           cardID,
			DocID:        book.DocID,
			ItemKey:      book.ItemKey(),
			BoardID:      book.DocID,
			SortOrder:    i,
			Role:         role,
			Color:        ann.Color,
			BodyMarkdown: ann.Comment,
			SourceOrigin: "zotero-readonly",
			Anchors: []store.CardAnchor{{
				ID:            cardID + ":0",
				DocID:         book.DocID,
				ChapterHref:   href,
				Kind:          "pdf-rect",
				Quote:         store.TextQuote{Exact: ann.Text},
				PageIndex:     pageIdx,
				PageLabel:     pageLabel,
				Rects:         normRects,
				CropAssetHref: cropHref,
			}},
		})
	}
	return cards, nil
}

func convertZoteroPDFRect(r [4]float64, widthPt, heightPt float64) [4]float64 {
	left, right := min(r[0], r[2]), max(r[0], r[2])
	bottom, top := min(r[1], r[3]), max(r[1], r[3])
	clamp := func(v float64) float64 {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0
		}
		return min(1, max(0, v))
	}
	x0 := clamp(left / widthPt)
	y0 := clamp(1.0 - top/heightPt)
	x1 := clamp(right / widthPt)
	y1 := clamp(1.0 - bottom/heightPt)
	if x1 <= x0 {
		if x0+0.002 <= 1 {
			x1 = x0 + 0.002
		} else {
			x0 = max(0, x1-0.002)
		}
	}
	if y1 <= y0 {
		if y0+0.002 <= 1 {
			y1 = y0 + 0.002
		} else {
			y0 = max(0, y1-0.002)
		}
	}
	return [4]float64{
		math.Round(x0*10000) / 10000,
		math.Round(y0*10000) / 10000,
		math.Round(x1*10000) / 10000,
		math.Round(y1*10000) / 10000,
	}
}

func (a *App) inlineAnnotations(ctx context.Context, chapter *epub.ChapterContent, base any) error {
	highlights, err := a.store.Highlights(ctx, chapter.DocID, chapter.ChapterHref)
	if err != nil {
		return err
	}
	cards, err := a.collectCards(ctx, store.CardsFilter{
		DocID:               chapter.DocID,
		ChapterHref:         chapter.ChapterHref,
		IncludeGlobalPinned: true,
	})
	if err != nil {
		return err
	}
	if len(highlights) == 0 && len(cards) == 0 {
		return nil
	}
	payload, err := json.Marshal(base)
	if err != nil {
		return err
	}
	avail := max(0, maxPayload-len(payload)-(16<<10))
	hlBudget := min(256<<10, avail)
	if len(highlights) > 0 && len(cards) > 0 {
		hlBudget = min(192<<10, avail/2)
	}
	if len(highlights) > 0 {
		nh := fitItems(highlights, hlBudget)
		chapter.Highlights = highlights[:nh]
		chapter.HighlightsTruncated = nh < len(highlights)
		if used, err := json.Marshal(chapter.Highlights); err == nil {
			avail = max(0, avail-len(used))
		}
	}
	if len(cards) > 0 {
		nc := fitItems(cards, min(256<<10, avail))
		chapter.Cards = cards[:nc]
		chapter.CardsTruncated = nc < len(cards)
	}
	return nil
}

func (a *App) buildCardsContext(ctx context.Context, in BuildContextInput) (BuildContextOutput, error) {
	var out BuildContextOutput
	book, err := a.lookup(ctx, in.DocID)
	if err != nil {
		return out, err
	}
	if err := a.checkBookPolicy(book); err != nil {
		return out, err
	}
	if book.Kind == "markdown" {
		doc, _, err := a.chapter(ctx, book, "", nil)
		if errors.Is(err, ErrPolicyDenied) {
			return out, err
		}
		if err == nil && doc.Title != "" {
			book.Title = doc.Title
		}
	}
	state, err := a.store.ReaderState(ctx, book.DocID)
	if err != nil {
		return out, err
	}
	all, err := a.collectCards(ctx, store.CardsFilter{
		DocID:               book.DocID,
		IncludeGlobalPinned: len(in.CardIDs) > 0,
	})
	if err != nil {
		return out, err
	}

	var selected []store.ReadingCard
	if len(in.CardIDs) > 0 {
		byID := make(map[string]store.ReadingCard, len(all))
		for _, c := range all {
			byID[c.ID] = c
		}
		seen := make(map[string]bool, len(in.CardIDs))
		for _, id := range in.CardIDs {
			if seen[id] {
				continue
			}
			if c, ok := byID[id]; ok {
				seen[id] = true
				selected = append(selected, c)
			}
		}
	} else {
		selected = all
	}
	if len(selected) == 0 {
		return out, fmt.Errorf("%w: cards context requires at least one card", ErrInvalidInput)
	}

	groupIndex := map[string]store.CardGroup{}
	groupRank := map[string]int{}
	orderedGroups := slices.Clone(state.Groups)
	slices.SortFunc(orderedGroups, func(a, b store.CardGroup) int {
		if a.SortOrder != b.SortOrder {
			return a.SortOrder - b.SortOrder
		}
		return strings.Compare(a.ID, b.ID)
	})
	for idx, g := range orderedGroups {
		groupIndex[g.ID] = g
		groupRank[g.ID] = idx
	}

	slices.SortStableFunc(selected, func(a, b store.ReadingCard) int {
		ra, oka := groupRank[a.GroupID]
		if !oka {
			ra = len(orderedGroups)
		}
		rb, okb := groupRank[b.GroupID]
		if !okb {
			rb = len(orderedGroups)
		}
		if ra != rb {
			return ra - rb
		}
		if a.SortOrder != b.SortOrder {
			return a.SortOrder - b.SortOrder
		}
		if a.CreatedAt != b.CreatedAt {
			if a.CreatedAt < b.CreatedAt {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})

	var b strings.Builder
	writeBookHeader(&b, book)
	fmt.Fprintf(&b, "\n- Active Reading Cards: %d", len(selected))

	const maxOutlineBytes = 512 << 10
	currentGroup := "\x00"
	hasGroups := false
	for _, c := range selected {
		if _, ok := groupIndex[c.GroupID]; ok {
			hasGroups = true
			break
		}
	}

	for _, c := range selected {
		if b.Len() > maxOutlineBytes {
			b.WriteString("\n\n…")
			break
		}
		gid := c.GroupID
		if _, ok := groupIndex[gid]; !ok {
			gid = ""
		}
		if hasGroups && gid != currentGroup {
			currentGroup = gid
			if g, ok := groupIndex[gid]; ok {
				title := strings.TrimSpace(g.Title)
				if title == "" {
					title = fmt.Sprintf("Group %d", groupRank[gid]+1)
				}
				fmt.Fprintf(&b, "\n\n### %s", markdownLabel(title))
			} else {
				b.WriteString("\n\n### Ungrouped")
			}
		}

		b.WriteString("\n\n- **[")
		b.WriteString(markdownLabel(c.Role))
		b.WriteString("]**")
		if strings.TrimSpace(c.Title) != "" {
			b.WriteByte(' ')
			b.WriteString(markdownLabel(c.Title))
		}
		if c.SourceOrigin == "zotero-readonly" {
			b.WriteString(" _(Zotero)_")
		}
		for _, anc := range c.Anchors {
			loc := a.formatAnchorCitation(anc)
			fmt.Fprintf(&b, "\n  - Source: %s", loc)
			if q := strings.TrimSpace(anc.Quote.Exact); q != "" {
				b.WriteByte('\n')
				writePrefixedBlockquote(&b, "    ", q)
			}
		}
		if body := strings.TrimSpace(c.BodyMarkdown); body != "" {
			b.WriteString("\n  - Note:\n")
			writePrefixedBlockquote(&b, "    ", body)
		}
	}

	if note := strings.TrimSpace(in.Note); note != "" {
		b.WriteString("\n\nNote:\n")
		writeBlockquote(&b, note)
	}
	pill := fmt.Sprintf("%s (%d cards)", book.Title, len(selected))
	return BuildContextOutput{
		PillLabel:    pill,
		MarkdownText: b.String(),
		ContentTrust: ContentTrustUntrustedDocument,
	}, nil
}

func (a *App) formatAnchorCitation(anc store.CardAnchor) string {
	var parts []string
	if anc.PageLabel != "" {
		parts = append(parts, "Page "+markdownLabel(anc.PageLabel))
	} else if anc.ChapterHref != "" {
		parts = append(parts, codeSpan(anc.ChapterHref))
	}
	if anc.ChapterHref != "" && anc.PageLabel != "" {
		parts = append(parts, codeSpan(anc.ChapterHref))
	}
	if anc.StartBlockID != "" {
		if anc.EndBlockID != "" && anc.EndBlockID != anc.StartBlockID {
			parts = append(parts, fmt.Sprintf("Blocks %s–%s", codeSpan(anc.StartBlockID), codeSpan(anc.EndBlockID)))
		} else {
			parts = append(parts, "Block "+codeSpan(anc.StartBlockID))
		}
	}
	if anc.CropAssetHref != "" {
		parts = append(parts, "Excerpt "+codeSpan(anc.CropAssetHref))
	}
	if len(parts) == 0 {
		return codeSpan(anc.DocID)
	}
	return strings.Join(parts, " · ")
}
