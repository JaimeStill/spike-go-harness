//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/internal/live"
	"github.com/JaimeStill/spike-go-harness/media"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	runs         = 5
	maxCalls     = 4
	instructions = "Relative paths in a task are in your space. Answer in one or two sentences."
)

type task struct {
	message []protocol.ContentPart
	file    []byte
	right   func(o outcome) bool
	noted   string
	notes   func(o outcome) bool
	script  script
}

type outcome struct {
	err       error
	ended     bool
	text      string
	calls     int
	usage     protocol.Usage
	took      time.Duration
	waits     []time.Duration
	handed    []called
	followUps int
}

type called struct {
	tool, output string
	number       int
}

func (c called) failed() bool { return strings.HasPrefix(c.output, `{"error":`) }

type tally struct {
	labels []string
	counts map[string]int
}

func (t *tally) count(label string, happened bool) {
	if _, ok := t.counts[label]; !ok {
		t.labels = append(t.labels, label)
		t.counts[label] = 0
	}
	if happened {
		t.counts[label]++
	}
}

func play(t *testing.T, scenario string, capability live.Alias, prepare func(t *testing.T, run int) task) {
	t.Helper()
	used := []live.Alias{live.Agent, capability}
	if !*standIn {
		for _, alias := range used {
			if os.Getenv(alias.Variable()) == "" {
				t.Skipf("%s is unset: set it to the %s alias's base URL, ending in /v1", alias.Variable(), alias)
			}
		}
		if os.Getenv(live.TokenVariable) == "" {
			t.Skipf("%s is unset: run `mise run integration media`, which is granted it from fnox.toml, or export a gateway key", live.TokenVariable)
		}
	}
	tally, played := &tally{counts: map[string]int{}}, 0
	for i := 1; i <= runs; i++ {
		stopped := false
		t.Run(fmt.Sprintf("run%d", i), func(t *testing.T) {
			played++
			k := prepare(t, i)
			urls, token := map[live.Alias]string{}, os.Getenv(live.TokenVariable)
			for _, alias := range used {
				urls[alias] = os.Getenv(alias.Variable())
			}
			if *standIn {
				urls, token = serve(t, k.script), standInToken
			}
			wires, clients := map[live.Alias]*wire{}, map[live.Alias]*ai.Client{}
			for _, alias := range used {
				wires[alias] = &wire{base: http.DefaultTransport}
				clients[alias] = dial(t, urls[alias], token, wires[alias], live.Call{Alias: alias, Scenario: scenario, Run: i})
			}
			start := time.Now()
			o := answer(t, k, capability, clients)
			stopped = reportRequests(t, scenario, i, start)
			for _, alias := range used {
				for _, refusal := range wires[alias].refusals {
					t.Logf("%s answered %s", alias, refusal)
				}
			}
			wantNoMedia(t, wires[live.Agent].bodies)
			report(t, k, o, tally)
		})
		if stopped {
			t.Errorf("stopped after run %d: an alias overflowed to Azure, which spends credit", i)
			break
		}
	}
	for _, label := range tally.labels {
		t.Logf("%s: %s: %d in %d runs", scenario, label, tally.counts[label], played)
	}
}

