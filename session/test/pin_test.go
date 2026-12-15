package session_test

import (
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

var introductionWithPins = strings.Replace(introduction,
	"The messages after it are the rest of the conversation, word for word.",
	"The messages after it are some of the earlier ones, which were kept, and then the rest of the conversation, all word for word.", 1)

func sentOf(t *testing.T, s *session.Session) string {
	t.Helper()
	context := session.Compacted(s.Branch())
	var all []string
	for i, e := range context {
		held := e.Data.(session.Item).Item
		if thought, ok := held.(protocol.Reasoning); ok {
			all = append(all, "thought "+thought.ID)
			continue
		}
		if message, ok := held.(protocol.Message); ok && i == 0 {
			if summary, ok := strings.CutPrefix(message.Content[0].(protocol.InputText).Text, introductionWithPins); ok {
				all = append(all, "<"+strings.TrimSuffix(summary, "\n</summary>")+" and pins>")
				continue
			}
		}
		all = append(all, said(t, context[i:i+1]))
	}
	return strings.Join(all, ", ")
}

func thought(id string) session.Item { return item(protocol.Reasoning{ID: id}) }

func says(s string) session.Item {
	return item(protocol.Message{Role: protocol.RoleAssistant, Content: []protocol.ContentPart{protocol.InputText{Text: s}}})
}

func TestWhatIsPinnedFollowsEachSummaryOnceAndWordForWord(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		asked := add(t, s, text("a"), text("b"))
		made := add(t, s, item(call("c1", "{}")), session.Response{Call: 1})[0]
		out := add(t, s, answering(made, protocol.InputText{Text: "one"}, picture("a")))[0]
		before := add(t, s, text("c"))[0]
		add(t, s, session.Pin{Entry: out.ID}, session.Pin{Entry: asked[0].ID}, session.Pin{Entry: out.ID})
		equal(t, "before a checkpoint", sentOf(t, s), "a, b, call c1, output one\nan image, c")
		kept := add(t, s, text("d"))[0]
		add(t, s, session.Checkpoint{Summary: "S1", First: kept.ID})
		const first = "<S1 and pins>, a, call c1, output one\nan image, d"
		equal(t, "after one", sentOf(t, s), first)
		context, branch := session.Compacted(s.Branch()), s.Branch()
		for i, at := range []int{0, 2, 4} {
			equal(t, "a pinned entry", context[i+1], branch[at])
		}

		later := add(t, s, text("e"))[0]
		second := add(t, s, session.Checkpoint{Summary: "S2", First: later.ID})[0]
		const twice = "<S2 and pins>, a, call c1, output one\nan image, e"
		equal(t, "after two", sentOf(t, s), twice)
		equal(t, "reopened", sentOf(t, open(t, handle(), s.ID())), twice)
		forked, err := s.Fork(t.Context(), handle(), second.ID)
		if err != nil {
			t.Fatal(err)
		}
		equal(t, "a fork", sentOf(t, open(t, handle(), forked.ID())), twice)

		move(t, s, before.ID)
		other := add(t, s, text("f"))[0]
		add(t, s, session.Checkpoint{Summary: "S3", First: other.ID})
		equal(t, "on a branch from before the pins", sentOf(t, s), "<S3>, f")
	})
}

func TestAPinKeepsAPairWithTheReasoningThatLedToIt(t *testing.T) {
	const c1, c2 = "thought r2, call c1, output one", "thought r2, call c2, output two"
	for what, c := range map[string]struct {
		pins []int
		want string
	}{
		"a call":                {[]int{6}, c1},
		"its output":            {[]int{10}, c1},
		"another of its reply":  {[]int{9}, c2},
		"both, from each side":  {[]int{9, 6}, "thought r2, call c1, call c2, output two, output one"},
		"the assistant's words": {[]int{2}, "thought r1, so"},
		"words ahead of a call": {[]int{5}, "thought r2, looking"},
		"a person's message":    {[]int{3}, "b"},
		"a hook's output":       {[]int{13}, "call h, output seen"},
		"a hook's call":         {[]int{11}, "call h, output seen"},
	} {
		t.Run(what, func(t *testing.T) {
			s := create(t, inMemory())
			branch := add(t, s, text("a"), thought("r1"), says("so"), text("b"), thought("r2"), says("looking"),
				item(call("c1", "{}")), item(call("c2", "{}")), session.Response{Call: 1})
			branch = append(branch, add(t, s, answering(branch[7], protocol.InputText{Text: "two"}))...)
			branch = append(branch, add(t, s, answering(branch[6], protocol.InputText{Text: "one"}))...)
			seen := protocol.FunctionCallOutput{CallID: "h", Output: "seen"}
			branch = append(branch, add(t, s, item(call("h", "{}")), item(call("h", "{}")), item(seen), item(seen))...)
			for _, at := range c.pins {
				add(t, s, session.Pin{Entry: branch[at].ID})
			}
			kept := add(t, s, text("z"))[0]
			add(t, s, session.Checkpoint{Summary: "S", First: kept.ID})
			equal(t, "the context", sentOf(t, s), "<S and pins>, "+c.want+", z")
		})
	}
}

