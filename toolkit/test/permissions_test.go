package toolkit_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/toolkit"
)

func TestNewRefusesAPathItCantPlace(t *testing.T) {
	home := homeDir(t)
	file := put(t, filepath.Join(home, "file"), "")
	cases := map[string]struct {
		permissions toolkit.Permissions
		reason      string
	}{
		"relative restrict":       {toolkit.Permissions{Restrict: []string{"data"}}, "Restrict"},
		"empty restrict":          {toolkit.Permissions{Restrict: []string{""}}, "Restrict"},
		"another's home":          {toolkit.Permissions{Restrict: []string{"~root/x"}}, "Restrict"},
		"zero byte":               {toolkit.Permissions{Restrict: []string{"/a\x00b"}}, "zero byte"},
		"relative write":          {toolkit.Permissions{Write: []string{"./out"}}, "Write"},
		"missing write":           {toolkit.Permissions{Write: []string{filepath.Join(home, "none")}}, "make the directory"},
		"write to a file":         {toolkit.Permissions{Write: []string{file}}, "isn't a directory"},
		"an empty variable":       {toolkit.Permissions{Env: []string{"GOPATH", ""}}, "Env"},
		"a variable set":          {toolkit.Permissions{Env: []string{"A=b"}}, "Env"},
		"a variable read":         {toolkit.Permissions{Env: []string{"$A"}}, "Env"},
		"a library over http":     {toolkit.Permissions{Libraries: []string{"https://a.example/", "http://b.example/"}}, `Libraries entry "http://b.example/"`},
		"a library with no host":  {toolkit.Permissions{Libraries: []string{"https:///libs/"}}, "Libraries"},
		"a port and no host":      {toolkit.Permissions{Libraries: []string{"https://:443/libs/"}}, "Libraries"},
		"a library with no https": {toolkit.Permissions{Libraries: []string{"a.example/libs/"}}, "Libraries"},
		"an empty library":        {toolkit.Permissions{Libraries: []string{""}}, "Libraries"},
		"a library's user":        {toolkit.Permissions{Libraries: []string{"https://b@a.example/"}}, "Libraries"},
		"a library's query":       {toolkit.Permissions{Libraries: []string{"https://a.example/?b"}}, "Libraries"},
		"a library's empty query": {toolkit.Permissions{Libraries: []string{"https://a.example/?"}}, "Libraries"},
		"a library's fragment":    {toolkit.Permissions{Libraries: []string{"https://a.example/#b"}}, "Libraries"},
		"a library's wildcard":    {toolkit.Permissions{Libraries: []string{"https://*.example/"}}, "Libraries"},
		"a library's dots":        {toolkit.Permissions{Libraries: []string{"https://a.example/b/../c/"}}, "Libraries"},
		"a library's hidden dots": {toolkit.Permissions{Libraries: []string{"https://a.example/b/%2e%2E/c/"}}, "Libraries"},
		"a library's backslash":   {toolkit.Permissions{Libraries: []string{"https://a.example/b%5Cc/"}}, "Libraries"},
		"a library's space":       {toolkit.Permissions{Libraries: []string{"https://a.example/b c/"}}, "Libraries"},
		"a library's line break":  {toolkit.Permissions{Libraries: []string{"https://a.example/b\n"}}, "Libraries"},
		"a digit first":           {toolkit.Permissions{Env: []string{"1A"}}, "Env"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			kit, err := toolkit.New(c.permissions)
			if err == nil || kit != nil || !strings.Contains(err.Error(), c.reason) {
				t.Errorf("New = %v, %v, want an error saying %q", kit, err, c.reason)
			}
		})
	}
	only(t, home, "file")
}

func TestNewNeedsAHome(t *testing.T) {
	for _, home := range []string{"", "relative"} {
		t.Setenv("HOME", home)
		if _, err := toolkit.New(toolkit.Permissions{}); err == nil || !strings.Contains(err.Error(), "home directory") {
			t.Errorf("New with HOME=%q: %v, want an error about the home directory", home, err)
		}
	}
}

