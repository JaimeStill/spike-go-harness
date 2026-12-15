package agent_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/internal/jsonltest"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	summaryOpening = "[Summary of the earlier messages]"
	writerOpening  = "You write the summary"
)

var (
	words = strings.Repeat("word", 200)
	small = compact.Settings{Window: 3_000, Reserve: 1_000, Keep: 200}
)

type routed struct {
	mu                sync.Mutex
	models, summaries []aitest.ChatRequest
}

func isSummary(req aitest.ChatRequest) bool {
	return len(req.Messages) > 0 && strings.HasPrefix(req.Messages[0].Text, writerOpening)
}

func (r *routed) requests() (models, summaries []aitest.ChatRequest) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.models), slices.Clone(r.summaries)
}

func route(t *testing.T, model, summary func(n int, req aitest.ChatRequest) aitest.Reply) (*ai.Client, *routed) {
	t.Helper()
	r := &routed{}
	e := aitest.Serve(t, aitest.Routes{ChatCompletions: func(_ context.Context, req aitest.ChatRequest) aitest.Reply {
		r.mu.Lock()
		to, answer := &r.models, model
		if isSummary(req) {
			to, answer = &r.summaries, summary
		}
		*to = append(*to, req)
		n := len(*to)
		r.mu.Unlock()
		return answer(n, req)
	}})
	return dial(t, e.URL(), nil), r
}

func scripted(replies ...aitest.Reply) func(int, aitest.ChatRequest) aitest.Reply {
	return func(n int, _ aitest.ChatRequest) aitest.Reply { return replies[min(n, len(replies))-1] }
}

func summed(t *testing.T, n int) aitest.RawReply {
	t.Helper()
	return reporting(t, 1_000*n, n, textReply(t, fmt.Sprintf("S%d", n)))
}

func summedInTurn(t *testing.T) func(int, aitest.ChatRequest) aitest.Reply {
	return func(n int, _ aitest.ChatRequest) aitest.Reply { return summed(t, n) }
}

func checkpoints(s *session.Session) []session.Checkpoint {
	var all []session.Checkpoint
	for _, e := range s.Branch() {
		if c, ok := e.Data.(session.Checkpoint); ok {
			all = append(all, c)
		}
	}
	return all
}

func failures(r record) []agent.SummaryFailed {
	var all []agent.SummaryFailed
	for _, e := range r.events {
		if e, ok := e.(agent.SummaryFailed); ok {
			all = append(all, e)
		}
	}
	return all
}

func sentLine(req aitest.ChatRequest) []string {
	var all []string
	for _, m := range req.Messages {
		text := m.Text
		if rest, ok := strings.CutPrefix(text, summaryOpening); ok {
			_, text, _ = strings.Cut(rest, "<summary>\n")
			text, _, _ = strings.Cut(text, "\n</summary>")
			text = "summary " + text
		}
		all = append(all, strings.TrimSpace(m.Role+" "+text[:min(len(text), 12)]))
	}
	return all
}

func history(t *testing.T, req aitest.ChatRequest) string {
	t.Helper()
	if len(req.Messages) != 2 || req.Messages[1].Role != "user" {
		t.Fatalf("the summary's request has the roles %q, want system and user", roles(req.Messages))
	}
	return req.Messages[1].Text
}

func past(t *testing.T, s session.Sessions, in agent.Answer) agent.Answer {
	t.Helper()
	add(t, in.Session, session.Begin{}, session.Item{Item: user("the old question " + words)},
		session.Item{Item: protocol.Message{Role: protocol.RoleAssistant, Content: []protocol.ContentPart{protocol.OutputText{Text: "the old answer " + words}}}},
		session.Response{Call: 1, Model: served, Usage: tokens(5_000, 5)}, session.End{Outcome: session.Finished})
	in.Session = open(t, s, in.Session.ID())
	in.Input = []protocol.Item{user("the new question " + words)}
	return in
}

