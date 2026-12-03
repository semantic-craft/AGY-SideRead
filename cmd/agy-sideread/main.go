package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"agy-sideread/internal/mcpapp"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() (err error) {
	zoteroFlag := flag.String("zotero-dir", "", "Zotero data directory")
	dataFlag := flag.String("data-dir", "", "SideRead data directory")
	htmlFlag := flag.String("html-path", "", "MCP App HTML override")
	flag.Parse()
	if flag.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	zoteroDir := envOrFlag("AGY_SIDEREAD_ZOTERO_DIR", *zoteroFlag)
	if zoteroDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		zoteroDir = filepath.Join(home, "Zotero")
	}
	dataDir := envOrFlag("AGY_SIDEREAD_DATA_DIR", *dataFlag)
	if dataDir == "" {
		config, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		dataDir = filepath.Join(config, "agy-sideread")
	}
	app, err := mcpapp.New(zoteroDir, dataDir, envOrFlag("AGY_SIDEREAD_HTML_PATH", *htmlFlag))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, app.Close()) }()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return app.Run(ctx)
}

func envOrFlag(name, value string) string {
	if env := os.Getenv(name); env != "" {
		return env
	}
	return value
}
