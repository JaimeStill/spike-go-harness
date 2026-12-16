package session

import (
	"encoding/json/jsontext"
	"slices"
	"time"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/store"
)

// Entry is one entry of a session. Entries never change once stored.
type Entry struct {
	// ID identifies the entry in its session. A fork's copy of an entry has the same one.
	ID string
	// Parent is the ID of the entry this one follows; empty for one that starts a root.
	Parent string
	// Position is the session's position just after the entry, so a Sessions.Read after it starts at
	// what was stored next.
	Position store.Position
	// Time is when the entry was appended, in UTC.
	Time time.Time
	// Copied is true when Session.Fork copied the entry into its session. A copied Response's or Usage's
	// tokens were spent in the session it came from, so a total skips them.
	Copied bool
	// Data is what the entry holds.
	Data Data
}

// Clone returns a copy of e that shares no memory with it.
func (e Entry) Clone() Entry {
	switch data := e.Data.(type) {
	case Item:
		e.Data = data.Clone()
	case Stop:
		e.Data = data.clone()
	case ToolStart:
		data.Arguments = slices.Clone(data.Arguments)
		e.Data = data
	case Clearing:
		data.Outputs = slices.Clone(data.Outputs)
		e.Data = data
	case Checkpoint:
		data.Files = slices.Clone(data.Files)
		e.Data = data
	}
	return e
}

// Data is what an entry holds. The set is closed: Item, Response, Usage, Stop, Begin, End, ToolStart,
// Clearing, Checkpoint, and Pin, each by value.
type Data interface {
	data()
}

// Item is an item of the conversation, the only data the model is sent. Compacted returns a branch's as they
// are sent once a Clearing or a Checkpoint follows them.
type Item struct {
	// Item is one of go-ai's item types, by value.
	Item protocol.Item
	// Answers is the ID of the entry of the call that Item, a function call output, answers, as OpenCall's
	// Entry has it. The call is on the path to the output, has no output there, and has the output's call
	// id. With an empty one the output is matched to a call by its call id, as Session.Unanswered says,
	// which can't tell calls that share an id apart. It is empty for every other item.
	Answers string
	// Blobs refers to the bytes of Item's images and audio clips, which the session keeps apart from its
	// entries, in the order of their parts. In a stored entry, the part of each is as it was given but for
	// its bytes: a protocol.InputImage has no ImageURL, and a protocol.InputAudio no Data. Session.Part
	// and Sessions.Part return such a part whole. An image given as a URL to fetch, and a clip with no
	// Data, have no bytes to keep apart, and no Blob. Neither does a part stored before version 3 of its
	// record, which still holds its bytes. Session.Append fills Blobs, and refuses an Item that has any.
	Blobs []Blob
	// Artifacts are the files that Item, a function call output, came with, in order; every other item has
	// none. Session.Append refuses one that Artifact's documentation doesn't allow. An artifact saved under
	// a name that the branch already holds is that name's next version, as the function Artifacts numbers
	// them.
	Artifacts []Artifact
	// KeepOutput records that Item, a function call output, is never cleared: no Clearing names it. An agent
	// sets it on the output of a tool that declares tool.Facts.KeepOutput, when the host vouches for the tool,
	// so the declaration holds for the output wherever the session goes on, whether or not the tool is still
	// offered there. A Checkpoint may summarize the output still. It is false for every other item.
	KeepOutput bool
	// Input records that Item was given to an answer as new input, such as a person's message. An agent sets it
	// on each item of its agent.Answer.Input, and a host that appends a person's message itself may too. It is
	// false for what the answer brought: the model's reply, the output of a call, and the items of a background
	// task or a hook, which may have the user role as well. It is false for an item stored before version 5 of
	// its record, whatever it was.
	Input bool
	// SavedBy is the role that saved Item's Artifacts, all of them: protocol.RoleUser when a person did, which
	// a host sets on an output it appends, or protocol.RoleAssistant when a tool the model called did. An empty
	// one means protocol.RoleAssistant: an agent leaves it so, as does an item stored before version 6 of its
	// record. Either is kept as given, and an ArtifactVersion has the role in full. Session.Append refuses any
	// other role, and a role on an item with no Artifacts.
	SavedBy protocol.Role
}

func (Item) data() {}

// Clone returns a copy of i that shares no memory with it.
func (i Item) Clone() Item {
	i.Blobs, i.Artifacts = slices.Clone(i.Blobs), cloneArtifacts(i.Artifacts)
	switch item := i.Item.(type) {
	case protocol.Message:
		item.Content = cloneParts(item.Content)
		i.Item = item
	case protocol.FunctionCallOutput:
		item.OutputParts = cloneParts(item.OutputParts)
		i.Item = item
	case protocol.Reasoning:
		item.Content = slices.Clone(item.Content)
		item.Summary = slices.Clone(item.Summary)
		i.Item = item
	}
	return i
}

func cloneParts(parts []protocol.ContentPart) []protocol.ContentPart {
	c := slices.Clone(parts)
	for i := range c {
		if audio, ok := c[i].(protocol.InputAudio); ok {
			audio.Data = slices.Clone(audio.Data)
			c[i] = audio
		}
	}
	return c
}

// Blob refers to the bytes of one image or audio clip of an Item, and says what they are without reading
// them.
type Blob struct {
	// Part is the index of the bytes' part in its message's Content or its function call output's
	// OutputParts.
	Part int
	// Type is the bytes' media type: the one an image's data URL names, such as "image/png", or a clip's
	// format, "audio/wav" or "audio/mpeg". A clip of any other format has "application/octet-stream".
	Type string
	// Size is how many bytes there are.
	Size int64
}

