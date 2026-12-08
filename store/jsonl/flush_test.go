//go:build darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd

package jsonl_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"
)

var errFlush = errors.New("the disk failed")

func openStore(t *testing.T) (*jsonl.Store, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := jsonl.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, dir
}

func note(payload string) store.Record {
	return store.Record{Kind: "note", Version: 1, Payload: []byte(payload)}
}

func positions(t *testing.T, streams store.Streams, stream string) []store.Position {
	t.Helper()
	var all []store.Position
	for r, err := range streams.Read(t.Context(), stream, 0) {
		if err != nil {
			t.Fatalf("Read(%q): %v", stream, err)
		}
		all = append(all, r.Position)
	}
	return all
}

func missing(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return err != nil
}

func TestAppendFlushes(t *testing.T) {
	s, dir := openStore(t)
	file := filepath.Join(dir, "streams", "a.d", "b.jsonl")
	type flushed struct {
		path  string
		lines int
	}
	var got []flushed
	jsonl.SetFlush(s, func(f *os.File) error {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Error(err)
		}
		got = append(got, flushed{filepath.Clean(f.Name()), strings.Count(string(data), "\n")})
		return f.Sync()
	})
	if _, err := s.Streams().Append(t.Context(), "a/b", 0, note(`1`), note(`2`)); err != nil {
		t.Fatal(err)
	}
	want := []flushed{{filepath.Join(dir, "streams", "a.d"), 0}, {filepath.Join(dir, "streams"), 0}, {dir, 0}, {file, 1}}
	if !slices.Equal(got, want) {
		t.Errorf("a stream's first append flushed %v, want its directories before its line, %v", got, want)
	}
	got = nil
	if _, err := s.Streams().Append(t.Context(), "a/b", 2, note(`3`)); err != nil {
		t.Fatal(err)
	}
	if want := []flushed{{file, 2}}; !slices.Equal(got, want) {
		t.Errorf("a stream's second append flushed %v, want %v", got, want)
	}
}

func TestReadWaitsForFlush(t *testing.T) {
	s, _ := openStore(t)
	if _, err := s.Streams().Append(t.Context(), "a", 0, note(`1`)); err != nil {
		t.Fatal(err)
	}
	jsonl.SetFlush(s, func(f *os.File) error {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		yielded, failed := 0, error(nil)
		for _, err := range s.Streams().Read(ctx, "a", 0) {
			if failed = err; err == nil {
				yielded++
			}
		}
		if yielded != 0 || !errors.Is(failed, context.DeadlineExceeded) {
			t.Errorf("a read during a flush yielded %d records and %v, want it to wait until its context ends", yielded, failed)
		}
		return f.Sync()
	})
	if _, err := s.Streams().Append(t.Context(), "a", 1, note(`2`)); err != nil {
		t.Fatal(err)
	}
	if got := positions(t, s.Streams(), "a"); len(got) != 2 {
		t.Errorf("after the flush, a read has positions %v, want 1 and 2", got)
	}
}

func TestAppendFlushFails(t *testing.T) {
	for _, failing := range []string{"streams", "a.jsonl"} {
		for _, before := range []int{0, 2} {
			if failing == "streams" && before > 0 {
				continue
			}
			s, _ := openStore(t)
			for n := range before {
				if _, err := s.Streams().Append(t.Context(), "a", store.Position(n), note(`"kept"`)); err != nil {
					t.Fatal(err)
				}
			}
			jsonl.SetFlush(s, func(f *os.File) error {
				if filepath.Base(f.Name()) == failing {
					return errFlush
				}
				return f.Sync()
			})
			at := store.Position(before)
			if _, err := s.Streams().Append(t.Context(), "a", at, note(`"lost"`)); !errors.Is(err, errFlush) {
				t.Fatalf("Append at %d with the flush of %s failing = %v, want its error", at, failing, err)
			}
			if got := positions(t, s.Streams(), "a"); len(got) != before {
				t.Errorf("after a failed flush of %s, a read has positions %v, want %d of them", failing, got, before)
			}
			jsonl.SetFlush(s, (*os.File).Sync)
			if _, err := s.Streams().Append(t.Context(), "a", at, note(`"next"`)); err != nil {
				t.Errorf("Append after a failed flush of %s: %v", failing, err)
			}
			if got := positions(t, s.Streams(), "a"); len(got) != before+1 {
				t.Errorf("after the next append, a read has positions %v, want %d of them", got, before+1)
			}
		}
	}
}

