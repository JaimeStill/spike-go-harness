//go:build linux && (amd64 || arm64)

package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	recordVersion  = 2
	recordSize     = 4096
	supervisorName = "sandbox"
)

var cloned = func(int) {}

// Host returns what this machine offers.
func Host() Kernel {
	k := Kernel{OS: runtime.GOOS, Arch: runtime.GOARCH}
	version, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if errno == 0 {
		k.Landlock = int(version)
	}
	k.Disabled = errno == unix.EOPNOTSUPP
	action := uint32(unix.SECCOMP_RET_USER_NOTIF)
	_, _, errno = unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_GET_ACTION_AVAIL, 0, uintptr(unsafe.Pointer(&action)))
	k.Filter = errno == 0
	_, err := os.Stat("/proc/thread-self/children")
	k.Children = err == nil
	return k
}

// Check returns why this machine can't hold a command to its limits, or nil when it can. Beyond judging
// what Host returns, it starts a process, confines it, and lets it end, which shows what a container
// refuses.
func Check() error {
	if err := Host().Check(); err != nil {
		return err
	}
	fd, err := unix.MemfdCreate("sandbox", unix.MFD_CLOEXEC)
	if err != nil {
		return fmt.Errorf("sandbox: making a record: %w", err)
	}
	state := os.NewFile(uintptr(fd), "record")
	defer func() { _ = state.Close() }()
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("sandbox: %w", err)
	}
	defer func() { _ = null.Close() }()
	rules, err := Limits{}.ruleset()
	if err != nil {
		return fmt.Errorf("sandbox: %w", err)
	}
	defer func() { _ = rules.Close() }()
	run, err := Command{Dir: "/", Output: null}.launch(state, rules)
	if err != nil {
		return fmt.Errorf("sandbox: %w", err)
	}
	<-run.ended
	if _, err := run.Leave(context.Background(), func() {}); err != nil {
		return err
	}
	if run.lost || run.result != (Result{}) {
		return fmt.Errorf("sandbox: a confined process that should have ended well didn't: %+v", run.result)
	}
	return nil
}

// Start runs the command and returns once it has started. It fails, having run nothing, when the machine
// can't hold the command to its Limits. It panics when Output is nil. Cancelling is the caller's, with
// Stop.
//
// The command's limits hold everything it starts, for good, and nothing it does can lift them:
//
//   - It can't signal or trace a process outside the run, or read its environment, memory, or open files.
//     That covers the host, the run's supervisor, and other runs. It can read /proc, where any process's
//     command line and status show.
//   - With the network off, no socket opens. With it on, only IPv4 and IPv6 sockets do, with the netlink
//     socket that reads routes, so every address is in reach, loopback included. A Unix socket never
//     opens, named or abstract, so Docker, systemd, D-Bus, and ssh-agent are out of reach. A pair of
//     connected stream or packet sockets opens either way, and reaches only its own two ends.
//   - It gets no descriptor of the host's but Output.
//   - It can't use a pseudo-terminal, a device other than null, zero, full, random, and urandom, io_uring,
//     the kernel's keyrings, System V or POSIX message queues, shared memory and semaphores of System V, a
//     32-bit program, or a user namespace, and it gains no privilege from a set-user-id program.
//
// What it can still do:
//
//   - See the names in a closed directory, and what stat returns for them.
//   - Read a closed file through a hard link elsewhere that was there before.
//   - Change the permissions, timestamps, and extended attributes of the user's files, but not what is in
//     them, and the priority and processors of the user's other processes.
//
// A file made beside a Closed place once the command has started can't be read, though its name shows. In
// Write and Space, what Fixed returns can't gain or lose an entry.
//
// The supervisor is a copy of the host's process, named sandbox, that reaps the command's descendants and
// records the result. It outlives the host, so a host that is killed leaves the command running, for
// Attach, until Grace has passed. Each host holds a lock on State, which the kernel releases as the host
// ends, however it ends, and which nothing the host starts keeps. The supervisor looks for one every
// second, and once there is none and Grace has passed, it ends the run as Stop does. It isn't a child
// that the host's own waits see, and it raises no SIGCHLD there. It keeps none of the host's descriptors,
// can't be traced or dumped, and gives back the Go heap, the arguments, and the environment as soon as
// the command starts. The host's package variables, the stack Start was called on, memory that C code
// allocated, and the command's own Args and Env stay in it until it ends. Copying a large host takes
// time: about 18 ms for each gigabyte, as measured on one machine.
func (c Command) Start() (*Run, error) {
	if c.Output == nil {
		panic("sandbox: Command.Start requires an Output")
	}
	run, err := c.start()
	if err != nil {
		return nil, fmt.Errorf("sandbox: %w", err)
	}
	return run, nil
}

