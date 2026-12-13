package store

import (
	"context"
	"math"
	"strings"
	"testing"
)

func TestWALPersistence(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	var journal string
	if err := s.db.QueryRow("PRAGMA journal_mode").Scan(&journal); err != nil || journal != "wal" {
		t.Fatalf("journal mode %q: %v", journal, err)
	}
	prefs, err := s.Prefs(ctx)
	if err != nil || prefs != (ReaderPrefs{"serif", 15, 1.82, "host"}) {
		t.Fatalf("default prefs: %+v %v", prefs, err)
	}
	prefs.ThemeMode = "dark"
	if err := s.SavePrefs(ctx, prefs); err != nil {
		t.Fatal(err)
	}
	if err := s.TouchDoc(ctx, RecentDoc{DocID: "md:a", Kind: "markdown", Title: "A", SourcePath: "/notes.md"}); err != nil {
		t.Fatal(err)
	}
	progress := ReadingProgress{DocID: "md:a", ChapterHref: "document.md", BlockID: "b1", OffsetRatio: .4, Percent: 40}
	if err := s.SaveProgress(ctx, progress); err != nil {
		t.Fatal(err)
	}
	h, err := s.UpsertHighlight(ctx, Highlight{DocID: "md:a", ChapterHref: "document.md", BlockID: "b1", Color: "sage", Quote: TextQuote{Exact: "法理学"}})
	if err != nil || h.ID == "" {
		t.Fatalf("highlight: %+v %v", h, err)
	}
	h.Note = "annotation"
	if h2, err := s.UpsertHighlight(ctx, h); err != nil || h2.CreatedAt != h.CreatedAt {
		t.Fatalf("update: %+v %v", h2, err)
	}
	original, err := s.Progress(ctx, "md:a")
	if err != nil || original.UpdatedAt == 0 {
		t.Fatalf("saved progress: %+v %v", original, err)
	}
	older := progress
	older.Percent = 10
	older.UpdatedAt = original.UpdatedAt - 1
	if err := s.SaveProgress(ctx, older); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveCover(ctx, "md:a", SourceStamp{42, 100}, "data:image/jpeg;base64,thumb"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Progress(ctx, "md:a")
	if err != nil || got.BlockID != "b1" || got.Percent != 40 || got.OffsetRatio != .4 {
		t.Fatalf("restored progress: %+v %v", got, err)
	}
	recent, err := s.Recent(ctx)
	if err != nil || len(recent) != 1 || recent[0].SourcePath != "/notes.md" || recent[0].LastOpenedAt == 0 {
		t.Fatalf("recent docs: %+v %v", recent, err)
	}
	savedPrefs, err := s.Prefs(ctx)
	if err != nil || savedPrefs != prefs {
		t.Fatalf("restored prefs: %+v %v", savedPrefs, err)
	}
	highlights, err := s.Highlights(ctx, "md:a", "document.md")
	if err != nil || len(highlights) != 1 || highlights[0].Note != "annotation" || highlights[0].Quote.Exact != "法理学" {
		t.Fatalf("restored highlights: %+v %v", highlights, err)
	}
	if err := s.DeleteHighlight(ctx, h.ID); err != nil {
		t.Fatal(err)
	}
	if highlights, err = s.Highlights(ctx, "md:a", ""); err != nil || len(highlights) != 0 {
		t.Fatalf("deleted highlights: %+v %v", highlights, err)
	}
	if uri, found, err := s.Cover(ctx, "md:a", SourceStamp{42, 100}); err != nil || !found || uri == "" {
		t.Fatalf("cached cover: %q %v %v", uri, found, err)
	}
	if _, found, err := s.Cover(ctx, "md:a", SourceStamp{43, 100}); err != nil || found {
		t.Fatalf("stale cover: %v %v", found, err)
	}
}

func TestSearchLiteralAndScoped(t *testing.T) {
	ctx := context.Background()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	stamp := SourceStamp{1, 100}
	first := IndexedChapter{"a.xhtml", "First", []BlockText{{"b0", "混合：法理学与Pragmatic Programmer 100% \"quoted\" and foo_bar"}}}
	second := IndexedChapter{"b.xhtml", "Second", []BlockText{{"b0", "Pragmatic again"}}}
	if err := s.IndexChapter(ctx, "zotero:a", stamp, first); err != nil {
		t.Fatal(err)
	}
	if indexed, err := s.BookIndexed(ctx, "zotero:a", stamp); err != nil || indexed {
		t.Fatalf("partial index: %v %v", indexed, err)
	}
	if err := s.IndexBook(ctx, "zotero:a", stamp, []IndexedChapter{first, second}); err != nil {
		t.Fatal(err)
	}
	if indexed, err := s.BookIndexed(ctx, "zotero:a", stamp); err != nil || !indexed {
		t.Fatalf("full index: %v %v", indexed, err)
	}
	for _, c := range []struct {
		query, chapter string
		count          int
	}{
		{"法理学", "", 1}, {"法理", "", 1}, {"agmatic", "", 2}, {"Pragmatic", "b.xhtml", 1},
		{`"quoted"`, "", 1}, {"a OR b", "", 0}, {"0%", "", 1}, {"_%", "", 0}, {"_b", "", 1},
	} {
		matches, _, err := s.Search(ctx, "zotero:a", c.chapter, c.query)
		if err != nil || len(matches) != c.count {
			t.Errorf("%q in %q: %v %v", c.query, c.chapter, matches, err)
		} else if len(matches) > 0 && (matches[0].BlockID != "b0" || matches[0].Snippet == "") {
			t.Errorf("invalid search result: %+v", matches[0])
		}
	}
	if err := s.IndexChapter(ctx, "zotero:a", SourceStamp{2, 100}, IndexedChapter{"a.xhtml", "First", []BlockText{{"b0", "new text"}}}); err != nil {
		t.Fatal(err)
	}
	if matches, _, err := s.Search(ctx, "zotero:a", "", "Pragmatic"); err != nil || len(matches) != 0 {
		t.Fatalf("stale index results: %v %v", matches, err)
	}
}

func TestValidationBoundariesAndCrossDocIsolation(t *testing.T) {
	ctx := context.Background()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	baseProgress := ReadingProgress{DocID: "md:a", ChapterHref: "document.md", BlockID: "b1", OffsetRatio: 0.5, Percent: 50}
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		p := baseProgress
		p.OffsetRatio = bad
		if err := s.SaveProgress(ctx, p); err == nil {
			t.Errorf("SaveProgress accepted OffsetRatio=%v", bad)
		}
		p = baseProgress
		p.Percent = bad
		if err := s.SaveProgress(ctx, p); err == nil {
			t.Errorf("SaveProgress accepted Percent=%v", bad)
		}
	}

	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		prefs := ReaderPrefs{FontFamily: "serif", FontSize: 15, LineHeight: bad, ThemeMode: "host"}
		if err := s.SavePrefs(ctx, prefs); err == nil {
			t.Errorf("SavePrefs accepted LineHeight=%v", bad)
		}
	}

	orig, err := s.UpsertHighlight(ctx, Highlight{
		DocID: "md:a", ChapterHref: "document.md", BlockID: "b1",
		Quote: TextQuote{Exact: "original"}, Color: "amber", Note: "keep",
	})
	if err != nil {
		t.Fatal(err)
	}
	hijack := orig
	hijack.DocID = "md:b"
	hijack.Quote = TextQuote{Exact: "tampered"}
	hijack.Note = "overwritten"
	if _, err := s.UpsertHighlight(ctx, hijack); err == nil {
		t.Fatal("UpsertHighlight accepted cross-document highlight ID update")
	}
	got, err := s.Highlights(ctx, "md:a", "")
	if err != nil || len(got) != 1 || got[0] != orig {
		t.Fatalf("original highlight altered: %+v %v (want %+v)", got, err, orig)
	}
	other, err := s.Highlights(ctx, "md:b", "")
	if err != nil || len(other) != 0 {
		t.Fatalf("unexpected highlight on second doc: %+v %v", other, err)
	}
}

