package toolkit

import (
	"context"
	"crypto/rand"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/JaimeStill/spike-go-harness/internal/filetext"
	"github.com/JaimeStill/spike-go-harness/tool"
)

type writeArguments struct {
	located
	Content *string `json:"content"`
}

func (a *writeArguments) check(home string) error {
	if a.Content == nil {
		return errors.New("content is missing")
	}
	return a.located.check(home)
}

func (t *Toolkit) writeTool() tool.Tool {
	return define(t, "write", tool.Tool{
		Name: "fs_write",
		Description: "Writes a whole file, replacing what it held, and makes the directories missing above it. To change part of a file, use fs_edit. " +
			t.whereWritten(),
		Parameters: jsontext.Value(`{"type":"object","properties":{"path":` + pathSchema + `,` +
			`"content":{"type":"string","description":"Everything the file is to hold."}},` +
			`"required":["path","content"],"additionalProperties":false}`),
		Facts: tool.Facts{Confined: true},
	}, write)
}

func write(ctx context.Context, s *scope, a writeArguments) (string, error) {
	found, err := s.findWritable(ctx, a.Path, true)
	if err != nil {
		return "", err
	}
	defer found.close()
	if err := found.replaceable(); err != nil {
		return "", err
	}
	did := "replaced"
	if found.info == nil {
		did = "created"
		if err := found.makeParents(ctx); err != nil {
			return "", err
		}
	}
	if err := found.replace(ctx, strings.NewReader(*a.Content)); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s %s, %d bytes", did, filetext.Label(s.show(found.path)), len(*a.Content)), nil
}

func (s *scope) findWritable(ctx context.Context, path string, follow bool) (*found, error) {
	s.writing = true
	f, err := s.find(ctx, path, follow)
	if err != nil {
		return nil, err
	}
	if f.dir != nil && s.writable(f.dir) {
		return f, nil
	}
	f.close()
	if f.self != nil && s.writable(f.self) {
		return nil, refusal(fmt.Sprintf("%s is itself a place to write in, and can't be replaced or deleted", f.path))
	}
	return nil, refusal(fmt.Sprintf("%s is outside the places you may write in", f.path))
}

func (f *found) replaceable() error {
	if f.self != nil {
		return fmt.Errorf("%s is a directory", f.path)
	}
	if f.info != nil && !f.info.Mode().IsRegular() {
		return fmt.Errorf("%s is %s, not a regular file", f.path, kind(f.info))
	}
	return nil
}

func (f *found) makeParents(ctx context.Context) error {
	for _, name := range f.missing[:len(f.missing)-1] {
		if err := ctx.Err(); err != nil {
			return err
		}
		path := filepath.Join(f.dir.path, name)
		if err := f.dir.root.Mkdir(name, 0o777); err != nil && !errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("making %s: %w", path, cause(err))
		}
		info, err := f.dir.root.Lstat(name)
		if err != nil {
			return errChanged
		}
		if !info.IsDir() {
			return fmt.Errorf("%s is %s, not a directory", path, kind(info))
		}
		child, err := f.scope.enter(f.dir, name, info)
		if err != nil {
			return err
		}
		f.chain = append(f.chain, child)
		f.dir = child
	}
	return nil
}

func (f *found) replace(ctx context.Context, content io.Reader) (err error) {
	perm := fs.FileMode(0o666)
	if f.info != nil {
		perm = 0o600
	}
	temporary := ".fs-" + rand.Text() + ".tmp"
	file, err := f.dir.root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return fmt.Errorf("making a file in %s: %w", f.dir.path, cause(err))
	}
	defer func() {
		if err != nil {
			_ = file.Close()
			_ = f.dir.root.Remove(temporary)
		}
	}()
	if _, err := io.Copy(file, content); err != nil {
		return cause(err)
	}
	if f.info != nil {
		if err := file.Chmod(f.info.Mode().Perm()); err != nil {
			return fmt.Errorf("keeping its mode: %w", cause(err))
		}
	}
	if err := file.Sync(); err != nil {
		return cause(err)
	}
	if err := file.Close(); err != nil {
		return cause(err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := f.unchanged(); err != nil {
		return err
	}
	if err := f.dir.root.Rename(temporary, f.name); err != nil {
		return cause(err)
	}
	return nil
}

func (f *found) unchanged() error {
	now, err := f.dir.root.Lstat(f.name)
	if f.info == nil && errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || f.info == nil || !os.SameFile(now, f.info) || written(f.info, now) {
		return fmt.Errorf("%s changed while this call ran, so it was left alone; read it and try again", f.path)
	}
	return nil
}

func written(before, now fs.FileInfo) bool {
	return now.Size() != before.Size() || !now.ModTime().Equal(before.ModTime())
}
