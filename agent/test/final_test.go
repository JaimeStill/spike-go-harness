package agent_test

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/format"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-ai/format/responses"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/task"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const refusedRequired = `{"error":{"code":"UnsupportedToolUse","message":"Request included unsupported tool use. tool_choice 'required' is not supported for the model.","details":"Request included unsupported tool use. tool_choice 'required' is not supported for the model."}}`

func submit(got *[]string) tool.Tool {
	return tool.Tool{Name: "submit", Facts: tool.Facts{ReadOnly: true}, Run: returning("submitted", got)}
}

func submitCall(id string) protocol.FunctionCall {
	return protocol.FunctionCall{CallID: id, Name: "submit", Arguments: `{}`}
}

func checkFinal(t *testing.T, r agent.Result, id, output string) {
	t.Helper()
	switch {
	case r.Final == nil:
		t.Errorf("result = %+v, want call %s as its Final", r, id)
	case r.Final.Call.CallID != id || r.Final.Call.Name != "submit" || r.Final.Output.CallID != id || text(r.Final.Output) != output:
		t.Errorf("final = %+v, want submit call %s with output %q", *r.Final, id, output)
	}
	if len(r.Pending) != 0 || len(r.Suspended) != 0 {
		t.Errorf("pending %+v, suspended %+v, want none", r.Pending, r.Suspended)
	}
}

func checkRequired(t *testing.T, reqs []aitest.ChatRequest, calls int) {
	t.Helper()
	if len(reqs) != calls {
		t.Fatalf("model calls = %d, want %d", len(reqs), calls)
	}
	for i, req := range reqs {
		if got := string(members(t, req.Body)["tool_choice"]); got != `"required"` {
			t.Errorf("request %d's tool_choice = %s, want \"required\"", i+1, got)
		}
	}
}

func TestAFinalToolForcesEveryModelCallAndEndsTheAnswer(t *testing.T) {
	submitting := func(s string) string { return strings.ReplaceAll(s, "lookup", "submit") }
	responsesSubmit := outputItem{added: submitting(responsesCall.added), deltas: responsesCall.deltas, done: submitting(responsesCall.done)}
	messagesSubmit := []string{submitting(messagesCall[0]), messagesCall[1]}
	formats := map[string]struct {
		over               connect
		look, submit, text aitest.Reply
		required           string
	}{
		"completions": {overCompletions, chatFrames("tool_calls", chatCall), chatFrames("tool_calls", submitting(chatCall)),
			chatFrames("stop", chatText), `"required"`},
		"responses": {overResponses(responses.Options{}), responsesFrames("completed", "null", responsesCall),
			responsesFrames("completed", "null", responsesSubmit), responsesFrames("completed", "null", responsesText), `"required"`},
		"messages": {overMessages, messagesFrames("tool_use", messagesCall), messagesFrames("tool_use", messagesSubmit),
			messagesFrames("end_turn", messagesText), `{"type":"any"}`},
	}
	for name, c := range formats {
		run := func(t *testing.T, final, choice string, replies ...aitest.Reply) record {
			t.Helper()
			client, reqs := serveOver(t, c.over, replies...)
			r := answered(t, agent.Agent{
				Client: client, Model: "agent", MaxCalls: len(replies), MaxOutputTokens: 64, FinalTool: final,
				Trusted: sources(lookup(new([]string)), submit(new([]string))),
			}.Run(t.Context(), hi(t)))
			if len(reqs()) != len(replies) {
				t.Fatalf("model calls = %d, want %d", len(reqs()), len(replies))
			}
			for i, req := range reqs() {
				if got := string(members(t, req.Body)["tool_choice"]); got != choice {
					t.Errorf("request %d's tool_choice = %s, want %q", i+1, got, choice)
				}
			}
			return r
		}
		t.Run(name+" with one, at the most model calls", func(t *testing.T) {
			r := run(t, "submit", c.required, c.look, c.submit)
			checkFinal(t, r.result, "c1", "submitted")
			if len(r.turns) != 2 || r.result.Response == nil || !reflect.DeepEqual(r.result.Response.Output, r.turns[1].Output) {
				t.Errorf("response = %+v after %d turns, want the second call's", r.result.Response, len(r.turns))
			}
		})
		t.Run(name+" without one", func(t *testing.T) {
			r := run(t, "", "", c.look, c.submit, c.text)
			if r.result.Final != nil || r.result.Response.OutputText() != "Done." {
				t.Errorf("result = %+v, want the text answer and no Final", r.result)
			}
		})
	}
}

