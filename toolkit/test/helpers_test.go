package toolkit_test

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit"
	"github.com/JaimeStill/spike-go-harness/toolkit/internal/toolkittest"
)

const secret = "the-secret-text"

type args map[string]any

var (
	homeDir = toolkittest.Home
	put     = toolkittest.Put
	holds   = toolkittest.Holds
	gone    = toolkittest.Gone
	only    = toolkittest.Only
)

type fixture struct {
	home     string
	sessions session.Sessions
	session  *session.Session
	space    *os.Root
	tools    tool.List
}

func dir(t *testing.T) string {
	t.Helper()
	path, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func setUp(t *testing.T, p toolkit.Permissions) *fixture {
	t.Helper()
	return setUpIn(t, toolkittest.OwnHome(t), session.Sessions{Streams: &memory.Streams{}, Program: "lab"}, p)
}

func setUpIn(t *testing.T, home string, sessions session.Sessions, p toolkit.Permissions) *fixture {
	t.Helper()
	kit, err := toolkit.New(p)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{home: home, sessions: sessions, tools: append(append(kit.Files(), kit.View()), kit.Artifacts(artifact.Types{})...)}
	f.session, f.space = f.another(t)
	return f
}

func (f *fixture) another(t *testing.T) (*session.Session, *os.Root) {
	t.Helper()
	s, err := f.sessions.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	space, err := s.Scratch()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = space.Close() })
	return s, space
}

func (f *fixture) path(names ...string) string {
	return filepath.Join(append([]string{f.space.Name()}, names...)...)
}

func (f *fixture) call(ctx context.Context, t *testing.T, name string, a args) (tool.Result, error) {
	t.Helper()
	for _, declared := range f.tools {
		if declared.Name != name {
			continue
		}
		raw, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		return declared.Run(ctx, tool.Call{ID: "c1", Arguments: raw, RunKey: rand.Text(), Scratch: f.space})
	}
	t.Fatalf("no tool %s", name)
	return tool.Result{}, nil
}

func (f *fixture) runIn(ctx context.Context, t *testing.T, name string, a args) (string, error) {
	t.Helper()
	res, err := f.call(ctx, t, name, a)
	var text strings.Builder
	for _, part := range res.Parts {
		text.WriteString(part.(protocol.InputText).Text)
	}
	return text.String(), err
}

func (f *fixture) run(t *testing.T, name string, a args) (string, error) {
	t.Helper()
	return f.runIn(t.Context(), t, name, a)
}

func (f *fixture) ok(t *testing.T, name string, a args) string {
	t.Helper()
	text, err := f.run(t, name, a)
	if err != nil {
		t.Fatalf("%s %v: %v", name, a, err)
	}
	return text
}

func (f *fixture) refused(t *testing.T, name string, a args, reasons ...string) {
	t.Helper()
	text, err := f.run(t, name, a)
	if err == nil {
		t.Fatalf("%s %v returned %q, want an error", name, a, text)
	}
	for _, reason := range reasons {
		if !strings.Contains(err.Error(), reason) {
			t.Errorf("%s %v: error %q doesn't say %q", name, a, err, reason)
		}
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("%s %v: error %q holds the secret", name, a, err)
	}
}

func link(t *testing.T, target, path string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	return path
}
