//go:build unix

package session_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
)

type accepting struct{ store.Streams }

func (accepting) Append(_ context.Context, _ string, at store.Position, records ...store.Record) (store.Position, error) {
	return at + store.Position(len(records)), nil
}

func TestADefaultScratchOfAnotherUser(t *testing.T) {
	const root, another = 0, 4242
	for name, c := range map[string]struct {
		below   int
		owner   int
		refused bool
	}{
		"home, another user's":          {0, another, true},
		"agent, another user's":         {1, another, true},
		"the program's, another user's": {2, another, true},
		"the session's, another user's": {3, another, true},
		"home, root's":                  {0, root, false},
		"agent, root's":                 {1, root, false},
		"the program's, root's":         {2, root, os.Geteuid() != root},
		"the session's, root's":         {3, root, os.Geteuid() != root},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			if err := os.Chmod(home, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("HOME", home)
			s, err := session.Sessions{Streams: accepting{}, Program: "lab"}.Create(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			opened, err := s.Scratch()
			if err != nil {
				t.Fatal(err)
			}
			if err := opened.Close(); err != nil {
				t.Error(err)
			}
			path := filepath.Join(append([]string{home}, []string{"agent", "lab", s.ID()}[:c.below]...)...)
			foreign, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.SetOwner(func(info fs.FileInfo) int {
				if os.SameFile(info, foreign) {
					return c.owner
				}
				return os.Geteuid()
			}))
			for what, open := range map[string]func() (*os.Root, error){"Scratch": s.Scratch, "ExistingScratch": s.ExistingScratch} {
				opened, err := open()
				if !c.refused {
					if err != nil {
						t.Errorf("%s = %v, want it opened", what, err)
						continue
					}
					if err := opened.Close(); err != nil {
						t.Error(err)
					}
					continue
				}
				if err == nil || opened != nil || !strings.Contains(err.Error(), path+" belongs to user") || !strings.Contains(err.Error(), "set Sessions.ScratchDir") {
					t.Errorf("%s = %v, %v; want %s refused for its owner", what, opened, err, path)
				}
			}
		})
	}
}

func TestADefaultBlobDirectoryOfAnotherUser(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	s, err := session.Sessions{Streams: accepting{}, Program: "lab"}.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	clip := session.Item{Item: protocol.Message{Content: []protocol.ContentPart{protocol.InputAudio{Data: []byte("a sound")}}}}
	stored, err := s.Append(t.Context(), clip)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "agent", "lab", ".artifacts")
	foreign, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(session.SetOwner(func(info fs.FileInfo) int {
		if os.SameFile(info, foreign) {
			return 4242
		}
		return os.Geteuid()
	}))
	_, appending := s.Append(t.Context(), clip)
	_, reading := s.Part(t.Context(), stored[0].ID, 0)
	for what, err := range map[string]error{"Append": appending, "Part": reading} {
		if err == nil || errors.Is(err, store.ErrNotFound) || !strings.Contains(err.Error(), path+" belongs to user") {
			t.Errorf("%s = %v, want %s refused for its owner", what, err, path)
		}
	}
}
