package toolkit

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/JaimeStill/spike-go-harness/task"
	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit/internal/sandbox"
)

const (
	logsName    = ".commands"
	recordsName = ".runs"
	idLength    = 20
	leftGrace   = 500 * time.Millisecond
	killSignal  = 9
)

type job struct {
	scope    *scope
	id       string
	log      *os.File
	returned chan struct{}
	noted    chan struct{}
	keep     bool

	mu   sync.Mutex
	over bool
	run  *sandbox.Run
}

func jobID(runKey string) string {
	sum := sha256.Sum256([]byte(runKey))
	return strings.ToLower(base32.StdEncoding.EncodeToString(sum[:])[:idLength])
}

func (t *Toolkit) command(ctx context.Context, call tool.Call, found shell, a commandArguments) (string, error) {
	s, err := t.places.scope(call)
	if err != nil {
		return "", err
	}
	j := &job{scope: s, id: jobID(call.RunKey), returned: make(chan struct{})}
	defer close(j.returned)
	if err := task.Cleanup(ctx, j.end); err != nil {
		return "", fmt.Errorf("the command didn't run, since no answer would stop it: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := j.start(sandbox.Command{
		Limits: t.limits(s), Path: found.path, Args: append(found.args[:len(found.args):len(found.args)], a.Command),
		Env: t.environment(found.path, s.path), Dir: s.path,
	}); err != nil {
		return "", fmt.Errorf("the command failed to start: %w", err)
	}
	return j.await(ctx, a.wait())
}

func (j *job) start(c sandbox.Command) (err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.over {
		return errors.New("the answer has ended")
	}
	for _, name := range []string{temporaryName, cacheName} {
		if err := j.scope.root.Mkdir(name, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("making %s in your space: %w", name, cause(err))
		}
	}
	records, err := j.scope.records(true)
	if err != nil {
		return err
	}
	defer func() { _ = records.Close() }()
	if j.log, err = j.openLog(); err != nil {
		return err
	}
	c.Output, c.State = j.log, filepath.Join(filepath.Dir(j.scope.path), recordsName, j.id)
	if j.run, err = c.Start(); err != nil {
		_ = j.log.Close()
		j.removeLog()
		if !errors.Is(err, fs.ErrExist) {
			_ = records.Remove(j.id)
		}
	}
	return err
}

func (j *job) await(ctx context.Context, wait time.Duration) (string, error) {
	waiting, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	result, err := j.run.Wait(waiting)
	if err != nil && !errors.Is(err, sandbox.ErrLost) {
		if ctx.Err() != nil {
			return "", j.cancelled(ctx)
		}
		return j.goOn(ctx, wait)
	}
	left := false
	select {
	case <-j.run.Done():
	case <-ctx.Done():
		return "", j.cancelled(ctx)
	case <-time.After(leftGrace):
		left = true
	}
	text, shortened, failed := j.output(ctx)
	if failed != nil {
		return "", failed
	}
	j.keep = left || shortened || err != nil
	_ = j.log.Close()
	var ending, running string
	if err != nil || result != (sandbox.Result{}) {
		ending = "[" + describeEnd(result, err) + "]"
	}
	if left {
		running = fmt.Sprintf("[processes it started are still running, and go on until your answer ends; what they write goes to %s]", j.logPath())
	}
	if text == "" && ending == "" && running == "" {
		return "[it succeeded, with no output]", nil
	}
	return joined(text, ending, running), nil
}

func (j *job) cancelled(ctx context.Context) error {
	return j.stopped(ctx, fmt.Errorf("the call was cancelled: %w", ctx.Err()))
}

func (j *job) stopped(ctx context.Context, why error) error {
	defer func() { _ = j.log.Close() }()
	if err := j.run.Stop(context.WithoutCancel(ctx)); err != nil {
		return fmt.Errorf("%w; stopping the command failed: %w", why, err)
	}
	return fmt.Errorf("%w; the command and everything it started were stopped", why)
}

func (j *job) goOn(ctx context.Context, wait time.Duration) (string, error) {
	text, _, err := j.output(ctx)
	if err != nil {
		return "", err
	}
	j.keep, j.noted = true, make(chan struct{})
	go j.note()
	return joined(text, fmt.Sprintf("[still running after %d seconds; it goes on until your answer ends, and what it writes goes to %s, where a last line will say how it ended]",
		int(wait.Seconds()), j.logPath())), nil
}