func TestReadsAreOpenAndWritesAreNot(t *testing.T) {
	outside, project := dir(t), dir(t)
	f := setUp(t, toolkit.Permissions{Write: []string{project}})
	file := put(t, filepath.Join(outside, "notes"), "open")
	if got := f.ok(t, "fs_read", args{"path": file}); got != "open" {
		t.Errorf("read %q, want %q", got, "open")
	}
	where := []string{file, "outside", f.space.Name(), project}
	f.refused(t, "fs_write", args{"path": file, "content": "x"}, where...)
	f.refused(t, "fs_edit", args{"path": file, "old": "open", "new": "x"}, where...)
	f.refused(t, "fs_delete", args{"path": file}, where...)
	f.refused(t, "fs_write", args{"path": filepath.Join(outside, "a", "b"), "content": "x"}, "outside")
	holds(t, file, "open")
	only(t, outside, "notes")

	inside := filepath.Join(project, "new", "file")
	f.ok(t, "fs_write", args{"path": inside, "content": "one"})
	f.ok(t, "fs_edit", args{"path": inside, "old": "one", "new": "two"})
	holds(t, inside, "two")
	f.ok(t, "fs_delete", args{"path": inside})
	gone(t, inside)
	f.ok(t, "fs_write", args{"path": "deep/file", "content": "mine"})
	holds(t, f.path("deep", "file"), "mine")
	f.ok(t, "fs_write", args{"path": f.path("absolute"), "content": "mine"})
	holds(t, f.path("absolute"), "mine")
}

func TestEveryCredentialLocationIsRestricted(t *testing.T) {
	home := homeDir(t)
	f := setUp(t, toolkit.Permissions{Write: []string{home}})
	if len(toolkit.Credentials()) == 0 {
		t.Fatal("there are no credential locations")
	}
	for _, path := range toolkit.Credentials() {
		rest, ok := strings.CutPrefix(path, "~/")
		if !ok {
			f.refused(t, "fs_list", args{"path": path}, "credentials")
			continue
		}
		at := filepath.Join(home, rest)
		f.refused(t, "fs_write", args{"path": path, "content": "x"}, at, "credentials")
		gone(t, at)
		put(t, at, secret)
		f.refused(t, "fs_read", args{"path": path}, at, "credentials")
		f.refused(t, "fs_delete", args{"path": path}, at, "credentials")
		holds(t, at, secret)
	}
	toolkit.Credentials()[0] = "/changed"
	if toolkit.Credentials()[0] == "/changed" {
		t.Error("a caller changed the credential locations")
	}
}

func TestRestrictWinsOverWrite(t *testing.T) {
	project := dir(t)
	closed := filepath.Join(project, "closed")
	file := put(t, filepath.Join(closed, "file"), secret)
	for name, restrict := range map[string]string{"inside": closed, "the same": project, "around": filepath.Dir(project)} {
		t.Run(name, func(t *testing.T) {
			f := setUpIn(t, homeDir(t), session.Sessions{Streams: &memory.Streams{}, Program: "lab"},
				toolkit.Permissions{Write: []string{project}, Restrict: []string{restrict}})
			f.refused(t, "fs_read", args{"path": file}, "the host restricts it")
			f.refused(t, "fs_list", args{"path": closed}, "the host restricts it")
			f.refused(t, "fs_write", args{"path": file, "content": "x"}, "the host restricts it")
			f.refused(t, "fs_write", args{"path": filepath.Join(closed, "new"), "content": "x"}, "the host restricts it")
			f.refused(t, "fs_edit", args{"path": file, "old": secret, "new": "x"}, "the host restricts it")
			f.refused(t, "fs_delete", args{"path": file}, "the host restricts it")
			f.refused(t, "fs_delete", args{"path": closed, "recursive": true}, "the host restricts it")
			holds(t, file, secret)
		})
	}
}

func TestDeletingAroundARestrictedPlace(t *testing.T) {
	project := dir(t)
	parent := filepath.Join(project, "parent")
	file := put(t, filepath.Join(parent, "closed", "file"), secret)
	put(t, filepath.Join(parent, "a"), "a")
	f := setUp(t, toolkit.Permissions{Write: []string{project}, Restrict: []string{filepath.Join(parent, "closed"), filepath.Join(parent, "later")}})
	f.refused(t, "fs_delete", args{"path": parent, "recursive": true}, "closed")
	holds(t, file, secret)
	only(t, parent, "a", "closed")
	if err := os.RemoveAll(filepath.Join(parent, "closed")); err != nil {
		t.Fatal(err)
	}
	f.ok(t, "fs_delete", args{"path": parent, "recursive": true})
	gone(t, parent)
}

