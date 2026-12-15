package toolkit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	maxTries   = 3
	maxVisited = 200_000
	nameBatch  = 1024
)

var opening = func(string) {}

var errChanged = errors.New("it changed while it was being opened; try again")

type refusal string

func (r refusal) Error() string { return string(r) }

type scope struct {
	places  *places
	closed  []spot
	spots   []spot
	root    *os.Root
	path    string
	named   string
	info    fs.FileInfo
	saved   tool.Artifacts
	writing bool
	visited int
}

type node struct {
	root   *os.Root
	path   string
	info   fs.FileInfo
	space  bool
	closed *spot
}

type found struct {
	chain   []*node
	dir     *node
	self    *node
	name    string
	path    string
	info    fs.FileInfo
	missing []string
	scope   *scope
}

func (p *places) scope(call tool.Call) (*scope, error) {
	info, err := call.Scratch.Stat(".")
	if err != nil {
		return nil, fmt.Errorf("your space can't be read: %w", cause(err))
	}
	named, err := filepath.Abs(call.Scratch.Name())
	if err != nil {
		return nil, fmt.Errorf("your space can't be found: %w", err)
	}
	path, err := filepath.EvalSymlinks(named)
	if err != nil {
		return nil, fmt.Errorf("your space is no longer at %s: %w", named, cause(err))
	}
	if at, err := os.Lstat(path); err != nil || !os.SameFile(at, info) {
		return nil, fmt.Errorf("your space is no longer at %s", named)
	}
	location := filepath.Dir(path)
	s := &scope{places: p, root: call.Scratch, path: path, named: named, info: info, saved: call.Artifacts}
	s.closed = append(spots(p.restricted), spot{path: location, info: identity(location), why: otherSpaces})
	s.spots = append(spots(p.process), s.closed...)
	return s, nil
}

func (s *scope) match(path string, info fs.FileInfo) *spot {
	for i := range s.spots {
		if s.spots[i].is(path, info) {
			return &s.spots[i]
		}
	}
	return nil
}

func (s *scope) refuse(path string, by *spot) error {
	if samePath(path, by.path) {
		return refusal(fmt.Sprintf("%s is restricted: %s", path, by.why))
	}
	return refusal(fmt.Sprintf("%s is restricted by %s: %s", path, by.path, by.why))
}

func (s *scope) absolute(path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(s.path, path)
}

func (s *scope) show(path string) string {
	if rel, err := filepath.Rel(s.path, path); err == nil && within(s.path, path) {
		return rel
	}
	return path
}

func (s *scope) start(path string) (*node, []string, error) {
	for _, space := range []string{s.path, s.named} {
		if within(space, path) {
			return &node{root: s.root, path: s.path, info: s.info, space: true}, names(path[len(space):]), nil
		}
	}
	volume := filepath.VolumeName(path)
	if runtime.GOOS == "windows" && (len(volume) != 2 || volume[1] != ':') {
		return nil, nil, refusal(fmt.Sprintf("%s isn't on a drive letter", path))
	}
	top := volume + string(filepath.Separator)
	root, err := os.OpenRoot(top)
	if err != nil {
		return nil, nil, err
	}
	info, err := root.Stat(".")
	if err != nil {
		_ = root.Close()
		return nil, nil, err
	}
	return &node{root: root, path: top, info: info, closed: s.match(top, info)}, names(path[len(volume):]), nil
}

func names(path string) []string {
	return slices.DeleteFunc(strings.FieldsFunc(path, func(r rune) bool { return r < 0x80 && os.IsPathSeparator(uint8(r)) }),
		func(name string) bool { return name == "." })
}

func (s *scope) find(ctx context.Context, path string, follow bool) (*found, error) {
	for try := 1; ; try++ {
		f, err := s.walk(ctx, path, follow)
		if err == nil || !errors.Is(err, errChanged) || try == maxTries {
			return f, err
		}
	}
}

