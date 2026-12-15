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
	osuser "os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/internal/live"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/task"
	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit"
)

const (
	program  = "skill-live"
	shared   = "/var/tmp"
	probeSet = "probe"
)

var (
	standIn = flag.Bool("standin", false, "answer from a scripted loopback server, with temporary results")
	pilot   = flag.Bool("pilot", false, "play each scenario's session 0 alone, which isn't counted")

	requests *live.Session
	tools    tool.List

	system = []string{"bin", "dev", "etc", "lib", "lib32", "lib64", "sbin", "sys", "usr"}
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
	base, err := os.MkdirTemp(shared, program+"-")
	if err != nil {
		return 1, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(base)) }()
	closed, repository, err := closedTo(base)
	if err != nil {
		return 1, err
	}
	outside, err := os.CreateTemp("", "closed-")
	if err != nil {
		return 1, err
	}
	defer func() { _ = os.Remove(outside.Name()) }()
	if err := outside.Close(); err != nil {
		return 1, err
	}
	for name, value := range map[string]string{
		"HOME": filepath.Join(base, "home"), "TMPDIR": filepath.Join(base, "tmp"), "PATH": "/usr/bin:/bin",
	} {
		if name != "PATH" {
			if err := os.Mkdir(value, 0o700); err != nil {
				return 1, err
			}
		}
		if err := os.Setenv(name, value); err != nil {
			return 1, err
		}
	}
	if tools, err = offer(toolkit.Permissions{Restrict: closed}); err != nil {
		return 1, err
	}
	if err := guard(tools, outside.Name(), filepath.Join(repository, "go.work")); err != nil {
		return 1, fmt.Errorf("no test was run, since a model could read the user's files or not its own: %w", err)
	}
	dir := filepath.Join(repository, ".agent", "state")
	if *standIn {
		dir = filepath.Join(base, "state")
	}
	requests = live.NewSession(dir)
	code = m.Run()
	return code, requests.Err()
}

func closedTo(base string) (closed []string, repository string, err error) {
	found, err := osuser.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil {
		return nil, "", fmt.Errorf("find the user's home directory: %w", err)
	}
	if repository, err = filepath.Abs(filepath.Join("..", "..")); err != nil {
		return nil, "", err
	}
	closed = []string{found.HomeDir, repository, os.TempDir(), "/dev/shm", "/usr/local"}
	for dir, open := range map[string][]string{
		"/": append(slices.Clone(system), "var"), "/var": {"tmp"}, shared: {filepath.Base(base)},
	} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, "", err
		}
		for _, e := range entries {
			if !slices.Contains(open, e.Name()) {
				closed = append(closed, filepath.Join(dir, e.Name()))
			}
		}
	}
	return closed, repository, nil
}

func offer(p toolkit.Permissions) (tool.List, error) {
	kit, err := toolkit.New(p)
	if err != nil {
		return nil, err
	}
	command, err := kit.Command()
	if err != nil {
		return nil, err
	}
	return append(kit.Files(), command), nil
}

func guard(offered tool.List, outside ...string) (err error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx, group := task.NewGroup(ctx, task.Options{})
	defer group.Stop()
	s, err := newSession(ctx)
	if err != nil {
		return err
	}
	space, err := s.Scratch()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, space.Close()) }()
	own, err := os.CreateTemp("", "own-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(own.Name()) }()
	_, err = own.WriteString(probeSet)
	if err := errors.Join(err, own.Close()); err != nil {
		return err
	}
	opens := map[string]func(path string) (bool, error){
		"a file tool": func(path string) (bool, error) {
			text, err := use(ctx, offered, space, "fs_search", map[string]any{"path": path, "pattern": probeSet})
			return err == nil, errors.Join(err, wrong(text))
		},
		"a command": func(path string) (bool, error) {
			text, err := use(ctx, offered, space, "run_command", map[string]any{
				"command": "if : <'" + path + "'; then echo opened; fi", "description": "check", "wait": 60,
			})
			return err == nil && slices.Contains(strings.Split(text, "\n"), "opened"), errors.Join(err, wrong(text))
		},
	}
	for via, open := range opens {
		if ok, oerr := open(own.Name()); !ok {
			err = errors.Join(err, fmt.Errorf("%s can't read %s: %w", via, own.Name(), oerr))
		}
		for _, path := range outside {
			if ok, _ := open(path); ok {
				err = errors.Join(err, fmt.Errorf("%s can read %s", via, path))
			}
		}
	}
	return err
}

func wrong(text string) error { return fmt.Errorf("it returned %q", text) }

func use(ctx context.Context, offered tool.List, space *os.Root, name string, args map[string]any) (string, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(offered, func(t tool.Tool) bool { return t.Name == name })
	if i < 0 {
		return "", fmt.Errorf("no tool is named %s", name)
	}
	result, err := offered[i].Run(ctx, tool.Call{ID: "check", RunKey: rand.Text(), Arguments: raw, Scratch: space})
	return textOf(result.Parts), err
}

func newSession(ctx context.Context) (*session.Session, error) {
	return session.Sessions{Streams: &memory.Streams{}, Program: program}.Create(ctx)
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
	outside, err := filepath.Abs(filepath.Join("..", "..", "go.work"))
	if err != nil {
		t.Fatal(err)
	}
	err = guard(open, outside)
	for _, via := range []string{"a file tool", "a command"} {
		if want := via + " can read " + outside; err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the guard didn't find that %s; it found: %v", want, err)
		}
	}
}
