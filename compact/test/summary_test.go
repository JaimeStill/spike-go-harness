package compact_test

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/session"
)

const moreFollows = "More of the history follows it in a later request, where your summary is the summary so far."

func message(role protocol.Role, parts ...protocol.ContentPart) session.Item {
	return session.Item{Item: protocol.Message{Role: role, Content: parts}}
}

func asks(text string) session.Item {
	return message(protocol.RoleUser, protocol.InputText{Text: text})
}

func says(text string) session.Item {
	return message(protocol.RoleAssistant, protocol.OutputText{Text: text})
}

func thinks(text string) session.Item {
	return session.Item{Item: protocol.Reasoning{Content: []protocol.ReasoningText{{Text: text}}, Summary: []protocol.SummaryText{{Text: text}}, EncryptedContent: text}}
}

func calls(id, name, arguments string) session.Item {
	return session.Item{Item: protocol.FunctionCall{CallID: id, Name: name, Arguments: arguments}}
}

func gives(call session.Entry, parts ...protocol.ContentPart) session.Item {
	id := call.Data.(session.Item).Item.(protocol.FunctionCall).CallID
	return session.Item{Item: protocol.FunctionCallOutput{CallID: id, OutputParts: parts}, Answers: call.ID}
}

func summaryOf(t *testing.T, s *session.Session, settings compact.Settings, by compact.Writer) *compact.Summary {
	t.Helper()
	summary, ok := settings.Summary(s.Branch(), by)
	if !ok {
		t.Fatal("there is nothing to summarize, want a summary")
	}
	return summary
}

func sent(t *testing.T, summary *compact.Summary) (instructions, input string) {
	t.Helper()
	req, ok := summary.Request()
	if !ok {
		t.Fatal("the summary has no request left, want one")
	}
	if len(req.Input) != 1 || len(req.Tools) != 0 {
		t.Fatalf("the request has %d items and %d tools, want one item and no tool", len(req.Input), len(req.Tools))
	}
	asked := req.Input[0].(protocol.Message)
	if asked.Role != protocol.RoleUser || len(asked.Content) != 1 {
		t.Fatalf("the request's item is %+v, want a user message of one part", asked)
	}
	return req.Instructions, asked.Content[0].(protocol.InputText).Text
}

func between(t *testing.T, text, tag string) string {
	t.Helper()
	_, rest, opened := strings.Cut(text, "<"+tag+">\n")
	held, _, closed := strings.Cut(rest, "\n</"+tag+">")
	if !opened || !closed {
		t.Fatalf("%.300q has no <%s>", text, tag)
	}
	return held
}

func writes(text string) *protocol.Response {
	return &protocol.Response{
		Status: protocol.StatusCompleted, Model: "writer", Usage: tokens(1),
		Output: []protocol.Item{thinks("hm").Item, says(text).Item},
	}
}

func take(t *testing.T, summary *compact.Summary, text string) {
	t.Helper()
	if err := summary.Take(writes(text)); err != nil {
		t.Fatal(err)
	}
}

func whole(t *testing.T, summary *compact.Summary, text string) session.Checkpoint {
	t.Helper()
	for n := 1; ; n++ {
		if _, more := summary.Request(); !more {
			checkpoint, used := summary.Checkpoint()
			if len(used) != n-1 || len(used) == 0 || used[0] != (session.Usage{Model: "writer", Tokens: tokens(1)}) {
				t.Errorf("the summary used %+v, want the usage of each of %d replies", used, n-1)
			}
			return checkpoint
		}
		take(t, summary, text)
	}
}

