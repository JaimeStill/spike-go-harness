package session_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/JaimeStill/spike-go-harness/session"
)

func scratch(t *testing.T, s *session.Session) *os.Root {
	t.Helper()
	root, err := s.Scratch()
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func closeRoot(t *testing.T, root *os.Root) {
	t.Helper()
	if err := root.Close(); err != nil {
		t.Error(err)
	}
}

func inDir(dir string) session.Sessions {
	s := inMemory()
	s.ScratchDir = dir
	return s
}

func onlyEntry(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("%s holds %v, %v; want one entry", dir, entries, err)
	}
	return filepath.Join(dir, entries[0].Name())
}

func hasMode(t *testing.T, path string, want fs.FileMode) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode() != want|fs.ModeDir {
		t.Errorf("%s has mode %v, want %v", path, info.Mode(), want|fs.ModeDir)
	}
}

func TestEachSessionHasItsOwnScratch(t *testing.T) {
	sessions := inDir(filepath.Join(t.TempDir(), "made", "when missing"))
	s := create(t, sessions)
	kid := startChild(t, s, "c1")
	all := []*session.Session{s, kid, startChild(t, s, "c1"), startChild(t, kid, "c1"), fork(t, s, sessions, ""), fork(t, kid, sessions, "")}
	useScratch(t, all...)
	hasMode(t, sessions.ScratchDir, 0o700)
	entries, err := os.ReadDir(sessions.ScratchDir)
	if err != nil || len(entries) != len(all) {
		t.Fatalf("the root holds %v, %v; want %d directories side by side", entries, err, len(all))
	}
	for _, e := range entries {
		hasMode(t, filepath.Join(sessions.ScratchDir, e.Name()), 0o700)
	}
	for _, held := range all {
		root := scratch(t, open(t, sessions, held.ID()))
		got, err := root.ReadFile("note")
		if err != nil || string(got) != held.ID() {
			t.Errorf("the scratch of %q holds %q, %v", held.ID(), got, err)
		}
		if _, err := root.Stat("../" + entries[0].Name()); err == nil {
			t.Error("a scratch reaches outside itself")
		}
		closeRoot(t, root)
	}
}

func TestScratchIsMadeAgainWhenMissing(t *testing.T) {
	sessions := inDir(filepath.Join(t.TempDir(), "root"))
	s := create(t, sessions)
	for _, remove := range []string{"", sessions.ScratchDir, filepath.Join(sessions.ScratchDir, s.ID())} {
		if remove != "" {
			if err := os.RemoveAll(remove); err != nil {
				t.Fatal(err)
			}
		}
		root := scratch(t, s)
		if _, err := root.Stat("note"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("a new scratch's note = %v, want none", err)
		}
		closeRoot(t, root)
		useScratch(t, s)
	}
}

func TestDeleteMakesNoScratchRoot(t *testing.T) {
	sessions := inDir(filepath.Join(t.TempDir(), "root"))
	if err := sessions.Delete(t.Context(), create(t, sessions).ID()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(sessions.ScratchDir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the scratch root = %v, want none", err)
	}
}
