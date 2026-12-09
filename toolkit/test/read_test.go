package toolkit_test

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/JaimeStill/spike-go-harness/toolkit"
)

const mostShown = 33 << 10

func numbered(from, to int) string {
	var b strings.Builder
	for i := from; i <= to; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	return b.String()
}

func TestReadPages(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	put(t, f.path("ten"), numbered(1, 10))
	put(t, f.path("open-ended"), "a\nb")
	put(t, f.path("empty"), "")
	for _, c := range []struct {
		args args
		want string
	}{
		{args{"path": "ten"}, numbered(1, 10)},
		{args{"path": "ten", "offset": 9}, numbered(9, 10)},
		{args{"path": "ten", "limit": 10}, numbered(1, 10)},
		{args{"path": "ten", "offset": 3, "limit": 2}, numbered(3, 4) + "[more lines follow; to read on, set offset to 5]"},
		{args{"path": "open-ended", "offset": 2}, "b"},
		{args{"path": "empty"}, "[the file is empty]"},
	} {
		if got := f.ok(t, "fs_read", c.args); got != c.want {
			t.Errorf("fs_read %v = %q, want %q", c.args, got, c.want)
		}
	}
	f.refused(t, "fs_read", args{"path": "ten", "offset": 11}, "it has 10 lines")
	f.refused(t, "fs_read", args{"path": "open-ended", "offset": 3}, "it has 2 lines")
	f.refused(t, "fs_read", args{"path": "ten", "offset": 0}, "offset")
	f.refused(t, "fs_read", args{"path": "ten", "limit": 0}, "limit")
	f.refused(t, "fs_read", args{"path": "none/file"}, "none doesn't exist")
	f.refused(t, "fs_read", args{"path": "ten/file"}, "isn't a directory")
	f.refused(t, "fs_read", args{"path": "."}, "fs_list")
}

func TestALongReadShowsItsStartAndEndAndHowToGetTheRest(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	const lines = 20_000
	put(t, f.path("long"), numbered(1, lines))
	seen := map[int]bool{}
	offset, limit := 1, lines
	for calls := 0; limit > 0; calls++ {
		if calls == 100 {
			t.Fatalf("after %d calls, %d lines were read", calls, len(seen))
		}
		got := f.ok(t, "fs_read", args{"path": "long", "offset": offset, "limit": limit})
		if len(got) > mostShown {
			t.Fatalf("read %d bytes, want at most %d", len(got), mostShown)
		}
		if calls == 0 && (!strings.HasPrefix(got, "line 1\n") || !strings.HasSuffix(got, fmt.Sprintf("line %d\n", lines))) {
			t.Errorf("read %q...%q, want the start and the end", got[:20], got[len(got)-20:])
		}
		limit = 0
		for line := range strings.Lines(got) {
			if n, ok := strings.CutPrefix(strings.TrimSpace(line), "line "); ok {
				at, err := strconv.Atoi(n)
				if err != nil {
					t.Fatalf("read a cut line, %q", line)
				}
				seen[at] = true
			}
			if _, rest, ok := strings.Cut(line, "set offset to "); ok && strings.Contains(line, "not shown") {
				if _, err := fmt.Sscanf(rest, "%d and limit to at most %d", &offset, &limit); err != nil {
					t.Fatalf("%q: %v", line, err)
				}
			}
		}
	}
	if len(seen) != lines {
		t.Errorf("following each note read %d lines, want all %d", len(seen), lines)
	}
}

func TestALongLineIsCut(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	put(t, f.path("wide"), "start"+strings.Repeat("é", 100_000)+"end")
	got := f.ok(t, "fs_read", args{"path": "wide"})
	if len(got) > mostShown || !strings.HasPrefix(got, "start") || !strings.HasSuffix(got, "end") ||
		!strings.Contains(got, "lines 1 to 1") || !strings.Contains(got, "too long") || strings.Contains(got, "�") {
		t.Errorf("read %d bytes, %q...%q", len(got), got[:20], got[len(got)-20:])
	}
}

func TestBytesThatArentUTF8AreReplaced(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	put(t, f.path("latin"), "caf\xe9 one\n")
	put(t, f.path("odd\xff"), "")
	got := f.ok(t, "fs_read", args{"path": "latin"})
	if !strings.HasPrefix(got, "caf� one\n") || !strings.Contains(got, "aren't valid UTF-8") {
		t.Errorf("read %q", got)
	}
	for name, a := range map[string]args{"fs_list": {}, "fs_search": {"pattern": "one"}} {
		if got := f.ok(t, name, a); !utf8.ValidString(got) || !strings.Contains(got, "�") {
			t.Errorf("%s = %q, want the bytes replaced", name, got)
		}
	}
	link(t, "gone\xff", f.path("dangling"))
	if _, err := f.run(t, "fs_read", args{"path": "dangling"}); err == nil || !utf8.ValidString(err.Error()) {
		t.Errorf("reading a link to an odd name: %v", err)
	}
}

func TestAHugeFileIsntLoaded(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	put(t, f.path("huge"), strings.Repeat(strings.Repeat("x", 99)+"\n", 640_000))
	put(t, f.path("wide"), strings.Repeat("x", 64_000_000))
	for name, a := range map[string]args{
		"fs_read": {"path": "huge", "offset": 600_000}, "fs_search": {"path": "wide", "pattern": "y"},
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		f.ok(t, name, a)
		runtime.ReadMemStats(&after)
		if used := after.TotalAlloc - before.TotalAlloc; used > 8<<20 {
			t.Errorf("%s of a 64 MB file allocated %d bytes", name, used)
		}
	}
}