func TestAMissingPlaceIsRestrictedOnceItExists(t *testing.T) {
	project := dir(t)
	later := filepath.Join(project, "later")
	dangling := link(t, filepath.Join(project, "target"), filepath.Join(project, "link"))
	f := setUp(t, toolkit.Permissions{Write: []string{project}, Restrict: []string{later, dangling}})
	f.refused(t, "fs_write", args{"path": filepath.Join(later, "x"), "content": "x"}, "the host restricts it")
	f.refused(t, "fs_write", args{"path": filepath.Join(project, "target"), "content": "x"}, "the host restricts it")
	f.refused(t, "fs_write", args{"path": dangling, "content": "x"}, "the host restricts it")
	f.refused(t, "fs_delete", args{"path": dangling}, "the host restricts it")
	only(t, project, "link")
	put(t, filepath.Join(later, "x"), secret)
	put(t, filepath.Join(project, "target"), secret)
	f.refused(t, "fs_read", args{"path": filepath.Join(later, "x")}, "the host restricts it")
	f.refused(t, "fs_read", args{"path": filepath.Join(project, "target")}, "the host restricts it")
}

func TestARestrictedLinkKeepsItsTargetsRestricted(t *testing.T) {
	data := dir(t)
	first := put(t, filepath.Join(data, "first", "file"), secret)
	second := put(t, filepath.Join(data, "second", "file"), secret)
	named := link(t, filepath.Dir(first), filepath.Join(data, "named"))
	f := setUp(t, toolkit.Permissions{Restrict: []string{named}})
	f.refused(t, "fs_read", args{"path": first}, "the host restricts it")
	if got := f.ok(t, "fs_read", args{"path": second}); got != secret {
		t.Errorf("read %q before the link led there", got)
	}
	if err := os.Remove(named); err != nil {
		t.Fatal(err)
	}
	link(t, filepath.Dir(second), named)
	f.refused(t, "fs_read", args{"path": first}, "the host restricts it")
	f.refused(t, "fs_read", args{"path": second}, "the host restricts it")
}

func TestARestrictedPlaceMovedWithinAWritePlace(t *testing.T) {
	project := dir(t)
	closed := filepath.Join(project, "a", "closed")
	put(t, filepath.Join(closed, "file"), secret)
	f := setUp(t, toolkit.Permissions{Write: []string{project}, Restrict: []string{closed}})
	if err := os.Rename(filepath.Join(project, "a"), filepath.Join(project, "b")); err != nil {
		t.Fatal(err)
	}
	f.refused(t, "fs_read", args{"path": filepath.Join(project, "b", "closed", "file")}, "the host restricts it")
}

func TestAWriteLinkPermitsOnlyWhereItLed(t *testing.T) {
	data := dir(t)
	first, second := filepath.Join(data, "first"), filepath.Join(data, "second")
	put(t, filepath.Join(first, "x"), "")
	put(t, filepath.Join(second, "x"), "")
	named := link(t, first, filepath.Join(data, "named"))
	f := setUp(t, toolkit.Permissions{Write: []string{named}})
	f.ok(t, "fs_write", args{"path": filepath.Join(named, "x"), "content": "written"})
	holds(t, filepath.Join(first, "x"), "written")
	if err := os.Remove(named); err != nil {
		t.Fatal(err)
	}
	link(t, second, named)
	f.refused(t, "fs_write", args{"path": filepath.Join(named, "x"), "content": "written"}, "outside")
	holds(t, filepath.Join(second, "x"), "")
}

