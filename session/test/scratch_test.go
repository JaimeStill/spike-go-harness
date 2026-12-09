package session_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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

func TestExistingScratchMakesNothing(t *testing.T) {
	top := t.TempDir()
	sessions := inDir(filepath.Join(top, "above", "root"))
	s := create(t, sessions)
	checkExistingScratch(t, sessions, s, top)
}

func checkExistingScratch(t *testing.T, sessions session.Sessions, s *session.Session, top string) {
	t.Helper()
	missing := func(what string) {
		t.Helper()
		root, err := s.ExistingScratch()
		refused(t, "ExistingScratch "+what, err, fs.ErrNotExist, s.ID())
		if root != nil {
			t.Error("ExistingScratch returned a root beside its error")
		}
	}
	missing("with no root")
	if n := scratchCount(t, top); n != 0 {
		t.Errorf("ExistingScratch made %d directories, want none", n)
	}
	other := create(t, sessions)
	useScratch(t, other)
	missing("beside another session's")
	useScratch(t, s)
	root, err := s.ExistingScratch()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := root.ReadFile("note"); err != nil || string(got) != s.ID() {
		t.Errorf("the existing scratch holds %q, %v", got, err)
	}
	if n := scratchCount(t, filepath.Dir(root.Name())); n != 2 {
		t.Errorf("the root holds %d directories, want the two sessions'", n)
	}
	closeRoot(t, root)
	if err := sessions.Delete(t.Context(), s.ID()); err != nil {
		t.Fatal(err)
	}
	missing("after the session's deletion")
}

func refusesScratch(t *testing.T, s *session.Session, says ...string) {
	t.Helper()
	for what, open := range map[string]func() (*os.Root, error){"Scratch": s.Scratch, "ExistingScratch": s.ExistingScratch} {
		root, err := open()
		refused(t, what, err, nil, says...)
		if errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s = %v, want no error that says the scratch is only missing", what, err)
		}
		if root != nil {
			t.Errorf("%s returned a root beside its error", what)
		}
	}
}

func TestASessionWithNoScratchLocation(t *testing.T) {
	t.Setenv("HOME", "")
	sessions := inMemory()
	s := create(t, sessions)
	startChild(t, s, "c1")
	refusesScratch(t, s, s.ID(), "set Sessions.Program or Sessions.ScratchDir")
	if err := sessions.Delete(t.Context(), s.ID()); err != nil {
		t.Fatal(err)
	}
	equal(t, "left", streamNames(t, sessions), []string{})
}

func TestAProgramThatNamesNoDirectory(t *testing.T) {
	for _, program := range []string{".", "..", "/", "/lab", "lab/", "a/b", "../lab", `a\b`, "a\x00b", "a\nb", "\xff", strings.Repeat("a", 256)} {
		t.Run(program, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			sessions := inMemory()
			sessions.Program = program
			s := create(t, sessions)
			refusesScratch(t, s, s.ID(), "set Sessions.Program")
			refused(t, "Delete", sessions.Delete(t.Context(), s.ID()), nil, "set Sessions.Program")
			open(t, sessions, s.ID())
			if n := scratchCount(t, home); n != 0 {
				t.Errorf("the home directory holds %d entries, want none", n)
			}
		})
	}
}

func TestAScratchDirWinsOverTheProgram(t *testing.T) {
	for _, program := range []string{"lab", "a/b"} {
		home := t.TempDir()
		t.Setenv("HOME", home)
		sessions := inDir(t.TempDir())
		sessions.Program = program
		s := create(t, sessions)
		useScratch(t, s)
		if got := onlyEntry(t, sessions.ScratchDir); filepath.Base(got) != s.ID() {
			t.Errorf("ScratchDir holds %q, want the session's", got)
		}
		if n := scratchCount(t, home); n != 0 {
			t.Errorf("the home directory holds %d entries, want none", n)
		}
		if err := sessions.Delete(t.Context(), s.ID()); err != nil {
			t.Fatal(err)
		}
		if n := scratchCount(t, sessions.ScratchDir); n != 0 {
			t.Errorf("%d scratch directories are left, want none", n)
		}
	}
}
