//go:build darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd

package jsonl_test

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"
)

func open(t testing.TB, dir string) *jsonl.Store {
	t.Helper()
	s, err := jsonl.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func note(n int) store.Record {
	return store.Record{Kind: "note", Version: 1, Payload: fmt.Append(nil, n)}
}

func add(t *testing.T, s *jsonl.Store, stream string, at store.Position, records ...store.Record) {
	t.Helper()
	if _, err := s.Streams().Append(t.Context(), stream, at, records...); err != nil {
		t.Fatalf("Append(%q, %d): %v", stream, at, err)
	}
}

func read(t *testing.T, s *jsonl.Store, stream string) ([]string, error) {
	t.Helper()
	var payloads []string
	for r, err := range s.Streams().Read(t.Context(), stream, 0) {
		if err != nil {
			return payloads, err
		}
		payloads = append(payloads, string(r.Payload))
		if r.Position != store.Position(len(payloads)) {
			t.Errorf("record %d of %q has position %d", len(payloads), stream, r.Position)
		}
	}
	return payloads, nil
}

func holds(t *testing.T, s *jsonl.Store, stream string, want ...string) {
	t.Helper()
	got, err := read(t, s, stream)
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("%q holds %.200q, %v; want %.200q", stream, got, err, want)
	}
}

func list(t *testing.T, s *jsonl.Store) []string {
	t.Helper()
	var names []string
	for name, err := range s.Streams().List(t.Context(), "") {
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func load(t *testing.T, s *jsonl.Store, key string) string {
	t.Helper()
	body, err := s.Blobs().Open(t.Context(), key)
	if err != nil {
		t.Fatalf("Open(%q): %v", key, err)
	}
	defer func() { _ = body.Close() }()
	data, err := io.ReadAll(body)
	if err != nil {
		t.Fatalf("reading %q: %v", key, err)
	}
	return string(data)
}

func streamFile(dir, path string) string { return filepath.Join(dir, "streams", path+".jsonl") }

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func eventually(t *testing.T, what string, condition func() bool) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); !condition(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("still waiting after 30 seconds: %s", what)
		}
	}
}
