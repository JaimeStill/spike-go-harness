package toolkit_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/JaimeStill/spike-go-harness/toolkit"
)

func TestProcIsRefusedByEveryRoute(t *testing.T) {
	t.Setenv("TOOLKIT_TEST_KEY", secret)
	f := setUp(t, toolkit.Permissions{})
	opened, err := os.Open(put(t, filepath.Join(dir(t), "opened"), secret))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = opened.Close() }()
	fd := fmt.Sprint(opened.Fd())
	link(t, "/proc/self", f.path("self"))
	link(t, "/proc/self/environ", f.path("environ"))
	routes := []string{
		"/proc/self/environ",
		fmt.Sprintf("/proc/%d/environ", os.Getpid()),
		"/proc/thread-self/environ",
		"/proc/self/root" + opened.Name(),
		"/proc/self/cwd/helpers_test.go",
		"/proc/self/fd/" + fd,
		"/dev/fd/" + fd,
		"/dev/stdin",
		"/etc/../proc/self/environ",
		"self/environ",
		"environ",
	}
	for _, path := range routes {
		f.refused(t, "fs_read", args{"path": path}, "/proc", "environment")
		f.refused(t, "fs_search", args{"path": path, "pattern": "."}, "/proc")
	}
	f.refused(t, "fs_list", args{"path": "/proc"}, "/proc")
	f.refused(t, "fs_list", args{"path": "/dev/fd"}, "/proc")
	if got := f.ok(t, "fs_list", args{"path": "/"}); !strings.Contains(got, "proc/ (restricted)") {
		t.Errorf("the top directory lists as %q, want proc restricted", got)
	}
}

func TestAnythingButARegularFileIsRefusedWithoutWaiting(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	if err := syscall.Mkfifo(f.path("pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(f.space.Name())
	socket, err := net.Listen("unix", "socket")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = socket.Close() }()
	for path, what := range map[string]string{"pipe": "a named pipe", "socket": "a socket", "/dev/zero": "a device"} {
		f.refused(t, "fs_read", args{"path": path}, what)
		f.refused(t, "fs_search", args{"path": path, "pattern": "x"}, what)
	}
	for _, path := range []string{"pipe", "socket"} {
		f.refused(t, "fs_write", args{"path": path, "content": "x"}, "not a regular file")
		f.refused(t, "fs_edit", args{"path": path, "old": "a", "new": "b"}, "not a regular file")
	}
	if got := f.ok(t, "fs_search", args{"pattern": "x"}); !strings.Contains(got, "2 neither files nor directories") {
		t.Errorf("searched as %q, want both skipped", got)
	}
	f.ok(t, "fs_delete", args{"path": "pipe"})
	gone(t, f.path("pipe"))
}

func TestAPipeSwappedInWhileCallsRun(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	door, next := f.path("door"), f.path("next")
	shut, aside, pipe := f.path("dir"), f.path("aside"), f.path("pipe")
	put(t, door, "open")
	put(t, filepath.Join(shut, "file"), "open")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	swap(t, func() error {
		return errors.Join(
			syscall.Mkfifo(next, 0o600), os.Rename(next, door),
			os.WriteFile(next, []byte("open"), 0o600), os.Rename(next, door),
			os.Rename(shut, aside), os.Rename(pipe, shut), os.Rename(shut, pipe), os.Rename(aside, shut))
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		during(t, func() bool {
			_, first := f.run(t, "fs_read", args{"path": "door"})
			_, second := f.run(t, "fs_read", args{"path": "dir/file"})
			return first == nil || second == nil
		})
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		panic("a call waits on a pipe")
	}
}

func TestACancelledSearchStops(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	started := time.Now()
	large, err := os.Create(f.path("large"))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(large.Truncate(1<<40), large.Close()); err != nil {
		t.Skip(err)
	}
	if _, err := f.runIn(ctx, t, "fs_read", args{"path": "large"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("reading past the deadline: %v", err)
	}
	if took := time.Since(started); took > 5*time.Second {
		t.Errorf("stopping took %v", took)
	}
	cancelled, stop := context.WithCancel(t.Context())
	stop()
	for name, a := range map[string]args{
		"fs_list": {}, "fs_search": {"pattern": "x"}, "fs_write": {"path": "new", "content": "x"}, "fs_delete": {"path": "large"},
	} {
		if _, err := f.runIn(cancelled, t, name, a); !errors.Is(err, context.Canceled) {
			t.Errorf("%s after a cancel: %v", name, err)
		}
	}
	only(t, f.space.Name(), "large")
}

func TestProcMountedElsewhere(t *testing.T) {
	if mounted := os.Getenv("TOOLKIT_TEST_MOUNT"); mounted != "" {
		if err := syscall.Mount("/proc/self", mounted, "", syscall.MS_BIND|syscall.MS_REC, ""); err != nil {
			fmt.Println("can't mount:", err)
			return
		}
		f := setUp(t, toolkit.Permissions{})
		f.refused(t, "fs_read", args{"path": filepath.Join(mounted, "environ")}, "proc filesystem")
		f.refused(t, "fs_list", args{"path": mounted}, "proc filesystem")
		file := put(t, filepath.Join(dir(t), "file"), "")
		if err := syscall.Mount("/proc/self/environ", file, "", syscall.MS_BIND, ""); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = syscall.Unmount(file, syscall.MNT_DETACH) }()
		f.refused(t, "fs_read", args{"path": file}, "proc filesystem")
		closed := put(t, filepath.Join(f.home, ".ssh", "key"), secret)
		alias := dir(t)
		if err := syscall.Mount(filepath.Dir(closed), alias, "", syscall.MS_BIND, ""); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = syscall.Unmount(alias, syscall.MNT_DETACH) }()
		f.refused(t, "fs_read", args{"path": filepath.Join(alias, "key")}, "credentials")
		fmt.Println("mounted and refused")
		return
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(t.Context(), self, "-test.run=^TestProcMountedElsewhere$", "-test.v")
	child.Env = append(os.Environ(), "TOOLKIT_TEST_MOUNT="+dir(t), "HOME="+dir(t))
	child.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags:  syscall.CLONE_NEWUSER | syscall.CLONE_NEWNS,
		UidMappings: []syscall.SysProcIDMap{{HostID: os.Getuid(), Size: 1}},
		GidMappings: []syscall.SysProcIDMap{{HostID: os.Getgid(), Size: 1}},
	}
	out, err := child.CombinedOutput()
	if errors.Is(err, syscall.EPERM) || strings.Contains(string(out), "can't mount:") {
		t.Skipf("this system gives the test no mounts of its own: %v\n%s", err, out)
	}
	if err != nil || !strings.Contains(string(out), "mounted and refused") {
		t.Errorf("%v\n%s", err, out)
	}
}
