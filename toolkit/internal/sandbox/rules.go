//go:build linux && (amd64 || arm64)

package sandbox

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	readFile    = unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_EXECUTE
	changeFile  = readFile | unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_TRUNCATE
	useDevice   = changeFile | unix.LANDLOCK_ACCESS_FS_IOCTL_DEV
	readTree    = readFile | unix.LANDLOCK_ACCESS_FS_READ_DIR
	changeNames = unix.LANDLOCK_ACCESS_FS_MAKE_REG | unix.LANDLOCK_ACCESS_FS_MAKE_DIR | unix.LANDLOCK_ACCESS_FS_MAKE_SYM |
		unix.LANDLOCK_ACCESS_FS_MAKE_FIFO | unix.LANDLOCK_ACCESS_FS_MAKE_SOCK | unix.LANDLOCK_ACCESS_FS_REFER |
		unix.LANDLOCK_ACCESS_FS_REMOVE_FILE | unix.LANDLOCK_ACCESS_FS_REMOVE_DIR
	changeTree = readTree | changeFile | changeNames
	everyRight = changeTree | useDevice | unix.LANDLOCK_ACCESS_FS_MAKE_CHAR | unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK
)

var devices = []string{"/dev/null", "/dev/zero", "/dev/full", "/dev/random", "/dev/urandom"}

type walk struct {
	closed []Place
	grant  func(*os.File, uint64) error
	fixed  []string
}

func (l Limits) everyClosed(mounts []mount) []Place {
	var all []Place
	for _, c := range l.Closed {
		for _, path := range everywhere(c.Path, mounts) {
			all = append(all, Place{Path: path, Info: c.Info})
		}
	}
	return all
}

func (l Limits) apply(grant func(*os.File, uint64) error) (fixed []string, err error) {
	mounts, err := readMounts()
	if err != nil {
		return nil, err
	}
	w := &walk{closed: l.everyClosed(mounts), grant: grant}
	top, err := openBelow(nil, "/")
	if err != nil {
		return nil, fmt.Errorf("opening the top directory: %w", err)
	}
	defer func() { _ = top.Close() }()
	if err := grant(top, unix.LANDLOCK_ACCESS_FS_READ_DIR); err != nil {
		return nil, err
	}
	if err := w.tree(top, "/", false); err != nil {
		return nil, err
	}
	if err := w.at("/dev/shm", false); err != nil {
		return nil, err
	}
	for _, path := range l.Write {
		if err := w.at(path, true); err != nil {
			return nil, err
		}
	}
	if l.Space != "" {
		if err := w.space(l.Space); err != nil {
			return nil, err
		}
	}
	for _, path := range devices {
		if err := w.with(nil, path, func(f *os.File, _ fs.FileInfo) error { return grant(f, useDevice) }); err != nil {
			return nil, err
		}
	}
	slices.Sort(w.fixed)
	return slices.Compact(w.fixed), nil
}

func (w *walk) at(path string, write bool) error {
	return w.with(nil, path, func(f *os.File, info fs.FileInfo) error { return w.visit(f, path, info, write) })
}

func (w *walk) space(path string) error {
	return w.with(nil, path, func(f *os.File, info fs.FileInfo) error {
		all := w.closed
		defer func() { w.closed = all }()
		w.closed = slices.DeleteFunc(slices.Clone(all), func(c Place) bool {
			return within(c.Path, path) || os.SameFile(c.Info, info)
		})
		return w.visit(f, path, info, true)
	})
}

func (w *walk) visit(f *os.File, path string, info fs.FileInfo, write bool) error {
	if path == "/dev" || info.Mode()&fs.ModeSymlink != 0 {
		return nil
	}
	holds := false
	for _, c := range w.closed {
		if within(c.Path, path) || os.SameFile(c.Info, info) {
			return nil
		}
		holds = holds || within(path, c.Path)
	}
	switch {
	case !info.IsDir() && write:
		return w.grant(f, changeFile)
	case !info.IsDir():
		return w.grant(f, readFile)
	case holds || path == "/":
		return w.tree(f, path, write)
	case write:
		return w.grant(f, changeTree)
	default:
		return w.grant(f, readTree)
	}
}

