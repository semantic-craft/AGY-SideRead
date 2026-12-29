package mcpapp

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Run the same binary against the same data. Neither an empty reference store
// nor an existing Codex link should change how a host opens a book.
func testStdioHostModes(t *testing.T, binary string) {
	root := t.TempDir()
	file := filepath.Join(root, "host.md")
	if err := os.WriteFile(file, []byte("# Book\n\nShared text.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(root, "data")
	for _, tt := range []struct{ host, entry, view string }{
		{"codex", "openai/ui", "shelf"},
		{"agy", "com.google.antigravity/ui", "reader"},
		{"mcp", "", "reader"},
		{"", "com.google.antigravity/ui", "reader"},
		{"legacy", "com.google.antigravity/ui", "reader"},
	} {
		t.Run("host="+tt.host, func(t *testing.T) {
			cmd := exec.Command(binary, "--data-dir", data, "--zotero-dir", filepath.Join(root, "absent"))
			cmd.Env = append(os.Environ(),
				"AGY_SIDEREAD_DATA_DIR=", "AGY_SIDEREAD_ZOTERO_DIR=", "AGY_SIDEREAD_HTML_PATH=",
				"AGY_SIDEREAD_ALLOWED_ROOTS="+root, "SIDEREAD_PASSAGES=",
				"SIDEREAD_HOST="+tt.host, "SIDEREAD_PLUGIN_VERSION=host-test")
			ctx, s := stdioSession(t, cmd)
			codex := tt.host == "codex"
			version := Version
			if codex {
				version = "host-test"
			}
			if got := s.InitializeResult().ServerInfo.Version; got != version {
				t.Fatalf("version: got %q want %q", got, version)
			}
			listed, err := s.ListTools(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			tools := map[string]bool{}
			for _, tool := range listed.Tools {
				tools[tool.Name] = true
				if tool.Name != "open_sideread" {
					continue
				}
				for _, key := range []string{"com.google.antigravity/ui", "openai/ui"} {
					if _, ok := tool.Meta[key]; ok != (key == tt.entry) {
						t.Errorf("unexpected %s entry point: %v", key, tool.Meta)
					}
				}
			}
			if !tools["open_sideread"] || !tools["sideread_app_passages"] || !tools["sideread_app_citation"] ||
				tools["sideread_reference"] != codex || tools["sideread_app_resolve_link"] != codex {
				t.Fatalf("wrong tools for %q: %v", tt.host, tools)
			}
			call := func(name string, args map[string]any) map[string]any { return callTool(t, ctx, s, name, args) }
			if boot := call("sideread_app_bootstrap", map[string]any{}); (boot["deepLinks"] == true) != codex {
				t.Fatalf("deepLinks: %v", boot["deepLinks"])
			}
			target := call("open_sideread", map[string]any{"markdownPath": file})
			doc := target["targetDocId"].(string)
			opened := call("sideread_app_open_book", map[string]any{"docId": doc})
			pattern, hasPattern := opened["reusePattern"].(string)
			if hasPattern != codex {
				t.Fatalf("reuse pattern: %q", pattern)
			}
			next := call("open_sideread", map[string]any{})
			if next["initialView"] != tt.view || (!codex && next["targetDocId"] != doc) {
				t.Fatalf("unexpected empty open: %v", next)
			}
			if !codex {
				return
			}
			if _, err := os.Stat(filepath.Join(data, "references")); !os.IsNotExist(err) {
				t.Fatalf("created reference directory before first citation: %v", err)
			}
			out := call("sideread_reference", map[string]any{"docId": doc, "chapterHref": "document.md", "blockId": "b1"})
			url := out["url"].(string)
			if !strings.HasSuffix(pattern, "/*") || !strings.HasPrefix(url, strings.TrimSuffix(pattern, "*")) {
				t.Fatal("link does not match its book's reuse pattern")
			}
			clicked := call("open_sideread", out)
			if clicked["reference"] != true || clicked["targetDocId"] != doc || clicked["targetBlockId"] != "b1" || !reflect.DeepEqual(clicked, call("sideread_app_resolve_link", out)) {
				t.Fatalf("open and resolve mismatch: %v", clicked)
			}
		})
	}
}