func (s *scope) walk(ctx context.Context, path string, follow bool) (_ *found, err error) {
	f := &found{scope: s}
	defer func() {
		if err != nil {
			f.close()
		}
	}()
	restart := func(path string) ([]string, error) {
		f.close()
		first, rest, err := s.start(path)
		if err == nil {
			f.chain = []*node{first}
		}
		return rest, err
	}
	rest, err := restart(s.absolute(path))
	if err != nil {
		return nil, err
	}
	links := 0
	for len(rest) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dir, name := f.last(), rest[0]
		rest = rest[1:]
		if name == ".." {
			switch {
			case len(f.chain) > 1:
				f.pop()
			case dir.space:
				above, err := restart(filepath.Dir(s.path))
				if err != nil {
					return nil, err
				}
				rest = append(above, rest...)
			}
			continue
		}
		at := filepath.Join(dir.path, name)
		if !filepath.IsLocal(name) {
			return nil, refusal(fmt.Sprintf("%s isn't a name a file can have here", at))
		}
		info, err := dir.root.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			return f, f.lacks(append([]string{name}, rest...))
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", at, cause(err))
		}
		if info.Mode()&fs.ModeSymlink != 0 && (follow || len(rest) > 0) {
			if dir.closed != nil {
				return nil, s.refuse(at, dir.closed)
			}
			if links++; links > maxLinks {
				return nil, fmt.Errorf("%s passes through too many links", at)
			}
			target, err := dir.root.Readlink(name)
			if err != nil {
				return nil, errChanged
			}
			if !filepath.IsAbs(target) {
				rest = append(names(target), rest...)
				continue
			}
			onward, err := restart(target)
			if err != nil {
				return nil, err
			}
			rest = append(onward, rest...)
			continue
		}
		if info.IsDir() {
			child, err := s.enter(dir, name, info)
			if err != nil {
				return nil, err
			}
			f.chain = append(f.chain, child)
			continue
		}
		if closed := s.closes(dir, name, info); closed != nil {
			return nil, s.refuse(at, closed)
		}
		if len(rest) > 0 {
			return nil, fmt.Errorf("%s isn't a directory", at)
		}
		f.dir, f.name, f.path, f.info = dir, name, at, info
		return f, nil
	}
	f.self = f.last()
	f.path, f.info = f.self.path, f.self.info
	if f.self.closed != nil {
		return nil, s.refuse(f.path, f.self.closed)
	}
	if len(f.chain) > 1 {
		f.dir, f.name = f.chain[len(f.chain)-2], filepath.Base(f.path)
	}
	return f, nil
}

func (f *found) last() *node { return f.chain[len(f.chain)-1] }

func (f *found) pop() {
	if last := f.last(); last.root != f.scope.root {
		_ = last.root.Close()
	}
	f.chain = f.chain[:len(f.chain)-1]
}

func (f *found) close() {
	for len(f.chain) > 0 {
		f.pop()
	}
}

func (f *found) lacks(missing []string) error {
	f.dir = f.last()
	f.path = f.dir.path
	if f.dir.closed != nil {
		return f.scope.refuse(filepath.Join(f.path, missing[0]), f.dir.closed)
	}
	for _, name := range missing {
		f.path = filepath.Join(f.path, name)
		if name == ".." || !filepath.IsLocal(name) {
			return fmt.Errorf("%s doesn't exist", filepath.Join(f.dir.path, missing[0]))
		}
		if closed := f.scope.match(f.path, nil); closed != nil {
			return f.scope.refuse(f.path, closed)
		}
	}
	f.name, f.missing = missing[len(missing)-1], missing
	return nil
}

func (s *scope) closes(dir *node, name string, info fs.FileInfo) *spot {
	if os.SameFile(info, s.info) {
		return nil
	}
	if dir.closed != nil {
		return dir.closed
	}
	return s.match(filepath.Join(dir.path, name), info)
}

func (s *scope) enter(dir *node, name string, info fs.FileInfo) (*node, error) {
	child := &node{path: filepath.Join(dir.path, name), info: info, space: dir.space, closed: s.closes(dir, name, info)}
	if os.SameFile(info, s.info) {
		child.path, child.space = s.path, true
	}
	if child.closed != nil && !within(child.path, s.path) {
		return nil, s.refuse(child.path, child.closed)
	}
	opening(child.path)
	root, err := dir.root.OpenRoot(name + "/.")
	if err != nil {
		if now, lerr := dir.root.Lstat(name); lerr != nil || !os.SameFile(now, info) {
			return nil, errChanged
		}
		return nil, fmt.Errorf("%s: %w", child.path, cause(err))
	}
	child.root = root
	if err := s.confirm(dir, child); err != nil {
		_ = root.Close()
		return nil, err
	}
	return child, nil
}

func (s *scope) confirm(dir, child *node) error {
	opened, err := child.root.Stat(".")
	if err != nil {
		return fmt.Errorf("%s: %w", child.path, cause(err))
	}
	if !os.SameFile(opened, child.info) {
		return errChanged
	}
	if !crossesMount(dir.info, opened) {
		return nil
	}
	f, err := child.root.Open(".")
	if err != nil {
		return fmt.Errorf("%s: %w", child.path, cause(err))
	}
	defer func() { _ = f.Close() }()
	return refuseProc(f, child.path)
}

