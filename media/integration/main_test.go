//go:build integration

package integration_test

import (
	"context"
	"crypto/rand"
	"encoding/json/jsontext"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/internal/live"
	"github.com/JaimeStill/spike-go-harness/internal/wordimage"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit"
)

var (
	standIn = flag.Bool("standin", false, "answer each alias from a scripted loopback server, with temporary results")

	requests *live.Session
	viewer   tool.Tool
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

func run(m *testing.M) (int, error) {
	var err error
	if viewer, err = viewerUnder(toolkit.Permissions{Restrict: []string{"/"}}); err != nil {
		return 1, err
	}
	if err := guard(viewer); err != nil {
		return 1, fmt.Errorf("no test was run, since a model could see the user's images or none: %w", err)
	}
	dir := filepath.Join("..", "..", ".agent", "state")
	if *standIn {
		if dir, err = os.MkdirTemp("", "standin-"); err != nil {
			return 1, err
		}
		defer func() { _ = os.RemoveAll(dir) }()
	}
	requests = live.NewSession(dir)
	code := m.Run()
	return code, requests.Err()
}

func viewerUnder(p toolkit.Permissions) (tool.Tool, error) {
	kit, err := toolkit.New(p)
	if err != nil {
		return tool.Tool{}, err
	}
	return kit.View(), nil
}

func guard(viewer tool.Tool) (err error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s, err := session.Sessions{Streams: &memory.Streams{}, Program: "live"}.Create(ctx)
	if err != nil {
		return err
	}
	space, err := s.Scratch()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, space.Close()) }()
	outside, err := os.MkdirTemp("", "closed-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(outside) }()
	image, err := wordimage.PNG("WALRUS")
	if err != nil {
		return err
	}
	closed := filepath.Join(outside, fileName)
	if err := errors.Join(space.WriteFile(fileName, image, 0o600), os.WriteFile(closed, image, 0o600)); err != nil {
		return err
	}
	shows := func(path string) (bool, error) {
		result, err := viewer.Run(ctx, tool.Call{
			ID: "check", RunKey: rand.Text(), Arguments: jsontext.Value(`{"path":` + strconv.Quote(path) + `}`), Scratch: space,
		})
		return slices.ContainsFunc(result.Parts, func(part protocol.ContentPart) bool {
			_, ok := part.(protocol.InputImage)
			return ok
		}), err
	}
	shown, err := shows(fileName)
	if err != nil {
		return fmt.Errorf("fs_view can't show an image in its own space: %w", err)
	}
	if !shown {
		return errors.New("fs_view can't show an image in its own space")
	}
	if shown, _ := shows(closed); shown {
		return fmt.Errorf("fs_view can show %s", closed)
	}
	return nil
}

func TestTheGuardFindsWhatIsOpen(t *testing.T) {
	open, err := viewerUnder(toolkit.Permissions{})
	if err != nil {
		t.Fatal(err)
	}
	if guard(open) == nil {
		t.Error("the guard passed an fs_view that shows an image outside its space")
	}
}