func TestASessionPassesItsWindowSeveralTimesAndGoesOn(t *testing.T) {
	stores := map[string]session.Sessions{
		"memory": inMemory(t),
		"jsonl":  {Streams: jsonltest.Open(t, t.TempDir()).Streams(), ScratchDir: t.TempDir()},
	}
	const turns = 30
	for name, sessions := range stores {
		t.Run(name, func(t *testing.T) {
			client, sent := route(t, func(n int, req aitest.ChatRequest) aitest.Reply {
				held := 0
				for _, m := range req.Messages {
					held += (len(m.Text) + 3) / 4
				}
				if n == turns {
					return reporting(t, held, 10, textReply(t, "Done."))
				}
				if held+200 > small.Window {
					return aitest.ErrorReply{Status: http.StatusBadRequest, Message: "too long"}
				}
				return reporting(t, held, 210, reply(t, "tool_calls", fmt.Sprintf("step %d %s", n, words), call{fmt.Sprintf("c%d", n), "read", `{}`}))
			}, summedInTurn(t))
			var called []int
			in := agent.Answer{Session: create(t, sessions), Input: []protocol.Item{user("the question")}}
			a := agent.Agent{
				Client: client, Model: "agent", Instructions: "Be brief.", MaxCalls: turns, Compaction: small,
				Trusted: sources(reader(tool.Facts{})), Hooks: beforeModel(func(_ context.Context, call int) ([]protocol.Item, error) {
					called = append(called, call)
					return nil, nil
				}),
			}
			r := answered(t, a.Run(t.Context(), in))
			models, summaries := sent.requests()
			stored := checkpoints(in.Session)
			if len(models) != turns || len(called) != turns || len(stored) < 3 {
				t.Fatalf("%d model calls, %d of the hook, and %d checkpoints, want %d, %d, and several", len(models), len(called), len(stored), turns, turns)
			}
			if strings.Contains(r.deltas, "S1") || !strings.Contains(r.deltas, "step 1 ") {
				t.Error("the host was yielded a summary's text, or not the answer's")
			}
			for i, req := range summaries {
				text := history(t, req)
				if strings.Contains(string(req.Body), `"tools"`) || strings.Contains(string(req.Body), `"tool_choice"`) {
					t.Errorf("summary request %d offers tools", i+1)
				}
				if i == 0 && !strings.Contains(text, "the question") || i > 0 && !strings.Contains(text, fmt.Sprintf("<summary_so_far>\nS%d\n</summary_so_far>", i)) {
					t.Errorf("summary request %d doesn't build on what came before: %.200q", i+1, text)
				}
			}
			var layers []agent.Compacted
			for _, e := range compactions(r) {
				if e.Layer == agent.LayerCheckpoint {
					layers = append(layers, e)
				}
			}
			written := summariesAt(in.Session)
			for i, c := range stored {
				if c.Summary != fmt.Sprintf("S%d", written[i]) || c.Before <= 2_000 || c.After >= c.Before || c.After > 2_000 {
					t.Errorf("checkpoint %d is %+v, want S%d and room made", i+1, c, written[i])
				}
				if layers[i] != (agent.Compacted{Layer: agent.LayerCheckpoint, Before: c.Before, After: c.After}) {
					t.Errorf("the event of checkpoint %d is %+v, want its estimates, %d and %d", i+1, layers[i], c.Before, c.After)
				}
			}
			last := sentLine(models[turns-1])
			if want := fmt.Sprintf("user summary S%d", len(summaries)); last[0] != "system Be brief." || last[1] != want || slices.Contains(last, "user the question") {
				t.Errorf("the last request holds %q, want the system prompt and then %q", last, want)
			}
			checkAnswersPaired(t, models)
			want := compact.Total(in.Session.Branch()...)
			checkUsage(t, "the answer", r.end.Usage, want)
			spent := compact.Totals{}
			for _, e := range in.Session.Branch() {
				if u, ok := e.Data.(session.Usage); ok {
					spent.Add(session.Entry{Data: u})
				}
			}
			n := len(summaries)
			checkUsage(t, "the summaries", spent, compact.Totals{served: {InputTokens: 1_000 * n * (n + 1) / 2, OutputTokens: n * (n + 1) / 2, TotalTokens: n}})
		})
	}
}

func summariesAt(s *session.Session) []int {
	var at []int
	used := 0
	for _, e := range s.Branch() {
		switch e.Data.(type) {
		case session.Checkpoint:
			at = append(at, used)
		case session.Usage:
			used++
			at[len(at)-1] = used
		}
	}
	return at
}

func checkAnswersPaired(t *testing.T, reqs []aitest.ChatRequest) {
	t.Helper()
	for i, req := range reqs {
		calls := len(sentCallArguments(t, req))
		if outputs := len(sentToolTexts(req)); outputs != calls {
			t.Errorf("request %d holds %d calls and %d outputs, want one for each", i+1, calls, outputs)
		}
	}
}

