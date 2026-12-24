package store

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestWorkspaceBatchAtomicRestore(t *testing.T) {
	ctx := t.Context()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const doc = "md:book"
	state := DefaultReaderState(doc)
	state.ContextWindow = 0
	state.HighlightSqueeze = true
	state.PDFMode = "flow"
	state.Folds = []CollapseRange{{ID: "f", ChapterHref: "c", FromBlockID: "p1", ToBlockID: "p2", HiddenBlockCount: 2}}
	state.DogEars = []DogEarSlot{{Slot: 1, ChapterHref: "c", Label: "bookmark"}}
	if err := s.SaveReaderState(ctx, state); err != nil {
		t.Fatal(err)
	}
	groups := []CardGroup{{ID: "g", Title: "Ideas", Color: "amber"}}
	card := ReadingCard{ID: "card", DocID: doc, SourceOrigin: "local", Role: "highlight", Color: "rose", GroupID: "g", BodyMarkdown: "note",
		Anchors: []CardAnchor{{Kind: "flow", ChapterHref: "c", StartBlockID: "p1", Quote: TextQuote{Exact: "passage"}}}}
	add := WorkspaceBatchInput{DocID: doc, Changes: []WorkspaceChange{{ID: card.ID, After: &card}}, BeforeGroups: []CardGroup{}, AfterGroups: groups}
	out, err := s.ApplyWorkspaceBatch(ctx, add)
	if err != nil || len(out.Cards) != 1 || out.Cards[0].CreatedAt == 0 || out.Cards[0].Anchors[0].ID == "" {
		t.Fatalf("create: %+v %v", out, err)
	}
	saved := out.Cards[0]
	verify := func(want *ReadingCard, wantGroups []CardGroup) {
		t.Helper()
		got, err := s.ReaderState(ctx, doc)
		if err != nil {
			t.Fatal(err)
		}
		got.UpdatedAt = 0
		expected := state
		expected.Groups = wantGroups
		if !reflect.DeepEqual(got, expected) {
			t.Fatalf("reader state changed: %+v, want %+v", got, expected)
		}
		cards, err := s.Cards(ctx, CardsFilter{DocID: doc})
		if err != nil {
			t.Fatal(err)
		}
		highlights, err := s.Highlights(ctx, doc, "c")
		if err != nil {
			t.Fatal(err)
		}
		if want == nil {
			if len(cards) != 0 || len(highlights) != 0 {
				t.Fatalf("remaining cards/highlights: %+v %+v", cards, highlights)
			}
			return
		}
		if len(cards) != 1 || !reflect.DeepEqual(cards[0], *want) || len(highlights) != 1 ||
			highlights[0].ID != want.ID || highlights[0].Quote != want.Anchors[0].Quote || highlights[0].Note != want.BodyMarkdown {
			t.Fatalf("cards/highlights: %+v %+v, want %+v", cards, highlights, *want)
		}
	}
	verify(&saved, groups)

	remove := WorkspaceBatchInput{DocID: doc, Changes: []WorkspaceChange{{ID: saved.ID, Before: &saved}}, BeforeGroups: groups, AfterGroups: []CardGroup{}}
	bad := ReadingCard{ID: "bad", DocID: doc, SourceOrigin: "local", Role: "synthesis", Color: "not-a-color"}
	failing := remove
	failing.Changes = append(slices.Clone(remove.Changes), WorkspaceChange{ID: bad.ID, After: &bad})
	if out, err := s.ApplyWorkspaceBatch(ctx, failing); !errors.Is(err, ErrInvalidInput) || len(out.Deleted) > 0 {
		t.Fatalf("second write should roll back groups, first deletion and its highlight: %+v %v", out, err)
	}
	verify(&saved, groups)

	stale := saved
	stale.Anchors = slices.Clone(saved.Anchors)
	stale.Anchors[0].Quote.Exact = "changed at the same millisecond"
	version := saved
	version.UpdatedAt--
	for name, in := range map[string]WorkspaceBatchInput{
		"stale groups":      {DocID: doc, Changes: []WorkspaceChange{}, BeforeGroups: []CardGroup{}, AfterGroups: groups},
		"unexpected member": {DocID: doc, Changes: []WorkspaceChange{}, BeforeGroups: groups, AfterGroups: []CardGroup{}},
		"existing id":       {DocID: doc, Changes: add.Changes},
		"stale content":     {DocID: doc, Changes: []WorkspaceChange{{ID: saved.ID, Before: &stale}}},
		"stale version":     {DocID: doc, Changes: []WorkspaceChange{{ID: saved.ID, Before: &version}}},
	} {
		if _, err := s.ApplyWorkspaceBatch(ctx, in); !errors.Is(err, ErrInvalidInput) || !strings.Contains(err.Error(), "conflict") {
			t.Fatalf("%s expected conflict: %v", name, err)
		}
	}
	verify(&saved, groups)
	out, err = s.ApplyWorkspaceBatch(ctx, remove)
	if err != nil || !slices.Equal(out.Deleted, []string{saved.ID}) || out.Cards == nil {
		t.Fatalf("delete: %+v %v", out, err)
	}
	verify(nil, []CardGroup{})
	if _, err := s.ApplyWorkspaceBatch(ctx, remove); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("stale delete: %v", err)
	}
	add.Changes[0].After = &saved
	out, err = s.ApplyWorkspaceBatch(ctx, add)
	if err != nil || len(out.Cards) != 1 {
		t.Fatalf("restore: %+v %v", out, err)
	}
	saved.UpdatedAt = out.Cards[0].UpdatedAt
	verify(&saved, groups)
	edited := saved
	edited.BodyMarkdown = "new note"
	edited.GroupID = ""
	remove.Changes[0].After = &edited
	out, err = s.ApplyWorkspaceBatch(ctx, remove)
	if err != nil || len(out.Cards) != 1 {
		t.Fatalf("dissolve: %+v %v", out, err)
	}
	edited.UpdatedAt = out.Cards[0].UpdatedAt
	verify(&edited, []CardGroup{})
}

