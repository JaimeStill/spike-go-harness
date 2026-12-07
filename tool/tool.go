package tool

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"os"

	"github.com/standards-lab/go-ai/protocol"
)

// ErrSuspend is the error a Tool's Run returns, wrapped or not, to suspend its call, as a tool does
// that waits on a decision of its own: the call has no output for now, the answer stops as it does
// at a call a person must decide, and approving the call as the answer resumes runs the tool again.
var ErrSuspend = errors.New("tool: the call waits")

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
}

// Facts are what a tool declares about its calls. Each holds for every call the tool can receive,
// and the zero value declares nothing.
type Facts struct {
	// ReadOnly declares that a call changes nothing.
	ReadOnly bool
	// Destructive declares that a call may destroy what it can't restore.
	Destructive bool
	// ReplaySafe declares that running a call again after a crash does no harm.
	ReplaySafe bool
	// ScratchOnly declares that a call writes only inside its session's scratch directory.
	ScratchOnly bool
}

// Call is one call of a tool, as its Run receives it.
type Call struct {
	// ID is the id of the function call the model made.
	ID string
	// Arguments is the call's JSON object of arguments, after the tool's Normalize.
	Arguments jsontext.Value
	// Scratch is the session's scratch directory, which no path opened through it escapes; nil
	// when the session has none.
	Scratch *os.Root
}

// Result is what a call returns to the model.
type Result struct {
	// Parts is the result's content, in order, each a part a protocol.FunctionCallOutput takes in
	// its OutputParts, with text that is valid UTF-8; the model reads an error in place of a result
	// with any other part. An empty text part is dropped.
	//
	// Every request sends a function call's output whose parts are all text, a tool's or one the
	// host's items hold, as one string: the parts' texts that aren't empty, unchanged, with a newline
	// between each two, and an empty string when there are none. The events, the turns, and the
	// host's items keep the parts.
	Parts []protocol.ContentPart
}

// Text returns a Result of one text part, s.
func Text(s string) Result {
	return Result{Parts: []protocol.ContentPart{protocol.InputText{Text: s}}}
}
