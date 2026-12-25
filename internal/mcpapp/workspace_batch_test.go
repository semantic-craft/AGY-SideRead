package mcpapp

import (
	"errors"
	"testing"

	"agy-sideread/internal/store"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestWorkspaceBatchPolicy(t *testing.T) {
	ctx := t.Context()
	a := newTestApp(t, "")
	const doc = "md:workspace"
	if err := a.store.TouchDoc(ctx, store.RecentDoc{DocID: doc, Kind: "markdown"}); err != nil {
		t.Fatal(err)
	}
	card := store.ReadingCard{ID: "card", DocID: doc, Role: "highlight", Color: "sky", SourceOrigin: "local",
		Anchors: []store.CardAnchor{{ID: "anchor", DocID: doc, ChapterHref: "ch", Kind: "flow", StartBlockID: "start", Quote: store.TextQuote{Exact: "selection"}}}}
	check := func(want error) {
		t.Helper()
		_, err := a.workspaceBatch(ctx, WorkspaceBatchInput{DocID: doc, Changes: []store.WorkspaceChange{{ID: card.ID, After: &card}}})
		if !errors.Is(err, want) {
			t.Fatalf("expected %v, got %v", want, err)
		}
	}
	card.ID = "zotero-ann:readonly"
	check(ErrPolicyDenied)
	card.ID = "card"
	card.SourceOrigin = "zotero-readonly"
	check(ErrPolicyDenied)
	card.SourceOrigin = "local"
	card.ItemKey = "unrelated"
	check(ErrInvalidInput)
	card.ItemKey = ""
	card.Anchors[0].DocID = "md:missing"
	check(ErrNotFound)
	card.Anchors[0].DocID = doc
	check(nil)
}

func TestWorkspaceBatchWire(t *testing.T) {
	ctx := t.Context()
	a := newTestApp(t, "")
	const doc = "md:workspace"
	if err := a.store.TouchDoc(ctx, store.RecentDoc{DocID: doc, Kind: "markdown"}); err != nil {
		t.Fatal(err)
	}
	addAppTool(a, "batch_test", "Exercise workspace wire format", toolAnnotations(false, true, false), a.workspaceBatch)
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	server, err := a.Connect(ctx, serverTransport)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "batch-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	groups := []store.CardGroup{{ID: "g", Title: "Writing", Color: "amber"}}
	card := store.ReadingCard{ID: "write", DocID: doc, GroupID: "g", SourceOrigin: "local", Role: "synthesis", Color: "amber", Anchors: []store.CardAnchor{}}
	const name = "sideread_app_batch_test"
	result := callTool(t, ctx, session, name, WorkspaceBatchInput{DocID: doc, Changes: []store.WorkspaceChange{{ID: card.ID, After: &card}}, BeforeGroups: []store.CardGroup{}, AfterGroups: groups})
	saved := result["cards"].([]any)[0]
	callTool(t, ctx, session, name, map[string]any{"docId": doc, "changes": []any{map[string]any{"id": card.ID, "before": saved}}})
	callTool(t, ctx, session, name, WorkspaceBatchInput{DocID: doc, Changes: []store.WorkspaceChange{}, BeforeGroups: groups, AfterGroups: []store.CardGroup{}})
	state, err := a.store.ReaderState(ctx, doc)
	if err != nil || len(state.Groups) != 0 {
		t.Fatalf("explicit empty group list: %+v %v", state, err)
	}
}
