package toolkit

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/JaimeStill/spike-go-harness/internal/filetext"
	"github.com/JaimeStill/spike-go-harness/task"
	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit/internal/sandbox"
)

const (
	idLength   = 20
	leftGrace  = 500 * time.Millisecond
	killSignal = 9
)

type job struct {
	scope    *scope
	id       string
	cancel   context.CancelFunc
	returned chan struct{}

	log       *os.File
	logGone   bool
	collected bool
	keep      bool

	noted    chan struct{}
	stopNote context.CancelFunc

	mu   sync.Mutex
	over bool
	run  *sandbox.Run
}

type jobs struct {
	mu     sync.Mutex
	answer map[*os.Root]*answerJobs
}

type answerJobs struct {
	open int
	held []*job
}

func jobID(runKey string) string {
	sum := sha256.Sum256([]byte(runKey))
	return strings.ToLower(base32.StdEncoding.EncodeToString(sum[:])[:idLength])
}

func (t *Toolkit) job(ctx context.Context, call tool.Call) (context.Context, *job, error) {
	s, err := t.places.scope(call)
	if err != nil {
		return nil, nil, err
	}
	t.jobs.leaveAnswered(call.Scratch)
	j := &job{scope: s, id: jobID(call.RunKey), returned: make(chan struct{})}
	ctx, j.cancel = context.WithCancel(ctx)
	t.jobs.add(call.Scratch, j)
	if err := task.Cleanup(ctx, func() { t.jobs.end(j, call.Scratch) }); err != nil {
		close(j.returned)
		t.jobs.drop(j, call.Scratch)
		j.cancel()
		return nil, nil, fmt.Errorf("no answer would stop it: %w", err)
	}
	return ctx, j, nil
}

func (a *jobs) add(answer *os.Root, j *job) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.answer == nil {
		a.answer = map[*os.Root]*answerJobs{}
	}
	all := a.answer[answer]
	if all == nil {
		all = &answerJobs{}
		a.answer[answer] = all
	}
	all.open, all.held = all.open+1, append(all.held, j)
}

func (a *jobs) drop(j *job, answer *os.Root) (last bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	all := a.answer[answer]
	all.open, all.held = all.open-1, slices.DeleteFunc(all.held, func(held *job) bool { return held == j })
	if all.open == 0 {
		delete(a.answer, answer)
	}
	return all.open == 0
}

func (a *jobs) leaveAnswered(answer *os.Root) {
	a.mu.Lock()
	var ended []*job
	if all := a.answer[answer]; all != nil {
		all.held = slices.DeleteFunc(all.held, func(j *job) bool {
			over := j.ended()
			if over {
				ended = append(ended, j)
			}
			return over
		})
	}
	a.mu.Unlock()
	for _, j := range ended {
		_, _ = j.leave()
	}
}

func (a *jobs) end(j *job, answer *os.Root) {
	j.end()
	if a.drop(j, answer) {
		j.scope.endRuns(filepath.Base(j.scope.path))
	}
}

func (t *Toolkit) command(ctx context.Context, call tool.Call, found shell, a commandArguments) (string, error) {
	ctx, j, err := t.job(ctx, call)
	if err != nil {
		return "", fmt.Errorf("the command didn't run: %w", err)
	}
	defer close(j.returned)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	j.scope.endDeletedRuns()
	if err := j.start(sandbox.Command{
		Limits: t.limits(j.scope), Path: found.path, Args: append(found.args[:len(found.args):len(found.args)], a.Command),
		Env: t.environment(found.path, j.scope.path), Dir: j.scope.path, Grace: a.wait(),
	}); err != nil {
		return "", fmt.Errorf("the command failed to start: %w", err)
	}
	return j.await(ctx, a.wait())
}

func (t *Toolkit) collect(ctx context.Context, call tool.Call, a commandArguments) (string, error) {
	ctx, j, err := t.job(ctx, call)
	if err != nil {
		return "", uncollected(err)
	}
	defer close(j.returned)
	if err := j.attach(a.wait()); err != nil {
		return "", uncollected(err)
	}
	return j.await(ctx, a.wait())
}

func uncollected(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return tool.ErrInterrupted
	}
	return fmt.Errorf("%w: its result can't be collected: %w", tool.ErrInterrupted, err)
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
	if _, err := records.Lstat(j.id); !errors.Is(err, fs.ErrNotExist) {
		return errors.New("this run of the call already started it, and doesn't start it again")
	}
	if j.log, err = j.makeLog(); err != nil {
		return err
	}
	c.Output, c.State = j.log, filepath.Join(records.Name(), j.id)
	run, err := c.Start()
	if err != nil {
		_ = j.log.Close()
		j.removeLog()
		if !errors.Is(err, fs.ErrExist) {
			_ = records.Remove(j.id)
		}
		return err
	}
	j.run = run
	return nil
}

func (j *job) attach(wait time.Duration) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.over {
		return errors.New("the answer has ended")
	}
	records, err := j.scope.records(false)
	if err != nil {
		return err
	}
	defer func() { _ = records.Close() }()
	run, err := sandbox.Attach(filepath.Join(records.Name(), j.id))
	if err != nil {
		return err
	}
	run.Grace(wait)
	j.run, j.collected = run, true
	if j.log, err = j.findLog(); err != nil {
		j.logGone = true
		j.log, err = os.OpenFile(os.DevNull, os.O_RDWR, 0)
	}
	return err
}

