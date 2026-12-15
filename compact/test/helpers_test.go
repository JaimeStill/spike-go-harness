package compact_test

import (
	"testing"

	"github.com/JaimeStill/spike-go-harness/internal/jsonltest"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/memory"
)

func onEachBackend(t *testing.T, test func(t *testing.T, sessions session.Sessions)) {
	t.Run("memory", func(t *testing.T) {
		test(t, session.Sessions{Streams: &memory.Streams{}, Blobs: &memory.Blobs{}})
	})
	t.Run("jsonl", func(t *testing.T) {
		test(t, session.Sessions{Streams: jsonltest.Open(t, t.TempDir()).Streams(), ScratchDir: t.TempDir()})
	})
}

func create(t *testing.T, sessions session.Sessions) *session.Session {
	t.Helper()
	s, err := sessions.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func add(t *testing.T, s *session.Session, data ...session.Data) []session.Entry {
	t.Helper()
	entries, err := s.Append(t.Context(), data...)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func jsonlStreams(t *testing.T) store.Streams {
	t.Helper()
	return jsonltest.Open(t, t.TempDir()).Streams()
}
