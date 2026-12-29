package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"agy-sideread/internal/mcpapp"
)

// The standalone CLI does not run through plugins/codex/launch. Keep the
// launcher's default here while respecting the normal CLI env > flag order.
func referenceOptions(g globalFlags) (mcpapp.ReferenceOptions, error) {
	data := envOrFlag("AGY_SIDEREAD_DATA_DIR", g.dataDir)
	if data == "" {
		base := os.Getenv("XDG_DATA_HOME")
		if base == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return mcpapp.ReferenceOptions{}, err
			}
			base = filepath.Join(home, ".local", "share")
		}
		data = filepath.Join(base, "codex-sideread")
	}
	z, d, _, err := resolveConfig(g.zoteroDir, data, "")
	augmentToolPath()
	return mcpapp.ReferenceOptions{DataDir: d, ZoteroDir: z, AllowedRoots: resolveAllowedRoots(g.allowedRoots)}, err
}

func exportReferences(ctx context.Context, g globalFlags, urls []string, markdownPath, output string, stdout io.Writer) (int, error) {
	if output == "" || (len(urls) == 0) == (markdownPath == "") {
		return exitInvalidInput, fmt.Errorf("%w: specify --output and either --url (repeatable) or --markdown", errUsage)
	}
	opts, err := referenceOptions(g)
	if err != nil {
		return exitInternal, err
	}
	data, report, err := mcpapp.ExportReferences(ctx, opts, urls, markdownPath)
	if err != nil {
		return classifyExitCode(err), err
	}
	code := exitNotFound
	if len(data) > 0 {
		if len(data)+1 > maxCLIInputBytes {
			return exitInvalidInput, fmt.Errorf("%w: manifest exceeds input limit, select fewer URLs", errUsage)
		}
		f, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return exitInternal, err
		}
		_, err = f.Write(append(data, '\n'))
		if err = errors.Join(err, f.Close()); err != nil {
			os.Remove(output)
			return exitInternal, err
		}
		code = exitOK
	}
	return code, writeJSON(stdout, report)
}

func importReferences(ctx context.Context, g globalFlags, raw []byte, confirm string, stdout io.Writer) (int, error) {
	opts, err := referenceOptions(g)
	if err != nil {
		return exitInternal, err
	}
	report, err := mcpapp.ImportReferences(ctx, opts, raw, confirm)
	if err != nil {
		if report.Status == "incomplete" {
			err = errors.Join(err, writeJSON(stdout, report))
		}
		return classifyExitCode(err), err
	}
	code := exitOK
	if report.Status == "confirmation_required" {
		code = exitPolicyOrConfirm
	}
	return code, writeJSON(stdout, report)
}
