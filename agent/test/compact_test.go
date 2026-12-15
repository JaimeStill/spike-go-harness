package agent_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"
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

const (
	clearedNote = "[output cleared to save room: the call can be made again if its result is needed]"
	noteTokens  = (len(clearedNote) + 3) / 4
)

var (
	long  = strings.Repeat("long", 200)
	tight = compact.Settings{Window: 1_000, Reserve: 100, Keep: 50}
)

func reporting(t *testing.T, input, output int, r aitest.RawReply) aitest.RawReply {
	t.Helper()
	r.Frames = slices.Clone(r.Frames)
	r.Frames[len(r.Frames)-2] = chunk(t, nil, nil, map[string]any{"prompt_tokens": input, "completion_tokens": output, "total_tokens": 1})
	return r
}

func reader(facts tool.Facts) tool.Tool {
	facts.ReadOnly = true
	return tool.Tool{Name: "read", Facts: facts, Run: returning(long, new([]string))}
}

func reading(t *testing.T, id string, input, output int) aitest.RawReply {
	t.Helper()
	return reporting(t, input, output, toolReply(t, call{id, "read", `{}`}))
}

func clearings(s *session.Session) []session.Clearing {
	var all []session.Clearing
	for _, e := range s.Branch() {
		if c, ok := e.Data.(session.Clearing); ok {
			all = append(all, c)
		}
	}
	return all
}

func compactions(r record) []agent.Compacted {
	var all []agent.Compacted
	for _, e := range r.events {
		if e, ok := e.(agent.Compacted); ok {
			all = append(all, e)
		}
	}
	return all
}

func checkOutputsSent(t *testing.T, what string, req aitest.ChatRequest, want ...string) {
	t.Helper()
	if got := sentToolTexts(req); !slices.Equal(got, want) {
		t.Errorf("%s holds the outputs %.100q, want %.100q", what, got, want)
	}
}

