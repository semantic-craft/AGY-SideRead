package mcpapp

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const noteDraftTool = "sideread_app_note_drafts"

func TestNoteDraftsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	ctx, session := stdioTestSession(t, dir, "")
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var meta mcp.Meta
	for _, tool := range tools.Tools {
		if tool.Name == noteDraftTool {
			meta = tool.Meta
		}
	}
	if !reflect.DeepEqual(meta, mcp.Meta{"ui": map[string]any{"visibility": []any{"app"}}}) {
		t.Fatalf("expected app-only %s, got metadata %v", noteDraftTool, meta)
	}

	var docs []string
	for _, name := range []string{"first.md", "second.md"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("# Reading"), 0600); err != nil {
			t.Fatal(err)
		}
		target := callTool(t, ctx, session, "open_sideread", map[string]any{"markdownPath": path})
		docs = append(docs, target["targetDocId"].(string))
	}
	const key = "reader's draft"
	const payload = `{"text":"未完成","id":9007199254740993}`
	for _, row := range []struct {
		doc, body string
		stamp     int
	}{
		{docs[0], "{}", 1}, {docs[1], "{}", 2},
		{docs[0], payload, 3}, {docs[0], "{}", 2},
	} {
		out := callTool(t, ctx, session, noteDraftTool, map[string]any{
			"op": "upsert", "docId": row.doc, "draftKey": key, "chapterHref": "document.md",
			"payloadJson": row.body, "updatedAt": row.stamp,
		})
		if out["ok"] != true {
			t.Fatalf("upsert: %v", out)
		}
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, session = stdioTestSession(t, dir, "")
	list := func(doc string) any {
		t.Helper()
		return callTool(t, ctx, session, noteDraftTool, map[string]any{"op": "list", "docId": doc})["drafts"]
	}
	want := []any{map[string]any{
		"docId": docs[0], "draftKey": key, "chapterHref": "document.md",
		"payloadJson": payload, "updatedAt": float64(3),
	}}
	if got := list(docs[0]); !reflect.DeepEqual(got, want) {
		t.Fatalf("reopened drafts: %v, want %v", got, want)
	}
	for range 2 {
		out := callTool(t, ctx, session, noteDraftTool, map[string]any{"op": "delete", "docId": docs[0], "draftKey": key})
		if out["ok"] != true {
			t.Fatalf("delete: %v", out)
		}
	}
	if got := list(docs[0]); !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("drafts after delete: %v", got)
	}
	if got := list(docs[1]).([]any); len(got) != 1 || got[0].(map[string]any)["docId"] != docs[1] {
		t.Fatalf("other document after delete: %v", got)
	}
}

func TestNoteDraftsListPages(t *testing.T) {
	dir := t.TempDir()
	ctx, session := stdioTestSession(t, dir, "")
	path := filepath.Join(dir, "pages.md")
	if err := os.WriteFile(path, []byte("# Pages"), 0600); err != nil {
		t.Fatal(err)
	}
	doc := callTool(t, ctx, session, "open_sideread", map[string]any{"markdownPath": path})["targetDocId"]
	// Each 32 KiB payload grows further when '<' is escaped on the wire.
	payload := `"` + strings.Repeat("x<", 16383) + `"`
	for i := 32; i > 0; i-- {
		callTool(t, ctx, session, noteDraftTool, map[string]any{
			"op": "upsert", "docId": doc, "draftKey": strconv.Itoa(i), "chapterHref": "ch",
			"payloadJson": payload, "updatedAt": i,
		})
	}
	args := map[string]any{"op": "list", "docId": doc}
	remaining := 32
	for {
		page := callTool(t, ctx, session, noteDraftTool, args)
		rows := page["drafts"].([]any)
		if len(rows) == 0 || len(rows) >= 32 {
			t.Fatalf("unexpected page size %d", len(rows))
		}
		for _, row := range rows {
			draft := row.(map[string]any)
			if draft["draftKey"] != strconv.Itoa(remaining) || draft["payloadJson"] != payload {
				t.Fatalf("missing or corrupt draft %d", remaining)
			}
			remaining--
		}
		if remaining == 0 && page["nextOffset"] == nil {
			break
		}
		if page["nextOffset"] != float64(32-remaining) {
			t.Fatalf("nextOffset = %v with %d drafts remaining", page["nextOffset"], remaining)
		}
		args["offset"] = page["nextOffset"]
	}
}

func TestNoteDraftsValidation(t *testing.T) {
	dir := t.TempDir()
	ctx, session := stdioTestSession(t, dir, "")
	path := filepath.Join(dir, "draft.md")
	if err := os.WriteFile(path, []byte("# Draft"), 0600); err != nil {
		t.Fatal(err)
	}
	doc := callTool(t, ctx, session, "open_sideread", map[string]any{"markdownPath": path})["targetDocId"]
	atLimit := `"` + strings.Repeat("界", 10922) + `"`
	args := map[string]any{"op": "upsert", "docId": doc, "draftKey": "k", "chapterHref": "ch", "payloadJson": atLimit, "updatedAt": 1}
	callTool(t, ctx, session, noteDraftTool, args)
	for _, tc := range []struct {
		field string
		value any
	}{
		{"op", "clear"}, {"docId", " "}, {"docId", "md:unknown"}, {"draftKey", " "},
		{"draftKey", strings.Repeat("<", 175000)},
		{"chapterHref", ""}, {"payloadJson", "{"}, {"payloadJson", atLimit + " "}, {"updatedAt", nil},
	} {
		old := args[tc.field]
		args[tc.field] = tc.value
		if tc.value == nil {
			delete(args, tc.field)
		}
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: noteDraftTool, Arguments: args})
		if err != nil || !result.IsError {
			t.Errorf("invalid %s: expected tool error, got %v, %v", tc.field, result, err)
		}
		args[tc.field] = old
	}
	for _, invalid := range []map[string]any{{"op": "delete", "docId": doc}, {"op": "list", "docId": doc, "offset": -1}} {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: noteDraftTool, Arguments: invalid})
		if err != nil || !result.IsError {
			t.Fatalf("invalid arguments %v: %v, %v", invalid, result, err)
		}
	}
	out := callTool(t, ctx, session, noteDraftTool, map[string]any{"op": "list", "docId": doc})
	if rows := out["drafts"].([]any); len(rows) != 1 || rows[0].(map[string]any)["payloadJson"] != atLimit {
		t.Fatal("invalid request changed the saved 32 KiB draft")
	}
}
