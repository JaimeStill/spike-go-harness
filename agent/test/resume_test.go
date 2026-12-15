package agent_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
)

func waiting(ids *[]string, suspend *bool) tool.Tool {
	return tool.Tool{
		Name:  "wait",
		Facts: tool.Facts{ReadOnly: true},
		Run: func(_ context.Context, c tool.Call) (tool.Result, error) {
			*ids = append(*ids, c.ID)
			if *suspend {
				return tool.Result{}, fmt.Errorf("the child asks: %w", tool.ErrSuspend)
			}
			return tool.Text("waited"), nil
		},
	}
}

func unanswered(t *testing.T, calls ...protocol.FunctionCall) agent.Answer {
	t.Helper()
	in := hi(t)
	for _, fc := range calls {
		add(t, in.Session, session.Item{Item: fc})
	}
	add(t, in.Session, suspending(calls...))
	return in
}

func TestResumeApprovesAndDenies(t *testing.T) {
	client, reqs := serve(t,
		toolReply(t,
			call{"c1", "lookup", `{"q":"one"}`},
			call{"c2", "lookup", `{"q":"two"}`},
			call{"c3", "lookup", `{"q":"three"}`},
		),
		textReply(t, "Done."),
	)
	var looked []string
	a := agent.Agent{
		Client: client, Model: "agent", MaxCalls: 4,
		Trusted: sources(lookup(&looked)),
		Policy:  policy.Rules{{Tool: "lookup", Effect: policy.Ask}},
	}
	in := hi(t)
	stopped := answered(t, a.Run(t.Context(), in))
	if len(stopped.result.Pending) != 3 || len(looked) != 0 {
		t.Fatalf("pending %d, lookups %d, want three pending and none run", len(stopped.result.Pending), len(looked))
	}
	r := answered(t, a.Resume(t.Context(), in, []agent.Decision{
		{Entry: entryOf(t, in.Session, "c3"), Approve: false},
		{Entry: entryOf(t, in.Session, "c1"), Approve: true},
		{Entry: entryOf(t, in.Session, "c2"), Approve: false, Note: "not that one"},
	}))
	if r.result.Response.OutputText() != "Done." || len(r.result.Pending) != 0 {
		t.Errorf("result = %+v, want the resumed answer", r.result)
	}
	if len(looked) != 1 || looked[0] != `{"q":"one"}` {
		t.Errorf("lookup ran with %q, want the approved call alone", looked)
	}
	want := []string{
		"start resume", "appended 2", "appended 1", "result c1", "appended 1", "result c2", "appended 1", "result c3", "turn 0",
		"model 1", "appended 3", "turn 1", "answer",
	}
	if got := kinds(r); !slices.Equal(got, want) {
		t.Fatalf("events = %q, want %q", got, want)
	}
	decided := r.turns[0]
	if len(decided.Output) != 0 || !reflect.DeepEqual(decided.ToolOutputs, r.results) {
		t.Errorf("decided turn = %+v, want the three yielded outputs alone", decided)
	}
	outs := outputs(decided)
	if outs["c1"] != "found" {
		t.Errorf("c1's output = %q, want found", outs["c1"])
	}
	if want := `{"error":"the person denied the call","note":"not that one"}`; outs["c2"] != want {
		t.Errorf("c2's output = %s, want %s", outs["c2"], want)
	}
	if want := `{"error":"the person denied the call"}`; outs["c3"] != want {
		t.Errorf("c3's output = %s, want %s", outs["c3"], want)
	}
	if len(reqs()) != 2 {
		t.Fatalf("model calls = %d, want 2", len(reqs()))
	}
	var sent []string
	for _, m := range wireMessages(t, reqs()[1]) {
		if m.Role == "tool" {
			sent = append(sent, m.ToolCallID)
		}
	}
	if strings.Join(sent, ",") != "c1,c2,c3" {
		t.Errorf("resumed request answers %v, want c1, c2, c3", sent)
	}
}

