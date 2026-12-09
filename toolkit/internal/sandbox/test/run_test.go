//go:build linux && (amd64 || arm64)

package sandbox_test

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/JaimeStill/spike-go-harness/toolkit/internal/sandbox"
)

const untilGo = "i=0; while [ ! -e go ] && [ $i -lt 2000 ]; do i=$((i+1)); sleep 0.01; done"

func recordOf(t *testing.T, s *started) []uint64 {
	t.Helper()
	raw, err := os.ReadFile(s.state)
	if err != nil {
		t.Fatal(err)
	}
	words := make([]uint64, 5)
	for i := range words {
		words[i] = binary.NativeEndian.Uint64(raw[8*i:])
	}
	return words
}

func supervisorOf(t *testing.T, s *started) int { t.Helper(); return int(recordOf(t, s)[1]) }

func commandOf(t *testing.T, s *started) int { t.Helper(); return int(uint32(recordOf(t, s)[2])) }

func shell(t *testing.T, d tree, script string) (sandbox.Command, *os.File) {
	t.Helper()
	c, output := command(t, d, "")
	c.Path, c.Args, c.Env = "/bin/sh", []string{"-c", script}, []string{"GIVEN=value", "PATH=/usr/bin:/bin"}
	return c, output
}

func TestACommandRunsAsGiven(t *testing.T) {
	supported(t)
	t.Setenv("SANDBOX_TEST_HOSTS_OWN", secret)
	d := newTree(t)
	c, output := shell(t, d, `pwd; echo "$GIVEN$SANDBOX_TEST_HOSTS_OWN"; echo error >&2; cat; exit 7`)
	s := begin(t, c, output)
	if got := s.wait(t); got != (sandbox.Result{Code: 7}) {
		t.Errorf("it ended with %+v", got)
	}
	if got, want := s.text(t), d.space()+"\nvalue\nerror\n"; got != want {
		t.Errorf("it wrote %q, want %q", got, want)
	}
	signal.Ignore(unix.SIGUSR1)
	defer signal.Reset(unix.SIGUSR1)
	c, output = shell(t, d, "kill -USR1 $$")
	if got := begin(t, c, output).wait(t); got != (sandbox.Result{Code: -1, Signal: int(unix.SIGUSR1)}) {
		t.Errorf("a command a signal ended: %+v", got)
	}
}

func TestACommandThatCantStart(t *testing.T) {
	supported(t)
	d := newTree(t)
	for want, change := range map[string]func(*sandbox.Command){
		"running /absent: no such file": func(c *sandbox.Command) { c.Path = "/absent" },
		"entering /absent":              func(c *sandbox.Command) { c.Dir = "/absent" },
		`Path "sh" isn't an absolute`:   func(c *sandbox.Command) { c.Path = "sh" },
		"zero byte":                     func(c *sandbox.Command) { c.Args = []string{"a\x00b"} },
	} {
		c, _ := command(t, d, target)
		change(&c)
		run, err := c.Start()
		if run != nil || err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Start() = %v, %v, want it to say %q", run, err, want)
		}
		if _, err := os.Stat(c.State); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("after %q the record is left: %v", want, err)
		}
	}
	c, _ := command(t, d, target)
	c.Output = nil
	defer func() {
		if got := fmt.Sprint(recover()); !strings.Contains(got, "requires an Output") {
			t.Errorf("without an Output it panics with %q", got)
		}
	}()
	_, _ = c.Start()
}

func TestOneRecordStartsOneCommand(t *testing.T) {
	supported(t)
	d := newTree(t)
	c, output := shell(t, d, "echo ran >> count")
	s := begin(t, c, output)
	s.wait(t)
	if _, err := c.Start(); !errors.Is(err, fs.ErrExist) {
		t.Errorf("starting it again: %v", err)
	}
	if got := content(d.space("count")); got != "ran" {
		t.Errorf("it ran as %q", got)
	}
}

