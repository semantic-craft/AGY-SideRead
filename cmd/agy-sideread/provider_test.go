package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPassageProviderOptIn(t *testing.T) {
	t.Setenv("SIDEREAD_PASSAGES", "")
	if err := os.Unsetenv("SIDEREAD_PASSAGES"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if got := passageCommand(); got != "" {
		t.Fatal("no default provider", got)
	}
	provider := filepath.Join(dir, "sideread", "passages")
	if err := os.Mkdir(filepath.Dir(provider), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(provider, []byte("#!/bin/sh\nexit 0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := passageCommand(); got != "" {
		t.Fatal("non-executable provider", got)
	}
	if err := os.Chmod(provider, 0700); err != nil {
		t.Fatal(err)
	}
	if got := passageCommand(); got != provider {
		t.Fatal(got)
	}
	for _, value := range []string{"", "./passages", dir, filepath.Join(dir, "missing")} {
		t.Setenv("SIDEREAD_PASSAGES", value)
		if got := passageCommand(); got != "" {
			t.Fatalf("invalid override %q enabled %q", value, got)
		}
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("SIDEREAD_PASSAGES", provider)
	if got := passageCommand(); got != provider {
		t.Fatal(got)
	}
}
