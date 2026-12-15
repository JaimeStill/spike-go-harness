package session_test

import (
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

const cleared = "[output cleared to save room: the call can be made again if its result is needed]"

func picture(name string) protocol.InputImage {
	return protocol.InputImage{ImageURL: protocol.DataURL("image/png", []byte(name))}
}

func answering(call session.Entry, parts ...protocol.ContentPart) session.Item {
	out := protocol.FunctionCallOutput{CallID: call.Data.(session.Item).Item.(protocol.FunctionCall).CallID, OutputParts: parts}
	return session.Item{Item: out, Answers: call.ID}
}

func outputTexts(branch []session.Entry) string {
	var all []string
	for _, e := range branch {
		item, _ := e.Data.(session.Item)
		out, ok := item.Item.(protocol.FunctionCallOutput)
		if !ok {
			continue
		}
		if out.Output != "" {
			all = append(all, out.Output)
		}
		for _, p := range out.OutputParts {
			switch p := p.(type) {
			case protocol.InputText:
				all = append(all, p.Text)
			case protocol.InputImage:
				all = append(all, "an image")
			}
		}
	}
	return strings.Join(all, "\n")
}

func TestAClearedOutputIsANoteInTheCompactedContextAlone(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		calls := add(t, s, session.Begin{}, text("a"), item(call("c1", "{}")), item(call("c2", "{}")), session.Response{Call: 1})[2:4]
		old := add(t, s, answering(calls[0], protocol.InputText{Text: "long"}, picture("a")), answering(calls[1], protocol.InputText{Text: "short"}))
		whole := s.Branch()
		equal(t, "with no clearing", outputTexts(session.Compacted(whole)), "long\nan image\nshort")

		clearing := add(t, s, session.Clearing{Outputs: []string{old[0].ID}})[0]
		equal(t, "the branch", s.Branch(), append(whole, clearing))
		for what, branch := range map[string][]session.Entry{"the session": s.Branch(), "reopened": open(t, handle(), s.ID()).Branch()} {
			context := session.Compacted(branch)
			var ids []string
			for _, e := range context {
				ids = append(ids, e.ID)
			}
			equal(t, what+"'s entries", ids, []string{whole[1].ID, calls[0].ID, calls[1].ID, old[0].ID, old[1].ID})
			equal(t, what+"'s cleared output", context[3].Data, session.Data(session.Item{
				Item: protocol.FunctionCallOutput{CallID: "c1", Output: cleared}, Answers: calls[0].ID,
			}))
			equal(t, what+"'s outputs", outputTexts(context), cleared+"\nshort")
		}

		forked, err := s.Fork(t.Context(), handle(), clearing.ID)
		if err != nil {
			t.Fatal(err)
		}
		equal(t, "a fork's outputs", outputTexts(session.Compacted(open(t, handle(), forked.ID()).Branch())), cleared+"\nshort")
		last, _ := forked.Last()
		equal(t, "the fork's copy", last.Data, clearing.Data)

		move(t, s, old[1].ID)
		equal(t, "before the clearing", outputTexts(session.Compacted(s.Branch())), "long\nan image\nshort")
	})
}

func TestAClearedOutputKeepsTheLinesOfItsArtifacts(t *testing.T) {
	s := create(t, inMemory())
	saved := func(id, text string, names ...string) session.Entry {
		out := answering(add(t, s, item(call(id, "{}")))[0], protocol.InputText{Text: text})
		for _, name := range names {
			out.Artifacts = append(out.Artifacts, session.Artifact{Name: name, Type: "text/plain", Data: []byte("data")})
		}
		return add(t, s, out)[0]
	}
	first := "[artifact a saved as version 1, text/plain, 4 bytes]"
	second := "[artifact a saved as version 2, text/plain, 4 bytes]"
	saved("c1", "one\n"+first, "a")
	told := saved("c2", "two\n"+second+"\n[artifact b saved as version 1, text/plain, 4 bytes]", "a", "b")
	untold := saved("c3", "a hook's words", "a")
	add(t, s, session.Clearing{Outputs: []string{told.ID, untold.ID}})
	want := strings.Join([]string{"one", first, cleared, second, "[artifact b saved as version 1, text/plain, 4 bytes]", cleared}, "\n")
	equal(t, "outputs", outputTexts(session.Compacted(s.Branch())), want)
}

func TestWhatAnArtifactsLineSays(t *testing.T) {
	for size, want := range map[int64]string{
		0: "0 bytes", 999: "999 bytes", 1_000: "1 KB", 999_999: "999 KB", 1_000_000: "1 MB", 2_999_999: "2 MB",
	} {
		v := session.ArtifactVersion{Name: "a", Version: 3, Type: "text/plain", Size: size}
		equal(t, "line", v.Line(), "[artifact a saved as version 3, text/plain, "+want+"]")
	}
}

