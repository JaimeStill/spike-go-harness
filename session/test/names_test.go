package session_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
)

func TestAStopAndAnOutputNameAnOpenCall(t *testing.T) {
	const (
		made   = `{"type":"function_call","call_id":"c1","name":"fetch","arguments":"{}"}`
		other  = `{"type":"function_call","call_id":"c1","name":"fetch","arguments":"[]"}`
		output = `{"type":"function_call_output","call_id":"c1","output":""}`
	)
	entry := func(id, parent, rest string) string {
		return fmt.Sprintf(`{"id":%q,"parent":%q,"time":"2026-07-01T12:00:00Z",%s}`, id, parent, rest)
	}
	answer := func(id, entry string) session.Data {
		return session.Item{Item: protocol.FunctionCallOutput{CallID: id}, Answers: entry}
	}
	call := protocol.FunctionCall{CallID: "c1", Name: "fetch", Arguments: "{}"}
	differs := protocol.FunctionCall{CallID: "c1", Name: "fetch", Arguments: "[]"}
	cases := map[string]struct {
		data          session.Data
		kind, payload string
		says          string
	}{
		"a pending call":            {session.Stop{Pending: []session.Pending{{Entry: "c", Call: call}}}, "stop", `"pending":[{"entry":"c","call":` + made + `}]`, ""},
		"a suspended call":          {session.Stop{Suspended: []session.Suspended{{Entry: "c", Call: call}}}, "stop", `"suspended":[{"entry":"c","call":` + made + `}]`, ""},
		"an output":                 {answer("c1", "c"), "item", `"item":` + output + `,"answers":"c"`, ""},
		"a pending message":         {session.Stop{Pending: []session.Pending{{Entry: "a", Call: call}}}, "stop", `"pending":[{"entry":"a","call":` + made + `}]`, `"a"`},
		"a pending answered call":   {session.Stop{Pending: []session.Pending{{Entry: "b", Call: call}}}, "stop", `"pending":[{"entry":"b","call":` + made + `}]`, `"b"`},
		"a suspended answered call": {session.Stop{Suspended: []session.Suspended{{Entry: "b", Call: call}}}, "stop", `"suspended":[{"entry":"b","call":` + made + `}]`, `"b"`},
		"a pending that differs":    {session.Stop{Pending: []session.Pending{{Entry: "c", Call: differs}}}, "stop", `"pending":[{"entry":"c","call":` + other + `}]`, "differs"},
		"a suspended that differs":  {session.Stop{Suspended: []session.Suspended{{Entry: "c", Call: differs}}}, "stop", `"suspended":[{"entry":"c","call":` + other + `}]`, "differs"},
		"a call listed twice": {
			session.Stop{Pending: []session.Pending{{Entry: "c", Call: call}}, Suspended: []session.Suspended{{Entry: "c", Call: call}}},
			"stop", `"pending":[{"entry":"c","call":` + made + `}],"suspended":[{"entry":"c","call":` + made + `}]`, `"c" twice`,
		},
		"a second output of a call":  {answer("c1", "b"), "item", `"item":` + output + `,"answers":"b"`, `"b"`},
		"an output of an output":     {answer("c1", "d"), "item", `"item":` + output + `,"answers":"d"`, `"d"`},
		"an output with another id":  {answer("c2", "c"), "item", `"item":{"type":"function_call_output","call_id":"c2","output":""},"answers":"c"`, `"c2"`},
		"an output with an empty id": {answer("", "c"), "item", `"item":{"type":"function_call_output","call_id":"","output":""},"answers":"c"`, `"c1"`},
	}
	left := []store.Record{
		record("session/header", 1, `{}`),
		record("session/item", 1, entryA),
		record("session/item", 2, entry("b", "a", `"item":`+made)),
		record("session/item", 2, entry("c", "b", `"item":`+made)),
		record("session/item", 2, entry("d", "c", `"item":`+output+`,"answers":"b"`)),
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
				write(t, handle(), left...)
				s := open(t, handle(), handWritten)
				want := s.Branch()
				added, err := s.Append(t.Context(), text("on"), c.data)
				if c.says != "" {
					refused(t, "Append", err, nil, "entry 2 of 2", c.says)
				} else if err != nil {
					t.Fatal(err)
				} else {
					equal(t, "appended", added[1].Data, c.data)
				}
				want = append(want, added...)
				equal(t, "held", s.Branch(), want)
				equal(t, "stored", open(t, handle(), handWritten).Branch(), want)
			})
			t.Run("already stored", func(t *testing.T) {
				sessions := inMemory()
				write(t, sessions, append(slices.Clip(left), record("session/"+c.kind, 2, entry("e", "d", c.payload)))...)
				opened, err := sessions.Open(t.Context(), handWritten)
				if c.says != "" {
					refused(t, "Open", err, nil, "position 6", c.says)
				} else if err != nil {
					t.Fatal(err)
				} else {
					equal(t, "opened", opened.Branch()[4].Data, c.data)
				}
			})
		})
	}
}

func TestIdenticalCallsAreToldApartInAnyOrder(t *testing.T) {
	const calls, steps = 3, 3
	type step struct {
		what string
		call int
	}
	all := [][]step{nil}
	for range steps {
		var longer [][]step
		for _, taken := range all {
			for _, what := range []string{"output", "ask", "suspend", "start"} {
				for n := range calls {
					longer = append(longer, append(slices.Clip(taken), step{what, n}))
				}
			}
		}
		all = longer
	}
	sessions := inMemory()
	for _, taken := range all {
		s := create(t, sessions)
		var called []session.Entry
		states := make([]session.CallState, calls)
		for n := range calls {
			called, states[n] = append(called, add(t, s, item(call("c1", "{}")))...), session.NeverStarted
		}
		for _, next := range taken {
			var data session.Data
			var state session.CallState
			switch e := called[next.call]; next.what {
			case "output":
				data = outputOf("c1", e.ID)
			case "ask":
				data, state = asking(e), session.Waiting
			case "suspend":
				data, state = suspending(e), session.Waiting
			case "start":
				data, state = start(e, "k"), session.CutOff
			}
			_, err := s.Append(t.Context(), data)
			if states[next.call] == "" {
				refused(t, fmt.Sprintf("%v of %v", next, taken), err, nil, called[next.call].ID)
				continue
			}
			if err != nil {
				t.Fatalf("%v of %v: %v", next, taken, err)
			}
			states[next.call] = state
		}
		var want []string
		for n, state := range states {
			if state != "" {
				want = append(want, called[n].ID+" "+string(state))
			}
		}
		for what, s := range map[string]*session.Session{"held": s, "reopened": open(t, sessions, s.ID())} {
			var got []string
			for _, c := range s.Unanswered() {
				got = append(got, c.Entry+" "+string(c.State))
			}
			if !slices.Equal(got, want) {
				t.Fatalf("%s after %v, the open calls are %q, want %q", what, taken, got, want)
			}
		}
	}
}
