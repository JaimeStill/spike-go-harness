package sandbox

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"time"
)

// Place is a place closed to a command: what it names and everything below it.
type Place struct {
	// Path is absolute and clean. Nothing needs to be there.
	Path string
	// Info, when it isn't nil, is the identity of what is closed, for when it has another name. A name is
	// compared with it only in a directory that a Closed place is below, and at each Write place.
	Info fs.FileInfo
}

// Limits say what a command may reach. Reads are open outside the Closed places, and writes only in Write
// and Space. The zero value permits reading everything and writing nothing, with the network off.
//
// Every path is absolute and has no link in it. They are read again as each command starts, and no link
// is followed then, so a command can't replace a directory with a link to widen the limits of the next.
type Limits struct {
	// Closed names the places that can't be read, written, or deleted. They win over Write. Each is closed
	// at every other mount of it that the system lists.
	Closed []Place
	// Write names directories that can be written in. One that isn't there, or is reached through a link,
	// is left out.
	Write []string
	// Space is one more directory that can be written in. It stays open when a Closed place is it or holds
	// it, and a Closed place below it is closed. It is empty when there is none.
	Space string
	// Network is whether internet sockets open. Unix sockets never do.
	Network bool
}

// Command is a command to run. Limits may be the zero value, Args and Env may be empty, and the rest is
// required.
type Command struct {
	Limits Limits
	// Path is the program's absolute path, and Args are its arguments after its name.
	Path string
	Args []string
	// Env is the whole environment, each as name=value. Nothing of the host's is added.
	Env []string
	// Dir is the directory the command starts in.
	Dir string
	// Output takes the command's output and errors. Its input is empty.
	Output *os.File
	// State is the path of the file that records the run, which Attach reads. Start makes it, and fails
	// with fs.ErrExist when it is there, so one State never starts a command twice. It must be where the
	// command can't write, or the command could forge its result; Start refuses a path in Write or Space.
	// The caller removes it as the run's last host leaves, with Run.Leave.
	//
	// A command that can read it could pass for a host, and so go on without one.
	State string
	// Grace is how long after its start the run may go on with no host, as Run.Grace describes. Zero ends
	// it as soon as no host is left.
	Grace time.Duration
}

// Result is how a command ended.
type Result struct {
	// Code is the exit code, or -1 when a signal ended the command.
	Code int
	// Signal is the number of the signal that ended the command, or 0.
	Signal int
	// Unattended is whether the command ended as the supervisor ended the run, because no host was left.
	// Code and Signal then don't tell of the command itself, which may have failed to start a process.
	Unattended bool
}

// ErrLost is the error of a run whose supervisor was killed before it recorded the result, or whose host was
// killed before the supervisor started. The command may have run in full or in part, and may still be
// running, held to its limits and unable to start a process.
var ErrLost = errors.New("sandbox: the result was lost with the command's supervisor, so the command may have run, and may still be running")

// Run is a command that was started, and this process's part in it as one of its hosts: the process that
// started it, and each that attached to it, until they leave or end. Its methods may be called from several
// goroutines. It holds its resources until the command and all its descendants have ended and Leave has
// returned.
type Run struct {
	exited chan struct{}
	ended  chan struct{}
	signal func() error
	grace  func(time.Duration)
	leave  func(whenLast func() error) (bool, error)
	result Result

	lost       bool
	left       bool
	unattended bool
}

// Wait returns the command's result once the command itself has ended, though its descendants may still
// run. It fails with ErrLost when the result can't be known, and with ctx's error when ctx ends first,
// which doesn't stop the command.
func (r *Run) Wait(ctx context.Context) (Result, error) {
	select {
	case <-r.exited:
	default:
		select {
		case <-r.exited:
		case <-ctx.Done():
			return Result{}, ctx.Err()
		}
	}
	if r.lost {
		return Result{}, ErrLost
	}
	return r.result, nil
}

// Done returns a channel that is closed once the command and all its descendants have ended, or once its
// supervisor was killed.
func (r *Run) Done() <-chan struct{} { return r.ended }

// Unattended returns, once Done is closed, whether the supervisor ended what still ran then because no host
// was left. What it ended may be the command, as Result.Unattended says, or only processes it had left.
func (r *Run) Unattended() bool {
	select {
	case <-r.ended:
		return r.unattended
	default:
		return false
	}
}

// Grace sets how long from now the run may go on with no host. The supervisor ends it once that has passed
// and no host is left, which it notices within about a second. A host that lives keeps the run however
// long ago that was. While there is another host, Grace only ever lengthens the time, so that none cuts
// short what another set. After Leave it does nothing.
func (r *Run) Grace(d time.Duration) { r.grace(d) }

// Leave ends this process's part in the run. While another process is a host too, it leaves the run to that
// one and returns false. Otherwise it stops the run, as Stop does and with Stop's errors, and returns true.
// Once nothing but what ErrLost describes is left, it first calls last, in which the caller removes State
// and what belongs to it: no process attaches meanwhile. Of hosts that leave at the same time, one is the
// last. After the first call it does nothing and returns false.
func (r *Run) Leave(ctx context.Context, last func()) (bool, error) {
	return r.leave(func() error {
		err := r.Stop(ctx)
		if err == nil || errors.Is(err, ErrLost) {
			last()
		}
		return err
	})
}

// Stop ends the command and every descendant, however they detached themselves and whichever other
// process is a host, and returns once none is left. After that it does nothing. It fails with ErrLost
// when the supervisor was killed, since a process may be left, and with ctx's error when ctx ends first,
// while the stop goes on.
func (r *Run) Stop(ctx context.Context) error {
	if err := r.signal(); err != nil {
		return err
	}
	select {
	case <-r.ended:
	default:
		select {
		case <-r.ended:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if r.left {
		return ErrLost
	}
	return nil
}
