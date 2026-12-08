//go:build darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd

package jsonl

import (
	"context"
	"errors"
	"os"
	"syscall"
)

const lockSupported = true

func lock(ctx context.Context, f *os.File, exclusive bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if locked, err := tryLock(f, exclusive); err != nil || locked {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- flock(f, lockMode(exclusive)) }()
	select {
	case err := <-done:
		return errors.Join(err, ctx.Err())
	case <-ctx.Done():
		return ctx.Err()
	}
}

func tryLock(f *os.File, exclusive bool) (bool, error) {
	err := flock(f, lockMode(exclusive)|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return false, nil
	}
	return err == nil, err
}

func unlock(f *os.File) error { return flock(f, syscall.LOCK_UN) }

func lockMode(exclusive bool) int {
	if exclusive {
		return syscall.LOCK_EX
	}
	return syscall.LOCK_SH
}

func flock(f *os.File, how int) error {
	conn, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var locked error
	err = conn.Control(func(fd uintptr) {
		for {
			if locked = syscall.Flock(int(fd), how); locked != syscall.EINTR {
				return
			}
		}
	})
	if err != nil {
		return err
	}
	if locked != nil {
		return &os.PathError{Op: "flock", Path: f.Name(), Err: locked}
	}
	return nil
}