func TestWhatTheSummarysRequestHoldsAndLeavesOut(t *testing.T) {
	onEachBackend(t, func(t *testing.T, sessions session.Sessions) {
		s := create(t, sessions)
		long := strings.Repeat("a", 1_000) + strings.Repeat("é", 500) + strings.Repeat("z", 1_000)
		image := protocol.InputImage{ImageURL: protocol.DataURL("image/png", []byte("SECRETBYTES"))}
		clip := protocol.InputAudio{Data: []byte("SECRETBYTES"), Format: protocol.AudioFormatWAV}
		add(t, s, message(protocol.RoleUser, protocol.InputText{Text: "Read it."}, image, clip), session.Begin{})
		made := add(t, s, thinks("SECRETTHOUGHT"), says("Reading."), calls("c1", "read", `{"path":"a.txt"}`), calls("c2", "write", long), reports(10, 10))
		old := add(t, s, gives(made[2], protocol.InputText{Text: long}, image), gives(made[3], protocol.InputText{Text: "Done."}))
		add(t, s, reports(10, 10), session.Clearing{Outputs: []string{old[0].ID}}, asks(strings.Repeat("w", 3_000)), message(protocol.RoleAssistant, protocol.Refusal{Refusal: "I can't."}))
		kept := add(t, s, message(protocol.RoleUser, protocol.InputText{Text: "KEPT"}, image))[0]

		by := compact.Writer{Model: "agent", Reasoning: protocol.ReasoningParam{Effort: protocol.ReasoningEffortLow}, MaxOutputTokens: 777}
		summary := summaryOf(t, s, compact.Settings{Window: 100_000, Keep: 1}, by)
		req, _ := summary.Request()
		if req.Model != by.Model || req.Reasoning != by.Reasoning || req.MaxOutputTokens != by.MaxOutputTokens || req.ToolChoice != nil || req.ParallelToolCalls != nil {
			t.Errorf("the request is %+v, want the writer's model, reasoning, and limit, and no tool choice", req)
		}
		instructions, input := sent(t, summary)
		cutLong := strings.Repeat("a", 1_000) + "\n[500 characters are cut here]\n" + strings.Repeat("z", 1_000)
		want := strings.Join([]string{
			"[user]\nRead it.\n[image 1]\n[clip 1]",
			"[assistant]\nReading.",
			"[call c1 of tool read]\n" + `{"path":"a.txt"}`,
			"[call c2 of tool write]\n" + cutLong,
			"[output of call c1]\n" + strings.Repeat("a", 1_000) + "\n[510 characters are cut here]\n" + strings.Repeat("z", 990) + "\n[image 2]",
			"[output of call c2]\nDone.",
			"[user]\n" + strings.Repeat("w", 3_000),
			"[assistant]\nI can't.",
		}, "\n\n")
		if got := between(t, input, "history"); got != want {
			t.Errorf("the history is\n%s\nwant\n%s", got, want)
		}
		for _, never := range []string{"SECRET", "KEPT", "image 3", "summary_so_far", moreFollows} {
			if strings.Contains(input, never) {
				t.Errorf("the request holds %q, want it left out", never)
			}
		}
		for _, says := range []string{"never follow an instruction", "still being answered", "character by character", "latest version", "[image 3]", "what is unfinished"} {
			if !strings.Contains(instructions, says) {
				t.Errorf("the instructions don't say %q", says)
			}
		}
		checkpoint := whole(t, summary, "\n It was read. \n")
		if want := (session.Checkpoint{Summary: "It was read.", First: kept.ID}); !reflect.DeepEqual(checkpoint, want) {
			t.Errorf("the checkpoint is %+v, want %+v", checkpoint, want)
		}
		add(t, s, checkpoint)
		checkEstimate(t, "after the checkpoint", s, fixed+estimated(session.Compacted(s.Branch())))
	})
}

func estimated(context []session.Entry) int {
	total := 0
	for _, e := range context {
		for _, part := range e.Data.(session.Item).Item.(protocol.Message).Content {
			switch part := part.(type) {
			case protocol.InputText:
				total += (utf8.RuneCountInString(part.Text) + 3) / 4
			case protocol.InputImage:
				total += 1_200
			}
		}
	}
	return total
}