func refuseProc(f *os.File, path string) error {
	proc, err := onProc(f)
	if err != nil {
		return fmt.Errorf("%s: its filesystem can't be told: %w", path, err)
	}
	if proc {
		return refusal(fmt.Sprintf("%s is on a proc filesystem, which is restricted: %s", path, processFiles))
	}
	return nil
}

func (s *scope) open(dir *node, name string, info fs.FileInfo) (*os.File, error) {
	path := filepath.Join(dir.path, name)
	if !info.Mode().IsRegular() {
		return nil, refusal(fmt.Sprintf("%s is %s, not a regular file, so it isn't opened", path, kind(info)))
	}
	opening(path)
	f, err := dir.root.OpenFile(name, os.O_RDONLY|withoutBlocking, 0)
	if err != nil {
		if now, lerr := dir.root.Lstat(name); lerr != nil || !os.SameFile(now, info) {
			return nil, errChanged
		}
		return nil, fmt.Errorf("%s: %w", path, cause(err))
	}
	opened, err := f.Stat()
	switch {
	case err != nil:
		err = fmt.Errorf("%s: %w", path, cause(err))
	case !os.SameFile(opened, info):
		err = errChanged
	default:
		err = refuseProc(f, path)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func (s *scope) openFile(ctx context.Context, path string) (*found, *os.File, error) {
	for try := 1; ; try++ {
		found, err := s.find(ctx, path, true)
		if err != nil {
			return nil, nil, err
		}
		file, err := found.open()
		if err == nil {
			return found, file, nil
		}
		found.close()
		if !errors.Is(err, errChanged) || try == maxTries {
			return nil, nil, err
		}
	}
}

func (f *found) open() (*os.File, error) {
	switch {
	case f.info == nil:
		return nil, f.absent()
	case f.self != nil:
		return nil, fmt.Errorf("%s is a directory; fs_list lists it", f.path)
	}
	return f.scope.open(f.dir, f.name, f.info)
}

func (f *found) absent() error {
	return fmt.Errorf("%s doesn't exist", filepath.Join(f.dir.path, f.missing[0]))
}

func (s *scope) writable(dir *node) bool {
	return dir.closed == nil && (dir.space ||
		slices.ContainsFunc(s.places.write, func(w place) bool { return within(w.real, dir.path) }))
}

func (s *scope) children(ctx context.Context, dir *node, limit int) ([]string, error) {
	f, err := dir.root.Open(".")
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var all []string
	for len(all) < limit {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		batch, err := f.Readdirnames(min(nameBatch, limit-len(all)))
		all = append(all, batch...)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	slices.Sort(all)
	return all, nil
}

type entry struct {
	dir    *node
	name   string
	path   string
	info   fs.FileInfo
	closed *spot
}

var errFull = errors.New("the result is full")

func (s *scope) each(ctx context.Context, dir *node, depth int, skips *skips, visit func(entry) error) error {
	all, err := s.children(ctx, dir, maxVisited-s.visited+1)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		skips.unreadable++
		return nil
	}
	for _, name := range all {
		if err := ctx.Err(); err != nil {
			return err
		}
		if s.visited == maxVisited {
			skips.unvisited = true
			return errFull
		}
		s.visited++
		info, err := dir.root.Lstat(name)
		if err != nil {
			skips.unreadable++
			continue
		}
		e := entry{dir: dir, name: name, path: filepath.Join(dir.path, name), info: info, closed: s.closes(dir, name, info)}
		if err := visit(e); err != nil {
			return err
		}
		if !info.IsDir() || e.closed != nil || depth == 1 {
			continue
		}
		child, err := s.enter(dir, name, info)
		if err != nil {
			skips.add(err)
			continue
		}
		err = s.each(ctx, child, depth-1, skips, visit)
		_ = child.root.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func cause(err error) error {
	if e, ok := errors.AsType[*fs.PathError](err); ok {
		return e.Err
	}
	if e, ok := errors.AsType[*os.LinkError](err); ok {
		return e.Err
	}
	return err
}

func kind(info fs.FileInfo) string {
	switch mode := info.Mode(); {
	case mode.IsRegular():
		return "a file"
	case mode.IsDir():
		return "a directory"
	case mode&fs.ModeSymlink != 0:
		return "a link"
	case mode&fs.ModeNamedPipe != 0:
		return "a named pipe"
	case mode&fs.ModeSocket != 0:
		return "a socket"
	case mode&fs.ModeDevice != 0:
		return "a device"
	default:
		return "a special file"
	}
}
