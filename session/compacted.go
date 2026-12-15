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
	// Each is on the path to the Clearing, and may be one that an earlier Clearing names.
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
	outputs := map[string]bool{}
	for _, n := range path {
		item, _ := n.Data.(Item)
		_, outputs[n.ID] = item.Item.(protocol.FunctionCallOutput)
	}
	for _, id := range c.Outputs {
		if !outputs[id] {
			return fmt.Errorf("a clearing names entry %q, which isn't a function call output on its path", id)
		}
	}
	return nil
}

// Compacted returns what the model is sent of branch, a whole branch as Session.Branch returns it: the
// entries that hold an Item, in order, with each output that a Clearing names as a note. The note says that
// the output was cleared and that the call can be made again, and keeps the output's ArtifactVersion.Line
// of each of its Artifacts. It has none of the output's images, and its entry has no Blobs. On a branch with
// no Clearing, the items are all as they are stored.
//
// A cleared output has fewer parts than its entry, so number images, clips, and artifacts from branch, as
// Media and Artifacts do, and not from what Compacted returns, which shares its memory with branch.
func Compacted(branch []Entry) []Entry {
	cleared := map[string]bool{}
	for _, e := range branch {
		if clearing, ok := e.Data.(Clearing); ok {
			for _, id := range clearing.Outputs {
				cleared[id] = true
			}
		}
	}
	lines := map[string][]string{}
	if len(cleared) > 0 {
		for _, v := range Artifacts(branch) {
			lines[v.Entry] = append(lines[v.Entry], v.Line())
		}
	}
	var context []Entry
	for _, e := range branch {
		item, ok := e.Data.(Item)
		if !ok {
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
