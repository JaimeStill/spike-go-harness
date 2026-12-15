package tool

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"io"
	"os"

	"github.com/standards-lab/go-ai/protocol"
)

// ErrSuspend is the error a Tool's Run returns, wrapped or not, to suspend its call, as a tool does
// that waits on a decision of its own: the call has no output for now, the answer stops as it does
// at a call a person must decide, and approving the call as the answer resumes runs the tool again.
var ErrSuspend = errors.New("tool: the call waits")

// ErrInterrupted is the error a Tool's Collect returns, wrapped or not, when it has no result: the run was
// cut off, and nothing says how far it got. Its text is the output the model reads for any call that was
// cut off and isn't run again.
var ErrInterrupted = errors.New("the call was interrupted and may have run")

// ErrMissingBytes is the error that Artifacts.Open matches when the version is listed and its bytes are
// gone.
var ErrMissingBytes = errors.New("tool: the artifact's bytes are missing")

// Tool is a function the model may call.
type Tool struct {
	// Name is the name the model calls the tool by, 1 to 64 letters, digits, underscores, and
	// hyphens, unique among an agent's tools.
	Name string
	// Description tells the model what the tool does and when to call it.
	Description string
	// Parameters is the JSON Schema object of the tool's arguments; empty declares none.
	Parameters jsontext.Value
	// Key is the tool's permission key, the argument whose value names what a call reaches, such
	// as a target; empty declares none.
	Key string
	// Facts are what the tool declares about every one of its calls.
	Facts Facts
	// Normalize rewrites a call's arguments, a JSON object, before the policy check, and Run
	// takes what it returns, such as a target named by path rewritten to its id. An error it
	// returns, or arguments that aren't a JSON object, are sent to the model as the call's output.
	// Nil leaves the arguments as the model sent them.
	Normalize func(ctx context.Context, args jsontext.Value) (jsontext.Value, error)
	// Run runs one call of the tool and returns the result the model reads. An error it returns is
	// sent to the model as the call's output, in place of a result, and the answer goes on, unless
	// it matches ErrSuspend. It is required.
	Run func(ctx context.Context, call Call) (Result, error)
	// Collect returns the result of a run that was cut off when the harness's process died, for a tool
	// whose work goes on or leaves a record without it. An agent calls it in place of running the call
	// again and in place of answering it as interrupted, as agent.Agent.Run's "Collecting" describes. It
	// has the Call that the Run had, with a new Scratch. Nil leaves the call to agent.Agent.Run's "Reruns".
	//
	// It never starts the work, since the run may have done it. It may be called again for the same run,
	// after a crash of its own, and at the same time in another process, so what it returns must last until
	// the answer ends, when a function given to task.Cleanup can remove it.
	//
	// What it returns is the call's output, as if Run had returned it, an error and ErrSuspend included.
	// With nothing to collect it returns ErrInterrupted. Once ctx is done it ends the work that still goes
	// on, unless another process collects it too, and returns. It is called with a ctx that is already done
	// to end the work of a call that the policy now denies, and what it returns then is dropped.
	Collect func(ctx context.Context, call Call) (Result, error)
}

// Facts are what a tool declares about its calls. Each holds for every call the tool can receive,
// and the zero value declares nothing.
type Facts struct {
	// ReadOnly declares that a call changes nothing.
	ReadOnly bool
	// Destructive declares that a call may destroy what it can't restore.
	Destructive bool
	// ReplaySafe declares that running a call again after a crash does no harm, even when the run that
	// was cut off had done part or all of its work. Such a call is run again, with the same arguments and
	// Call.RunKey, only where the host also allows it, as agent.Agent.Run's "Reruns" describes.
	ReplaySafe bool
	// Confined declares that a call writes only where the host permits, such as its session's scratch
	// directory.
	Confined bool
	// KeepOutput declares that a call's output is never cleared to save room, such as one that stands for
	// what the model can't be sent itself. It may still be summarized with the older items around it. An
	// agent records the declaration with the output as it stores it, so it holds where the tool is no longer
	// offered, and only where the host vouches for the tool, as agent.Agent.Run's "Compaction" describes.
	KeepOutput bool
}