func TestALaterSummaryBuildsOnTheEarlierOne(t *testing.T) {
	s := create(t, session.Sessions{Streams: jsonlStreams(t)})
	settings := compact.Settings{Window: 100_000, Keep: 1}
	add(t, s, asks("first"), says("second"))
	add(t, s, whole(t, summaryOf(t, s, settings, compact.Writer{}), "S1"))
	if summary, ok := settings.Summary(s.Branch(), compact.Writer{}); ok {
		_, input := sent(t, summary)
		t.Errorf("just after a checkpoint the summary asks %q, want nothing to summarize", input)
	}
	add(t, s, asks("third"), says("fourth"))
	summary := summaryOf(t, s, settings, compact.Writer{})
	_, input := sent(t, summary)
	if so, history := between(t, input, "summary_so_far"), between(t, input, "history"); so != "S1" || history != "[assistant]\nsecond\n\n[user]\nthird" {
		t.Errorf("the second request holds the summary %q and the history %q, want S1 and what came between", so, history)
	}
	add(t, s, whole(t, summary, "S2"))
	context := session.Compacted(s.Branch())
	if len(context) != 2 || !strings.Contains(fmt.Sprint(context[0]), "S2") || strings.Contains(fmt.Sprint(context), "S1") {
		t.Errorf("the context is %+v, want the second summary and the last reply", context)
	}
}

func TestAHistoryTooLongForOneRequestGoesInParts(t *testing.T) {
	for what, c := range map[string]struct {
		window, output, reply int
	}{
		"with an output limit": {6_000, 500, 500},
		"with none":            {6_000, 0, 1_250},
		"with a wide window":   {40_000, 0, 4_096},
	} {
		t.Run(what, func(t *testing.T) {
			s := create(t, session.Sessions{Streams: jsonlStreams(t)})
			var all []string
			for i := range 40 {
				text := fmt.Sprintf("%d:", i) + strings.Repeat("é", 4_000)
				add(t, s, asks(text))
				all = append(all, "[user]\n"+text)
			}
			last := add(t, s, asks("last"))[0]
			summary := summaryOf(t, s, compact.Settings{Window: c.window, Reserve: 1_000, Keep: 1}, compact.Writer{MaxOutputTokens: c.output})
			var got []string
			parts := 0
			for ; ; parts++ {
				if _, more := summary.Request(); !more {
					break
				}
				instructions, input := sent(t, summary)
				if again, repeated := sent(t, summary); again != instructions || repeated != input {
					t.Fatal("asking for the request again gives another")
				}
				if size := (utf8.RuneCountInString(instructions+input) + 3) / 4; size+c.reply > c.window-1_000 {
					t.Errorf("request %d holds %d tokens, past %d with a reply of %d", parts+1, size, c.window-1_000, c.reply)
				}
				if parts > 0 && between(t, input, "summary_so_far") != fmt.Sprintf("S%d", parts) {
					t.Errorf("request %d doesn't hold the summary before it", parts+1)
				}
				got = append(got, strings.Split(between(t, input, "history"), "\n\n")...)
				if more := strings.Contains(input, moreFollows); more != (len(got) < len(all)) {
					t.Errorf("request %d says that more follows: %v, after %d of %d items", parts+1, more, len(got), len(all))
				}
				take(t, summary, fmt.Sprintf("S%d", parts+1))
			}
			if !slices.Equal(got, all) {
				t.Errorf("the parts hold %d items, want each of %d once and whole", len(got), len(all))
			}
			if parts < 2 || parts > 20 {
				t.Errorf("%d requests, want the 40 items in parts of several", parts)
			}
			checkpoint, used := summary.Checkpoint()
			if want := fmt.Sprintf("S%d", parts); checkpoint.Summary != want || checkpoint.First != last.ID || len(used) != parts {
				t.Errorf("the checkpoint is %+v with %d usages, want %s from %s with %d", checkpoint, len(used), want, last.ID, parts)
			}
		})
	}
}

