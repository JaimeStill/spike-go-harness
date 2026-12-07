package live

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

func lockAppend(path string, use func(*os.File) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return lock(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, syscall.LOCK_EX, use)
}

func lock(path string, flags, how int, use func(*os.File) error) (err error) {
	f, err := os.OpenFile(path, flags, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	for {
		err := syscall.Flock(int(f.Fd()), how)
		if err == nil {
			return use(f)
		}
		if !errors.Is(err, syscall.EINTR) {
			return fmt.Errorf("lock %s: %w", path, err)
		}
	}
}

func readLines[T any](f *os.File) ([]T, error) {
	text, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	var out []T
	for n := 1; len(text) > 0; n++ {
		line, rest, whole := bytes.Cut(text, []byte("\n"))
		if !whole {
			return nil, fmt.Errorf("%s line %d is cut short", f.Name(), n)
		}
		var v T
		if err := json.Unmarshal(line, &v, json.RejectUnknownMembers(true)); err != nil {
			return nil, fmt.Errorf("%s line %d: %v", f.Name(), n, err)
		}
		out, text = append(out, v), rest
	}
	return out, nil
}

func writeLine(f *os.File, v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		return err
	}
	return f.Sync()
}
