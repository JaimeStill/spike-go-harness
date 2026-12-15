package agent_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/format/responses"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/internal/jsonltest"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/tool"
)

var (
	rules = "the pinned rules " + strings.Repeat("rule", 100)
	guide = "the pinned guide " + strings.Repeat("guide", 80)

	guide2 = "the second guide " + strings.Repeat("guide", 80)
)

func pinned(text string, pin *tool.Pin) func(context.Context, tool.Call) (tool.Result, error) {
	return func(context.Context, tool.Call) (tool.Result, error) {
		result := tool.Text(text)
		result.Pin = pin
		return result, nil
	}
}

func pinning(pin tool.Pin) tool.Tool {
	return tool.Tool{Name: "guide", Facts: tool.Facts{ReadOnly: true}, Run: pinned(guide, &pin)}
}

func pins(s *session.Session) []string {
	var all []string
	for _, e := range s.Branch() {
		if pin, ok := e.Data.(session.Pin); ok {
			all = append(all, pin.Entry)
		}
	}
	return all
}

func timesSent(req aitest.ChatRequest, text string) int {
	n := 0
	for _, m := range req.Messages {
		if m.Text == text {
			n++
		}
	}
	return n
}

func TestWhatIsPinnedStaysWordForWordAcrossCheckpoints(t *testing.T) {
	stores := map[string]session.Sessions{
		"memory": inMemory(t),
		"jsonl":  {Streams: jsonltest.Open(t, t.TempDir()).Streams(), ScratchDir: t.TempDir()},
	}
	const turns = 20
	for name, sessions := range stores {
		for _, trusted := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, trusted %v", name, trusted), func(t *testing.T) {
				client, sent := route(t, func(n int, req aitest.ChatRequest) aitest.Reply {
					held := 0
					for _, m := range req.Messages {
						held += (len(m.Text) + 3) / 4
					}
					switch {
					case n == 1:
						return reporting(t, held, 10, toolReply(t, call{"g1", "guide", `{}`}, call{"c1", "read", `{}`}))
					case n >= turns:
						return reporting(t, held, 10, textReply(t, "Done."))
					}
					return reporting(t, held, 210, reply(t, "tool_calls", fmt.Sprintf("step %d %s", n, words), call{fmt.Sprintf("c%d", n), "read", `{}`}))
				}, summedInTurn(t))
				in := agent.Answer{Session: create(t, sessions, user(rules), user("older"))}
				asked := in.Session.Branch()[0]
				add(t, in.Session, session.Pin{Entry: asked.ID})
				in.Input = []protocol.Item{user("the question")}
				a := agent.Agent{Client: client, Model: "agent", MaxCalls: turns, Compaction: small, Trusted: sources(reader(tool.Facts{}))}
				guides := sources(pinning(tool.Pin{}))
				if trusted {
					a.Trusted = append(a.Trusted, guides...)
				} else {
					a.Untrusted = guides
					a.Policy = policy.Func(func(context.Context, policy.Call) (policy.Effect, error) { return policy.Allow, nil })
				}
				answered(t, a.Run(t.Context(), in))
				in.Session = open(t, sessions, in.Session.ID())
				a.Trusted, a.Untrusted = sources(reader(tool.Facts{})), nil
				answered(t, a.Run(t.Context(), agent.Answer{Session: in.Session, Input: []protocol.Item{user("more " + strings.Repeat(words, 7))}}))

				want := []string{asked.ID}
				if trusted {
					want = append(want, entryOf(t, in.Session, "g1"))
				}
				if got := pins(in.Session); !slices.Equal(got, want) {
					t.Fatalf("the session pins %q, want %q", got, want)
				}
				models, summaries := sent.requests()
				if n := len(checkpoints(in.Session)); n < 3 || checkpoints(in.Session)[n-1].First <= checkpoints(in.Session)[0].First {
					t.Fatalf("%d checkpoints, want several", n)
				}
				for i, req := range models {
					if n := timesSent(req, rules); n != 1 {
						t.Errorf("request %d holds the pinned message %d times, want once", i+1, n)
					}
					if n := timesSent(req, guide); trusted && i > 0 && n != 1 {
						t.Errorf("request %d holds the pinned output %d times, want once", i+1, n)
					}
				}
				last := sentLine(models[len(models)-1])
				follows := []string{"user " + rules[:12], "assistant", "tool " + guide[:12]}
				if !trusted {
					follows = follows[:1]
				}
				if !strings.HasPrefix(last[0], "user summary S") || !slices.Equal(last[1:1+len(follows)], follows) {
					t.Errorf("the last request holds %q, want %q after the summary", last, follows)
				}
				if !trusted && timesSent(models[len(models)-1], guide) != 0 {
					t.Error("an untrusted tool's claim kept its output")
				}
				checkAnswersPaired(t, models)
				for i, req := range summaries {
					if text := history(t, req); strings.Contains(text, rules) || strings.Contains(text, guide) == trusted && i == 0 {
						t.Errorf("summary request %d holds what is pinned, or not what isn't", i+1)
					}
				}
			})
		}
	}
}