func TestCardsMigrationSyncAndReaderState(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO highlights VALUES('legacy-1','md:legacy','ITEM1','document.md','b2','Legacy quote','pre ',' suf','amber','Legacy note',1000,1005)`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	migrated, err := s.Cards(ctx, CardsFilter{DocID: "md:legacy"})
	if err != nil || len(migrated) != 1 || migrated[0].ID != "legacy-1" || migrated[0].BodyMarkdown != "Legacy note" ||
		len(migrated[0].Anchors) != 1 || migrated[0].Anchors[0].Quote.Exact != "Legacy quote" {
		t.Fatalf("migrated cards: %+v %v", migrated, err)
	}

	hl, err := s.UpsertHighlight(ctx, Highlight{
		DocID: "md:sync", ChapterHref: "document.md", BlockID: "b0",
		Quote: TextQuote{Exact: "Synced highlight"}, Color: "sage", Note: "initial",
	})
	if err != nil {
		t.Fatal(err)
	}
	cards, err := s.Cards(ctx, CardsFilter{DocID: "md:sync", ChapterHref: "document.md"})
	if err != nil || len(cards) != 1 || cards[0].ID != hl.ID || cards[0].Color != "sage" {
		t.Fatalf("highlight not synced to card: %+v %v", cards, err)
	}

	cardUpdate := cards[0]
	cardUpdate.Title = "Synthesized claim"
	cardUpdate.BodyMarkdown = "Updated from card"
	cardUpdate.Color = "rose"
	cardUpdate.Pin = PinGeometry{Pinned: true, GlobalPin: true, XRatio: 1.5, YRatio: -0.2, Width: 50, Height: 1200}
	cardUpdate.Anchors = append(cardUpdate.Anchors, CardAnchor{
		DocID: "pdf:other", ChapterHref: "page:2", Kind: "pdf-rect", PageIndex: 1, PageLabel: "2",
		Rects: [][4]float64{{0.1, 0.2, 0.8, 0.35}}, CropAssetHref: "pdf:crop:1:0.1000,0.2000,0.8000,0.3500",
	})
	savedCard, err := s.UpsertCard(ctx, cardUpdate)
	if err != nil {
		t.Fatal(err)
	}
	if savedCard.Pin.XRatio != 1 || savedCard.Pin.YRatio != 0 || savedCard.Pin.Width != 120 || savedCard.Pin.Height != 960 {
		t.Fatalf("pin clamping failed: %+v", savedCard.Pin)
	}
	syncedHL, err := s.Highlights(ctx, "md:sync", "document.md")
	if err != nil || len(syncedHL) != 1 || syncedHL[0].Note != "Updated from card" || syncedHL[0].Color != "rose" {
		t.Fatalf("card not synced back to highlight: %+v %v", syncedHL, err)
	}

	byOtherDoc, err := s.Cards(ctx, CardsFilter{DocID: "pdf:other", ChapterHref: "page:2"})
	if err != nil || len(byOtherDoc) != 1 || byOtherDoc[0].ID != savedCard.ID {
		t.Fatalf("multi-anchor cross-doc lookup failed: %+v %v", byOtherDoc, err)
	}
	globalCards, err := s.Cards(ctx, CardsFilter{DocID: "epub:unrelated", ChapterHref: "ch1.xhtml", IncludeGlobalPinned: true})
	if err != nil || len(globalCards) != 1 || globalCards[0].ID != savedCard.ID {
		t.Fatalf("IncludeGlobalPinned failed: %+v %v", globalCards, err)
	}

	synth, err := s.UpsertCard(ctx, ReadingCard{
		DocID: "md:sync", Role: "synthesis", Color: "sky", Title: "Unanchored thought", BodyMarkdown: "Pure note",
	})
	if err != nil || len(synth.Anchors) != 0 {
		t.Fatalf("0-anchor synthesis failed: %+v %v", synth, err)
	}
	if _, err := s.UpsertCard(ctx, ReadingCard{DocID: "md:sync", Role: "highlight", Color: "amber"}); err == nil {
		t.Fatal("accepted 0-anchor highlight card")
	}
	if _, err := s.UpsertCard(ctx, ReadingCard{ID: "zotero-ann:ABC", DocID: "md:sync", Role: "synthesis", Color: "amber"}); err == nil {
		t.Fatal("accepted zotero-readonly card ID mutation")
	}
	if err := s.DeleteCard(ctx, "zotero-ann:ABC"); err == nil {
		t.Fatal("accepted zotero-readonly card deletion")
	}

	if err := s.DeleteCard(ctx, savedCard.ID); err != nil {
		t.Fatal(err)
	}
	var anchorRows int
	if err := s.db.QueryRow("SELECT count(*) FROM card_anchors WHERE card_id=?", savedCard.ID).Scan(&anchorRows); err != nil || anchorRows != 0 {
		t.Fatalf("expected ON DELETE CASCADE to remove anchors, got %d (%v)", anchorRows, err)
	}
	if remHL, err := s.Highlights(ctx, "md:sync", ""); err != nil || len(remHL) != 0 {
		t.Fatalf("DeleteCard did not remove synced highlight: %+v %v", remHL, err)
	}

	defState, err := s.ReaderState(ctx, "pdf:doc1")
	if err != nil || defState.PDFMode != "page" || defState.ContextWindow != 2 || len(defState.Folds) != 0 {
		t.Fatalf("default reader state: %+v %v", defState, err)
	}
	stateIn := DocReaderState{
		DocID:            "pdf:doc1",
		PDFMode:          "split",
		ContextWindow:    1,
		HighlightSqueeze: true,
		Folds:            []CollapseRange{{ChapterHref: "page:1", FromBlockID: "b1", ToBlockID: "b5", HiddenBlockCount: 5}},
		DogEars:          []DogEarSlot{{Slot: 1, Label: "Compare", ChapterHref: "page:3", BlockID: "b2", OffsetRatio: 0.4}},
		Groups:           []CardGroup{{ID: "g1", Title: "Core Argument", Color: "amber", SortOrder: 1}},
		UpdatedAt:        5000,
	}
	if err := s.SaveReaderState(ctx, stateIn); err != nil {
		t.Fatal(err)
	}
	stale := stateIn
	stale.PDFMode = "reflow"
	stale.UpdatedAt = 4999
	if err := s.SaveReaderState(ctx, stale); err != nil {
		t.Fatal(err)
	}
	gotState, err := s.ReaderState(ctx, "pdf:doc1")
	if err != nil || gotState.PDFMode != "split" || !gotState.HighlightSqueeze || len(gotState.Folds) != 1 ||
		len(gotState.DogEars) != 1 || len(gotState.Groups) != 1 || gotState.Folds[0].ID == "" {
		t.Fatalf("persisted reader state: %+v %v", gotState, err)
	}
}

func TestRecommendationsStore(t *testing.T) {
	ctx := context.Background()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if got, err := s.Recommendations(ctx); err != nil || got != nil {
		t.Fatalf("expected absent recommendations, got %+v %v", got, err)
	}

	saved, err := s.SaveRecommendations(ctx, RecommendationSet{
		ProjectLabel: "论文 19",
		Summary:      "AI 交互开发与软件著作权",
		Items: []RecommendationItem{
			{
				Kind:      RecommendationKindLibrary,
				Title:     "Code Without Copyright",
				Authors:   "Maitra",
				Year:      "2026",
				Reason:    "核心比较法文献",
				Badge:     "书库新发现",
				ZoteroKey: "PQ9G5JUI",
				DocID:     "zotero:PQ9G5JUI",
				BookKind:  "pdf",
			},
			{
				ID:       "rec-1",
				Kind:     RecommendationKindExternal,
				Title:    "Clean-Room Reimplementation at Zero Cost",
				Reason:   "站外学术补充",
				DocID:    "zotero:SHOULD_CLEAR",
				BookKind: "pdf",
				DOI:      "10.1000/test",
				URL:      "https://example.org/paper",
				Source:   "exa",
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.UpdatedAt == 0 || saved.Items[0].ID != "rec-2" || saved.Items[1].ID != "rec-1" ||
		saved.Items[1].DocID != "" || saved.Items[1].BookKind != "" {
		t.Fatalf("unexpected saved recommendations: %+v", saved)
	}

	loaded, err := s.Recommendations(ctx)
	if err != nil || loaded == nil || loaded.ProjectLabel != "论文 19" || len(loaded.Items) != 2 || loaded.Items[1].DOI != "10.1000/test" {
		t.Fatalf("loaded recommendations mismatch: %+v %v", loaded, err)
	}

	overwritten, err := s.SaveRecommendations(ctx, RecommendationSet{
		ProjectLabel: "论文 19 v2",
		Items: []RecommendationItem{
			{Kind: RecommendationKindLibrary, Title: "Only One", Reason: "Updated", DocID: "md:note"},
		},
		UpdatedAt: 12345,
	})
	if err != nil || overwritten.Items[0].ID != "rec-1" || overwritten.UpdatedAt != 12345 {
		t.Fatalf("overwrite failed: %+v %v", overwritten, err)
	}

	if err := s.ClearRecommendations(ctx); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Recommendations(ctx); err != nil || got != nil {
		t.Fatalf("expected cleared recommendations, got %+v %v", got, err)
	}

	tooMany := make([]RecommendationItem, 25)
	for i := range tooMany {
		tooMany[i] = RecommendationItem{Kind: RecommendationKindExternal, Title: "T", Reason: "R"}
	}
	for _, invalid := range []RecommendationSet{
		{ProjectLabel: "   ", Items: []RecommendationItem{{Kind: RecommendationKindExternal, Title: "T", Reason: "R"}}},
		{ProjectLabel: "P", Items: tooMany},
		{ProjectLabel: "P", UpdatedAt: -1, Items: []RecommendationItem{{Kind: RecommendationKindExternal, Title: "T", Reason: "R"}}},
		{ProjectLabel: "P", Items: []RecommendationItem{{Kind: "invalid", Title: "T", Reason: "R"}}},
		{ProjectLabel: "P", Items: []RecommendationItem{{Kind: RecommendationKindExternal, Title: " ", Reason: "R"}}},
		{ProjectLabel: "P", Items: []RecommendationItem{{Kind: RecommendationKindExternal, Title: "T", Reason: " "}}},
		{ProjectLabel: "P", Items: []RecommendationItem{{Kind: RecommendationKindLibrary, Title: "T", Reason: "R"}}},
		{ProjectLabel: "P", Items: []RecommendationItem{{Kind: RecommendationKindExternal, Title: "T", Reason: strings.Repeat("x", 64<<10)}}},
	} {
		if _, err := s.SaveRecommendations(ctx, invalid); err == nil {
			t.Errorf("expected validation error for %+v", invalid.ProjectLabel)
		}
	}
}
