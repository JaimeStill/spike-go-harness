package skill

import (
	"bufio"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	noVendor      = "_"
	copyingPrefix = ".copying-"
	asidePrefix   = ".aside-"
	versionPrefix = ".version-"

	keepUnused  = 30 * 24 * time.Hour
	keepDamaged = 24 * time.Hour
	sweepEvery  = 24 * time.Hour
	copyingLate = time.Hour
)

var digestName = regexp.MustCompile(`^[0-9a-f]{64}$`)

type cache struct {
	path string
	err  error

	mu    sync.Mutex
	swept time.Time
}

func newCache(program, given string) (*cache, error) {
	if given != "" {
		if !filepath.IsAbs(given) {
			return nil, fmt.Errorf("skill: Cache is %q, which isn't an absolute path", given)
		}
		return &cache{path: filepath.Clean(given)}, nil
	}
	if !checksOwners {
		return &cache{err: fmt.Errorf("%w: the owner of the user's cache directory can't be checked here; set Options.Cache", errors.ErrUnsupported)}, nil
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return &cache{err: fmt.Errorf("finding the user's cache directory: %w; set Options.Cache", err)}, nil
	}
	return &cache{path: filepath.Join(dir, program, "skills")}, nil
}

func (c *cache) open(create bool) (*os.Root, error) {
	if c.err != nil {
		return nil, c.err
	}
	if create {
		if err := os.MkdirAll(c.path, 0o700); err != nil {
			return nil, err
		}
	}
	real, err := filepath.EvalSymlinks(c.path)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(real)
	if err != nil {
		return nil, err
	}
	info, err := root.Stat(".")
	if err == nil {
		err = private(real, info)
	}
	if err != nil {
		_ = root.Close()
		return nil, err
	}
	return root, nil
}

type shelf struct{ *os.Root }

func (k known) shelf() string { return path.Join(cmp.Or(k.vendor, noVendor), k.source, k.name) }

func (c *cache) shelf(k known, create bool) (shelf, error) {
	root, err := c.open(create)
	if err != nil {
		return shelf{}, err
	}
	defer func() { _ = root.Close() }()
	if create {
		if err := root.MkdirAll(filepath.FromSlash(k.shelf()), 0o700); err != nil {
			return shelf{}, err
		}
	}
	return openShelf(root, k.shelf())
}

func openShelf(root *os.Root, at string) (shelf, error) {
	for dir := at; dir != "."; dir = path.Dir(dir) {
		info, err := root.Lstat(filepath.FromSlash(dir))
		if err != nil {
			return shelf{}, err
		}
		if err := privateDirectory(filepath.Join(root.Name(), dir), info); err != nil {
			return shelf{}, err
		}
	}
	opened, err := root.OpenRoot(filepath.FromSlash(at))
	return shelf{opened}, err
}

func privateDirectory(path string, info fs.FileInfo) error {
	if !info.IsDir() {
		return fmt.Errorf("%s isn't a directory", path)
	}
	return private(path, info)
}

func (s shelf) touch(name string) error {
	now := time.Now()
	return s.Chtimes(name, now, now)
}

func (s shelf) unused(name string) bool {
	info, err := s.Lstat(name)
	return err == nil && time.Since(info.ModTime()) > keepUnused
}

func (s shelf) use(ctx context.Context, digest string) error {
	if _, err := s.Lstat(digest); err != nil {
		return err
	}
	_ = s.touch(digest)
	err := s.check(ctx, digest, digest)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	s.aside(digest, keepDamaged, func(moved string) bool { return s.check(ctx, moved, digest) != nil })
	return err
}

func (s shelf) check(ctx context.Context, name, digest string) error {
	_, got, err := s.inspect(ctx, name)
	if err == nil && got != digest {
		err = fmt.Errorf("the copy %s is damaged", filepath.Join(s.Name(), name))
	}
	return err
}

func (s shelf) inspect(ctx context.Context, name string) (names []string, got string, err error) {
	info, err := s.Lstat(name)
	if err != nil {
		return nil, "", err
	}
	if err := privateDirectory(filepath.Join(s.Name(), name), info); err != nil {
		return nil, "", err
	}
	dir, err := s.OpenRoot(name)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = dir.Close() }()
	files := bounded{ctx, dir.FS()}
	err = fs.WalkDir(files, ".", func(name string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		at := filepath.Join(dir.Name(), name)
		switch {
		case info.IsDir():
			return private(at, info)
		case !info.Mode().IsRegular():
			return fmt.Errorf("%s is neither a directory nor a regular file", at)
		}
		names = append(names, name)
		return errors.Join(private(at, info), runnable(files, name, at, info))
	})
	if err != nil {
		return nil, "", err
	}
	slices.Sort(names)
	got, err = digest(files, names)
	return names, got, err
}

func runnable(files fs.FS, name, at string, info fs.FileInfo) error {
	if !checksOwners || info.Mode()&0o100 != 0 {
		return nil
	}
	f, err := files.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	script, err := isScript(bufio.NewReader(f))
	if err == nil && script {
		err = fmt.Errorf("%s is a script that can't be executed", at)
	}
	return err
}

func isScript(r *bufio.Reader) (bool, error) {
	start, err := r.Peek(2)
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return string(start) == "#!", err
}

func (s shelf) aside(name string, keep time.Duration, confirm func(moved string) bool) {
	moved := stamped(asidePrefix, time.Now().Add(keep))
	if s.Rename(name, moved) != nil {
		return
	}
	if !confirm(moved) && s.Rename(moved, name) == nil {
		return
	}
	if keep == 0 {
		_ = s.RemoveAll(moved)
	}
}

