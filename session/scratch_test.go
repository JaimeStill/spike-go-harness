//go:build unix

package session_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
)

type accepting struct{ store.Streams }

func (accepting) Append(_ context.Context, _ string, at store.Position, records ...store.Record) (store.Position, error) {
	return at + store.Position(len(records)), nil
}

func TestADefaultScratchRootOfAnotherUser(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	s, err := session.Sessions{Streams: accepting{}}.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	root, err := s.Scratch()
	if err != nil {
		t.Fatal(err)
	}
	if err := root.Close(); err != nil {
		t.Error(err)
	}
	session.SetCurrentUser(func() int { return os.Geteuid() + 1 })
	t.Cleanup(func() { session.SetCurrentUser(os.Geteuid) })
	if root, err := s.Scratch(); err == nil || root != nil || !strings.Contains(err.Error(), "doesn't belong to the current user") {
		t.Errorf("Scratch = %v, %v; want it refused", root, err)
	}
}
