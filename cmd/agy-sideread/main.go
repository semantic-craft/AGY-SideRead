package main

import (
	"context"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"agy-sideread/internal/mcpapp"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(runMain(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func resolveConfig(zoteroFlag, dataFlag, htmlFlag string) (zoteroDir, dataDir, htmlPath string, err error) {
	zoteroDir = envOrFlag("AGY_SIDEREAD_ZOTERO_DIR", zoteroFlag)
	if zoteroDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", "", "", err
		}
		zoteroDir = filepath.Join(home, "Zotero")
	}
	dataDir = envOrFlag("AGY_SIDEREAD_DATA_DIR", dataFlag)
	if dataDir == "" {
		config, err := os.UserConfigDir()
		if err != nil {
			return "", "", "", err
		}
		dataDir = filepath.Join(config, "agy-sideread")
	}
	htmlPath = envOrFlag("AGY_SIDEREAD_HTML_PATH", htmlFlag)
	return zoteroDir, dataDir, htmlPath, nil
}

func resolveAllowedRoots(flagValue string) []string {
	return mcpapp.ParseAllowedRoots(envOrFlag("AGY_SIDEREAD_ALLOWED_ROOTS", flagValue))
}

func envOrFlag(name, value string) string {
	if env := os.Getenv(name); env != "" {
		return env
	}
	return value
}
