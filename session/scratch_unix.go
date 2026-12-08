//go:build unix

package session

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

var currentUser = os.Geteuid

func openPrivate(create bool) (*os.Root, error) {
	temp, err := os.OpenRoot(os.TempDir())
	if err != nil {
		return nil, err
	}
	defer func() { _ = temp.Close() }()
	name := fmt.Sprintf("spike-go-harness-%d", os.Geteuid())
	root, err := openDirectory(temp, name, create)
	if err != nil {
		return nil, err
	}
	if err := checkPrivate(root); err != nil {
		_ = root.Close()
		return nil, fmt.Errorf("%s %w; remove it, or set Sessions.ScratchDir", filepath.Join(temp.Name(), name), err)
	}
	return root, nil
}

func checkPrivate(root *os.Root) error {
	info, err := root.Stat(".")
	if err != nil {
		return err
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); !ok || int(stat.Uid) != currentUser() {
		return fmt.Errorf("doesn't belong to the current user, %d", currentUser())
	}
	if mode := info.Mode().Perm(); mode&0o077 != 0 {
		return fmt.Errorf("has mode %#o, open to other users", mode)
	}
	return nil
}