func TestAFinalCallThatDoesNotSucceedGoesBackToTheModel(t *testing.T) {
	first := func(res tool.Result, err error) func(context.Context, tool.Call) (tool.Result, error) {
		return func(_ context.Context, c tool.Call) (tool.Result, error) {
			if c.ID == "c1" {
				return res, err
			}
			return tool.Text("submitted"), nil
		}
	}
	deny := policy.Rules{
		{Tool: "submit", Effect: policy.Allow},
		{Tool: "submit", Argument: "q", Values: []string{"bad"}, Effect: policy.Deny},
	}
	cases := map[string]struct {
		run    func(context.Context, tool.Call) (tool.Result, error)
		policy policy.Policy
		args   string
		want   string
	}{
		"its run fails":            {run: first(tool.Result{}, errors.New("no total")), args: `{}`, want: "no total"},
		"its result can't be sent": {run: first(tool.Text("caf\xe9"), nil), args: `{}`, want: "can't be sent"},
		"the policy denies it":     {run: first(tool.Text("never"), nil), policy: deny, args: `{"q":"bad"}`, want: "denies"},
		"malformed arguments":      {run: first(tool.Text("never"), nil), args: `[]`, want: "malformed"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t,
				toolReply(t, call{"c1", "submit", c.args}), toolReply(t, call{"c2", "submit", `{}`}), textReply(t, "never"))
			final := submit(nil)
			final.Run = c.run
			r := answered(t, agent.Agent{
				Client: client, Model: "agent", MaxCalls: 4, FinalTool: "submit", Trusted: sources(final), Policy: c.policy,
			}.Run(t.Context(), hi(t)))
			checkRequired(t, reqs(), 2)
			checkFinal(t, r.result, "c2", "submitted")
			if msg := errorText(t, lastText(reqs()[1])); !strings.Contains(msg, c.want) {
				t.Errorf("second request ends with the error %q, want it to hold %q", msg, c.want)
			}
		})
	}
}

func TestTheFirstFinalCallToSucceedEndsTheAnswerOnceTheOthersRun(t *testing.T) {
	client, reqs := serve(t, toolReply(t,
		call{"c1", "submit", `[]`}, call{"c2", "submit", `{}`}, call{"c3", "submit", `{}`}, call{"c4", "lookup", `{"q":"x"}`},
	), textReply(t, "never"))
	var submitted, looked []string
	r := answered(t, agent.Agent{
		Client: client, Model: "agent", MaxCalls: 4, FinalTool: "submit", Trusted: sources(submit(&submitted), lookup(&looked)),
	}.Run(t.Context(), hi(t)))
	checkRequired(t, reqs(), 1)
	checkFinal(t, r.result, "c2", "submitted")
	if len(submitted) != 2 || len(looked) != 1 || len(r.turns) != 1 || len(r.turns[0].ToolOutputs) != 4 {
		t.Errorf("submits %d, lookups %d, turns %+v, want 2, 1, and one turn with every output", len(submitted), len(looked), r.turns)
	}
}

func TestAFinalCallBesideAStoppedOneDoesNotEndTheAnswer(t *testing.T) {
	for other, wantPending := range map[string]int{"fetch": 1, "wait": 0} {
		t.Run(other, func(t *testing.T) {
			client, reqs := serve(t,
				toolReply(t, call{"c1", "submit", `{}`}, call{"c2", other, `{}`}),
				toolReply(t, call{"c3", "submit", `{}`}),
				textReply(t, "never"),
			)
			var submitted []string
			suspend := true
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 4, FinalTool: "submit", Trusted: sources(
				submit(&submitted), fetch(new([]string), tool.Facts{}), waiting(new([]string), &suspend),
			)}
			in := hi(t)
			stopped := answered(t, a.Run(t.Context(), in))
			if res := stopped.result; res.Final != nil || len(res.Pending) != wantPending || len(res.Suspended) != 1-wantPending {
				t.Fatalf("result = %+v, want %s's call stopping the answer and no Final", res, other)
			}
			if len(submitted) != 1 || len(reqs()) != 1 {
				t.Fatalf("submits %d, model calls %d, want 1 each", len(submitted), len(reqs()))
			}
			suspend = false
			r := answered(t, a.Resume(t.Context(), in, approving(t, in.Session, "c2")))
			checkRequired(t, reqs(), 2)
			checkFinal(t, r.result, "c3", "submitted")
		})
	}
}

