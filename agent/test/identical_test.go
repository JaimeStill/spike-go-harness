package agent_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/format/responses"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
)

func withNoID(reply aitest.RawReply) aitest.RawReply {
	for i, frame := range reply.Frames {
		for _, member := range []string{`"id":"chatcmpl-1",`, `,"id":"chatcmpl-1"`} {
			frame.Data = strings.ReplaceAll(frame.Data, member, "")
		}
		reply.Frames[i] = frame
	}
	return reply
}

func openStates(s *session.Session) []string {
	var states []string
	for _, c := range s.Unanswered() {
		states = append(states, c.Call.Name+" "+string(c.State))
	}
	return states
}

func approveAll(s *session.Session) []agent.Decision {
	var decisions []agent.Decision
	for _, c := range s.Unanswered() {
		if c.State == session.Waiting {
			decisions = append(decisions, agent.Decision{Entry: c.Entry, Approve: true})
		}
	}
	return decisions
}

func TestARefusedCallBetweenIdenticalSuspendedOnesLeavesBothWaiting(t *testing.T) {
	made := func(i int, name string) outputItem {
		return outputItem{
			added:  fmt.Sprintf(`{"type":"function_call","call_id":"c1","name":%q,"arguments":"","status":"in_progress"}`, name),
			deltas: []string{fmt.Sprintf(`{"type":"response.function_call_arguments.delta","output_index":%d,"delta":"{}"}`, i)},
			done:   fmt.Sprintf(`{"type":"function_call","call_id":"c1","name":%q,"arguments":"{}","status":"completed"}`, name),
		}
	}
	wires := map[string]struct {
		over    connect
		replies []aitest.Reply
	}{
		"responses with no item ids": {overResponses(responses.Options{}), []aitest.Reply{
			responsesFrames("completed", "null", made(0, "wait"), made(1, "missing"), made(2, "wait")), responsesFrames("completed", "null", responsesText),
		}},
		"completions with no reply id": {overCompletions, []aitest.Reply{
			withNoID(toolReply(t, call{"c1", "wait", `{}`}, call{"c1", "missing", `{}`}, call{"c1", "wait", `{}`})), textReply(t, "Done."),
		}},
	}
	for name, c := range wires {
		t.Run(name, func(t *testing.T) {
			client, reqs := serveOver(t, c.over, c.replies...)
			s, _, in := watching(t, user("hi"))
			suspend := true
			var ran []string
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(waiting(&ran, &suspend))}
			r := answered(t, a.Run(t.Context(), in))
			if calls := r.result.Suspended; len(calls) != 2 || calls[0].Call != calls[1].Call || calls[0].Entry == calls[1].Entry {
				t.Fatalf("the answer stopped at %+v, want two identical calls with an entry each", calls)
			}
			in = openAnswer(t, s, in)
			if got := openStates(in.Session); !slices.Equal(got, []string{"wait waiting", "wait waiting"}) {
				t.Errorf("the session holds %q open, want both suspended calls waiting", got)
			}
			suspend = false
			r = answered(t, a.Resume(t.Context(), in, approveAll(in.Session)))
			if len(ran) != 4 || len(r.results) != 2 || len(reqs()) != 2 || len(in.Session.Unanswered()) != 0 {
				t.Errorf("%d runs, %d results, %d model calls, and %q open, want 4, 2, 2, and none", len(ran), len(r.results), len(reqs()), openStates(in.Session))
			}
		})
	}
}

func TestACutOffCallIsNotTakenForAnIdenticalOneThatWaits(t *testing.T) {
	client, _ := serve(t, withNoID(toolReply(t, call{"b", "wait", `{}`}, call{"a", "send", `{}`}, call{"a", "send", `{}`})), textReply(t, "Done."))
	s, w, in := watching(t, user("hi"))
	suspend, dieInSend, dieAtStop, dead := true, true, false, false
	w.during = func([]string) error {
		if dead {
			return errFull
		}
		return nil
	}
	w.after = func(batch []string) error {
		dead = dead || dieAtStop && slices.Contains(batch, "stop")
		return nil
	}
	sends := 0
	a := agent.Agent{
		Client: client, Model: "agent", MaxCalls: 1, Policy: policy.Rules{{Tool: "send", Effect: policy.Ask}},
		Trusted: sources(waiting(new([]string), &suspend), tool.Tool{Name: "send", Run: func(context.Context, tool.Call) (tool.Result, error) {
			sends++
			dead = dieInSend
			return tool.Text("sent"), nil
		}}),
	}
	answered(t, a.Run(t.Context(), in))
	resume := func(want ...string) record {
		t.Helper()
		dead = false
		in = openAnswer(t, s, in)
		if got := openStates(in.Session); !slices.Equal(got, want) {
			t.Errorf("the session holds %q open, want %q", got, want)
		}
		return collect(t, a.Resume(t.Context(), in, approveAll(in.Session)))
	}
	resume("wait waiting", "send waiting", "send waiting")
	dieInSend, dieAtStop = false, true
	resume("wait waiting", "send cut off", "send waiting")
	dieAtStop = false
	r := resume("wait waiting", "send cut off", "send waiting")
	if r.err != nil || len(r.results) != 2 || text(r.results[0]) != interrupted || text(r.results[1]) != "sent" || sends != 2 {
		t.Errorf("error %v, results %+v, %d sends, want the first send interrupted and the second sent, two in all", r.err, r.results, sends)
	}
	if got := openStates(open(t, s, in.Session.ID())); !slices.Equal(got, []string{"wait waiting"}) {
		t.Errorf("the session is left with %q open, want the suspended call alone", got)
	}
}
