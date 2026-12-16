//go:build unix

package toolkit_test

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit"
)

const secret = "the-secret-text"

func TestWhatIsSwappedInAsItIsOpened(t *testing.T) {
	toClosed := func(target string) func(string) error {
		return func(door string) error { return os.Symlink(target, door) }
	}
	toPipe := func(door string) error { return syscall.Mkfifo(door, 0o600) }
	cases := map[string]struct {
		door string
		swap func(door string) error
		tool string
		args map[string]any
	}{
		"a directory for a link, read":     {"dir", toClosed("closed"), "fs_read", map[string]any{"path": "dir/file"}},
		"a directory for a link, listed":   {"dir", toClosed("closed"), "fs_list", map[string]any{"path": "dir"}},
		"a directory for a link, searched": {"dir", toClosed("closed"), "fs_search", map[string]any{"path": ".", "pattern": "."}},
		"a directory for a link, written":  {"dir", toClosed("closed"), "fs_write", map[string]any{"path": "dir/file", "content": "x"}},
		"a directory for a link, edited":   {"dir", toClosed("closed"), "fs_edit", map[string]any{"path": "dir/file", "old": "e", "new": "x"}},
		"a directory for a link, emptied":  {"dir", toClosed("closed"), "fs_delete", map[string]any{"path": "dir", "recursive": true}},
		"a directory for a pipe":           {"dir", toPipe, "fs_read", map[string]any{"path": "dir/file"}},
		"a file for a link, read":          {"plain", toClosed("closed/file"), "fs_read", map[string]any{"path": "plain"}},
		"a file for a link, searched":      {"plain", toClosed("closed/file"), "fs_search", map[string]any{"path": ".", "pattern": "."}},
		"a file for a link, edited":        {"plain", toClosed("closed/file"), "fs_edit", map[string]any{"path": "plain", "old": "t", "new": "x", "all": true}},
		"a file for a link, saved":         {"plain", toClosed("closed/file"), "save_artifact", map[string]any{"path": "plain"}},
		"a directory for a link, saved":    {"dir", toClosed("closed"), "save_artifact", map[string]any{"path": "dir/file"}},
		"a file for a pipe, saved":         {"plain", toPipe, "save_artifact", map[string]any{"path": "plain"}},
		"a file for a pipe":                {"plain", toPipe, "fs_read", map[string]any{"path": "plain"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			project, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			at := func(name string) string { return filepath.Join(project, name) }
			if err := errors.Join(
				os.Mkdir(at("closed"), 0o700), os.WriteFile(at("closed/file"), []byte(secret), 0o600),
				os.Mkdir(at("dir"), 0o700), os.WriteFile(at("dir/file"), []byte("open"), 0o600),
				os.WriteFile(at("plain"), []byte("plain text"), 0o600),
			); err != nil {
				t.Fatal(err)
			}
			kit, err := toolkit.New(toolkit.Permissions{Write: []string{project}, Restrict: []string{at("closed")}})
			if err != nil {
				t.Fatal(err)
			}
			own := filepath.Join(t.TempDir(), "own")
			if err := os.Mkdir(own, 0o700); err != nil {
				t.Fatal(err)
			}
			space, err := os.OpenRoot(own)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = space.Close() }()

			swapped := false
			defer toolkit.SetOpening(func(path string) {
				if path != at(c.door) || swapped {
					return
				}
				swapped = true
				if err := errors.Join(os.Rename(path, at("aside")), c.swap(path)); err != nil {
					t.Error(err)
				}
			})()
			c.args["path"] = at(c.args["path"].(string))
			raw, err := json.Marshal(c.args)
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan string, 1)
			go func() {
				for _, declared := range append(kit.Files(), kit.Artifacts(artifact.Types{})...) {
					if declared.Name == c.tool {
						res, err := declared.Run(t.Context(), tool.Call{Arguments: raw, Scratch: space})
						for _, a := range res.Artifacts {
							res.Parts = append(res.Parts, tool.Text(string(a.Data)).Parts...)
						}
						done <- fmt.Sprint(res.Parts, err)
					}
				}
			}()
			select {
			case got := <-done:
				if !swapped || strings.Contains(got, secret) {
					t.Errorf("swapped %v, and the call gave %q", swapped, got)
				}
			case <-time.After(10 * time.Second):
				panic("the call waits on a pipe")
			}
			entries, err := os.ReadDir(at("closed"))
			if err != nil || len(entries) != 1 {
				t.Errorf("the restricted directory holds %v, %v, want its one file", entries, err)
			}
			if got, err := os.ReadFile(at("closed/file")); err != nil || string(got) != secret {
				t.Errorf("the restricted file holds %q, %v", got, err)
			}
		})
	}
}