func TestResumeSendsErrorsAndNotesThatAreNotValidUTF8(t *testing.T) {
	client, reqs := serve(t, textReply(t, "Done."))
	read := tool.Tool{Name: "read", Run: func(context.Context, tool.Call) (tool.Result, error) {
		return tool.Result{}, errors.New("no file caf\xe9")
	}}
	in := unanswered(t, protocol.FunctionCall{CallID: "c1", Name: "read"}, protocol.FunctionCall{CallID: "c2", Name: "read"})
	answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(read)}.Resume(t.Context(), in, []agent.Decision{
		{Entry: entryOf(t, in.Session, "c1"), Approve: true}, {Entry: entryOf(t, in.Session, "c2"), Note: "not caf\xe9"},
	}))
	var sent []string
	for _, m := range wireMessages(t, reqs()[0]) {
		if m.Role == "tool" {
			sent = append(sent, sentText(t, m))
		}
	}
	want := []string{`{"error":"no file caf�"}`, `{"error":"the person denied the call","note":"not caf�"}`}
	if !slices.Equal(sent, want) {
		t.Errorf("sent outputs = %q, want %q", sent, want)
	}
}

func TestResumeRechecksPolicy(t *testing.T) {
	client, _ := serve(t, toolReply(t, call{"c1", "lookup", `{"q":"x"}`}), textReply(t, "Denied, then."))
	var looked []string
	a := agent.Agent{
		Client: client, Model: "agent", MaxCalls: 4,
		Trusted: sources(lookup(&looked)),
		Policy:  policy.Rules{{Tool: "lookup", Effect: policy.Ask}},
	}
	in := hi(t)
	answered(t, a.Run(t.Context(), in))
	a.Policy = policy.Rules{
		{Tool: "lookup", Effect: policy.Ask},
		{Tool: "lookup", Argument: "q", Values: []string{"x"}, Effect: policy.Deny},
	}
	r := answered(t, a.Resume(t.Context(), in, approving(t, in.Session, "c1")))
	if len(looked) != 0 {
		t.Errorf("lookup ran with %q, want the deny added since the stop to win", looked)
	}
	if msg := errorText(t, r.turns[0].ToolOutputs[0].Output); !strings.Contains(msg, "denies") {
		t.Errorf("output = %q, want the policy's denial", msg)
	}
}

func TestResumeStopsAgainAtNextAsk(t *testing.T) {
	client, reqs := serve(t,
		toolReply(t, call{"c1", "lookup", `{"q":"a"}`}),
		toolReply(t, call{"c2", "lookup", `{"q":"b"}`}),
		textReply(t, "never"),
	)
	var looked []string
	a := agent.Agent{
		Client: client, Model: "agent", MaxCalls: 4,
		Trusted: sources(lookup(&looked)),
		Policy:  policy.Rules{{Tool: "lookup", Effect: policy.Ask}},
	}
	in := hi(t)
	answered(t, a.Run(t.Context(), in))
	again := answered(t, a.Resume(t.Context(), in, approving(t, in.Session, "c1")))
	if len(again.result.Pending) != 1 || again.result.Pending[0].Call.CallID != "c2" {
		t.Fatalf("pending = %+v, want c2", again.result.Pending)
	}
	if len(reqs()) != 2 || len(looked) != 1 {
		t.Errorf("model calls %d, lookups %d, want 2 and 1", len(reqs()), len(looked))
	}
	r := collect(t, a.Run(t.Context(), in))
	if !errors.Is(r.err, agent.ErrPending) {
		t.Errorf("Run over a stopped session = %v, want ErrPending", r.err)
	}
	if len(reqs()) != 2 {
		t.Errorf("model calls = %d, want none while c2 is pending", len(reqs()))
	}
}