func TestAResultsPinIsStoredWithTheOutputOfATrustedRun(t *testing.T) {
	failing := func(context.Context, tool.Call) (tool.Result, error) { return tool.Result{}, errors.New("no guide") }
	allow := policy.Rules{{Tool: "guide", Effect: policy.Allow}}
	replaces := []hook.Hooks{{AfterTool: func(_ context.Context, _ protocol.FunctionCall, out *protocol.FunctionCallOutput) error {
		*out = protocol.FunctionCallOutput{CallID: out.CallID, Output: "replaced"}
		return nil
	}}}
	for name, c := range map[string]struct {
		change            func(a *agent.Agent, guide *tool.Tool)
		distrust, resumes bool
		pinned            bool
	}{
		"a trusted tool's":           {change: func(*agent.Agent, *tool.Tool) {}, pinned: true},
		"one that a hook replaces":   {change: func(a *agent.Agent, _ *tool.Tool) { a.Hooks = replaces }, pinned: true},
		"one that the host approves": {change: func(a *agent.Agent, _ *tool.Tool) { a.Policy = policy.Rules{{Tool: "guide", Effect: policy.Ask}} }, resumes: true, pinned: true},
		"an untrusted tool's":        {change: func(*agent.Agent, *tool.Tool) {}, distrust: true},
		"an error":                   {change: func(_ *agent.Agent, guide *tool.Tool) { guide.Run = failing }},
		"a denied call's":            {change: func(a *agent.Agent, _ *tool.Tool) { a.Policy = policy.Rules{{Tool: "guide", Effect: policy.Deny}} }},
		"a result with no pin":       {change: func(_ *agent.Agent, guide *tool.Tool) { guide.Run = pinned(guide2, nil) }},
		"an untrusted invalid one's": {change: func(_ *agent.Agent, guide *tool.Tool) { guide.Run = pinned(guide2, &tool.Pin{Version: "1"}) }, distrust: true},
	} {
		t.Run(name, func(t *testing.T) {
			client, _ := serve(t, toolReply(t, call{"c1", "guide", `{}`}), textReply(t, "Done."))
			_, w, in := watching(t, user("hi"))
			pin := session.Pin{Key: "guide", Version: "2"}
			declared := pinning(tool.Pin{Key: pin.Key, Version: pin.Version})
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 2}
			c.change(&a, &declared)
			if c.distrust {
				a.Untrusted, a.Policy = sources(declared), allow
			} else {
				a.Trusted = sources(declared)
			}
			answered(t, a.Run(t.Context(), in))
			if c.resumes {
				answered(t, a.Resume(t.Context(), in, approving(t, in.Session, "c1")))
			}
			var want []string
			batch := []string{"item"}
			if c.pinned {
				want, batch = []string{entryOf(t, in.Session, "c1")}, []string{"item", "pin"}
			}
			if got := pins(in.Session); !slices.Equal(got, want) {
				t.Errorf("the session pins %q, want %q", got, want)
			}
			if pin.Entry = entryOf(t, in.Session, "c1"); c.pinned && session.Keyed(in.Session.Branch())["guide"] != pin {
				t.Errorf("the pin in force is %+v, want %+v", session.Keyed(in.Session.Branch())["guide"], pin)
			}
			if !slices.ContainsFunc(w.batches, func(b []string) bool { return slices.Equal(b, batch) }) {
				t.Errorf("appends = %q, want one of %q", w.batches, batch)
			}
		})
	}
}