func (j *job) await(ctx context.Context, wait time.Duration) (string, error) {
	defer j.run.Grace(0)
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
	var ending, processes string
	if err != nil || result != (sandbox.Result{}) {
		ending = "[" + describeEnd(result, err) + "]"
	}
	if strings.HasSuffix(text, ending+"\n") {
		ending = ""
	}
	switch {
	case left:
		processes = fmt.Sprintf("[processes it started are still running, and go on until your answer ends; what they write goes to %s]", j.logPath())
	case j.run.Unattended() && !result.Unattended:
		processes = "[processes it started were stopped, since the harness that ran it had ended]"
	}
	if text == "" && ending == "" && processes == "" {
		return "[it succeeded, with no output]", nil
	}
	return filetext.Join(text, ending, processes), nil
}

func (j *job) cancelled(ctx context.Context) error {
	return j.stopped(fmt.Errorf("the call was cancelled: %w", ctx.Err()))
}

func (j *job) stopped(why error) error {
	last, err := j.leave()
	switch {
	case err != nil:
		return fmt.Errorf("%w; stopping the command failed: %w", why, err)
	case !last:
		return fmt.Errorf("%w; another harness that collects the command's result has it now", why)
	default:
		return fmt.Errorf("%w; the command and everything it started were stopped", why)
	}
}

func (j *job) goOn(ctx context.Context, wait time.Duration) (string, error) {
	text, _, err := j.output(ctx)
	if err != nil {
		return "", err
	}
	noting, stop := context.WithCancel(context.Background())
	j.keep, j.noted, j.stopNote = true, make(chan struct{}), stop
	go j.note(noting)
	after := fmt.Sprintf("%d seconds", int(wait.Seconds()))
	if j.collected {
		after = fmt.Sprintf("%d more seconds", int(wait.Seconds()))
	}
	if j.logGone {
		return filetext.Join(text, fmt.Sprintf("[still running after %s; it goes on until your answer ends]", after)), nil
	}
	return filetext.Join(text, fmt.Sprintf("[still running after %s; it goes on until your answer ends, and what it writes goes to %s, where a last line will say how it ended]",
		after, j.logPath())), nil
}

func (j *job) note(ctx context.Context) {
	defer close(j.noted)
	defer func() { _ = j.log.Close() }()
	result, err := j.run.Wait(ctx)
	if err != nil && !errors.Is(err, sandbox.ErrLost) {
		return
	}
	how := describeEnd(result, err)
	j.mu.Lock()
	if j.over && err == nil && result.Signal == killSignal && !result.Unattended {
		how = "the command was stopped as the answer ended"
	}
	j.mu.Unlock()
	line := "[" + how + "]\n"
	info, err := j.log.Stat()
	if err != nil {
		return
	}
	end := make([]byte, min(info.Size(), int64(len(line))))
	if _, err := j.log.ReadAt(end, info.Size()-int64(len(end))); err == nil && len(end) > 0 {
		if string(end) == line {
			return
		}
		if end[len(end)-1] != '\n' {
			line = "\n" + line
		}
	}
	_, _ = j.log.WriteString(line)
}

func describeEnd(result sandbox.Result, err error) string {
	switch {
	case err != nil:
		return "how the command ended is unknown, since its supervisor is gone; it may have run, in whole or in part, and may still be running"
	case result.Unattended:
		return "the command was stopped before it ended, since the harness that ran it had ended and none collected its result within its wait"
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
			err = j.stopped(fmt.Errorf("the command's output can't be read: %w", err))
		}
	}()
	if j.logGone {
		return fmt.Sprintf("[what it wrote can't be shown, since its log, %s, is gone]", j.logPath()), false, ctx.Err()
	}
	info, err := j.log.Stat()
	if err != nil {
		return "", false, cause(err)
	}
	var shown excerpt
	r := filetext.NewReader(io.NewSectionReader(j.log, 0, info.Size()))
	if _, _, err := filetext.Copy(ctx, &shown, r, -1); err != nil {
		return "", false, err
	}
	text, replaced := shown.text(func(g gap) string {
		shortened = true
		return fmt.Sprintf("lines %d to %d, %d bytes, not shown; the full log is %s", g.from, g.to, g.bytes, j.logPath())
	})
	return filetext.Join(text, filetext.InvalidNote(replaced)), shortened, nil
}

func (j *job) ended() bool {
	select {
	case <-j.returned:
	default:
		return false
	}
	if j.run == nil {
		return true
	}
	select {
	case <-j.run.Done():
		return true
	default:
		return false
	}
}

func (j *job) leave() (last bool, err error) {
	if j.run == nil {
		return false, nil
	}
	last, err = j.run.Leave(context.Background(), j.remove)
	if j.noted != nil {
		j.stopNote()
		<-j.noted
	}
	_ = j.log.Close()
	return last, err
}

func (j *job) end() {
	j.mu.Lock()
	j.over = true
	j.mu.Unlock()
	j.cancel()
	<-j.returned
	_, _ = j.leave()
}

func (j *job) remove() {
	if !j.keep {
		j.removeLog()
	}
	if records, err := j.scope.records(false); err == nil {
		_ = records.Remove(j.id)
		_ = records.Close()
	}
}
