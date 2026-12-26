package mcpapp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Run the shipped reader as both Codex servers and as the standalone CLI.
func testReferenceCLI(t *testing.T, binary string) {
	src, z1, _ := pdfLibraryFixture(t)
	dst, z2, _ := pdfLibraryFixture(t)
	command := func(root, z string, args ...string) *exec.Cmd {
		cmd := exec.Command(binary, args...)
		cmd.Env = append(os.Environ(), "AGY_SIDEREAD_ZOTERO_DIR="+z, "XDG_DATA_HOME="+root,
			"AGY_SIDEREAD_DATA_DIR=", "AGY_SIDEREAD_ALLOWED_ROOTS=", "SIDEREAD_PASSAGES=",
			"AGY_SIDEREAD_DISABLE_DARKLINE=1", "AGY_SIDEREAD_DISABLE_OCR=1", "SIDEREAD_HOST=")
		if len(args) == 0 {
			cmd.Env = append(cmd.Env, "SIDEREAD_HOST=codex", "AGY_SIDEREAD_DATA_DIR="+filepath.Join(root, "codex-sideread"))
		}
		return cmd
	}
	ctx, source := stdioSession(t, command(src, z1))
	const doc = "zotero:ZPDF1"
	issue := func(page string) string {
		row := callTool(t, ctx, source, "sideread_query", map[string]any{"action": "chapter", "docId": doc, "chapterHref": page})
		blocks := row["blocks"].([]any)
		block := blocks[len(blocks)-1].(map[string]any)
		return callTool(t, ctx, source, "sideread_reference", map[string]any{"docId": doc, "chapterHref": page, "blockId": block["blockId"]})["url"].(string)
	}
	url, unused := issue("page:2"), issue("page:1")
	manuscript := filepath.Join(src, "manuscript.md")
	paper := fmt.Sprintf("Private draft [external](https://example.org) [source](%[1]s)\n\n[again][ref] <%[1]s>\n\n[ref]: %[1]s\n\n`%[2]s` ![image](%[2]s)\n\n~~~\n%[2]s\n~~~\n", url, unused)
	if err := os.WriteFile(manuscript, []byte(paper), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(cmd *exec.Cmd, input []byte, want int) ReferenceReport {
		t.Helper()
		cmd.Stdin = bytes.NewReader(input)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want {
			t.Fatalf("want %d got %v %s %s", want, err, stderr.String(), out)
		}
		var report ReferenceReport
		if err = json.Unmarshal(out, &report); err != nil {
			t.Fatal(err, string(out))
		}
		t.Logf("%s exit=%d status=%s rows=%v", cmd.Args[2], want, report.Status, report.Results)
		return report
	}
	manifest := filepath.Join(src, "paper.refs.json")
	exported := run(command(src, z1, "query", "export-references", "--markdown", manuscript, "--output", manifest, "--json"), nil, 0)
	checkStatuses(t, exported, "exported", "duplicate", "duplicate")
	data, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{src, "Private draft", "multi-anchor", "Zotero Active Paper", "Zotero highlight comment", "paper.pdf", "example.org", unused} {
		if strings.Contains(string(data), private) {
			t.Fatal("export leaked private or unselected data")
		}
	}
	if got, err := os.ReadFile(manuscript); err != nil || string(got) != paper {
		t.Fatal("manuscript changed", err)
	}
	args := []string{"act", "import-references", "--input", "-", "--json"}
	preview := run(command(dst, z2, args...), data, 4)
	checkStatuses(t, preview, "importable")
	if _, err := os.Stat(filepath.Join(dst, "codex-sideread")); !os.IsNotExist(err) {
		t.Fatal("created destination during preflight", err)
	}
	args = append(args, "--confirm-token", preview.ConfirmToken)
	checkStatuses(t, run(command(dst, z2, args...), data, 0), "imported")
	checkStatuses(t, run(command(dst, z2, args...), data, 0), "exists")
	ctx, target := stdioSession(t, command(dst, z2))
	result := callTool(t, ctx, target, "sideread_app_resolve_link", map[string]any{"url": url})
	if result["targetDocId"] != doc || result["targetChapterHref"] != "page:2" || result["reference"] != true {
		t.Fatal(result)
	}
	page := callTool(t, ctx, target, "sideread_query", map[string]any{"action": "chapter", "docId": doc, "chapterHref": "page:2"})
	for _, block := range page["blocks"].([]any) {
		row := block.(map[string]any)
		if row["blockId"] == result["targetBlockId"] && strings.Contains(row["text"].(string), "multi-anchor") {
			t.Logf("original URL resolved to %s page:2 %s and matched the passage", doc, row["blockId"])
			return
		}
	}
	t.Fatal("did not land on the cited passage", result)
}
