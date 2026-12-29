package store

import (
	"fmt"
	"testing"
)

func TestOCRInvalidatesOnlyMatchingIndex(t *testing.T) {
	ctx := t.Context()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	indexes := map[string]SourceStamp{
		"pdf:A": {777, 1234},
		"pdf:B": {777, 1234},
		"pdf:C": {777, 1235},
		"pdf:D": {777, -1234},
		"pdf:E": {778, 1234},
	}
	for id, stamp := range indexes {
		if err := s.Index(id, stamp).IndexBook(ctx, nil); err != nil {
			t.Fatal(err)
		}
	}
	check := func(wantStale string) {
		t.Helper()
		for id, stamp := range indexes {
			ready, err := s.Index(id, stamp).Ready(ctx)
			if err != nil || ready != (id != wantStale) {
				t.Errorf("%s indexed=%v, expected only %q stale: %v", id, ready, wantStale, err)
			}
		}
	}
	page := func(id string, stamp SourceStamp, lines ...PDFOCRLine) {
		t.Helper()
		if err := s.PutPDFOCRPage(ctx, id, stamp, 0, "test", lines); err != nil {
			t.Fatal(err)
		}
	}
	line := PDFOCRLine{Text: "recognized"}
	page("pdf:A", indexes["pdf:A"])
	page("pdf:C", indexes["pdf:A"], line)
	page("pdf:E", indexes["pdf:A"], line)
	check("")
	page("pdf:A", indexes["pdf:A"], line)
	check("pdf:A")
	if err := s.Index("pdf:A", indexes["pdf:A"]).IndexBook(ctx, nil); err != nil {
		t.Fatal(err)
	}
	page("pdf:D", indexes["pdf:A"], line)
	check("pdf:D")
}

// Use both extraction engines on the same source. Rebinding an attachment
// must also sever its old link when the two files have identical stamps.
func TestOCRIndexAliasesAndScanFallback(t *testing.T) {
	ctx := t.Context()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	stamp := SourceStamp{777, 1234}
	a := s.PDFIndex("pdf:A", "pdf:A", stamp, "builtin")
	linked := s.PDFIndex("zotero:linked", "pdf:A", stamp, "darkline")
	older := s.PDFIndex("zotero:old", "pdf:A", SourceStamp{776, 1234}, "builtin")
	moved := s.PDFIndex("zotero:moved", "pdf:B", stamp, "builtin")
	original := s.PDFIndex("zotero:moved", "pdf:A", stamp, "builtin")
	if err := original.IndexBook(ctx, []IndexedChapter{{Href: "page:2", Blocks: []BlockText{{"b0", "original"}}}}); err != nil {
		t.Fatal(err)
	}
	if ready, err := moved.Ready(ctx); err != nil || ready {
		t.Fatalf("accepted a different file: %t %v", ready, err)
	}
	if err := moved.IndexChapter(ctx, IndexedChapter{Href: "page:1", Blocks: []BlockText{{"b0", "changed"}}}); err != nil {
		t.Fatal(err)
	}
	if hits, _, err := s.Search(ctx, moved.id, "", "original"); err != nil || len(hits) != 0 {
		t.Fatalf("stale content: %v %v", hits, err)
	}
	for _, scan := range []string{"", "1"} {
		t.Setenv("SIDEREAD_NO_OCR_INDEX_LOOKUP", scan)
		for _, idx := range []BookIndex{a, linked, older, moved} {
			if err := idx.IndexBook(ctx, nil); err != nil {
				t.Fatal(err)
			}
			if ready, err := idx.Ready(ctx); err != nil || !ready {
				t.Fatalf("%s index not ready: %v", idx.id, err)
			}
		}
		if err := s.PutPDFOCRPage(ctx, "pdf:A", stamp, 0, "test", []PDFOCRLine{{Text: "recognized"}}); err != nil {
			t.Fatal(err)
		}
		for idx, want := range map[BookIndex]bool{a: false, linked: false, older: true, moved: true} {
			if ready, err := idx.Ready(ctx); err != nil || ready != want {
				t.Errorf("scan=%q %s indexed=%t want=%t: %v", scan, idx.id, ready, want, err)
			}
		}
	}
}

