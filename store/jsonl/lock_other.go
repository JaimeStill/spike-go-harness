//go:build !(darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd)

package jsonl

import (
	"context"
	"errors"
	"os"
)

const lockSupported = false

func lock(context.Context, *os.File, bool) error { return errors.ErrUnsupported }

func tryLock(*os.File, bool) (bool, error) { return false, errors.ErrUnsupported }

func unlock(*os.File) error { return errors.ErrUnsupported }
