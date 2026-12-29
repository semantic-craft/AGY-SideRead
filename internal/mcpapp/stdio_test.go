package mcpapp

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"agy-sideread/internal/discovery"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/net/html"
	_ "modernc.org/sqlite"
)

func TestStdioChild(t *testing.T) {
	if os.Getenv("AGY_SIDEREAD_STDIO_CHILD") != "1" {
		return
	}
	app, err := New(os.Getenv("AGY_SIDEREAD_TEST_ZOTERO"), os.Getenv("AGY_SIDEREAD_TEST_DATA"), os.Getenv("AGY_SIDEREAD_TEST_HTML"))
	if err == nil {
		err = app.Run(context.Background())
		app.Close()
	}
	if err != nil {
		os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(1)
	}
	os.Exit(0)
}

func TestStdioReaderFlow(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "reading.md")
	imagePath := filepath.Join(dir, "local.png")
	imageFile, err := os.Create(imagePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(imageFile, image.NewRGBA(image.Rect(0, 0, 12, 12))); err != nil {
		t.Fatal(err)
	}
	if err := imageFile.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# Reader Test\n\nA verbatim 法理学与pragmatic phrase.\n\n## More\n\nLater text.\n\n![local](local.png)"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, session := stdioTestSession(t, dir, "")
	assertToolContract(t, ctx, session)
	assertResource(t, ctx, session, "SideRead")

	call := func(name string, args any) map[string]any {
		t.Helper()
		return callTool(t, ctx, session, name, args)
	}
	if got := call("open_sideread", map[string]any{}); !reflect.DeepEqual(got, map[string]any{"initialView": "shelf"}) {
		t.Fatalf("empty open: %+v", got)
	}
	bootstrap := call("sideread_app_bootstrap", map[string]any{})
	if bootstrap["passages"] != true || bootstrap["passageProvider"] != nil || bootstrap["deepLinks"] != nil || bootstrap["zoteroAvailable"] != false || bootstrap["zoteroError"] == "" ||
		bootstrap["prefs"].(map[string]any)["fontSize"] != float64(15) {
		t.Fatalf("bootstrap without Zotero: %+v", bootstrap)
	}
	target := call("open_sideread", map[string]any{"markdownPath": path})
	id, _ := target["targetDocId"].(string)
	if target["initialView"] != "reader" || !strings.HasPrefix(id, "md:") {
		t.Fatalf("markdown target: %+v", target)
	}
	doc := map[string]any{"docId": id}
	list := call("sideread_app_list_books", map[string]any{"filter": "markdown", "limit": 1, "offset": 0, "query": "reader"})
	if list["total"] != float64(1) || len(list["items"].([]any)) != 1 {
		t.Fatalf("Markdown list: %+v", list)
	}
	modelList := call("sideread_list_library", map[string]any{"filter": "recent", "limit": 1})
	if len(modelList["items"].([]any)) != 1 {
		t.Fatalf("model shelf: %+v", modelList)
	}
	open := call("sideread_app_open_book", doc)
	ch := open["initialChapter"].(map[string]any)
	if open["spineCount"] != float64(1) || ch["chapterHref"] != "document.md" || !strings.Contains(ch["html"].(string), `data-block-id="b1"`) {
		t.Fatalf("opened book: %+v", open)
	}
	asset := call("sideread_app_get_asset", map[string]any{"docId": id, "assetHref": "local.png"})
	if asset["mimeType"] != "image/png" || !strings.HasPrefix(asset["dataUri"].(string), "data:image/png;base64,") {
		t.Fatalf("chapter asset: %+v", asset)
	}
	call("sideread_app_save_prefs", map[string]any{"fontFamily": "sans", "fontSize": 16, "lineHeight": 1.8, "themeMode": "dark"})
	call("sideread_app_save_progress", map[string]any{"docId": id, "chapterHref": "document.md", "spineIndex": 0,
		"blockId": "b1", "offsetRatio": .3, "percent": 30})
	highlight := call("sideread_app_upsert_card", map[string]any{
		"docId": id, "role": "highlight", "color": "sky", "bodyMarkdown": "note from test",
		"anchors": []any{map[string]any{
			"chapterHref": "document.md", "kind": "flow", "startBlockId": "b1",
			"quote": map[string]any{"exact": "法理学与pragmatic"},
		}},
	})["card"].(map[string]any)
	tooLarge, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "sideread_app_upsert_card", Arguments: map[string]any{
		"docId": id, "role": "highlight", "color": "amber",
		"anchors": []any{map[string]any{
			"chapterHref": "document.md", "kind": "flow", "startBlockId": "b1",
			"quote": map[string]any{"exact": strings.Repeat("<", 200_000)},
		}},
	}})
	if err != nil || !tooLarge.IsError {
		t.Fatalf("oversized card: %+v %v", tooLarge, err)
	}
	if chapter := call("sideread_app_get_chapter", doc); len(chapter["highlights"].([]any)) != 1 || chapter["highlightsTruncated"] != nil {
		t.Fatalf("chapter highlights: %+v", chapter)
	}
	for _, scope := range []string{"chapter", "book"} {
		search := call("sideread_app_search_book", map[string]any{"docId": id, "scope": scope, "query": "法理学", "chapterHref": "document.md"})
		if len(search["matches"].([]any)) != 1 || search["indexed"] != (scope == "book") {
			t.Fatalf("%s search: %+v", scope, search)
		}
	}
	citation := call("sideread_app_build_context", map[string]any{"docId": id, "mode": "selection", "chapterHref": "document.md",
		"blockId": "b1", "quote": "法理学与pragmatic", "note": "note from test"})["markdownText"].(string)
	for _, want := range []string{"Reader Test", path, "b1", "> 法理学与pragmatic", "note from test"} {
		if !strings.Contains(citation, want) {
			t.Errorf("citation missing %q: %s", want, citation)
		}
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	override := filepath.Join(dir, "override.html")
	if err := os.WriteFile(override, []byte("<!doctype html><title>Custom pane</title>"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, session = stdioTestSession(t, dir, override)
	assertResource(t, ctx, session, "Custom pane")
	boot := call("sideread_app_bootstrap", map[string]any{})
	if boot["activeDocId"] != id || boot["prefs"].(map[string]any)["themeMode"] != "dark" {
		t.Fatalf("restarted app state: %+v", boot)
	}
	resume := call("open_sideread", map[string]any{})
	if resume["resume"] != true || resume["targetBlockId"] != "b1" || resume["targetChapterHref"] != "document.md" {
		t.Fatalf("resume target: %+v", resume)
	}
	for _, args := range []map[string]any{doc, {"markdownPath": path}} {
		if got := call("open_sideread", args); got["resume"] != true || got["targetDocId"] != id {
			t.Fatalf("implicit positions must be resumable: %+v", got)
		}
	}
	for _, args := range []map[string]any{
		{"docId": id, "chapterHref": "document.md"},
		{"docId": id, "blockId": "b0"},
	} {
		if got := call("open_sideread", args); got["resume"] == true ||
			got["targetChapterHref"] != args["chapterHref"] || got["targetBlockId"] != args["blockId"] {
			t.Fatalf("explicit destination changed: %+v -> %+v", args, got)
		}
	}
	contextResult := call("sideread_get_reading_context", map[string]any{"includeHighlights": true})
	if !strings.Contains(contextResult["chapterExcerpt"].(string), "法理学与pragmatic") ||
		contextResult["progress"].(map[string]any)["percent"] != float64(30) || len(contextResult["highlights"].([]any)) != 1 {
		t.Fatalf("model context after restart: %+v", contextResult)
	}
	call("sideread_app_delete_card", map[string]any{"id": highlight["id"]})
	if got := call("sideread_app_list_highlights", doc); len(got["highlights"].([]any)) != 0 {
		t.Fatalf("highlight delete: %+v", got)
	}
	t.Log("stdio tool metadata, resource, Markdown reading, search, citation and restart persistence verified")
}

func TestStdioHighlightPaging(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "highlights.md")
	if err := os.WriteFile(path, []byte("A readable quote.\n\n"+strings.Repeat("padding ", 120_000)), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, session := stdioTestSession(t, dir, "")
	call := func(t *testing.T, name string, args any) map[string]any {
		t.Helper()
		return callTool(t, ctx, session, "sideread_app_"+name, args)
	}
	book := call(t, "open_book", map[string]any{"markdownPath": path})["book"].(map[string]any)
	doc := map[string]any{"docId": book["docId"]}
	const chapterHref, count = "document.md", 90
	cardArgs := func(href, note string) map[string]any {
		return map[string]any{
			"docId": book["docId"], "role": "highlight", "color": "amber", "bodyMarkdown": note,
			"anchors": []any{map[string]any{
				"chapterHref": href, "kind": "flow", "startBlockId": "b0",
				"quote": map[string]any{"exact": "A readable quote."},
			}},
		}
	}
	var wantIDs []string
	for range count {
		card := call(t, "upsert_card", cardArgs(chapterHref, strings.Repeat("笔", 4800)))["card"].(map[string]any)
		wantIDs = append(wantIDs, card["id"].(string))
	}
	otherCard := call(t, "upsert_card", cardArgs("another.xhtml", ""))["card"].(map[string]any)
	otherID := otherCard["id"].(string)
	t.Run("size limit", func(t *testing.T) {
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "sideread_app_upsert_card", Arguments: cardArgs(chapterHref, strings.Repeat("笔", 12000))})
		if err != nil || !res.IsError {
			t.Fatalf("expected 32 KiB card rejection, got error=%v, result.IsError=%v", err, res != nil && res.IsError)
		}
	})
	extractIDs := func(items []any) []string {
		ids := make([]string, len(items))
		for i, item := range items {
			ids[i] = item.(map[string]any)["id"].(string)
		}
		return ids
	}
	load := func(t *testing.T, initial []any, chapter string) []any {
		all := initial
		for {
			page := call(t, "list_highlights", map[string]any{"docId": book["docId"], "chapterHref": chapter, "offset": len(all)})
			rows := page["highlights"].([]any)
			size, err := json.Marshal(page)
			if err != nil || len(size) > 512<<10 {
				t.Fatalf("list page is %d bytes, marshal error: %v", len(size), err)
			}
			all = append(all, rows...)
			if page["hasMore"] != true {
				return all
			}
			if len(rows) == 0 {
				t.Fatal("pagination did not advance")
			}
		}
	}
	for _, name := range []string{"open_book", "get_chapter"} {
		t.Run(name, func(t *testing.T) {
			chapter := call(t, name, doc)
			if name == "open_book" {
				chapter = chapter["initialChapter"].(map[string]any)
			}
			inline := chapter["highlights"].([]any)
			if chapter["highlightsTruncated"] != true || len(inline) == 0 || len(inline) >= count {
				t.Fatalf("expected a truncated chapter with inline highlights, got %d, truncated=%v", len(inline), chapter["highlightsTruncated"])
			}
			if got := extractIDs(load(t, inline, chapterHref)); !reflect.DeepEqual(got, wantIDs) {
				t.Fatalf("chapter paging returned %d highlights, want %d in order", len(got), len(wantIDs))
			}
		})
	}
	t.Run("list and delete", func(t *testing.T) {
		first := call(t, "list_highlights", doc)
		if first["hasMore"] != true {
			t.Fatal("whole-book list did not return hasMore")
		}
		if got := extractIDs(load(t, first["highlights"].([]any), "")); !reflect.DeepEqual(got, append(append([]string(nil), wantIDs...), otherID)) {
			t.Fatalf("whole-book paging returned %d highlights, want %d in order", len(got), count+1)
		}
		call(t, "delete_card", map[string]any{"id": wantIDs[2]})
		page := call(t, "list_highlights", map[string]any{"docId": book["docId"], "chapterHref": chapterHref, "limit": 1, "offset": 2})
		if page["hasMore"] != true || !reflect.DeepEqual(extractIDs(page["highlights"].([]any)), wantIDs[3:4]) {
			t.Fatal("limit/offset did not yield the next highlight after deletion")
		}
	})
}