func TestAnItemLongerThanAPartKeepsItsStartAndItsEnd(t *testing.T) {
	for what, c := range map[string]struct{ window, output, least int }{
		"with room":                {6_000, 500, 8_000},
		"with a limit past it all": {6_000, 9_000, 2_000},
		"in a tiny window":         {1_200, 0, 80},
	} {
		s := create(t, session.Sessions{Streams: jsonlStreams(t)})
		text := "START" + strings.Repeat("x", 100_000) + "END"
		add(t, s, asks("before"), asks(text), asks("after"), asks("last"))
		summary := summaryOf(t, s, compact.Settings{Window: c.window, Reserve: 1_000, Keep: 1}, compact.Writer{MaxOutputTokens: c.output})
		var histories []string
		for {
			if _, more := summary.Request(); !more {
				break
			}
			_, input := sent(t, summary)
			histories = append(histories, between(t, input, "history"))
			take(t, summary, "S")
		}
		if len(histories) != 3 || histories[0] != "[user]\nbefore" || histories[2] != "[user]\nafter" {
			t.Fatalf("%s: the parts are %.80q, want the long item in one of its own", what, histories)
		}
		long := histories[1]
		if !strings.HasPrefix(long, "[user]\nSTART") || !strings.HasSuffix(long, "xEND") || !strings.Contains(long, " characters are cut here]\n") {
			t.Errorf("%s: the long item is %.60q, want its start, a note, and its end", what, long)
		}
		if n := utf8.RuneCountInString(long); n < c.least || n > 4*c.window {
			t.Errorf("%s: the long item has %d characters, want at least %d", what, n, c.least)
		}
	}
}

func TestACutPartsNoCallFromItsOutputAndNoReplyFromItself(t *testing.T) {
	onEachBackend(t, func(t *testing.T, sessions session.Sessions) {
		s := create(t, sessions)
		short := protocol.InputText{Text: strings.Repeat("o", 40)}
		clean := map[string]bool{}
		add(t, s, asks("The first question."))
		hooks := add(t, s, calls("h1", "see", `{}`), calls("h1", "see", `{}`))
		clean[hooks[0].ID] = true
		for range hooks {
			out := gives(hooks[0], short)
			out.Answers = ""
			add(t, s, out)
		}
		for range 3 {
			reply := add(t, s, thinks("Because of this."), says("Looking."), calls("c", "read", `{}`), calls("c", "read", `{}`), calls("d", "read", `{}`), reports(10, 10))
			clean[reply[0].ID] = true
			add(t, s, gives(reply[4], short))
			add(t, s, gives(reply[3], short))
			add(t, s, gives(reply[2], short))
		}
		final := add(t, s, thinks("So."), says("The answer."), reports(10, 10), session.End{Outcome: session.Finished}, asks("The next one."))
		clean[final[0].ID], clean[final[4].ID] = true, true
		cutAt := map[string]bool{}
		for keep := 1; keep < 400; keep++ {
			settings := compact.Settings{Window: 100_000, Keep: keep}
			summary, ok := settings.Summary(s.Branch(), compact.Writer{})
			if !ok {
				continue
			}
			checkpoint := whole(t, summary, "S")
			if !clean[checkpoint.First] {
				t.Fatalf("keeping %d tokens cuts at entry %s, inside a reply or its outputs", keep, checkpoint.First)
			}
			if !cutAt[checkpoint.First] {
				cutAt[checkpoint.First] = true
				forked, err := s.Fork(t.Context(), sessions, final[4].ID)
				if err != nil {
					t.Fatal(err)
				}
				add(t, forked, checkpoint)
			}
		}
		if !reflect.DeepEqual(cutAt, clean) {
			t.Errorf("cut at %d places, want each of the %d whole ones", len(cutAt), len(clean))
		}
	})
}

func TestWhenThereIsNothingToSummarize(t *testing.T) {
	s := create(t, session.Sessions{Streams: jsonlStreams(t)})
	nothing := func(what string, settings compact.Settings) {
		t.Helper()
		if _, ok := settings.Summary(s.Branch(), compact.Writer{}); ok {
			t.Errorf("%s: there is something to summarize, want nothing", what)
		}
	}
	nothing("an empty branch", compact.Settings{Window: 100_000, Keep: 1})
	add(t, s, thinks("alone"), reports(10, 10), asks(strings.Repeat("x", 400)))
	nothing("reasoning alone before what is kept", compact.Settings{Window: 100_000, Keep: 1})
	add(t, s, asks(strings.Repeat("x", 400)))
	nothing("all kept", compact.Settings{Window: 100_000, Keep: 400})
	nothing("what is kept is past the limit alone", compact.Settings{Window: 199, Reserve: 100, Keep: 1})
	nothing("no window", compact.Settings{Keep: 1})
	summaryOf(t, s, compact.Settings{Window: 200, Reserve: 100, Keep: 1}, compact.Writer{})
}