func TestAnAnswerPastItsLimitClearsItsOldOutputsAtOnce(t *testing.T) {
	stores := map[string]session.Sessions{
		"memory": inMemory(t),
		"jsonl":  {Streams: jsonltest.Open(t, t.TempDir()).Streams(), ScratchDir: t.TempDir()},
	}
	for name, sessions := range stores {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t,
				reading(t, "c1", 100, 10), reading(t, "c2", 690, 10), reading(t, "c3", 690, 11),
				reading(t, "c4", 600, 100), reporting(t, 2_000, 10, textReply(t, "Done.")), textReply(t, "Again."),
			)
			w := &watched{Streams: sessions.Streams}
			sessions.Streams = w
			in := agent.Answer{Session: create(t, sessions), Input: []protocol.Item{user("hi")}}
			w.batches = nil
			var seen []string
			a := agent.Agent{
				Client: client, Model: "agent", Instructions: "Be brief.", MaxCalls: 6, Compaction: tight, Trusted: sources(reader(tool.Facts{})),
				Hooks: []hook.Hooks{{BeforeModel: func(_ context.Context, _ int, req *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
					notes := 0
					for _, item := range req.Input {
						if out, ok := item.(protocol.FunctionCallOutput); ok && out.Output == clearedNote {
							notes++
						}
					}
					seen = append(seen, fmt.Sprintf("%d items, %d cleared", len(req.Input), notes))
					return nil, nil, nil
				}}},
			}
			r := answered(t, a.Run(t.Context(), in))

			turn := func(n int, more ...string) []string {
				id := fmt.Sprintf("c%d", n)
				return append([]string{fmt.Sprintf("model %d", n), "appended 2", "call " + id, "appended 1", "result " + id, fmt.Sprintf("turn %d", n)}, more...)
			}
			after := 3 + 1 + 1 + 3*2 + 2*noteTokens + 200
			want := slices.Concat([]string{"start run", "appended 2"}, turn(1), turn(2),
				turn(3, "appended 1", fmt.Sprintf("compacted clearing 901 %d", after)), turn(4),
				[]string{"model 5", "appended 3", "turn 5", "answer"})
			if got := kinds(r); !slices.Equal(got, want) {
				t.Errorf("events = %q\nwant %q", got, want)
			}
			checkBatches(t, w, []string{"begin", "item"},
				[]string{"item", "response"}, []string{"tool_start"}, []string{"item"},
				[]string{"item", "response"}, []string{"tool_start"}, []string{"item"},
				[]string{"item", "response"}, []string{"tool_start"}, []string{"item"},
				[]string{"clearing"},
				[]string{"item", "response"}, []string{"tool_start"}, []string{"item"},
				[]string{"item", "response", "end"})
			if want := []string{"1 items, 0 cleared", "3 items, 0 cleared", "5 items, 0 cleared", "7 items, 2 cleared", "9 items, 2 cleared"}; !slices.Equal(seen, want) {
				t.Errorf("the hook saw %q, want %q", seen, want)
			}
			checkOutputsSent(t, "request 3", reqs()[2], long, long)
			checkOutputsSent(t, "request 4", reqs()[3], clearedNote, clearedNote, long)
			checkOutputsSent(t, "request 5", reqs()[4], clearedNote, clearedNote, long, long)
			if got, want := clearings(in.Session), []session.Clearing{{Outputs: []string{outputEntry(t, in.Session, "c1"), outputEntry(t, in.Session, "c2")}}}; !reflect.DeepEqual(got, want) {
				t.Errorf("the session holds %+v, want %+v", got, want)
			}

			whole := a
			whole.Compaction = compact.Settings{}
			at := slices.IndexFunc(in.Session.Branch(), func(e session.Entry) bool { _, ok := e.Data.(session.Clearing); return ok })
			branch := in.Session.Branch()
			forked, err := in.Session.Fork(t.Context(), sessions, branch[at].ID)
			if err != nil {
				t.Fatal(err)
			}
			answered(t, whole.Run(t.Context(), agent.Answer{Session: forked}))
			checkOutputsSent(t, "a fork's request", reqs()[5], clearedNote, clearedNote, long)
			if err := in.Session.Move(t.Context(), branch[at-1].ID); err != nil {
				t.Fatal(err)
			}
			answered(t, whole.Run(t.Context(), agent.Answer{Session: in.Session}))
			checkOutputsSent(t, "the request from before the compaction", reqs()[6], long, long, long)
		})
	}
}

func TestNothingIsStoredWhenThereIsNothingToClear(t *testing.T) {
	past := compact.Settings{Window: 200, Reserve: 100, Keep: 1}
	cases := map[string]struct {
		settings compact.Settings
		facts    tool.Facts
		output   string
		distrust bool
		clears   bool
	}{
		"with no window":                     {settings: compact.Settings{Reserve: 1, Keep: 1}, output: long},
		"all of it kept":                     {settings: compact.Settings{Window: 200, Reserve: 100, Keep: 10_000}, output: long},
		"outputs its tool keeps":             {settings: past, facts: tool.Facts{KeepOutput: true}, output: long},
		"outputs as short as the note":       {settings: compact.Settings{Window: 200, Reserve: 185, Keep: 1}, output: strings.Repeat("n", len(clearedNote))},
		"outputs an untrusted tool'd keep":   {settings: past, facts: tool.Facts{KeepOutput: true}, output: long, distrust: true, clears: true},
		"the same outputs, and nothing kept": {settings: past, output: long, clears: true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, reading(t, "c1", 500, 1), reading(t, "c2", 500, 1), reading(t, "c3", 500, 1), reporting(t, 500, 1, textReply(t, "Done.")))
			read := reader(c.facts)
			read.Run = returning(c.output, new([]string))
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 4, Compaction: c.settings, Trusted: sources(read)}
			if c.distrust {
				a.Trusted, a.Untrusted = nil, a.Trusted
				a.Policy = policy.Func(func(context.Context, policy.Call) (policy.Effect, error) { return policy.Allow, nil })
			}
			in := hi(t)
			r := answered(t, a.Run(t.Context(), in))
			if c.clears {
				if len(clearings(in.Session)) == 0 || len(compactions(r)) == 0 {
					t.Error("nothing was cleared, want the old outputs")
				}
				return
			}
			if stored, told := clearings(in.Session), compactions(r); len(stored)+len(told) != 0 {
				t.Errorf("stored %+v and yielded %+v, want neither", stored, told)
			}
			checkOutputsSent(t, "the last request", reqs()[3], c.output, c.output, c.output)
		})
	}
}