func TestACollectedOutputIsPinnedAsItsResultSays(t *testing.T) {
	for result, c := range map[string]struct {
		err  error
		pins int
	}{"a result": {nil, 1}, "nothing to collect": {tool.ErrInterrupted, 0}} {
		t.Run(result, func(t *testing.T) {
			client, _ := serve(t, textReply(t, "Done."))
			left := cutShort(t, made("c1", "work"))
			left.then(t, left.started("c1", `{}`))
			work := collector(t, "work", func(context.Context, tool.Call) (tool.Result, error) {
				return tool.Result{Parts: tool.Text("collected").Parts, Pin: &tool.Pin{}}, c.err
			})
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(work), Policy: policy.Rules{{Tool: "work", Effect: policy.Allow}}}
			answered(t, a.Run(t.Context(), left.in))
			if got := pins(left.in.Session); len(got) != c.pins || c.pins == 1 && got[0] != left.entries["c1"] {
				t.Errorf("the session pins %q, want %d of the call's entry", got, c.pins)
			}
		})
	}
}

func TestAPinnedOutputIsNeverClearedReadOrUnread(t *testing.T) {
	calls := toolReply(t, call{"c2", "read", `{}`}, call{"c3", "read", `{}`}, call{"c4", "other", `{}`})
	for _, pins := range []bool{true, false} {
		t.Run(fmt.Sprintf("pinned %v", pins), func(t *testing.T) {
			client, sent := route(t, scripted(reading(t, "c1", 10, 1), reporting(t, 890, 1, calls), textReply(t, "Done.")), summedInTurn(t))
			other := tool.Tool{Name: "other", Facts: tool.Facts{ReadOnly: true}, Run: returning("last "+long, new([]string))}
			read := reader(tool.Facts{})
			if pins {
				read.Run = pinned(long, &tool.Pin{})
			}
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 3, Compaction: compact.Settings{Window: 700, Reserve: 100, Keep: 50}, Trusted: sources(read, other)}
			in := hi(t)
			r := answered(t, a.Run(t.Context(), in))
			models, _ := sent.requests()
			if pins {
				checkOutputsSent(t, "the last request", models[2], long, long, long, "last "+long)
				if got := compactions(r); len(got) != 0 {
					t.Errorf("the compactions are %+v, want none", got)
				}
				return
			}
			checkOutputsSent(t, "the last request", models[2], clearedNote, clearedNote, clearedNote, "last "+long)
			if n := len(clearings(in.Session)); n != 2 {
				t.Errorf("%d clearings, want one of what the model had read and one of what it hadn't", n)
			}
		})
	}
}

func TestPinsPastTheLimitAreSentAsTheyAre(t *testing.T) {
	client, sent := route(t, scripted(textReply(t, "Done.")), summedInTurn(t))
	s, w, in := watching(t, user("large "+strings.Repeat(words, 12)))
	first := in.Session.Branch()[0]
	in = past(t, s, in)
	add(t, in.Session, session.Pin{Entry: first.ID})
	w.batches = nil
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Compaction: small, Hooks: []hook.Hooks{{
		BeforeCompact: func(context.Context, hook.Compaction, *hook.CompactionChoice) error {
			t.Error("the hook was called, want nothing to compact")
			return nil
		},
	}}}
	r := answered(t, a.Run(t.Context(), in))
	models, summaries := sent.requests()
	if len(summaries) != 0 || len(failures(r)) != 0 || len(compactions(r)) != 0 {
		t.Errorf("%d summary requests, the failures %+v, and the compactions %+v, want none", len(summaries), failures(r), compactions(r))
	}
	checkBatches(t, w, []string{"begin", "item"}, []string{"item", "response", "end"})
	if got := sentLine(models[0]); !slices.Equal(got, []string{"user large wordwo", "user the old ques", "assistant the old answ", "user the new ques"}) {
		t.Errorf("the request holds %q, want the whole context", got)
	}
}

