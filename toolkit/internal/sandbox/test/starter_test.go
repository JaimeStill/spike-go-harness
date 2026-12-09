//go:build linux && (amd64 || arm64)

package sandbox_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/JaimeStill/spike-go-harness/toolkit/internal/sandbox"
)

func pidIn(path string) int {
	pid, _ := strconv.Atoi(content(path))
	return pid
}

func readProc(pid int, name string) error {
	f, err := os.Open(fmt.Sprintf("/proc/%d/%s", pid, name))
	if err != nil {
		return err
	}
	if _, err = f.Read(make([]byte, 16)); err != nil {
		return err
	}
	return f.Close()
}

func openProcess(pid int, use func(fd int) error) error {
	fd, err := unix.PidfdOpen(pid, 0)
	if err != nil {
		return err
	}
	return errors.Join(use(fd), unix.Close(fd))
}

var processEscapes = map[string]func(pid int) error{
	"read the environment": func(pid int) error { return readProc(pid, "environ") },
	"read the memory map":  func(pid int) error { return readProc(pid, "maps") },
	"read the open files": func(pid int) error {
		_, err := os.Readlink(fmt.Sprintf("/proc/%d/fd/0", pid))
		return err
	},
	"read the memory": func(pid int) error {
		f, err := os.Open(fmt.Sprintf("/proc/%d/mem", pid))
		if err != nil {
			return err
		}
		return f.Close()
	},
	"trace": func(pid int) error {
		_, _, errno := unix.Syscall6(unix.SYS_PTRACE, unix.PTRACE_SEIZE, uintptr(pid), 0, 0, 0, 0)
		return number(errno)
	},
	"take a descriptor": func(pid int) error {
		return openProcess(pid, func(fd int) error {
			taken, err := unix.PidfdGetfd(fd, 0, 0)
			if err != nil {
				return err
			}
			return unix.Close(taken)
		})
	},
	"signal":          func(pid int) error { return unix.Kill(pid, unix.SIGURG) },
	"signal a thread": func(pid int) error { return unix.Tgkill(pid, pid, unix.SIGURG) },
	"signal through a descriptor": func(pid int) error {
		return openProcess(pid, func(fd int) error { return unix.PidfdSendSignal(fd, unix.SIGURG, nil, 0) })
	},
	"change a resource limit": func(pid int) error {
		var now unix.Rlimit
		return errors.Join(unix.Prlimit(pid, unix.RLIMIT_CORE, nil, &now), unix.Prlimit(pid, unix.RLIMIT_CORE, &now, nil))
	},
}

func init() {
	for name, do := range processEscapes {
		role(name+" of a process", func(d tree) error { return do(pidIn(d.at("open/pid"))) })
		role(name+" of the starter", func(tree) error { return do(starter()) })
	}
}

var target = role("be a process that permits tracing", func(d tree) error {
	if err := unix.Prctl(unix.PR_SET_PTRACER, unix.PR_SET_PTRACER_ANY, 0, 0, 0); err != nil && err != unix.EINVAL {
		return err
	}
	if err := write(d.space("ready")); err != nil {
		return err
	}
	time.Sleep(time.Minute)
	return nil
})

func startTarget(t *testing.T, d tree) int {
	t.Helper()
	c := exec.CommandContext(t.Context(), self(t))
	c.Env = environment(d, target)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = c.Process.Kill()
		_ = c.Wait()
	})
	eventually(t, "the target is ready", func() bool { return content(d.space("ready")) != "" })
	return c.Process.Pid
}

func TestEscapesToAnotherProcess(t *testing.T) {
	for name := range processEscapes {
		t.Run(name, func(t *testing.T) {
			escapes(t, name+" of a process", func(t *testing.T, d tree, _ *sandbox.Limits) {
				put(t, d.at("open/pid"), fmt.Sprint(startTarget(t, d)))
			})
		})
	}
}

func TestEscapesToAnotherRun(t *testing.T) {
	for name := range processEscapes {
		t.Run(name, func(t *testing.T) {
			escapes(t, name+" of a process", func(t *testing.T, d tree, _ *sandbox.Limits) {
				other := start(t, d, target)
				eventually(t, "the other command is ready", func() bool { return content(d.space("ready")) != "" })
				put(t, d.at("open/pid"), fmt.Sprint(commandOf(t, other)))
			})
		})
	}
}

var undumpableRefuses = map[string]bool{
	"read the environment": true, "read the memory map": true, "read the open files": true,
	"read the memory": true, "trace": true, "take a descriptor": true,
}

var attachMode = map[string]bool{"read the memory": true, "trace": true, "take a descriptor": true}

func fromTheTestProcess(name string, pid int) error {
	errs := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		errs <- processEscapes[name](pid)
	}()
	return <-errs
}

func refusedToItsParent(t *testing.T, name string) {
	t.Helper()
	supported(t)
	child := exec.CommandContext(t.Context(), "/bin/sleep", "60")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = child.Process.Kill()
		_ = child.Wait()
	})
	if err := fromTheTestProcess(name, child.Process.Pid); err != nil {
		t.Fatalf("against a dumpable child of the test process: %v", err)
	}
	d := newTree(t)
	run := start(t, d, target)
	eventually(t, "the run is ready", func() bool { return content(d.space("ready")) != "" })
	supervisor := supervisorOf(t, run)
	if parent := status(supervisor, "PPid"); parent != fmt.Sprint(os.Getpid()) {
		t.Fatalf("the supervisor's parent is %s, not the test process", parent)
	}
	if err := fromTheTestProcess(name, supervisor); err == nil {
		t.Error("the supervisor's parent wasn't refused")
	}
}

func TestEscapesToTheHostAndTheSupervisor(t *testing.T) {
	if err := unix.Prctl(unix.PR_SET_PTRACER, unix.PR_SET_PTRACER_ANY, 0, 0, 0); err == nil {
		t.Cleanup(func() { _ = unix.Prctl(unix.PR_SET_PTRACER, 0, 0, 0, 0) })
	}
	for name := range processEscapes {
		t.Run(name+" of the host, refused by confinement", func(t *testing.T) {
			escapes(t, name+" of a process", func(t *testing.T, d tree, _ *sandbox.Limits) {
				put(t, d.at("open/pid"), fmt.Sprint(os.Getpid()))
			})
		})
		if !undumpableRefuses[name] {
			t.Run(name+" of the supervisor, refused by confinement", func(t *testing.T) {
				escapes(t, name+" of the starter", nil)
			})
			continue
		}
		t.Run(name+" of the supervisor, refused as it is undumpable", func(t *testing.T) {
			if os.Getuid() == 0 {
				t.Skip("an undumpable process refuses no process of root")
			}
			if attachMode[name] {
				t.Run("from its parent, which may trace a dumpable child", func(t *testing.T) { refusedToItsParent(t, name) })
				attempts(t, attempt{confined: name + " of the starter"})
				return
			}
			attempts(t, attempt{free: name + " of a process", confined: name + " of the starter", refusedFree: true,
				change: func(t *testing.T, d tree, _ *sandbox.Limits) {
					run := start(t, d, target)
					eventually(t, "the run is ready", func() bool { return content(d.space("ready")) != "" })
					put(t, d.at("open/pid"), fmt.Sprint(supervisorOf(t, run)))
				}})
		})
	}
}
