package toolkit_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JaimeStill/spike-go-harness/toolkit"
)

func restricted(t *testing.T) (f *fixture, project, file string) {
	t.Helper()
	project = dir(t)
	file = put(t, filepath.Join(project, "closed", "file"), secret)
	return setUp(t, toolkit.Permissions{Write: []string{project}, Restrict: []string{filepath.Join(project, "closed")}}), project, file
}

func TestALinkCantLeadToARestrictedFile(t *testing.T) {
	f, project, file := restricted(t)
	for name, path := range map[string]string{
		"absolute": link(t, file, f.path("absolute")),
		"relative": link(t, filepath.Join("closed", "file"), filepath.Join(project, "relative")),
		"chained":  link(t, f.path("absolute"), filepath.Join(project, "chained")),
	} {
		t.Run(name, func(t *testing.T) {
			f.refused(t, "fs_read", args{"path": path}, path, filepath.Dir(file), "the host restricts it")
			f.refused(t, "fs_search", args{"path": path, "pattern": "secret"}, "the host restricts it")
			f.refused(t, "fs_write", args{"path": path, "content": "x"}, "the host restricts it")
			f.refused(t, "fs_edit", args{"path": path, "old": secret, "new": "x"}, "the host restricts it")
			holds(t, file, secret)
		})
	}
}

func TestALinkInAParentCantLeadPastAPermission(t *testing.T) {
	f, project, file := restricted(t)
	outside := put(t, filepath.Join(dir(t), "file"), "outside")
	link(t, filepath.Dir(file), f.path("in"))
	link(t, "closed", filepath.Join(project, "in"))
	link(t, filepath.Dir(outside), f.path("out"))
	for _, path := range []string{"in/file", filepath.Join(project, "in", "file")} {
		f.refused(t, "fs_read", args{"path": path}, "the host restricts it")
		f.refused(t, "fs_write", args{"path": path, "content": "x"}, "the host restricts it")
		f.refused(t, "fs_write", args{"path": filepath.Join(filepath.Dir(path), "new"), "content": "x"}, "the host restricts it")
		f.refused(t, "fs_delete", args{"path": path}, "the host restricts it")
	}
	f.refused(t, "fs_write", args{"path": "out/file", "content": "x"}, outside, "outside")
	f.refused(t, "fs_write", args{"path": "out/new/file", "content": "x"}, "outside")
	f.refused(t, "fs_delete", args{"path": "out/file"}, "outside")
	holds(t, file, secret)
	holds(t, outside, "outside")
	only(t, filepath.Dir(outside), "file")
}

func TestDotDotCantLeadPastAPermission(t *testing.T) {
	f, project, file := restricted(t)
	link(t, "../closed", filepath.Join(project, "deep", "up"))
	link(t, "deep/../closed/file", filepath.Join(project, "within"))
	up, err := filepath.Rel(f.space.Name(), file)
	if err != nil {
		t.Fatal(err)
	}
	link(t, up, f.path("climbs"))
	for _, path := range []string{
		up,
		"climbs",
		project + "/deep/../closed/file",
		filepath.Join(project, "deep", "up", "file"),
		filepath.Join(project, "within"),
		"/../.." + file,
	} {
		f.refused(t, "fs_read", args{"path": path}, "the host restricts it")
	}
	f.refused(t, "fs_write", args{"path": "../file", "content": "x"}, "other sessions")
	f.refused(t, "fs_write", args{"path": "../../../../file", "content": "x"}, "outside")
}

func TestAHardLinkToARestrictedFile(t *testing.T) {
	home := homeDir(t)
	file := put(t, filepath.Join(home, ".netrc"), secret)
	f := setUp(t, toolkit.Permissions{})
	if err := os.Link(file, f.path("linked")); err != nil {
		t.Skip(err)
	}
	f.refused(t, "fs_read", args{"path": "linked"}, "credentials")
	if got := f.ok(t, "fs_search", args{"pattern": "secret"}); strings.Contains(got, secret) {
		t.Errorf("searched the restricted file: %q", got)
	}
}