func TestResumeRefusesBadDecisions(t *testing.T) {
	client, reqs := serve(t, textReply(t, "never"))
	reads := 0
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 4, Trusted: []tool.Source{
		source(func(context.Context) ([]tool.Tool, error) {
			reads++
			return nil, nil
		}),
	}}
	c1 := protocol.FunctionCall{CallID: "c1", Name: "lookup", Arguments: `{"q":"a"}`}
	c2 := protocol.FunctionCall{CallID: "c2", Name: "lookup", Arguments: `{"q":"b"}`}
	half, shared := unanswered(t, c1, c2), unanswered(t, c1, c1)
	add(t, half.Session, data(protocol.FunctionCallOutput{CallID: "c2", Output: "found"})...)
	waits, done := entryOf(t, half.Session, "c1"), entryOf(t, half.Session, "c2")
	twins := shared.Session.Waiting().Suspended
	first, second := twins[0].Entry, twins[1].Entry
	cases := map[string]struct {
		in        agent.Answer
		decisions []agent.Decision
		want      error
		says      string
	}{
		"undecided":            {half, nil, agent.ErrDecisions, `undecided: entry "` + waits + `" (call "c1" of tool lookup)`},
		"twice":                {half, []agent.Decision{{Entry: waits, Approve: true}, {Entry: waits}}, agent.ErrDecisions, `entry "` + waits + `" (call "c1" of tool lookup) is decided twice`},
		"answered":             {half, []agent.Decision{{Entry: waits, Approve: true}, {Entry: done, Approve: true}}, agent.ErrDecisions, `entry "` + done + `" is not a pending call's`},
		"a call id":            {half, []agent.Decision{{Entry: "c1", Approve: true}}, agent.ErrDecisions, `entry "c1" is not a pending call's; those pending are entry "` + waits + `"`},
		"one for a shared id":  {shared, []agent.Decision{{Entry: second, Approve: true}}, agent.ErrDecisions, `undecided: entry "` + first + `"`},
		"twice in a shared id": {shared, []agent.Decision{{Entry: second, Approve: true}, {Entry: second}}, agent.ErrDecisions, `entry "` + second + `" (call "c1" of tool lookup) is decided twice`},
		"nothing pending":      {hi(t), nil, agent.ErrNothingPending, ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := collect(t, a.Resume(t.Context(), c.in, c.decisions))
			if !errors.Is(r.err, c.want) || !strings.Contains(r.err.Error(), c.says) || len(r.events) != 0 {
				t.Errorf("error %v after %d events, want %v alone, saying %s", r.err, len(r.events), c.want, c.says)
			}
			if reads != 0 || len(reqs()) != 0 {
				t.Errorf("source reads %d, model calls %d, want none", reads, len(reqs()))
			}
		})
	}
}

func TestResumeDecidesCallsThatShareAnIDByTheirEntries(t *testing.T) {
	const deniedOutput = `{"error":"the person denied the call"}`
	args := []string{`{"q":"a"}`, `{"q":"b"}`}
	for _, suspends := range []bool{false, true} {
		for approved := range args {
			t.Run(fmt.Sprintf("suspended %v, call %d approved", suspends, approved+1), func(t *testing.T) {
				client, _ := serve(t, toolReply(t, call{"c1", "look", args[0]}, call{"c1", "look", args[1]}), textReply(t, "Done."))
				var ran []string
				suspend := suspends
				look := tool.Tool{Name: "look", Run: func(_ context.Context, c tool.Call) (tool.Result, error) {
					if suspend {
						return tool.Result{}, tool.ErrSuspend
					}
					ran = append(ran, string(c.Arguments))
					return tool.Text("looked"), nil
				}}
				effect := policy.Ask
				if suspends {
					effect = policy.Allow
				}
				a := agent.Agent{
					Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(look),
					Policy: policy.Rules{{Tool: "look", Effect: effect}},
				}
				in := hi(t)
				stopped := answered(t, a.Run(t.Context(), in)).result
				var entries []string
				for _, p := range stopped.Pending {
					entries = append(entries, p.Entry)
				}
				for _, c := range stopped.Suspended {
					entries = append(entries, c.Entry)
				}
				if len(entries) != 2 {
					t.Fatalf("result = %+v, want both calls waiting", stopped)
				}
				suspend = false
				r := answered(t, a.Resume(t.Context(), in, []agent.Decision{
					{Entry: entries[1], Approve: approved == 1},
					{Entry: entries[0], Approve: approved == 0},
				}))
				if !slices.Equal(ran, args[approved:approved+1]) {
					t.Errorf("look ran with %q, want %s alone", ran, args[approved])
				}
				want := map[string]string{entries[approved]: "looked", entries[1-approved]: deniedOutput}
				if got := outputsByEntry(r); !maps.Equal(got, want) {
					t.Errorf("outputs by entry = %v, want %v", got, want)
				}
			})
		}
	}
}

