package toolkit_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/toolkit"
)

func TestList(t *testing.T) {
	project := dir(t)
	put(t, filepath.Join(project, "b", "inner", "deep"), "12345")
	put(t, filepath.Join(project, "a"), "123")
	put(t, filepath.Join(project, "closed", "hidden"), secret)
	put(t, filepath.Join(project, "key"), secret)
	put(t, filepath.Join(project, "two\nlines"), "")
	link(t, "closed", filepath.Join(project, "to"))
	f := setUp(t, toolkit.Permissions{Restrict: []string{filepath.Join(project, "closed"), filepath.Join(project, "key")}})
	top := "a (3 bytes)\nb/\nclosed/ (restricted)\nkey (restricted)\nto -> closed\n\"two\\nlines\" (0 bytes)\n"
	if got := f.ok(t, "fs_list", args{"path": project}); got != top {
		t.Errorf("one level = %q, want %q", got, top)
	}
	all := strings.Replace(top, "b/\n", "b/\nb/inner/\nb/inner/deep (5 bytes)\n", 1)
	if got := f.ok(t, "fs_list", args{"path": project, "depth": 3}); got != all {
		t.Errorf("three levels = %q, want %q", got, all)
	}
	if got := f.ok(t, "fs_list", args{}); got != "[the directory is empty]" {
		t.Errorf("the space = %q, want it empty", got)
	}
	f.refused(t, "fs_list", args{"path": filepath.Join(project, "to")}, "the host restricts it")
	f.refused(t, "fs_list", args{"path": filepath.Join(project, "a")}, "not a directory")
	f.refused(t, "fs_list", args{"path": filepath.Join(project, "none")}, "doesn't exist")
	f.refused(t, "fs_list", args{"depth": 0}, "depth")
}

func TestALongListShowsItsStartAndEnd(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	for i := range 3000 {
		put(t, f.path(fmt.Sprintf("file-%04d", i)), "")
	}
	got := f.ok(t, "fs_list", args{})
	if len(got) > mostShown || !strings.HasPrefix(got, "file-0000 ") || !strings.HasSuffix(got, "file-2999 (0 bytes)\n") ||
		!strings.Contains(got, "lines not shown") {
		t.Errorf("listed %d bytes: %.60q", len(got), got)
	}
}

func TestSearch(t *testing.T) {
	project := dir(t)
	put(t, filepath.Join(project, "main.go"), "package main\r\n\nfunc Find() {}\n")
	put(t, filepath.Join(project, "sub", "notes.txt"), "find nothing\nthen Find")
	put(t, filepath.Join(project, "sub", "image"), "Find\x00")
	put(t, filepath.Join(project, "closed", "hidden"), "Find "+secret)
	link(t, "main.go", filepath.Join(project, "link"))
	f := setUp(t, toolkit.Permissions{Restrict: []string{filepath.Join(project, "closed")}})
	put(t, f.path("mine"), "Find me")
	at := func(name string) string { return filepath.Join(project, name) }
	skipped := "[skipped: 1 restricted; 1 binary; 1 links, which aren't followed]"
	for _, c := range []struct {
		args args
		want string
	}{
		{args{"path": project, "pattern": "Find"}, at("main.go") + ":3: func Find() {}\n" + at("sub/notes.txt") + ":2: then Find\n" + skipped},
		{args{"path": project, "pattern": "main$", "name": "*.go"}, at("main.go") + ":1: package main\n[skipped: 1 restricted]"},
		{args{"path": project, "pattern": "(?i)^find", "name": "*.txt"}, at("sub/notes.txt") + ":1: find nothing\n[skipped: 1 restricted]"},
		{args{"path": at("link"), "pattern": "func"}, at("main.go") + ":3: func Find() {}\n"},
		{args{"pattern": "Find"}, "mine:1: Find me\n"},
		{args{"pattern": "absent"}, "[no match in 1 files]"},
	} {
		if got := f.ok(t, "fs_search", c.args); got != c.want {
			t.Errorf("fs_search %v = %q, want %q", c.args, got, c.want)
		}
	}
	f.refused(t, "fs_search", args{"path": at("closed"), "pattern": "Find"}, "the host restricts it")
	f.refused(t, "fs_search", args{"pattern": "("}, "regular expression")
	f.refused(t, "fs_search", args{"pattern": ""}, "pattern is missing")
	f.refused(t, "fs_search", args{"pattern": "x", "name": "[a"}, "name")
	f.refused(t, "fs_search", args{"pattern": "x", "name": "a/*.go"}, "name")
}

func TestSearchIsBounded(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	put(t, f.path("many"), strings.Repeat("match\n", 1000))
	got := f.ok(t, "fs_search", args{"pattern": "match"})
	if n := strings.Count(got, "many:"); n != 200 || !strings.Contains(got, "stopped at 200 matches") {
		t.Errorf("returned %d matches and %.80q", n, got[len(got)-80:])
	}
	put(t, f.path("many"), strings.Repeat("a", 5000)+"match"+strings.Repeat("b", 5000))
	got = f.ok(t, "fs_search", args{"pattern": "match"})
	if len(got) > 400 || !strings.Contains(got, "amatchb") {
		t.Errorf("a long line returned %d bytes: %.400q", len(got), got)
	}
	put(t, f.path("many"), strings.Repeat("a", 2<<20)+"match\nmatch")
	got = f.ok(t, "fs_search", args{"pattern": "match"})
	if !strings.HasPrefix(got, "many:2: match\n") || !strings.Contains(got, "1 lines were searched only in their first") {
		t.Errorf("a line longer than the bound returned %q", got)
	}
}
