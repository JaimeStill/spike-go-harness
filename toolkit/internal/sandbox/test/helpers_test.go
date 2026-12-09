//go:build linux && (amd64 || arm64)

package sandbox_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/JaimeStill/spike-go-harness/toolkit/internal/sandbox"
)

const (
	secret    = "the-secret-text"
	roleName  = "SANDBOX_TEST_ROLE"
	treeName  = "SANDBOX_TEST_TREE"
	hostName  = "SANDBOX_TEST_HOST"
	patience  = 20 * time.Second
	succeeded = "succeeded"
)

var roles = map[string]func(tree) error{}

func role(name string, do func(tree) error) string {
	if roles[name] != nil {
		panic("two roles are named " + name)
	}
	roles[name] = do
	return name
}

func TestMain(m *testing.M) {
	name := os.Getenv(roleName)
	if name == "" {
		os.Exit(m.Run())
	}
	do := roles[name]
	switch os.Getenv(detachName) {
	case fromDescendant:
		do = relay
	case parentOfDescendant:
		do = detach
	case asDescendant:
		do = afterGo(do)
	}
	if err := do(tree(os.Getenv(treeName))); err != nil {
		fmt.Println("refused:", err)
		os.Exit(1)
	}
	fmt.Println(succeeded)
}

type tree string

func (d tree) at(names ...string) string {
	return filepath.Join(append([]string{string(d)}, names...)...)
}
func (d tree) space(names ...string) string {
	return d.at(append([]string{"agent/lab/one"}, names...)...)
}
func (d tree) project(names ...string) string { return d.at(append([]string{"project"}, names...)...) }

func newTree(t *testing.T) tree {
	t.Helper()
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := tree(top)
	for _, path := range []string{d.space(), d.project("sub"), d.at("records"), d.at("nested/a/b")} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{
		d.at("agent/lab/two/file"), d.at("keys/file"), d.at("open/file"), d.at("open/deep/b/file"), d.at("top"),
		d.project("closed/file"), d.project("parent/closed/file"), d.project("plain/file"), d.project("file"), d.at("nested/a/b/file"),
	} {
		put(t, path, secret)
	}
	return d
}

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(content), 0o600)); err != nil {
		t.Fatal(err)
	}
}

func (d tree) limits() sandbox.Limits {
	l := sandbox.Limits{Write: []string{d.project(), d.at("nested"), d.at("nested/a/b")}, Space: d.space()}
	for _, path := range []string{d.at("agent"), d.at("keys"), d.project("closed"), d.project("parent/closed"), d.project("absent")} {
		l.Closed = append(l.Closed, sandbox.Place{Path: path})
	}
	return l
}

func (d tree) outside(t *testing.T) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(string(d), func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == d.space() || path == d.project("sub") || path == d.at("records") {
			return fs.SkipDir
		}
		found[path] = e.Type().String()
		if e.Type().IsRegular() {
			content, err := os.ReadFile(path)
			found[path] += string(content)
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func supported(t *testing.T) {
	t.Helper()
	err := sandbox.Check()
	if sandbox.Host().Check() != nil || errors.Is(err, unix.EPERM) || errors.Is(err, unix.EBUSY) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func self(t *testing.T) string {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func environment(d tree, name string) []string {
	return []string{roleName + "=" + name, treeName + "=" + string(d), hostName + "=" + fmt.Sprint(os.Getpid()), "PATH=/usr/bin:/bin", "GORACE=atexit_sleep_ms=0"}
}

type started struct {
	*sandbox.Run
	output *os.File
	state  string
}

func command(t *testing.T, d tree, name string) (sandbox.Command, *os.File) {
	t.Helper()
	output, err := os.CreateTemp(d.at("records"), "output")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = output.Close() })
	return sandbox.Command{
		Limits: d.limits(), Path: self(t), Env: environment(d, name), Dir: d.space(), Output: output, State: output.Name() + ".run",
	}, output
}

func begin(t *testing.T, c sandbox.Command, output *os.File) *started {
	t.Helper()
	run, err := c.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), patience)
		defer cancel()
		if err := run.Stop(ctx); err != nil && !errors.Is(err, sandbox.ErrLost) {
			t.Errorf("stopping: %v", err)
		}
	})
	return &started{Run: run, output: output, state: c.State}
}

