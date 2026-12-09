package toolkit

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/JaimeStill/spike-go-harness/toolkit/internal/sandbox"
)

const (
	logsName    = ".commands"
	recordsName = ".runs"
)

func (j *job) logName() string { return j.id + ".log" }

func (j *job) logPath() string { return logsName + "/" + j.logName() }

func (j *job) makeLog() (*os.File, error) {
	if err := j.scope.root.Mkdir(logsName, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, fmt.Errorf("making %s in your space: %w", logsName, cause(err))
	}
	logs, err := j.scope.logs()
	if err != nil {
		return nil, err
	}
	defer func() { _ = logs.Close() }()
	f, err := logs.OpenFile(j.logName(), os.O_RDWR|os.O_CREATE|os.O_EXCL|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("making its log, %s: %w", j.logPath(), cause(err))
	}
	return f, nil
}

func (j *job) findLog() (*os.File, error) {
	logs, err := j.scope.logs()
	if err != nil {
		return nil, err
	}
	defer func() { _ = logs.Close() }()
	named, err := logs.Lstat(j.logName())
	if err != nil {
		return nil, err
	}
	if !named.Mode().IsRegular() {
		return nil, fmt.Errorf("its log, %s, is %s and not a file", j.logPath(), kind(named))
	}
	f, err := logs.OpenFile(j.logName(), os.O_RDWR|os.O_APPEND|withoutBlocking, 0)
	if err != nil {
		return nil, err
	}
	if opened, err := f.Stat(); err != nil || !os.SameFile(named, opened) {
		_ = f.Close()
		return nil, errChanged
	}
	return f, nil
}

func (j *job) removeLog() {
	if logs, err := j.scope.logs(); err == nil {
		_ = logs.Remove(j.logName())
		_ = logs.Close()
	}
}

func (s *scope) logs() (*os.Root, error) {
	info, err := s.root.Lstat(logsName)
	if err != nil {
		return nil, fmt.Errorf("opening %s in your space: %w", logsName, cause(err))
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s in your space, which holds the commands' logs, is %s and not a directory; delete it", logsName, kind(info))
	}
	logs, err := s.enter(&node{root: s.root, path: s.path, info: s.info, space: true}, logsName, info)
	if err != nil {
		return nil, err
	}
	return logs.root, nil
}

func (s *scope) records(create bool) (*os.Root, error) {
	if space, err := os.Lstat(s.path); err != nil || !os.SameFile(space, s.info) {
		return nil, fmt.Errorf("opening the directory that records commands: your space is no longer at %s", s.path)
	}
	all, err := s.allRecords(create)
	if err != nil {
		return nil, fmt.Errorf("opening the directory that records commands: %w", err)
	}
	defer func() { _ = all.Close() }()
	own, err := openPrivate(all, filepath.Base(s.path), create)
	if err != nil {
		return nil, fmt.Errorf("opening the directory that records your commands: %w", err)
	}
	return own, nil
}

func (s *scope) allRecords(create bool) (*os.Root, error) {
	location, err := os.OpenRoot(filepath.Dir(s.path))
	if err != nil {
		return nil, err
	}
	defer func() { _ = location.Close() }()
	return openPrivate(location, recordsName, create)
}

func openPrivate(parent *os.Root, name string, create bool) (*os.Root, error) {
	if create {
		if err := parent.Mkdir(name, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
	}
	named, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(parent.Name(), name)
	if !named.IsDir() || !ownedByUser(named) || named.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s isn't a directory that only the current user can open; the host must remove it", path)
	}
	opened, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	if info, err := opened.Stat("."); err != nil || !os.SameFile(named, info) {
		_ = opened.Close()
		return nil, fmt.Errorf("%s was replaced while it was opened", path)
	}
	return opened, nil
}

func (s *scope) endRuns(space string) {
	all, err := s.allRecords(false)
	if err != nil {
		return
	}
	defer func() { _ = all.Close() }()
	records, err := openPrivate(all, space, false)
	if err != nil {
		return
	}
	defer func() { _ = records.Close() }()
	for _, name := range namesIn(records) {
		if run, err := sandbox.Attach(filepath.Join(records.Name(), name)); err == nil {
			_, _ = run.Leave(context.Background(), func() { _ = records.Remove(name) })
		}
	}
	_ = all.Remove(space)
}

func (s *scope) endDeletedRuns() {
	all, err := s.allRecords(false)
	if err != nil {
		return
	}
	defer func() { _ = all.Close() }()
	for _, space := range namesIn(all) {
		if _, err := os.Lstat(filepath.Join(filepath.Dir(s.path), space)); errors.Is(err, fs.ErrNotExist) {
			s.endRuns(space)
		}
	}
}

func namesIn(dir *os.Root) []string {
	f, err := dir.Open(".")
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	names, _ := f.Readdirnames(-1)
	return names
}
