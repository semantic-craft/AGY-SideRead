package sideread_test

import (
	"context"
	"encoding/json"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"agy-sideread/internal/mcpapp"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestPluginManifestAndMCPConfig(t *testing.T) {
	const root = "plugins/agy"
	var mcpCfg struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	readJSONFile(t, filepath.Join(root, "mcp_config.json"), &mcpCfg)

	srv, ok := mcpCfg.MCPServers["sideread"]
	if !ok {
		t.Fatal("mcp_config.json missing mcpServers.sideread")
	}
	if strings.Contains(srv.Command, "${") {
		t.Fatalf("mcpServers.sideread.command %q must not contain variable expansion", srv.Command)
	}
	if srv.Command != "/usr/bin/env" && !filepath.IsAbs(srv.Command) {
		t.Fatalf("mcpServers.sideread.command %q must be /usr/bin/env or an absolute path", srv.Command)
	}
	if len(srv.Args) == 0 || srv.Args[0] != "${PLUGIN_ROOT}/bin/agy-sideread" {
		t.Fatalf("mcpServers.sideread.args[0] = %q, want ${PLUGIN_ROOT}/bin/agy-sideread", srv.Args)
	}
	if !slices.Contains(srv.Args, "--data-dir=${PLUGIN_DATA}") {
		t.Fatalf("mcpServers.sideread.args %q missing --data-dir=${PLUGIN_DATA}", srv.Args)
	}

	var manifest struct {
		Name        string `json:"name"`
		DisplayName string `json:"displayName"`
		Version     string `json:"version"`
		Logo        string `json:"logo"`
	}
	readJSONFile(t, filepath.Join(root, "plugin.json"), &manifest)

	if strings.TrimSpace(manifest.Name) == "" {
		t.Error("plugin.json missing name")
	}
	if strings.TrimSpace(manifest.DisplayName) == "" {
		t.Error("plugin.json missing displayName")
	}
	if strings.TrimSpace(manifest.Version) == "" {
		t.Error("plugin.json missing version")
	}
	if strings.TrimSpace(manifest.Logo) == "" {
		t.Fatal("plugin.json missing logo")
	}
	// The installer preserves the shared logo's repository-relative path.
	info, err := os.Stat(manifest.Logo)
	if err != nil {
		t.Fatalf("plugin.json logo %q: %v", manifest.Logo, err)
	}
	if info.IsDir() {
		t.Fatalf("plugin.json logo %q is a directory", manifest.Logo)
	}
}

func TestCodexPluginManifest(t *testing.T) {
	const root = "plugins/codex"
	var manifest struct {
		Name, Version, Skills, MCPServers string
		Interface                         struct{ Logo string }
	}
	readJSONFile(t, filepath.Join(root, ".codex-plugin/plugin.json"), &manifest)
	var market struct {
		Name    string
		Plugins []struct {
			Name   string
			Source struct{ Source, Path string }
		}
	}
	readJSONFile(t, filepath.Join(root, "marketplace.json"), &market)
	if market.Name != "sideread-local" || len(market.Plugins) != 1 {
		t.Fatalf("unexpected Codex marketplace: %+v", market)
	}
	entry := market.Plugins[0]
	if entry.Name != "sideread" || entry.Name != manifest.Name || entry.Source.Source != "local" || entry.Source.Path != "./plugins/sideread" {
		t.Fatalf("marketplace entry does not resolve to the installed SideRead plugin: %+v", entry)
	}
	if manifest.Version == "" || manifest.MCPServers != "./.mcp.json" || manifest.Interface.Logo != "./logo.svg" {
		t.Fatalf("invalid Codex plugin metadata: %+v", manifest)
	}
	if _, err := os.Stat(filepath.Join(root, manifest.Skills, manifest.Name, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"launch", "query"} {
		info, err := os.Stat(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
			t.Errorf("%s must be executable", name)
		}
	}
}

func TestNoLocalServerOrForbiddenGoImports(t *testing.T) {
	forbidden := map[string]bool{
		"net":      true,
		"net/http": true,
		"net/rpc":  true,
	}
	fset := token.NewFileSet()
	for _, root := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, imp := range file.Imports {
				pkg, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					return err
				}
				if forbidden[pkg] || strings.Contains(strings.ToLower(pkg), "websocket") {
					t.Errorf("%s imports forbidden package %q", path, pkg)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
}

func TestNoHardcodedHostPaths(t *testing.T) {
	skipDirs := map[string]bool{
		".git":            true,
		"ui/node_modules": true,
		"bin":             true,
		".artideck":       true,
		"ui/test":         true,
	}
	skipFiles := map[string]bool{
		"ui/package-lock.json":             true,
		"internal/mcpapp/assets/pane.html": true,
	}
	checkedExts := map[string]bool{
		".go":   true,
		".ts":   true,
		".html": true,
		".css":  true,
		".json": true,
	}
	patterns := []string{"/Users/", "/home/", `C:\Users\`}

	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(filepath.Clean(path))
		if d.IsDir() {
			if skipDirs[rel] {
				return filepath.SkipDir
			}
			return nil
		}
		if skipFiles[rel] || strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		if !checkedExts[filepath.Ext(rel)] && !strings.HasPrefix(rel, "scripts/") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		content := string(data)
		for _, pat := range patterns {
			if strings.Contains(content, pat) {
				t.Errorf("%s contains hardcoded host path fragment %q", rel, pat)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repo: %v", err)
	}
}

func TestModelVisibleToolBudget(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	app, err := mcpapp.New(filepath.Join(dir, "absent"), filepath.Join(dir, "data"), "")
	if err != nil {
		t.Fatalf("mcpapp.New: %v", err)
	}
	defer app.Close()

	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := app.Connect(ctx, serverTransport)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "arch-test", Version: "0.2.0"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer clientSession.Close()

	list, err := clientSession.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var modelTools []*mcp.Tool
	var modelNames []string
	for _, tool := range list.Tools {
		ui, _ := tool.Meta["ui"].(map[string]any)
		if reflect.DeepEqual(ui["visibility"], []any{"app"}) {
			continue
		}
		modelTools = append(modelTools, tool)
		modelNames = append(modelNames, tool.Name)
	}
	if len(modelTools) > 6 {
		t.Fatalf("model-visible tool count = %d (%v), exceeds budget of 6", len(modelTools), modelNames)
	}

	declared := mcpapp.ModelVisibleTools()
	wantNames := make([]string, len(declared))
	for i, d := range declared {
		wantNames[i] = d.Name
	}
	slices.Sort(modelNames)
	slices.Sort(wantNames)
	if !slices.Equal(modelNames, wantNames) {
		t.Fatalf("registered model-visible tools = %v, ModelVisibleTools() = %v", modelNames, wantNames)
	}

	wire, err := json.Marshal(modelTools)
	if err != nil {
		t.Fatalf("marshal model tools: %v", err)
	}
	if len(wire) >= 16<<10 {
		t.Fatalf("model-visible tools/list JSON = %d bytes, exceeds 16 KiB budget", len(wire))
	}
}

func readJSONFile(t *testing.T, path string, dst any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if err := json.Unmarshal(data, dst); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
}
