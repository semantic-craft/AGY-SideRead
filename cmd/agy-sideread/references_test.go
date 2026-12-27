package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestReferenceOptions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AGY_SIDEREAD_ZOTERO_DIR", "")
	t.Setenv("PATH", os.Getenv("PATH"))
	for _, c := range []struct{ env, flag, xdg, want string }{
		{"env", "flag", "xdg", "env"},
		{"", "flag", "xdg", "flag"},
		{"", "", "xdg", filepath.Join("xdg", "codex-sideread")},
		{"", "", "", filepath.Join(home, ".local", "share", "codex-sideread")},
	} {
		t.Setenv("AGY_SIDEREAD_DATA_DIR", c.env)
		t.Setenv("XDG_DATA_HOME", c.xdg)
		opts, err := referenceOptions(globalFlags{dataDir: c.flag})
		if err != nil || opts.DataDir != c.want || opts.ZoteroDir != filepath.Join(home, "Zotero") {
			t.Fatal(opts, err)
		}
	}
}

func TestReferenceCLISelection(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	out := filepath.Join(root, "output")
	t.Setenv("AGY_SIDEREAD_DATA_DIR", data)
	t.Setenv("AGY_SIDEREAD_ZOTERO_DIR", filepath.Join(root, "missing"))
	t.Setenv("AGY_SIDEREAD_ALLOWED_ROOTS", t.TempDir())
	t.Setenv("PATH", os.Getenv("PATH"))
	for _, tc := range []struct {
		code int
		args []string
	}{
		{2, []string{"query", "export-references", "--output", out}},
		{2, []string{"query", "export-references", "--markdown", "paper.md", "--url", "x", "--output", out}},
		{3, []string{"query", "export-references", "--url", "https://example.org", "--output", out}},
		{2, []string{"act", "import-references", "--input", "{}"}},
		{2, []string{"act", "import-references", "--input", "-", "--doc", "x"}},
	} {
		var stdout, stderr bytes.Buffer
		code := runMain(t.Context(), append([]string{"--json"}, tc.args...), bytes.NewReader(nil), &stdout, &stderr)
		if code != tc.code {
			t.Fatalf("%v: exit %d %s", tc.args, code, stderr.String())
		}
		if code == 2 {
			decodeJSONMap(t, stderr.String())
		} else {
			decodeJSONMap(t, stdout.String())
		}
	}
	files, err := os.ReadDir(root)
	if err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}
