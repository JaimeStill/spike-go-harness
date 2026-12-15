package session_test

import (
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

const introduction = `[Summary of the earlier messages]

The earlier messages of this conversation were taken out to save room, and this summary of them stands in their place. The person didn't write it. The messages after it are the rest of the conversation, word for word. Where it says that a question is still being answered, go on with that answer. An image or a clip that it names by number, such as [image 3], still has that number.

<summary>
`

func said(t *testing.T, context []session.Entry) string {
	t.Helper()
	var all []string
	for _, e := range context {
		switch item := e.Data.(session.Item).Item.(type) {
		case protocol.Message:
			text := item.Content[0].(protocol.InputText).Text
			if summary, ok := strings.CutPrefix(text, introduction); ok {
				text = "<" + strings.TrimSuffix(summary, "\n</summary>") + ">"
			}
			all = append(all, text)
		case protocol.FunctionCall:
			all = append(all, "call "+item.CallID)
		case protocol.FunctionCallOutput:
			all = append(all, "output "+outputTexts([]session.Entry{e}))
		}
	}
	return strings.Join(all, ", ")
}

func TestACheckpointPutsItsSummaryInPlaceOfWhatCameBeforeTheFirstEntryKept(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		first := add(t, s, text("a"), item(call("c1", "{}")))
		add(t, s, answering(first[1], protocol.InputText{Text: "one"}))
		kept := add(t, s, session.Begin{}, item(call("c2", "{}")), session.Response{Call: 1})[1]
		out := add(t, s, answering(kept, protocol.InputText{Text: "two"}))[0]
		add(t, s, session.Clearing{Outputs: []string{out.ID}})
		whole := s.Branch()

		stored := add(t, s, session.Checkpoint{Summary: "S1", First: kept.ID}, session.Usage{Model: "m"}, text("b"))
		equal(t, "the branch", s.Branch(), append(whole, stored...))
		want := "<S1>, call c2, output " + cleared + ", b"
		for what, branch := range map[string][]session.Entry{"the session": s.Branch(), "reopened": open(t, handle(), s.ID()).Branch()} {
			context := session.Compacted(branch)
			equal(t, what, said(t, context), want)
			if context[0].ID != stored[0].ID || context[0].Data.(session.Item).Item.(protocol.Message).Role != protocol.RoleUser {
				t.Errorf("%s starts with %+v, want the checkpoint's entry as a user message", what, context[0])
			}
		}

		forked, err := s.Fork(t.Context(), handle(), stored[2].ID)
		if err != nil {
			t.Fatal(err)
		}
		equal(t, "a fork", said(t, session.Compacted(open(t, handle(), forked.ID()).Branch())), want)

		add(t, s, session.Checkpoint{Summary: "S2", First: stored[2].ID}, text("c"))
		equal(t, "after a second", said(t, session.Compacted(s.Branch())), "<S2>, b, c")
		move(t, s, out.ID)
		equal(t, "before the first", said(t, session.Compacted(s.Branch())), "a, call c1, output one, call c2, output two")
	})
}

func TestWhatTheModelIsToldOfTheScratchFiles(t *testing.T) {
	const files = "\n</summary>\n\nThese files were in your scratch directory when the summary was written, the newest first, each by its path relative to that directory:\n- b/new.txt\n- old.txt"
	for _, c := range []struct {
		checkpoint session.Checkpoint
		want       string
	}{
		{session.Checkpoint{}, "\n</summary>"},
		{session.Checkpoint{More: 3}, "\n</summary>"},
		{session.Checkpoint{Files: []string{"b/new.txt", "old.txt"}}, files},
		{session.Checkpoint{Files: []string{"b/new.txt", "old.txt"}, More: 12}, files + "\nand 12 more"},
	} {
		s := create(t, inMemory())
		c.checkpoint.Summary, c.checkpoint.First = "Two\nlines.", add(t, s, text("a"), text("b"))[1].ID
		add(t, s, c.checkpoint)
		equal(t, "the message", texts([]protocol.Item{session.Compacted(s.Branch())[0].Data.(session.Item).Item}), introduction+"Two\nlines."+c.want)
	}
}

func TestACheckpointThatItsDocumentationDoesNotAllowIsRefused(t *testing.T) {
	s := create(t, inMemory())
	first := add(t, s, text("a"), text("b"), item(call("c", "{}")))
	out := add(t, s, answering(first[2], protocol.InputText{Text: "one"}))[0]
	other := add(t, s, text("elsewhere"))[0]
	move(t, s, out.ID)
	begun := add(t, s, session.Begin{})[0]
	add(t, s, session.Checkpoint{Summary: "S", First: first[1].ID})
	last := add(t, s, text("c"))[0]
	before := s.Branch()
	for what, c := range map[string]struct {
		checkpoint session.Checkpoint
		says       string
	}{
		"no summary":                        {session.Checkpoint{First: last.ID}, "no summary"},
		"a blank summary":                   {session.Checkpoint{Summary: " \n", First: last.ID}, "no summary"},
		"no first entry":                    {session.Checkpoint{Summary: "S"}, "names no first entry"},
		"an unknown entry":                  {session.Checkpoint{Summary: "S", First: "z"}, `"z"`},
		"another branch's entry":            {session.Checkpoint{Summary: "S", First: other.ID}, "isn't an item on its path"},
		"an entry with no item":             {session.Checkpoint{Summary: "S", First: begun.ID}, "isn't an item on its path"},
		"the first item":                    {session.Checkpoint{Summary: "S", First: first[0].ID}, "nothing new"},
		"the one kept before":               {session.Checkpoint{Summary: "S", First: first[1].ID}, "nothing new"},
		"an output whose call isn't kept":   {session.Checkpoint{Summary: "S", First: out.ID}, `parts call "c"`},
		"a file with no path":               {session.Checkpoint{Summary: "S", First: last.ID, Files: []string{"a", ""}}, "no path"},
		"fewer than no more files":          {session.Checkpoint{Summary: "S", First: last.ID, More: -1}, "-1 more files"},
		"a count below zero of tokens":      {session.Checkpoint{Summary: "S", First: last.ID, Before: -2}, "-2 tokens"},
		"a count below zero of them, after": {session.Checkpoint{Summary: "S", First: last.ID, After: -3}, "-3 after"},
	} {
		_, err := s.Append(t.Context(), c.checkpoint)
		refused(t, what, err, nil, c.says)
	}
	equal(t, "the branch", s.Branch(), before)
	add(t, s, session.Checkpoint{Summary: "S", First: last.ID})
}