// Call is one call of a tool, as its Run and its Collect receive it.
type Call struct {
	// ID is the id of the function call the model made.
	ID string
	// Arguments is the call's JSON object of arguments, after the tool's Normalize.
	Arguments jsontext.Value
	// RunKey is the idempotency key to send an outside service, so that a run after a crash doesn't
	// repeat what the one before it did there. It is never empty. It is the same each time the call is
	// run again after a crash, and new for every other run: another call's, or this call's once it is
	// approved after it was suspended. ID doesn't serve, since a model may use an id for more than one
	// call. A tool that makes several requests in one run derives a key for each from it.
	RunKey string
	// Scratch is the session's scratch directory, which no path opened through it escapes. The agent
	// closes it once the answer, its background tasks, and its cleanups have ended, so a task or a
	// cleanup may use it and a tool never closes it.
	Scratch *os.Root
	// Artifacts is the artifacts on the session's current branch, as they were just before the call: those of
	// earlier calls, the same turn's included. An agent always sets it. A task or a cleanup may use it too.
	Artifacts Artifacts
}

// Artifacts is a session's artifacts as a call sees them. Its methods are safe for concurrent use.
type Artifacts interface {
	// List returns every version of every artifact, in the order they were saved, as the caller's own.
	List() []ArtifactVersion
	// Open opens the bytes of one version of the artifact with name, and the caller closes them. Bytes that
	// are missing from the session's store are an error matching ErrMissingBytes. Any other failure, a
	// version that List doesn't have included, is an error that doesn't match it.
	Open(ctx context.Context, name string, version int) (io.ReadCloser, error)
}

// ArtifactVersion is one version of an artifact, which Artifacts lists.
type ArtifactVersion struct {
	// Name is the artifact's name.
	Name string
	// Version is the version's number, from 1, among those saved under the name.
	Version int
	// Type is the media type of its bytes.
	Type string
	// Size is how many bytes it has.
	Size int64
}

// Artifact is a file that a call's result saves in the session.
type Artifact struct {
	// Name is the artifact's name, a plain file name, as session.Artifact's Name describes. Saving a name
	// that the session's current branch already holds makes its next version.
	Name string
	// Type is the media type of Data, kept exactly as given, as session.Artifact's Type describes.
	Type string
	// Data is the artifact's bytes, which may be none.
	Data []byte
}

// Result is what a call returns to the model.
type Result struct {
	// Parts is the result's content, in order: protocol.InputText parts, with text that is valid
	// UTF-8, and protocol.InputImage parts, each a base64 data URL, as protocol.DataURL builds, of
	// image/png, image/jpeg, image/gif, or image/webp, with a Detail of auto, low, high, or none. The
	// model reads an error in place of a result with any other part, an image by an http or https
	// URL included. An empty text part is dropped, and the model reads the others as one text, with
	// a newline between each two; each image is sent after the turn's outputs, in a user message, or
	// as a note when the model takes no images, as agent.Agent.Run's "Media" describes. Empty is an
	// empty result.
	Parts []protocol.ContentPart
	// Artifacts are the files that the call saves in its session, in order, as agent.Agent.Run's "Artifacts"
	// describes. The model reads a line about each after Parts, and never its bytes. The model reads an error
	// in place of a result with an artifact whose Name or Type isn't valid, and none of the result is stored.
	// A name given twice makes two versions.
	Artifacts []Artifact
	// Pin, when it isn't nil, pins the call's output, such as instructions that the model goes on by: the
	// output is never cleared, and follows a summary of the older items word for word, with its call. Nil
	// leaves it unpinned, so a tool may pin one output and not the next. An agent stores the pin with the
	// output, and only where the host vouches for the tool, as agent.Agent.Run's "Pins" describes; from any
	// other tool, whatever it holds is ignored. The model reads an error in place of a result whose Pin isn't
	// valid, and none of the result is stored.
	Pin *Pin
}

// Pin pins the output of one call. The zero value is a pin that nothing replaces. It isn't valid with a
// Version and no Key, or with text that isn't valid UTF-8.
type Pin struct {
	// Key names what the output holds, such as "skill/review": a later pin with the same key, on the same
	// branch of the session, replaces this one, as session.Pin's Key describes. The keys of a session are one
	// space, which its tools, its hooks, and its host share.
	Key string
	// Version says which version of what Key names the output holds, as session.Pin's Version does. Empty
	// gives none.
	Version string
}

// Text returns a Result of one text part, s.
func Text(s string) Result {
	return Result{Parts: []protocol.ContentPart{protocol.InputText{Text: s}}}
}