func (j *job) note() {
	defer close(j.noted)
	result, err := j.run.Wait(context.Background())
	how := describeEnd(result, err)
	j.mu.Lock()
	if j.over && err == nil && result.Signal == killSignal {
		how = "the command was stopped as the answer ended"
	}
	j.mu.Unlock()
	line := "[" + how + "]\n"
	if info, err := j.log.Stat(); err == nil && info.Size() > 0 {
		last := make([]byte, 1)
		if _, err := j.log.ReadAt(last, info.Size()-1); err == nil && last[0] != '\n' {
			line = "\n" + line
		}
	}
	_, _ = j.log.WriteString(line)
	_ = j.log.Close()
}

func describeEnd(result sandbox.Result, err error) string {
	switch {
	case err != nil:
		return "how the command ended is unknown, since its supervisor was killed; it may still be running"
	case result.Signal != 0:
		return fmt.Sprintf("the command was ended by signal %d", result.Signal)
	default:
		return fmt.Sprintf("the command ended with exit code %d", result.Code)
	}
}

func (j *job) output(ctx context.Context) (text string, shortened bool, err error) {
	defer func() {
		if ctx.Err() != nil && err != nil {
			err = j.cancelled(ctx)
		} else if err != nil {
			err = j.stopped(ctx, fmt.Errorf("the command's output can't be read: %w", err))
		}
	}()
	info, err := j.log.Stat()
	if err != nil {
		return "", false, cause(err)
	}
	var shown excerpt
	r := bufio.NewReaderSize(io.NewSectionReader(j.log, 0, info.Size()), readBuffer)
	if _, _, err := copyLines(ctx, &shown, r, -1); err != nil {
		return "", false, err
	}
	text, replaced := shown.text(func(g gap) string {
		shortened = true
		return fmt.Sprintf("lines %d to %d, %d bytes, not shown; the full log is %s", g.from, g.to, g.bytes, j.logPath())
	})
	return joined(text, invalidNote(replaced)), shortened, nil
}

func (j *job) end() {
	j.mu.Lock()
	j.over = true
	run := j.run
	j.mu.Unlock()
	if run != nil {
		_ = run.Stop(context.Background())
	}
	<-j.returned
	if run == nil {
		return
	}
	if j.noted != nil {
		<-j.noted
	}
	if !j.keep {
		j.removeLog()
	}
	if records, err := j.scope.records(false); err == nil {
		_ = records.Remove(j.id)
		_ = records.Close()
	}
}

func (j *job) logPath() string { return logsName + "/" + j.id + ".log" }

func (j *job) openLog() (*os.File, error) {
	if err := j.scope.root.Mkdir(logsName, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, fmt.Errorf("making %s in your space: %w", logsName, cause(err))
	}
	logs, err := j.scope.logs()
	if err != nil {
		return nil, err
	}
	defer func() { _ = logs.Close() }()
	f, err := logs.OpenFile(j.id+".log", os.O_RDWR|os.O_CREATE|os.O_EXCL|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("making its log, %s: %w", j.logPath(), cause(err))
	}
	return f, nil
}

func (j *job) removeLog() {
	if logs, err := j.scope.logs(); err == nil {
		_ = logs.Remove(j.id + ".log")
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
	fail := func(err error) (*os.Root, error) {
		return nil, fmt.Errorf("opening the directory that records commands: %w", err)
	}
	location, err := os.OpenRoot(filepath.Dir(s.path))
	if err != nil {
		return fail(err)
	}
	defer func() { _ = location.Close() }()
	if space, err := location.Lstat(filepath.Base(s.path)); err != nil || !os.SameFile(space, s.info) {
		return fail(fmt.Errorf("your space is no longer at %s", s.path))
	}
	if create {
		if err := location.Mkdir(recordsName, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return fail(err)
		}
	}
	named, err := location.Lstat(recordsName)
	if err != nil {
		return fail(err)
	}
	path := filepath.Join(filepath.Dir(s.path), recordsName)
	if !named.IsDir() || !ownedByUser(named) || named.Mode().Perm()&0o077 != 0 {
		return fail(fmt.Errorf("%s isn't a directory that only the current user can open; the host must remove it", path))
	}
	records, err := location.OpenRoot(recordsName)
	if err != nil {
		return fail(err)
	}
	if opened, err := records.Stat("."); err != nil || !os.SameFile(named, opened) {
		_ = records.Close()
		return fail(fmt.Errorf("%s was replaced while it was opened", path))
	}
	return records, nil
}
