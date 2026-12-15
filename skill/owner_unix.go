//go:build unix

package skill

import (
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

const checksOwners = true

func private(path string, info fs.FileInfo) error {
	if stat, ok := info.Sys().(*syscall.Stat_t); !ok || int(stat.Uid) != os.Geteuid() {
		return fmt.Errorf("%s doesn't belong to the current user, %d", path, os.Geteuid())
	}
	if mode := info.Mode().Perm(); mode&0o022 != 0 {
		return fmt.Errorf("%s has mode %#o, so other users can write to it; run chmod go-w on it", path, mode)
	}
	return nil
}
