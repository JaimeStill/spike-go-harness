package skill

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"

	"github.com/JaimeStill/spike-go-harness/internal/filetext"
)

type textFile struct {
	fs.File
	lines *bufio.Reader
}

func openText(files fs.FS, name string) (textFile, error) {
	info, err := fs.Stat(files, name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return textFile{}, fmt.Errorf("the skill has no file %s", filetext.Label(name))
	case err != nil:
		return textFile{}, fault(name, err)
	case info.IsDir():
		return textFile{}, fault(name, errors.New("it is a directory"))
	case !info.Mode().IsRegular():
		return textFile{}, fault(name, errors.New("it isn't a regular file"))
	}
	f, err := files.Open(name)
	if err != nil {
		return textFile{}, fault(name, err)
	}
	text := textFile{f, filetext.NewReader(f)}
	binary, err := filetext.Binary(text.lines)
	if err == nil && binary {
		err = errors.New("it is a binary file, not text")
	}
	if err != nil {
		_ = f.Close()
		return textFile{}, fault(name, err)
	}
	return text, nil
}

func fault(name string, err error) error {
	if e, ok := errors.AsType[*fs.PathError](err); ok {
		err = e.Err
	}
	return fmt.Errorf("%s: %w", filetext.Label(name), err)
}

func regularFiles(ctx context.Context, files fs.FS) ([]string, error) {
	var found []string
	top := true
	err := fs.WalkDir(files, ".", func(name string, e fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if !top && (e.Name() != path.Base(name) || e.Name() == ".") {
			return fmt.Errorf("a file or directory of the skill is named %q, which no path can hold", e.Name())
		}
		top = false
		if err != nil {
			return fault(name, err)
		}
		kind := e.Type()
		if kind&fs.ModeSymlink != 0 {
			info, err := fs.Stat(files, name)
			if ctx.Err() != nil {
				return context.Cause(ctx)
			}
			if err != nil {
				return nil
			}
			kind = info.Mode().Type()
		}
		if kind.IsRegular() {
			found = append(found, name)
		}
		return nil
	})
	slices.Sort(found)
	return found, err
}

func digest(files fs.FS, names []string) (string, error) {
	whole := sha256.New()
	for _, name := range names {
		contents, err := sum(files, name)
		if err != nil {
			return "", fault(name, err)
		}
		whole.Write(binary.BigEndian.AppendUint64(nil, uint64(len(name))))
		whole.Write([]byte(name))
		whole.Write(contents)
	}
	return hex.EncodeToString(whole.Sum(nil)), nil
}

func sum(files fs.FS, name string) ([]byte, error) {
	f, err := files.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	contents := sha256.New()
	_, err = io.Copy(contents, f)
	return contents.Sum(nil), err
}