// Response records a completed model call of an answer. A request to a model that isn't one, such as a
// handoff's, is recorded as a Usage.
type Response struct {
	// Call is the model call's place in its answer, from 1.
	Call int
	// Model is the model that answered, as the endpoint reports it, or the name the request gave when it
	// reports none.
	Model string
	// Usage counts the tokens of the call.
	Usage protocol.Usage
	// Took is how long the call took.
	Took time.Duration
}

func (Response) data() {}

// Usage records what one request to a model used that isn't a model call of the answer, such as a hook's
// handoff to another model or the request that wrote a Checkpoint's summary. It follows what the request
// brought into the session. It is neither a reply nor input, so an answer whose branch ends with one goes on
// from what comes before it.
type Usage struct {
	// Model is the model that replied, as the endpoint reports it, or the name the request gave when it
	// reports none.
	Model string
	// Tokens counts the tokens of the request, as the endpoint reports them.
	Tokens protocol.Usage
}

func (Usage) data() {}

// Stop records that calls wait with no output. It names each by the ID of its entry, and holds the
// call exactly as that entry does. A call it lists waits from there until an output answers it or a
// ToolStart starts it. A Stop may list a call that already waits, which then goes on waiting as this Stop
// has it. It changes no call it doesn't list, so one that an earlier Stop listed goes on waiting too.
//
// Calls settled after a Stop are still in it: Session.Waiting returns those that wait now.
//
// Session.Append refuses a Stop unless each call it lists has no output on the path to the Stop, is the
// call its entry holds, and is listed once in it. A call and the Stop that lists it are therefore two
// appends.
//
// Stops and outputs stored before either named entries, at version 1 of their kinds, are read by the rule
// they were stored under. Such a Stop has an empty Entry for each call, and matches a call by its value.
// Such an output answers the first call with its call id that waits, or else the last one. When the next
// Stop lists that call, with no other call between, the output answers another with that id that the
// Stop doesn't list, and only when there is none does it answer the listed one, which then doesn't wait.
// Entries stored since go on from the calls that leaves open, by their own rule, and Session.Waiting
// returns those that wait with their entries.
type Stop struct {
	// Pending holds the calls awaiting a person's decision, in order.
	Pending []Pending
	// Suspended holds the calls whose tools suspended them, in order.
	Suspended []Suspended
}

func (Stop) data() {}

func (s Stop) clone() Stop {
	s.Pending = slices.Clone(s.Pending)
	for i := range s.Pending {
		s.Pending[i] = s.Pending[i].Clone()
	}
	s.Suspended = slices.Clone(s.Suspended)
	return s
}

// Begin records that an answer began. Session.Unfinished is true from a Begin to the next End or move.
type Begin struct{}

func (Begin) data() {}

// End records that an answer ended.
type End struct {
	// Outcome is how the answer ended.
	Outcome Outcome
}

func (End) data() {}

// Outcome is how an answer ended: Finished, Stopped, Failed, or Cancelled.
type Outcome string

const (
	// Finished is the outcome of an answer that ran to its end.
	Finished Outcome = "finished"
	// Stopped is the outcome of an answer that stopped at calls that wait.
	Stopped Outcome = "stopped"
	// Failed is the outcome of an answer that an error or a panic ended.
	Failed Outcome = "failed"
	// Cancelled is the outcome of an answer that was cancelled.
	Cancelled Outcome = "cancelled"
)

func (o Outcome) known() bool {
	return o == Finished || o == Stopped || o == Failed || o == Cancelled
}

// ToolStart records that a function call's tool is about to run. It holds no copy of the call. The call
// is then cut off until an output answers it or a Stop lists it, and a call may be started again while
// it has no output.
type ToolStart struct {
	// Entry is the ID of the call's entry, as OpenCall's Entry has it. The call is on the path to the
	// ToolStart and has no output there.
	Entry string
	// Arguments is the JSON object of arguments the tool runs with, after its Normalize. It keeps its
	// exact bytes.
	Arguments jsontext.Value
	// RunKey is the key the tool gets as its tool.Call's RunKey, the same when a crash makes the call
	// start again. It is required.
	RunKey string
}

func (ToolStart) data() {}

// Pending is a function call the policy asks a person to decide.
type Pending struct {
	// Entry is the ID of the call's entry, as OpenCall's Entry has it.
	Entry string
	// Call is the function call as the model made it.
	Call protocol.FunctionCall
	// Arguments is the call's JSON object of arguments, after its tool's Normalize.
	Arguments jsontext.Value
	// Value is the call's value of its tool's permission key, as policy.Call.Value returns it;
	// empty when the tool declares no key or the call doesn't name it.
	Value string
	// Always is the rule that approving the call for good adds, as policy.Always returns it; nil when
	// it gives none. The host adds it to its own rules before it resumes.
	Always *policy.Rule
}

// Clone returns a copy of p that shares no memory with it.
func (p Pending) Clone() Pending {
	p.Arguments = slices.Clone(p.Arguments)
	if p.Always != nil {
		always := *p.Always
		always.Values = slices.Clone(always.Values)
		p.Always = &always
	}
	return p
}

// Suspended is a function call whose tool suspended it.
type Suspended struct {
	// Entry is the ID of the call's entry, as OpenCall's Entry has it.
	Entry string
	// Call is the function call as the model made it.
	Call protocol.FunctionCall
}