func TestPinnedMediaIsSentUnderItsNumber(t *testing.T) {
	for _, takes := range []bool{false, true} {
		client, sent := route(t, scripted(textReply(t, "Done.")), summedInTurn(t))
		in := holding(t, looking(protocol.InputText{Text: "first " + words}, picture("image/png", "a"), clip("a")), looking(picture("image/png", "b"), clip("b")))
		add(t, in.Session, session.Pin{Entry: in.Session.Branch()[1].ID})
		in.Input = []protocol.Item{looking(protocol.InputText{Text: "last"}, picture("image/png", "c"), clip("c"))}
		settings := compact.Settings{Window: 3_900, Reserve: 1_000, Keep: 1_200}
		answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Compaction: settings, Images: takes, Audio: takes}.Run(t.Context(), in))
		models, _ := sent.requests()
		msgs := models[0].Messages
		if len(msgs) != 3 {
			t.Fatalf("the request's roles are %q, want the summary, the pinned message, and the last", roles(msgs))
		}
		if takes {
			if images := sentImages(msgs); len(images) != 2 || string(images[0].Data) != "b" || string(images[1].Data) != "c" {
				t.Errorf("sent the images %+v, want the pinned one and the last", images)
			}
			continue
		}
		if want := strings.TrimSpace(imageNote(2) + clipNote(2)); strings.TrimSpace(msgs[1].Text) != want || msgs[2].Text != "last"+imageNote(3)+clipNote(3) {
			t.Errorf("sent %q and %q, want image and clip 2 and then 3", msgs[1].Text, msgs[2].Text)
		}
	}
}

func TestAfterACrashAPinIsNeitherAReplyNorInput(t *testing.T) {
	replied := session.Response{Call: 1, Model: served, Usage: replies(1)}
	for name, c := range map[string]struct {
		left  func(pin session.Pin) []session.Data
		calls int
	}{
		"after a reply": {func(p session.Pin) []session.Data { return []session.Data{replied, p} }, 0},
		"after a begin": {func(p session.Pin) []session.Data { return []session.Data{replied, session.Begin{}, p} }, 1},
		"after input":   {func(p session.Pin) []session.Data { return append(data(user("more")), p) }, 1},
	} {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "Done."))
			s, _, in := watching(t, user("hi"))
			out := pastLimit(t, in.Session, succeeding("c1", long))
			add(t, in.Session, c.left(session.Pin{Entry: out[0]})...)
			in.Session = open(t, s, in.Session.ID())
			answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1}.Run(t.Context(), in))
			if len(reqs()) != c.calls || in.Session.Unfinished() {
				t.Errorf("%d model calls, unfinished %v, want %d and the answer finished", len(reqs()), in.Session.Unfinished(), c.calls)
			}
		})
	}
}

func TestAFinalToolsPinnedOutputEndsTheAnswer(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c1", "submit", `{}`}), textReply(t, "never"))
	final := submit(new([]string))
	final.Run = pinned("submitted", &tool.Pin{})
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 2, FinalTool: "submit", Trusted: sources(final)}
	_, w, in := watching(t, user("hi"))
	r := answered(t, a.Run(t.Context(), in))
	checkFinal(t, r.result, "c1", "submitted")
	checkBatches(t, w, []string{"begin"}, []string{"item", "response"}, []string{"tool_start"}, []string{"item", "pin", "end"})

	s, _, cut := watching(t, user("hi"))
	add(t, cut.Session, session.Begin{}, session.Item{Item: submitCall("c2")}, session.Response{Call: 1, Model: served, Usage: replies(1)})
	entry := entryOf(t, cut.Session, "c2")
	done := succeeding("c2", "submitted")
	done.Answers = entry
	add(t, cut.Session, session.ToolStart{Entry: entry, Arguments: []byte(`{}`), RunKey: "k"}, done, session.Pin{Entry: entry})
	cut.Session = open(t, s, cut.Session.ID())
	r = answered(t, a.Run(t.Context(), cut))
	checkFinal(t, r.result, "c2", "submitted")
	if len(reqs()) != 1 {
		t.Errorf("%d model calls, want the first answer's alone", len(reqs()))
	}
}

