package mcpapp

import (
	"context"
	"encoding/json"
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

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/net/html"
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
	if bootstrap["zoteroAvailable"] != false || bootstrap["zoteroError"] == "" ||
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
	highlight := call("sideread_app_upsert_highlight", map[string]any{
		"docId": id, "chapterHref": "document.md", "blockId": "b1", "quote": map[string]any{"exact": "法理学与pragmatic"},
		"color": "sky", "note": "note from test",
	})["highlight"].(map[string]any)
	tooLarge, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "sideread_app_upsert_highlight", Arguments: map[string]any{
		"docId": id, "chapterHref": "document.md", "blockId": "b1", "color": "amber",
		"quote": map[string]any{"exact": strings.Repeat("<", 200_000)},
	}})
	if err != nil || !tooLarge.IsError {
		t.Fatalf("oversized highlight: %+v %v", tooLarge, err)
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
	if resume["targetBlockId"] != "b1" || resume["targetChapterHref"] != "document.md" {
		t.Fatalf("resume target: %+v", resume)
	}
	contextResult := call("sideread_get_reading_context", map[string]any{"includeHighlights": true})
	if !strings.Contains(contextResult["chapterExcerpt"].(string), "法理学与pragmatic") ||
		contextResult["progress"].(map[string]any)["percent"] != float64(30) || len(contextResult["highlights"].([]any)) != 1 {
		t.Fatalf("model context after restart: %+v", contextResult)
	}
	call("sideread_app_delete_highlight", map[string]any{"id": highlight["id"]})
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
	args := map[string]any{"docId": book["docId"], "chapterHref": chapterHref, "blockId": "b0",
		"quote": map[string]any{"exact": "A readable quote."}, "color": "amber", "note": strings.Repeat("笔", 4800)}
	var want []any
	for range count {
		want = append(want, call(t, "upsert_highlight", args)["highlight"])
	}
	args["chapterHref"], args["note"] = "another.xhtml", ""
	other := call(t, "upsert_highlight", args)["highlight"]
	t.Run("size limit", func(t *testing.T) {
		args["note"] = strings.Repeat("笔", 5600)
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "sideread_app_upsert_highlight", Arguments: args})
		if err != nil || !res.IsError {
			t.Fatalf("expected 16 KiB highlight rejection, got error=%v, result.IsError=%v", err, res != nil && res.IsError)
		}
	})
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
			if got := load(t, inline, chapterHref); !reflect.DeepEqual(got, want) {
				t.Fatalf("chapter paging returned %d highlights, want %d in order", len(got), len(want))
			}
		})
	}
	t.Run("list and delete", func(t *testing.T) {
		first := call(t, "list_highlights", doc)
		if first["hasMore"] != true {
			t.Fatal("whole-book list did not return hasMore")
		}
		if got := load(t, first["highlights"].([]any), ""); !reflect.DeepEqual(got, append(want, other)) {
			t.Fatalf("whole-book paging returned %d highlights, want %d in order", len(got), count+1)
		}
		id := want[2].(map[string]any)["id"]
		call(t, "delete_highlight", map[string]any{"id": id})
		page := call(t, "list_highlights", map[string]any{"docId": book["docId"], "chapterHref": chapterHref, "limit": 1, "offset": 2})
		if page["hasMore"] != true || !reflect.DeepEqual(page["highlights"], want[3:4]) {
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
	cmd := exec.Command(os.Args[0], "-test.run=^TestStdioChild$")
	cmd.Env = append(os.Environ(), "AGY_SIDEREAD_STDIO_CHILD=1", "AGY_SIDEREAD_TEST_ZOTERO="+filepath.Join(dir, "absent"),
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
	cmd.Env = append(os.Environ(), "AGY_SIDEREAD_ZOTERO_DIR=", "AGY_SIDEREAD_DATA_DIR=", "AGY_SIDEREAD_HTML_PATH=")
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
	t.Logf("initialize, tools/list (15), resources/read (single-file MCP App HTML, %d bytes) passed", len(page))
}

func stdioSession(t *testing.T, cmd *exec.Cmd) (context.Context, *mcp.ClientSession) {
	t.Helper()
	cmd.Stderr = os.Stderr
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	client := mcp.NewClient(&mcp.Implementation{Name: "sideread-test", Version: "0.1.0"}, nil)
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
	if err != nil || len(got.Tools) != 15 {
		t.Fatalf("tools/list: %+v %v", got, err)
	}
	appNames := map[string]bool{
		"bootstrap": true, "list_books": true, "open_book": true, "get_chapter": true, "get_asset": true,
		"save_progress": true, "save_prefs": true, "upsert_highlight": true, "delete_highlight": true,
		"list_highlights": true, "search_book": true, "build_context": true,
	}
	seen := map[string]bool{}
	for _, tool := range got.Tools {
		seen[tool.Name] = true
		ui, _ := tool.Meta["ui"].(map[string]any)
		if suffix, appOnly := strings.CutPrefix(tool.Name, "sideread_app_"); appOnly {
			if !appNames[suffix] || !reflect.DeepEqual(ui["visibility"], []any{"app"}) {
				t.Errorf("%s metadata: %+v", tool.Name, tool.Meta)
			}
		}
		if tool.Name == "open_sideread" {
			want := []any{map[string]any{"type": "aux_pane", "title": "SideRead"}, map[string]any{"type": "global", "title": "SideRead"}}
			antigravity, _ := tool.Meta["com.google.antigravity/ui"].(map[string]any)
			if ui["resourceUri"] != "ui://sideread/pane.html" || !reflect.DeepEqual(antigravity["entrypoints"], want) {
				t.Errorf("open tool metadata: %+v", tool.Meta)
			}
		}
	}
	for _, name := range []string{"open_sideread", "sideread_list_library", "sideread_get_reading_context"} {
		if !seen[name] {
			t.Errorf("missing public tool %s", name)
		}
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
