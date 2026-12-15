package session

import (
	"errors"
	"fmt"

	"github.com/standards-lab/go-ai/protocol"
)

// Pin records that an entry's Item is kept for the model whole: no Clearing after the Pin names it, and each
// Checkpoint after the Pin has it follow the summary, word for word. The function Pinned says what is kept with
// it. A host pins an entry by appending a Pin to the session's current branch with Session.Append, at any time
// that no answer runs on the session. A Pin with no Key is never removed, and one with a Key is until a later
// Pin on its branch has the same Key. A branch that goes on from before a Pin doesn't have it, and so still has
// the one it replaced.
//
// A Pin changes nothing that the model is sent until the next compaction. It doesn't restore an output that a
// Clearing already names, which stays a note. An Item that a Checkpoint before the Pin has summarized comes
// back with the next Checkpoint. In the same way, an Item whose Pin is replaced stays where it is until the
// next compaction, which clears or summarizes it as it does any other.
//
// A pinned system or developer message then comes after the summary, where Anthropic's Messages API takes
// none.
type Pin struct {
	// Entry is the ID of the entry pinned. It holds an Item, is on the path to the Pin, and may be one that an
	// earlier Pin names. The Item isn't a protocol.Reasoning, which is kept with what it led to alone.
	Entry string
	// Ahead names the entry in place of Entry when one append adds both it and the Pin, since the entry has no
	// ID before then: the entry is the one this many places before the Pin, 1 for the one just before it.
	// Session.Append sets Entry from it, and refuses a Pin that has both, or whose Ahead is below zero or
	// reaches past the append's first entry. It is 0 in a stored entry.
	Ahead int
	// Key names what the entry holds, such as "skill/review". Of the Pins of a branch that share a Key, the
	// last one alone is in force, and those before it keep nothing. An empty one shares with no other, so
	// nothing replaces the Pin. A Pin stored at version 1 of its record has none.
	Key string
	// Version says which version of what Key names the entry holds, in any form the host likes. Nothing here
	// compares it: a later Pin with the Key replaces this one whatever their Versions are. It is empty when
	// there is none to give, and always without a Key.
	Version string
}

func (Pin) data() {}

func (p Pin) check() error {
	if p.Entry == "" {
		return errors.New("a pin names no entry")
	}
	if p.Key == "" && p.Version != "" {
		return fmt.Errorf("a pin has the version %q and no key", p.Version)
	}
	return nil
}

func (p Pin) resolve(ahead []node) (Pin, error) {
	switch {
	case p.Ahead == 0:
		return p, nil
	case p.Entry != "":
		return Pin{}, fmt.Errorf("a pin names entry %q, and one %d ahead of it too; want one of them", p.Entry, p.Ahead)
	case p.Ahead < 0 || p.Ahead > len(ahead):
		return Pin{}, fmt.Errorf("a pin names an entry %d ahead of it, with %d there in its append", p.Ahead, len(ahead))
	}
	p.Entry, p.Ahead = ahead[len(ahead)-p.Ahead].ID, 0
	return p, nil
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

// Keyed returns the Pin in force for each Key on branch, a whole branch as Session.Branch returns it: the last
// one with the Key. It leaves out the Pins with no Key, which are all in force.
func Keyed(branch []Entry) map[string]Pin {
	keyed := map[string]Pin{}
	for _, e := range branch {
		if pin, ok := e.Data.(Pin); ok && pin.Key != "" {
			keyed[pin.Key] = pin
		}
	}
	return keyed
}

// Pinned returns the IDs of the entries that the Pins of branch keep, a whole branch as Session.Branch returns
// it: each entry that a Pin in force names, one with no Key or one that Keyed returns, and the entries it can't
// be sent without. A function call and its output are kept together, whichever of them is pinned, and the other
// calls of the same reply aren't kept with them. A call, or a message of the assistant's, is kept with the
// reasoning just ahead of it in its reply, which the Responses API requires. An output that names no call goes
// with the call that Session.Unanswered's rule gives it.
func Pinned(branch []Entry) map[string]bool {
	pinned := map[string]bool{}
	for _, pin := range Keyed(branch) {
		pinned[pin.Entry] = true
	}
	for _, e := range branch {
		if pin, ok := e.Data.(Pin); ok && pin.Key == "" {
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
