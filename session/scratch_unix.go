//go:build unix

package session

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

var ownerOf = statOwner

func statOwner(info fs.FileInfo) int {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return -1
	}
	return int(stat.Uid)
}

func openDefault(program string, create bool) (*os.Root, error) {
	home, err := openHome()
	if err != nil {
		return nil, fmt.Errorf("%w; set HOME to a directory that exists, or set Sessions.ScratchDir", err)
	}
	defer func() { _ = home.Close() }()
	if err := checkHolds(home); err != nil {
		return nil, err
	}
	agent, err := openChecked(home, "agent", create, checkHolds)
	if err != nil {
		return nil, err
	}
	defer func() { _ = agent.Close() }()
	return openChecked(agent, program, create, checkPrivate)
}

func openHome() (*os.Root, error) {
	path, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("finding the home directory: %w", err)
	}
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("the home directory %q isn't an absolute path", path)
	}
	home, err := os.OpenRoot(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("the home directory %s doesn't exist", path)
	}
	return home, err
}

func checkHolds(dir *os.Root) error {
	info, err := dir.Stat(".")
	if err != nil {
		return err
	}
	if owner := ownerOf(info); owner != os.Geteuid() && owner != 0 {
		return fmt.Errorf("%s belongs to user %d, neither the current user, %d, nor root; set Sessions.ScratchDir", dir.Name(), owner, os.Geteuid())
	}
	if mode := info.Mode(); mode.Perm()&0o022 != 0 && mode&fs.ModeSticky == 0 {
		return fmt.Errorf("%s has mode %#o, so other users could replace what it holds; run chmod go-w on it, or set Sessions.ScratchDir", dir.Name(), mode.Perm())
	}
	return nil
}

func checkPrivate(dir *os.Root) error {
	if err := checkOwned(dir); err != nil {
		return err
	}
	info, err := dir.Stat(".")
	if err != nil {
		return err
	}
	if mode := info.Mode().Perm(); mode&0o077 != 0 {
		return fmt.Errorf("%s has mode %#o, open to other users; run chmod go= on it, or set Sessions.ScratchDir", dir.Name(), mode)
	}
	return nil
}

func checkOwned(dir *os.Root) error {
	info, err := dir.Stat(".")
	if err != nil {
		return err
	}
	if owner := ownerOf(info); owner != os.Geteuid() {
		return fmt.Errorf("%s belongs to user %d, not the current user, %d; remove it, or set Sessions.ScratchDir", dir.Name(), owner, os.Geteuid())
	}
	return nil
}