func (c Command) start() (*Run, error) {
	if err := Host().Check(); err != nil {
		return nil, errors.New(strings.TrimPrefix(err.Error(), "sandbox: "))
	}
	for name, path := range map[string]string{"Path": c.Path, "Dir": c.Dir, "State": c.State} {
		if !filepath.IsAbs(path) {
			return nil, fmt.Errorf("the command's %s %q isn't an absolute path", name, path)
		}
	}
	if slices.ContainsFunc(slices.Concat([]string{c.Path, c.Dir}, c.Args, c.Env), func(s string) bool { return strings.ContainsRune(s, 0) }) {
		return nil, errors.New("the command, its directory, or its environment has a zero byte")
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(c.State))
	if err != nil {
		return nil, fmt.Errorf("finding where the run is recorded: %w", err)
	}
	writable, err := c.Limits.permitsWriting(dir)
	if err != nil {
		return nil, err
	}
	if writable {
		return nil, fmt.Errorf("the run can't be recorded in %s, where the command could change the record", dir)
	}
	rules, err := c.Limits.ruleset()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rules.Close() }()
	state, err := os.OpenFile(filepath.Join(dir, filepath.Base(c.State)), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, fmt.Errorf("recording the run: %w", err)
	}
	defer func() { _ = state.Close() }()
	run, err := c.launch(state, rules)
	if err != nil && !errors.Is(err, errStarted) {
		return nil, errors.Join(err, os.Remove(state.Name()))
	}
	return run, err
}

var (
	errStarted    = errors.New("the command was started and then stopped")
	errUnrecorded = errors.New("the supervisor ended before it recorded the start")
)

func (c Command) launch(state, rules *os.File) (*Run, error) {
	held, err := lock(state, supervisorLock, unix.F_WRLCK)
	if err != nil {
		return nil, err
	}
	if !held {
		return nil, errors.New("another process holds the run's record")
	}
	if _, err := state.Write(make([]byte, recordSize)); err != nil {
		return nil, fmt.Errorf("recording the run: %w", err)
	}
	rec, forget, err := mapRecord(state, unix.PROT_READ|unix.PROT_WRITE)
	if err != nil {
		return nil, err
	}
	rec.version = recordVersion
	h, err := hostOf(state)
	if err != nil {
		forget()
		return nil, err
	}
	h.grace(c.Grace)
	pidfd, err := c.supervise(rec, state, rules)
	if err == errUnrecorded {
		defer forget()
		run := finished(rec)
		run.grace, run.leave = h.grace, h.leave
		return run, nil
	}
	if err != nil {
		h.close()
		forget()
		return nil, err
	}
	run, err := follow(rec, pidfd, forget)
	if err != nil {
		err = errors.Join(errStarted, err, unix.PidfdSendSignal(pidfd, unix.SIGTERM, nil, 0))
		reap(pidfd)
		_ = unix.Close(pidfd)
		h.close()
		forget()
		return nil, err
	}
	run.grace, run.leave = h.grace, h.leave
	return run, nil
}

func mapRecord(state *os.File, access int) (*record, func(), error) {
	unlocked, err := openAgain(state)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = unlocked.Close() }()
	mapped, err := unix.Mmap(int(unlocked.Fd()), 0, recordSize, access, unix.MAP_SHARED)
	if err != nil {
		return nil, nil, fmt.Errorf("mapping the run's record: %w", err)
	}
	return (*record)(unsafe.Pointer(&mapped[0])), func() { _ = unix.Munmap(mapped) }, nil
}

