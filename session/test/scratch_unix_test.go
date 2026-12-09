//go:build unix

package session_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/JaimeStill/spike-go-harness/session"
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

func inHome(t *testing.T) (sessions session.Sessions, home string) {
	t.Helper()
	home = t.TempDir()
	if err := os.Chmod(home, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	sessions = inMemory()
	sessions.Program = "lab"
	return sessions, home
}

func makeDir(path string, mode fs.FileMode) error {
	return errors.Join(os.Mkdir(path, 0o700), os.Chmod(path, mode))
}

func TestTheDefaultScratchIsUnderTheHomeDirectory(t *testing.T) {
	sessions, home := inHome(t)
	s := create(t, sessions)
	kid, forked := startChild(t, s, "c1"), fork(t, s, sessions, "")
	if n := scratchCount(t, home); n != 0 {
		t.Errorf("the home directory holds %d entries before the first use, want none", n)
	}
	useScratch(t, s, s, kid, forked)
	hasMode(t, home, 0o755)
	agent := onlyEntry(t, home)
	lab := onlyEntry(t, agent)
	if want := filepath.Join(home, "agent", "lab"); lab != want {
		t.Errorf("the default location = %q, want %q", lab, want)
	}
	hasMode(t, agent, 0o700)
	hasMode(t, lab, 0o700)
	entries, err := os.ReadDir(lab)
	if err != nil || len(entries) != 3 {
		t.Fatalf("%s holds %v, %v; want three directories side by side", lab, entries, err)
	}
	for _, e := range entries {
		hasMode(t, filepath.Join(lab, e.Name()), 0o700)
	}
	if _, err := os.Stat(filepath.Join(lab, s.ID(), "note")); err != nil {
		t.Errorf("the session's scratch isn't named by its id: %v", err)
	}
	if err := sessions.Delete(t.Context(), s.ID()); err != nil {
		t.Fatal(err)
	}
	if got := onlyEntry(t, lab); filepath.Base(got) != forked.ID() {
		t.Errorf("%s is left, want the fork's alone", got)
	}
}

func TestExistingScratchMakesNothingInTheHomeDirectory(t *testing.T) {
	sessions, home := inHome(t)
	checkExistingScratch(t, sessions, create(t, sessions), home)
}

func TestDeleteMakesNothingInTheHomeDirectory(t *testing.T) {
	sessions, home := inHome(t)
	if err := sessions.Delete(t.Context(), create(t, sessions).ID()); err != nil {
		t.Fatal(err)
	}
	if n := scratchCount(t, home); n != 0 {
		t.Errorf("the home directory holds %d entries, want none", n)
	}
}

func TestAnAgentDirectoryOthersCanRead(t *testing.T) {
	for _, mode := range []fs.FileMode{0o755, 0o777 | fs.ModeSticky} {
		t.Run(mode.String(), func(t *testing.T) {
			sessions, home := inHome(t)
			agent := filepath.Join(home, "agent")
			if err := errors.Join(makeDir(agent, mode), makeDir(filepath.Join(agent, "other"), 0o755)); err != nil {
				t.Fatal(err)
			}
			s := create(t, sessions)
			useScratch(t, s)
			hasMode(t, agent, mode)
			hasMode(t, filepath.Join(agent, "other"), 0o755)
			hasMode(t, filepath.Join(agent, "lab"), 0o700)
			if err := sessions.Delete(t.Context(), s.ID()); err != nil {
				t.Fatal(err)
			}
			if n := scratchCount(t, filepath.Join(agent, "lab")); n != 0 {
				t.Errorf("%d scratch directories are left, want none", n)
			}
		})
	}
}

func TestAToolMayChangeItsScratchsMode(t *testing.T) {
	sessions, _ := inHome(t)
	s := create(t, sessions)
	root := scratch(t, s)
	if err := root.Chmod(".", 0o755); err != nil {
		t.Fatal(err)
	}
	closeRoot(t, root)
	useScratch(t, s)
}

func TestADefaultScratchAnotherUserCouldReach(t *testing.T) {
	link := func(path string) error {
		return errors.Join(makeDir(path+"-target", 0o700), os.Symlink(filepath.Base(path)+"-target", path))
	}
	dangling := func(path string) error { return os.Symlink("nowhere", path) }
	file := func(path string) error { return os.WriteFile(path, nil, 0o600) }
	mode := func(mode fs.FileMode) func(string) error {
		return func(path string) error { return makeDir(path, mode) }
	}
	for name, c := range map[string]struct {
		at    string
		plant func(path string) error
		says  string
	}{
		"home, writable by its group":      {"", func(path string) error { return os.Chmod(path, 0o775) }, "0775"},
		"home, writable by others":         {"", func(path string) error { return os.Chmod(path, 0o757) }, "0757"},
		"agent, a link":                    {"agent", link, "isn't a directory"},
		"agent, a dangling link":           {"agent", dangling, "isn't a directory"},
		"agent, a file":                    {"agent", file, "isn't a directory"},
		"agent, writable by its group":     {"agent", mode(0o775), "0775"},
		"agent, writable by others":        {"agent", mode(0o757), "0757"},
		"the program's, a link":            {"agent/lab", link, "isn't a directory"},
		"the program's, a dangling link":   {"agent/lab", dangling, "isn't a directory"},
		"the program's, a file":            {"agent/lab", file, "isn't a directory"},
		"the program's, open to its group": {"agent/lab", mode(0o710), "0710"},
		"the program's, open to everyone":  {"agent/lab", mode(0o701), "0701"},
	} {
		t.Run(name, func(t *testing.T) {
			sessions, home := inHome(t)
			s := create(t, sessions)
			path := filepath.Join(home, c.at)
			if c.at == "agent/lab" {
				if err := makeDir(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := c.plant(path); err != nil {
				t.Fatal(err)
			}
			before := tree(t, home)
			refusesScratch(t, s, path, c.says, "set Sessions.ScratchDir")
			refused(t, "Delete", sessions.Delete(t.Context(), s.ID()), nil, path, c.says, "set Sessions.ScratchDir")
			open(t, sessions, s.ID())
			equal(t, "the home directory after the refusals", tree(t, home), before)
		})
	}
}

func tree(t *testing.T, dir string) map[string]fs.FileMode {
	t.Helper()
	modes := map[string]fs.FileMode{}
	err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err == nil {
			modes[path] = info.Mode()
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return modes
}

func TestNoHomeDirectory(t *testing.T) {
	for name, at := range map[string]func(home string) string{
		"unset":    func(string) string { return "" },
		"relative": filepath.Base,
		"missing":  func(home string) string { return home + "-missing" },
	} {
		t.Run(name, func(t *testing.T) {
			sessions, home := inHome(t)
			s := create(t, sessions)
			useScratch(t, s)
			t.Chdir(filepath.Dir(home))
			t.Setenv("HOME", at(home))
			refusesScratch(t, s, "home directory", "set Sessions.ScratchDir")
			refused(t, "Delete", sessions.Delete(t.Context(), s.ID()), nil, "home directory", "set Sessions.ScratchDir")
			open(t, sessions, s.ID())
			if name == "missing" {
				if _, err := os.Lstat(at(home)); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("the missing home directory = %v, want it still missing", err)
				}
			}

			t.Setenv("HOME", home)
			if err := sessions.Delete(t.Context(), s.ID()); err != nil {
				t.Fatal(err)
			}
			if n := scratchCount(t, filepath.Join(home, "agent", "lab")); n != 0 {
				t.Errorf("%d scratch directories are left, want none", n)
			}

			t.Setenv("HOME", at(home))
			sessions.ScratchDir = t.TempDir()
			useScratch(t, create(t, sessions))
		})
	}
}
