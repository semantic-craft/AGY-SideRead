package sideread_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestPluginManifestAndMCPConfig(t *testing.T) {
	var mcpCfg struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	readJSONFile(t, "mcp_config.json", &mcpCfg)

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
	readJSONFile(t, "plugin.json", &manifest)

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
	info, err := os.Stat(manifest.Logo)
	if err != nil {
		t.Fatalf("plugin.json logo %q: %v", manifest.Logo, err)
	}
	if info.IsDir() {
		t.Fatalf("plugin.json logo %q is a directory", manifest.Logo)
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

func TestZoteroReadOnlySnapshotGuard(t *testing.T) {
	fset := token.NewFileSet()
	entries, err := os.ReadDir("internal/zotero")
	if err != nil {
		t.Fatalf("read internal/zotero: %v", err)
	}

	var snapshotFile *ast.File
	var snapshotSQLAlias string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		path := filepath.Join("internal/zotero", name)
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		sqlAlias := importLocalName(file, "database/sql")
		openCalls := findPkgCalls(file, sqlAlias, "Open", "OpenDB")
		if name != "snapshot.go" {
			if len(openCalls) > 0 {
				t.Errorf("%s calls sql.Open directly; only snapshot.go may open Zotero SQLite", path)
			}
			continue
		}
		snapshotFile = file
		snapshotSQLAlias = sqlAlias
		if len(openCalls) == 0 {
			t.Fatalf("%s must open the staged snapshot via sql.Open", path)
		}
	}
	if snapshotFile == nil {
		t.Fatal("internal/zotero/snapshot.go not found")
	}

	var openFunc *ast.FuncDecl
	for _, decl := range snapshotFile.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		if len(findPkgCalls(fn.Body, snapshotSQLAlias, "Open", "OpenDB")) > 0 {
			openFunc = fn
			break
		}
	}
	if openFunc == nil {
		t.Fatal("internal/zotero/snapshot.go has no function calling sql.Open")
	}

	var hasReadOnlyDSN, hasStagedPath bool
	var pathVar string
	ast.Inspect(openFunc.Body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.CompositeLit:
			if isSelector(node.Type, "url", "URL") {
				for _, elt := range node.Elts {
					kv, ok := elt.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					key, ok := kv.Key.(*ast.Ident)
					if !ok {
						continue
					}
					if key.Name == "RawQuery" {
						if lit, ok := kv.Value.(*ast.BasicLit); ok && lit.Kind == token.STRING {
							q, _ := strconv.Unquote(lit.Value)
							if strings.Contains(q, "mode=ro") && strings.Contains(q, "query_only(ON)") {
								hasReadOnlyDSN = true
							}
						}
					}
					if key.Name == "Path" {
						if exprHasSelector(kv.Value, "l", "dir") {
							t.Error("snapshot.go url.URL.Path must not reference l.dir")
						}
						if exprHasStagedJoin(kv.Value) {
							hasStagedPath = true
						} else if ident, ok := kv.Value.(*ast.Ident); ok {
							pathVar = ident.Name
						}
					}
				}
			}
		case *ast.CallExpr:
			if isSelector(node.Fun, snapshotSQLAlias, "Open") || isSelector(node.Fun, snapshotSQLAlias, "OpenDB") {
				for _, arg := range node.Args {
					if exprHasSelector(arg, "l", "dir") {
						t.Error("snapshot.go sql.Open must not reference l.dir")
					}
				}
			}
		}
		return true
	})

	if pathVar != "" {
		ast.Inspect(openFunc.Body, func(n ast.Node) bool {
			assign, ok := n.(*ast.AssignStmt)
			if !ok {
				return true
			}
			for i, lhs := range assign.Lhs {
				if !isIdent(lhs, pathVar) {
					continue
				}
				rhs := assign.Rhs[0]
				if i < len(assign.Rhs) {
					rhs = assign.Rhs[i]
				}
				if exprHasSelector(rhs, "l", "dir") {
					t.Errorf("snapshot.go %s assignment must not reference l.dir", pathVar)
				}
				if exprHasStagedJoin(rhs) {
					hasStagedPath = true
				}
			}
			return true
		})
	}

	if !hasReadOnlyDSN {
		t.Error("snapshot.go SQLite DSN must include both mode=ro and query_only(ON)")
	}
	if !hasStagedPath {
		t.Error("snapshot.go must open staged snapshot via filepath.Join(stage, dbName)")
	}
}

func TestFlatV1PackageLayout(t *testing.T) {
	for _, root := range []string{"cmd", "internal"} {
		goDirs := map[string]bool{}
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() && strings.HasSuffix(path, ".go") {
				goDirs[filepath.ToSlash(filepath.Dir(path))] = true
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
		if len(goDirs) == 0 {
			t.Fatalf("no Go packages found under %s/", root)
		}
		for dir := range goDirs {
			if parts := strings.Split(dir, "/"); len(parts) != 2 {
				t.Errorf("package directory %q violates flat %s/<pkg> layout (depth %d)", dir, root, len(parts))
			}
		}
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

func importLocalName(file *ast.File, target string) string {
	for _, imp := range file.Imports {
		pkg, err := strconv.Unquote(imp.Path.Value)
		if err != nil || pkg != target {
			continue
		}
		if imp.Name != nil {
			return imp.Name.Name
		}
		parts := strings.Split(pkg, "/")
		return parts[len(parts)-1]
	}
	return ""
}

func findPkgCalls(node ast.Node, pkgName string, funcs ...string) []*ast.CallExpr {
	if pkgName == "" {
		return nil
	}
	var calls []*ast.CallExpr
	ast.Inspect(node, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || !isIdent(sel.X, pkgName) {
			return true
		}
		if slices.Contains(funcs, sel.Sel.Name) {
			calls = append(calls, call)
		}
		return true
	})
	return calls
}

func isIdent(expr ast.Expr, name string) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == name
}

func isSelector(expr ast.Expr, pkg, sel string) bool {
	s, ok := expr.(*ast.SelectorExpr)
	return ok && isIdent(s.X, pkg) && s.Sel.Name == sel
}

func exprHasSelector(node ast.Node, x, sel string) bool {
	found := false
	ast.Inspect(node, func(n ast.Node) bool {
		if found {
			return false
		}
		if s, ok := n.(*ast.SelectorExpr); ok && isIdent(s.X, x) && s.Sel.Name == sel {
			found = true
			return false
		}
		return true
	})
	return found
}

func exprHasStagedJoin(node ast.Node) bool {
	found := false
	ast.Inspect(node, func(n ast.Node) bool {
		if found {
			return false
		}
		if call, ok := n.(*ast.CallExpr); ok && isSelector(call.Fun, "filepath", "Join") &&
			len(call.Args) == 2 && isIdent(call.Args[0], "stage") && isIdent(call.Args[1], "dbName") {
			found = true
			return false
		}
		return true
	})
	return found
}