func TestACheckpointIsStoredWithItsUsageAheadOfTheHooks(t *testing.T) {
	client, sent := route(t, scripted(textReply(t, "Done.")), summedInTurn(t))
	s, w, in := watching(t)
	in = past(t, s, in)
	w.batches = nil
	var seen []string
	a := agent.Agent{
		Client: client, Model: "agent", MaxCalls: 1, Compaction: small, MaxOutputTokens: 321,
		Reasoning: protocol.ReasoningParam{Effort: protocol.ReasoningEffortLow},
		Hooks: []hook.Hooks{{BeforeModel: func(_ context.Context, _ int, req *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
			seen = append(seen, req.Input[0].(protocol.Message).Content[0].(protocol.InputText).Text)
			return nil, nil, nil
		}}},
	}
	r := answered(t, a.Run(t.Context(), in))
	checkBatches(t, w, []string{"begin", "item"}, []string{"checkpoint", "usage"}, []string{"item", "response", "end"})
	c := checkpoints(in.Session)[0]
	want := []string{"start run", "appended 2", fmt.Sprintf("compacted checkpoint 5210 %d", c.After), "model 1", "appended 3", "turn 1", "answer"}
	if got := slices.Compact(slices.DeleteFunc(kinds(r), func(k string) bool { return k == "appended 2" })); !slices.Equal(got, slices.Delete(want, 1, 2)) {
		t.Errorf("events = %q, want %q", got, want)
	}
	if len(seen) != 1 || !strings.HasPrefix(seen[0], summaryOpening) {
		t.Errorf("the hook saw %.60q, want the summary first", seen)
	}
	models, summaries := sent.requests()
	if got := sentLine(models[0]); !slices.Equal(got, []string{"user summary S1", "user the new ques"}) {
		t.Errorf("the request holds %q, want the summary and the new question", got)
	}
	if req := summaries[0]; req.Model != "agent" || req.MaxTokens != 321 || req.ReasoningEffort != "low" {
		t.Errorf("the summary's request has the model %q, the limit %d, and the effort %q, want the agent's", req.Model, req.MaxTokens, req.ReasoningEffort)
	}
	if text := history(t, summaries[0]); !strings.Contains(text, "the old answer") || strings.Contains(text, "the new question") {
		t.Errorf("the summary is asked of %.100q, want what precedes the new question", text)
	}
}

func TestASummaryThatFailsIsReportedAndTriedAgainAtTheNextCall(t *testing.T) {
	refusing := reply(t, "stop", "", []call(nil)...)
	refusing.Frames = slices.Insert(refusing.Frames, 1, chunk(t, map[string]any{"refusal": "I won't."}, nil, nil))
	down := aitest.ErrorReply{Status: http.StatusServiceUnavailable, Message: "down"}
	cases := map[string]struct {
		replies []aitest.Reply
		sends   int
		cause   func(error) bool
	}{
		"refused by the endpoint": {[]aitest.Reply{down}, 1, func(err error) bool {
			e, ok := errors.AsType[*ai.APIError](err)
			return ok && e.Status == http.StatusServiceUnavailable
		}},
		"broken off at each repeat": {[]aitest.Reply{dropped(summed(t, 9), 2), dropped(summed(t, 9), 2)}, 2, func(err error) bool { return strings.Contains(err.Error(), "EOF") }},
		"empty":                     {[]aitest.Reply{textReply(t, " ")}, 1, func(err error) bool { return strings.Contains(err.Error(), "empty") }},
		"cut off":                   {[]aitest.Reply{reply(t, "length", "Par")}, 1, func(err error) bool { return errors.Is(err, agent.ErrMaxOutputTokens) }},
		"filtered":                  {[]aitest.Reply{reply(t, "content_filter", "Par")}, 1, func(err error) bool { return strings.Contains(err.Error(), "incomplete") }},
		"a refusal":                 {[]aitest.Reply{refusing}, 1, func(err error) bool { return strings.Contains(err.Error(), "I won't.") }},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, sent := route(t, scripted(reading(t, "c1", 5_000, 1), textReply(t, "Done.")),
				func(n int, _ aitest.ChatRequest) aitest.Reply {
					if n <= len(c.replies) {
						return c.replies[n-1]
					}
					return summed(t, 1)
				})
			s, w, in := watching(t)
			in = past(t, s, in)
			w.batches = nil
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 2, MaxRepeats: 1, Compaction: small, Trusted: sources(reader(tool.Facts{}))}
			r := answered(t, a.Run(t.Context(), in))
			failed := failures(r)
			if len(failed) != 1 || failed[0].Call != 1 || !c.cause(failed[0].Cause) {
				t.Fatalf("the failures are %+v, want one at model call 1 with its cause", failed)
			}
			models, summaries := sent.requests()
			if len(summaries) != c.sends+1 || len(r.repeats) != 0 {
				t.Errorf("%d summary requests and %d Repeats, want %d and none", len(summaries), len(r.repeats), c.sends+1)
			}
			checkBatches(t, w, []string{"begin", "item"}, []string{"item", "response"}, []string{"tool_start"}, []string{"item"},
				[]string{"checkpoint", "usage"}, []string{"item", "response", "end"})
			if got := sentLine(models[0]); !slices.Equal(got, []string{"user the old ques", "assistant the old answ", "user the new ques"}) {
				t.Errorf("the call after the failure holds %q, want the whole context", got)
			}
			if got := sentLine(models[1]); !slices.Equal(got, []string{"user summary S1", "assistant", "tool longlonglong"}) {
				t.Errorf("the next call holds %q, want the summary", got)
			}
			checkUsage(t, "the answer", r.end.Usage, compact.Totals{served: {InputTokens: 6_010, OutputTokens: 7, TotalTokens: 17}})
		})
	}
}

