package toolkit

import (
	"io/fs"
	"os"
	"syscall"
)

const procMagic = 0x9fa0

func crossesMount(from, to fs.FileInfo) bool {
	a, aok := from.Sys().(*syscall.Stat_t)
	b, bok := to.Sys().(*syscall.Stat_t)
	return !aok || !bok || a.Dev != b.Dev
}

func ownedByUser(info fs.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Geteuid()
}

func onProc(f *os.File) (bool, error) {
	conn, err := f.SyscallConn()
	if err != nil {
		return false, err
	}
	var stat syscall.Statfs_t
	var failed error
	if err := conn.Control(func(fd uintptr) {
		for {
			failed = syscall.Fstatfs(int(fd), &stat)
			if failed != syscall.EINTR {
				return
			}
		}
	}); err != nil {
		return false, err
	}
	return int64(stat.Type) == procMagic, failed
}
