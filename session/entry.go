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
	// Copied is true when Session.Fork copied the entry into its session. A copied Response's usage was
	// spent in the session it came from, so a total over several sessions skips it.
	Copied bool
	// Data is what the entry holds.
	Data Data
}

func (e Entry) clone() Entry {
	switch data := e.Data.(type) {
	case Item:
		e.Data = data.Clone()
	case Stop:
		e.Data = data.clone()
	}
	return e
}

// Data is what an entry holds. The set is closed: Item, Response, and Stop, each by value.
type Data interface {
	data()
}

// Item is an item of the conversation, the only data the model is sent.
type Item struct {
	// Item is one of go-ai's item types, by value.
	Item protocol.Item
}

func (Item) data() {}

// Clone returns a copy of i that shares no memory with it.
func (i Item) Clone() Item {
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

// Response records a completed model call.
type Response struct {
	// Call is the model call's place in its answer, from 1.
	Call int
	// Model is the model that answered, as the endpoint reports it.
	Model string
	// Usage counts the tokens of the call.
	Usage protocol.Usage
	// Took is how long the call took.
	Took time.Duration
}

func (Response) data() {}

// Stop records that an answer stopped at calls with no output. It holds each call exactly as the
// item before it on the branch does, and follows the outputs of the turn's other calls.
//
// A Stop decides which of the turn's calls wait, where calls that share an id leave it open: the calls
// it lists wait, and the outputs before it answer the others. An output after it answers the first
// call still waiting with its call id. A call that the Stop lists is answered all the same when the
// outputs before it leave no other call with its id to answer, and a call of an earlier turn that was
// answered stays so.
type Stop struct {
	// Pending holds the calls awaiting a person's decision, in order.
	Pending []Pending
	// Suspended holds the calls whose tools suspended them, in order.
	Suspended []protocol.FunctionCall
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

// Pending is a function call the policy asks a person to decide.
type Pending struct {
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