func TestARecordACommandCouldForgeIsRefused(t *testing.T) {
	supported(t)
	d := newTree(t)
	if err := os.Symlink(d.space(), d.at("alias")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{d.space("run"), d.project("run"), d.project("sub/run"), d.at("alias/run")} {
		c, _ := shell(t, d, "true")
		c.State = path
		if _, err := c.Start(); err == nil || !strings.Contains(err.Error(), "could change the record") {
			t.Errorf("a record at %s: %v", path, err)
		}
	}
	c, output := shell(t, d, "true")
	c.State = d.project("closed/run")
	if got := begin(t, c, output).wait(t); got.Code != 0 {
		t.Errorf("with its record in a closed place it ended with %+v", got)
	}
}

func TestACancelledWaitLeavesTheCommand(t *testing.T) {
	supported(t)
	d := newTree(t)
	c, output := shell(t, d, untilGo+"; exit 4")
	s := begin(t, c, output)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled wait: %v", err)
	}
	put(t, d.space("go"), "")
	if got := s.wait(t); got.Code != 4 {
		t.Errorf("it then ended with %+v", got)
	}
}

func spawn(name string, d tree) error {
	path, err := os.Executable()
	if err != nil {
		return err
	}
	c := exec.Command(path)
	c.Env = append(os.Environ(), roleName+"="+name)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return c.Start()
}

var (
	daemon = role("start a daemon's parent and end", func(d tree) error { return spawn("be a daemon's parent", d) })
	_      = role("be a daemon's parent", func(d tree) error { return spawn("be a daemon", d) })
	_      = role("be a daemon", func(d tree) error {
		signal.Ignore(unix.SIGTERM, unix.SIGHUP, unix.SIGINT)
		if err := os.WriteFile(d.space("pid"), []byte(fmt.Sprintln(os.Getpid())), 0o600); err != nil {
			return err
		}
		time.Sleep(time.Minute)
		return nil
	})
)

func TestStopEndsADescendantThatDetachedItself(t *testing.T) {
	supported(t)
	d := newTree(t)
	s := start(t, d, daemon)
	if got := s.wait(t); got.Code != 0 {
		t.Fatalf("%+v\n%s", got, s.text(t))
	}
	eventually(t, "the daemon runs", func() bool { return pidIn(d.space("pid")) != 0 })
	pidfd := hold(t, pidIn(d.space("pid")))
	if !alive(pidfd) {
		t.Fatal("the daemon didn't outlive the command")
	}
	select {
	case <-s.Done():
		t.Error("Done while the daemon ran")
	default:
	}
	s.stop(t)
	if alive(pidfd) {
		t.Error("the daemon outlived the stop")
	}
	select {
	case <-s.Done():
	default:
		t.Error("not Done once the stop had returned")
	}
	s.stop(t)
}

const (
	mostGenerations = 5000
	longestStorm    = 10 * time.Second
)

type storm struct {
	generations int64
	deadline    int64
}

func openStorm(path string) (*storm, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	mapped, err := unix.Mmap(int(f.Fd()), 0, 4096, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		return nil, err
	}
	return (*storm)(unsafe.Pointer(&mapped[0])), nil
}

var stormy = role("be replaced by a new process, again and again", func(d tree) error {
	s, err := openStorm(d.space("storm"))
	if err != nil {
		return err
	}
	if s.generations++; s.generations > mostGenerations || time.Now().UnixNano() > s.deadline {
		return nil
	}
	return spawn("be replaced by a new process, again and again", d)
})

func TestStopEndsACommandThatKeepsReplacingItself(t *testing.T) {
	supported(t)
	d := newTree(t)
	put(t, d.space("storm"), string(make([]byte, 4096)))
	counted, err := openStorm(d.space("storm"))
	if err != nil {
		t.Fatal(err)
	}
	counted.deadline = time.Now().Add(longestStorm).UnixNano()
	generations := func() uint64 {
		raw, err := os.ReadFile(d.space("storm"))
		if err != nil {
			t.Fatal(err)
		}
		return binary.NativeEndian.Uint64(raw)
	}
	s := start(t, d, stormy)
	eventually(t, "ten generations", func() bool { return generations() > 10 })
	s.stop(t)
	last := generations()
	time.Sleep(200 * time.Millisecond)
	if now := generations(); now != last || now >= mostGenerations {
		t.Errorf("%d generations at the stop, and %d after it", last, now)
	}
}

