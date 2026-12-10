package datadir_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/JaimeStill/spike-go-harness/lab/datadir"
)

func mode(t *testing.T, path string) fs.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return info.Mode().Perm()
}

func TestStart_CreatesRestricted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "data")
	if err := (&datadir.Dir{Path: path}).Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if got := mode(t, path); got != 0o700 {
		t.Errorf("mode = %v, want 0700", got)
	}
}

func TestStart_RestrictsExisting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	if err := (&datadir.Dir{Path: path}).Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if got := mode(t, path); got != 0o700 {
		t.Errorf("mode = %v, want 0700", got)
	}
}

func TestStart_FailsOnAFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := (&datadir.Dir{Path: path}).Start(t.Context()); err == nil {
		t.Error("Start succeeded on a file, want an error")
	}
}