func TestStdioOversizedMarkdown(t *testing.T) {
	for _, name := range []string{"open_sideread", "sideread_app_open_book"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "oversized.md")
			if err := os.WriteFile(path, []byte(strings.Repeat("abcdef ", 180_000)), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, session := stdioTestSession(t, dir, "")
			out, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: map[string]any{"markdownPath": path}})
			if err != nil || !out.IsError || len(out.Content) != 1 {
				t.Errorf("expected a Markdown size error, got %+v %v", out, err)
			} else if msg, ok := out.Content[0].(*mcp.TextContent); !ok || !strings.Contains(msg.Text, "Markdown file rendered output exceeds the 1 MB SideRead response limit") {
				t.Errorf("unexpected size error: %+v", out.Content[0])
			}
			if got := callTool(t, ctx, session, "sideread_app_list_books", map[string]any{"filter": "markdown"}); got["total"] != float64(0) {
				t.Errorf("rejected Markdown entered recent_docs: %+v", got)
			}
			if got := callTool(t, ctx, session, "open_sideread", map[string]any{}); got["initialView"] != "shelf" || got["targetDocId"] != nil {
				t.Errorf("default open resumed a rejected Markdown file: %+v", got)
			}
		})
	}
}

func TestStdioMarkdownRecentsAndSearch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "search.md")
	content := strings.Repeat("needle exact\n\n", 100) + "needle extra\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, session := stdioTestSession(t, dir, "")
	opened := callTool(t, ctx, session, "sideread_app_open_book", map[string]any{"markdownPath": path})
	id := opened["book"].(map[string]any)["docId"]
	t.Run("search cap", func(t *testing.T) {
		for _, c := range []struct {
			query     string
			truncated bool
		}{{"needle", true}, {"exact", false}} {
			got := callTool(t, ctx, session, "sideread_app_search_book", map[string]any{"docId": id, "scope": "book", "query": c.query})
			if len(got["matches"].([]any)) != 100 || (got["truncated"] == true) != c.truncated {
				t.Errorf("search %q: %d matches, truncated=%v", c.query, len(got["matches"].([]any)), got["truncated"])
			}
		}
	})
	t.Run("deleted local book", func(t *testing.T) {
		assertRecent := func(want int) {
			t.Helper()
			list := callTool(t, ctx, session, "sideread_app_list_books", map[string]any{"filter": "markdown"})
			boot := callTool(t, ctx, session, "sideread_app_bootstrap", map[string]any{})
			if list["total"] != float64(want) || len(boot["recent"].([]any)) != want {
				t.Fatalf("expected %d recent Markdown books, got list=%+v, bootstrap=%+v", want, list, boot)
			}
		}
		assertRecent(1)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		assertRecent(0)
	})
}

