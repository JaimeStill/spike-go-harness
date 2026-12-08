//go:build darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd

package jsonl_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"
	"github.com/JaimeStill/spike-go-harness/storetest"
)

func TestStreams(t *testing.T) {
	storetest.RunStreams(t, func(t *testing.T) store.Streams { return open(t, t.TempDir()).Streams() })
}

func TestBlobs(t *testing.T) {
	storetest.RunBlobs(t, func(t *testing.T) store.Blobs { return open(t, t.TempDir()).Blobs() })
}

func TestLayout(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "made", "by", "open")
	s := open(t, dir)
	spaced := store.Record{Kind: "note", Version: 2, Payload: []byte("{\n\t\"a\": \"x\\ny\"\n}")}
	add(t, s, "sessions/1", 0, note(1), spaced)
	add(t, s, "sessions/1", 2, note(3))
	if err := s.Blobs().Put(t.Context(), "images/1.png", strings.NewReader("png")); err != nil {
		t.Fatal(err)
	}

	want := `{"records":[{"kind":"note","version":1,"payload":1},{"kind":"note","version":2,"payload":{"a":"x\ny"}}],"position":2}` + "\n" +
		`{"records":[{"kind":"note","version":1,"payload":3}],"position":3}` + "\n"
	if got := readFile(t, filepath.Join(dir, "streams", "sessions.d", "1.jsonl")); got != want {
		t.Errorf("the stream's file is\n%s\nwant\n%s", got, want)
	}
	if got := readFile(t, filepath.Join(dir, "blobs", "images.d", "1.png.blob")); got != "png" {
		t.Errorf("the blob's file is %q", got)
	}
	err := filepath.WalkDir(filepath.Dir(filepath.Dir(dir)), func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		mode := fs.FileMode(0o600)
		if entry.IsDir() {
			mode = fs.ModeDir | 0o700
		}
		if info.Mode() != mode {
			t.Errorf("%s has mode %v, want %v", path, info.Mode(), mode)
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}
}

func TestNamesKeptApart(t *testing.T) {
	names := []string{
		"a", "a/b", "a/b/c", "a.d", "a.d/b", "a.d.d", "a.jsonl", "a.jsonl/b", "a.jsonl.d/b", "a.d.jsonl/b",
		"a.d/b.jsonl", "a.blob", "a.blob/b", "a/b.blob", "streams/a", "blobs/a", "tmp/a", "d", "jsonl",
		strings.TrimSuffix(strings.Repeat("a/", store.MaxName/2), "/"),
	}
	slices.Sort(names)
	s := open(t, t.TempDir())
	for i, name := range names {
		add(t, s, name, 0, note(i))
		if err := s.Blobs().Put(t.Context(), name, strings.NewReader(name)); err != nil {
			t.Fatal(err)
		}
	}
	if got := list(t, s); !slices.Equal(got, names) {
		t.Errorf("List = %q, want %q", got, names)
	}
	for len(names) > 0 {
		for i, name := range names {
			if got := load(t, s, name); got != name {
				t.Errorf("blob %q holds %q", name, got)
			}
			if got, err := read(t, s, name); err != nil || len(got) != 1 {
				t.Errorf("with %d names left, stream %d, %q, holds %q, %v", len(names), i, name, got, err)
			}
		}
		if err := errors.Join(s.Streams().Delete(t.Context(), names[0]), s.Blobs().Delete(t.Context(), names[0])); err != nil {
			t.Fatal(err)
		}
		names = names[1:]
	}
}

func TestDeletePrunes(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	for _, name := range []string{"a/b/c", "a/d"} {
		add(t, s, name, 0, note(1))
		if err := s.Blobs().Put(t.Context(), name, strings.NewReader("x")); err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(s.Streams().Delete(t.Context(), "a/b/c"), s.Blobs().Delete(t.Context(), "a/b/c")); err != nil {
			t.Fatal(err)
		}
	}
	for top, want := range map[string]string{"streams": "streams/a.d/d.jsonl", "blobs": "blobs/a.d/d.blob"} {
		var got []string
		err := filepath.WalkDir(filepath.Join(dir, top), func(path string, _ fs.DirEntry, err error) error {
			got = append(got, strings.TrimPrefix(path, dir+"/"))
			return err
		})
		if want := []string{top, top + "/a.d", want}; err != nil || !slices.Equal(got, want) {
			t.Errorf("after a delete, %s holds %q, %v; want %q", top, got, err, want)
		}
	}
}