func TestPutFlushes(t *testing.T) {
	s, dir := openStore(t)
	file := filepath.Join(dir, "blobs", "a.d", "b.blob")
	var got []string
	jsonl.SetFlush(s, func(f *os.File) error {
		path := filepath.Clean(f.Name())
		if filepath.Dir(path) == filepath.Join(dir, "tmp") {
			data, err := os.ReadFile(path)
			if err != nil || string(data) != "body" || !missing(t, file) {
				t.Errorf("at its flush the temporary file has %q, %v; want the whole body, and nothing under the key", data, err)
			}
			path = "temporary"
		} else if missing(t, file) {
			t.Errorf("%s was flushed before the blob was renamed into place", path)
		}
		got = append(got, path)
		return f.Sync()
	})
	if err := s.Blobs().Put(t.Context(), "a/b", strings.NewReader("body")); err != nil {
		t.Fatal(err)
	}
	want := []string{"temporary", filepath.Join(dir, "blobs", "a.d"), filepath.Join(dir, "blobs"), dir}
	if !slices.Equal(got, want) {
		t.Errorf("Put flushed %q, want %q", got, want)
	}
}

func TestPutFlushFails(t *testing.T) {
	s, dir := openStore(t)
	jsonl.SetFlush(s, func(*os.File) error { return errFlush })
	if err := s.Blobs().Put(t.Context(), "a", strings.NewReader("body")); !errors.Is(err, errFlush) {
		t.Fatalf("Put with its flush failing = %v, want its error", err)
	}
	if _, err := s.Blobs().Open(t.Context(), "a"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Open after a failed flush = %v, want ErrNotFound", err)
	}
	left, err := os.ReadDir(filepath.Join(dir, "tmp"))
	if err != nil || len(left) != 0 {
		t.Errorf("a failed Put left %v, %v; want no temporary file", left, err)
	}
	jsonl.SetFlush(s, (*os.File).Sync)
	if err := s.Blobs().Put(t.Context(), "a", strings.NewReader("body")); err != nil {
		t.Fatal(err)
	}
	body, err := s.Blobs().Open(t.Context(), "a")
	if err != nil {
		t.Fatal(err)
	}
	if data, err := io.ReadAll(body); err != nil || string(data) != "body" {
		t.Errorf("the blob has %q, %v", data, err)
	}
	if err := body.Close(); err != nil {
		t.Error(err)
	}
}

func TestDeleteFlushes(t *testing.T) {
	s, dir := openStore(t)
	if _, err := s.Streams().Append(t.Context(), "a/b", 0, note(`1`)); err != nil {
		t.Fatal(err)
	}
	if err := s.Blobs().Put(t.Context(), "a/b", strings.NewReader("body")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		parent, file string
		remove       func(context.Context, string) error
	}{
		{filepath.Join(dir, "streams", "a.d"), "b.jsonl", s.Streams().Delete},
		{filepath.Join(dir, "blobs", "a.d"), "b.blob", s.Blobs().Delete},
	} {
		jsonl.SetFlush(s, func(*os.File) error { return errFlush })
		for range 2 {
			if err := c.remove(t.Context(), "a/b"); !errors.Is(err, errFlush) {
				t.Errorf("deleting %s with the flush failing = %v, want its error", c.file, err)
			}
		}
		var got []string
		jsonl.SetFlush(s, func(f *os.File) error {
			if !missing(t, filepath.Join(c.parent, c.file)) {
				t.Errorf("%s was flushed before %s was removed", f.Name(), c.file)
			}
			got = append(got, filepath.Clean(f.Name()))
			return f.Sync()
		})
		if err := c.remove(t.Context(), "a/b"); err != nil {
			t.Error(err)
		}
		if want := []string{c.parent}; !slices.Equal(got, want) {
			t.Errorf("deleting %s again after a failed flush flushed %q, want %q", c.file, got, want)
		}
	}
}
