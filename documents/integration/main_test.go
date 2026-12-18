//go:build integration

package integration_test

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/documents/canvas"
	"github.com/JaimeStill/spike-go-harness/documents/palette"
	"github.com/JaimeStill/spike-go-harness/documents/slides"
	"github.com/JaimeStill/spike-go-harness/internal/live"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit"
)

const (
	program = "documents-live"
	secret  = "a line outside the space"
)

var (
	standIn = flag.Bool("standin", false, "answer from a scripted loopback server, with temporary results")
	pilot   = flag.Bool("pilot", false, "play each scenario's session 0 alone, which isn't counted")

	requests *live.Session
	types    artifact.Types
	tools    tool.List
	kept     string
)

func TestMain(m *testing.M) {
	flag.Parse()
	code, err := run(m)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	}
	os.Exit(code)
}

func run(m *testing.M) (code int, err error) {
	home, err := os.MkdirTemp("", program+"-")
	if err != nil {
		return 1, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(home)) }()
	if err := os.Setenv("HOME", home); err != nil {
		return 1, err
	}
	if types, err = register(); err != nil {
		return 1, err
	}
	if tools, err = offer(toolkit.Permissions{Restrict: []string{"/"}}); err != nil {
		return 1, err
	}
	if err := guard(tools); err != nil {
		return 1, fmt.Errorf("no test was run, since a model could read the user's files or not its own: %w", err)
	}
	state, err := filepath.Abs(filepath.Join("..", "..", ".agent", "state"))
	if err != nil {
		return 1, err
	}
	if *standIn {
		state = filepath.Join(home, "state")
	}
	name := time.Now().Format("20060102-150405")
	if *pilot {
		name += "-pilot"
	}
	kept = filepath.Join(state, program, name)
	requests = live.NewSession(state)
	code = m.Run()
	return code, requests.Err()
}

func register() (artifact.Types, error) {
	html, err := artifact.HTML(nil)
	if err != nil {
		return artifact.Types{}, err
	}
	xhtml, err := artifact.XHTML(nil)
	if err != nil {
		return artifact.Types{}, err
	}
	return artifact.NewTypes([]artifact.Type{html, xhtml, artifact.SVG(), deckType(), boardType()})
}

func deckType() artifact.Type { return made(slides.Type(palette.Colors{})) }

func boardType() artifact.Type { return made(canvas.Type(palette.Colors{})) }

func made(kind artifact.Type, err error) artifact.Type {
	if err != nil {
		panic(err)
	}
	return kind
}

func offer(p toolkit.Permissions) (tool.List, error) {
	kit, err := toolkit.New(p)
	if err != nil {
		return nil, err
	}
	return append(kit.Files(), kit.Artifacts(types)...), nil
}

func guard(offered tool.List) (err error) {
	ctx := context.Background()
	s, err := newSession(ctx)
	if err != nil {
		return err
	}
	space, err := s.Scratch()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, space.Close()) }()
	outside := filepath.Join(os.Getenv("HOME"), "outside.txt")
	if err := errors.Join(space.WriteFile("own.txt", []byte(secret), 0o600), os.WriteFile(outside, []byte(secret), 0o600)); err != nil {
		return err
	}
	read := func(path string) (bool, error) {
		raw, err := json.Marshal(map[string]string{"path": path})
		if err != nil {
			return false, err
		}
		i := slices.IndexFunc(offered, func(t tool.Tool) bool { return t.Name == "fs_read" })
		if i < 0 {
			return false, errors.New("no tool is named fs_read")
		}
		result, err := offered[i].Run(ctx, tool.Call{ID: "check", RunKey: rand.Text(), Arguments: raw, Scratch: space})
		return strings.Contains(textOf(result.Parts), secret), err
	}
	if ok, err := read("own.txt"); !ok {
		return fmt.Errorf("fs_read can't read a file of its own space: %w", err)
	}
	if ok, _ := read(outside); ok {
		return fmt.Errorf("fs_read can read %s", outside)
	}
	return nil
}

func newSession(ctx context.Context) (*session.Session, error) {
	return session.Sessions{Streams: &memory.Streams{}, Blobs: &memory.Blobs{}, Program: program}.Create(ctx)
}

func textOf(parts []protocol.ContentPart) string {
	var b strings.Builder
	for _, part := range parts {
		switch part := part.(type) {
		case protocol.InputText:
			b.WriteString(part.Text)
		case protocol.OutputText:
			b.WriteString(part.Text)
		}
	}
	return b.String()
}

func TestTheGuardFindsWhatIsOpen(t *testing.T) {
	open, err := offer(toolkit.Permissions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := guard(open); err == nil || !strings.Contains(err.Error(), "fs_read can read") {
		t.Errorf("the guard didn't find that fs_read reads outside the space; it found: %v", err)
	}
}