func TestSymlinkDoesNotEscape(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	s := open(t, dir)
	writeFile(t, filepath.Join(outside, "secret.jsonl"), `{"records":[{"kind":"note","version":1,"payload":1}],"position":1}`+"\n")
	writeFile(t, filepath.Join(outside, "secret.blob"), "secret")
	for _, top := range []string{"streams", "blobs"} {
		if err := os.MkdirAll(filepath.Join(dir, top), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(dir, top, "a.d")); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := read(t, s, "a/secret"); err == nil || len(got) != 0 {
		t.Errorf("a read through a link out of the directory = %q, %v; want an error", got, err)
	}
	if _, err := s.Streams().Append(t.Context(), "a/new", 0, note(1)); err == nil {
		t.Error("an append through a link out of the directory succeeded")
	}
	if body, err := s.Blobs().Open(t.Context(), "a/secret"); err == nil {
		_ = body.Close()
		t.Error("opening a blob through a link out of the directory succeeded")
	}
	if err := s.Blobs().Put(t.Context(), "a/new", strings.NewReader("x")); err == nil {
		t.Error("a put through a link out of the directory succeeded")
	}
	if err := errors.Join(s.Streams().Delete(t.Context(), "a/secret"), s.Blobs().Delete(t.Context(), "a/secret")); err == nil {
		t.Error("deletes through a link out of the directory succeeded")
	}
	left, err := os.ReadDir(outside)
	if err != nil || len(left) != 2 {
		t.Errorf("outside the directory are %v, %v; want the two files that were there", left, err)
	}
}

func TestTornTail(t *testing.T) {
	whole := `{"records":[{"kind":"note","version":1,"payload":1},{"kind":"note","version":1,"payload":2}],"position":2}` + "\n"
	next := `{"records":[{"kind":"note","version":1,"payload":3}],"position":3}`
	for name, torn := range map[string]string{
		"one byte":                 "{",
		"all but the newline":      next,
		"zeros":                    strings.Repeat("\x00", 5000),
		"longer than a scan":       `{"records":[{"kind":"note","version":1,"payload":"` + strings.Repeat("x", 100_000),
		"a whole line inside text": `{"records":[{"kind":"note","version":1,"payload":"\n,\"position\":9}\n`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			s := open(t, dir)
			writeFile(t, streamFile(dir, "a"), whole+torn)
			writeFile(t, streamFile(dir, "first"), torn)
			holds(t, s, "a", "1", "2")
			holds(t, s, "first")
			if got := list(t, s); !slices.Equal(got, []string{"a"}) {
				t.Errorf("List = %q, want only the stream with a whole line", got)
			}
			if _, err := s.Streams().Append(t.Context(), "a", 3, note(4)); !errors.Is(err, store.ErrConflict) {
				t.Errorf("Append after the torn line's position = %v, want ErrConflict", err)
			}
			add(t, s, "a", 2, note(3))
			add(t, s, "first", 0, note(1))
			holds(t, s, "a", "1", "2", "3")
			holds(t, s, "first", "1")
			if got := readFile(t, streamFile(dir, "a")); got != whole+next+"\n" {
				t.Errorf("after the next append, the file is %.300q, want the torn line gone", got)
			}
		})
	}
}

func TestCorrupt(t *testing.T) {
	line := func(records, position string) string {
		return `{"records":[` + records + `],"position":` + position + "}\n"
	}
	one := `{"kind":"note","version":1,"payload":1}`
	first := line(one, "1")
	for name, c := range map[string]struct {
		line          string
		appendRefuses bool
	}{
		"not JSON":          {line: "garbage\n", appendRefuses: true},
		"an empty line":     {line: "\n", appendRefuses: true},
		"a cut line":        {line: `{"records":[{"kind":"no` + "\n", appendRefuses: true},
		"a bad position":    {line: line(one, "x"), appendRefuses: true},
		"a position of 0":   {line: line(one, "0"), appendRefuses: true},
		"zeros inside":      {line: strings.Replace(line(one, "2"), "note", "\x00\x00\x00\x00", 1)},
		"a skipped record":  {line: line(one, "3")},
		"a repeated record": {line: line(one, "1")},
		"no records":        {line: line("", "1")},
		"no payload":        {line: line(`{"kind":"note","version":1}`, "2")},
		"no kind":           {line: line(`{"version":1,"payload":1}`, "2")},
		"an unknown member": {line: `{"extra":1,` + line(one, "2")[1:]},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			s := open(t, dir)
			for stream, rest := range map[string]string{"last": "", "middle": line(one, "3"), "torn": "{"} {
				data := first + c.line + rest
				writeFile(t, streamFile(dir, stream), data)
				got, err := read(t, s, stream)
				if !errors.Is(err, jsonl.ErrCorrupt) || !slices.Equal(got, []string{"1"}) {
					t.Errorf("%s: a read = %q, %v; want the first record, then ErrCorrupt", stream, got, err)
				}
				if !c.appendRefuses || stream == "middle" {
					continue
				}
				if _, err := s.Streams().Append(t.Context(), stream, 1, note(2)); !errors.Is(err, jsonl.ErrCorrupt) {
					t.Errorf("%s: Append = %v, want ErrCorrupt", stream, err)
				}
				if got := readFile(t, streamFile(dir, stream)); got != data {
					t.Errorf("%s: a refused append changed the file to %q", stream, got)
				}
			}
			if got := list(t, s); len(got) != 3 {
				t.Errorf("List = %q, want the corrupt streams too", got)
			}
		})
	}
}