func TestAHooksOutputsAreNeverCleared(t *testing.T) {
	client, reqs := serve(t, reading(t, "c1", 10, 1), reading(t, "c2", 2_000, 1), textReply(t, "Done."))
	described := []protocol.Item{made("handoff", "read"), protocol.FunctionCallOutput{CallID: "handoff", Output: long}}
	a := agent.Agent{
		Client: client, Model: "agent", MaxCalls: 3, Compaction: tight, Trusted: sources(reader(tool.Facts{})),
		Hooks: []hook.Hooks{{BeforeModel: func(_ context.Context, call int, _ *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
			if call != 1 {
				return nil, nil, nil
			}
			return described, []hook.Usage{{Model: "vision", Tokens: tokens(5_000, 5_000)}}, nil
		}}},
	}
	r := answered(t, a.Run(t.Context(), hi(t)))
	checkOutputsSent(t, "request 2", reqs()[1], long, long)
	checkOutputsSent(t, "request 3", reqs()[2], long, clearedNote, long)
	if got := compactions(r); len(got) != 1 || got[0].Before != 2_201 {
		t.Errorf("compactions = %+v, want one from 2201 tokens, the handoff's usage not counted", got)
	}
}

func pastLimit(t *testing.T, s *session.Session, outputs ...session.Item) []string {
	t.Helper()
	var ids []string
	add(t, s, session.Begin{})
	for _, out := range outputs {
		fc := made(out.Item.(protocol.FunctionCallOutput).CallID, "read")
		add(t, s, session.Item{Item: fc})
		out.Answers = entryOf(t, s, fc.CallID)
		add(t, s, out)
		last, _ := s.Last()
		ids = append(ids, last.ID)
	}
	return ids
}

func TestAnAnswerWithNothingLeftToSendIsNotCompacted(t *testing.T) {
	for _, hooked := range []bool{false, true} {
		client, reqs := serve(t, textReply(t, "never"))
		s, w, in := watching(t, user("hi"))
		pastLimit(t, in.Session, succeeding("c1", long), succeeding("c2", long))
		add(t, in.Session, session.Response{Call: 2, Model: served, Usage: tokens(5_000, 1)})
		in.Session, w.batches = open(t, s, in.Session.ID()), nil
		a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Compaction: tight, Trusted: sources(reader(tool.Facts{}))}
		if hooked {
			a.Hooks = beforeModel(func(context.Context, int) ([]protocol.Item, error) { return nil, nil })
		}
		answered(t, a.Run(t.Context(), in))
		checkBatches(t, w, []string{"begin", "end"})
		if len(reqs()) != 0 {
			t.Errorf("%d model calls, want none", len(reqs()))
		}
	}
}

func TestMediaKeepTheirNumbersOnceTheirNeighborsAreCleared(t *testing.T) {
	for _, takes := range []bool{false, true} {
		client, reqs := serve(t, textReply(t, "Done."))
		in := holding(t, looking(protocol.InputText{Text: "first"}, picture("image/png", "a"), clip("a")))
		drawn := succeeding("c1", long)
		out := drawn.Item.(protocol.FunctionCallOutput)
		out.OutputParts = append(out.OutputParts, picture("image/png", "b"))
		drawn.Item = out
		cleared := pastLimit(t, in.Session, drawn)[0]
		in.Input = []protocol.Item{looking(protocol.InputText{Text: "last"}, picture("image/png", "c"), clip("c"))}
		a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Compaction: tight, Images: takes, Audio: takes}
		r := answered(t, a.Run(t.Context(), in))
		checkOutputsSent(t, "the request", reqs()[0], clearedNote)
		msgs := reqs()[0].Messages
		if got := roles(msgs); !slices.Equal(got, []string{"user", "assistant", "tool", "user"}) {
			t.Fatalf("the request's roles are %q, want no message of the cleared output's image", got)
		}
		if takes {
			images := sentImages(msgs)
			if len(images) != 2 || string(images[0].Data) != "a" || string(images[1].Data) != "c" {
				t.Errorf("sent the images %+v, want the first and the last", images)
			}
			continue
		}
		if msgs[0].Text != "first"+imageNote(1)+clipNote(1) || msgs[3].Text != "last"+imageNote(3)+clipNote(2) {
			t.Errorf("sent %q and %q, want images 1 and 3 and clips 1 and 2", msgs[0].Text, msgs[3].Text)
		}
		for _, w := range withheldEvents(r) {
			for _, e := range w.Entries {
				if e.Entry == cleared {
					t.Errorf("%+v counts the cleared output's image as withheld", w)
				}
			}
		}
	}
}

