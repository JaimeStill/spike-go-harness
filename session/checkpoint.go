package session

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/standards-lab/go-ai/protocol"
)

const (
	summaryIntroduction = "[Summary of the earlier messages]\n\n" +
		"The earlier messages of this conversation were taken out to save room, and this summary of them stands in their place. " +
		"The person didn't write it. "
	restFollows   = "The messages after it are the rest of the conversation, word for word. "
	pinnedFollows = "The messages after it are some of the earlier ones, which were kept, and then the rest of the conversation, all word for word. "
	summaryUse    = "Where it says that a question is still being answered, go on with that answer. " +
		"An image or a clip that it names by number, such as [image 3], still has that number."
	filesIntroduction = "These files were in your scratch directory when the summary was written, the newest first, each by its path relative to that directory:"
)

// Checkpoint records that the items before one of a branch are summarized from here on, to save room. Their
// entries stay as they are: Session.Branch returns them, and Compacted has the summary in their place. A branch
// that goes on from before the Checkpoint has the items still. Those that the Pins in force at the Checkpoint
// keep follow the summary. Of several on a branch, the last one holds: its summary covers those before it too.
type Checkpoint struct {
	// Summary is the text of the summary. It isn't blank.
	Summary string
	// First is the ID of the first entry kept, which holds an Item. It is on the path to the Checkpoint,
	// after the First of any earlier one there, with an item before it, and every function call before it has
	// its output before it too.
	First string
	// Files are the paths, relative to the session's scratch, of files that were there when the summary was
	// written, in the order the model is told of them. None is empty.
	Files []string
	// More counts the files that were in the scratch beside those of Files.
	More int
	// Before is how many tokens the context was estimated to hold before the Checkpoint.
	Before int
	// After is how many it was estimated to hold after.
	After int
}

func (Checkpoint) data() {}

func (c Checkpoint) check() error {
	switch {
	case strings.TrimSpace(c.Summary) == "":
		return errors.New("a checkpoint has no summary")
	case c.First == "":
		return errors.New("a checkpoint names no first entry kept")
	case c.More < 0 || c.Before < 0 || c.After < 0:
		return fmt.Errorf("a checkpoint counts %d more files, %d tokens before it, and %d after; want none below zero", c.More, c.Before, c.After)
	}
	if slices.Contains(c.Files, "") {
		return errors.New("a checkpoint lists a file with no path")
	}
	return nil
}

func (c Checkpoint) on(path []node) error {
	var items []protocol.Item
	place := map[string]int{}
	kept := 0
	for _, n := range path {
		switch data := n.Data.(type) {
		case Item:
			place[n.ID] = len(items)
			items = append(items, data.Item)
		case Checkpoint:
			kept = place[data.First]
		}
	}
	first, ok := place[c.First]
	if !ok {
		return fmt.Errorf("a checkpoint keeps from entry %q, which isn't an item on its path", c.First)
	}
	if first <= kept {
		return fmt.Errorf("a checkpoint keeps from entry %q, which leaves nothing new to summarize before it", c.First)
	}
	if open := Unanswered(items[:first]); len(open) > 0 {
		return fmt.Errorf("a checkpoint keeps from entry %q, which parts call %q from its output", c.First, open[0].CallID)
	}
	return nil
}

func (c Checkpoint) item(pinned bool) Item {
	var text strings.Builder
	follows := restFollows
	if pinned {
		follows = pinnedFollows
	}
	text.WriteString(summaryIntroduction + follows + summaryUse + "\n\n<summary>\n" + c.Summary + "\n</summary>")
	if len(c.Files) > 0 {
		text.WriteString("\n\n" + filesIntroduction + "\n- " + strings.Join(c.Files, "\n- "))
		if c.More > 0 {
			fmt.Fprintf(&text, "\nand %d more", c.More)
		}
	}
	return Item{Item: protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: text.String()}}}}
}