func TestOCRIndexMigrationFromV2(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	stamp := SourceStamp{777, 1234}
	const local = "pdf:file"
	const alias = "zotero:entry"
	seed, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := seed.PutPDFOCRPage(ctx, local, stamp, 0, "test", []PDFOCRLine{{Text: "recognized"}}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{local, alias, "zotero:epub"} {
		if err := seed.Index(id, stamp).IndexBook(ctx, []IndexedChapter{{Href: "page:1", Blocks: []BlockText{{"b0", "index text"}}}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := seed.SaveProgress(ctx, ReadingProgress{DocID: alias, ChapterHref: "page:2", Percent: 47}); err != nil {
		t.Fatal(err)
	}
	if _, err := seed.db.Exec("DROP TABLE pdf_index_sources; PRAGMA user_version=2"); err != nil {
		t.Fatal(err)
	}
	if err := seed.Close(); err != nil {
		t.Fatal(err)
	}
	ro, err := OpenReadOnly(dir)
	if err != nil {
		t.Fatal(err)
	}
	if ready, err := ro.Index(local, stamp).Ready(ctx); err != nil || !ready {
		t.Fatalf("read-only v2 index: %t %v", ready, err)
	}
	if ready, err := ro.PDFIndex(alias, local, stamp, "builtin").Ready(ctx); err != nil || ready {
		t.Fatalf("unverified read-only attachment: %t %v", ready, err)
	}
	var version int
	if err := ro.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 2 {
		t.Fatalf("read-only version: %d %v", version, err)
	}
	if err := ro.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if p, err := s.Progress(ctx, alias); err != nil || p.Percent != 47 {
		t.Fatalf("lost progress: %+v %v", p, err)
	}
	if lines, _, hit, err := s.GetPDFOCRPage(ctx, local, stamp, 0); err != nil || !hit || len(lines) != 1 || lines[0].Text != "recognized" {
		t.Fatalf("lost OCR: %v %v", lines, err)
	}
	for _, id := range []string{local, "zotero:epub"} {
		if ready, err := s.Index(id, stamp).Ready(ctx); err != nil || !ready {
			t.Errorf("%s must not rebuild: %v", id, err)
		}
		if hits, _, err := s.Search(ctx, id, "", "index text"); err != nil || len(hits) != 1 {
			t.Errorf("lost old text: %v %v", hits, err)
		}
	}
	idx := s.PDFIndex(alias, local, stamp, "builtin")
	if ready, err := idx.Ready(ctx); err != nil || ready {
		t.Fatalf("trusted an unverified legacy alias: %t %v", ready, err)
	}
	if err := idx.IndexBook(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if ready, err := idx.Ready(ctx); err != nil || !ready {
		t.Fatal("alias not registered", err)
	}
	if err := s.PutPDFOCRPage(ctx, local, stamp, 1, "test", []PDFOCRLine{{Text: "next"}}); err != nil {
		t.Fatal(err)
	}
	if ready, err := idx.Ready(ctx); err != nil || ready {
		t.Fatal("alias missed update", err)
	}
}

func TestOCRIndexWriteIsAtomic(t *testing.T) {
	ctx := t.Context()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	stamp := SourceStamp{777, 1234}
	idx := s.Index("pdf:A", stamp)
	if err := idx.IndexBook(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER fail_invalidation BEFORE UPDATE ON chapter_index_meta
    BEGIN SELECT RAISE(ABORT,'cannot update index'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.PutPDFOCRPage(ctx, "pdf:A", stamp, 0, "test", []PDFOCRLine{{Text: "recognized"}}); err == nil {
		t.Fatal("lost invalidation error")
	}
	if _, _, hit, err := s.GetPDFOCRPage(ctx, "pdf:A", stamp, 0); err != nil || hit {
		t.Fatal("OCR committed without index update", err)
	}
	if ready, err := idx.Ready(ctx); err != nil || !ready {
		t.Fatal("index was not preserved", err)
	}
}

func BenchmarkOCRIndexInvalidation(b *testing.B) {
	ctx := b.Context()
	s, err := Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	const n = 256
	stamp := SourceStamp{MTime: 777, Size: 1234}
	for i := range n {
		if _, err := s.db.Exec("INSERT INTO chapter_index_meta(doc_id,source_mtime,source_size,indexed_at) VALUES (?,?,?,1)", fmt.Sprintf("pdf:%d", i), stamp.MTime, stamp.Size); err != nil {
			b.Fatal(err)
		}
	}
	lines := []PDFOCRLine{{Text: "Recognized page"}}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		if _, err := s.db.Exec("UPDATE chapter_index_meta SET indexed_at=1"); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		if err := s.PutPDFOCRPage(ctx, "pdf:0", stamp, i, "test", lines); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	var stale int
	if err := s.db.QueryRow("SELECT count(*) FROM chapter_index_meta WHERE indexed_at=0").Scan(&stale); err != nil {
		b.Fatal(err)
	}
	b.ReportMetric(float64(stale), "invalidated/op")
}