func TestAClearedOutputKeepsItsArtifactsLines(t *testing.T) {
	client, reqs := serve(t, reporting(t, 10, 1, toolReply(t, call{"c1", "save", `{}`})), reading(t, "c2", 2_000, 1), textReply(t, "Done."))
	save := saver(markdown("plan", "one"), markdown("plan", "three"))
	save.Run = func(context.Context, tool.Call) (tool.Result, error) {
		return tool.Result{Parts: tool.Text(long).Parts, Artifacts: []tool.Artifact{markdown("plan", "one"), markdown("plan", "three")}}, nil
	}
	in := hi(t)
	answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 3, Compaction: tight, Trusted: sources(save, reader(tool.Facts{}))}.Run(t.Context(), in))
	lines := savedLine("plan", 1, 3) + "\n" + savedLine("plan", 2, 5)
	checkOutputsSent(t, "request 2", reqs()[1], long+"\n"+lines)
	checkOutputsSent(t, "request 3", reqs()[2], clearedNote+"\n"+lines, long)
	if got, want := heldArtifacts(t, in.Session), []string{"plan 1: one", "plan 2: three"}; !slices.Equal(got, want) {
		t.Errorf("the session holds %q, want %q", got, want)
	}
}

func TestAnAnswerGoesOnAfterACrashJustPastACompaction(t *testing.T) {
	waits := tool.Tool{Name: "ask", Run: returning(long, new([]string))}
	for name, resumes := range map[string]bool{"Run": false, "Resume": true} {
		t.Run(name, func(t *testing.T) {
			replies := []aitest.Reply{reading(t, "c1", 10, 1), reading(t, "c2", 2_000, 1), reporting(t, 900, 1, textReply(t, "Done."))}
			if resumes {
				replies[1] = reporting(t, 2_000, 1, toolReply(t, call{"c2", "ask", `{}`}))
			}
			client, reqs := serve(t, replies...)
			s, w, in := watching(t, user("hi"))
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 3, Compaction: tight, Trusted: sources(reader(tool.Facts{}), waits)}
			if resumes {
				answered(t, a.Run(t.Context(), in))
			}
			dead := false
			w.after = func(batch []string) error {
				if dead = slices.Contains(batch, "clearing"); dead {
					return errFull
				}
				return nil
			}
			w.during = func([]string) error {
				if dead {
					return errFull
				}
				return nil
			}
			seq := a.Run(t.Context(), in)
			if resumes {
				seq = a.Resume(t.Context(), in, approving(t, in.Session, "c2"))
			}
			if r := collect(t, seq); !errors.Is(r.err, errFull) || len(reqs()) != 2 {
				t.Fatalf("error %v after %d model calls, want the full disk's after 2", r.err, len(reqs()))
			}
			w.after, w.during, w.batches = nil, nil, nil
			in.Session = open(t, s, in.Session.ID())
			last, _ := in.Session.Last()
			if _, ok := last.Data.(session.Clearing); !ok || !in.Session.Unfinished() {
				t.Fatalf("the session ends with %T, unfinished %v, want a clearing in an unfinished one", last.Data, in.Session.Unfinished())
			}
			r := answered(t, a.Run(t.Context(), in))
			checkBatches(t, w, []string{"begin"}, []string{"item", "response", "end"})
			if len(reqs()) != 3 || r.result.Response.OutputText() != "Done." || len(compactions(r)) != 0 {
				t.Fatalf("%d model calls, compactions %+v, want 3 and no other", len(reqs()), compactions(r))
			}
			checkOutputsSent(t, "the request", reqs()[2], clearedNote, long)
			want := compact.Totals{served: {InputTokens: 2_910, OutputTokens: 3, TotalTokens: 3}}
			checkUsage(t, "the answer", r.end.Usage, want)
			checkUsage(t, "as stored, the answer", lastUsage(in.Session), want)
		})
	}
}