func TestWorkspaceBatchLimitsAndOwnership(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	card := ReadingCard{ID: "test", DocID: "md:book", SourceOrigin: "local", Role: "synthesis", Color: "sky"}
	in := WorkspaceBatchInput{DocID: card.DocID, Changes: []WorkspaceChange{{ID: card.ID, After: &card}}}
	readonly, err := OpenReadOnly(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer readonly.Close()
	if _, err := readonly.ApplyWorkspaceBatch(ctx, in); !errors.Is(err, ErrWorkspaceReadOnly) {
		t.Fatalf("readonly: %v", err)
	}
	invalid := func(name string, input WorkspaceBatchInput) {
		t.Helper()
		if _, err := s.ApplyWorkspaceBatch(ctx, input); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	invalid("empty", WorkspaceBatchInput{DocID: in.DocID, Changes: []WorkspaceChange{}})
	invalid("unpaired", WorkspaceBatchInput{DocID: in.DocID, Changes: in.Changes, BeforeGroups: []CardGroup{}})
	invalid("duplicate", WorkspaceBatchInput{DocID: in.DocID, Changes: []WorkspaceChange{in.Changes[0], in.Changes[0]}})
	invalid("excess count", WorkspaceBatchInput{DocID: in.DocID, Changes: make([]WorkspaceChange, 201)})
	invalid("foreign document", WorkspaceBatchInput{DocID: "md:other", Changes: in.Changes})
	invalid("oversize reader state", WorkspaceBatchInput{DocID: in.DocID, Changes: in.Changes, BeforeGroups: []CardGroup{}, AfterGroups: []CardGroup{{ID: "g", Title: strings.Repeat("a", 64<<10)}}})
	card.GroupID = "missing"
	invalid("missing group", in)
	card.GroupID = ""
	card.BodyMarkdown = strings.Repeat("a", 32<<10)
	invalid("oversize card", in)
	if n, err := s.CardCount(ctx, card.DocID); err != nil || n != 0 {
		t.Fatalf("unexpected writes: %d %v", n, err)
	}
}

func TestWorkspaceBatchConcurrentEdits(t *testing.T) {
	ctx := t.Context()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	saved, err := s.UpsertCard(ctx, ReadingCard{DocID: "md:book", Role: "synthesis", Color: "sky"})
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, title := range []string{"left", "right"} {
		go func() {
			edited := saved
			edited.Title = title
			<-start
			_, err := s.ApplyWorkspaceBatch(ctx, WorkspaceBatchInput{DocID: saved.DocID, Changes: []WorkspaceChange{{ID: saved.ID, Before: &saved, After: &edited}}})
			results <- err
		}()
	}
	close(start)
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, ErrInvalidInput) || !strings.Contains(second.Error(), "conflict") {
		t.Fatalf("expected one save and one conflict, got %v and %v", first, second)
	}
}
