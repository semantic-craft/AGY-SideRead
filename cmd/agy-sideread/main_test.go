package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var confirmTokenRe = regexp.MustCompile(`^cfm1\.[0-9a-f]{32}$`)

func TestCLISubprocessHelper(t *testing.T) {
	if os.Getenv("AGY_SIDEREAD_CLI_HELPER") != "1" {
		return
	}
	var args []string
	if raw := os.Getenv("AGY_SIDEREAD_CLI_ARGS"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &args); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(99)
		}
	}
	os.Exit(runMain(context.Background(), args, os.Stdin, os.Stdout, os.Stderr))
}

func runSubprocessCLI(t *testing.T, stdin string, extraEnv []string, args ...string) (int, string, string) {
	t.Helper()
	rawArgs, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestCLISubprocessHelper$")
	env := append([]string{}, os.Environ()...)
	env = append(env,
		"AGY_SIDEREAD_CLI_HELPER=1",
		"AGY_SIDEREAD_CLI_ARGS="+string(rawArgs),
		"AGY_SIDEREAD_ZOTERO_DIR=",
		"AGY_SIDEREAD_DATA_DIR=",
		"AGY_SIDEREAD_HTML_PATH=",
		"AGY_SIDEREAD_ALLOWED_ROOTS=",
	)
	env = append(env, extraEnv...)
	cmd.Env = env
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err = cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("exec helper %v: %v", args, err)
		}
	}
	return code, outBuf.String(), errBuf.String()
}

func decodeJSONMap(t *testing.T, raw string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("unmarshal JSON %q: %v", raw, err)
	}
	return m
}

func TestResolveConfig(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name       string
		envZotero  string
		envData    string
		envHTML    string
		flagZotero string
		flagData   string
		flagHTML   string
		wantZotero string
		wantData   string
		wantHTML   string
	}{
		{
			name:       "defaults when env and flags empty",
			wantZotero: filepath.Join(home, "Zotero"),
			wantData:   filepath.Join(configDir, "agy-sideread"),
			wantHTML:   "",
		},
		{
			name:       "flags override defaults",
			flagZotero: "/flag/zotero",
			flagData:   "/flag/data",
			flagHTML:   "/flag/pane.html",
			wantZotero: "/flag/zotero",
			wantData:   "/flag/data",
			wantHTML:   "/flag/pane.html",
		},
		{
			name:       "env overrides flags",
			envZotero:  "/env/zotero",
			envData:    "/env/data",
			envHTML:    "/env/pane.html",
			flagZotero: "/flag/zotero",
			flagData:   "/flag/data",
			flagHTML:   "/flag/pane.html",
			wantZotero: "/env/zotero",
			wantData:   "/env/data",
			wantHTML:   "/env/pane.html",
		},
		{
			name:       "mixed env flag and default",
			envZotero:  "/env/zotero",
			flagData:   "/flag/data",
			wantZotero: "/env/zotero",
			wantData:   "/flag/data",
			wantHTML:   "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AGY_SIDEREAD_ZOTERO_DIR", tc.envZotero)
			t.Setenv("AGY_SIDEREAD_DATA_DIR", tc.envData)
			t.Setenv("AGY_SIDEREAD_HTML_PATH", tc.envHTML)

			zoteroDir, dataDir, htmlPath, err := resolveConfig(tc.flagZotero, tc.flagData, tc.flagHTML)
			if err != nil {
				t.Fatalf("resolveConfig error: %v", err)
			}
			if zoteroDir != tc.wantZotero {
				t.Errorf("zoteroDir = %q, want %q", zoteroDir, tc.wantZotero)
			}
			if dataDir != tc.wantData {
				t.Errorf("dataDir = %q, want %q", dataDir, tc.wantData)
			}
			if htmlPath != tc.wantHTML {
				t.Errorf("htmlPath = %q, want %q", htmlPath, tc.wantHTML)
			}
		})
	}
}