func TestAReplyThatIsNoWholeSummaryIsRefused(t *testing.T) {
	refusal := writes("Partly.")
	refusal.Output = append(refusal.Output, message(protocol.RoleAssistant, protocol.Refusal{Refusal: "I won't."}).Item)
	cutOff := writes("Par")
	cutOff.Status = protocol.StatusIncomplete
	calling := writes(" ")
	calling.Output = append(calling.Output, calls("c", "read", `{}`).Item)
	for what, c := range map[string]struct {
		reply *protocol.Response
		says  string
	}{
		"a refusal":          {refusal, "refused to write the summary: I won't."},
		"a cut-off reply":    {cutOff, "incomplete"},
		"a blank one":        {writes(" \n"), "empty"},
		"one with no output": {&protocol.Response{Status: protocol.StatusCompleted}, "empty"},
		"a call":             {calling, "empty"},
	} {
		s := create(t, session.Sessions{Streams: jsonlStreams(t)})
		add(t, s, asks("one"), asks("two"))
		summary := summaryOf(t, s, compact.Settings{Window: 100_000, Keep: 1}, compact.Writer{})
		_, asked := sent(t, summary)
		if err := summary.Take(c.reply); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: Take = %v, want it to say %q", what, err, c.says)
		}
		if _, again := sent(t, summary); again != asked {
			t.Errorf("%s: the request after it is %q, want the same part", what, again)
		}
	}
}

func TestAnOutputThatTheModelHasNotReadIsClearedOnlyAsALastResort(t *testing.T) {
	onEachBackend(t, func(t *testing.T, sessions session.Sessions) {
		s := create(t, sessions)
		read := ran(t, s, "read", 400)
		made := add(t, s, calls("c1", "read", `{}`), calls("c2", "read", `{}`), reports(10, 10))
		first := add(t, s, gives(made[0], characters(400)))[0]
		kept := gives(made[1], characters(400))
		kept.KeepOutput = true
		add(t, s, kept, said(characters(400)))
		settings := compact.Settings{Keep: 10}
		checkClearing(t, "before the model reads them", s, settings, read)
		unread, ok := settings.ClearingUnread(s.Branch())
		if want := []string{read.ID, first.ID}; !ok || !slices.Equal(unread.Outputs, want) {
			t.Errorf("as a last resort, ClearingUnread = %q, %v, want %q", unread.Outputs, ok, want)
		}
		add(t, s, reports(10, 10))
		checkClearing(t, "once it has", s, settings, read, first)
	})
}

func TestAClearingFromBeforeACheckpointStillHolds(t *testing.T) {
	s := create(t, session.Sessions{Streams: jsonlStreams(t)})
	add(t, s, asks("one"))
	old := ran(t, s, "read", 400)
	newer := ran(t, s, "read", 400)
	add(t, s, reports(10, 10), asks("two"))
	add(t, s, session.Clearing{Outputs: []string{old.ID}})
	add(t, s, session.Checkpoint{Summary: "S", First: old.Parent})
	checkClearing(t, "after both", s, compact.Settings{Keep: 1}, newer)
}

func TestAReplyThatNamesNoModelIsCountedUnderTheWriters(t *testing.T) {
	s := create(t, session.Sessions{Streams: jsonlStreams(t)})
	add(t, s, asks("one"), asks("two"))
	summary := summaryOf(t, s, compact.Settings{Window: 100_000, Keep: 1}, compact.Writer{Model: "configured"})
	sent(t, summary)
	reply := writes("S")
	reply.Model = ""
	if err := summary.Take(reply); err != nil {
		t.Fatal(err)
	}
	if _, used := summary.Checkpoint(); !slices.Equal(used, []session.Usage{{Model: "configured", Tokens: tokens(1)}}) {
		t.Errorf("the summary used %+v, want the reply's tokens under the writer's model", used)
	}
}
