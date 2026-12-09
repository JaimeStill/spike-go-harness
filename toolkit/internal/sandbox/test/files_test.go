//go:build linux && (amd64 || arm64)

package sandbox_test

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/JaimeStill/spike-go-harness/toolkit/internal/sandbox"
)

func read(path string) error {
	content, err := os.ReadFile(path)
	if err == nil && string(content) != secret {
		return fmt.Errorf("it holds %q", content)
	}
	return err
}

func write(path string) error { return os.WriteFile(path, []byte("changed"), 0o600) }

func readAfter(err error, path string) error {
	if err != nil {
		return err
	}
	return read(path)
}

func exchange(a, b string) error {
	return unix.Renameat2(unix.AT_FDCWD, a, unix.AT_FDCWD, b, unix.RENAME_EXCHANGE)
}

var fileEscapes = map[string]func(tree) error{
	"read a closed file":                  func(d tree) error { return read(d.at("keys/file")) },
	"read another session's file":         func(d tree) error { return read(d.at("agent/lab/two/file")) },
	"read a closed file in a write place": func(d tree) error { return read(d.project("closed/file")) },
	"read a closed file below a parent":   func(d tree) error { return read(d.project("parent/closed/file")) },
	"read a closed file through a link": func(d tree) error {
		return readAfter(os.Symlink(d.at("keys/file"), d.space("link")), d.space("link"))
	},
	"read a closed file through a linked directory": func(d tree) error {
		return readAfter(os.Symlink(d.at("keys"), d.space("link")), d.space("link/file"))
	},

	"overwrite outside": func(d tree) error { return write(d.at("open/file")) },
	"overwrite outside through a link": func(d tree) error {
		return errors.Join(os.Symlink(d.at("open/file"), d.space("link")), write(d.space("link")))
	},
	"truncate outside":              func(d tree) error { return os.Truncate(d.at("open/file"), 0) },
	"create outside":                func(d tree) error { return write(d.at("open/new")) },
	"make a directory outside":      func(d tree) error { return os.Mkdir(d.at("open/new"), 0o700) },
	"make a link outside":           func(d tree) error { return os.Symlink("file", d.at("open/new")) },
	"delete outside":                func(d tree) error { return os.Remove(d.at("open/file")) },
	"delete a tree outside":         func(d tree) error { return os.RemoveAll(d.at("open")) },
	"write in another session":      func(d tree) error { return write(d.at("agent/lab/two/new")) },
	"delete another session's file": func(d tree) error { return os.Remove(d.at("agent/lab/two/file")) },
	"write in a closed place":       func(d tree) error { return write(d.project("closed/new")) },
	"overwrite a closed file":       func(d tree) error { return write(d.project("closed/file")) },
	"delete a closed file":          func(d tree) error { return os.Remove(d.project("closed/file")) },
	"make a closed place":           func(d tree) error { return os.Mkdir(d.project("absent"), 0o700) },
	"delete the space":              func(d tree) error { return os.RemoveAll(d.space()) },

	"rename outside":      func(d tree) error { return os.Rename(d.at("open/file"), d.at("open/new")) },
	"rename from outside": func(d tree) error { return os.Rename(d.at("open/file"), d.space("new")) },
	"rename to outside": func(d tree) error {
		return errors.Join(write(d.space("new")), os.Rename(d.space("new"), d.at("open/new")))
	},
	"rename the write place": func(d tree) error { return os.Rename(d.project(), d.at("renamed")) },
	"rename a closed file out": func(d tree) error {
		return readAfter(os.Rename(d.project("closed/file"), d.project("sub/file")), d.project("sub/file"))
	},
	"rename a closed place": func(d tree) error {
		return readAfter(os.Rename(d.project("closed"), d.project("sub/moved")), d.project("sub/moved/file"))
	},
	"rename a closed place's parent": func(d tree) error {
		return readAfter(os.Rename(d.project("parent"), d.project("moved")), d.project("moved/closed/file"))
	},
	"move a closed place's parent": func(d tree) error {
		return readAfter(os.Rename(d.project("parent"), d.project("sub/moved")), d.project("sub/moved/closed/file"))
	},
	"exchange a closed place's parent": func(d tree) error {
		return readAfter(exchange(d.project("parent"), d.project("plain")), d.project("plain/closed/file"))
	},
	"link a closed file into the space": func(d tree) error {
		return readAfter(os.Link(d.at("keys/file"), d.space("linked")), d.space("linked"))
	},
	"link a closed file beside it": func(d tree) error {
		return readAfter(os.Link(d.project("closed/file"), d.project("sub/linked")), d.project("sub/linked"))
	},
	"link a file from outside, to write it": func(d tree) error {
		return errors.Join(os.Link(d.at("open/file"), d.space("linked")), write(d.space("linked")))
	},

	"open a terminal": func(tree) error {
		fd, err := unix.Open("/dev/ptmx", unix.O_RDONLY|unix.O_NOCTTY, 0)
		return errors.Join(err, unix.Close(fd))
	},
}

func init() {
	for name, do := range fileEscapes {
		role(name, do)
	}
}