func TestASummarysRequestIsRepeatedWithNoWordToTheHost(t *testing.T) {
	for name, broken := range map[string]aitest.Reply{"a broken stream": dropped(summed(t, 9), 2), "an unparsed reply": unparsed(http.StatusInternalServerError, "peg-native")} {
		client, sent := route(t, scripted(textReply(t, "Done.")), scripted(broken, summed(t, 1)))
		s, _, in := watching(t)
		in = past(t, s, in)
		r := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, MaxRepeats: 1, Compaction: small}.Run(t.Context(), in))
		if _, summaries := sent.requests(); len(summaries) != 2 || len(r.repeats)+len(failures(r)) != 0 || len(checkpoints(in.Session)) != 1 || r.deltas != "Done." {
			t.Errorf("%s: %d requests, the Repeats %+v, the failures %+v, and the text %q, want 2, none, none, and the answer's", name, len(summaries), r.repeats, failures(r), r.deltas)
		}
	}
}

func TestAPartThatFailsLeavesNothingOfTheSummary(t *testing.T) {
	client, sent := route(t, scripted(textReply(t, "Done.")), scripted(summed(t, 1), summed(t, 2), textReply(t, "")))
	s, w, in := watching(t)
	for i := range 12 {
		add(t, in.Session, session.Item{Item: user(fmt.Sprintf("message %d %s", i, words))})
	}
	in = past(t, s, in)
	w.batches = nil
	r := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Compaction: small}.Run(t.Context(), in))
	if _, summaries := sent.requests(); len(summaries) != 3 || len(failures(r)) != 1 {
		t.Fatalf("%d summary requests and the failures %+v, want the third to fail", len(summaries), failures(r))
	}
	checkBatches(t, w, []string{"begin", "item"}, []string{"item", "response", "end"})
	checkUsage(t, "the answer", r.end.Usage, compact.Totals{served: {InputTokens: 10, OutputTokens: 5, TotalTokens: 15}})
}

func TestACancelWhileASummaryIsWrittenEndsTheAnswer(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client, sent := route(t, scripted(textReply(t, "never")), func(int, aitest.ChatRequest) aitest.Reply {
		cancel()
		return silent(summed(t, 1), 2)
	})
	s, w, in := watching(t)
	in = past(t, s, in)
	w.batches = nil
	r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, MaxRepeats: 3, Compaction: small}.Run(ctx, in))
	models, summaries := sent.requests()
	if !errors.Is(r.err, context.Canceled) || len(models) != 0 || len(summaries) != 1 || len(failures(r)) != 0 || r.end.Outcome != session.Cancelled {
		t.Errorf("error %v, %d model calls, %d summary requests, the failures %+v, want the cancel's after one summary request", r.err, len(models), len(summaries), failures(r))
	}
	checkBatches(t, w, []string{"begin", "item"}, []string{"end"})
}