func TestRunSuspendedCallStopsTheAnswerAndResumeRunsItAgain(t *testing.T) {
	client, reqs := serve(t,
		toolReply(t, call{"c1", "wait", `{}`}, call{"c2", "lookup", `{"q":"open"}`}),
		textReply(t, "Done."),
	)
	var ids, looked []string
	suspend := true
	a := agent.Agent{
		Client: client, Model: "agent", MaxCalls: 4,
		Trusted: sources(waiting(&ids, &suspend), lookup(&looked)),
	}
	in := hi(t)
	stopped := answered(t, a.Run(t.Context(), in))
	if res := stopped.result; len(res.Suspended) != 1 || res.Suspended[0].Call.CallID != "c1" || len(res.Pending) != 0 || res.Response == nil {
		t.Fatalf("result = %+v, want c1 suspended and the stopped call's response", res)
	}
	if len(stopped.turns) != 1 || len(stopped.turns[0].Suspended) != 1 || len(stopped.turns[0].ToolOutputs) != 1 ||
		stopped.turns[0].ToolOutputs[0].CallID != "c2" {
		t.Fatalf("turns = %+v, want one turn holding c2's output and c1 suspended", stopped.turns)
	}
	if len(stopped.results) != 1 || len(looked) != 1 {
		t.Errorf("results %d, lookups %d, want only c2's: a suspended call yields none", len(stopped.results), len(looked))
	}

	approve := approving(t, in.Session, "c1")
	again := answered(t, a.Resume(t.Context(), in, approve))
	if len(again.result.Suspended) != 1 || again.result.Response != nil || len(reqs()) != 1 {
		t.Fatalf("result = %+v after %d model calls, want c1 suspended again before any model call", again.result, len(reqs()))
	}
	if len(again.turns) != 1 || again.turns[0].Call != 0 || len(again.turns[0].ToolOutputs) != 0 || len(again.turns[0].Suspended) != 1 {
		t.Fatalf("resume's turns = %+v, want call 0 with no outputs and c1 suspended", again.turns)
	}

	suspend = false
	done := answered(t, a.Resume(t.Context(), in, approve))
	if done.result.Response.OutputText() != "Done." || len(done.result.Suspended) != 0 {
		t.Errorf("result = %+v, want the answer once the tool gives its output", done.result)
	}
	if outs := outputs(done.turns[0]); done.turns[0].Call != 0 || outs["c1"] != "waited" {
		t.Errorf("resume's turn = %+v, want call 0 with c1's output", done.turns[0])
	}
	if !slices.Equal(ids, []string{"c1", "c1", "c1"}) {
		t.Errorf("wait ran for calls %v, want c1 once per run and resume", ids)
	}
}

func TestResumeDecidesTheOtherCallsWhenOneSuspendsAgain(t *testing.T) {
	client, reqs := serve(t, textReply(t, "never"))
	var ids, looked []string
	suspend := true
	in := unanswered(t,
		protocol.FunctionCall{CallID: "c1", Name: "wait", Arguments: `{}`},
		protocol.FunctionCall{CallID: "c2", Name: "lookup", Arguments: `{}`},
		protocol.FunctionCall{CallID: "c3", Name: "lookup", Arguments: `{}`},
	)
	r := answered(t, agent.Agent{
		Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(waiting(&ids, &suspend), lookup(&looked)),
	}.Resume(t.Context(), in, append(approving(t, in.Session, "c1", "c2"), agent.Decision{Entry: entryOf(t, in.Session, "c3")})))
	if len(looked) != 1 || len(r.results) != 2 || len(r.result.Suspended) != 1 || len(reqs()) != 0 {
		t.Errorf("lookups %d, results %d, suspended %+v, model calls %d, want 1, 2, c1, and 0",
			len(looked), len(r.results), r.result.Suspended, len(reqs()))
	}
	if left := in.Session.Unanswered(); len(left) != 1 || left[0].Call.CallID != "c1" || left[0].State != session.Waiting {
		t.Errorf("the session still holds %+v, want c1 waiting alone", left)
	}
}

