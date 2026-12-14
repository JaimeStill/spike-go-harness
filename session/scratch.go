package session

import (
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	tagLength = 17
	maxName   = 255
)

// Scratch opens the session's scratch, a directory of its own for its tools' files, which the caller
// closes. It makes the directory, with mode 0700, when it is missing, so one that the host removed
// comes back empty. No session's scratch is inside another's, a child's or a fork's included, and
// nothing is copied into a new one. Sessions.Program and Sessions.ScratchDir say where it is, and with
// neither set Scratch fails.
//
// The directory stays until Sessions.Delete deletes the session. Scratch doesn't read the store, so
// calling it on a deleted session makes the directory again.
func (s *Session) Scratch() (*os.Root, error) {
	scratch, err := s.sessions.openScratch(s.id, true)
	if err != nil {
		return nil, fmt.Errorf("session: opening the scratch of %q: %w", s.id, err)
	}
	return scratch, nil
}

// ExistingScratch is Scratch for a caller that only wants what is there: it makes nothing, the
// directories above the session's included. When the session has no scratch, it fails with an error
// matching fs.ErrNotExist. A location that isn't set, is refused, or has no home directory to be in is
// another error, as it is for Scratch.
func (s *Session) ExistingScratch() (*os.Root, error) {
	scratch, err := s.sessions.openScratch(s.id, false)
	if err != nil {
		return nil, fmt.Errorf("session: opening the existing scratch of %q: %w", s.id, err)
	}
	return scratch, nil
}

func (s Sessions) openScratch(id string, create bool) (*os.Root, error) {
	root, err := s.scratchRoot(create)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return s.openIn(root, scratchName(id), create)
}

func (s Sessions) openIn(root *os.Root, name string, create bool) (*os.Root, error) {
	if s.ScratchDir == "" {
		return openChecked(root, name, create, checkOwned)
	}
	return openDirectory(root, name, create)
}

func (s Sessions) scratchRoot(create bool) (*os.Root, error) {
	if s.ScratchDir == "" {
		if err := validateProgram(s.Program); err != nil {
			return nil, err
		}
		return openDefault(s.Program, create)
	}
	if create {
		if err := os.MkdirAll(s.ScratchDir, 0o700); err != nil {
			return nil, err
		}
	}
	return os.OpenRoot(s.ScratchDir)
}

func validateProgram(name string) error {
	if name == "" {
		return errors.New("it has no location; set Sessions.Program or Sessions.ScratchDir")
	}
	if !plainName(name) {
		return fmt.Errorf("the program name %q can't name a directory; set Sessions.Program to a plain name of at most %d bytes, with no slash, backslash, or control character", name, maxName)
	}
	return nil
}

func plainName(name string) bool {
	return name != "" && name != "." && name != ".." && len(name) <= maxName && utf8.ValidString(name) &&
		!strings.ContainsAny(name, `/\`) && !strings.ContainsFunc(name, unicode.IsControl)
}

func openChecked(parent *os.Root, name string, create bool, check func(*os.Root) error) (*os.Root, error) {
	opened, err := openDirectory(parent, name, create)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("%w; set Sessions.ScratchDir to use another location", err)
	}
	if err := check(opened); err != nil {
		_ = opened.Close()
		return nil, err
	}
	return opened, nil
}

func openDirectory(parent *os.Root, name string, create bool) (*os.Root, error) {
	if create {
		if err := parent.Mkdir(name, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
	}
	named, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !named.IsDir() {
		return nil, fmt.Errorf("%s isn't a directory", filepath.Join(parent.Name(), name))
	}
	opened, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	info, err := opened.Stat(".")
	if err == nil && !os.SameFile(named, info) {
		err = fmt.Errorf("%s was replaced while it was opened", filepath.Join(parent.Name(), name))
	}
	if err != nil {
		_ = opened.Close()
		return nil, err
	}
	return opened, nil
}

func (s Sessions) removeScratch(id string) error {
	return s.inScratchRoot(func(root *os.Root) error { return removeAll(root, scratchName(id)) })
}

func (s Sessions) removeScratchUnder(id string) error {
	return s.inScratchRoot(func(root *os.Root) error {
		entries, err := readDirectory(root, ".")
		if err != nil {
			return err
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), scratchPrefix(id)) {
				if err := removeAll(root, e.Name()); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (s Sessions) inScratchRoot(do func(*os.Root) error) error {
	if s.ScratchDir == "" && s.Program == "" {
		return nil
	}
	root, err := s.scratchRoot(false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return do(root)
}

func removeAll(root *os.Root, name string) error {
	err := root.RemoveAll(name)
	if errors.Is(err, fs.ErrPermission) {
		makeWritable(root, name)
		err = root.RemoveAll(name)
	}
	return err
}

func makeWritable(root *os.Root, dir string) {
	_ = root.Chmod(dir, 0o700)
	entries, _ := readDirectory(root, dir)
	for _, e := range entries {
		if e.IsDir() {
			makeWritable(root, filepath.Join(dir, e.Name()))
		}
	}
}

func readDirectory(root *os.Root, dir string) ([]os.DirEntry, error) {
	f, err := root.Open(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return f.ReadDir(-1)
}

func scratchName(id string) string {
	parent := parentOf(id)
	if parent == "" {
		return id
	}
	return scratchPrefix(parent) + strings.TrimPrefix(id, parent+"/")
}

func scratchPrefix(id string) string {
	var tags strings.Builder
	for segment := range strings.SplitSeq(id, "/") {
		sum := sha256.Sum256([]byte(segment))
		tags.WriteString(strings.ToLower(base32.StdEncoding.EncodeToString(sum[:])[:tagLength]) + ".")
	}
	return tags.String()
}