var forkWhenTold = role("start a process when told", func(d tree) error {
	if err := write(d.space("ready")); err != nil {
		return err
	}
	for deadline := time.Now().Add(patience); content(d.space("go")) == ""; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			return errors.New("never told")
		}
	}
	result := "started"
	if err := exec.Command("/bin/true").Run(); err != nil {
		result = err.Error()
	}
	return os.WriteFile(d.space("result"), []byte(result), 0o600)
})

func TestWithoutItsSupervisorACommandIsLostAndCantFork(t *testing.T) {
	supported(t)
	d := newTree(t)
	s := start(t, d, forkWhenTold)
	eventually(t, "the command is ready", func() bool { return content(d.space("ready")) != "" })
	left := hold(t, commandOf(t, s))
	defer func() { _ = unix.PidfdSendSignal(left, unix.SIGKILL, nil, 0) }()
	if err := unix.PidfdSendSignal(hold(t, supervisorOf(t, s)), unix.SIGKILL, nil, 0); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), patience)
	defer cancel()
	if _, err := s.Wait(ctx); !errors.Is(err, sandbox.ErrLost) {
		t.Errorf("Wait: %v", err)
	}
	if err := s.Stop(ctx); !errors.Is(err, sandbox.ErrLost) {
		t.Errorf("Stop: %v", err)
	}
	again, err := sandbox.Attach(s.state)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := again.Wait(ctx); !errors.Is(err, sandbox.ErrLost) {
		t.Errorf("Wait from a new process: %v", err)
	}
	put(t, d.space("go"), "go")
	eventually(t, "the command tried", func() bool { return content(d.space("result")) != "" })
	if got := content(d.space("result")); !strings.Contains(got, "function not implemented") {
		t.Errorf("starting a process: %q", got)
	}
	eventually(t, "the command ended", func() bool { return !alive(left) })
}

var harness = role("be a harness that starts a command", func(d tree) error {
	output, err := os.Create(d.at("records/output"))
	if err != nil {
		return err
	}
	_, err = sandbox.Command{
		Limits: d.limits(), Path: "/bin/sh", Args: []string{"-c", content(d.at("records/script"))}, Env: []string{"PATH=/usr/bin:/bin"},
		Dir: d.space(), Output: output, State: d.at("records/run"), Grace: patience,
	}.Start()
	if err != nil {
		return err
	}
	fmt.Println("started")
	time.Sleep(time.Minute)
	return nil
})

func killedHarness(t *testing.T, script string) (tree, *sandbox.Run) {
	t.Helper()
	supported(t)
	d := newTree(t)
	put(t, d.at("records/script"), script)
	c := exec.CommandContext(t.Context(), self(t))
	c.Env = environment(d, harness)
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	said := make([]byte, len("started"))
	_, _ = out.Read(said)
	if err := c.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = c.Wait()
	if string(said) != "started" {
		t.Fatalf("the harness said %q", said)
	}
	if strings.HasSuffix(script, "# ends first") {
		eventually(t, "the command ended", func() bool { return content(d.space("ended")) != "" })
	}
	run, err := sandbox.Attach(d.at("records/run"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), patience)
		defer cancel()
		if err := run.Stop(ctx); err != nil {
			t.Errorf("stopping: %v", err)
		}
	})
	return d, run
}

func TestANewProcessCollectsAResultAfterTheHostIsKilled(t *testing.T) {
	for name, script := range map[string]string{
		"while it runs": "echo ran >> count; " + untilGo + "; echo output; exit 7",
		"after it ends": "echo ran >> count; echo output; echo > ended x; exit 7 # ends first",
	} {
		t.Run(name, func(t *testing.T) {
			d, run := killedHarness(t, script)
			put(t, d.space("go"), "")
			ctx, cancel := context.WithTimeout(t.Context(), patience)
			defer cancel()
			if got, err := run.Wait(ctx); err != nil || got != (sandbox.Result{Code: 7}) {
				t.Errorf("Wait() = %+v, %v", got, err)
			}
			if got := content(d.at("records/output")); got != "output" {
				t.Errorf("it wrote %q", got)
			}
			if got := content(d.space("count")); got != "ran" {
				t.Errorf("it ran as %q", got)
			}
		})
	}
}