func TestAClearingNamesOutputsOnItsPathOnceEach(t *testing.T) {
	s := create(t, inMemory())
	first := add(t, s, text("a"), item(call("c1", "{}")))
	other := add(t, s, answering(first[1], protocol.InputText{Text: "one"}))[0]
	move(t, s, first[0].ID)
	called := add(t, s, item(call("c2", "{}")))[0]
	out := add(t, s, answering(called, protocol.InputText{Text: "two"}))[0]
	before := s.Branch()
	for what, outputs := range map[string][]string{
		"nothing": nil, "a message": {first[0].ID}, "a call": {called.ID}, "another branch's output": {other.ID},
		"an unknown entry": {"z"}, "one twice": {out.ID, out.ID},
	} {
		_, err := s.Append(t.Context(), session.Clearing{Outputs: outputs})
		refused(t, "clearing "+what, err, nil, "a clearing names")
	}
	equal(t, "the branch", s.Branch(), before)
	more := add(t, s, item(call("c3", "{}")))[0]
	add(t, s, session.Clearing{Outputs: []string{out.ID}}, answering(more, protocol.InputText{Text: "three"}))
	equal(t, "outputs", outputTexts(session.Compacted(s.Branch())), cleared+"\nthree")
	if open := s.Unanswered(); len(open) != 0 {
		t.Errorf("%+v have no output, want none", open)
	}
}

func TestAClearingLeavesWhatTheLastAnswerIs(t *testing.T) {
	s := create(t, inMemory())
	called := add(t, s, text("a"), session.Begin{}, item(call("c1", "{}")), session.Response{Call: 1})[2]
	out := add(t, s, answering(called, protocol.InputText{Text: "one"}))[0]
	add(t, s, session.Clearing{Outputs: []string{out.ID}})
	entries, goesOn := s.LastAnswer()
	if !goesOn || !s.Unfinished() || len(entries) != 5 {
		t.Errorf("the last answer has %d entries, goes on %v, unfinished %v, want 5, true, and true", len(entries), goesOn, s.Unfinished())
	}
}

func TestAnOutputToKeepIsStoredAsOneAndNoClearingNamesIt(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		calls := add(t, s, item(call("c1", "{}")), item(call("c2", "{}")))
		keep := answering(calls[0], protocol.InputText{Text: "kept"})
		keep.KeepOutput = true
		kept := add(t, s, keep)[0]
		loose := add(t, s, answering(calls[1], protocol.InputText{Text: "loose"}))[0]
		forked := fork(t, s, handle(), loose.ID)
		for what, s := range map[string]*session.Session{
			"held": s, "reopened": open(t, handle(), s.ID()), "forked": forked, "the fork reopened": open(t, handle(), forked.ID()),
		} {
			equal(t, what, []session.Data{s.Branch()[2].Data, s.Branch()[3].Data}, []session.Data{keep, loose.Data})
			_, err := s.Append(t.Context(), session.Clearing{Outputs: []string{loose.ID, kept.ID}})
			refused(t, what+", clearing it", err, nil, kept.ID, "an output to keep")
		}
		add(t, s, session.Clearing{Outputs: []string{loose.ID}})
		equal(t, "the outputs sent", outputTexts(session.Compacted(s.Branch())), "kept\n"+cleared)
	})
}

func TestAnOutputOfAnEarlierVersionIsReadAsOneThatMayBeCleared(t *testing.T) {
	given := answering(session.Entry{ID: "a", Data: item(call("c1", "{}"))}, protocol.InputText{Text: "old"})
	given.Artifacts = []session.Artifact{{Name: "a", Type: "text/plain", Size: 1}}
	made := version2(t, "a", "", item(call("c1", "{}")))
	sessions := inMemory()
	write(t, sessions, record("session/header", 1, `{}`), made,
		record("session/item", 3, `{"id":"b","parent":"a","time":"2026-07-01T12:00:00Z","item":{"type":"function_call_output","call_id":"c1","output":[{"type":"input_text","text":"old"}]},"answers":"a","artifacts":[{"name":"a","type":"text/plain","size":1}]}`))
	s := open(t, sessions, handWritten)
	equal(t, "the output", s.Branch()[1].Data, session.Data(given))
	add(t, s, session.Clearing{Outputs: []string{"b"}})
	equal(t, "the outputs sent", outputTexts(session.Compacted(s.Branch())), cleared)
}