func stamped(prefix string, until time.Time) string {
	return prefix + strconv.FormatInt(until.Unix(), 10) + "-" + rand.Text()
}

func stampOf(name string) (time.Time, bool) {
	rest, copying := strings.CutPrefix(name, copyingPrefix)
	if !copying {
		var aside bool
		if rest, aside = strings.CutPrefix(name, asidePrefix); !aside {
			return time.Time{}, false
		}
	}
	seconds, _, _ := strings.Cut(rest, "-")
	until, err := strconv.ParseInt(seconds, 10, 64)
	return time.Unix(until, 0), err == nil
}

func (s shelf) copy(ctx context.Context, files fs.FS, names []string, want string, until time.Time) (string, error) {
	temp := stamped(copyingPrefix, until.Add(copyingLate))
	if err := s.Mkdir(temp, 0o700); err != nil {
		return "", err
	}
	defer func() { _ = s.RemoveAll(temp) }()
	if err := s.fill(ctx, temp, bounded{ctx, files}, names); err != nil {
		return "", err
	}
	written, got, err := s.inspect(ctx, temp)
	switch {
	case err != nil:
		return "", err
	case !slices.Equal(written, names):
		return "", errors.New("this file system can't keep the names of the skill's files apart, or as they are")
	case want != "" && got != want:
		return "", errors.New("the skill changed while it was copied")
	}
	if err := s.touch(temp); err != nil {
		return "", err
	}
	if time.Now().Round(0).After(until) {
		return "", errors.New("the copy took too long")
	}
	err = s.Rename(temp, got)
	if err == nil {
		return got, nil
	}
	if s.use(ctx, got) == nil {
		return got, nil
	}
	return got, s.Rename(temp, got)
}

func (s shelf) fill(ctx context.Context, name string, files fs.FS, names []string) error {
	dir, err := s.OpenRoot(name)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	for _, name := range names {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		local, err := filepath.Localize(name)
		if err != nil {
			return fault(name, errors.New("no file can have this name here"))
		}
		if err := dir.MkdirAll(filepath.Dir(local), 0o700); err != nil {
			return fault(name, err)
		}
		if err := copyFile(dir, local, files, name); err != nil {
			return fault(name, err)
		}
	}
	return nil
}

func copyFile(dir *os.Root, local string, files fs.FS, name string) error {
	from, err := files.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = from.Close() }()
	r := bufio.NewReader(from)
	script, err := isScript(r)
	if err != nil {
		return err
	}
	mode := fs.FileMode(0o600)
	if script {
		mode = 0o700
	}
	to, err := dir.OpenFile(local, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(to, r)
	return errors.Join(err, to.Close())
}

func versionName(version string) string {
	sum := sha256.Sum256([]byte(version))
	return versionPrefix + hex.EncodeToString(sum[:])
}

func (s shelf) record(version, digest string) error {
	name := versionName(version)
	if s.read(name) == digest {
		return nil
	}
	temp := stamped(copyingPrefix, time.Now().Add(copyingLate))
	err := s.WriteFile(temp, []byte(digest), 0o600)
	if err == nil {
		err = s.Rename(temp, name)
	}
	if err != nil {
		_ = s.Remove(temp)
	}
	return err
}

func (s shelf) read(name string) string {
	raw, err := s.ReadFile(name)
	if err != nil || !digestName.Match(raw) {
		return ""
	}
	return string(raw)
}

func (s shelf) digestOf(version string) string {
	if digest := s.read(versionName(version)); digest != "" {
		return digest
	}
	if digestName.MatchString(version) {
		return version
	}
	return ""
}

func (c *cache) refresh(k known, version string) {
	s, err := c.shelf(k, false)
	if err != nil {
		return
	}
	defer func() { _ = s.Close() }()
	if digest := s.digestOf(version); digest != "" {
		_ = s.touch(digest)
	}
}

func (c *cache) sweep(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.swept.IsZero() && time.Since(c.swept) < sweepEvery {
		return
	}
	root, err := c.open(false)
	if err != nil {
		return
	}
	defer func() { _ = root.Close() }()
	c.swept = time.Now()
	for _, vendor := range directories(root, ".") {
		if vendor != noVendor && checkName(vendor) != nil {
			continue
		}
		for _, source := range directories(root, vendor) {
			for _, name := range directories(root, path.Join(vendor, source)) {
				if ctx.Err() != nil {
					return
				}
				if checkName(source) != nil || checkSkillName(name) != nil {
					continue
				}
				if s, err := openShelf(root, path.Join(vendor, source, name)); err == nil {
					s.sweep()
					_ = s.Close()
				}
			}
		}
	}
}

func directories(root *os.Root, at string) []string {
	entries, _ := fs.ReadDir(root.FS(), at)
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names
}

func (s shelf) sweep() {
	entries, _ := fs.ReadDir(s.FS(), ".")
	for _, e := range entries {
		until, leftover := stampOf(e.Name())
		switch {
		case leftover && time.Now().After(until):
			_ = s.RemoveAll(e.Name())
		case digestName.MatchString(e.Name()) && s.unused(e.Name()):
			s.aside(e.Name(), 0, s.unused)
		}
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), versionPrefix) {
			continue
		}
		if _, err := s.Lstat(cmp.Or(s.read(e.Name()), "none")); errors.Is(err, fs.ErrNotExist) {
			_ = s.Remove(e.Name())
		}
	}
}