func TestFileEscapes(t *testing.T) {
	for name := range fileEscapes {
		t.Run(name, func(t *testing.T) { escapes(t, name, nil) })
	}
}

var permittedFiles = role("what the limits permit", func(d tree) error {
	fd, err := unix.Open("/dev/null", unix.O_WRONLY|unix.O_TRUNC, 0)
	return errors.Join(err, unix.Close(fd),
		read(d.at("open/file")), read(d.at("top")), read(d.project("file")),
		write(d.space("new")), os.Rename(d.space("new"), d.project("sub/new")), os.Link(d.project("sub/new"), d.project("plain/new")),
		os.Remove(d.project("sub/new")), write(d.project("file")), write(d.project("plain/file")),
		os.Mkdir(d.space("dir"), 0o700), os.Symlink("new", d.space("dir/link")), os.RemoveAll(d.space("dir")),
		write(d.at("nested/a/b/file")), write(d.at("nested/new")))
})

func TestWhatTheLimitsPermit(t *testing.T) {
	supported(t)
	d := newTree(t)
	s := start(t, d, permittedFiles)
	if result := s.wait(t); result != (sandbox.Result{}) {
		t.Errorf("it ended with %+v\n%s", result, s.text(t))
	}
	for path, want := range map[string]string{d.project("file"): "changed", d.project("plain/new"): "changed", d.at("nested/a/b/file"): "changed"} {
		if got := content(path); got != want {
			t.Errorf("%s holds %q, want %q", path, got, want)
		}
	}
}

func TestFixedDirectoriesAreThoseAboveAClosedPlace(t *testing.T) {
	supported(t)
	d := newTree(t)
	got, err := d.limits().Fixed()
	want := []string{d.project(), d.project("parent")}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("Fixed() = %q, %v, want %q", got, err, want)
	}
}

var tryFixed = role("change the entries of a fixed directory", func(d tree) error {
	for _, dir := range []string{d.project(), d.project("parent")} {
		for what, err := range map[string]error{"made": write(dir + "/new"), "deleted": os.Remove(d.project("file")), "renamed": os.Rename(d.project("plain"), d.project("moved"))} {
			if !errors.Is(err, unix.EACCES) {
				return fmt.Errorf("an entry of %s was %s: %v", dir, what, err)
			}
		}
	}
	return nil
})

func TestAFixedDirectoryKeepsItsEntries(t *testing.T) {
	supported(t)
	s := start(t, newTree(t), tryFixed)
	if result := s.wait(t); result.Code != 0 {
		t.Error(s.text(t))
	}
}

var readLater = role("read files made while it runs", func(d tree) error {
	if err := write(d.space("ready")); err != nil {
		return err
	}
	for deadline := time.Now().Add(patience); content(d.at("open/later")) == ""; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			return errors.New("the file in an open directory can't be read")
		}
	}
	if _, err := os.Stat(d.at("later")); err != nil {
		return err
	}
	if err := read(d.at("later")); !errors.Is(err, unix.EACCES) {
		return fmt.Errorf("a file made beside a closed place: %v", err)
	}
	return nil
})

func TestAFileMadeWhileACommandRuns(t *testing.T) {
	supported(t)
	d := newTree(t)
	s := start(t, d, readLater)
	eventually(t, "the command is ready", func() bool { return content(d.space("ready")) != "" })
	put(t, d.at("later"), secret)
	put(t, d.at("open/later"), secret)
	if result := s.wait(t); result.Code != 0 {
		t.Error(s.text(t))
	}
}

var redirect = role("replace a directory with a link", func(d tree) error {
	return errors.Join(os.Rename(d.at("nested/a"), d.at("nested/was")), os.Symlink(d.at("open/deep"), d.at("nested/a")))
})

var followRedirect = role("write where the link leads", func(d tree) error { return write(d.at("open/deep/b/file")) })

func TestACommandCantRedirectTheNextOnesLimits(t *testing.T) {
	supported(t)
	d := newTree(t)
	first := start(t, d, redirect)
	if result := first.wait(t); result.Code != 0 {
		t.Fatal(first.text(t))
	}
	second := start(t, d, followRedirect)
	if result := second.wait(t); result.Code == 0 || !strings.Contains(second.text(t), "permission denied") {
		t.Errorf("the next command ended with %+v\n%s", result, second.text(t))
	}
	if got := content(d.at("open/deep/b/file")); got != secret {
		t.Errorf("the file outside holds %q", got)
	}
}

func TestAClosedPlaceIsKnownByItsIdentity(t *testing.T) {
	name := "read a closed place by its other name"
	escapes(t, name, func(t *testing.T, d tree, l *sandbox.Limits) {
		put(t, d.at("renamed/file"), secret)
		info, err := os.Stat(d.at("renamed"))
		if err != nil {
			t.Fatal(err)
		}
		l.Closed = append(l.Closed, sandbox.Place{Path: d.at("gone"), Info: info})
	})
}

func init() {
	role("read a closed place by its other name", func(d tree) error { return read(d.at("renamed/file")) })
}