func TestWritingOverAHardLinkLeavesTheOtherName(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	outside := put(t, filepath.Join(dir(t), "file"), "outside")
	for _, name := range []string{"written", "edited"} {
		if err := os.Link(outside, f.path(name)); err != nil {
			t.Skip(err)
		}
	}
	f.ok(t, "fs_write", args{"path": "written", "content": "mine"})
	f.ok(t, "fs_edit", args{"path": "edited", "old": "outside", "new": "mine"})
	holds(t, f.path("written"), "mine")
	holds(t, f.path("edited"), "mine")
	holds(t, outside, "outside")
}

func swap(t *testing.T, change func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	wg.Go(func() {
		for round := 1; ctx.Err() == nil; round++ {
			if err := change(); err != nil {
				t.Error(err)
				return
			}
			if round%8 == 0 {
				time.Sleep(2 * time.Millisecond)
			}
		}
	})
	t.Cleanup(func() {
		cancel()
		wg.Wait()
	})
}

func during(t *testing.T, call func() bool) {
	t.Helper()
	passed := 0
	for end := time.Now().Add(700 * time.Millisecond); time.Now().Before(end); {
		if call() {
			passed++
		}
		if t.Failed() {
			return
		}
	}
	if passed == 0 {
		t.Error("no call succeeded, so the swap was never raced")
	}
}

func TestAFileSwappedForALinkWhileCallsRun(t *testing.T) {
	project := dir(t)
	kept := put(t, filepath.Join(project, "kept"), secret)
	f := setUp(t, toolkit.Permissions{Write: []string{project}, Restrict: []string{kept}})
	door, next := filepath.Join(project, "door"), filepath.Join(project, "next")
	put(t, door, "open")
	swap(t, func() error {
		return errors.Join(
			os.Symlink("kept", next), os.Rename(next, door),
			os.WriteFile(next, []byte("open"), 0o600), os.Rename(next, door))
	})
	during(t, func() bool {
		got, err := f.run(t, "fs_read", args{"path": door})
		if strings.Contains(got, secret) {
			t.Errorf("read %q through the swapped link", got)
		}
		found, _ := f.run(t, "fs_search", args{"path": project, "pattern": "."})
		if strings.Contains(found, secret) {
			t.Errorf("searched %q through the swapped link", found)
		}
		_, _ = f.run(t, "fs_write", args{"path": door, "content": "open"})
		holds(t, kept, secret)
		return err == nil
	})
}

func TestADirectorySwappedForALinkWhileCallsRun(t *testing.T) {
	f, project, _ := restricted(t)
	door, aside, way := filepath.Join(project, "door"), filepath.Join(project, "aside"), filepath.Join(project, "way")
	put(t, filepath.Join(door, "file"), "open")
	link(t, "closed", way)
	swap(t, func() error {
		return errors.Join(os.Rename(door, aside), os.Rename(way, door), os.Rename(door, way), os.Rename(aside, door))
	})
	during(t, func() bool {
		got, err := f.run(t, "fs_read", args{"path": filepath.Join(door, "file")})
		if strings.Contains(got, secret) {
			t.Errorf("read %q through the swapped directory", got)
		}
		found, _ := f.run(t, "fs_search", args{"path": project, "pattern": "."})
		if strings.Contains(found, secret) {
			t.Errorf("searched %q through the swapped directory", found)
		}
		return err == nil
	})
}

func TestADirectorySwappedForALinkWhileWritesRun(t *testing.T) {
	f, project, file := restricted(t)
	door := filepath.Join(project, "door")
	swap(t, func() error {
		_ = os.RemoveAll(door)
		_ = os.Symlink("closed", door)
		_ = os.Remove(door)
		_ = os.Mkdir(door, 0o700)
		return nil
	})
	during(t, func() bool {
		_, err := f.run(t, "fs_write", args{"path": filepath.Join(door, "new"), "content": "x"})
		_, _ = f.run(t, "fs_delete", args{"path": filepath.Join(door, "file")})
		_, _ = f.run(t, "fs_delete", args{"path": door, "recursive": true})
		only(t, filepath.Dir(file), "file")
		return err == nil
	})
}