func TestAfterACrashAClearingIsNeitherAReplyNorInput(t *testing.T) {
	replied := session.Response{Call: 1, Model: served, Usage: replies(1)}
	cases := map[string]struct {
		left  func(clearing session.Clearing) []session.Data
		calls int
	}{
		"after a reply":             {func(c session.Clearing) []session.Data { return []session.Data{replied, c} }, 0},
		"after a begin":             {func(c session.Clearing) []session.Data { return []session.Data{replied, session.Begin{}, c} }, 1},
		"after input":               {func(c session.Clearing) []session.Data { return append(data(user("more")), c) }, 1},
		"after a reply and a usage": {func(c session.Clearing) []session.Data { return []session.Data{replied, c, session.Usage{}} }, 0},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "Done."))
			s, _, in := watching(t, user("hi"))
			out := pastLimit(t, in.Session, succeeding("c1", long))
			add(t, in.Session, c.left(session.Clearing{Outputs: out})...)
			in.Session = open(t, s, in.Session.ID())
			answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1}.Run(t.Context(), in))
			if len(reqs()) != c.calls || in.Session.Unfinished() {
				t.Errorf("%d model calls, unfinished %v, want %d and the answer finished", len(reqs()), in.Session.Unfinished(), c.calls)
			}
		})
	}
}

func TestAFinalToolsSuccessOutlivesAClearingAfterIt(t *testing.T) {
	client, reqs := serve(t, textReply(t, "never"))
	s, _, in := watching(t, user("hi"))
	cleared := pastLimit(t, in.Session, succeeding("c1", long))
	add(t, in.Session, session.Item{Item: submitCall("c2")}, session.Response{Call: 1, Model: served, Usage: replies(1)})
	entry := entryOf(t, in.Session, "c2")
	done := succeeding("c2", "submitted")
	done.Answers = entry
	add(t, in.Session, session.ToolStart{Entry: entry, Arguments: []byte(`{}`), RunKey: "k"}, done, session.Clearing{Outputs: cleared})
	in.Session = open(t, s, in.Session.ID())
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, FinalTool: "submit", Compaction: tight, Trusted: sources(submit(new([]string)))}
	r := answered(t, a.Run(t.Context(), in))
	checkFinal(t, r.result, "c2", "submitted")
	if len(reqs()) != 0 {
		t.Errorf("%d model calls, want none", len(reqs()))
	}
}

func TestACompactionThatConflictsEndsTheAnswer(t *testing.T) {
	client, reqs := serve(t, reading(t, "c1", 10, 1), reading(t, "c2", 2_000, 1), textReply(t, "never"))
	s, w, in := watching(t, user("hi"))
	var other *session.Session
	w.during = func(batch []string) error {
		if !slices.Contains(batch, "clearing") {
			return nil
		}
		other = open(t, s, in.Session.ID())
		_, err := other.Append(t.Context(), session.Item{Item: user("from elsewhere")})
		return err
	}
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 3, Compaction: tight, Trusted: sources(reader(tool.Facts{}))}
	r := collect(t, a.Run(t.Context(), in))
	if !errors.Is(r.err, store.ErrConflict) || len(reqs()) != 2 || len(compactions(r)) != 0 {
		t.Errorf("error %v after %d model calls and the compactions %+v, want ErrConflict after 2 and none", r.err, len(reqs()), compactions(r))
	}
	if last, _ := open(t, s, in.Session.ID()).Last(); !reflect.DeepEqual(last.Data, data(user("from elsewhere"))[0]) {
		t.Errorf("the session ends with %+v, want the other writer's message", last.Data)
	}
}