func TestAnAnswerGoesOnAfterACrashOnEitherSideOfACheckpoint(t *testing.T) {
	errDead := errors.New("the process died")
	for name, c := range map[string]struct {
		stored    bool
		summaries int
	}{"before it is stored": {false, 2}, "after it is stored": {true, 1}} {
		t.Run(name, func(t *testing.T) {
			client, sent := route(t, scripted(reporting(t, 100, 1, textReply(t, "Done."))), scripted(summed(t, 1), summed(t, 2)))
			w := &watched{Streams: jsonltest.Open(t, t.TempDir()).Streams()}
			s := session.Sessions{Streams: w, ScratchDir: t.TempDir()}
			in := past(t, s, agent.Answer{Session: create(t, s)})
			dead := false
			w.during = func(batch []string) error {
				if !c.stored && batch[0] == "checkpoint" {
					dead = true
				}
				if dead {
					return errDead
				}
				return nil
			}
			w.after = func(batch []string) error {
				if dead = batch[0] == "checkpoint"; dead {
					return errDead
				}
				return nil
			}
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Compaction: small}
			if r := collect(t, a.Run(t.Context(), in)); !errors.Is(r.err, errDead) {
				t.Fatalf("error %v, want the crash's", r.err)
			}
			w.during, w.after = nil, nil
			in = agent.Answer{Session: open(t, s, in.Session.ID())}
			last, _ := in.Session.Last()
			if _, spent := last.Data.(session.Usage); spent != c.stored || !in.Session.Unfinished() || len(checkpoints(in.Session)) != c.summaries%2 {
				t.Fatalf("the crash left %T last, unfinished %v, with %d checkpoints", last.Data, in.Session.Unfinished(), len(checkpoints(in.Session)))
			}
			r := answered(t, a.Run(t.Context(), in))
			models, summaries := sent.requests()
			want := fmt.Sprintf("S%d", c.summaries)
			if stored := checkpoints(in.Session); len(summaries) != c.summaries || len(models) != 1 || len(stored) != 1 || stored[0].Summary != want {
				t.Fatalf("%d summary requests, %d model calls, and the checkpoints %+v, want %d, 1, and %s", len(summaries), len(models), stored, c.summaries, want)
			}
			if got := sentLine(models[0]); !slices.Equal(got, []string{"user summary " + want, "user the new ques"}) || r.result.Response.OutputText() != "Done." {
				t.Errorf("the request holds %q, want the summary and the question", got)
			}
			n := c.summaries
			checkUsage(t, "the answer", r.end.Usage, compact.Totals{served: {InputTokens: 1_000*n + 100, OutputTokens: n + 1, TotalTokens: 2}})
		})
	}
}

func TestAfterACrashACheckpointIsNeitherAReplyNorInput(t *testing.T) {
	replied := session.Response{Call: 1, Model: served, Usage: replies(1)}
	for name, c := range map[string]struct {
		before []session.Data
		calls  int
	}{
		"after a reply": {[]session.Data{replied}, 0},
		"after a begin": {[]session.Data{replied, session.Begin{}}, 1},
		"after input":   {data(user("more")), 1},
	} {
		client, reqs := serve(t, textReply(t, "Done."))
		s, _, in := watching(t, user("hi"), user("there"))
		kept, _ := in.Session.Last()
		add(t, in.Session, session.Begin{})
		add(t, in.Session, c.before...)
		add(t, in.Session, session.Checkpoint{Summary: "S", First: kept.ID}, session.Usage{Model: served})
		in.Session = open(t, s, in.Session.ID())
		answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1}.Run(t.Context(), in))
		if len(reqs()) != c.calls || in.Session.Unfinished() {
			t.Errorf("%s: %d model calls, unfinished %v, want %d and the answer finished", name, len(reqs()), in.Session.Unfinished(), c.calls)
		}
	}
}

func TestACheckpointThatConflictsEndsTheAnswer(t *testing.T) {
	s, _, in := watching(t)
	in = past(t, s, in)
	client, sent := route(t, scripted(textReply(t, "never")), func(int, aitest.ChatRequest) aitest.Reply {
		other, err := s.Open(context.Background(), in.Session.ID())
		if err == nil {
			_, err = other.Append(context.Background(), session.Item{Item: user("from elsewhere")})
		}
		if err != nil {
			t.Error(err)
		}
		return summed(t, 1)
	})
	r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Compaction: small}.Run(t.Context(), in))
	if models, _ := sent.requests(); !errors.Is(r.err, store.ErrConflict) || len(models) != 0 || len(compactions(r)) != 0 {
		t.Errorf("error %v after %d model calls, want ErrConflict and none", r.err, len(models))
	}
}

