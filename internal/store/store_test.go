package store

import (
	"context"
	"math"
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