func TestAPinnedCallWithNoOutputYetKeepsItOnceItHasOne(t *testing.T) {
	s := create(t, inMemory())
	made := add(t, s, text("a"), item(call("c1", "{}")), session.Response{Call: 1})[1]
	add(t, s, suspending(made), session.Pin{Entry: made.ID})
	equal(t, "while it waits", sentOf(t, s), "a, call c1")
	if waits := s.Waiting(); len(waits.Suspended) != 1 || waits.Suspended[0].Entry != made.ID {
		t.Errorf("%+v waits past the pin, want the call", waits)
	}
	out := add(t, s, answering(made, protocol.InputText{Text: "one"}))[0]
	_, err := s.Append(t.Context(), session.Clearing{Outputs: []string{out.ID}})
	refused(t, "clearing the output of a pinned call", err, nil, "is pinned")
	kept := add(t, s, text("b"))[0]
	add(t, s, session.Checkpoint{Summary: "S", First: kept.ID})
	equal(t, "once it has it", sentOf(t, s), "<S and pins>, call c1, output one, b")
}

func TestAPinHoldsFromTheNextCompaction(t *testing.T) {
	s := create(t, inMemory())
	made := add(t, s, text("a"), item(call("c1", "{}")))
	out := add(t, s, answering(made[1], protocol.InputText{Text: "one"}))[0]
	add(t, s, session.Clearing{Outputs: []string{out.ID}})
	kept := add(t, s, text("b"))[0]
	add(t, s, session.Checkpoint{Summary: "S1", First: kept.ID})
	add(t, s, session.Pin{Entry: made[0].ID}, session.Pin{Entry: out.ID})
	equal(t, "once pinned", sentOf(t, s), "<S1>, b")
	later := add(t, s, text("c"))[0]
	add(t, s, session.Checkpoint{Summary: "S2", First: later.ID})
	equal(t, "after the next checkpoint", sentOf(t, s), "<S2 and pins>, a, call c1, output "+cleared+", c")
}

func TestAPinThatItsDocumentationDoesNotAllowIsRefused(t *testing.T) {
	s := create(t, inMemory())
	first := add(t, s, text("a"), session.Begin{}, thought("r"), says("b"))
	other := add(t, s, text("elsewhere"))[0]
	move(t, s, first[3].ID)
	before := s.Branch()
	for what, c := range map[string]struct{ entry, says string }{
		"no entry":               {"", "names no entry"},
		"an unknown entry":       {"z", `entry "z", which isn't an item on its path`},
		"another branch's entry": {other.ID, "isn't an item on its path"},
		"an entry with no item":  {first[1].ID, "isn't an item on its path"},
		"reasoning":              {first[2].ID, "is reasoning"},
	} {
		_, err := s.Append(t.Context(), session.Pin{Entry: c.entry})
		refused(t, what, err, nil, c.says)
	}
	equal(t, "the branch", s.Branch(), before)
	pins := add(t, s, session.Pin{Entry: first[3].ID}, text("c"), session.Pin{Entry: first[0].ID})
	equal(t, "the pins", []session.Data{pins[0].Data, pins[2].Data}, []session.Data{session.Pin{Entry: first[3].ID}, session.Pin{Entry: first[0].ID}})
}

func TestAPinLeavesWhatTheLastAnswerIs(t *testing.T) {
	s := create(t, inMemory())
	asked := add(t, s, text("a"), session.Begin{}, says("b"), session.Response{Call: 1})[0]
	add(t, s, session.Pin{Entry: asked.ID})
	if _, goesOn := s.LastAnswer(); !goesOn || !s.Unfinished() || len(s.Unanswered()) != 0 {
		t.Errorf("past a pin, the last answer goes on %v, unfinished %v, with %+v unanswered, want true, true, and none", goesOn, s.Unfinished(), s.Unanswered())
	}
	add(t, s, session.End{Outcome: session.Finished}, session.Pin{Entry: asked.ID})
	entries, goesOn := s.LastAnswer()
	if goesOn || s.Unfinished() || entries[len(entries)-1].Data != session.Data(session.End{Outcome: session.Finished}) {
		t.Errorf("past a pin, the finished answer is %+v, goes on %v, unfinished %v, want it to end at its end", entries, goesOn, s.Unfinished())
	}
}