func TestResumeEndsAtAnApprovedFinalCall(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c1", "submit", `{}`}), textReply(t, "never"))
	var submitted []string
	a := agent.Agent{
		Client: client, Model: "agent", MaxCalls: 4, FinalTool: "submit", Trusted: sources(submit(&submitted)),
		Policy: policy.Rules{{Tool: "submit", Effect: policy.Ask}},
	}
	in := hi(t)
	stopped := answered(t, a.Run(t.Context(), in))
	if len(stopped.result.Pending) != 1 || stopped.result.Final != nil || len(submitted) != 0 {
		t.Fatalf("result = %+v after %d submits, want c1 pending alone", stopped.result, len(submitted))
	}
	r := answered(t, a.Resume(t.Context(), in, approving(t, in.Session, "c1")))
	checkRequired(t, reqs(), 1)
	checkFinal(t, r.result, "c1", "submitted")
	if got, want := kinds(r), []string{"start resume", "appended 2", "result c1", "turn 0", "answer"}; !slices.Equal(got, want) || r.result.Response != nil {
		t.Errorf("events = %q, response %+v, want %q and no response", got, r.result.Response, want)
	}
}

func TestResumeGoesOnPastADeniedFinalCall(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c2", "submit", `{}`}))
	in := unanswered(t, submitCall("c1"))
	r := answered(t, agent.Agent{
		Client: client, Model: "agent", MaxCalls: 1, FinalTool: "submit", Trusted: sources(submit(new([]string))),
	}.Resume(t.Context(), in, []agent.Decision{{Entry: entryOf(t, in.Session, "c1")}}))
	checkRequired(t, reqs(), 1)
	checkFinal(t, r.result, "c2", "submitted")
}

func TestResumeStopsAtASuspendedCallBesideAnApprovedFinalOne(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c3", "submit", `{}`}))
	suspend := true
	a := agent.Agent{
		Client: client, Model: "agent", MaxCalls: 1, FinalTool: "submit",
		Trusted: sources(submit(new([]string)), waiting(new([]string), &suspend)),
	}
	in := unanswered(t, submitCall("c1"), protocol.FunctionCall{CallID: "c2", Name: "wait", Arguments: `{}`})
	stopped := answered(t, a.Resume(t.Context(), in, approving(t, in.Session, "c1", "c2")))
	if res := stopped.result; res.Final != nil || len(res.Suspended) != 1 || len(stopped.results) != 1 || len(reqs()) != 0 {
		t.Fatalf("result = %+v after %d results and %d model calls, want c2 suspended, c1 run, and no call", res, len(stopped.results), len(reqs()))
	}
	suspend = false
	r := answered(t, a.Resume(t.Context(), in, approving(t, in.Session, "c2")))
	checkRequired(t, reqs(), 1)
	checkFinal(t, r.result, "c3", "submitted")
}

func TestTasksEndBeforeAnAnswerEndsAtItsFinalTool(t *testing.T) {
	for name, calls := range map[string]int{"run": 1, "resume": 0} {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, toolReply(t, call{"c1", "spawn", `{}`}, call{"c2", "submit", `{}`}), textReply(t, "never"))
			release := gates("c1")
			a := agent.Agent{
				Client: client, Model: "agent", MaxCalls: 4, FinalTool: "submit",
				Trusted: sources(spawn(release, make(chan string, 1)), submit(new([]string))),
			}
			wake := make(chan struct{}, 1)
			in := hi(t)
			if name == "resume" {
				in = unanswered(t, protocol.FunctionCall{CallID: "c1", Name: "spawn"}, submitCall("c2"))
			}
			in.Wake = wake
			seq := a.Run(t.Context(), in)
			if name == "resume" {
				seq = a.Resume(t.Context(), in, approving(t, in.Session, "c1", "c2"))
			}
			r := answered(t, handling(seq, func(e agent.Event) {
				if _, ok := e.(agent.TurnEnd); ok {
					wake <- struct{}{}
					close(release["c1"])
				}
			}))
			checkRequired(t, reqs(), calls)
			checkFinal(t, r.result, "c2", "submitted")
			if got := texts(r.result.Ended); !slices.Equal(got, []string{"result of c1"}) {
				t.Errorf("ended = %q, want the task's result, undelivered", got)
			}
			if got := kinds(r); !slices.Equal(got[len(got)-3:], []string{"end c1", "appended 1", "answer"}) {
				t.Errorf("events = %q, want the task's end, the answer's stored, and the answer's", got)
			}
		})
	}
}

