package store

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestNoteDraftMigration(t *testing.T) {
	for i, ddl := range []string{schema, schema + pdfOCRSchema, schema + pdfOCRSchema + pdfIndexSchema} {
		version := i + 1
		t.Run(fmt.Sprintf("v%d", version), func(t *testing.T) {
			dir := t.TempDir()
			db, err := sql.Open("sqlite", filepath.Join(dir, "sideread.sqlite"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(ddl + fmt.Sprintf(`
				INSERT INTO reading_progress VALUES('doc','ch',0,'b',0,0,42);
				PRAGMA user_version = %d;`, version)); err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			ro, err := OpenReadOnly(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer ro.Close()
			if got, err := ro.ListNoteDrafts(t.Context(), "doc"); err != nil || got == nil || len(got) != 0 {
				t.Errorf("read-only drafts: got %v, err = %v", got, err)
			}
			var after int
			if err := ro.db.QueryRow("PRAGMA user_version").Scan(&after); err != nil || after != version {
				t.Errorf("read-only version = %d, err = %v", after, err)
			}

			s, err := Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if err := s.db.QueryRow("PRAGMA user_version").Scan(&after); err != nil || after != 4 {
				t.Errorf("migrated version = %d, err = %v", after, err)
			}
			if p, err := s.Progress(t.Context(), "doc"); err != nil || p.UpdatedAt != 42 {
				t.Errorf("lost progress: %+v, err = %v", p, err)
			}
			if _, err := s.db.Exec(`SELECT draft_key FROM note_drafts INDEXED BY idx_note_drafts_doc_updated
				WHERE doc_id='doc' ORDER BY updated_at DESC`); err != nil {
				t.Fatal(err)
			}
			want := NoteDraftRecord{"doc", "k", "ch", "{}", 43}
			if err := s.UpsertNoteDraft(t.Context(), want); err != nil {
				t.Fatal(err)
			}
			got, err := ro.ListNoteDrafts(t.Context(), "doc")
			if err != nil || !slices.Equal(got, []NoteDraftRecord{want}) {
				t.Errorf("read-only drafts after migration: got %+v, want %+v, err = %v", got, want, err)
			}
		})
	}
}

func TestNoteDraftRoundTrip(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	key := "k' OR 1=1 --"
	want := NoteDraftRecord{"doc", key, "ch2", `{"text":"new"}`, 20}
	other := NoteDraftRecord{"other", key, "ch1", "{}", 5}
	keep := NoteDraftRecord{"doc", "keep", "ch3", "{}", 15}
	for _, draft := range []NoteDraftRecord{
		{"doc", key, "ch1", "{}", 10}, other, keep,
		{"doc", key, "ch1", "{}", 20}, want,
		{"doc", key, "stale", "null", 19},
	} {
		if err := s.UpsertNoteDraft(ctx, draft); err != nil {
			t.Fatal(err)
		}
	}
	ro, err := OpenReadOnly(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	got, err := ro.ListNoteDrafts(ctx, "doc")
	if err != nil || !slices.Equal(got, []NoteDraftRecord{want, keep}) {
		t.Fatalf("read-only drafts: %+v, err = %v", got, err)
	}
	if err := ro.DeleteNoteDraft(ctx, "doc", key); err == nil {
		t.Fatal("read-only delete succeeded")
	}
	if err := s.DeleteNoteDraft(ctx, "doc", key); err != nil {
		t.Fatal(err)
	}
	for _, rec := range []NoteDraftRecord{keep, other} {
		got, err := s.ListNoteDrafts(ctx, rec.DocID)
		if err != nil || len(got) != 1 || got[0] != rec {
			t.Errorf("after delete: got %+v, want %+v, err = %v", got, rec, err)
		}
	}
}

func TestNoteDraftValidation(t *testing.T) {
	ctx := t.Context()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	atLimit := `"` + strings.Repeat("界", 10922) + `"`
	for i, bad := range []NoteDraftRecord{
		{"", "k", "ch", "{}", 1},
		{"doc", "", "ch", "{}", 1},
		{"doc", "  ", "ch", "{}", 1},
		{"doc", "k", "", "{}", 1},
		{"doc", "k", "ch", "{", 1},
		{"doc", "k", "ch", atLimit + " ", 1},
		{"doc", "k", "ch", "\"\xff\"", 1},
	} {
		if err := s.UpsertNoteDraft(ctx, bad); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("invalid case %d: %v", i, err)
		}
	}
	if err := s.UpsertNoteDraft(ctx, NoteDraftRecord{"doc", "k", "ch", atLimit, 1}); err != nil {
		t.Fatal(err)
	}
}

func TestNoteDraftCap(t *testing.T) {
	ctx := t.Context()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	other := NoteDraftRecord{"other", "1", "ch", "{}", 1}
	if err := s.UpsertNoteDraft(ctx, other); err != nil {
		t.Fatal(err)
	}
	for i := 101; i > 0; i-- {
		if err := s.UpsertNoteDraft(ctx, NoteDraftRecord{"doc", strconv.Itoa(i), "ch", "{}", int64(i)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.UpsertNoteDraft(ctx, NoteDraftRecord{"doc", "102", "ch", "{}", 102}); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListNoteDrafts(ctx, "doc")
	if err != nil || len(got) != 100 || got[0].UpdatedAt != 102 || got[99].UpdatedAt != 3 {
		t.Fatalf("expected newest 100 drafts: %+v, err = %v", got, err)
	}
	if got, err := s.ListNoteDrafts(ctx, "other"); err != nil || len(got) != 1 || got[0] != other {
		t.Fatalf("other document: %+v, err = %v", got, err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER fail_prune BEFORE DELETE ON note_drafts
		BEGIN SELECT RAISE(ABORT, 'prune failed'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertNoteDraft(ctx, NoteDraftRecord{"doc", "new", "ch", "{}", 103}); err == nil {
		t.Fatal("expected prune failure")
	}
	if after, err := s.ListNoteDrafts(ctx, "doc"); err != nil || !slices.Equal(after, got) {
		t.Fatalf("failed prune changed drafts: %+v, err = %v", after, err)
	}
}
