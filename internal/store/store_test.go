package store

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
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
	for _, rollback := range []string{"0", "1"} {
		t.Setenv("SIDEREAD_NO_SQLITE_TUNING", rollback)
		testSearchLiteralAndScoped(t)
	}
}

func testSearchLiteralAndScoped(t *testing.T) {
	ctx := context.Background()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	stamp := SourceStamp{1, 100}
	first := IndexedChapter{"a.xhtml", "First", []BlockText{{"b0", "混合：法理学与Pragmatic Programmer 100% \"quoted\" and foo_bar"}}}
	second := IndexedChapter{"b.xhtml", "Second", []BlockText{{"b0", "Pragmatic again"}}}
	if err := s.Index("zotero:a", stamp).IndexChapter(ctx, first); err != nil {
		t.Fatal(err)
	}
	if indexed, err := s.Index("zotero:a", stamp).Ready(ctx); err != nil || indexed {
		t.Fatalf("partial index: %v %v", indexed, err)
	}
	if err := s.Index("zotero:a", stamp).IndexBook(ctx, []IndexedChapter{first, second}); err != nil {
		t.Fatal(err)
	}
	if indexed, err := s.Index("zotero:a", stamp).Ready(ctx); err != nil || !indexed {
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
	if err := s.Index("zotero:a", SourceStamp{2, 100}).IndexChapter(ctx, IndexedChapter{"a.xhtml", "First", []BlockText{{"b0", "new text"}}}); err != nil {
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
	if _, err := s.db.Exec(`PRAGMA user_version = 0`); err != nil {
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
		ProjectLabel: "示例项目",
		Summary:      "AI 交互开发与软件著作权",
		Items: []RecommendationItem{
			{
				Kind:      RecommendationKindLibrary,
				Title:     "Code Without Copyright",
				Authors:   "Maitra",
				Year:      "2026",
				Reason:    "核心比较法文献",
				Badge:     "书库新发现",
				ZoteroKey: "DEMO0001",
				DocID:     "zotero:DEMO0001",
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
	if err != nil || loaded == nil || loaded.ProjectLabel != "示例项目" || len(loaded.Items) != 2 || loaded.Items[1].DOI != "10.1000/test" {
		t.Fatalf("loaded recommendations mismatch: %+v %v", loaded, err)
	}

	overwritten, err := s.SaveRecommendations(ctx, RecommendationSet{
		ProjectLabel: "示例项目 v2",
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

func TestStoreReadOnlyZeroWriteLock(t *testing.T) {
	ctx := context.Background()
	emptyDir := t.TempDir()
	if _, err := OpenReadOnly(emptyDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist for missing db, got %v", err)
	}

	dir := t.TempDir()
	rw, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer rw.Close()

	if err := rw.TouchDoc(ctx, RecentDoc{DocID: "md:ro", Kind: "markdown", Title: "ReadOnly Test", SourcePath: "/ro.md"}); err != nil {
		t.Fatal(err)
	}
	if _, err := rw.UpsertCard(ctx, ReadingCard{
		DocID: "md:ro", Role: "synthesis", Color: "amber", Title: "Committed", BodyMarkdown: "Body",
	}); err != nil {
		t.Fatal(err)
	}

	conn, err := rw.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	defer conn.ExecContext(ctx, "ROLLBACK")
	if _, err := conn.ExecContext(ctx, `INSERT INTO prefs VALUES('uncommitted','{}',1)`); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	ro, err := OpenReadOnly(dir)
	if err != nil {
		t.Fatalf("OpenReadOnly under write lock: %v", err)
	}
	defer ro.Close()
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("OpenReadOnly waited on write lock: %v", elapsed)
	}

	docs, err := ro.Recent(ctx)
	if err != nil || len(docs) != 1 || docs[0].DocID != "md:ro" {
		t.Fatalf("read-only Recent: %+v %v", docs, err)
	}
	cards, err := ro.Cards(ctx, CardsFilter{DocID: "md:ro"})
	if err != nil || len(cards) != 1 || cards[0].Title != "Committed" {
		t.Fatalf("read-only Cards: %+v %v", cards, err)
	}
	if err := ro.TouchDoc(ctx, RecentDoc{DocID: "md:fail", Kind: "markdown", Title: "Fail", SourcePath: "/fail.md"}); err == nil {
		t.Fatal("OpenReadOnly permitted write via TouchDoc")
	}
	if err := ro.SavePrefs(ctx, ReaderPrefs{FontFamily: "serif", FontSize: 15, LineHeight: 1.8, ThemeMode: "dark"}); err == nil {
		t.Fatal("OpenReadOnly permitted write via SavePrefs")
	}
}

func TestStoreMigrationRunsOnce(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != schemaVersion {
		t.Fatalf("fresh user_version = %d (want %d), err = %v", version, schemaVersion, err)
	}

	if _, err := s.UpsertCard(ctx, ReadingCard{
		ID: "already-migrated", DocID: "md:mig", Role: "highlight", Color: "sage", BodyMarkdown: "Existing",
		Anchors: []CardAnchor{{DocID: "md:mig", ChapterHref: "document.md", Kind: "flow", StartBlockID: "b0", Quote: TextQuote{Exact: "Existing quote"}}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO highlights VALUES('legacy-once','md:mig','','document.md','b1','Legacy once','','','amber','Once note',100,100)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("PRAGMA user_version = 0"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != schemaVersion {
		t.Fatalf("post-migration user_version = %d (want %d), err = %v", version, schemaVersion, err)
	}
	cards, err := s.Cards(ctx, CardsFilter{DocID: "md:mig"})
	if err != nil || len(cards) != 2 {
		t.Fatalf("expected 2 cards after first migration, got %+v %v", cards, err)
	}

	if _, err := s.db.Exec(`INSERT INTO highlights VALUES('after-v1','md:mig','','document.md','b2','Should skip','','','sky','Skip note',200,200)`); err != nil {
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
	cards, err = s.Cards(ctx, CardsFilter{DocID: "md:mig"})
	if err != nil || len(cards) != 2 {
		t.Fatalf("migration re-ran despite user_version=%d: got %d cards (%v)", schemaVersion, len(cards), err)
	}
}

func TestStoreConcurrentMultiHandleReadWrite(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	seed, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := seed.TouchDoc(ctx, RecentDoc{DocID: "md:conc", Kind: "markdown", Title: "Concurrent", SourcePath: "/conc.md"}); err != nil {
		t.Fatal(err)
	}
	if err := seed.Close(); err != nil {
		t.Fatal(err)
	}

	const writers = 2
	const readers = 2
	const writesPerWorker = 25

	var wg sync.WaitGroup
	errCh := make(chan error, writers+readers)

	for w := range writers {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			h, err := Open(dir)
			if err != nil {
				errCh <- fmt.Errorf("writer %d open: %w", worker, err)
				return
			}
			defer h.Close()
			for i := range writesPerWorker {
				_, err := h.UpsertCard(ctx, ReadingCard{
					DocID:        "md:conc",
					Role:         "synthesis",
					Color:        "amber",
					Title:        fmt.Sprintf("w%d-c%d", worker, i),
					BodyMarkdown: "concurrent write",
				})
				if err != nil {
					errCh <- fmt.Errorf("writer %d card %d: %w", worker, i, err)
					return
				}
				if err := h.SaveProgress(ctx, ReadingProgress{
					DocID:       fmt.Sprintf("md:conc-%d", worker),
					ChapterHref: "document.md",
					BlockID:     fmt.Sprintf("b%d", i),
					OffsetRatio: 0.5,
					Percent:     float64(i),
				}); err != nil {
					errCh <- fmt.Errorf("writer %d progress %d: %w", worker, i, err)
					return
				}
			}
		}(w)
	}

	for r := range readers {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			h, err := OpenReadOnly(dir)
			if err != nil {
				errCh <- fmt.Errorf("reader %d open: %w", worker, err)
				return
			}
			defer h.Close()
			for i := range writesPerWorker {
				if _, err := h.Recent(ctx); err != nil {
					errCh <- fmt.Errorf("reader %d recent %d: %w", worker, i, err)
					return
				}
				if _, err := h.Cards(ctx, CardsFilter{DocID: "md:conc"}); err != nil {
					errCh <- fmt.Errorf("reader %d cards %d: %w", worker, i, err)
					return
				}
			}
		}(r)
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}

	verify, err := OpenReadOnly(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer verify.Close()
	count, err := verify.CardCount(ctx, "md:conc")
	if err != nil || count != writers*writesPerWorker {
		t.Fatalf("CardCount = %d (want %d), err = %v", count, writers*writesPerWorker, err)
	}
}

func TestStoreOpenReadOnlyFreshInitRace(t *testing.T) {
	ctx := context.Background()

	for trial := range 50 {
		dir := t.TempDir()
		if trial%2 == 1 {
			if err := os.WriteFile(filepath.Join(dir, "sideread.sqlite"), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		var openErr, roErr error
		var roDocs []RecentDoc

		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			s, err := Open(dir)
			if err != nil {
				openErr = err
				return
			}
			openErr = s.Close()
		}()
		go func() {
			defer wg.Done()
			<-start
			ro, err := OpenReadOnly(dir)
			if err != nil {
				roErr = err
				return
			}
			defer ro.Close()
			roDocs, roErr = ro.Recent(ctx)
			if roErr == nil {
				_, roErr = ro.Cards(ctx, CardsFilter{})
			}
		}()

		close(start)
		wg.Wait()

		if openErr != nil {
			t.Fatalf("trial %d: Open failed: %v", trial, openErr)
		}
		if roErr != nil && !errors.Is(roErr, os.ErrNotExist) {
			t.Fatalf("trial %d: OpenReadOnly/query failed: %v", trial, roErr)
		}
		if roErr == nil && roDocs == nil {
			t.Fatalf("trial %d: expected initialized slice from Recent", trial)
		}
	}

	uninitDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(uninitDir, "sideread.sqlite"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenReadOnly(uninitDir); !errors.Is(err, ErrNotInitialized) {
		t.Fatalf("empty 0-byte db: err = %v, want ErrNotInitialized", err)
	}
}

func TestStoreConcurrentMigrationImmediate(t *testing.T) {
	ctx := context.Background()
	const workers = 8
	const legacyCount = 20

	for trial := range 20 {
		dir := t.TempDir()
		seed, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		for i := range legacyCount {
			if _, err := seed.db.Exec(
				`INSERT INTO highlights VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
				fmt.Sprintf("legacy-%d", i), "md:race", "", "document.md", fmt.Sprintf("b%d", i),
				fmt.Sprintf("Quote %d", i), "", "", "amber", fmt.Sprintf("Note %d", i), 1000+i, 1000+i,
			); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := seed.db.Exec("PRAGMA user_version = 0"); err != nil {
			t.Fatal(err)
		}
		if err := seed.Close(); err != nil {
			t.Fatal(err)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		errs := make(chan error, workers)
		for w := range workers {
			wg.Add(1)
			go func(worker int) {
				defer wg.Done()
				<-start
				s, err := Open(dir)
				if err != nil {
					errs <- fmt.Errorf("trial %d worker %d: %w", trial, worker, err)
					return
				}
				if err := s.Close(); err != nil {
					errs <- fmt.Errorf("trial %d worker %d close: %w", trial, worker, err)
				}
			}(w)
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Fatal(err)
		}

		ro, err := OpenReadOnly(dir)
		if err != nil {
			t.Fatalf("trial %d OpenReadOnly: %v", trial, err)
		}
		cards, err := ro.Cards(ctx, CardsFilter{DocID: "md:race"})
		ro.Close()
		if err != nil || len(cards) != legacyCount {
			t.Fatalf("trial %d migrated cards = %d (want %d), err = %v", trial, len(cards), legacyCount, err)
		}
	}

	freshDir := t.TempDir()
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for w := range workers {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			<-start
			s, err := Open(freshDir)
			if err != nil {
				errs <- fmt.Errorf("fresh worker %d: %w", worker, err)
				return
			}
			if err := s.Close(); err != nil {
				errs <- fmt.Errorf("fresh worker %d close: %w", worker, err)
			}
		}(w)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

func BenchmarkStoreOpen(b *testing.B) {
	ctx := context.Background()
	dir := b.TempDir()

	seed, err := Open(dir)
	if err != nil {
		b.Fatal(err)
	}
	for i := range 500 {
		if _, err := seed.UpsertCard(ctx, ReadingCard{
			DocID:        "md:bench",
			Role:         "highlight",
			Color:        "amber",
			Title:        fmt.Sprintf("Card %d", i),
			BodyMarkdown: "Benchmark note body",
			Anchors: []CardAnchor{{
				DocID:        "md:bench",
				ChapterHref:  "document.md",
				Kind:         "flow",
				StartBlockID: fmt.Sprintf("b%d", i),
				Quote:        TextQuote{Exact: fmt.Sprintf("Benchmark quote %d", i)},
			}},
		}); err != nil {
			b.Fatal(err)
		}
	}
	b.Run("GlobalPin", func(b *testing.B) {
		for b.Loop() {
			if _, err := seed.Cards(ctx, CardsFilter{DocID: "other", IncludeGlobalPinned: true}); err != nil {
				b.Fatal(err)
			}
		}
	})
	if err := seed.Close(); err != nil {
		b.Fatal(err)
	}
	for name, open := range map[string]func(string) (*Store, error){"Open": Open, "OpenReadOnly": OpenReadOnly, "Session": OpenSession} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				s, err := open(dir)
				if err != nil {
					b.Fatal(err)
				}
				if err := s.Close(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestPDFOCRMigration(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	stamp := SourceStamp{1, 20}
	old := IndexedChapter{Href: "page:1", Blocks: []BlockText{{BlockID: "b1", Text: "Original paragraph"}}}
	if err := s.Index("pdf:a", stamp).IndexBook(ctx, []IndexedChapter{old}); err != nil {
		t.Fatal(err)
	}
	// A v1 upgrade must not re-import a highlight whose card was deleted.
	if _, err := s.db.Exec(`DROP TABLE IF EXISTS pdf_ocr_cache;
		DROP TABLE IF EXISTS pdf_index_sources;
		INSERT INTO highlights VALUES('removed','doc','','page:1','b1','Quote','','','sky','',200,200);
		PRAGMA user_version = 1`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	ro, err := OpenReadOnly(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	if ready, err := ro.Index("pdf:a", stamp).Ready(ctx); err != nil || !ready {
		t.Fatalf("read-only v1 index: %t %v", ready, err)
	}
	if lines, engine, hit, err := ro.GetPDFOCRPage(ctx, "pdf:a", stamp, 0); err != nil || hit || engine != "" || lines != nil {
		t.Fatalf("v1 miss: %v %q %v %v", lines, engine, hit, err)
	}
	var version int
	if err := ro.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 1 {
		t.Fatalf("read-only version: %d %v", version, err)
	}

	rw, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer rw.Close()
	if err := rw.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != schemaVersion {
		t.Fatalf("migrated version: %d %v", version, err)
	}
	if cards, err := rw.Cards(ctx, CardsFilter{DocID: "doc"}); err != nil || len(cards) != 0 {
		t.Fatalf("re-imported cards: %v %v", cards, err)
	}
	for _, table := range []string{"chapter_index_meta", "chapter_blocks", "chapter_fts"} {
		var count int
		if err := rw.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Errorf("stale v1 %s: count=%d err=%v", table, count, err)
		}
	}
	old.Blocks[0].BlockID = "b0"
	if err := rw.Index("pdf:a", stamp).IndexBook(ctx, []IndexedChapter{old}); err != nil {
		t.Fatal(err)
	}
	if hits, _, err := rw.Search(ctx, "pdf:a", "", "Original"); err != nil || len(hits) != 1 || hits[0].BlockID != "b0" {
		t.Fatalf("rebuilt search: %v %v", hits, err)
	}
	if err := rw.PutPDFOCRPage(ctx, "pdf:a", stamp, 0, "vision", nil); err != nil {
		t.Fatal(err)
	}
}

func TestPDFOCRCache(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	stamp := SourceStamp{4, 100}
	line := PDFOCRLine{Text: "原文", Rect: [4]float64{.1, .2, .3, .4}, Confidence: .89}
	if err := s.PutPDFOCRPage(ctx, "pdf:a", stamp, 2, "darkline", []PDFOCRLine{line}); err != nil {
		t.Fatal(err)
	}
	ro, err := OpenReadOnly(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	if err := ro.PutPDFOCRPage(ctx, "pdf:a", stamp, 2, "vision", nil); err != nil {
		t.Fatal(err)
	}
	if got, engine, hit, err := ro.GetPDFOCRPage(ctx, "pdf:a", stamp, 2); err != nil || !hit || engine != "darkline" || len(got) != 1 || got[0] != line {
		t.Fatalf("read-only hit: %+v %q %v %v", got, engine, hit, err)
	}
	miss := func(key string, stamp SourceStamp, page int) {
		t.Helper()
		if got, engine, hit, err := s.GetPDFOCRPage(ctx, key, stamp, page); err != nil || hit || got != nil || engine != "" {
			t.Fatalf("expected miss: %+v %q %v %v", got, engine, hit, err)
		}
	}
	miss("pdf:b", stamp, 2)
	miss("pdf:a", stamp, 3)
	miss("pdf:a", SourceStamp{5, 100}, 2)
	miss("pdf:a", SourceStamp{4, 101}, 2)
	next := SourceStamp{5, 101}
	if err := s.PutPDFOCRPage(ctx, "pdf:a", next, 2, "vision", nil); err != nil {
		t.Fatal(err)
	}
	miss("pdf:a", stamp, 2)
	if got, engine, hit, err := ro.GetPDFOCRPage(ctx, "pdf:a", next, 2); err != nil || !hit || engine != "vision" || got == nil || len(got) != 0 {
		t.Fatalf("blank upsert: %+v %q %v %v", got, engine, hit, err)
	}
}

func TestGlobalPinPlanAndTuning(t *testing.T) {
	dir := t.TempDir()
	for mode, rollback := range []string{"1", ""} {
		t.Setenv("SIDEREAD_NO_SQLITE_TUNING", rollback)
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if rollback == "1" {
			anchor := CardAnchor{DocID: "d", ChapterHref: "ch", Kind: "flow", StartBlockID: "p", Quote: TextQuote{Exact: "text"}}
			for _, c := range []ReadingCard{
				{ID: "outside", DocID: "other", SortOrder: 5, Anchors: []CardAnchor{anchor}},
				{ID: "global", DocID: "other", SortOrder: 4, Pin: PinGeometry{GlobalPin: true}},
				{ID: "doc", DocID: "d", SortOrder: 3},
				{ID: "both", DocID: "d", BoardID: "b", SortOrder: 2, Pin: PinGeometry{GlobalPin: true}, Anchors: []CardAnchor{anchor}},
				{ID: "cross", DocID: "other", BoardID: "b", SortOrder: 1, Anchors: []CardAnchor{anchor, anchor}},
				{ID: "board", DocID: "other", BoardID: "b"},
				{ID: "legacy", DocID: "other"},
			} {
				c.Role, c.Color = "synthesis", "amber"
				if _, err := s.UpsertCard(t.Context(), c); err != nil {
					t.Fatal(err)
				}
			}
			// Reopen this v4 store with tuning enabled to build the index over a malformed row.
			if _, err := s.db.Exec(`UPDATE cards SET pin_json='' WHERE id='legacy'`); err != nil {
				t.Fatal(err)
			}
		}
		for name, want := range map[string][2]int{"synchronous": {2, 1}, "cache_size": {-2000, -1024}, "journal_size_limit": {-1, 4194304}, "temp_store": {0, 2}} {
			var got int
			if err := s.db.QueryRow("PRAGMA " + name).Scan(&got); err != nil || got != want[mode] {
				t.Errorf("rollback=%q %s=%d: %v", rollback, name, got, err)
			}
		}
		for _, tc := range []struct {
			filter CardsFilter
			want   string
		}{
			{CardsFilter{BoardID: "b"}, "board cross both"},
			{CardsFilter{DocID: "d", IncludeGlobalPinned: true}, "cross both doc global outside"},
			{CardsFilter{DocID: "d", ChapterHref: "ch", BoardID: "b", IncludeGlobalPinned: true}, "cross both global"},
			{CardsFilter{BoardID: "b", IncludeGlobalPinned: true}, "board cross both global"},
			{CardsFilter{ChapterHref: "ch", IncludeGlobalPinned: true}, "cross both global outside"},
		} {
			f := tc.filter
			got, err := s.Cards(t.Context(), f)
			var ids []string
			for _, c := range got {
				ids = append(ids, c.ID)
			}
			if err != nil || strings.Join(ids, " ") != tc.want {
				t.Errorf("rollback=%q %+v: got %v, want %s: %v", rollback, f, ids, tc.want, err)
			}
			where, args := cardFilter(f)
			rows, err := s.db.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+cardQuery(where), args...)
			if err != nil {
				t.Fatal(err)
			}
			var plan []string
			for rows.Next() {
				var detail string
				var n int
				if err := rows.Scan(&n, &n, &n, &detail); err != nil {
					t.Fatal(err)
				}
				plan = append(plan, detail)
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			detail := strings.Join(plan, "\n")
			if !f.IncludeGlobalPinned {
				t.Logf("rollback=%q board plan: %s", rollback, detail)
				if !strings.Contains(detail, "SEARCH c USING INDEX cards_board_sort") || strings.Contains(detail, "TEMP B-TREE") {
					t.Errorf("rollback=%q %+v:\n%s", rollback, f, detail)
				}
				continue
			}
			indexed := strings.Contains(detail, "SEARCH c USING INDEX") && strings.Contains(detail, "cards_global_pin")
			if indexed != (rollback == "") || strings.Contains(detail, "SCAN c\n") != (rollback == "1") ||
				(rollback == "1" && strings.Contains(detail, "LIST SUBQUERY")) {
				t.Errorf("rollback=%q %+v:\n%s", rollback, f, detail)
			}
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSessionStore(t *testing.T) {
	for _, rollback := range []string{"", "1"} {
		t.Setenv("SIDEREAD_NO_LAZY_STORE", rollback)
		for _, use := range []bool{false, true} {
			dir := filepath.Join(t.TempDir(), "data")
			s, err := OpenSession(dir)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) != (rollback == "") {
				t.Fatalf("rollback=%q: %v", rollback, err)
			}
			if use {
				var wg sync.WaitGroup
				for range 4 {
					wg.Go(func() {
						if p, err := s.Prefs(t.Context()); err != nil || p.ThemeMode != "host" {
							t.Errorf("prefs: %+v %v", p, err)
						}
					})
				}
				wg.Wait()
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Recent(t.Context()); err == nil {
				t.Fatal("closed store reopened")
			}
			if _, err := os.Stat(filepath.Join(dir, "sideread.sqlite")); errors.Is(err, os.ErrNotExist) != (!use && rollback == "") {
				t.Fatalf("use=%v: %v", use, err)
			}
		}
	}
}

func TestSessionStoreOpenFailure(t *testing.T) {
	t.Setenv("SIDEREAD_NO_LAZY_STORE", "")
	dir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(dir, nil, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := OpenSession(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var n int
	err = s.db.QueryRowContext(t.Context(), "SELECT 1").Scan(&n)
	var pathErr *os.PathError
	if !errors.As(err, &pathErr) || pathErr.Path != dir {
		t.Fatalf("Scan: %v", err)
	}
	if _, err := s.db.BeginTx(t.Context(), nil); !errors.Is(err, pathErr) {
		t.Fatalf("BeginTx: %v, want %v", err, pathErr)
	}
}

func TestSessionProcs(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(4))
	check := func(rollback string, want int) {
		t.Setenv("SIDEREAD_NO_GOMAXPROCS_CAP", rollback)
		CapSessionProcs()
		if got := runtime.GOMAXPROCS(0); got != want {
			t.Fatalf("rollback=%q GOMAXPROCS=%d, want %d", rollback, got, want)
		}
	}
	t.Setenv("GOMAXPROCS", "4")
	check("", 4)
	if err := os.Unsetenv("GOMAXPROCS"); err != nil {
		t.Fatal(err)
	}
	check("1", 4)
	check("", min(runtime.NumCPU(), 2))
}