func (c Command) supervise(rec *record, state, rules *os.File) (pidfd int, err error) {
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return -1, err
	}
	defer func() { _ = null.Close() }()
	started, ready, err := os.Pipe()
	if err != nil {
		return -1, err
	}
	defer func() { _ = started.Close() }()
	defer func() { _ = ready.Close() }()

	keep := make([]uintptr, 0, 5)
	defer func() {
		for _, fd := range keep {
			_ = unix.Close(int(fd))
		}
	}()
	for _, f := range []*os.File{null, c.Output, rules, state, ready} {
		fd, err := aboveStandard(f)
		if err != nil {
			return -1, fmt.Errorf("copying a descriptor: %w", err)
		}
		keep = append(keep, fd)
	}
	mem, err := newMemory(c)
	if err != nil {
		return -1, err
	}
	defer mem.release()
	l := mem.launch
	l.record = rec
	l.null, l.output, l.rules, l.state, l.ready = keep[0], keep[1], keep[2], keep[3], keep[4]
	copy(l.keep[:], slices.Sorted(slices.Values(keep)))
	if l.arguments, l.argumentsEnd, err = argumentPages(); err != nil {
		return -1, err
	}
	if err := cloneMasked(l); err != nil {
		return -1, fmt.Errorf("starting the supervisor: %w", err)
	}
	pidfd = int(l.pidfd)
	cloned(pidfd)
	for _, fd := range keep {
		_ = unix.Close(int(fd))
	}
	keep = nil
	_ = ready.Close()
	_, _ = started.Read(make([]byte, 1))
	switch word := atomic.LoadUint64(&rec.started); {
	case word&recorded != 0:
		return pidfd, nil
	case word&refused != 0:
		err = c.refusal(word)
	default:
		err = errUnrecorded
	}
	reap(pidfd)
	_ = unix.Close(pidfd)
	return -1, err
}

func cloneMasked(l *launch) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var all, before unix.Sigset_t
	for i := range all.Val {
		all.Val[i] = ^all.Val[i]
	}
	if err := unix.PthreadSigmask(unix.SIG_SETMASK, &all, &before); err != nil {
		return err
	}
	_, errno := clone(l)
	err := unix.PthreadSigmask(unix.SIG_SETMASK, &before, nil)
	if errno != 0 {
		return errno
	}
	return err
}

func aboveStandard(f *os.File) (uintptr, error) {
	conn, err := f.SyscallConn()
	if err != nil {
		return 0, err
	}
	var copied int
	var failed error
	if err := conn.Control(func(fd uintptr) { copied, failed = unix.FcntlInt(fd, unix.F_DUPFD_CLOEXEC, 3) }); err != nil {
		return 0, err
	}
	return uintptr(copied), failed
}

func (c Command) refusal(word uint64) error {
	errno := syscall.Errno(uint32(word))
	switch step := word &^ refused >> 32; step {
	case stepDirectory:
		return fmt.Errorf("entering %s: %w", c.Dir, errno)
	case stepPrivileges:
		return fmt.Errorf("giving up privileges: %w", errno)
	case stepRules:
		return fmt.Errorf("applying the file rules: %w", errno)
	case stepFilter:
		if errno == unix.EBUSY {
			return fmt.Errorf("applying the system-call filter: another program already decides this process's system calls, as a sandbox or a container may: %w", errno)
		}
		return fmt.Errorf("applying the system-call filter: %w", errno)
	case stepDescriptors:
		return fmt.Errorf("closing the host's descriptors: %w", errno)
	case stepRun:
		return fmt.Errorf("running %s: %w", c.Path, errno)
	case stepClone:
		return fmt.Errorf("starting a process: %w", errno)
	default:
		return fmt.Errorf("preparing the supervisor: %w", errno)
	}
}

func argumentPages() (from, to uintptr, err error) {
	const afterName, arguments, environmentEnd = 3, 48, 51
	stat, err := os.ReadFile("/proc/self/stat")
	if err != nil {
		return 0, 0, fmt.Errorf("finding the host's environment: %w", err)
	}
	fields := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
	if len(fields) <= environmentEnd-afterName {
		return 0, 0, errors.New("finding the host's environment: /proc/self/stat is too short")
	}
	first, firstErr := strconv.ParseUint(fields[arguments-afterName], 10, 64)
	last, lastErr := strconv.ParseUint(fields[environmentEnd-afterName], 10, 64)
	if err := errors.Join(firstErr, lastErr); err != nil {
		return 0, 0, fmt.Errorf("finding the host's environment: %w", err)
	}
	page := uintptr(os.Getpagesize())
	return uintptr(first) &^ (page - 1), (uintptr(last) + page - 1) &^ (page - 1), nil
}