func TestAlwaysRuleLetsLaterCallsRunUnasked(t *testing.T) {
	client, reqs := serve(t,
		toolReply(t, call{"c1", "fetch", `{"target":"a"}`}),
		toolReply(t, call{"c2", "fetch", `{"target":"a"}`}),
		toolReply(t, call{"c3", "fetch", `{"target":"b"}`}),
	)
	var fetched []string
	keyed := fetch(&fetched, tool.Facts{})
	keyed.Key = "target"
	var rules policy.Rules
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 4, Trusted: sources(keyed), Policy: rules}
	in := hi(t)
	stopped := answered(t, a.Run(t.Context(), in))
	if len(stopped.result.Pending) != 1 || stopped.result.Pending[0].Always == nil || len(fetched) != 0 {
		t.Fatalf("pending %+v, %d fetches, want c1 asked with its always rule", stopped.result.Pending, len(fetched))
	}
	a.Policy = append(rules, *stopped.result.Pending[0].Always)
	r := answered(t, a.Resume(t.Context(), in, approving(t, in.Session, "c1")))
	if want := []string{`{"target":"a"}`, `{"target":"a"}`}; !slices.Equal(fetched, want) || len(reqs()) != 3 {
		t.Errorf("fetch ran with %q over %d model calls, want %q over 3", fetched, len(reqs()), want)
	}
	if len(r.result.Pending) != 1 || r.result.Pending[0].Call.CallID != "c3" {
		t.Errorf("pending = %+v, want c3, whose target no rule allows", r.result.Pending)
	}
}

func TestPendingAlwaysFollowsThePermissionKey(t *testing.T) {
	cases := map[string]struct {
		key, args string
		want      *policy.Rule
	}{
		"key given":   {"target", `{"target":"a"}`, &policy.Rule{Tool: "fetch", Argument: "target", Values: []string{"a"}, Effect: policy.Allow}},
		"key omitted": {"target", `{"depth":1}`, nil},
		"no key":      {"", `{"target":"a"}`, &policy.Rule{Tool: "fetch", Effect: policy.Allow}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, _ := serve(t, toolReply(t, call{"c1", "fetch", c.args}))
			asked := fetch(new([]string), tool.Facts{})
			asked.Key = c.key
			r := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(asked)}.Run(t.Context(), hi(t)))
			if len(r.result.Pending) != 1 || !reflect.DeepEqual(r.result.Pending[0].Always, c.want) {
				t.Errorf("pending = %+v, want one call with always %+v", r.result.Pending, c.want)
			}
		})
	}
}

func TestResumeCancelledReturnsOnceTheToolHas(t *testing.T) {
	for name, failure := range map[string]error{"result": nil, "suspended": tool.ErrSuspend} {
		t.Run(name, func(t *testing.T) {
			url, reqs := endpoint(t, textReply(t, "never"))
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				started := make(chan struct{})
				finished := false
				slow := tool.Tool{Name: "slow", Run: func(ctx context.Context, _ tool.Call) (tool.Result, error) {
					close(started)
					<-ctx.Done()
					synctest.Wait()
					finished = true
					return tool.Text("late"), failure
				}}
				go func() {
					<-started
					cancel()
				}()
				var looked, checked []string
				in := unanswered(t,
					protocol.FunctionCall{CallID: "c1", Name: "slow", Arguments: `{}`},
					protocol.FunctionCall{CallID: "c2", Name: "lookup", Arguments: `{}`},
				)
				r := collect(t, agent.Agent{
					Client: dial(t, url, nil), Model: "agent", MaxCalls: 1, Trusted: sources(slow, lookup(&looked)),
					Policy: policy.Func(func(_ context.Context, c policy.Call) (policy.Effect, error) {
						checked = append(checked, c.Tool)
						return policy.Allow, nil
					}),
				}.Resume(ctx, in, approving(t, in.Session, "c1", "c2")))
				if !finished {
					t.Error("the loop ended before the tool returned")
				}
				if !errors.Is(r.err, context.Canceled) || !slices.Equal(kinds(r), []string{"start resume", "appended 2", "answer cancelled"}) {
					t.Errorf("error %v after %q, want context.Canceled after the answer's start, the settling's start, and the answer's end alone", r.err, kinds(r))
				}
				if !slices.Equal(checked, []string{"slow"}) || len(looked) != 0 || len(reqs()) != 0 {
					t.Errorf("policy saw %q, lookups %d, model calls %d, want nothing after the cancel", checked, len(looked), len(reqs()))
				}
			})
		})
	}
}

