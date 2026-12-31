package main

import (
	"context"
	"io"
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

func runMain(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 1 && args[0] == "--headless-json" {
		return runHeadless(ctx, stdin, stdout)
	}
	return runCLI(ctx, args, stdin, stdout, stderr)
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

// A user can opt in for all local hosts or override (including disable)
// the adapter for one process. Never discover providers in a project.
func passageCommand() string {
	path, explicit := os.LookupEnv("SIDEREAD_PASSAGES")
	if !explicit {
		dir := os.Getenv("XDG_CONFIG_HOME")
		if dir == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return ""
			}
			dir = filepath.Join(home, ".config")
		}
		path = filepath.Join(dir, "sideread", "passages")
	}
	if !filepath.IsAbs(path) {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return ""
	}
	return path
}