func TestANewProcessStopsACommandAfterTheHostIsKilled(t *testing.T) {
	d, run := killedHarness(t, "(setsid sh -c 'echo $$ > pid; sleep 60' &); sleep 60")
	eventually(t, "the descendant runs", func() bool { return pidIn(d.space("pid")) != 0 })
	descendant := hold(t, pidIn(d.space("pid")))
	ctx, cancel := context.WithTimeout(t.Context(), patience)
	defer cancel()
	if err := run.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if alive(descendant) {
		t.Error("a descendant outlived the stop")
	}
	if got, err := run.Wait(ctx); err != nil || got.Signal != int(unix.SIGKILL) {
		t.Errorf("Wait() = %+v, %v", got, err)
	}
}

func TestWhatIsntARecordIsRefused(t *testing.T) {
	supported(t)
	d := newTree(t)
	if _, err := sandbox.Attach(d.at("absent")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("an absent record: %v", err)
	}
	put(t, d.at("garbage"), strings.Repeat("x", 4096))
	for _, path := range []string{d.at("top"), d.at("garbage"), d.at()} {
		if _, err := sandbox.Attach(path); err == nil || !strings.Contains(err.Error(), "isn't the record of a run") {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func noChildren(options int) error {
	if pid, err := unix.Wait4(-1, nil, options|unix.WNOHANG, nil); err != unix.ECHILD {
		return fmt.Errorf("the host's own wait saw %d, %v", pid, err)
	}
	return nil
}

var undisturbed = role("be a host that waits for any child", func(d tree) error {
	children := make(chan os.Signal, 100)
	signal.Notify(children, unix.SIGCHLD)
	output, err := os.Create(d.at("records/output"))
	if err != nil {
		return err
	}
	c := sandbox.Command{Path: "/bin/sh", Limits: d.limits(), Dir: d.space(), Output: output, Env: []string{"PATH=/usr/bin:/bin"}}
	c.Args = []string{"-c", untilGo}
	c.State = d.at("records/run")
	run, err := c.Start()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	defer func() { _ = run.Stop(ctx) }()
	if err := noChildren(0); err != nil {
		return err
	}
	if err := write(d.space("go")); err != nil {
		return err
	}
	if _, err := run.Wait(ctx); err != nil {
		return err
	}
	if err := run.Stop(ctx); err != nil {
		return err
	}
	if err := noChildren(unix.WALL); err != nil {
		return fmt.Errorf("after the run: %w", err)
	}
	select {
	case <-children:
		return errors.New("the host was told of a child")
	case <-time.After(50 * time.Millisecond):
	}
	var all sync.WaitGroup
	failed := make(chan error, 100)
	for i := range 20 {
		all.Go(func() {
			c := c
			c.Args, c.State = []string{"-c", "exit 3"}, d.at("records", fmt.Sprint("run", i))
			run, err := c.Start()
			if err != nil {
				failed <- err
				return
			}
			if got, err := run.Wait(ctx); err != nil || got.Code != 3 {
				failed <- fmt.Errorf("a command ended with %+v, %v", got, err)
			}
			failed <- run.Stop(ctx)
		})
		all.Go(func() {
			out, err := exec.Command("/bin/sh", "-c", "echo ordinary; exit 5").Output()
			if e, ok := errors.AsType[*exec.ExitError](err); !ok || e.ExitCode() != 5 || string(out) != "ordinary\n" {
				failed <- fmt.Errorf("os/exec gave %q, %v", out, err)
			}
		})
	}
	all.Wait()
	close(failed)
	for err := range failed {
		if err != nil {
			return err
		}
	}
	return noChildren(unix.WALL)
})

func TestTheHostsOwnChildrenAreUndisturbed(t *testing.T) {
	supported(t)
	if out, err := unconfined(t, newTree(t), undisturbed); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

func status(pid int, name string) string {
	for line := range strings.Lines(content(fmt.Sprintf("/proc/%d/status", pid))) {
		if value, ok := strings.CutPrefix(line, name+":"); ok {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func resident(pid int) int {
	size, _ := strconv.Atoi(strings.TrimSuffix(status(pid, "VmRSS"), " kB"))
	return size << 10
}

func TestTheSupervisorKeepsLittleOfTheHost(t *testing.T) {
	supported(t)
	const size = 32 << 20
	heap := slices.Repeat([]byte{1}, size)
	d := newTree(t)
	c, output := shell(t, d, untilGo)
	s := begin(t, c, output)
	pid := supervisorOf(t, s)
	host := resident(os.Getpid())
	eventually(t, "the supervisor gives the heap back", func() bool { return resident(pid) < host-size/2 })
	if heap[size-1] != 1 {
		t.Error("the host's heap changed")
	}
	if got := status(pid, "Name"); got != "sandbox" {
		t.Errorf("it is named %q", got)
	}
	arguments, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil || strings.Trim(string(arguments), "\x00") != "" {
		t.Errorf("it still has the arguments %q, %v, and so the environment beside them", arguments, err)
	}
	if os.Getuid() != 0 {
		if _, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid)); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("another process of the user reads its environment: %v", err)
		}
	}
	if cwd := filepath.Join("/proc", fmt.Sprint(pid), "cwd"); os.Getuid() == 0 {
		if at, err := os.Readlink(cwd); err != nil || at != "/" {
			t.Errorf("it stays in %q, %v", at, err)
		}
	}
	put(t, d.space("go"), "")
	s.wait(t)
}

var refuser = role("be a host on a kernel without Landlock", func(d tree) error {
	code := []unix.SockFilter{
		{Code: unix.BPF_LD | unix.BPF_W | unix.BPF_ABS},
		{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, K: unix.SYS_LANDLOCK_CREATE_RULESET, Jf: 1},
		{Code: unix.BPF_RET | unix.BPF_K, K: unix.SECCOMP_RET_ERRNO | uint32(unix.ENOSYS)},
		{Code: unix.BPF_RET | unix.BPF_K, K: unix.SECCOMP_RET_ALLOW},
	}
	program := unix.SockFprog{Len: uint16(len(code)), Filter: &code[0]}
	runtime.LockOSThread()
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}
	if _, _, errno := unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_SET_MODE_FILTER, unix.SECCOMP_FILTER_FLAG_TSYNC, uintptr(unsafe.Pointer(&program))); errno != 0 {
		return errno
	}
	output, err := os.Create(d.at("records/output"))
	if err != nil {
		return err
	}
	run, err := sandbox.Command{
		Limits: d.limits(), Path: "/bin/sh", Args: []string{"-c", "echo > ran"}, Dir: d.space(), Output: output, State: d.at("records/run"),
	}.Start()
	fmt.Println("Check:", sandbox.Check())
	fmt.Println("Start:", run != nil, err)
	return nil
})

func TestNothingRunsWhereTheKernelCantHoldIt(t *testing.T) {
	supported(t)
	d := newTree(t)
	out, err := unconfined(t, d, refuser)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"Check: sandbox: this kernel has no Landlock", "Start: false sandbox: this kernel has no Landlock"} {
		if !strings.Contains(out, want) {
			t.Errorf("want %q in\n%s", want, out)
		}
	}
	if content(d.at("records/run")) != "" {
		t.Error("a run was recorded")
	}
	if _, err := os.Stat(d.space("ran")); err == nil {
		t.Error("the command ran")
	}
}

var nested = role("check from inside a sandbox", func(tree) error { return sandbox.Check() })

func TestASandboxInsideASandboxSaysWhyItCant(t *testing.T) {
	supported(t)
	s := start(t, newTree(t), nested)
	s.wait(t)
	if got := s.text(t); !strings.Contains(got, "another program already decides") {
		t.Errorf("it says %q", got)
	}
}
