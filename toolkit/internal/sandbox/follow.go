//go:build linux && (amd64 || arm64)

package sandbox

import (
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
)

const (
	brief      = 100 * time.Microsecond
	startGrace = 5 * time.Second
	exitedWell = 1
)

func follow(rec *record, supervisor int, forget func()) (*Run, error) {
	command, err := unix.PidfdOpen(int(uint32(atomic.LoadUint64(&rec.started))), 0)
	if err != nil && (err != unix.ESRCH || atomic.LoadUint64(&rec.exited) == 0 && !ended(supervisor)) {
		return nil, fmt.Errorf("following the command: %w", err)
	}
	if err == nil && atomic.LoadUint64(&rec.exited) != 0 {
		_ = unix.Close(command)
		command = -1
	}
	var mu sync.Mutex
	open := true
	r := &Run{exited: make(chan struct{}), ended: make(chan struct{})}
	r.signal = func() error {
		mu.Lock()
		defer mu.Unlock()
		if !open {
			return nil
		}
		if err := unix.PidfdSendSignal(supervisor, unix.SIGTERM, nil, 0); err != nil && err != unix.ESRCH {
			return fmt.Errorf("sandbox: stopping the command: %w", err)
		}
		return nil
	}
	go func() {
		if command >= 0 {
			await(command, supervisor)
			_ = unix.Close(command)
		}
		for !ended(supervisor) && atomic.LoadUint64(&rec.exited) == 0 {
			time.Sleep(brief)
		}
		r.settle(rec)
		close(r.exited)
		await(supervisor)
		reap(supervisor)
		r.finish(rec)
		mu.Lock()
		open = false
		_ = unix.Close(supervisor)
		mu.Unlock()
		forget()
		close(r.ended)
	}()
	return r, nil
}

func (r *Run) settle(rec *record) {
	word := atomic.LoadUint64(&rec.exited)
	switch {
	case word == 0:
		r.lost = true
	case word&^(recorded|abandoned)>>32 == exitedWell:
		r.result = Result{Code: int(uint32(word)), Unattended: word&abandoned != 0}
	default:
		r.result = Result{Code: -1, Signal: int(uint32(word)), Unattended: word&abandoned != 0}
	}
}

func (r *Run) finish(rec *record) {
	word := atomic.LoadUint64(&rec.complete)
	r.left, r.unattended = word == 0, word&abandoned != 0
}

func await(pidfds ...int) {
	polled := make([]unix.PollFd, len(pidfds))
	for i, fd := range pidfds {
		polled[i] = unix.PollFd{Fd: int32(fd), Events: unix.POLLIN}
	}
	for {
		if n, err := unix.Poll(polled, -1); n > 0 || err != nil && err != unix.EINTR {
			return
		}
	}
}

func ended(pidfd int) bool {
	n, _ := unix.Poll([]unix.PollFd{{Fd: int32(pidfd), Events: unix.POLLIN}}, 0)
	return n > 0
}

func reap(pidfd int) {
	for unix.Waitid(unix.P_PIDFD, pidfd, nil, unix.WEXITED|unix.WALL, nil) == unix.EINTR {
		continue
	}
}

// Attach makes this process a host of the run that state records, whichever process started it, while the
// command runs or after, and beside any other host. It starts nothing. The Run does what the first one
// does. Attach leaves Grace as it was. It fails with fs.ErrNotExist when state isn't there, or goes as its
// last host leaves, and fails when state isn't a run's record. A run whose supervisor was killed, or that
// was cut short before its command started, is returned, and its Wait and Stop fail with ErrLost.
func Attach(state string) (*Run, error) {
	run, err := attach(state)
	if err != nil {
		return nil, fmt.Errorf("sandbox: %w", err)
	}
	return run, nil
}

func attach(state string) (_ *Run, err error) {
	foreign := fmt.Errorf("%s isn't the record of a run", state)
	if info, err := os.Lstat(state); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() || info.Size() != 0 && info.Size() != recordSize {
		return nil, foreign
	}
	f, err := os.OpenFile(state, os.O_RDWR|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = f.Close()
		}
	}()
	deadline := time.Now().Add(startGrace)
	for {
		held, err := lock(f, hostLock, unix.F_RDLCK)
		if err != nil {
			return nil, err
		}
		if held {
			break
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("the run in %s is still being ended by another process", state)
		}
		time.Sleep(brief)
	}
	var now unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &now); err != nil {
		return nil, err
	}
	if now.Nlink == 0 {
		return nil, &os.PathError{Op: "attach", Path: state, Err: os.ErrNotExist}
	}
	for ; ; time.Sleep(brief) {
		running, err := supervised(f)
		if err != nil {
			return nil, err
		}
		run, err := attachNow(f, running)
		if err != nil {
			return nil, err
		}
		if run != nil {
			return run, run.hostedThrough(f)
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("the run in %s is still being started by another process", state)
		}
	}
}

func (r *Run) hostedThrough(f *os.File) error {
	if info, err := f.Stat(); err != nil {
		return err
	} else if info.Size() < recordSize {
		if err := f.Truncate(recordSize); err != nil {
			return err
		}
	}
	h, err := newHost(f)
	if err != nil {
		return err
	}
	r.grace, r.leave = h.grace, h.leave
	return nil
}

func attachNow(f *os.File, running bool) (*Run, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() < recordSize {
		if running {
			return nil, nil
		}
		return finished(&record{}), nil
	}
	rec, forget, err := mapRecord(f, unix.PROT_READ)
	if err != nil {
		return nil, err
	}
	started := atomic.LoadUint64(&rec.started)
	switch {
	case started != 0 && atomic.LoadUint64(&rec.version) != recordVersion:
		forget()
		return nil, fmt.Errorf("%s isn't the record of a run", f.Name())
	case !running || started&refused != 0:
		defer forget()
		return finished(rec), nil
	case started == 0:
		forget()
		return nil, nil
	}
	supervisor, err := unix.PidfdOpen(int(atomic.LoadUint64(&rec.supervisor)), 0)
	if err == unix.ESRCH {
		defer forget()
		return finished(rec), nil
	}
	if err != nil {
		forget()
		return nil, fmt.Errorf("following the supervisor: %w", err)
	}
	if still, err := supervised(f); err != nil || !still {
		_ = unix.Close(supervisor)
		defer forget()
		return finished(rec), err
	}
	run, err := follow(rec, supervisor, forget)
	if err != nil {
		_ = unix.Close(supervisor)
		forget()
		return nil, err
	}
	return run, nil
}

func finished(rec *record) *Run {
	r := &Run{exited: make(chan struct{}), ended: make(chan struct{}), signal: func() error { return nil }}
	r.settle(rec)
	r.finish(rec)
	close(r.exited)
	close(r.ended)
	return r
}