func dial(t *testing.T, base, token string, w *wire, call live.Call) *ai.Client {
	t.Helper()
	call.Format = completions.New(completions.Options{})
	if call.Alias == live.Agent {
		call.Format = completions.New(completions.Options{
			RefusedEfforts: []protocol.ReasoningEffort{protocol.ReasoningEffortNone, protocol.ReasoningEffortMinimal, protocol.ReasoningEffortXHigh, protocol.ReasoningEffortMax},
			NoAllowedTools: true,
		})
	}
	client, err := ai.New(base, &http.Client{Transport: requests.Transport(w, call)}, call.Format, ai.Options{
		Token:             func(context.Context) (string, error) { return token, nil },
		Retry:             ai.RetryPolicy{MaxAttempts: 3, BaseDelay: time.Second, MaxDelay: 30 * time.Second},
		StreamIdleTimeout: call.Alias.IdleTimeout(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func answer(t *testing.T, k task, capability live.Alias, clients map[live.Alias]*ai.Client) outcome {
	t.Helper()
	asked, err := session.Sessions{Streams: &memory.Streams{}, ScratchDir: t.TempDir()}.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var o outcome
	var handing time.Time
	opts := media.Options{OnHandoff: func(h media.Handoff) {
		if h == (media.Handoff{}) {
			o.waits = append(o.waits, time.Since(handing))
			return
		}
		handing = time.Now()
	}}
	model := media.Model{Client: clients[capability], Name: string(capability)}
	models := media.Models{Vision: model}
	if capability == live.Audio {
		models = media.Models{Audio: model}
	}
	hooks, source := models.Answer(asked, opts)
	a := agent.Agent{
		Client: clients[live.Agent], Model: string(live.Agent), Instructions: instructions,
		Reasoning:       protocol.ReasoningParam{Effort: protocol.ReasoningEffortMedium},
		MaxOutputTokens: live.MaxOutputTokens, MaxCalls: maxCalls, MaxRepeats: 1,
		Trusted: []tool.Source{source}, Hooks: []hook.Hooks{hooks},
	}
	if k.file != nil {
		space, err := asked.Scratch()
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(space.WriteFile(fileName, k.file, 0o600), space.Close()); err != nil {
			t.Fatal(err)
		}
		a.Trusted = append(a.Trusted, tool.List{viewer})
	}

	start := time.Now()
	question := protocol.Message{Role: protocol.RoleUser, Content: k.message}
	for e, err := range a.Run(t.Context(), agent.Answer{Session: asked, Input: []protocol.Item{question}}) {
		if err != nil {
			o.err = err
			break
		}
		switch e := e.(type) {
		case agent.Repeat:
			t.Logf("model call %d is repeated: %v", e.Call, e.Cause)
		case agent.TurnEnd:
			o.calls++
			o.usage.InputTokens += e.Turn.Usage.InputTokens
			o.usage.OutputTokens += e.Turn.Usage.OutputTokens
			o.usage.OutputTokensDetails.ReasoningTokens += e.Turn.Usage.OutputTokensDetails.ReasoningTokens
		case agent.AnswerEnd:
			o.ended = e.Result.Response != nil
			if o.ended {
				o.text = e.Result.Response.OutputText()
			}
		}
	}
	o.took = time.Since(start)
	if o.err != nil || !o.ended {
		t.Errorf("the answer didn't end in a reply: %v", o.err)
	}
	wantHandedOnce(t, asked.Branch(), &o)
	return o
}

func wantHandedOnce(t *testing.T, branch []session.Entry, o *outcome) {
	t.Helper()
	outputs, answered := map[string]string{}, map[string]int{}
	var calls []protocol.FunctionCall
	for _, e := range branch {
		stored, _ := e.Data.(session.Item)
		switch item := stored.Item.(type) {
		case protocol.FunctionCall:
			calls = append(calls, item)
		case protocol.FunctionCallOutput:
			answered[item.CallID]++
			outputs[item.CallID] = outputText(item)
		}
	}
	times := map[string]int{}
	for _, c := range calls {
		if answered[c.CallID] != 1 {
			t.Errorf("%s %s has %d outputs, want one", c.Name, c.CallID, answered[c.CallID])
		}
		t.Logf("%s %s\n%s", c.Name, c.Arguments, outputs[c.CallID])
		if !strings.HasPrefix(c.CallID, "handoff_") {
			if c.Name == "describe_image" || c.Name == "transcribe_audio" {
				o.followUps++
			}
			continue
		}
		var args struct {
			Image int `json:"image"`
			Clip  int `json:"clip"`
		}
		if err := json.Unmarshal([]byte(c.Arguments), &args); err != nil {
			t.Errorf("the arguments of the handoff %s: %v", c.CallID, err)
		}
		handed := called{tool: c.Name, output: outputs[c.CallID], number: args.Image + args.Clip}
		o.handed = append(o.handed, handed)
		times[fmt.Sprint(handed.tool, handed.number)]++
	}
	held := session.Media(branch)
	for _, m := range held {
		by := "describe_image"
		if _, ok := m.Part.(protocol.InputAudio); ok {
			by = "transcribe_audio"
		}
		if n := times[fmt.Sprint(by, m.Number)]; n != 1 {
			t.Errorf("%s was called for medium %d by %d handoffs, want one", by, m.Number, n)
		}
	}
	if len(o.handed) != len(held) {
		t.Errorf("%d handoffs were made for the session's %d media", len(o.handed), len(held))
	}
}

func outputText(out protocol.FunctionCallOutput) string {
	text := out.Output
	for _, part := range out.OutputParts {
		if t, ok := part.(protocol.InputText); ok {
			text += t.Text
		}
	}
	return text
}

func wantNoMedia(t *testing.T, bodies [][]byte) {
	t.Helper()
	if len(bodies) == 0 {
		t.Error("the agent's model was sent nothing")
	}
	for i, body := range bodies {
		var sent struct {
			Messages []struct {
				Content jsontext.Value `json:"content"`
			} `json:"messages"`
		}
		if err := json.Unmarshal(body, &sent); err != nil {
			t.Fatalf("read request %d: %v", i+1, err)
		}
		for _, m := range sent.Messages {
			if m.Content.Kind() != jsontext.KindBeginArray {
				continue
			}
			var parts []struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal(m.Content, &parts); err != nil {
				t.Fatalf("read request %d: %v", i+1, err)
			}
			for _, p := range parts {
				if p.Type != "text" {
					t.Errorf("request %d to the agent's model carried a part of type %s", i+1, p.Type)
				}
			}
		}
	}
}

func reportRequests(t *testing.T, scenario string, run int, since time.Time) (overflowed bool) {
	t.Helper()
	records, err := requests.Records()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range records {
		if r.Scenario != scenario || r.Run != run || r.Time.Before(since) {
			continue
		}
		overflowed = overflowed || r.Overflow != ""
		var tokens live.Tokens
		if r.Tokens != nil {
			tokens = *r.Tokens
		}
		t.Logf("REQUEST %s status=%d overflow=%q total=%dms input=%d output=%d reasoning=%d",
			r.Alias, r.Status, r.Overflow, r.TotalMS, tokens.Input, tokens.Output, tokens.Reasoning)
	}
	return overflowed
}

func report(t *testing.T, k task, o outcome, tally *tally) {
	t.Helper()
	right := k.right(o)
	failed := slices.ContainsFunc(o.handed, called.failed)
	t.Logf("answer: %s", o.text)
	t.Logf("RUN held=%t right=%t end=%v model_calls=%d handed=%d follow_ups=%d handoff_waits=%v input=%d output=%d reasoning=%d took=%s",
		!t.Failed(), right, o.err, o.calls, len(o.handed), o.followUps, o.waits,
		o.usage.InputTokens, o.usage.OutputTokens, o.usage.OutputTokensDetails.ReasoningTokens, o.took.Round(time.Millisecond))
	tally.count("held what the harness guarantees", !t.Failed())
	tally.count("right", right)
	tally.count(k.noted, k.notes(o))
	tally.count("a handoff failed", failed)
	if *standIn && (!right || !k.notes(o) || failed) {
		t.Error("the script's outcome is wrong")
	}
}

type wire struct {
	base     http.RoundTripper
	mu       sync.Mutex
	bodies   [][]byte
	refusals []string
}

func (w *wire) RoundTrip(req *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	w.bodies = append(w.bodies, body)
	w.mu.Unlock()
	req = req.Clone(req.Context())
	req.Body = io.NopCloser(bytes.NewReader(body))
	resp, err := w.base.RoundTrip(req)
	if err != nil || resp.StatusCode < http.StatusMultipleChoices {
		return resp, err
	}
	reply, err := io.ReadAll(resp.Body)
	if err := errors.Join(err, resp.Body.Close()); err != nil {
		return nil, err
	}
	w.mu.Lock()
	w.refusals = append(w.refusals, fmt.Sprintf("%d: %s", resp.StatusCode, reply))
	w.mu.Unlock()
	resp.Body = io.NopCloser(bytes.NewReader(reply))
	return resp, nil
}
