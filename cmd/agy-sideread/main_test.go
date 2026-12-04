package main

import (
	"os"
	"path/filepath"
	"testing"
)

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