func (w *walk) tree(dir *os.File, path string, write bool) error {
	if write {
		w.fixed = append(w.fixed, path)
	}
	names, err := w.names(dir, path)
	if err != nil {
		return err
	}
	for _, name := range names {
		at := filepath.Join(path, name)
		if err := w.with(dir, name, func(f *os.File, info fs.FileInfo) error { return w.visit(f, at, info, write) }); err != nil {
			return err
		}
	}
	return nil
}

func (w *walk) names(dir *os.File, path string) ([]string, error) {
	var names []string
	for _, c := range w.closed {
		if c.Path != path && within(path, c.Path) {
			next, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(c.Path, path), "/"), "/")
			names = append(names, next)
		}
	}
	fd, err := unix.Openat2(int(dir.Fd()), ".", &unix.OpenHow{Flags: unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC})
	if err == nil {
		f := os.NewFile(uintptr(fd), path)
		defer func() { _ = f.Close() }()
		listed, _ := f.Readdirnames(-1)
		names = append(names, listed...)
	} else if !outOfReach(err) {
		return nil, fmt.Errorf("listing %s: %w", path, err)
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

func (w *walk) with(dir *os.File, path string, do func(*os.File, fs.FileInfo) error) error {
	f, err := openBelow(dir, path)
	if outOfReach(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("opening %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil
	}
	return do(f, info)
}

func openBelow(dir *os.File, path string) (*os.File, error) {
	from := unix.AT_FDCWD
	if dir != nil {
		from = int(dir.Fd())
	}
	how := &unix.OpenHow{Flags: unix.O_PATH | unix.O_NOFOLLOW | unix.O_CLOEXEC, Resolve: unix.RESOLVE_NO_SYMLINKS}
	for {
		fd, err := unix.Openat2(from, path, how)
		if err == nil {
			return os.NewFile(uintptr(fd), path), nil
		}
		if err != unix.EINTR && err != unix.EAGAIN {
			return nil, err
		}
	}
}

func outOfReach(err error) bool {
	if err == nil {
		return false
	}
	return !slices.ContainsFunc([]error{unix.EMFILE, unix.ENFILE, unix.ENOMEM, unix.ENOSYS, unix.EPERM},
		func(e error) bool { return errors.Is(err, e) })
}

// Fixed returns the directories in Write and Space whose entries a command can't create, delete, or rename,
// because a Closed place is below them and the kernel grants those rights only to a whole tree. A command
// can still change the files that were there when it started, and work freely in every other directory.
func (l Limits) Fixed() ([]string, error) {
	fixed, err := l.apply(func(*os.File, uint64) error { return nil })
	if err != nil {
		return nil, fmt.Errorf("sandbox: %w", err)
	}
	return fixed, nil
}

func (l Limits) ruleset() (*os.File, error) {
	attr := unix.LandlockRulesetAttr{
		Handled_access_fs: everyRight,
		Scoped:            unix.LANDLOCK_SCOPE_SIGNAL | unix.LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET,
	}
	fd, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&attr)), unsafe.Offsetof(attr.Quiet_access_fs), 0)
	if errno != 0 {
		return nil, fmt.Errorf("making the file rules: %w", errno)
	}
	rules := os.NewFile(fd, "file rules")
	_, err := l.apply(func(f *os.File, access uint64) error {
		beneath := unix.LandlockPathBeneathAttr{Allowed_access: access, Parent_fd: int32(f.Fd())}
		_, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, rules.Fd(), unix.LANDLOCK_RULE_PATH_BENEATH, uintptr(unsafe.Pointer(&beneath)), 0, 0, 0)
		if errno != 0 {
			return fmt.Errorf("adding a file rule for %s: %w", f.Name(), errno)
		}
		return nil
	})
	if err != nil {
		_ = rules.Close()
		return nil, err
	}
	return rules, nil
}

func (l Limits) permitsWriting(dir string) (bool, error) {
	mounts, err := readMounts()
	if err != nil {
		return false, err
	}
	closed := l.everyClosed(mounts)
	for _, path := range everywhere(dir, mounts) {
		holds := func(w string) bool { return within(w, path) }
		if l.Space != "" && holds(l.Space) {
			return true, nil
		}
		if slices.ContainsFunc(l.Write, holds) && !slices.ContainsFunc(closed, func(c Place) bool { return holds(c.Path) }) {
			return true, nil
		}
	}
	return false, nil
}