func TestAFinalToolNoSourceOffersFailsTheAnswerFirst(t *testing.T) {
	var looked []string
	starts := 0
	methods := map[string]func(agent.Agent) iter.Seq2[agent.Event, error]{
		"Run": func(a agent.Agent) iter.Seq2[agent.Event, error] { return a.Run(t.Context(), hi(t)) },
		"Resume": func(a agent.Agent) iter.Seq2[agent.Event, error] {
			in := unanswered(t, protocol.FunctionCall{CallID: "c1", Name: "lookup", Arguments: `{}`})
			return a.Resume(t.Context(), in, approving(t, in.Session, "c1"))
		},
		"Await": func(a agent.Agent) iter.Seq2[agent.Event, error] {
			return a.Await(t.Context(), hi(t), func(context.Context) error {
				starts++
				return nil
			})
		},
	}
	wantStart := map[string]string{"Run": "start run", "Resume": "start resume", "Await": "start await"}
	for method, start := range methods {
		t.Run(method, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "never"))
			r := collect(t, start(agent.Agent{
				Client: client, Model: "agent", MaxCalls: 4, FinalTool: "submit", Trusted: sources(lookup(&looked)),
			}))
			if r.err == nil || !strings.Contains(r.err.Error(), `no source offers the final tool "submit"`) || len(r.events) != 2 || !slices.Equal(kinds(r), []string{wantStart[method], "answer failed"}) {
				t.Errorf("error %v after events %q, want the missing final tool's after %q and the answer's end alone", r.err, kinds(r), wantStart[method])
			}
			if len(looked) != 0 || starts != 0 || len(reqs()) != 0 {
				t.Errorf("lookups %d, starts %d, model calls %d, want none", len(looked), starts, len(reqs()))
			}
		})
	}
}

func TestAwaitFollowsTheFinalTool(t *testing.T) {
	release := make(chan struct{})
	close(release)
	await := func(t *testing.T, items ...protocol.Item) (record, []aitest.ChatRequest) {
		t.Helper()
		client, reqs := serve(t, toolReply(t, call{"c1", "submit", `{}`}), textReply(t, "never"))
		r := answered(t, agent.Agent{
			Client: client, Model: "agent", MaxCalls: 4, FinalTool: "submit", Trusted: sources(submit(new([]string))),
		}.Await(t.Context(), hi(t), starting("child", until(release, items...))))
		return r, reqs()
	}
	t.Run("with items to deliver", func(t *testing.T) {
		r, reqs := await(t, user("result"))
		checkRequired(t, reqs, 1)
		checkFinal(t, r.result, "c1", "submitted")
		if got := lastText(reqs[0]); got != "result" {
			t.Errorf("request ends with %q, want the task's result", got)
		}
	})
	t.Run("with nothing to deliver", func(t *testing.T) {
		r, reqs := await(t)
		if !reflect.DeepEqual(r.result, agent.Result{}) || len(reqs) != 0 || len(r.ends) != 1 {
			t.Errorf("result %+v after %d model calls and %d task ends, want an empty result, none, and one", r.result, len(reqs), len(r.ends))
		}
	})
}

func TestAForcedResponseWithNoCallFailsTheAnswerAtOnce(t *testing.T) {
	client, reqs := serve(t, textReply(t, "No."), toolReply(t, call{"c1", "submit", `{}`}))
	cancelled := false
	in := hi(t)
	before := func(ctx context.Context, _ int) ([]protocol.Item, error) {
		return nil, task.Start(ctx, "child", func(ctx context.Context) []protocol.Item {
			<-ctx.Done()
			cancelled = true
			return nil
		})
	}
	r := collect(t, agent.Agent{
		Hooks:  beforeModel(before),
		Client: client, Model: "agent", MaxCalls: 1, FinalTool: "submit", Trusted: sources(submit(new([]string))),
	}.Run(t.Context(), in))
	if r.err == nil || !strings.Contains(r.err.Error(), "calls no tool") || errors.Is(r.err, agent.ErrForcingRefused) {
		t.Errorf("error = %v, want the response's lack of a call", r.err)
	}
	checkRequired(t, reqs(), 1)
	if got, want := kinds(r), []string{"start run", "appended 1", "model 1", "appended 2", "turn 1", "appended 1", "answer failed"}; !slices.Equal(got, want) || !cancelled {
		t.Errorf("events = %q, task cancelled %v, want %q and the task cancelled, not waited on", got, cancelled, want)
	}
}