func TestTheSpaceStaysOpen(t *testing.T) {
	location := dir(t)
	named := filepath.Join(dir(t), "named")
	link(t, location, named)
	cases := map[string]struct {
		sessions session.Sessions
		restrict []string
	}{
		"in the default location":  {sessions: session.Sessions{Program: "lab"}},
		"in a location of its own": {sessions: session.Sessions{ScratchDir: location}},
		"through a link":           {sessions: session.Sessions{ScratchDir: named}},
		"its location restricted":  {sessions: session.Sessions{ScratchDir: location}, restrict: []string{location}},
		"everything restricted":    {sessions: session.Sessions{ScratchDir: location}, restrict: []string{"/"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			c.sessions.Streams = &memory.Streams{}
			f := setUpIn(t, homeDir(t), c.sessions, toolkit.Permissions{Restrict: c.restrict})
			f.ok(t, "fs_write", args{"path": "a/file", "content": "mine"})
			real, err := filepath.EvalSymlinks(f.path("a", "file"))
			if err != nil {
				t.Fatal(err)
			}
			link(t, real, f.path("absolute"))
			link(t, filepath.Join("..", filepath.Base(f.space.Name()), "a"), f.path("around"))
			for _, path := range []string{"a/file", f.path("a", "file"), real, "absolute", "around/file"} {
				if got := f.ok(t, "fs_read", args{"path": path}); got != "mine" {
					t.Errorf("read %s as %q, want %q", path, got, "mine")
				}
			}
			_, other := f.another(t)
			if err := other.WriteFile("file", []byte(secret), 0o600); err != nil {
				t.Fatal(err)
			}
			beside := filepath.Join("..", filepath.Base(other.Name()), "file")
			f.refused(t, "fs_read", args{"path": beside}, "restrict")
			f.refused(t, "fs_read", args{"path": filepath.Join(other.Name(), "file")}, "restrict")
			f.refused(t, "fs_list", args{"path": ".."}, "restrict")
			f.refused(t, "fs_list", args{"path": other.Name()}, "restrict")
			f.refused(t, "fs_write", args{"path": beside, "content": "x"}, "restrict")
			f.refused(t, "fs_delete", args{"path": beside}, "restrict")
		})
	}
}

func TestARelativeLocation(t *testing.T) {
	home := homeDir(t)
	t.Chdir(dir(t))
	f := setUpIn(t, home, session.Sessions{Streams: &memory.Streams{}, ScratchDir: "spaces"}, toolkit.Permissions{})
	f.ok(t, "fs_write", args{"path": "file", "content": "mine"})
	_, other := f.another(t)
	if err := other.WriteFile("file", []byte(secret), 0o600); err != nil {
		t.Fatal(err)
	}
	f.refused(t, "fs_read", args{"path": filepath.Join("..", filepath.Base(other.Name()), "file")}, "other sessions")
	t.Chdir(home)
	f.refused(t, "fs_read", args{"path": "file"}, "no longer at")
}

func TestARestrictedPlaceInTheSpace(t *testing.T) {
	home := homeDir(t)
	sessions := session.Sessions{Streams: &memory.Streams{}, Program: "lab"}
	first := setUpIn(t, home, sessions, toolkit.Permissions{})
	put(t, first.path("closed", "file"), secret)
	kit, err := toolkit.New(toolkit.Permissions{Restrict: []string{first.path("closed")}})
	if err != nil {
		t.Fatal(err)
	}
	first.tools = kit.Files()
	first.refused(t, "fs_read", args{"path": "closed/file"}, "the host restricts it")
	first.ok(t, "fs_write", args{"path": "open", "content": ""})
}

func TestAnotherProgramsSessions(t *testing.T) {
	home := homeDir(t)
	file := put(t, filepath.Join(home, "agent", "other", "session", "file"), secret)
	if err := os.Chmod(filepath.Join(home, "agent"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, sessions := range map[string]session.Sessions{
		"beside":    {Program: "lab"},
		"elsewhere": {ScratchDir: dir(t)},
	} {
		t.Run(name, func(t *testing.T) {
			sessions.Streams = &memory.Streams{}
			f := setUpIn(t, home, sessions, toolkit.Permissions{Write: []string{home}})
			f.refused(t, "fs_read", args{"path": file}, "other sessions")
			f.refused(t, "fs_delete", args{"path": "~/agent", "recursive": true}, "other sessions")
			holds(t, file, secret)
		})
	}
}
