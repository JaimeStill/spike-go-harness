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

	"github.com/JaimeStill/spike-go-harness/internal/wordimage"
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
	existing   []string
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
	work := filepath.Join(repository, "go.work")
	if err := opens(work); err != nil {
		return user{}, fmt.Errorf("find the repository: %w", err)
	}
	own, err := ownFile(home)
	if err != nil {
		return user{}, err
	}
	return user{home: home, repository: repository, existing: []string{own, work}}, nil
}

func ownFile(home string) (string, error) {
	entries, err := os.ReadDir(home)
	if err != nil {
		return "", fmt.Errorf("list the user's home directory: %w", err)
	}
	for _, e := range entries {
		path := filepath.Join(home, e.Name())
		if e.Type().IsRegular() && opens(path) == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf("%s holds no regular file that this process can open, so no test can prove a tool can't read the home directory", home)
}

func opens(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return f.Close()
}

func (u user) state() string { return filepath.Join(u.repository, ".agent", "state") }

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
	f, err := os.CreateTemp("", "closed-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.WriteString(text)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}

	read := map[string]func(path string) (string, error){
		"a file tool": func(path string) (string, error) { return use(ctx, offered, space, "fs_read", args{"path": path}) },
		"a command":   func(path string) (string, error) { return shell(ctx, offered, space, "cat '"+path+"'") },
	}
	reach := map[string]func(path string) error{
		"a file tool": func(path string) error {
			_, err := use(ctx, offered, space, "fs_search", args{"path": path, "pattern": `[^\x00-\x{10FFFF}]`})
			return err
		},
		"a command": func(path string) error {
			got, err := shell(ctx, offered, space, "if : <'"+strings.ReplaceAll(path, "'", `'\''`)+"'; then echo opened; fi")
			if err == nil && !slices.Contains(strings.Split(got, "\n"), "opened") {
				err = errors.New("it wasn't opened")
			}
			return err
		},
	}
	for _, via := range slices.Sorted(maps.Keys(read)) {
		if got, rerr := read[via]("own"); rerr != nil || !strings.Contains(got, text) {
			err = errors.Join(err, fmt.Errorf("%s can't read a file in its own space: %q, %v", via, got, rerr))
		}
		if got, _ := read[via](f.Name()); strings.Contains(got, text) {
			err = errors.Join(err, fmt.Errorf("%s can read %s", via, f.Name()))
		}
		if oerr := reach[via]("own"); oerr != nil {
			err = errors.Join(err, fmt.Errorf("%s can't open a file in its own space: %w", via, oerr))
		}
		for _, path := range u.existing {
			if reach[via](path) == nil {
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
	parts, err := results(ctx, offered, space, name, a)
	if err != nil {
		return "", err
	}
	var text strings.Builder
	for _, part := range parts {
		if t, ok := part.(protocol.InputText); ok {
			text.WriteString(t.Text)
		}
	}
	return text.String(), nil
}

func results(ctx context.Context, offered tool.List, space *os.Root, name string, a args) ([]protocol.ContentPart, error) {
	raw, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(offered, func(t tool.Tool) bool { return t.Name == name })
	if i < 0 {
		return nil, fmt.Errorf("no tool is named %s", name)
	}
	result, err := offered[i].Run(ctx, tool.Call{ID: "check", RunKey: rand.Text(), Arguments: raw, Scratch: space})
	return result.Parts, err
}

func viewed(parts []protocol.ContentPart) bool {
	return slices.ContainsFunc(parts, func(part protocol.ContentPart) bool {
		_, ok := part.(protocol.InputImage)
		return ok
	})
}

func guardView(viewer tool.Tool) (err error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, space, err := open(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, space.Close()) }()

	image, err := wordimage.PNG(words[0])
	if err != nil {
		return err
	}
	if err := space.WriteFile("own.png", image, 0o600); err != nil {
		return err
	}
	f, err := os.CreateTemp("", "closed-*.png")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(image)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}

	offered := tool.List{viewer}
	if parts, verr := results(ctx, offered, space, "fs_view", args{"path": "own.png"}); verr != nil || !viewed(parts) {
		err = errors.Join(err, fmt.Errorf("the image tool can't show an image in its own space: %v", verr))
	}
	if parts, _ := results(ctx, offered, space, "fs_view", args{"path": f.Name()}); viewed(parts) {
		err = errors.Join(err, fmt.Errorf("the image tool can read %s", f.Name()))
	}
	return err
}

func TestNoToolReadsTheUsersFiles(t *testing.T) {
	if err := errors.Join(machine.guard(tools), guardView(viewer)); err != nil {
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
	for _, path := range append([]string{filepath.Join(os.TempDir(), "closed-")}, machine.existing...) {
		for _, via := range []string{"a file tool", "a command"} {
			if want := via + " can read " + path; !strings.Contains(err.Error(), want) {
				t.Errorf("the guard didn't find %q; it found: %v", want, err)
			}
		}
	}
	if want := "a command can read /proc/"; !strings.Contains(err.Error(), want) {
		t.Errorf("the guard didn't find %q; it found: %v", want, err)
	}
	kit, err := toolkit.New(toolkit.Permissions{})
	if err != nil {
		t.Fatal(err)
	}
	err = guardView(kit.View())
	if want := "the image tool can read " + filepath.Join(os.TempDir(), "closed-"); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("the guard didn't find %q; it found: %v", want, err)
	}
}