func TestARefusalOfForcingEndsTheAnswer(t *testing.T) {
	formats := map[string]connect{
		"completions": overCompletions,
		"responses":   overResponses(responses.Options{}),
		"messages":    overMessages,
	}
	cases := map[string]struct {
		final   string
		body    string
		code    string
		refused bool
	}{
		"the refusal's code":        {"submit", refusedRequired, "UnsupportedToolUse", true},
		"another code":              {"submit", strings.Replace(refusedRequired, "UnsupportedToolUse", "context_length_exceeded", 1), "context_length_exceeded", false},
		"the code, without forcing": {"", refusedRequired, "UnsupportedToolUse", false},
	}
	for format, over := range formats {
		for name, c := range cases {
			t.Run(format+" "+name, func(t *testing.T) {
				client, reqs := serveOver(t, over, aitest.RawReply{Status: http.StatusBadRequest, Body: []byte(c.body)})
				r := collect(t, agent.Agent{
					Client: client, Model: "agent", MaxCalls: 4, MaxOutputTokens: 64, FinalTool: c.final,
					Trusted: sources(submit(new([]string))),
				}.Run(t.Context(), hi(t)))
				if got := errors.Is(r.err, agent.ErrForcingRefused); got != c.refused {
					t.Errorf("error %v matches ErrForcingRefused: %v, want %v", r.err, got, c.refused)
				}
				if e, ok := errors.AsType[*ai.APIError](r.err); !ok || e.Status != http.StatusBadRequest || e.Code != c.code || string(e.Body) != c.body {
					t.Errorf("error = %v, want the endpoint's 400 of code %s within it", r.err, c.code)
				}
				if len(reqs()) != 1 || len(r.events) != 4 || !slices.Equal(kinds(r), []string{"start run", "appended 1", "answer failed"}) {
					t.Errorf("model calls %d, events %q, want one call, and the start, the Appendeds of the Begin and the End, and the answer's end alone", len(reqs()), kinds(r))
				}
			})
		}
	}
}

type refusing struct {
	*completions.Format
	refusal *format.UnsupportedError
}

func (f refusing) EncodeStreamRequest(*protocol.Request, http.Header) ([]byte, error) {
	return nil, fmt.Errorf("refusing: %w", f.refusal)
}

func TestADeclaredRefusalOfForcingEndsTheAnswer(t *testing.T) {
	made := func(refusal format.UnsupportedError) format.Format {
		return refusing{completions.New(completions.Options{}), &refusal}
	}
	high := protocol.ReasoningEffortHigh
	required := format.UnsupportedError{Feature: "tool choice", Value: "required", Declared: true}
	effort := format.UnsupportedError{Feature: "reasoning effort", Value: "high", Declared: true}
	feature, value, undeclared := required, required, required
	feature.Feature, value.Value, undeclared.Declared = "text format", "none", false
	cases := map[string]struct {
		format  format.Format
		want    format.UnsupportedError
		refused bool
	}{
		"completions, of required":  {completions.New(completions.Options{NoToolChoiceRequired: true}), required, true},
		"completions, of an effort": {completions.New(completions.Options{RefusedEfforts: []protocol.ReasoningEffort{high}}), effort, false},
		"another format":            {made(required), required, true},
		"only the feature differs":  {made(feature), feature, false},
		"only the value differs":    {made(value), value, false},
		"only undeclared":           {made(undeclared), undeclared, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serveOver(t, func(url string, hc *http.Client) (*ai.Client, error) {
				return ai.New(url, hc, c.format, ai.Options{})
			}, textReply(t, "never"))
			r := collect(t, agent.Agent{
				Client: client, Model: "agent", MaxCalls: 4, FinalTool: "submit", Trusted: sources(submit(new([]string))),
				Reasoning: protocol.ReasoningParam{Effort: high},
			}.Run(t.Context(), hi(t)))
			if got := errors.Is(r.err, agent.ErrForcingRefused); got != c.refused {
				t.Errorf("error %v matches ErrForcingRefused: %v, want %v", r.err, got, c.refused)
			}
			u, ok := errors.AsType[*format.UnsupportedError](r.err)
			if !ok || u.Feature != c.want.Feature || u.Value != c.want.Value || u.Declared != c.want.Declared {
				t.Errorf("error = %v, want the format's own refusal, %+v, within it", r.err, c.want)
			}
			if len(reqs()) != 0 {
				t.Errorf("model calls = %d, want none sent", len(reqs()))
			}
		})
	}
}