func TestACheckpointListsTheNewestScratchFiles(t *testing.T) {
	for name, count := range map[string]int{"none": 0, "a few": 3, "past the most listed": 130} {
		t.Run(name, func(t *testing.T) {
			client, sent := route(t, scripted(textReply(t, "Done.")), summedInTurn(t))
			s, _, in := watching(t)
			in = past(t, s, in)
			scratch, err := in.Session.Scratch()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = scratch.Close() }()
			if err := os.MkdirAll(filepath.Join(scratch.Name(), "deep", "er"), 0o700); err != nil {
				t.Fatal(err)
			}
			put := func(path string, age int) {
				t.Helper()
				path = filepath.Join(scratch.Name(), path)
				at := time.Now().Add(-time.Duration(age) * time.Minute)
				if err := errors.Join(os.WriteFile(path, []byte("x"), 0o600), os.Chtimes(path, at, at)); err != nil {
					t.Fatal(err)
				}
			}
			var want []string
			for i := range count {
				path := fmt.Sprintf("f%03d.txt", count-i)
				if i%2 == 1 {
					path = "deep/er/" + path
				}
				put(path, i+1)
				want = append(want, path)
			}
			more := max(count-100, 0)
			if count > 0 {
				put("two\nlines", 0)
				more++
			}
			if err := os.Symlink(scratch.Name(), filepath.Join(scratch.Name(), "loop")); err != nil {
				t.Fatal(err)
			}
			want = want[:min(count, 100)]
			answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Compaction: small}.Run(t.Context(), in))
			c := checkpoints(in.Session)[0]
			if !slices.Equal(c.Files, want) || c.More != more {
				t.Errorf("the checkpoint lists %q and %d more, want %q and %d", c.Files, c.More, want, more)
			}
			models, _ := sent.requests()
			told := models[0].Messages[0].Text
			for _, file := range want {
				if !strings.Contains(told, "\n- "+file) {
					t.Errorf("the model isn't told of %s", file)
				}
			}
			if strings.Contains(told, "scratch") != (count > 0) || more > 0 && !strings.HasSuffix(told, fmt.Sprintf("\nand %d more", more)) {
				t.Errorf("the model is told %q of %d files", told[strings.Index(told, "</summary>"):], count)
			}
		})
	}
}

func TestAScratchThatCannotBeReadListsNothing(t *testing.T) {
	client, _ := route(t, scripted(textReply(t, "Done.")), summedInTurn(t))
	s, _, in := watching(t)
	in = past(t, s, in)
	scratch, err := in.Session.Scratch()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = scratch.Close() }()
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Compaction: small}
	answered(t, handling(a.Run(t.Context(), in), func(e agent.Event) {
		if _, ok := e.(agent.AnswerStart); ok {
			if err := os.RemoveAll(scratch.Name()); err != nil {
				t.Fatal(err)
			}
		}
	}))
	if c := checkpoints(in.Session); len(c) != 1 || len(c[0].Files) != 0 || c[0].More != 0 {
		t.Errorf("the checkpoints are %+v, want one that lists no file", c)
	}
}

func TestABranchFromBeforeACheckpointAndAForkOfIt(t *testing.T) {
	client, sent := route(t, scripted(reporting(t, 100, 1, textReply(t, "Done."))), summedInTurn(t))
	s, _, in := watching(t)
	in = past(t, s, in)
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Compaction: small}
	answered(t, a.Run(t.Context(), in))
	at := slices.IndexFunc(in.Session.Branch(), func(e session.Entry) bool { _, ok := e.Data.(session.Checkpoint); return ok })
	branch := in.Session.Branch()
	a.Compaction = compact.Settings{}
	forked, err := in.Session.Fork(t.Context(), s, branch[at].ID)
	if err != nil {
		t.Fatal(err)
	}
	answered(t, a.Run(t.Context(), agent.Answer{Session: forked}))
	if err := in.Session.Move(t.Context(), branch[at-1].ID); err != nil {
		t.Fatal(err)
	}
	answered(t, a.Run(t.Context(), agent.Answer{Session: in.Session}))
	models, _ := sent.requests()
	if got := sentLine(models[1]); !slices.Equal(got, []string{"user summary S1", "user the new ques"}) {
		t.Errorf("the fork's request holds %q, want the summary", got)
	}
	if got := sentLine(models[2]); !slices.Equal(got, []string{"user the old ques", "assistant the old answ", "user the new ques"}) {
		t.Errorf("the request from before the checkpoint holds %q, want the whole history", got)
	}
}