func TestResumeCancelledInThePolicyRunsNoTool(t *testing.T) {
	client, _ := serve(t, textReply(t, "never"))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var looked []string
	in := unanswered(t, protocol.FunctionCall{CallID: "c1", Name: "lookup", Arguments: `{}`})
	r := collect(t, agent.Agent{
		Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(lookup(&looked)),
		Policy: policy.Func(func(context.Context, policy.Call) (policy.Effect, error) {
			cancel()
			return policy.Allow, nil
		}),
	}.Resume(ctx, in, approving(t, in.Session, "c1")))
	if !errors.Is(r.err, context.Canceled) || len(looked) != 0 {
		t.Errorf("error %v, %d lookups, want context.Canceled and none", r.err, len(looked))
	}
}

func TestResumeBreakStopsTheCallsLeft(t *testing.T) {
	client, reqs := serve(t, textReply(t, "never"))
	var ran []string
	var answer context.Context
	step := tool.Tool{Name: "step", Run: func(ctx context.Context, c tool.Call) (tool.Result, error) {
		answer = ctx
		ran = append(ran, c.ID)
		return tool.Text("stepped"), nil
	}}
	in := unanswered(t,
		protocol.FunctionCall{CallID: "c1", Name: "step", Arguments: `{}`},
		protocol.FunctionCall{CallID: "c2", Name: "step", Arguments: `{}`},
	)
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(step)}
	for e, err := range a.Resume(t.Context(), in, approving(t, in.Session, "c1", "c2")) {
		if err != nil {
			t.Fatal(err)
		}
		if kind(e) == "result c1" {
			break
		}
	}
	if !slices.Equal(ran, []string{"c1"}) || len(reqs()) != 0 {
		t.Fatalf("step ran for %q, %d model calls, want c1 alone and none", ran, len(reqs()))
	}
	if !errors.Is(answer.Err(), context.Canceled) {
		t.Errorf("the answer's ctx = %v, want it cancelled", answer.Err())
	}
}

func TestResumeIsSingleUseAndKeepsItsOwnCopies(t *testing.T) {
	client, reqs := serve(t, textReply(t, "once"), textReply(t, "never"))
	var looked []string
	in := unanswered(t,
		protocol.FunctionCall{CallID: "c1", Name: "lookup", Arguments: `{"q":"a"}`},
		protocol.FunctionCall{CallID: "c2", Name: "lookup", Arguments: `{"q":"b"}`},
	)
	in.Input = []protocol.Item{user("go on")}
	decisions := append(approving(t, in.Session, "c1"), agent.Decision{Entry: entryOf(t, in.Session, "c2"), Note: "no"})
	seq := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(lookup(&looked))}.Resume(t.Context(), in, decisions)
	scribbleItems(in.Input)
	clear(decisions)
	r := answered(t, seq)
	if got := r.result.Response.OutputText(); got != "once" || lastText(reqs()[0]) != "go on" {
		t.Errorf("answer = %q to %q, want once to the input Resume was given", got, lastText(reqs()[0]))
	}
	if outs := outputs(r.turns[0]); outs["c1"] != "found" || outs["c2"] != `{"error":"the person denied the call","note":"no"}` {
		t.Errorf("outputs = %v, want the decisions Resume was given", outs)
	}
	checkSpent(t, seq, in.Session)
	if len(looked) != 1 || len(reqs()) != 1 {
		t.Errorf("lookups %d, requests %d, want one of each", len(looked), len(reqs()))
	}
}