func TestCLISchemaDoesNotTouchDisk(t *testing.T) {
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "never-created-data")
	zoteroDir := filepath.Join(dir, "never-created-zotero")

	code, stdout, stderr := runSubprocessCLI(t, "", nil,
		"--data-dir", dataDir, "--zotero-dir", zoteroDir, "schema", "--json",
	)
	if code != exitOK || stderr != "" {
		t.Fatalf("schema exit=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	if _, err := os.Stat(dataDir); !os.IsNotExist(err) {
		t.Fatalf("schema created dataDir unexpectedly: %v", err)
	}

	var schema cliSchemaOutput
	if err := json.Unmarshal([]byte(stdout), &schema); err != nil {
		t.Fatalf("parse schema JSON: %v\n%s", err, stdout)
	}
	if len(schema.Commands) != 5 {
		t.Fatalf("schema commands = %d, want 5", len(schema.Commands))
	}
	if len(schema.MCPTools) != 6 {
		t.Fatalf("schema mcpTools = %d, want 6", len(schema.MCPTools))
	}
	gotCodes := make([]int, len(schema.ExitCodes))
	for i, ec := range schema.ExitCodes {
		gotCodes[i] = ec.Code
	}
	if !slices.Equal(gotCodes, []int{0, 2, 3, 4, 5}) {
		t.Fatalf("schema exitCodes = %v, want [0 2 3 4 5]", gotCodes)
	}
}