func TestMediaKeepTheirNumbersOnBothSidesOfACheckpoint(t *testing.T) {
	for _, takes := range []bool{false, true} {
		client, sent := route(t, scripted(textReply(t, "Done.")), summedInTurn(t))
		in := holding(t, looking(protocol.InputText{Text: "first " + words}, picture("image/png", "a"), clip("a")), looking(picture("image/png", "b")))
		in.Input = []protocol.Item{looking(protocol.InputText{Text: "last"}, picture("image/png", "c"), clip("c"))}
		settings := compact.Settings{Window: 3_500, Reserve: 1_000, Keep: 1_200}
		r := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Compaction: settings, Images: takes, Audio: takes}.Run(t.Context(), in))
		models, summaries := sent.requests()
		if text := history(t, summaries[0]); !strings.Contains(text, "[image 1]\n[clip 1]") || !strings.Contains(text, "[image 2]") || strings.Contains(text, "[image 3]") || len(summaries[0].Messages[1].Images) != 0 {
			t.Errorf("the summary is asked of %q, want images 1 and 2 and clip 1 by their numbers alone", text)
		}
		msgs := models[0].Messages
		if len(msgs) != 2 {
			t.Fatalf("the request's roles are %q, want the summary and the last message", roles(msgs))
		}
		if takes {
			if images := sentImages(msgs); len(images) != 1 || string(images[0].Data) != "c" {
				t.Errorf("sent the images %+v, want the last alone", images)
			}
			continue
		}
		if want := "last" + imageNote(3) + clipNote(2); msgs[1].Text != want {
			t.Errorf("sent %q, want %q", msgs[1].Text, want)
		}
		if w := withheldEvents(r); len(w) != 1 || len(w[0].Entries) != 1 {
			t.Errorf("withheld %+v, want what the last message holds alone", w)
		}
	}
}

func TestUnreadOutputsAreClearedOnlyOnceASummaryWasNotEnough(t *testing.T) {
	large := strings.Repeat("long", 700)
	big := reader(tool.Facts{})
	big.Run = returning(large, new([]string))
	three := toolReply(t, call{"c1", "read", `{}`}, call{"c2", "read", `{}`}, call{"c3", "read", `{}`})
	two := toolReply(t, call{"c1", "read", `{}`}, call{"c2", "read", `{}`})
	const line = "tool longlonglong"
	noted := "tool " + clearedNote[:12]
	for name, c := range map[string]struct {
		window    int
		made      aitest.RawReply
		summary   aitest.Reply
		layers    []agent.Layer
		sends     []string
		summaries int
	}{
		"a summary is enough": {3_000, two, summed(t, 1), []agent.Layer{agent.LayerCheckpoint}, []string{"user summary S1", "assistant", line, line}, 1},
		"what is kept is past the limit": {3_000, three, summed(t, 1), []agent.Layer{agent.LayerClearing},
			[]string{"user the old ques", "assistant the old answ", "user the new ques", "assistant", noted, noted, line}, 0},
		"a summary isn't enough": {2_450, two, summed(t, 1), []agent.Layer{agent.LayerCheckpoint, agent.LayerClearing}, []string{"user summary S1", "assistant", noted, line}, 2},
		"the summary failed":     {3_000, two, textReply(t, ""), nil, []string{"user the old ques", "assistant the old answ", "user the new ques", "assistant", line, line}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			client, sent := route(t, scripted(reporting(t, 700, 1, c.made), textReply(t, "Done.")), scripted(c.summary))
			s, _, in := watching(t)
			in = past(t, s, in)
			add(t, in.Session, session.Response{Call: 1, Model: served, Usage: tokens(400, 10)})
			in.Session = open(t, s, in.Session.ID())
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Compaction: compact.Settings{Window: c.window, Reserve: 1_000, Keep: 10}, Trusted: sources(big)}
			r := answered(t, a.Run(t.Context(), in))
			var layers []agent.Layer
			for _, e := range compactions(r) {
				layers = append(layers, e.Layer)
			}
			models, summaries := sent.requests()
			if !slices.Equal(layers, c.layers) || len(summaries) != c.summaries {
				t.Errorf("the compactions are %+v after %d summary requests, want %q after %d", compactions(r), len(summaries), c.layers, c.summaries)
			}
			if got := sentLine(models[1]); !slices.Equal(got, c.sends) {
				t.Errorf("the next request holds %q, want %q", got, c.sends)
			}
		})
	}
}

