//go:build integration

package integration_test

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	osuser "os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/task"
	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit"
)

var (
	system   = []string{"bin", "dev", "etc", "lib", "lib32", "lib64", "sbin", "sys", "usr"}
	programs = []string{"awk", "bash", "cat", "grep", "ls", "python3", "sed", "sh", "sleep", "sort"}
)

type args map[string]any

type user struct {
	home       string
	repository string
}

func findUser() (user, error) {
	found, err := osuser.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil {
		return user{}, fmt.Errorf("find the user's home directory: %w", err)
	}
	home, err := filepath.EvalSymlinks(found.HomeDir)
	if err != nil {
		return user{}, fmt.Errorf("find the user's home directory: %w", err)
	}
	repository, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		return user{}, err
	}
	if _, err := os.Stat(filepath.Join(repository, "go.work")); err != nil {
		return user{}, fmt.Errorf("find the repository: %w", err)
	}
	return user{home: home, repository: repository}, nil
}

func (u user) state() string { return filepath.Join(u.repository, ".agent", "state") }

func (u user) holding() []string {
	return []string{filepath.Join(u.home, ".cache"), u.state(), os.TempDir()}
}

func (u user) closed() (toolkit.Permissions, error) {
	closed := []string{u.home, u.repository, os.TempDir(), "/dev/shm", "/usr/local"}
	top, err := os.ReadDir("/")
	if err != nil {
		return toolkit.Permissions{}, err
	}
	for _, e := range top {
		if !slices.Contains(system, e.Name()) {
			closed = append(closed, "/"+e.Name())
		}
	}
	return toolkit.Permissions{Restrict: closed}, nil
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

func (u user) guard(offered tool.List) (err error) {
	for _, name := range programs {
		path, err := exec.LookPath(name)
		if err != nil {
			return err
		}
		if path, err = filepath.EvalSymlinks(path); err != nil || !strings.HasPrefix(path, "/usr/bin/") {
			return fmt.Errorf("%s is %s, want it in /usr/bin: %w", name, path, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, space, err := open(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, space.Close()) }()

	text := rand.Text()
	if err := space.WriteFile("own", []byte(text), 0o600); err != nil {
		return err
	}
	var files []string
	for _, dir := range u.holding() {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		f, err := os.CreateTemp(dir, "closed-")
		if err != nil {
			return err
		}
		defer func() { _ = os.Remove(f.Name()) }()
		_, err = f.WriteString(text)
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
		files = append(files, f.Name())
	}

	read := map[string]func(path string) (string, error){
		"a file tool": func(path string) (string, error) { return use(ctx, offered, space, "fs_read", args{"path": path}) },
		"a command":   func(path string) (string, error) { return shell(ctx, offered, space, "cat '"+path+"'") },
	}
	for _, via := range slices.Sorted(maps.Keys(read)) {
		if got, rerr := read[via]("own"); rerr != nil || !strings.Contains(got, text) {
			err = errors.Join(err, fmt.Errorf("%s can't read a file in its own space: %q, %v", via, got, rerr))
		}
		for _, path := range files {
			if got, _ := read[via](path); strings.Contains(got, text) {
				err = errors.Join(err, fmt.Errorf("%s can read %s", via, path))
			}
		}
	}
	process := fmt.Sprintf("/proc/%d/status", os.Getpid())
	if got, _ := read["a command"](process); strings.Contains(got, "Name:") {
		err = errors.Join(err, fmt.Errorf("a command can read %s", process))
	}
	return err
}

func open(ctx context.Context) (*session.Session, *os.Root, error) {
	s, err := session.Sessions{Streams: &memory.Streams{}, Program: "live"}.Create(ctx)
	if err != nil {
		return nil, nil, err
	}
	space, err := s.Scratch()
	return s, space, err
}

func shell(ctx context.Context, offered tool.List, space *os.Root, command string) (string, error) {
	ctx, group := task.NewGroup(ctx, task.Options{})
	defer group.Stop()
	return use(ctx, offered, space, "run_command", args{"command": command, "description": "check", "wait": 60})
}

func use(ctx context.Context, offered tool.List, space *os.Root, name string, a args) (string, error) {
	raw, err := json.Marshal(a)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(offered, func(t tool.Tool) bool { return t.Name == name })
	if i < 0 {
		return "", fmt.Errorf("no tool is named %s", name)
	}
	result, err := offered[i].Run(ctx, tool.Call{ID: "check", RunKey: rand.Text(), Arguments: raw, Scratch: space})
	if err != nil {
		return "", err
	}
	var text strings.Builder
	for _, part := range result.Parts {
		if t, ok := part.(protocol.InputText); ok {
			text.WriteString(t.Text)
		}
	}
	return text.String(), nil
}

func TestNoToolReadsTheUsersFiles(t *testing.T) {
	if err := machine.guard(tools); err != nil {
		t.Error(err)
	}
}

func TestTheGuardFindsWhatIsOpen(t *testing.T) {
	offered, err := offer(toolkit.Permissions{})
	if err != nil {
		t.Fatal(err)
	}
	err = machine.guard(offered)
	if err == nil {
		t.Fatal("the guard passed tools that restrict neither the home directory nor the repository")
	}
	for _, dir := range machine.holding() {
		for _, via := range []string{"a file tool", "a command"} {
			if want := via + " can read " + dir + "/closed-"; !strings.Contains(err.Error(), want) {
				t.Errorf("the guard didn't find %q; it found: %v", want, err)
			}
		}
	}
	if want := "a command can read /proc/"; !strings.Contains(err.Error(), want) {
		t.Errorf("the guard didn't find %q; it found: %v", want, err)
	}
}