func TestCLIFullWorkflowAndExitCodes(t *testing.T) {
	dir := t.TempDir()
	allowedDir := filepath.Join(dir, "allowed")
	deniedDir := filepath.Join(dir, "denied")
	if err := os.MkdirAll(allowedDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(deniedDir, 0700); err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(dir, "data")
	zoteroDir := filepath.Join(dir, "absent-zotero")

	mdPath := filepath.Join(allowedDir, "treatise.md")
	var content strings.Builder
	content.WriteString("# Legal Formalism\n\n")
	for i := 1; i <= 12; i++ {
		if i == 6 {
			content.WriteString("## Part Two\n\n")
		}
		fmt.Fprintf(&content, "Paragraph %d examines institutional design and needle-%02d.\n\n", i, i)
	}
	if err := os.WriteFile(mdPath, []byte(content.String()), 0600); err != nil {
		t.Fatal(err)
	}
	deniedMD := filepath.Join(deniedDir, "outside.md")
	if err := os.WriteFile(deniedMD, []byte("# Outside\n\nRestricted content.\n"), 0600); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runSubprocessCLI(t, "", nil,
		"--zotero-dir", zoteroDir, "--data-dir", dataDir, "--allowed-roots", allowedDir,
		"snapshot", "--markdown", mdPath, "--json",
	)
	if code != exitOK || stderr != "" {
		t.Fatalf("snapshot --markdown exit=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	snap := decodeJSONMap(t, stdout)
	docID := snap["book"].(map[string]any)["docId"].(string)
	if !strings.HasPrefix(docID, "md:") || snap["contentTrust"] != "untrusted_document_content" {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}

	code, stdout, stderr = runSubprocessCLI(t, "", nil,
		"library", "--filter", "markdown", "--query", "formalism", "--limit", "5",
		"--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
	)
	if code != exitOK || stderr != "" {
		t.Fatalf("library exit=%d stderr=%q", code, stderr)
	}
	lib := decodeJSONMap(t, stdout)
	if lib["total"] != float64(1) {
		t.Fatalf("library total = %v, want 1", lib["total"])
	}

	code, stdout, stderr = runSubprocessCLI(t, "", nil,
		"query", "toc", "--doc", docID, "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
	)
	if code != exitOK || stderr != "" {
		t.Fatalf("query toc exit=%d stderr=%q", code, stderr)
	}
	tocOut := decodeJSONMap(t, stdout)
	if len(tocOut["toc"].([]any)) == 0 {
		t.Fatalf("empty toc: %+v", tocOut)
	}

	code, stdout, stderr = runSubprocessCLI(t, "", nil,
		"query", "chapter", "--doc", docID, "--chapter", "document.md", "--block-start", "0", "--block-limit", "5",
		"--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
	)
	if code != exitOK || stderr != "" {
		t.Fatalf("query chapter exit=%d stderr=%q", code, stderr)
	}
	chOut := decodeJSONMap(t, stdout)
	if len(chOut["blocks"].([]any)) != 5 || chOut["hasMore"] != true {
		t.Fatalf("query chapter mismatch: %+v", chOut)
	}

	code, stdout, stderr = runSubprocessCLI(t, "", nil,
		"query", "search", "--doc", docID, "--query", "needle-07", "--scope", "book", "--limit", "5",
		"--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
	)
	if code != exitOK || stderr != "" {
		t.Fatalf("query search exit=%d stderr=%q", code, stderr)
	}
	searchOut := decodeJSONMap(t, stdout)
	if len(searchOut["matches"].([]any)) != 1 {
		t.Fatalf("query search mismatch: %+v", searchOut)
	}

	code, stdout, stderr = runSubprocessCLI(t, "", nil,
		"act", "save-progress", "--doc", docID,
		"--input", `{"chapterHref":"document.md","spineIndex":0,"blockId":"b2","offsetRatio":0.2,"percent":35}`,
		"--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
	)
	if code != exitOK || stderr != "" {
		t.Fatalf("act save-progress exit=%d stderr=%q", code, stderr)
	}

	code, stdout, stderr = runSubprocessCLI(t, "", nil,
		"act", "update-state", "--doc", docID,
		"--input", `{"pdfMode":"split","contextWindow":3,"highlightSqueeze":true,"groups":[{"id":"g1","title":"Claims","color":"amber"}]}`,
		"--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
	)
	if code != exitOK || stderr != "" {
		t.Fatalf("act update-state seed exit=%d stderr=%q", code, stderr)
	}
	code, stdout, stderr = runSubprocessCLI(t, "", nil,
		"act", "update-state", "--doc", docID,
		"--input", `{"pdfMode":"flow"}`,
		"--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
	)
	if code != exitOK || stderr != "" {
		t.Fatalf("act update-state patch exit=%d stderr=%q", code, stderr)
	}
	stOut := decodeJSONMap(t, stdout)["readerState"].(map[string]any)
	if stOut["pdfMode"] != "flow" || stOut["contextWindow"] != float64(3) || stOut["highlightSqueeze"] != true {
		t.Fatalf("targeted patch clobbered state: %+v", stOut)
	}

	card1Payload := `{"groupId":"g1","role":"highlight","color":"amber","title":"Pinned Claim","bodyMarkdown":"Key point","pin":{"pinned":true,"globalPin":true},"anchors":[{"chapterHref":"document.md","kind":"flow","startBlockId":"b1","quote":{"exact":"institutional design"}}]}`
	code, stdout, stderr = runSubprocessCLI(t, card1Payload, nil,
		"act", "upsert-card", "--doc", docID, "--input", "-",
		"--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
	)
	if code != exitOK || stderr != "" {
		t.Fatalf("act upsert-card stdin exit=%d stderr=%q", code, stderr)
	}
	card1ID := decodeJSONMap(t, stdout)["card"].(map[string]any)["id"].(string)

	code, stdout, stderr = runSubprocessCLI(t, "", nil,
		"act", "upsert-card", "--doc", docID,
		"--input", `{"groupId":"g2","role":"synthesis","color":"rose","title":"Delete Target","bodyMarkdown":"Will be deleted"}`,
		"--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
	)
	if code != exitOK || stderr != "" {
		t.Fatalf("act upsert-card inline exit=%d stderr=%q", code, stderr)
	}
	card2ID := decodeJSONMap(t, stdout)["card"].(map[string]any)["id"].(string)

	code, stdout, stderr = runSubprocessCLI(t, "", nil,
		"query", "cards", "--doc", docID, "--role", "highlight", "--color", "amber", "--group", "g1", "--pinned",
		"--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
	)
	if code != exitOK || stderr != "" {
		t.Fatalf("query cards exit=%d stderr=%q", code, stderr)
	}
	cardsOut := decodeJSONMap(t, stdout)
	if len(cardsOut["cards"].([]any)) != 1 || cardsOut["cards"].([]any)[0].(map[string]any)["id"] != card1ID {
		t.Fatalf("query cards filtered mismatch: %+v", cardsOut)
	}

	code, stdout, stderr = runSubprocessCLI(t, "", nil,
		"query", "outline", "--doc", docID, "--mode", "cards", "--card-ids", card1ID, "--note", "Cross-check",
		"--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
	)
	if code != exitOK || stderr != "" {
		t.Fatalf("query outline exit=%d stderr=%q", code, stderr)
	}
	outlineOut := decodeJSONMap(t, stdout)["outline"].(map[string]any)
	if !strings.Contains(outlineOut["markdownText"].(string), "Pinned Claim") {
		t.Fatalf("outline missing card title: %+v", outlineOut)
	}

	code, stdout, stderr = runSubprocessCLI(t, "", nil,
		"act", "delete-card", "--card-id", card2ID,
		"--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
	)
	if code != exitPolicyOrConfirm || stderr != "" {
		t.Fatalf("delete step 1 exit=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	del1 := decodeJSONMap(t, stdout)
	tok, _ := del1["confirmToken"].(string)
	if del1["status"] != "confirmation_required" || !confirmTokenRe.MatchString(tok) || del1["impactSummary"] == "" || del1["expiresAt"] == "" {
		t.Fatalf("unexpected delete step 1 output: %+v", del1)
	}

	code, stdout, stderr = runSubprocessCLI(t, "", nil,
		"act", "delete-card", "--card-id", card2ID, "--confirm-token", tok,
		"--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
	)
	if code != exitOK || stderr != "" {
		t.Fatalf("delete step 2 exit=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	del2 := decodeJSONMap(t, stdout)
	if del2["status"] != "deleted" || del2["ok"] != true || del2["deletedId"] != card2ID {
		t.Fatalf("unexpected delete step 2 output: %+v", del2)
	}

	code, _, stderr = runSubprocessCLI(t, "", nil,
		"act", "upsert-card", "--doc", docID,
		"--input", fmt.Sprintf(`{"id":%q,"role":"synthesis","color":"rose","title":"Reinserted"}`, card2ID),
		"--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
	)
	if code != exitOK {
		t.Fatalf("reinsert card failed: %d %s", code, stderr)
	}
	code, stdout, stderr = runSubprocessCLI(t, "", nil,
		"act", "delete-card", "--card-id", card2ID, "--confirm-token", tok,
		"--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
	)
	if code != exitPolicyOrConfirm || stdout != "" {
		t.Fatalf("replay token exit=%d stdout=%q stderr=%q, want exit 4", code, stdout, stderr)
	}
	errObj := decodeJSONMap(t, stderr)
	if errObj["code"] != float64(exitPolicyOrConfirm) {
		t.Fatalf("replay error JSON = %+v", errObj)
	}

	t.Run("exit 2 invalid usage and malformed JSON", func(t *testing.T) {
		plainTxt := filepath.Join(allowedDir, "plain.txt")
		if err := os.WriteFile(plainTxt, []byte("plain text"), 0600); err != nil {
			t.Fatal(err)
		}
		cases := [][]string{
			{"bogus-cmd", "--json"},
			{"query", "unknown", "--data-dir", dataDir, "--json"},
			{"act", "upsert-card", "--doc", docID, "--input", "{not-json", "--data-dir", dataDir, "--json"},
			{"library", "--filter", "invalid-kind", "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json"},
			{"act", "upsert-card", "--doc", docID, "--input", `{"role":"bogus","color":"amber"}`, "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json"},
			{"act", "upsert-card", "--doc", docID, "--input", `{"color":"amber","title":"Missing role"}`, "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json"},
			{"act", "upsert-card", "--doc", docID, "--input", `{"role":"highlight","color":"amber","title":"No anchors"}`, "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json"},
			{"act", "upsert-card", "--doc", docID, "--input", `{"role":"highlight","color":"amber","anchors":[{"chapterHref":"document.md","kind":"invalid"}]}`, "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json"},
			{"act", "update-state", "--doc", docID, "--input", `{"groups":[{"id":"g-bad","title":"Bad","color":"neon"}]}`, "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json"},
			{"snapshot", "--markdown", plainTxt, "--allowed-roots", allowedDir, "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json"},
			{"query", "chapter", "--doc", docID, "--chapter", "nope.xhtml", "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json"},
			{"query", "outline", "--doc", docID, "--mode", "cards", "--card-ids", "nonexistent-card", "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json"},
		}
		for _, args := range cases {
			c, out, errStr := runSubprocessCLI(t, "", nil, args...)
			if c != exitInvalidInput || out != "" {
				t.Errorf("args %v: exit=%d stdout=%q stderr=%q, want exit 2", args, c, out, errStr)
				continue
			}
			if e := decodeJSONMap(t, errStr); e["code"] != float64(exitInvalidInput) {
				t.Errorf("args %v: stderr JSON = %+v", args, e)
			}
		}
	})

	t.Run("flag value -- does not terminate flag parsing", func(t *testing.T) {
		c, out, errStr := runSubprocessCLI(t, "", nil,
			"query", "search", "--doc", docID, "--query", "--", "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
		)
		if c != exitOK || errStr != "" {
			t.Fatalf("search with '--' value: exit=%d stdout=%q stderr=%q", c, out, errStr)
		}
		if got := decodeJSONMap(t, out)["action"]; got != "search" {
			t.Fatalf("unexpected search output: %s", out)
		}
	})

	t.Run("remembered recent_docs obey --allowed-roots", func(t *testing.T) {
		c, out, errStr := runSubprocessCLI(t, "", nil,
			"snapshot", "--markdown", deniedMD, "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
		)
		if c != exitOK || errStr != "" {
			t.Fatalf("unrestricted open deniedMD failed: exit=%d stderr=%q", c, errStr)
		}
		deniedDocID := decodeJSONMap(t, out)["book"].(map[string]any)["docId"].(string)
		c, _, errStr = runSubprocessCLI(t, "", nil,
			"act", "upsert-card", "--doc", deniedDocID,
			"--input", `{"role":"synthesis","color":"amber","title":"Denied Doc Card"}`,
			"--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
		)
		if c != exitOK {
			t.Fatalf("upsert card on denied doc failed: exit=%d stderr=%q", c, errStr)
		}

		c, out, errStr = runSubprocessCLI(t, "", nil,
			"library", "--allowed-roots", allowedDir, "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
		)
		if c != exitOK || errStr != "" {
			t.Fatalf("restricted library failed: exit=%d stderr=%q", c, errStr)
		}
		libObj := decodeJSONMap(t, out)
		if libObj["total"] != float64(1) || libObj["items"].([]any)[0].(map[string]any)["docId"] != docID {
			t.Fatalf("restricted library leaked denied doc: %+v", libObj)
		}

		c, out, errStr = runSubprocessCLI(t, "", nil,
			"snapshot", "--allowed-roots", allowedDir, "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
		)
		if c != exitOK || errStr != "" {
			t.Fatalf("restricted omitted-doc snapshot failed: exit=%d stderr=%q", c, errStr)
		}
		if got := decodeJSONMap(t, out)["book"].(map[string]any)["docId"]; got != docID {
			t.Fatalf("restricted omitted-doc snapshot docId = %v, want %q", got, docID)
		}

		for _, args := range [][]string{
			{"query", "cards", "--doc", deniedDocID, "--allowed-roots", allowedDir, "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json"},
			{"query", "outline", "--mode", "cards", "--doc", deniedDocID, "--allowed-roots", allowedDir, "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json"},
		} {
			c, out, errStr = runSubprocessCLI(t, "", nil, args...)
			if c != exitPolicyOrConfirm || out != "" || decodeJSONMap(t, errStr)["code"] != float64(exitPolicyOrConfirm) {
				t.Fatalf("args %v: exit=%d stdout=%q stderr=%q, want exit 4", args, c, out, errStr)
			}
		}
	})

	t.Run("exit 3 not found", func(t *testing.T) {
		cases := [][]string{
			{"snapshot", "--doc", "md:doesnotexist", "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json"},
			{"snapshot", "--markdown", filepath.Join(allowedDir, "missing.md"), "--allowed-roots", allowedDir, "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json"},
			{"act", "delete-card", "--card-id", "missing-card", "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json"},
		}
		for _, args := range cases {
			c, out, errStr := runSubprocessCLI(t, "", nil, args...)
			if c != exitNotFound || out != "" {
				t.Errorf("args %v: exit=%d stdout=%q stderr=%q, want exit 3", args, c, out, errStr)
				continue
			}
			if e := decodeJSONMap(t, errStr); e["code"] != float64(exitNotFound) {
				t.Errorf("args %v: stderr JSON = %+v", args, e)
			}
		}
	})

	t.Run("exit 4 policy denied", func(t *testing.T) {
		c, out, errStr := runSubprocessCLI(t, "", nil,
			"snapshot", "--markdown", deniedMD, "--allowed-roots", allowedDir,
			"--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
		)
		if c != exitPolicyOrConfirm || out != "" || decodeJSONMap(t, errStr)["code"] != float64(exitPolicyOrConfirm) {
			t.Fatalf("--allowed-roots denial: exit=%d stdout=%q stderr=%q", c, out, errStr)
		}

		c, out, errStr = runSubprocessCLI(t, "", []string{"AGY_SIDEREAD_ALLOWED_ROOTS=" + allowedDir},
			"snapshot", "--markdown", deniedMD,
			"--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
		)
		if c != exitPolicyOrConfirm || out != "" || decodeJSONMap(t, errStr)["code"] != float64(exitPolicyOrConfirm) {
			t.Fatalf("env allowed-roots denial: exit=%d stdout=%q stderr=%q", c, out, errStr)
		}

		c, out, errStr = runSubprocessCLI(t, "", nil,
			"act", "delete-card", "--card-id", "zotero-ann:RO1",
			"--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
		)
		if c != exitPolicyOrConfirm || out != "" || decodeJSONMap(t, errStr)["code"] != float64(exitPolicyOrConfirm) {
			t.Fatalf("readonly card denial: exit=%d stdout=%q stderr=%q", c, out, errStr)
		}
	})
}

func TestCLIConcurrentWithMCPStdio(t *testing.T) {
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	zoteroDir := filepath.Join(dir, "absent")
	mdPath := filepath.Join(dir, "concurrent.md")
	if err := os.WriteFile(mdPath, []byte("# Concurrent Test\n\nParagraph alpha.\n\nParagraph beta.\n"), 0600); err != nil {
		t.Fatal(err)
	}

	rawArgs, err := json.Marshal([]string{"--zotero-dir", zoteroDir, "--data-dir", dataDir})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestCLISubprocessHelper$")
	cmd.Env = append(os.Environ(),
		"AGY_SIDEREAD_CLI_HELPER=1",
		"AGY_SIDEREAD_CLI_ARGS="+string(rawArgs),
		"AGY_SIDEREAD_ZOTERO_DIR=",
		"AGY_SIDEREAD_DATA_DIR=",
		"AGY_SIDEREAD_HTML_PATH=",
		"AGY_SIDEREAD_ALLOWED_ROOTS=",
	)
	cmd.Stderr = os.Stderr

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "concurrent-test", Version: "0.1.0"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("connect MCP stdio: %v", err)
	}
	defer session.Close()

	openRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "open_sideread",
		Arguments: map[string]any{"markdownPath": mdPath},
	})
	if err != nil || openRes.IsError {
		t.Fatalf("MCP open_sideread: %+v %v", openRes, err)
	}
	rawOpen, _ := json.Marshal(openRes.StructuredContent)
	docID := decodeJSONMap(t, string(rawOpen))["targetDocId"].(string)

	var wg sync.WaitGroup
	errs := make(chan error, 32)

	for i := range 6 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			c, _, errStr := runSubprocessCLI(t, "", nil,
				"snapshot", "--doc", docID, "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
			)
			if c != exitOK {
				errs <- fmt.Errorf("cli snapshot %d: exit=%d stderr=%s", idx, c, errStr)
				return
			}
			c, _, errStr = runSubprocessCLI(t, "", nil,
				"act", "upsert-card", "--doc", docID,
				"--input", fmt.Sprintf(`{"role":"synthesis","color":"sage","title":"CLI Card %d"}`, idx),
				"--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
			)
			if c != exitOK {
				errs <- fmt.Errorf("cli upsert-card %d: exit=%d stderr=%s", idx, c, errStr)
				return
			}
			c, _, errStr = runSubprocessCLI(t, "", nil,
				"query", "cards", "--doc", docID, "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
			)
			if c != exitOK {
				errs <- fmt.Errorf("cli query cards %d: exit=%d stderr=%s", idx, c, errStr)
			}
		}(i)
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := range 6 {
			res, err := session.CallTool(ctx, &mcp.CallToolParams{
				Name: "sideread_act",
				Arguments: map[string]any{
					"action": "upsert_card",
					"docId":  docID,
					"card":   map[string]any{"role": "synthesis", "color": "sky", "title": fmt.Sprintf("MCP Card %d", i)},
				},
			})
			if err != nil || res.IsError {
				errs <- fmt.Errorf("mcp upsert_card %d: %+v %v", i, res, err)
				return
			}
			snapRes, err := session.CallTool(ctx, &mcp.CallToolParams{
				Name:      "sideread_query",
				Arguments: map[string]any{"action": "snapshot", "docId": docID},
			})
			if err != nil || snapRes.IsError {
				errs <- fmt.Errorf("mcp snapshot %d: %+v %v", i, snapRes, err)
				return
			}
		}
	}()

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	code, stdout, stderr := runSubprocessCLI(t, "", nil,
		"query", "cards", "--doc", docID, "--zotero-dir", zoteroDir, "--data-dir", dataDir, "--json",
	)
	if code != exitOK || stderr != "" {
		t.Fatalf("final query cards exit=%d stderr=%q", code, stderr)
	}
	if total := decodeJSONMap(t, stdout)["totalCards"]; total != float64(12) {
		t.Fatalf("totalCards after concurrent CLI + MCP writes = %v, want 12", total)
	}
}

func TestInstallScriptLinkCLI(t *testing.T) {
	scriptPath := filepath.Join("..", "..", "scripts", "install")
	tmp := t.TempDir()
	pluginDir := filepath.Join(tmp, "plugin")
	binDir := filepath.Join(tmp, "local-bin")

	runInstall := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(scriptPath, args...)
		cmd.Env = append(os.Environ(), "AGY_PLUGIN_DIR="+pluginDir, "AGY_CLI_BIN_DIR="+binDir)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("install %v failed: %v\n%s", args, err, out)
		}
		return string(out)
	}

	defaultDry := runInstall("--dry-run")
	if strings.Contains(defaultDry, binDir) {
		t.Fatalf("default --dry-run touched CLI_BIN_DIR:\n%s", defaultDry)
	}

	linkDry := runInstall("--dry-run", "--link-cli")
	wantLink := filepath.Join(binDir, "agy-sideread") + " -> " + filepath.Join(pluginDir, "bin", "agy-sideread")
	if !strings.Contains(linkDry, wantLink) {
		t.Fatalf("--dry-run --link-cli missing %q:\n%s", wantLink, linkDry)
	}

	if err := os.MkdirAll(filepath.Join(pluginDir, "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(binDir, 0700); err != nil {
		t.Fatal(err)
	}
	targetBin := filepath.Join(pluginDir, "bin", "agy-sideread")
	if err := os.WriteFile(targetBin, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(binDir, "agy-sideread")
	if err := os.Symlink(targetBin, linkPath); err != nil {
		t.Fatal(err)
	}

	uninstallDry := runInstall("--dry-run", "--uninstall")
	if !strings.Contains(uninstallDry, linkPath) {
		t.Fatalf("--dry-run --uninstall missing symlink line:\n%s", uninstallDry)
	}
	runInstall("--uninstall")
	if _, err := os.Lstat(linkPath); !os.IsNotExist(err) {
		t.Fatalf("matching CLI symlink was not removed on --uninstall: %v", err)
	}
	if _, err := os.Stat(pluginDir); !os.IsNotExist(err) {
		t.Fatalf("pluginDir was not removed on --uninstall: %v", err)
	}

	otherTarget := filepath.Join(tmp, "other-binary")
	if err := os.WriteFile(otherTarget, []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(otherTarget, linkPath); err != nil {
		t.Fatal(err)
	}
	runInstall("--uninstall")
	if _, err := os.Lstat(linkPath); err != nil {
		t.Fatalf("unrelated CLI symlink was removed on --uninstall: %v", err)
	}
}

func writeMinimalCLIPDF(t *testing.T, path string) {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, 7)
	writeObj := func(id int, body string) {
		offsets[id] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", id, body)
	}
	stream := "BT /F1 14 Tf 72 720 Td (Fallback PDFium Text) Tj ET"
	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObj(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	writeObj(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>")
	writeObj(4, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	writeObj(5, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream))
	xref := buf.Len()
	buf.WriteString("xref\n0 6\n0000000000 65535 f \n")
	for id := 1; id <= 5; id++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[id])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xref)
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestMCPServerAugmentsMinimalGUIPathForDarkline(t *testing.T) {
	if os.PathListSeparator == ';' {
		t.Skip("POSIX minimal GUI PATH test")
	}
	dir := t.TempDir()
	fakeHome := filepath.Join(dir, "home")
	localBin := filepath.Join(fakeHome, ".local", "bin")
	if err := os.MkdirAll(localBin, 0700); err != nil {
		t.Fatal(err)
	}
	darklineScript := `#!/bin/sh
echo '{"schema":"reader.flow/1","first_page":1,"page_count":1,"blocks":[{"kind":"page","page":1,"empty":false},{"kind":"para","spans":[{"text":"GUIPathDarklineToken"}],"source":[{"page":1,"rects":[[72,72,300,90]]}]}]}'
`
	if err := os.WriteFile(filepath.Join(localBin, "darkline"), []byte(darklineScript), 0700); err != nil {
		t.Fatal(err)
	}

	pdfPath := filepath.Join(dir, "gui-path.pdf")
	writeMinimalCLIPDF(t, pdfPath)
	zoteroDir := filepath.Join(dir, "absent-zotero")
	dataDir := filepath.Join(dir, "data")
	rawArgs, err := json.Marshal([]string{"--zotero-dir", zoteroDir, "--data-dir", dataDir})
	if err != nil {
		t.Fatal(err)
	}

	// Build a minimal LaunchServices-like environment whose PATH lacks ~/.local/bin
	// and any host darkline installation.
	minimalDir := filepath.Join(dir, "sysbin")
	if err := os.MkdirAll(minimalDir, 0700); err != nil {
		t.Fatal(err)
	}
	if sh, err := exec.LookPath("sh"); err == nil {
		_ = os.Symlink(sh, filepath.Join(minimalDir, "sh"))
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestCLISubprocessHelper$")
	var filteredEnv []string
	for _, kv := range os.Environ() {
		switch {
		case strings.HasPrefix(kv, "HOME="),
			strings.HasPrefix(kv, "PATH="),
			strings.HasPrefix(kv, "AGY_SIDEREAD_"):
			continue
		default:
			filteredEnv = append(filteredEnv, kv)
		}
	}
	cmd.Env = append(filteredEnv,
		"HOME="+fakeHome,
		"PATH="+minimalDir+":/usr/bin:/bin",
		"AGY_SIDEREAD_CLI_HELPER=1",
		"AGY_SIDEREAD_CLI_ARGS="+string(rawArgs),
	)
	cmd.Stderr = os.Stderr

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "gui-path-test", Version: "0.1.0"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("connect MCP stdio: %v", err)
	}
	defer session.Close()

	openRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "open_sideread",
		Arguments: map[string]any{"pdfPath": pdfPath},
	})
	if err != nil || openRes.IsError {
		t.Fatalf("open_sideread: %+v %v", openRes, err)
	}
	rawOpen, _ := json.Marshal(openRes.StructuredContent)
	docID := decodeJSONMap(t, string(rawOpen))["targetDocId"].(string)

	snapRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "sideread_query",
		Arguments: map[string]any{"action": "snapshot", "docId": docID},
	})
	if err != nil || snapRes.IsError {
		t.Fatalf("sideread_query snapshot: %+v %v", snapRes, err)
	}
	rawSnap, _ := json.Marshal(snapRes.StructuredContent)
	snap := decodeJSONMap(t, string(rawSnap))["snapshot"].(map[string]any)
	if snap["pdfEngine"] != "darkline" {
		t.Fatalf("pdfEngine under minimal GUI PATH = %v, want darkline", snap["pdfEngine"])
	}

	chRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "sideread_query",
		Arguments: map[string]any{"action": "chapter", "docId": docID, "spineIndex": 0},
	})
	if err != nil || chRes.IsError {
		t.Fatalf("sideread_query chapter: %+v %v", chRes, err)
	}
	rawCh, _ := json.Marshal(chRes.StructuredContent)
	blocks := decodeJSONMap(t, string(rawCh))["blocks"].([]any)
	if len(blocks) != 1 || blocks[0].(map[string]any)["text"] != "GUIPathDarklineToken" {
		t.Fatalf("unexpected chapter blocks under minimal GUI PATH: %+v", blocks)
	}

	// CLI subcommands launched under the same minimal PATH must resolve the same
	// darkline engine and reuse the darkline FTS index without thrashing.
	searchRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "sideread_query",
		Arguments: map[string]any{"action": "search", "docId": docID, "scope": "book", "query": "GUIPathDarklineToken"},
	})
	if err != nil || searchRes.IsError {
		t.Fatalf("sideread_query search: %+v %v", searchRes, err)
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}

	cliEnv := []string{
		"HOME=" + fakeHome,
		"PATH=" + minimalDir + ":/usr/bin:/bin",
		"AGY_SIDEREAD_DARKLINE_BIN=",
		"AGY_SIDEREAD_DISABLE_DARKLINE=",
	}
	code, cliOut, cliErr := runSubprocessCLI(t, "", cliEnv, "--zotero-dir", zoteroDir, "--data-dir", dataDir, "snapshot", "--doc", docID, "--json")
	if code != 0 {
		t.Fatalf("CLI snapshot under minimal PATH exited %d: %s", code, cliErr)
	}
	cliSnap := decodeJSONMap(t, cliOut)["snapshot"].(map[string]any)
	if cliSnap["pdfEngine"] != "darkline" {
		t.Fatalf("CLI pdfEngine under minimal PATH = %v, want darkline", cliSnap["pdfEngine"])
	}
	code, searchOut, searchErr := runSubprocessCLI(t, "", cliEnv, "--zotero-dir", zoteroDir, "--data-dir", dataDir, "query", "search", "--doc", docID, "--query", "GUIPathDarklineToken", "--json")
	if code != 0 {
		t.Fatalf("CLI search under minimal PATH exited %d: %s", code, searchErr)
	}
	matches := decodeJSONMap(t, searchOut)["matches"].([]any)
	if len(matches) != 1 {
		t.Fatalf("CLI search under minimal PATH matches = %+v, want 1 darkline hit", matches)
	}
}
