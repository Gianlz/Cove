package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPickDataDir(t *testing.T) {
	cwd, cfg := t.TempDir(), t.TempDir()

	if got, want := pickDataDir(cwd, cfg), filepath.Join(cfg, "cove"); got != want {
		t.Fatalf("fresh install: got %q, want %q", got, want)
	}
	// no per-user dir available: fall back to ./data
	if got, want := pickDataDir(cwd, ""), filepath.Join(cwd, "data"); got != want {
		t.Fatalf("no config dir: got %q, want %q", got, want)
	}
	// an existing database in the launch directory keeps being used
	os.MkdirAll(filepath.Join(cwd, "data"), 0o755)
	os.WriteFile(filepath.Join(cwd, "data", "cove.db"), nil, 0o600)
	if got, want := pickDataDir(cwd, cfg), filepath.Join(cwd, "data"); got != want {
		t.Fatalf("legacy data: got %q, want %q", got, want)
	}
	// an empty ./data folder alone does not pin it
	other := t.TempDir()
	os.MkdirAll(filepath.Join(other, "data"), 0o755)
	if got, want := pickDataDir(other, cfg), filepath.Join(cfg, "cove"); got != want {
		t.Fatalf("empty data dir: got %q, want %q", got, want)
	}
}