func TestLongStreamStaysOnDisk(t *testing.T) {
	const size = 8 << 20
	s := open(t, t.TempDir())
	large := store.Record{Kind: "note", Version: 1, Payload: []byte(`"` + strings.Repeat("x", size) + `"`)}
	add(t, s, "a", 0, note(1))
	add(t, s, "a", 1, large)
	for what, use := range map[string]func(){
		"an append": func() { add(t, s, "a", 2, note(3)) },
		"a read left at the first record": func() {
			for _, err := range s.Streams().Read(t.Context(), "a", 0) {
				if err != nil {
					t.Error(err)
				}
				break
			}
		},
		"a read with nothing new": func() {
			for r, err := range s.Streams().Read(t.Context(), "a", 9) {
				t.Errorf("a read past the end yielded position %d, %v", r.Position, err)
			}
		},
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		use()
		runtime.ReadMemStats(&after)
		if used := after.TotalAlloc - before.TotalAlloc; used > size/8 {
			t.Errorf("%s allocated %d bytes beside a line of %d it doesn't need", what, used, size)
		}
	}
}

func TestLockedByAnother(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	add(t, s, "a", 0, note(1))
	release := lockFile(t, streamFile(dir, "a"))
	for what, call := range map[string]func(ctx context.Context) error{
		"Append": func(ctx context.Context) error {
			_, err := s.Streams().Append(ctx, "a", 1, note(2))
			return err
		},
		"Read": func(ctx context.Context) error {
			for _, err := range s.Streams().Read(ctx, "a", 0) {
				return err
			}
			return nil
		},
		"List": func(ctx context.Context) error {
			for _, err := range s.Streams().List(ctx, "") {
				return err
			}
			return nil
		},
		"Delete": func(ctx context.Context) error { return s.Streams().Delete(ctx, "a") },
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		if err := call(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s of a stream another holds = %v, want its context's error", what, err)
		}
		cancel()
	}
	release()
	add(t, s, "a", 1, note(2))
	holds(t, s, "a", "1", "2")
}

func lockFile(t *testing.T, path string) (release func()) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_UN); err != nil {
			t.Error(err)
		}
	}
}

func TestPutTwice(t *testing.T) {
	s := open(t, t.TempDir())
	if err := s.Blobs().Put(t.Context(), "a", strings.NewReader("one")); err != nil {
		t.Fatal(err)
	}
	if err := s.Blobs().Put(t.Context(), "a", strings.NewReader("two")); err == nil {
		t.Error("a second Put under one key succeeded, want an error")
	}
	if got := load(t, s, "a"); got != "one" {
		t.Errorf("after a second Put the blob is %q, want the first", got)
	}
}

func TestClose(t *testing.T) {
	s := open(t, t.TempDir())
	add(t, s, "a", 0, note(1))
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	_, appended := s.Streams().Append(t.Context(), "a", 1, note(2))
	_, got := read(t, s, "a")
	for what, err := range map[string]error{
		"Append": appended,
		"Read":   got,
		"Delete": s.Streams().Delete(t.Context(), "a"),
		"Put":    s.Blobs().Put(t.Context(), "a", strings.NewReader("x")),
	} {
		if !errors.Is(err, os.ErrClosed) {
			t.Errorf("%s after Close = %v, want os.ErrClosed", what, err)
		}
	}
}

func TestOpenFails(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	writeFile(t, file, "")
	for _, dir := range []string{"", file, filepath.Join(file, "under")} {
		if s, err := jsonl.Open(dir); err == nil {
			_ = s.Close()
			t.Errorf("Open(%q) succeeded, want an error", dir)
		}
	}
}
