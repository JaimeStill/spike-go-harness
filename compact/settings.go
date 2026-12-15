package compact

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

const (
	// DefaultReserve is the reserve of Settings whose Reserve is zero, in tokens.
	DefaultReserve = 16_384
	// DefaultKeep is how much Settings whose Keep is zero keep, in tokens.
	DefaultKeep = 20_000
)

// Settings say when a session's context is compacted and how much of it stays, in tokens. The zero value
// compacts nothing.
type Settings struct {
	// Window is the most tokens the model takes in one call, its reply included. Zero leaves compaction
	// off.
	Window int
	// Reserve is how much of the Window is left free for the reply: a context past the Window less the
	// Reserve is compacted. Zero is DefaultReserve.
	Reserve int
	// Keep is how many of the context's newest tokens are left as they are, the item that reaches the count
	// kept whole, and the rest of its turn kept from being summarized. Zero is DefaultKeep. One at or past the
	// Window less the Reserve can leave a context that is past its limit with nothing to clear or to
	// summarize, and so can what the session's pins keep beside them. One that leaves too little of it for the
	// instructions, the tools, and a summary has a new summary written ahead of nearly every model call.
	Keep int
}

func (s Settings) reserve() int { return cmp.Or(s.Reserve, DefaultReserve) }

func (s Settings) keep() int { return cmp.Or(s.Keep, DefaultKeep) }

// Validate returns an error when s can't work: a field is negative, or the reserve takes the whole of a
// Window that isn't zero.
func (s Settings) Validate() error {
	for _, field := range []struct {
		name  string
		value int
	}{{"Window", s.Window}, {"Reserve", s.Reserve}, {"Keep", s.Keep}} {
		if field.value < 0 {
			return fmt.Errorf("compact: Settings.%s is %d; want none below zero", field.name, field.value)
		}
	}
	if s.Window > 0 && s.reserve() >= s.Window {
		return fmt.Errorf("compact: a reserve of %d tokens leaves nothing of a window of %d; set a Reserve below the Window", s.reserve(), s.Window)
	}
	return nil
}

// Limit returns the most tokens that a context holds without being compacted: the Window less the reserve. It
// is zero when the Window is.
func (s Settings) Limit() int {
	if s.Window == 0 {
		return 0
	}
	return s.Window - s.reserve()
}

// Passed reports whether a context of tokens, as Estimate returns them, is to be compacted: whether it is
// past Limit. It never is when the Window is zero.
func (s Settings) Passed(tokens int) bool {
	return s.Window > 0 && tokens > s.Limit()
}

// Clearing returns the session.Clearing that makes room in the context of branch, a whole branch as
// session.Session.Branch returns it, and whether there is anything to clear. It names each output that is
// older than the newest tokens s keeps, counted as Estimate counts them, but for these:
//
//   - An output that the model hasn't read: one stored after the branch's last session.Response, whichever
//     model replied. ClearingUnread names it.
//   - An output that session.Pinned has, whether it is pinned itself or its call is.
//   - An output that a hook or the host added. It is known by its session.Item's empty Answers, which an
//     output stored before outputs named their calls has too.
//   - An output of a tool that keeps reports true of, given the name the call has.
//   - An output no longer than the note in its place, one cleared already among them.
//
// keeps must not be nil.
func (s Settings) Clearing(branch []session.Entry, keeps func(tool string) bool) (clearing session.Clearing, ok bool) {
	last := 0
	for i, e := range branch {
		if _, ok := e.Data.(session.Response); ok {
			last = i
		}
	}
	unread := map[string]bool{}
	for _, e := range branch[last:] {
		unread[e.ID] = true
	}
	return s.clearing(branch, keeps, unread)
}

// ClearingUnread is Clearing with the outputs that the model hasn't read among those it may name. It is the
// last resort for a context that is still past its limit once Summary has had its turn, such as one turn of
// several large outputs.
func (s Settings) ClearingUnread(branch []session.Entry, keeps func(tool string) bool) (clearing session.Clearing, ok bool) {
	return s.clearing(branch, keeps, nil)
}

func (s Settings) clearing(branch []session.Entry, keeps func(tool string) bool, spared map[string]bool) (clearing session.Clearing, ok bool) {
	context := session.Compacted(branch)
	older := context[:s.oldest(context)]
	calls := map[string]string{}
	for _, e := range older {
		if call, ok := e.Data.(session.Item).Item.(protocol.FunctionCall); ok {
			calls[e.ID] = call.Name
		}
	}
	pinned := session.Pinned(branch)
	var candidates []string
	for _, e := range older {
		if name, answers := calls[e.Data.(session.Item).Answers]; answers && !keeps(name) && !spared[e.ID] && !pinned[e.ID] {
			candidates = append(candidates, e.ID)
		}
	}
	after := session.Compacted(append(slices.Clip(branch), session.Entry{Data: session.Clearing{Outputs: candidates}}))
	for i, e := range older {
		if tokensOf(after[i:i+1]) < tokensOf(older[i:i+1]) {
			clearing.Outputs = append(clearing.Outputs, e.ID)
		}
	}
	return clearing, len(clearing.Outputs) > 0
}

func (s Settings) oldest(context []session.Entry) int {
	at := len(context)
	for kept := 0; at > 0 && kept < s.keep(); at-- {
		kept += tokensOf(context[at-1 : at])
	}
	return at
}
