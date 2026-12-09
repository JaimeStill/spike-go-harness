package toolkit_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/toolkit"
)

func TestWriteReplacesAFile(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	if got := f.ok(t, "fs_write", args{"path": "file", "content": "one"}); got != "created file, 3 bytes" {
		t.Errorf("a new file = %q", got)
	}
	for _, mode := range []fs.FileMode{0o755, 0o640, 0o600} {
		if err := os.Chmod(f.path("file"), mode); err != nil {
			t.Fatal(err)
		}
		if got := f.ok(t, "fs_write", args{"path": "file", "content": "two"}); got != "replaced file, 3 bytes" {
			t.Errorf("an old file = %q", got)
		}
		f.ok(t, "fs_edit", args{"path": "file", "old": "two", "new": "three"})
		holds(t, f.path("file"), "three")
		info, err := os.Stat(f.path("file"))
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != mode {
			t.Errorf("the file has mode %v, want %v", info.Mode().Perm(), mode)
		}
	}
	f.ok(t, "fs_write", args{"path": "file", "content": ""})
	holds(t, f.path("file"), "")
	f.refused(t, "fs_write", args{"path": "file"}, "content is missing")
	if err := os.Mkdir(f.path("dir"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.refused(t, "fs_write", args{"path": "dir", "content": "x"}, "is a directory")
	f.refused(t, "fs_write", args{"path": "file/below", "content": "x"}, "isn't a directory")
	f.refused(t, "fs_write", args{"path": ".", "content": "x"}, "itself")
	only(t, f.space.Name(), "dir", "file")
}

func TestWriteThroughALinkKeepsTheLink(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	put(t, f.path("target"), "one")
	link(t, "target", f.path("link"))
	link(t, "later", f.path("dangling"))
	f.ok(t, "fs_write", args{"path": "link", "content": "two"})
	f.ok(t, "fs_write", args{"path": "dangling", "content": "new"})
	holds(t, f.path("target"), "two")
	holds(t, f.path("later"), "new")
	if to, err := os.Readlink(f.path("link")); err != nil || to != "target" {
		t.Errorf("the link = %q, %v, want it kept", to, err)
	}
}

func TestEditChangesOnlyTheText(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	const before = "\xff\xfe one\r\n\x00caf\xe9 two\r\ntwo\xff"
	put(t, f.path("file"), before)
	f.refused(t, "fs_edit", args{"path": "file", "old": "three", "new": "x"}, "isn't in it")
	f.refused(t, "fs_edit", args{"path": "file", "old": "caf�", "new": "x"}, "aren't valid UTF-8")
	f.refused(t, "fs_edit", args{"path": "file", "old": "two", "new": "x"}, "more than once")
	f.refused(t, "fs_edit", args{"path": "file", "old": "two", "new": "two"}, "the same")
	f.refused(t, "fs_edit", args{"path": "file", "old": "", "new": "x"}, "old is missing")
	f.refused(t, "fs_edit", args{"path": "file", "old": "one"}, "new is missing")
	f.refused(t, "fs_edit", args{"path": "none", "old": "one", "new": "x"}, "doesn't exist")
	holds(t, f.path("file"), before)
	if got := f.ok(t, "fs_edit", args{"path": "file", "old": " one\r\n", "new": " 1\r\n"}); got != "replaced 1 occurrence in file" {
		t.Errorf("one edit = %q", got)
	}
	holds(t, f.path("file"), strings.Replace(before, "one", "1", 1))
	if got := f.ok(t, "fs_edit", args{"path": "file", "old": "two", "new": "", "all": true}); got != "replaced 2 occurrences in file" {
		t.Errorf("an edit of all = %q", got)
	}
	holds(t, f.path("file"), "\xff\xfe 1\r\n\x00caf\xe9 \r\n\xff")
	put(t, f.path("overlap"), "aaa")
	f.refused(t, "fs_edit", args{"path": "overlap", "old": "aa", "new": "b"}, "more than once")
	put(t, f.path("large"), strings.Repeat("x", 17<<20))
	f.refused(t, "fs_edit", args{"path": "large", "old": "x", "new": "y", "all": true}, "bytes")
}

func TestDelete(t *testing.T) {
	project := dir(t)
	nested := filepath.Join(project, "nested", "place")
	outside := put(t, filepath.Join(dir(t), "file"), "outside")
	put(t, filepath.Join(nested, "file"), "")
	f := setUp(t, toolkit.Permissions{Write: []string{project, nested}})
	put(t, f.path("dir", "sub", "file"), "")
	link(t, filepath.Dir(outside), f.path("dir", "sub", "out"))
	link(t, outside, f.path("link"))
	if err := os.Mkdir(f.path("empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.refused(t, "fs_delete", args{"path": "dir"}, "set recursive")
	f.refused(t, "fs_delete", args{"path": "none"}, "doesn't exist")
	for path, want := range map[string]string{
		"link": "deleted link, a link", "empty": "deleted the empty directory empty", "dir/sub/file": "deleted dir/sub/file, a file",
	} {
		if got := f.ok(t, "fs_delete", args{"path": path}); got != want {
			t.Errorf("deleting %s = %q, want %q", path, got, want)
		}
		gone(t, f.path(path))
	}
	if got := f.ok(t, "fs_delete", args{"path": "dir", "recursive": true}); got != "deleted dir and the 2 entries in it" {
		t.Errorf("deleting a directory = %q", got)
	}
	gone(t, f.path("dir"))
	holds(t, outside, "outside")
	for _, path := range []string{".", f.space.Name(), project, nested, filepath.Dir(nested)} {
		f.refused(t, "fs_delete", args{"path": path, "recursive": true}, "place")
	}
	holds(t, filepath.Join(nested, "file"), "")
	only(t, f.space.Name())
}
