package session

import (
	"errors"
	"fmt"

	"github.com/standards-lab/go-ai/protocol"
)

// Pin records that an entry's Item is kept for the model whole: no Clearing after the Pin names it, and each
// Checkpoint after the Pin has it follow the summary, word for word. The function Pinned says what is kept
// with it. A host pins an entry by appending a Pin to the session's current branch with Session.Append, at any
// time that no answer runs on the session. Nothing removes a Pin, but a branch that goes on from before it
// doesn't have it.
//
// A Pin changes nothing that the model is sent until the next compaction. It doesn't restore an output that a
// Clearing already names, which stays a note. An Item that a Checkpoint before the Pin has summarized comes
// back with the next Checkpoint.
//
// A pinned system or developer message then comes after the summary, where Anthropic's Messages API takes
// none.
type Pin struct {
	// Entry is the ID of the entry pinned. It holds an Item, is on the path to the Pin, and may be one that an
	// earlier Pin names. The Item isn't a protocol.Reasoning, which is kept with what it led to alone.
	Entry string
}

func (Pin) data() {}

func (p Pin) check() error {
	if p.Entry == "" {
		return errors.New("a pin names no entry")
	}
	return nil
}

func (p Pin) on(path []node) error {
	for _, n := range path {
		item, ok := n.Data.(Item)
		if !ok || n.ID != p.Entry {
			continue
		}
		if _, ok := item.Item.(protocol.Reasoning); ok {
			return fmt.Errorf("a pin names entry %q, which is reasoning; pin the message or the call it led to", p.Entry)
		}
		return nil
	}
	return fmt.Errorf("a pin names entry %q, which isn't an item on its path", p.Entry)
}

// Pinned returns the IDs of the entries that the Pins of branch keep, a whole branch as Session.Branch returns
// it: each entry that a Pin names, and the entries it can't be sent without. A function call and its output
// are kept together, whichever of them is pinned, and the other calls of the same reply aren't kept with
// them. A call, or a message of the assistant's, is kept with the reasoning just ahead of it in its reply,
// which the Responses API requires. An output that names no call goes with the call that Session.Unanswered's
// rule gives it.
func Pinned(branch []Entry) map[string]bool {
	pinned := map[string]bool{}
	for _, e := range branch {
		if pin, ok := e.Data.(Pin); ok {
			pinned[pin.Entry] = true
		}
	}
	if len(pinned) == 0 {
		return pinned
	}
	for entry, other := range pairs(branch) {
		if pinned[entry] {
			pinned[other] = true
		}
	}
	for i, e := range branch {
		if pinned[e.ID] && ofReply(e) {
			for _, r := range reasoningAhead(branch[:i]) {
				pinned[r.ID] = true
			}
		}
	}
	return pinned
}

func pairs(branch []Entry) map[string]string {
	pairs := map[string]string{}
	var calls turnCalls
	for _, e := range branch {
		after, err := calls.after(node{Entry: e})
		if err != nil {
			continue
		}
		item, _ := e.Data.(Item)
		if _, ok := item.Item.(protocol.FunctionCallOutput); ok {
			left := map[string]bool{}
			for _, c := range after {
				left[c.Entry] = true
			}
			for _, c := range calls.open() {
				if !left[c.Entry] {
					pairs[e.ID], pairs[c.Entry] = c.Entry, e.ID
				}
			}
		}
		calls = after
	}
	return pairs
}

func reasoningAhead(branch []Entry) []Entry {
	end := len(branch)
	for end > 0 && ofReply(branch[end-1]) && !isReasoning(branch[end-1]) {
		end--
	}
	start := end
	for start > 0 && isReasoning(branch[start-1]) {
		start--
	}
	return branch[start:end]
}

func ofReply(e Entry) bool {
	item, _ := e.Data.(Item)
	switch item := item.Item.(type) {
	case protocol.Reasoning, protocol.FunctionCall:
		return true
	case protocol.Message:
		return item.Role == protocol.RoleAssistant
	}
	return false
}

func isReasoning(e Entry) bool {
	item, _ := e.Data.(Item)
	_, ok := item.Item.(protocol.Reasoning)
	return ok
}
