//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/format"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-ai/format/messages"
	"github.com/standards-lab/go-ai/format/responses"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/internal/live"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/memory"
)

const runs = 5

type target struct {
	alias  live.Alias
	name   string
	format format.Format
}

var (
	agentCompletions = target{live.Agent, "completions", completions.New(completions.Options{
		RefusedEfforts: []protocol.ReasoningEffort{protocol.ReasoningEffortNone, protocol.ReasoningEffortMinimal, protocol.ReasoningEffortXHigh, protocol.ReasoningEffortMax},
		NoAllowedTools: true,
	})}
	agentResponses = target{live.Agent, "responses", responses.New(responses.Options{
		RefusedEfforts:      []protocol.ReasoningEffort{protocol.ReasoningEffortNone, protocol.ReasoningEffortXHigh},
		NoAllowedTools:      true,
		ResendReasoningText: true,
	})}
	agentMessages = target{live.Agent, "messages", messages.New(messages.Options{
		RefusedEfforts: []protocol.ReasoningEffort{protocol.ReasoningEffortNone, protocol.ReasoningEffortXHigh, protocol.ReasoningEffortMax},
	})}
	frontierCompletions = target{live.Frontier, "completions", completions.New(completions.Options{})}
	frontierResponses   = target{live.Frontier, "responses", responses.New(responses.Options{})}
)

func onAgent(others ...target) []target {
	return append([]target{agentCompletions, agentResponses, agentMessages}, others...)
}

type trial struct {
	*testing.T
	target target
	client *ai.Client
	wire   *capture
	tally  *tally
}

type tally struct {
	labels []string
	counts map[string]int
}

func (tr *trial) count(label string, happened bool) {
	tr.Helper()
	if _, ok := tr.tally.counts[label]; !ok {
		tr.tally.labels = append(tr.tally.labels, label)
		tr.tally.counts[label] = 0
	}
	if happened {
		tr.tally.counts[label]++
	}
}

func play(t *testing.T, scenario string, n int, targets []target, trying func(tr *trial)) {
	t.Helper()
	for _, target := range targets {
		t.Run(string(target.alias)+"/"+target.name, func(t *testing.T) {
			base := os.Getenv(target.alias.Variable())
			if base == "" {
				t.Skipf("%s is unset: set it to the %s alias's base URL, ending in /v1", target.alias.Variable(), target.alias)
			}
			token := os.Getenv(live.TokenVariable)
			if token == "" {
				t.Skipf("%s is unset: run `mise run integration`, which is granted it from fnox.toml, or export a gateway key", live.TokenVariable)
			}
			tally := &tally{counts: map[string]int{}}
			played := 0
			for i := 1; i <= n; i++ {
				ran := false
				passed := t.Run(fmt.Sprintf("run%d", i), func(t *testing.T) {
					ran = true
					wire := &capture{base: http.DefaultTransport}
					call := live.Call{Alias: target.alias, Format: target.format, Scenario: scenario, Run: i}
					client, err := ai.New(base, &http.Client{Transport: requests.Transport(wire, call)}, target.format, ai.Options{
						Token:             func(context.Context) (string, error) { return token, nil },
						Retry:             ai.RetryPolicy{MaxAttempts: 3, BaseDelay: time.Second, MaxDelay: 30 * time.Second},
						StreamIdleTimeout: target.alias.IdleTimeout(),
					})
					if err != nil {
						t.Fatal(err)
					}
					trying(&trial{T: t, target: target, client: client, wire: wire, tally: tally})
				})
				if ran {
					played++
				}
				if !passed && target.alias == live.Frontier {
					t.Logf("stopped after run %d: each request to frontier spends credit", i)
					break
				}
			}
			for _, label := range tally.labels {
				t.Logf("%s on %s %s: %s: %d of %d", scenario, target.alias, target.name, label, tally.counts[label], played)
			}
		})
	}
}

type outcome struct {
	turns  []agent.Turn
	result agent.Result
	err    error
	sent   []sent
}

func (tr *trial) answer(a agent.Agent, prompt string) outcome {
	tr.Helper()
	a.Client, a.Model, a.MaxRepeats = tr.client, string(tr.target.alias), 1
	if a.MaxOutputTokens == 0 {
		a.MaxOutputTokens = live.MaxOutputTokens
	}
	question := protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: prompt}}}
	asked, err := session.Sessions{Streams: &memory.Streams{}, ScratchDir: tr.TempDir()}.Create(tr.Context())
	if err != nil {
		tr.Fatal(err)
	}
	var o outcome
	repeats := 0
	for e, err := range a.Run(tr.Context(), agent.Answer{Session: asked, Input: []protocol.Item{question}}) {
		if err != nil {
			o.err = err
			break
		}
		switch e := e.(type) {
		case agent.Repeat:
			repeats++
			tr.Logf("model call %d is repeated: %v", e.Call, e.Cause)
		case agent.TurnEnd:
			o.turns = append(o.turns, e.Turn)
		case agent.AnswerEnd:
			o.result = e.Result
		}
	}
	tr.count("a reply broke and was repeated", repeats > 0)
	for _, x := range tr.wire.distinct() {
		s, err := read(tr.target.format.Route(), x.body)
		if err != nil {
			tr.Fatalf("read the request sent: %v", err)
		}
		if s.limit != a.MaxOutputTokens {
			tr.Errorf("a request's output limit is %d, want %d", s.limit, a.MaxOutputTokens)
		}
		s.reply = x.reply.Bytes()
		o.sent = append(o.sent, s)
	}
	if len(o.sent) == 0 {
		tr.Fatalf("nothing was sent: %v", o.err)
	}
	return o
}

func (tr *trial) allow(o outcome, allowed ...error) {
	tr.Helper()
	stopped := false
	for _, a := range allowed {
		is := errors.Is(o.err, a)
		tr.count(fmt.Sprintf("stopped with %q", a), is)
		stopped = stopped || is
	}
	if o.err != nil && !stopped {
		tr.Fatal(o.err)
	}
}

type capture struct {
	base      http.RoundTripper
	mu        sync.Mutex
	exchanges []*exchange
}

type exchange struct {
	body  []byte
	reply bytes.Buffer
}

func (c *capture) RoundTrip(req *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	x := &exchange{body: body}
	c.mu.Lock()
	c.exchanges = append(c.exchanges, x)
	c.mu.Unlock()
	req = req.Clone(req.Context())
	req.Body = io.NopCloser(bytes.NewReader(body))
	resp, err := c.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	resp.Body = teeBody{io.TeeReader(resp.Body, &x.reply), resp.Body}
	return resp, nil
}

type teeBody struct {
	io.Reader
	io.Closer
}

func (c *capture) distinct() []*exchange {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []*exchange
	for _, x := range c.exchanges {
		if n := len(out); n > 0 && bytes.Equal(out[n-1].body, x.body) {
			out[n-1] = x
			continue
		}
		out = append(out, x)
	}
	return out
}
