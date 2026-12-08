package jsonl

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"
)

const (
	directoryMode   = 0o700
	fileMode        = 0o600
	directorySuffix = ".d"
	temporaries     = "tmp"
)

type directory struct {
	root  *os.Root
	flush func(*os.File) error
}

func filePath(top, name, suffix string) string {
	return top + "/" + strings.ReplaceAll(name, "/", directorySuffix+"/") + suffix
}

func (d *directory) lockRoot(ctx context.Context, exclusive bool) (*os.File, error) {
	f, err := d.root.Open(".")
	if err != nil {
		return nil, err
	}
	if err := lock(ctx, f, exclusive); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f, nil
}

func (d *directory) place(ctx context.Context, file string, put func() error) error {
	guard, err := d.lockRoot(ctx, false)
	if err != nil {
		return err
	}
	defer func() { _ = guard.Close() }()
	if err := d.root.MkdirAll(path.Dir(file), directoryMode); err != nil {
		return err
	}
	return put()
}

func (d *directory) create(ctx context.Context, file string) (f *os.File, err error) {
	err = d.place(ctx, file, func() error {
		f, err = d.root.OpenFile(file, os.O_RDWR|os.O_CREATE, fileMode)
		return err
	})
	return f, err
}

func (d *directory) createTemporary(ctx context.Context, file string) (f *os.File, err error) {
	err = d.place(ctx, file, func() error {
		f, err = d.root.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode)
		if err != nil {
			return err
		}
		if err := lock(ctx, f, true); err != nil {
			return errors.Join(err, f.Close(), d.root.Remove(file))
		}
		return nil
	})
	return f, err
}

func (d *directory) acquire(ctx context.Context, file string, create bool) (*os.File, error) {
	for {
		f, err := d.root.OpenFile(file, os.O_RDWR, 0)
		if create && errors.Is(err, fs.ErrNotExist) {
			f, err = d.create(ctx, file)
		}
		if err != nil {
			return nil, err
		}
		err = lock(ctx, f, true)
		linked := false
		if err == nil {
			linked, err = d.linked(f, file)
		}
		if linked {
			return f, nil
		}
		if err := errors.Join(err, f.Close()); err != nil {
			return nil, err
		}
	}
}

func (d *directory) linked(f *os.File, file string) (bool, error) {
	held, err := f.Stat()
	if err != nil {
		return false, err
	}
	current, err := d.root.Stat(file)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil && os.SameFile(held, current), err
}

func (d *directory) finishRemoval(ctx context.Context, file string) error {
	if err := d.flushDirectory(path.Dir(file)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	d.prune(ctx, path.Dir(file))
	return nil
}

func (d *directory) prune(ctx context.Context, dir string) {
	if path.Dir(dir) == "." {
		return
	}
	guard, err := d.lockRoot(ctx, true)
	if err != nil {
		return
	}
	defer func() { _ = guard.Close() }()
	for ; path.Dir(dir) != "."; dir = path.Dir(dir) {
		if err := d.root.Remove(dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return
		}
	}
}

func (d *directory) flushParents(file string) error {
	for dir := path.Dir(file); ; dir = path.Dir(dir) {
		if err := d.flushDirectory(dir); err != nil {
			return err
		}
		if dir == "." {
			return nil
		}
	}
}

func (d *directory) flushDirectory(dir string) error {
	f, err := d.root.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.flush(f), f.Close())
}

func (d *directory) entries(dir string) ([]string, error) {
	f, err := d.root.Open(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	names, err := f.Readdirnames(-1)
	return names, errors.Join(err, f.Close())
}

func (d *directory) sweep() error {
	guard, err := d.root.Open(".")
	if err != nil {
		return err
	}
	defer func() { _ = guard.Close() }()
	if locked, err := tryLock(guard, true); err != nil || !locked {
		return err
	}
	names, err := d.entries(temporaries)
	if err != nil {
		return err
	}
	for _, name := range names {
		if err := d.sweepTemporary(temporaries + "/" + name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (d *directory) sweepTemporary(file string) error {
	f, err := d.root.Open(file)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if locked, err := tryLock(f, true); err != nil || !locked {
		return err
	}
	return d.root.Remove(file)
}
