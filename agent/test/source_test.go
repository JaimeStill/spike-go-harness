package agent_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/tool"
)

type source func(ctx context.Context) ([]tool.Tool, error)

func (s source) Tools(ctx context.Context) ([]tool.Tool, error) { return s(ctx) }

func TestRunReadsSourcesOnceAsTheAnswerStarts(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c1", "lookup", `{}`}), textReply(t, "done"))
	var looked []string
	reads := 0
	seq := agent.Agent{
		Client: client, Model: "agent", MaxCalls: 4,
		Trusted: []tool.Source{source(func(context.Context) ([]tool.Tool, error) {
			reads++
			return []tool.Tool{lookup(&looked)}, nil
		})},
	}.Run(t.Context(), hi(t))
	if reads != 0 {
		t.Errorf("sources read %d times before the answer is ranged, want none", reads)
	}
	answered(t, seq)
	if reads != 1 || len(reqs()) != 2 {
		t.Errorf("sources read %d times over %d model calls, want once over 2", reads, len(reqs()))
	}
}

func TestRunEndsOnABadSourceBeforeTheModelCall(t *testing.T) {
	boom := errors.New("server unreachable")
	unreachable := source(func(context.Context) ([]tool.Tool, error) { return nil, boom })
	var ran []string
	mine := lookup(&ran)
	cases := map[string]struct {
		trusted, untrusted []tool.Source
		want               string
		is                 error
	}{
		"trusted read fails":      {trusted: []tool.Source{tool.List{mine}, unreachable}, want: "Trusted[1]", is: boom},
		"untrusted read fails":    {untrusted: []tool.Source{unreachable}, want: "Untrusted[0]", is: boom},
		"twice in one source":     {trusted: sources(mine, mine), want: `"lookup"`},
		"twice across sources":    {trusted: []tool.Source{tool.List{mine}, tool.List{mine}}, want: `"lookup"`},
		"trusted, then untrusted": {trusted: sources(mine), untrusted: sources(mine), want: `"lookup"`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "never"))
			r := collect(t, agent.Agent{
				Client: client, Model: "agent", MaxCalls: 4, Trusted: c.trusted, Untrusted: c.untrusted,
			}.Run(t.Context(), hi(t)))
			if r.err == nil || !strings.Contains(r.err.Error(), c.want) || (c.is != nil && !errors.Is(r.err, c.is)) {
				t.Errorf("error = %v, want one naming %s", r.err, c.want)
			}
			if !slices.Equal(kinds(r), []string{"start run", "answer failed"}) || len(r.events) != 2 || len(reqs()) != 0 {
				t.Errorf("events %q, model calls %d, want the start and the answer's end alone, and none", kinds(r), len(reqs()))
			}
		})
	}
}

func TestRunPanicsOnAToolWithoutRunOnceRead(t *testing.T) {
	client, reqs := serve(t, textReply(t, "never"))
	seq := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Untrusted: sources(tool.Tool{Name: "hollow"})}.Run(t.Context(), hi(t))
	defer func() {
		if got, want := recover(), `agent: Agent requires tool "hollow"'s Run`; got != want {
			t.Errorf("panic = %v, want %q", got, want)
		}
		if len(reqs()) != 0 {
			t.Errorf("model calls = %d, want none", len(reqs()))
		}
	}()
	collect(t, seq)
}