func TestACompactionThatCannotWorkPanics(t *testing.T) {
	client, _ := serve(t, textReply(t, "never"))
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Compaction: compact.Settings{Window: 10}}
	in := hi(t)
	for method, start := range map[string]func(){
		"Run":    func() { a.Run(t.Context(), in) },
		"Resume": func() { a.Resume(t.Context(), in, nil) },
		"Await":  func() { a.Await(t.Context(), in, func(context.Context) error { return nil }) },
	} {
		func() {
			defer func() {
				if said := fmt.Sprint(recover()); !strings.Contains(said, "Agent."+method) || !strings.Contains(said, "leaves nothing of a window of 10") {
					t.Errorf("%s panicked with %q, want it to name the method and the window", method, said)
				}
			}()
			start()
		}()
	}
}

func TestAnOutputIsKeptAsItsToolDeclaredWhenItWasStored(t *testing.T) {
	keeps, plain := reader(tool.Facts{KeepOutput: true}), reader(tool.Facts{})
	allow := policy.Func(func(context.Context, policy.Call) (policy.Effect, error) { return policy.Allow, nil })
	cases := map[string]struct {
		first, then agent.Agent
		sends       string
	}{
		"its tool no longer offered": {agent.Agent{Trusted: sources(keeps)}, agent.Agent{}, long},
		"its tool changed":           {agent.Agent{Trusted: sources(keeps)}, agent.Agent{Trusted: sources(plain)}, long},
		"its tool trusted no longer": {agent.Agent{Trusted: sources(keeps)}, agent.Agent{Untrusted: sources(plain)}, long},
		"declared since":             {agent.Agent{Trusted: sources(plain)}, agent.Agent{Trusted: sources(keeps)}, clearedNote},
		"trusted since":              {agent.Agent{Untrusted: sources(keeps), Policy: allow}, agent.Agent{Trusted: sources(keeps)}, clearedNote},
	}
	for name, c := range cases {
		for _, backend := range []string{"memory", "jsonl"} {
			t.Run(name+", "+backend, func(t *testing.T) {
				sessions, restart := inMemory(t), func(s session.Sessions) session.Sessions { return s }
				if backend == "jsonl" {
					dir := t.TempDir()
					restart = func(s session.Sessions) session.Sessions {
						s.Streams = jsonltest.Open(t, dir).Streams()
						return s
					}
					sessions = restart(sessions)
				}
				client, reqs := serve(t, reading(t, "c1", 10, 1), reporting(t, 2_000, 1, textReply(t, "Done.")), textReply(t, "Again."))
				in := agent.Answer{Session: create(t, sessions, user("hi"))}
				c.first.Client, c.first.Model, c.first.MaxCalls = client, "agent", 2
				c.then.Client, c.then.Model, c.then.MaxCalls, c.then.Compaction = client, "agent", 1, tight
				c.then.Hooks = []hook.Hooks{{BeforeCompact: func(_ context.Context, what hook.Compaction, choice *hook.CompactionChoice) error {
					choice.Skip = what.Layer == hook.LayerCheckpoint
					return nil
				}}}
				answered(t, c.first.Run(t.Context(), in))

				sessions = restart(sessions)
				reopened := open(t, sessions, in.Session.ID())
				last, _ := reopened.Last()
				forked, err := reopened.Fork(t.Context(), sessions, last.ID)
				if err != nil {
					t.Fatal(err)
				}
				for what, s := range map[string]*session.Session{"reopened": reopened, "forked": open(t, sessions, forked.ID())} {
					answered(t, c.then.Run(t.Context(), agent.Answer{Session: s, Input: []protocol.Item{user(strings.Repeat("more", 100))}}))
					sent := reqs()
					checkOutputsSent(t, what+", the request", sent[len(sent)-1], c.sends)
				}
			})
		}
	}
}
