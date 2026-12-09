//go:build linux && (amd64 || arm64)

package sandbox

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
)

const (
	supervisorLock = 0
	hostLock       = 1
)

type host struct {
	mu     sync.Mutex
	state  *os.File
	rec    *record
	forget func()
}

func newHost(state *os.File) (*host, error) {
	rec, forget, err := mapRecord(state, unix.PROT_READ|unix.PROT_WRITE)
	if err != nil {
		return nil, err
	}
	return &host{state: state, rec: rec, forget: forget}, nil
}

func openAgain(state *os.File) (*os.File, error) {
	again, err := os.OpenFile(fmt.Sprintf("/proc/self/fd/%d", state.Fd()), os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("opening the run's record again: %w", err)
	}
	return again, nil
}

func hostOf(state *os.File) (*host, error) {
	again, err := openAgain(state)
	if err != nil {
		return nil, err
	}
	held, err := lock(again, hostLock, unix.F_RDLCK)
	if err == nil && !held {
		err = errors.New("another process holds the run's record")
	}
	var h *host
	if err == nil {
		h, err = newHost(again)
	}
	if err != nil {
		_ = again.Close()
		return nil, err
	}
	return h, nil
}

func (h *host) close() { _, _ = h.leave(func() error { return nil }) }

func (h *host) grace(d time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.state == nil {
		return
	}
	until := uint64(monotonic() + max(d, 0))
	if until < atomic.LoadUint64(&h.rec.until) && h.accompanied() {
		return
	}
	atomic.StoreUint64(&h.rec.until, until)
}

func (h *host) accompanied() bool {
	query := unix.Flock_t{Type: unix.F_WRLCK, Start: hostLock, Len: 1}
	err := unix.FcntlFlock(h.state.Fd(), unix.F_OFD_GETLK, &query)
	return err == nil && query.Type != unix.F_UNLCK
}

func (h *host) leave(whenLast func() error) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.state == nil {
		return false, nil
	}
	defer func() {
		h.forget()
		_ = h.state.Close()
		h.state = nil
	}()
	if _, err := lock(h.state, hostLock, unix.F_UNLCK); err != nil {
		return false, err
	}
	last, err := lock(h.state, hostLock, unix.F_WRLCK)
	if err != nil || !last {
		return false, err
	}
	return true, whenLast()
}

func monotonic() time.Duration {
	var now unix.Timespec
	_ = unix.ClockGettime(unix.CLOCK_MONOTONIC, &now)
	return time.Duration(now.Nano())
}

func lock(f *os.File, at int64, kind int16) (bool, error) {
	err := unix.FcntlFlock(f.Fd(), unix.F_OFD_SETLK, &unix.Flock_t{Type: kind, Start: at, Len: 1})
	if err == unix.EAGAIN || err == unix.EACCES {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("locking the run's record: %w", err)
	}
	return true, nil
}

func supervised(f *os.File) (bool, error) {
	query := unix.Flock_t{Type: unix.F_RDLCK, Start: supervisorLock, Len: 1}
	if err := unix.FcntlFlock(f.Fd(), unix.F_OFD_GETLK, &query); err != nil {
		return false, fmt.Errorf("reading whether the command runs: %w", err)
	}
	return query.Type != unix.F_UNLCK, nil
}