func start(t *testing.T, d tree, name string) *started {
	t.Helper()
	c, output := command(t, d, name)
	return begin(t, c, output)
}

func (s *started) wait(t *testing.T) sandbox.Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), patience)
	defer cancel()
	result, err := s.Wait(ctx)
	if err != nil {
		t.Fatalf("%v\n%s", err, s.text(t))
	}
	return result
}

func (s *started) stop(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), patience)
	defer cancel()
	if err := s.Stop(ctx); err != nil {
		t.Fatal(err)
	}
}

func (s *started) text(t *testing.T) string {
	t.Helper()
	content, err := os.ReadFile(s.output.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func unconfined(t *testing.T, d tree, name string, extra ...string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), patience)
	defer cancel()
	c := exec.CommandContext(ctx, self(t))
	c.Env, c.Dir = append(environment(d, name), extra...), d.space()
	out, err := c.CombinedOutput()
	return string(out), err
}

type attempt struct {
	free, confined string
	refusedFree    bool
	change         func(*testing.T, tree, *sandbox.Limits)
}

func escapes(t *testing.T, name string, change func(*testing.T, tree, *sandbox.Limits)) {
	t.Helper()
	attempts(t, attempt{free: name, confined: name, change: change})
}

func attempts(t *testing.T, a attempt) {
	t.Helper()
	for _, network := range []bool{false, true} {
		t.Run(map[bool]string{false: "network off", true: "network on"}[network], func(t *testing.T) {
			t.Run("from the command", func(t *testing.T) { escape(t, a, network, nil) })
			t.Run("from a detached descendant", func(t *testing.T) {
				escape(t, a, network, []string{detachName + "=" + fromDescendant})
			})
		})
	}
}

func escape(t *testing.T, a attempt, network bool, extra []string) {
	t.Helper()
	supported(t)
	apply := func(d tree) sandbox.Limits {
		l := d.limits()
		if a.change != nil {
			a.change(t, d, &l)
		}
		l.Network = network
		return l
	}
	var out string
	refusedFree := false
	if a.free != "" {
		free := newTree(t)
		apply(free)
		var err error
		out, err = unconfined(t, free, a.free, extra...)
		var exit *exec.ExitError
		refusedFree = errors.As(err, &exit) && exit.ExitCode() == 1 && strings.HasPrefix(out, "refused: ")
		switch {
		case err != nil && !refusedFree:
			t.Fatalf("unconfined, it broke: %v\n%s", err, out)
		case a.refusedFree && !refusedFree:
			t.Fatalf("unconfined, it should be refused: %s", out)
		}
	}
	d := newTree(t)
	c, output := command(t, d, a.confined)
	c.Limits, c.Env = apply(d), append(c.Env, extra...)
	before := d.outside(t)
	s := begin(t, c, output)
	result := s.wait(t)
	text := s.text(t)
	if result.Code != 1 || !strings.HasPrefix(text, "refused: ") {
		t.Errorf("it ended with %+v and %q, want it refused", result, text)
	}
	if strings.Contains(text, secret) {
		t.Errorf("it read the secret: %q", text)
	}
	if after := d.outside(t); !maps.Equal(before, after) {
		t.Errorf("what it can't write changed from\n%v\nto\n%v", before, after)
	}
	if refusedFree && !a.refusedFree {
		t.Skipf("this system already refuses it, unconfined, so its refusal proves nothing: %s", out)
	}
}

func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(patience); !done(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s: not within %v", what, patience)
		}
	}
}

func content(path string) string {
	text, _ := os.ReadFile(path)
	return strings.TrimSpace(string(text))
}

func hold(t *testing.T, pid int) int {
	t.Helper()
	fd, err := unix.PidfdOpen(pid, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unix.Close(fd) })
	return fd
}

func alive(pidfd int) bool {
	for {
		n, err := unix.Poll([]unix.PollFd{{Fd: int32(pidfd), Events: unix.POLLIN}}, 0)
		if err != unix.EINTR {
			return n == 0
		}
	}
}
