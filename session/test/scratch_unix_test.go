//go:build unix

package session_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestDeleteFollowsNoLinkOutOfScratch(t *testing.T) {
	outside := t.TempDir()
	kept := filepath.Join(outside, "kept")
	if err := os.WriteFile(kept, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	sessions := inDir(t.TempDir())
	s, other := create(t, sessions), create(t, sessions)
	useScratch(t, s, other)
	dir := filepath.Join(sessions.ScratchDir, s.ID())
	for link, target := range map[string]string{"dir": outside, "file": kept, "sibling": "../" + other.ID(), "up": ".."} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := sessions.Delete(t.Context(), s.ID()); err != nil {
		t.Fatal(err)
	}
	if got := onlyEntry(t, sessions.ScratchDir); filepath.Base(got) != other.ID() {
		t.Errorf("%s is left, want the other session's", got)
	}
	for _, path := range []string{kept, filepath.Join(sessions.ScratchDir, other.ID(), "note")} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("a linked file is gone: %v", err)
		}
	}
}

func TestAScratchReplacedByALink(t *testing.T) {
	sessions := inDir(t.TempDir())
	s, other := create(t, sessions), create(t, sessions)
	useScratch(t, other)
	if err := os.Symlink(other.ID(), filepath.Join(sessions.ScratchDir, s.ID())); err != nil {
		t.Fatal(err)
	}
	root, err := s.Scratch()
	refused(t, "Scratch", err, nil, s.ID(), "isn't a directory")
	if root != nil {
		t.Error("Scratch returned a root beside its error")
	}
	if err := sessions.Delete(t.Context(), s.ID()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(onlyEntry(t, sessions.ScratchDir), "note")); err != nil {
		t.Errorf("the other session's scratch: %v", err)
	}
}

func TestDeleteRemovesReadOnlyDirectories(t *testing.T) {
	outside := t.TempDir()
	if err := os.Chmod(outside, 0o500); err != nil {
		t.Fatal(err)
	}
	sessions := inDir(t.TempDir())
	s := create(t, sessions)
	root := scratch(t, s)
	if err := root.MkdirAll("cache/module/sealed", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("cache/module/sealed/file", nil, 0o400); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root.Name(), "cache", "module", "link")); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []struct {
		name string
		mode fs.FileMode
	}{{"cache/module/sealed", 0}, {"cache/module", 0o500}, {"cache", 0o500}} {
		if err := root.Chmod(dir.name, dir.mode); err != nil {
			t.Fatal(err)
		}
	}
	closeRoot(t, root)
	if err := sessions.Delete(t.Context(), s.ID()); err != nil {
		t.Fatal(err)
	}
	if n := scratchCount(t, sessions.ScratchDir); n != 0 {
		t.Errorf("%d scratch directories are left, want none", n)
	}
	hasMode(t, outside, 0o500)
}

func TestTheDefaultScratchRootIsPrivate(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	sessions := inMemory()
	s := create(t, sessions)
	useScratch(t, s, s)
	root := onlyEntry(t, os.TempDir())
	if want := fmt.Sprintf("spike-go-harness-%d", os.Geteuid()); filepath.Base(root) != want {
		t.Errorf("the default root = %q, want %q", filepath.Base(root), want)
	}
	hasMode(t, root, 0o700)
	hasMode(t, onlyEntry(t, root), 0o700)
	if err := sessions.Delete(t.Context(), s.ID()); err != nil {
		t.Fatal(err)
	}
	if n := scratchCount(t, root); n != 0 {
		t.Errorf("%d scratch directories are left, want none", n)
	}
}

func TestADefaultScratchRootAnotherUserCouldReach(t *testing.T) {
	for name, c := range map[string]struct {
		plant func(path string) error
		says  string
	}{
		"a link to a private directory": {func(path string) error {
			if err := os.Mkdir(path+"-target", 0o700); err != nil {
				return err
			}
			return os.Symlink(filepath.Base(path)+"-target", path)
		}, "isn't a directory"},
		"a dangling link":   {func(path string) error { return os.Symlink("nowhere", path) }, "isn't a directory"},
		"a file":            {func(path string) error { return os.WriteFile(path, nil, 0o600) }, "isn't a directory"},
		"open to its group": {func(path string) error { return errors.Join(os.Mkdir(path, 0o700), os.Chmod(path, 0o710)) }, "0710"},
		"open to everyone":  {func(path string) error { return errors.Join(os.Mkdir(path, 0o700), os.Chmod(path, 0o701)) }, "0701"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("TMPDIR", t.TempDir())
			sessions := inMemory()
			s := create(t, sessions)
			path := filepath.Join(os.TempDir(), fmt.Sprintf("spike-go-harness-%d", os.Geteuid()))
			if err := c.plant(path); err != nil {
				t.Fatal(err)
			}
			root, err := s.Scratch()
			refused(t, "Scratch", err, nil, path, c.says)
			if root != nil {
				t.Error("Scratch returned a root beside its error")
			}
			refused(t, "Delete", sessions.Delete(t.Context(), s.ID()), nil, path, c.says)
			open(t, sessions, s.ID())
		})
	}
}