func stdioTestSession(t *testing.T, dir, override string) (context.Context, *mcp.ClientSession) {
	t.Helper()
	return stdioTestSessionWithZotero(t, dir, filepath.Join(dir, "absent"), override)
}

func stdioTestSessionWithZotero(t *testing.T, dir, zoteroDir, override string) (context.Context, *mcp.ClientSession) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestStdioChild$")
	cmd.Env = append(os.Environ(), "AGY_SIDEREAD_STDIO_CHILD=1", "AGY_SIDEREAD_TEST_ZOTERO="+zoteroDir,
		"AGY_SIDEREAD_TEST_DATA="+filepath.Join(dir, "data"), "AGY_SIDEREAD_TEST_HTML="+override)
	return stdioSession(t, cmd)
}

func TestStdioBinarySmoke(t *testing.T) {
	binary := os.Getenv("AGY_SIDEREAD_TEST_BINARY")
	if binary == "" {
		t.Skip("scripts/check runs this against the built binary")
	}
	dir := t.TempDir()
	cmd := exec.Command(binary, "--zotero-dir", filepath.Join(dir, "missing"), "--data-dir", filepath.Join(dir, "data"))
	cmd.Env = append(os.Environ(), "AGY_SIDEREAD_ZOTERO_DIR=", "AGY_SIDEREAD_DATA_DIR=", "AGY_SIDEREAD_HTML_PATH=", "SIDEREAD_PASSAGES=", "SIDEREAD_HOST=")
	ctx, session := stdioSession(t, cmd)
	assertToolContract(t, ctx, session)
	page := assertResource(t, ctx, session, "")
	if len(page) >= 10<<20 {
		t.Fatalf("embedded pane exceeds size limit: %d bytes", len(page))
	}
	tokens := html.NewTokenizer(strings.NewReader(page))
	scripts, styles := 0, 0
	for {
		kind := tokens.Next()
		if kind == html.ErrorToken {
			if tokens.Err() != io.EOF {
				t.Fatal(tokens.Err())
			}
			break
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		tag := tokens.Token()
		switch tag.Data {
		case "script":
			scripts++
			for _, attr := range tag.Attr {
				if attr.Key == "src" {
					t.Fatalf("embedded pane references a separate script: %q", attr.Val)
				}
			}
		case "style":
			styles++
		case "link", "iframe", "form":
			t.Fatalf("unexpected <%s> in embedded pane", tag.Data)
		}
	}
	if scripts != 1 || styles != 1 {
		t.Fatalf("expected one inline script and style, got %d scripts and %d styles", scripts, styles)
	}
	t.Logf("initialize, tools/list (26), resources/read (single-file MCP App HTML, %d bytes) passed", len(page))
	t.Run("host modes", func(t *testing.T) { testStdioHostModes(t, binary) })
	t.Run("reference CLI", func(t *testing.T) { testReferenceCLI(t, binary) })
}

func stdioSession(t *testing.T, cmd *exec.Cmd) (context.Context, *mcp.ClientSession) {
	t.Helper()
	cmd.Stderr = os.Stderr
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	client := mcp.NewClient(&mcp.Implementation{Name: "sideread-test", Version: "0.2.0"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	if session.InitializeResult().ServerInfo.Name != "agy-sideread" {
		t.Fatalf("unexpected initialize result: %+v", session.InitializeResult())
	}
	return ctx, session
}

func assertToolContract(t *testing.T, ctx context.Context, session *mcp.ClientSession) {
	t.Helper()
	got, err := session.ListTools(ctx, nil)
	if err != nil || len(got.Tools) != 26 {
		t.Fatalf("tools/list: %+v %v", got, err)
	}
	appNames := map[string]bool{
		"workspace_batch": true, "workspace_channel": true, "note_drafts": true,
		"passages": true, "citation": true, "bootstrap": true, "clear_recommendations": true, "list_books": true, "open_book": true, "get_chapter": true, "get_asset": true,
		"save_progress": true, "save_prefs": true, "list_highlights": true, "upsert_card": true,
		"delete_card": true, "list_cards": true, "save_reader_state": true, "search_book": true, "build_context": true,
	}
	modelNames := map[string]bool{
		"open_sideread":                true,
		"sideread_list_library":        true,
		"sideread_get_reading_context": true,
		"sideread_set_recommendations": true,
		"sideread_query":               true,
		"sideread_act":                 true,
	}
	seen := map[string]bool{}
	appCount, modelCount := 0, 0
	var modelTools []*mcp.Tool
	for _, tool := range got.Tools {
		seen[tool.Name] = true
		if tool.Annotations == nil {
			t.Errorf("%s missing ToolAnnotations", tool.Name)
		} else {
			if tool.Annotations.OpenWorldHint == nil || *tool.Annotations.OpenWorldHint {
				t.Errorf("%s OpenWorldHint = %v, want false", tool.Name, tool.Annotations.OpenWorldHint)
			}
			if tool.Annotations.DestructiveHint == nil {
				t.Errorf("%s DestructiveHint is nil", tool.Name)
			}
		}
		ui, _ := tool.Meta["ui"].(map[string]any)
		if suffix, appOnly := strings.CutPrefix(tool.Name, "sideread_app_"); appOnly {
			appCount++
			if !appNames[suffix] || !reflect.DeepEqual(ui["visibility"], []any{"app"}) {
				t.Errorf("%s metadata: %+v", tool.Name, tool.Meta)
			}
			if tool.Name == "sideread_app_clear_recommendations" && tool.Annotations != nil {
				if tool.Annotations.ReadOnlyHint || !*tool.Annotations.DestructiveHint || !tool.Annotations.IdempotentHint {
					t.Errorf("sideread_app_clear_recommendations annotations = %+v", tool.Annotations)
				}
			}
		} else {
			modelCount++
			modelTools = append(modelTools, tool)
			if !modelNames[tool.Name] {
				t.Errorf("unexpected model-visible tool %s", tool.Name)
			}
			switch tool.Name {
			case "open_sideread":
				want := []any{map[string]any{"type": "aux_pane", "title": "SideRead"}, map[string]any{"type": "global", "title": "SideRead"}}
				antigravity, _ := tool.Meta["com.google.antigravity/ui"].(map[string]any)
				if ui["resourceUri"] != "ui://sideread/pane.html" || !reflect.DeepEqual(ui["visibility"], []any{"model", "app"}) || !reflect.DeepEqual(antigravity["entrypoints"], want) {
					t.Errorf("open tool metadata: %+v", tool.Meta)
				}
			case "sideread_set_recommendations":
				if ui["visibility"] != nil {
					t.Errorf("sideread_set_recommendations must be model-visible, got visibility=%+v", ui["visibility"])
				}
				if tool.Annotations != nil && (tool.Annotations.ReadOnlyHint || *tool.Annotations.DestructiveHint || !tool.Annotations.IdempotentHint) {
					t.Errorf("sideread_set_recommendations annotations = %+v", tool.Annotations)
				}
			case "sideread_get_reading_context", "sideread_query", "sideread_act":
				if !reflect.DeepEqual(ui["visibility"], []any{"model"}) {
					t.Errorf("%s visibility = %+v, want [model]", tool.Name, ui["visibility"])
				}
			}
			if tool.Name == "sideread_query" && tool.Annotations != nil {
				if !tool.Annotations.ReadOnlyHint || !tool.Annotations.IdempotentHint || *tool.Annotations.DestructiveHint {
					t.Errorf("sideread_query annotations = %+v", tool.Annotations)
				}
			}
			if tool.Name == "sideread_act" && tool.Annotations != nil {
				if tool.Annotations.ReadOnlyHint || !*tool.Annotations.DestructiveHint {
					t.Errorf("sideread_act annotations = %+v", tool.Annotations)
				}
			}
		}
	}
	if appCount != len(appNames) || modelCount != 6 {
		t.Fatalf("tool counts: app=%d model=%d, want 20 and 6", appCount, modelCount)
	}
	for name := range modelNames {
		if !seen[name] {
			t.Errorf("missing public tool %s", name)
		}
	}
	for _, pruned := range []string{"sideread_app_upsert_highlight", "sideread_app_delete_highlight"} {
		if seen[pruned] {
			t.Errorf("pruned tool %s is still registered", pruned)
		}
	}
	modelWire, err := json.Marshal(modelTools)
	if err != nil {
		t.Fatal(err)
	}
	if len(modelWire) >= 16<<10 {
		t.Errorf("model-visible tools/list JSON = %d bytes, want < 16384", len(modelWire))
	}
}

func assertResource(t *testing.T, ctx context.Context, session *mcp.ClientSession, contains string) string {
	t.Helper()
	const uri = "ui://sideread/pane.html"
	result, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri})
	if err != nil || len(result.Contents) != 1 {
		t.Fatalf("resources/read: %+v %v", result, err)
	}
	resource := result.Contents[0]
	ui, _ := resource.Meta["ui"].(map[string]any)
	if resource.URI != uri || resource.MIMEType != "text/html;profile=mcp-app" || ui["prefersBorder"] != false ||
		!strings.Contains(strings.ToLower(resource.Text), "<!doctype html>") || !strings.Contains(resource.Text, contains) {
		t.Fatalf("invalid MCP UI resource: uri=%q, MIME=%q, bytes=%d", resource.URI, resource.MIMEType, len(resource.Text))
	}
	return resource.Text
}

func callTool(t *testing.T, ctx context.Context, session *mcp.ClientSession, name string, args any) map[string]any {
	t.Helper()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil || result.IsError {
		t.Fatalf("tools/call %s: %+v %v", name, result, err)
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var content map[string]any
	if err := json.Unmarshal(data, &content); err != nil {
		t.Fatal(err)
	}
	return content
}

func writeMinimalPDF(t *testing.T, path string) {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, 11)
	writeObj := func(id int, body string) {
		offsets[id] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", id, body)
	}
	s1 := "BT\n/F1 18 Tf\n72 720 Td\n(Active Reading Introduction) Tj\n/F1 12 Tf\n0 -36 Td\n(Spatial cards anchor ideas directly to pages.) Tj\nET"
	s2 := "BT\n/F1 16 Tf\n72 710 Td\n(Second Page Proofs) Tj\n/F1 12 Tf\n0 -34 Td\n(Cross-chapter multi-anchor synthesis verification.) Tj\nET"
	writeObj(1, "<< /Type /Catalog /Pages 2 0 R /Outlines 8 0 R >>")
	writeObj(2, "<< /Type /Pages /Kids [3 0 R 4 0 R 5 0 R] /Count 3 >>")
	writeObj(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 6 0 R >> >> /Contents 7 0 R >>")
	writeObj(4, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 6 0 R >> >> /Contents 10 0 R >>")
	writeObj(5, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>")
	writeObj(6, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	writeObj(7, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(s1), s1))
	writeObj(8, "<< /Type /Outlines /First 9 0 R /Last 9 0 R /Count 1 >>")
	writeObj(9, "<< /Title (Intro Bookmark) /Parent 8 0 R /Dest [3 0 R /XYZ 0 792 0] >>")
	writeObj(10, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(s2), s2))
	xrefStart := buf.Len()
	buf.WriteString("xref\n0 11\n0000000000 65535 f \n")
	for id := 1; id <= 10; id++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[id])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size 11 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xrefStart)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}

func pdfLibraryFixture(t *testing.T) (string, string, string) {
	t.Helper()
	dir := t.TempDir()
	zoteroDir := filepath.Join(dir, "zotero")
	if err := os.MkdirAll(zoteroDir, 0700); err != nil {
		t.Fatal(err)
	}
	zoteroPDF := filepath.Join(zoteroDir, "storage", "ZPDF1", "paper.pdf")
	writeMinimalPDF(t, zoteroPDF)
	localPDF := filepath.Join(dir, "local-monograph.pdf")
	writeMinimalPDF(t, localPDF)

	db, err := sql.Open("sqlite", filepath.Join(zoteroDir, "zotero.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		PRAGMA journal_mode = WAL;
		CREATE TABLE items(itemID INTEGER PRIMARY KEY, key TEXT, libraryID INTEGER);
		CREATE TABLE itemAttachments(itemID INTEGER, parentItemID INTEGER, contentType TEXT, path TEXT);
		CREATE TABLE itemAnnotations(itemID INTEGER PRIMARY KEY, parentItemID INTEGER, type INTEGER, authorName TEXT, text TEXT, comment TEXT, color TEXT, pageLabel TEXT, sortIndex TEXT, position TEXT, isExternal INT);
		CREATE TABLE deletedItems(itemID INTEGER);
		CREATE TABLE fields(fieldID INTEGER, fieldName TEXT);
		CREATE TABLE itemData(itemID INTEGER, fieldID INTEGER, valueID INTEGER);
		CREATE TABLE itemDataValues(valueID INTEGER, value TEXT);
		CREATE TABLE itemCreators(itemID INTEGER, creatorID INTEGER, creatorTypeID INTEGER, orderIndex INTEGER);
		CREATE TABLE creatorTypes(creatorTypeID INTEGER, creatorType TEXT);
		CREATE TABLE creators(creatorID INTEGER, firstName TEXT, lastName TEXT);
		CREATE TABLE collections(collectionID INTEGER, collectionName TEXT, parentCollectionID INTEGER, key TEXT);
		CREATE TABLE collectionItems(collectionID INTEGER, itemID INTEGER);
		CREATE TABLE deletedCollections(collectionID INTEGER);
		INSERT INTO items VALUES (1,'PARENT1',1),(2,'ZPDF1',1),(3,'ANN_HL',1),(4,'ANN_AREA',1);
		INSERT INTO itemAttachments VALUES (2,1,'application/pdf','storage:paper.pdf');
		INSERT INTO fields VALUES (1,'title');
		INSERT INTO itemData VALUES (1,1,1);
		INSERT INTO itemDataValues VALUES (1,'Zotero Active Paper');
		INSERT INTO creators VALUES (1,'Vannevar','Bush');
		INSERT INTO creatorTypes VALUES (1,'author');
		INSERT INTO itemCreators VALUES (1,1,1,0);
		INSERT INTO itemAnnotations VALUES
			(3,2,1,'','Spatial cards anchor ideas','Zotero highlight comment','#2ea8e5','1','00000|000100|000100','{"pageIndex":0,"rects":[[72,670,320,695]]}',0),
			(4,2,3,'','','Diagram area excerpt','#ffd400','1','00000|000200|000100','{"pageIndex":0,"rects":[[72,500,300,640]]}',0);
	`)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()

	return dir, zoteroDir, localPDF
}

func TestOptionalPassageChannels(t *testing.T) {
	_, zoteroDir, _ := pdfLibraryFixture(t)
	for _, host := range []Host{HostAGY, HostCodex, HostMCP} {
		app, err := NewWithOptions(Options{DataDir: t.TempDir(), ZoteroDir: zoteroDir, Host: host})
		if err != nil {
			t.Fatal(err)
		}
		app.discovery.Provider = testPassages{}
		result, err := app.passages(t.Context(), passageInput{DocID: "zotero:ZPDF1", Query: "ideas"})
		app.Close()
		if err != nil || result.Mode != "hybrid" || len(result.Matches) != 1 || result.Matches[0].Channels == nil {
			t.Fatalf("host=%v: omitted channels must serialize as an array: %+v %v", host, result, err)
		}
	}
}

func TestStdioPDFZoteroCardsReaderStateAndContext(t *testing.T) {
	dir, zoteroDir, localPDF := pdfLibraryFixture(t)
	ctx, session := stdioTestSessionWithZotero(t, dir, zoteroDir, "")
	call := func(name string, args any) map[string]any {
		t.Helper()
		return callTool(t, ctx, session, name, args)
	}

	localTarget := call("open_sideread", map[string]any{"pdfPath": localPDF})
	localDocID, _ := localTarget["targetDocId"].(string)
	if localTarget["initialView"] != "reader" || !strings.HasPrefix(localDocID, "pdf:") {
		t.Fatalf("open_sideread pdfPath failed: %+v", localTarget)
	}

	local := call("sideread_app_passages", map[string]any{"docId": localDocID, "query": "Spatial cards"})
	if local["mode"] != "keyword" || len(local["matches"].([]any)) != 1 || local["reason"] != nil {
		t.Fatalf("unexpected local passage results: %+v", local)
	}

	pdfList := call("sideread_app_list_books", map[string]any{"filter": "pdf"})
	if pdfList["total"] != float64(2) {
		t.Fatalf("expected 2 PDFs (Zotero + local), got %+v", pdfList)
	}
	for _, rawItem := range pdfList["items"].([]any) {
		item := rawItem.(map[string]any)
		if !strings.HasPrefix(item["coverDataUri"].(string), "data:image/jpeg;base64,") {
			t.Fatalf("missing PDF cover thumbnail: %+v", item)
		}
	}

	openedZotero := call("sideread_app_open_book", map[string]any{"docId": "zotero:ZPDF1"})
	if openedZotero["spineCount"] != float64(3) || openedZotero["cardsCount"] != float64(2) {
		t.Fatalf("unexpected Zotero PDF open result: %+v", openedZotero)
	}
	initCh := openedZotero["initialChapter"].(map[string]any)
	pdfPage := initCh["pdfPage"].(map[string]any)
	if pdfPage["assetHref"] != "pdf:page:0" || len(pdfPage["blocks"].([]any)) < 2 {
		t.Fatalf("unexpected pdfPage layout: %+v", pdfPage)
	}
	inlineCards := initCh["cards"].([]any)
	if len(inlineCards) != 2 {
		t.Fatalf("expected 2 Zotero readonly inline cards, got %+v", inlineCards)
	}

	var cropHref string
	for _, rc := range inlineCards {
		cm := rc.(map[string]any)
		if cm["sourceOrigin"] != "zotero-readonly" {
			t.Fatalf("expected zotero-readonly origin: %+v", cm)
		}
		anc := cm["anchors"].([]any)[0].(map[string]any)
		if h, _ := anc["cropAssetHref"].(string); strings.HasPrefix(h, "pdf:crop:0:") {
			cropHref = h
		}
	}
	if cropHref == "" {
		t.Fatalf("missing cropAssetHref on type=3 Zotero area annotation: %+v", inlineCards)
	}

	cropAsset := call("sideread_app_get_asset", map[string]any{"docId": "zotero:ZPDF1", "assetHref": cropHref})
	if cropAsset["mimeType"] != "image/jpeg" || !strings.HasPrefix(cropAsset["dataUri"].(string), "data:image/jpeg;base64,") {
		t.Fatalf("crop asset failed: %+v", cropAsset)
	}
	pageAsset := call("sideread_app_get_asset", map[string]any{"docId": "zotero:ZPDF1", "assetHref": "pdf:page:0"})
	if pageAsset["mimeType"] != "image/jpeg" {
		t.Fatalf("page asset failed: %+v", pageAsset)
	}

	roMutate, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "sideread_app_delete_card",
		Arguments: map[string]any{"id": "zotero-ann:ANN_HL"},
	})
	if err != nil || !roMutate.IsError {
		t.Fatalf("expected zotero-readonly delete rejection, got %+v %v", roMutate, err)
	}

	ch3 := call("sideread_app_get_chapter", map[string]any{"docId": "zotero:ZPDF1", "chapterHref": "page:3"})
	if !strings.Contains(ch3["html"].(string), "pdf-empty-note") {
		t.Fatalf("expected scanned empty note on page 3: %+v", ch3)
	}

	searchRes := call("sideread_app_search_book", map[string]any{"docId": "zotero:ZPDF1", "scope": "book", "query": "multi-anchor"})
	if len(searchRes["matches"].([]any)) != 1 || searchRes["matches"].([]any)[0].(map[string]any)["chapterHref"] != "page:2" {
		t.Fatalf("PDF book search failed: %+v", searchRes)
	}

	call("sideread_app_save_reader_state", map[string]any{
		"docId":            "zotero:ZPDF1",
		"pdfMode":          "split",
		"contextWindow":    1,
		"highlightSqueeze": true,
		"folds":            []any{map[string]any{"id": "f1", "chapterHref": "page:1", "fromBlockId": "b0", "toBlockId": "b1", "hiddenBlockCount": 2}},
		"dogEars":          []any{map[string]any{"slot": 1, "label": "Proof", "chapterHref": "page:2", "blockId": "b0", "offsetRatio": 0.25}},
		"groups":           []any{map[string]any{"id": "grp-claims", "title": "Key Claims", "color": "sage", "sortOrder": 1}},
	})

	multiCard := call("sideread_app_upsert_card", map[string]any{
		"docId":        "zotero:ZPDF1",
		"groupId":      "grp-claims",
		"sortOrder":    1,
		"role":         "excerpt",
		"color":        "sage",
		"title":        "Cross-Page Link",
		"bodyMarkdown": "Connects intro to page 2 proof.",
		"pin":          map[string]any{"pinned": true, "globalPin": true, "xRatio": 0.85, "yRatio": 0.2, "width": 260, "height": 180},
		"anchors": []any{
			map[string]any{
				"docId": "zotero:ZPDF1", "chapterHref": "page:1", "kind": "flow",
				"startBlockId": "b1", "quote": map[string]any{"exact": "Spatial cards anchor ideas directly to pages."},
				"pageIndex": 0, "pageLabel": "1",
			},
			map[string]any{
				"docId": "zotero:ZPDF1", "chapterHref": "page:2", "kind": "pdf-rect",
				"quote":     map[string]any{"exact": "Cross-chapter multi-anchor synthesis verification."},
				"pageIndex": 1, "pageLabel": "2",
				"rects": []any{[]float64{0.1, 0.1, 0.7, 0.25}},
			},
		},
	})["card"].(map[string]any)

	synthCard := call("sideread_app_upsert_card", map[string]any{
		"docId":        "zotero:ZPDF1",
		"groupId":      "grp-claims",
		"sortOrder":    2,
		"role":         "synthesis",
		"color":        "rose",
		"title":        "Reader Takeaway",
		"bodyMarkdown": "Zero-CGO WASM PDFium keeps startup fast.",
	})["card"].(map[string]any)

	listed := call("sideread_app_list_cards", map[string]any{"docId": "zotero:ZPDF1"})
	if len(listed["cards"].([]any)) != 4 {
		t.Fatalf("expected 4 total cards (2 Zotero + 2 local), got %+v", listed)
	}

	cardsCtx := call("sideread_app_build_context", map[string]any{
		"docId":   "zotero:ZPDF1",
		"mode":    "cards",
		"cardIds": []string{"zotero-ann:ANN_HL", multiCard["id"].(string), synthCard["id"].(string)},
	})
	mdOut := cardsCtx["markdownText"].(string)
	for _, want := range []string{"Zotero Active Paper", "### Key Claims", "Cross-Page Link", "Reader Takeaway", "Spatial cards anchor ideas", "Zero-CGO WASM PDFium"} {
		if !strings.Contains(mdOut, want) {
			t.Errorf("cards context missing %q:\n%s", want, mdOut)
		}
	}

	call("sideread_app_save_progress", map[string]any{
		"docId": "zotero:ZPDF1", "chapterHref": "page:2", "spineIndex": 1,
		"blockId": "b1", "offsetRatio": 0.2, "percent": 66,
	})
	readCtx := call("sideread_get_reading_context", map[string]any{"docId": "zotero:ZPDF1", "includeHighlights": true})
	if !strings.Contains(readCtx["chapterExcerpt"].(string), "multi-anchor") || len(readCtx["highlights"].([]any)) != 1 {
		t.Fatalf("PDF reading context mismatch: %+v", readCtx)
	}

	call("sideread_app_delete_card", map[string]any{"id": synthCard["id"]})
	reopened := call("sideread_app_open_book", map[string]any{"docId": "zotero:ZPDF1"})
	if reopened["cardsCount"] != float64(3) || reopened["readerState"].(map[string]any)["pdfMode"] != "split" {
		t.Fatalf("reopened readerState/cardsCount mismatch: %+v", reopened)
	}
}

func TestStdioRecommendationsLifecycle(t *testing.T) {
	dir := t.TempDir()
	zoteroDir := filepath.Join(dir, "zotero")
	if err := os.MkdirAll(zoteroDir, 0700); err != nil {
		t.Fatal(err)
	}
	writeMinimalPDF(t, filepath.Join(zoteroDir, "storage", "ZPDF1", "paper.pdf"))
	localMD := filepath.Join(dir, "notes.md")
	if err := os.WriteFile(localMD, []byte("# Local Note\n\nBody text."), 0600); err != nil {
		t.Fatal(err)
	}

	db, err := sql.Open("sqlite", filepath.Join(zoteroDir, "zotero.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		PRAGMA journal_mode = WAL;
		CREATE TABLE items(itemID INTEGER PRIMARY KEY, key TEXT, libraryID INTEGER);
		CREATE TABLE itemAttachments(itemID INTEGER, parentItemID INTEGER, contentType TEXT, path TEXT);
		CREATE TABLE deletedItems(itemID INTEGER);
		CREATE TABLE fields(fieldID INTEGER, fieldName TEXT);
		CREATE TABLE itemData(itemID INTEGER, fieldID INTEGER, valueID INTEGER);
		CREATE TABLE itemDataValues(valueID INTEGER, value TEXT);
		CREATE TABLE itemCreators(itemID INTEGER, creatorID INTEGER, creatorTypeID INTEGER, orderIndex INTEGER);
		CREATE TABLE creatorTypes(creatorTypeID INTEGER, creatorType TEXT);
		CREATE TABLE creators(creatorID INTEGER, firstName TEXT, lastName TEXT);
		CREATE TABLE collections(collectionID INTEGER, collectionName TEXT, parentCollectionID INTEGER, key TEXT);
		CREATE TABLE collectionItems(collectionID INTEGER, itemID INTEGER);
		CREATE TABLE deletedCollections(collectionID INTEGER);
		INSERT INTO items VALUES (1,'PARENT_PDF',1),(2,'ZPDF1',1),(3,'PARENT_EPUB',1),(4,'ZEPUB1',1),(5,'META_ONLY',1);
		INSERT INTO itemAttachments VALUES
			(2,1,'application/pdf','storage:paper.pdf'),
			(4,3,'application/epub+zip','storage:book.epub');
		INSERT INTO fields VALUES (1,'title');
		INSERT INTO itemData VALUES (1,1,1),(3,1,2);
		INSERT INTO itemDataValues VALUES (1,'Code Without Copyright'),(2,'Digital Copyright History');
		INSERT INTO creators VALUES (1,'Amol','Maitra'),(2,'Pamela','Samuelson');
		INSERT INTO creatorTypes VALUES (1,'author');
		INSERT INTO itemCreators VALUES (1,1,1,0),(3,2,1,0);
	`)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()

	ctx, session := stdioTestSessionWithZotero(t, dir, zoteroDir, "")
	call := func(name string, args any) map[string]any {
		t.Helper()
		return callTool(t, ctx, session, name, args)
	}

	mdTarget := call("open_sideread", map[string]any{"markdownPath": localMD})
	mdDocID := mdTarget["targetDocId"].(string)

	setOut := call("sideread_set_recommendations", map[string]any{
		"projectLabel": "示例项目",
		"summary":      "软件著作权之死核心文献",
		"items": []any{
			map[string]any{
				"kind":      "library",
				"zoteroKey": "ZPDF1",
				"reason":    "直接讨论生成式代码与版权失灵",
				"badge":     "书库新发现",
				"source":    "library",
			},
			map[string]any{
				"kind":      "library",
				"zoteroKey": "PARENT_EPUB",
				"reason":    "早期软件版权争论史",
				"source":    "zotero",
			},
			map[string]any{
				"kind":      "library",
				"title":     "Metadata Only Article",
				"zoteroKey": "META_ONLY",
				"docId":     "zotero:STALE",
				"reason":    "仅条目元数据，无本地可读附件",
			},
			map[string]any{
				"kind":   "library",
				"docId":  mdDocID,
				"reason": "本地工作区研究笔记",
			},
			map[string]any{
				"kind":    "external",
				"title":   "Zero-Cost Clean-Room Reimplementation",
				"authors": "Jane Doe",
				"year":    "2026",
				"reason":  "站外最新实证研究",
				"badge":   "Exa 推荐",
				"doi":     "10.1234/cleanroom",
				"url":     "https://example.org/cleanroom",
				"source":  "exa",
				"docId":   "zotero:FORCED_CLEAR",
			},
		},
	})
	if setOut["cleared"] != false {
		t.Fatalf("expected cleared=false, got %+v", setOut)
	}
	recs := setOut["recommendations"].(map[string]any)
	items := recs["items"].([]any)
	if recs["projectLabel"] != "示例项目" || len(items) != 5 {
		t.Fatalf("unexpected recommendations output: %+v", recs)
	}
	pdfItem := items[0].(map[string]any)
	if pdfItem["docId"] != "zotero:ZPDF1" || pdfItem["bookKind"] != "pdf" || pdfItem["title"] != "Code Without Copyright" || pdfItem["authors"] != "Amol Maitra" {
		t.Fatalf("PDF recommendation resolution mismatch: %+v", pdfItem)
	}
	epubItem := items[1].(map[string]any)
	if epubItem["docId"] != "zotero:ZEPUB1" || epubItem["bookKind"] != "epub" || epubItem["title"] != "Digital Copyright History" {
		t.Fatalf("EPUB recommendation resolution mismatch: %+v", epubItem)
	}
	metaOnlyItem := items[2].(map[string]any)
	if metaOnlyItem["zoteroKey"] != "META_ONLY" || metaOnlyItem["docId"] != nil {
		t.Fatalf("expected missing attachment to clear docId and keep zoteroKey: %+v", metaOnlyItem)
	}
	localItem := items[3].(map[string]any)
	if localItem["docId"] != mdDocID || localItem["bookKind"] != "markdown" || localItem["title"] != "Local Note" {
		t.Fatalf("local markdown recommendation mismatch: %+v", localItem)
	}
	extItem := items[4].(map[string]any)
	if extItem["docId"] != nil || extItem["doi"] != "10.1234/cleanroom" || extItem["source"] != "exa" {
		t.Fatalf("external recommendation mismatch: %+v", extItem)
	}

	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, session = stdioTestSessionWithZotero(t, dir, zoteroDir, "")

	boot := call("sideread_app_bootstrap", map[string]any{})
	bootRecs := boot["recommendations"].(map[string]any)
	if bootRecs["projectLabel"] != "示例项目" || len(bootRecs["items"].([]any)) != 5 {
		t.Fatalf("bootstrap recommendations mismatch after restart: %+v", boot)
	}

	clearedApp := call("sideread_app_clear_recommendations", map[string]any{})
	if clearedApp["ok"] != true {
		t.Fatalf("app clear failed: %+v", clearedApp)
	}
	bootAfterClear := call("sideread_app_bootstrap", map[string]any{})
	if bootAfterClear["recommendations"] != nil {
		t.Fatalf("expected cleared recommendations in bootstrap, got %+v", bootAfterClear["recommendations"])
	}

	call("sideread_set_recommendations", map[string]any{
		"projectLabel": "Reloaded",
		"items":        []any{map[string]any{"kind": "external", "title": "Paper", "reason": "Why"}},
	})
	clearedModel := call("sideread_set_recommendations", map[string]any{"clear": true})
	if clearedModel["cleared"] != true {
		t.Fatalf("expected model clear=true, got %+v", clearedModel)
	}
	bootFinal := call("sideread_app_bootstrap", map[string]any{})
	if bootFinal["recommendations"] != nil {
		t.Fatalf("expected cleared recommendations after model clear, got %+v", bootFinal["recommendations"])
	}

	t.Run("zotero unavailable", func(t *testing.T) {
		noZotCtx, noZotSession := stdioTestSession(t, t.TempDir(), "")
		res := callTool(t, noZotCtx, noZotSession, "sideread_set_recommendations", map[string]any{
			"projectLabel": "Offline Project",
			"items": []any{
				map[string]any{
					"kind":      "library",
					"title":     "Offline Zotero Reference",
					"zoteroKey": "ABC12345",
					"reason":    "Saved while Zotero snapshot unavailable",
				},
			},
		})
		offlineItems := res["recommendations"].(map[string]any)["items"].([]any)
		if len(offlineItems) != 1 || offlineItems[0].(map[string]any)["zoteroKey"] != "ABC12345" {
			t.Fatalf("unexpected offline library recommendation: %+v", res)
		}
	})
}

type testPassages struct{}

func (testPassages) Search(_ context.Context, _ discovery.Publication, _, _ string) (discovery.Result, error) {
	return discovery.Result{IndexedPages: 1, Matches: []discovery.Candidate{{Page: 1, Text: "Spatial cards anchor ideas directly to pages."}}}, nil
}