func TestAFileChangedDuringAnEditIsLeftAlone(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	own := filepath.Join(t.TempDir(), "own")
	if err := os.Mkdir(own, 0o700); err != nil {
		t.Fatal(err)
	}
	space, err := os.OpenRoot(own)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = space.Close() }()
	kit, err := toolkit.New(toolkit.Permissions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := space.WriteFile("file", []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	defer toolkit.SetOpening(func(path string) {
		if filepath.Base(path) == "file" {
			if err := space.WriteFile("file", []byte("one and another's"), 0o600); err != nil {
				t.Error(err)
			}
		}
	})()
	for _, declared := range kit.Files() {
		if declared.Name != "fs_edit" {
			continue
		}
		_, err := declared.Run(t.Context(), tool.Call{Arguments: []byte(`{"path":"file","old":"one","new":"two"}`), Scratch: space})
		if err == nil || !strings.Contains(err.Error(), "changed while this call ran") {
			t.Errorf("the edit = %v, want it refused", err)
		}
	}
	entries, err := os.ReadDir(own)
	if err != nil || len(entries) != 1 {
		t.Errorf("the space holds %v, %v, want the file alone", entries, err)
	}
	if got, err := space.ReadFile("file"); err != nil || string(got) != "one and another's" {
		t.Errorf("the file holds %q, %v", got, err)
	}
}

func TestAFileChangedDuringASaveDoesNotPassTheLimit(t *testing.T) {
	const most = 32 << 20
	t.Setenv("HOME", t.TempDir())
	kit, err := toolkit.New(toolkit.Permissions{})
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		size   int64
		change func(path string) error
		says   string
	}{
		"grown past the limit":     {most, func(path string) error { return os.Truncate(path, most+1) }, "changed while it was being read"},
		"grown within the limit":   {3, func(path string) error { return os.Truncate(path, 4) }, "changed while it was being read"},
		"cut short":                {3, func(path string) error { return os.Truncate(path, 2) }, "changed while it was being read"},
		"rewritten, the same size": {3, func(path string) error { return os.Chtimes(path, time.Time{}, time.Unix(1, 0)) }, "changed while it was being read"},
		"swapped for a larger one": {3, func(path string) error {
			return errors.Join(os.WriteFile(path+".new", nil, 0o600), os.Truncate(path+".new", most+1), os.Rename(path+".new", path))
		}, "33554433 bytes, more than the 33554432"},
	} {
		t.Run(name, func(t *testing.T) {
			own := t.TempDir()
			space, err := os.OpenRoot(own)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = space.Close() }()
			if err := errors.Join(space.WriteFile("file", nil, 0o600), os.Truncate(filepath.Join(own, "file"), c.size)); err != nil {
				t.Fatal(err)
			}
			changed := false
			defer toolkit.SetOpening(func(path string) {
				if filepath.Base(path) == "file" && !changed {
					changed = true
					if err := c.change(path); err != nil {
						t.Error(err)
					}
				}
			})()
			for _, declared := range kit.Artifacts(artifact.Types{}) {
				if declared.Name != "save_artifact" {
					continue
				}
				res, err := declared.Run(t.Context(), tool.Call{Arguments: []byte(`{"path":"file"}`), Scratch: space})
				if !changed || len(res.Artifacts) != 0 || err == nil || !strings.Contains(err.Error(), c.says) {
					t.Errorf("changed %v, and the save gave %d artifacts, %v, want an error that says %q", changed, len(res.Artifacts), err, c.says)
				}
			}
		})
	}
}
