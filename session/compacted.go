package session

import (
	"errors"
	"fmt"
	"strings"

	"github.com/standards-lab/go-ai/protocol"
)

const clearedNote = "[output cleared to save room: the call can be made again if its result is needed]"

// Clearing records that outputs of function calls are left out of what the model is sent from here on, to
// save room. Their entries stay as they are: Session.Branch returns them whole, and Compacted has a note in
// place of each. A branch that goes on from before the Clearing has the outputs still.
type Clearing struct {
	// Outputs are the IDs of the entries whose Items are the outputs, each once. There is at least one.
	// Each is on the path to the Clearing, and may be one that an earlier Clearing names. None is one that
	// the function Pinned returns there, or whose Item has KeepOutput.
	Outputs []string
}

func (Clearing) data() {}

func (c Clearing) check() error {
	if len(c.Outputs) == 0 {
		return errors.New("a clearing names no output")
	}
	named := map[string]bool{}
	for _, id := range c.Outputs {
		if id == "" || named[id] {
			return fmt.Errorf("a clearing names entry %q, which is empty or named before", id)
		}
		named[id] = true
	}
	return nil
}

func (c Clearing) on(path []node) error {
	outputs, kept := map[string]bool{}, map[string]bool{}
	branch := make([]Entry, len(path))
	for i, n := range path {
		branch[i] = n.Entry
		item, _ := n.Data.(Item)
		_, outputs[n.ID] = item.Item.(protocol.FunctionCallOutput)
		kept[n.ID] = item.KeepOutput
	}
	pinned := Pinned(branch)
	for _, id := range c.Outputs {
		if !outputs[id] {
			return fmt.Errorf("a clearing names entry %q, which isn't a function call output on its path", id)
		}
		if pinned[id] {
			return fmt.Errorf("a clearing names entry %q, which is pinned on its path", id)
		}
		if kept[id] {
			return fmt.Errorf("a clearing names entry %q, which is an output to keep", id)
		}
	}
	return nil
}

// Compacted returns what the model is sent of branch, a whole branch as Session.Branch returns it: the
// entries that hold an Item, in order, but for what the branch's Checkpoints and Clearings leave out. On a
// branch with neither, the items are all as they are stored.
//
// With a Checkpoint, the last one's entry comes first, then the items before its First that Pinned returns for
// the branch up to the Checkpoint, whatever Pins follow it, each once, and then the items from its First on.
// As its Data the Checkpoint's entry has an Item in the Checkpoint's place: one message that says it is a
// summary of earlier messages, and holds the Summary and the Files. It has the user role, the one that every
// endpoint takes as a conversation's first message. An assistant's message isn't taken there by Anthropic's
// Messages API, and a system or developer message would give what the history quotes the standing of
// instructions.
//
// Each output that a Clearing names is a note, whether the Clearing came before the Checkpoint or after it.
// The note says that the output was cleared and that the call can be made again, and keeps the output's
// ArtifactVersion.Line of each of its Artifacts. It has none of the output's images, and its entry has no
// Blobs.
//
// What is left out holds images, clips, and artifacts too, so number them from branch, as Media and
// Artifacts do, and not from what Compacted returns, which shares its memory with branch.
func Compacted(branch []Entry) []Entry {
	cleared := map[string]bool{}
	var context []Entry
	var last Checkpoint
	var pinned map[string]bool
	at := -1
	for i, e := range branch {
		switch data := e.Data.(type) {
		case Clearing:
			for _, id := range data.Outputs {
				cleared[id] = true
			}
		case Checkpoint:
			last, at = data, i
		}
	}
	if at >= 0 {
		context, pinned = []Entry{branch[at]}, Pinned(branch[:at])
	}
	lines := map[string][]string{}
	if len(cleared) > 0 {
		for _, v := range Artifacts(branch) {
			lines[v.Entry] = append(lines[v.Entry], v.Line())
		}
	}
	kept := at < 0
	for _, e := range branch {
		if !kept && e.ID == last.First {
			kept = true
			context[0].Data = last.item(len(context) > 1)
		}
		item, ok := e.Data.(Item)
		if !ok || !kept && !pinned[e.ID] {
			continue
		}
		if cleared[e.ID] {
			e.Data = item.cleared(lines[e.ID])
		}
		context = append(context, e)
	}
	return context
}

func (i Item) cleared(artifacts []string) Item {
	out, ok := i.Item.(protocol.FunctionCallOutput)
	if !ok {
		return i
	}
	said := []string{out.Output}
	for _, part := range out.OutputParts {
		if text, ok := part.(protocol.InputText); ok {
			said = append(said, text.Text)
		}
	}
	whole := strings.Join(said, "\n")
	note := []string{clearedNote}
	for _, line := range artifacts {
		if strings.Contains(whole, line) {
			note = append(note, line)
		}
	}
	out.Output, out.OutputParts = strings.Join(note, "\n"), nil
	i.Item, i.Blobs = out, nil
	return i
}