func TestAHostsPinConflictsWithAnAnswerThatRuns(t *testing.T) {
	client, _ := serve(t, textReply(t, "Done."))
	s, _, in := watching(t, user("hi"))
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Hooks: beforeModel(func(context.Context, int) ([]protocol.Item, error) {
		add(t, open(t, s, in.Session.ID()), session.Pin{Entry: in.Session.Branch()[0].ID})
		return nil, nil
	})}
	if r := collect(t, a.Run(t.Context(), in)); !errors.Is(r.err, store.ErrConflict) {
		t.Errorf("error %v, want ErrConflict", r.err)
	}
}

func TestAPinnedCallOfSeveralIsSentWithItsReasoningInEachFormat(t *testing.T) {
	renamed := func(s string) string {
		return strings.NewReplacer("fc_1", "fc_2", `"c1"`, `"c2"`, `"index":0`, `"index":1`).Replace(s)
	}
	second := outputItem{added: renamed(responsesCall.added), done: renamed(responsesCall.done)}
	for _, d := range responsesCall.deltas {
		second.deltas = append(second.deltas, renamed(d))
	}
	encrypted := outputItem{
		added: `{"type":"reasoning","id":"rs_1","summary":[],"status":"in_progress"}`,
		done:  `{"type":"reasoning","id":"rs_1","summary":[],"encrypted_content":"c2VhbGVk","status":"completed"}`,
	}
	thinking := []string{`{"type":"thinking","thinking":"","signature":""}`, `{"type":"thinking_delta","thinking":"hm"}`, `{"type":"signature_delta","signature":"c2VhbGVk"}`}
	for name, c := range map[string]struct {
		over        connect
		first, last aitest.Reply
		member      string
		want        string
	}{
		"completions": {overCompletions, chatFrames("tool_calls", `{"reasoning_content":"hm"}`, chatCall, renamed(chatCall)), chatFrames("stop", chatText), "messages", `"reasoning_content":"hm"`},
		"responses": {overResponses(responses.Options{}), responsesFrames("completed", "null", encrypted, responsesCall, second),
			responsesFrames("completed", "null", responsesText), "input", `"encrypted_content":"c2VhbGVk"`},
		"messages": {overMessages, messagesFrames("tool_use", thinking, messagesCall, []string{renamed(messagesCall[0]), messagesCall[1]}),
			messagesFrames("end_turn", messagesText), "messages", `"signature":"c2VhbGVk"`},
	} {
		t.Run(name, func(t *testing.T) {
			client, reqs := serveOver(t, c.over, c.first, c.last, c.last)
			in := hi(t)
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 2, MaxOutputTokens: 64, Trusted: sources(lookup(new([]string)))}
			answered(t, a.Run(t.Context(), in))
			add(t, in.Session, session.Pin{Entry: outputEntry(t, in.Session, "c2")}, session.Item{Item: user("kept")})
			last, _ := in.Session.Last()
			add(t, in.Session, session.Checkpoint{Summary: "S", First: last.ID})
			answered(t, a.Run(t.Context(), in))
			var sent strings.Builder
			for _, v := range elements(t, reqs()[2], c.member) {
				sent.Write(v)
				sent.WriteString("\n")
			}
			if text := sent.String(); strings.Count(text, c.want) != 1 || strings.Contains(text, `"c1"`) || strings.Count(text, `"c2"`) != 2 {
				t.Errorf("the request's %s is\n%s\nwant the pinned pair alone, with its reasoning", c.member, text)
			}
		})
	}
}