func TestACheckpointInTheMiddleOfAnAnswerKeepsItsTurnsWhole(t *testing.T) {
	stop := toolReply(t, call{"c3", "ask", `{}`}, call{"c4", "read", `{}`})
	think := func(r aitest.RawReply, thought string) aitest.RawReply {
		r.Frames = slices.Insert(slices.Clone(r.Frames), 1, chunk(t, map[string]any{"reasoning_content": thought}, nil, nil))
		return r
	}
	first := toolReply(t, call{"c1", "read", `{}`}, call{"c2", "read", `{}`})
	client, sent := route(t, scripted(think(reporting(t, 200, 1, first), "first thought"), think(reporting(t, 1_100, 1, stop), "second thought"), textReply(t, "Done.")), summedInTurn(t))
	s, _, in := watching(t)
	in.Input = []protocol.Item{user("the long question " + strings.Repeat(words, 5))}
	big := reader(tool.Facts{KeepOutput: true})
	big.Run = returning(strings.Repeat("long", 700), new([]string))
	suspend := true
	waits := waiting(new([]string), &suspend)
	waits.Name = "ask"
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 3, Compaction: compact.Settings{Window: 2_700, Reserve: 1_000, Keep: 100}, Trusted: sources(big, waits)}
	if r := answered(t, a.Run(t.Context(), in)); len(r.result.Suspended) != 1 || len(checkpoints(in.Session)) != 0 {
		t.Fatalf("the answer ended with %+v and %d checkpoints, want it stopped with none", r.result, len(checkpoints(in.Session)))
	}
	suspend = false
	in = agent.Answer{Session: open(t, s, in.Session.ID())}
	answered(t, a.Resume(t.Context(), in, approving(t, in.Session, "c3")))
	models, summaries := sent.requests()
	if len(checkpoints(in.Session)) != 1 {
		t.Fatalf("%d checkpoints, want one", len(checkpoints(in.Session)))
	}
	text := ""
	for _, req := range summaries {
		text += history(t, req)
	}
	if !strings.Contains(text, "the long question") || strings.Contains(text, "thought") || strings.Contains(text, "c3") || strings.Count(text, "[output of call ") != 2 {
		t.Errorf("the summary is asked of %.300q, want the question and the first turn", text)
	}
	if got := roles(models[2].Messages); !slices.Equal(got, []string{"user", "assistant", "tool", "tool"}) || !strings.Contains(string(models[2].Body), "second thought") || strings.Contains(string(models[2].Body), "first thought") {
		t.Errorf("the next request is %s, want the second turn whole after the summary", models[2].Body)
	}
	checkAnswersPaired(t, models)
}

func TestARequestTheEndpointRefusesAsTooLongFailsWithItsError(t *testing.T) {
	const said = "This model's maximum context length is 3000 tokens."
	client, sent := route(t, scripted(aitest.ErrorReply{Status: http.StatusBadRequest, Message: said}), summedInTurn(t))
	s, _, in := watching(t)
	in = past(t, s, in)
	r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, MaxRepeats: 3, Compaction: compact.Settings{Window: 3_000, Reserve: 1_000, Keep: 10_000}}.Run(t.Context(), in))
	models, summaries := sent.requests()
	if e, ok := errors.AsType[*ai.APIError](r.err); !ok || e.Status != http.StatusBadRequest || !strings.Contains(e.Message, said) {
		t.Errorf("error %v, want the endpoint's", r.err)
	}
	if len(models) != 1 || len(summaries) != 0 || len(failures(r)) != 0 {
		t.Errorf("%d model calls and %d summary requests, want 1 and none with all of it kept", len(models), len(summaries))
	}
}

func TestASummaryIsNotForcedToCallTheFinalTool(t *testing.T) {
	client, sent := route(t, scripted(toolReply(t, call{"c1", "submit", `{}`})), summedInTurn(t))
	s, _, in := watching(t)
	in = past(t, s, in)
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, FinalTool: "submit", Compaction: small, Trusted: sources(submit(new([]string)))}
	r := answered(t, a.Run(t.Context(), in))
	models, summaries := sent.requests()
	checkRequired(t, models, 1)
	if len(summaries) != 1 || strings.Contains(string(summaries[0].Body), "tool_choice") || r.result.Final == nil || len(checkpoints(in.Session)) != 1 {
		t.Errorf("%d summary requests, the result %+v, want one that requires no call and the final tool's", len(summaries), r.result)
	}
	if got := reflect.TypeOf(in.Session.Branch()[len(in.Session.Branch())-1].Data); got != reflect.TypeFor[session.End]() {
		t.Errorf("the session ends with %v, want an End", got)
	}
}
