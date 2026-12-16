//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/format/responses"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/internal/live"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	sessions     = 5
	maxCalls     = 14
	instructions = "You help the people of a small company through your tools. Relative paths are in your space. Be brief."

	saveTool      = "save_artifact"
	streamRefused = "ai: generate stream: responses: stream: "
)

var agentResponses = responses.New(responses.Options{
	RefusedEfforts:      []protocol.ReasoningEffort{protocol.ReasoningEffortNone, protocol.ReasoningEffortXHigh},
	NoAllowedTools:      true,
	ResendReasoningText: true,
})

type outcome struct {
	Scenario string      `json:"scenario"`
	Session  int         `json:"session"`
	Verdict  verdict     `json:"verdict"`
	Why      string      `json:"why"`
	Requests int         `json:"requests"`
	Tokens   live.Tokens `json:"tokens"`
	Seconds  float64     `json:"seconds"`
	Calls    []string    `json:"calls"`
	Refused  []string    `json:"refused"`
	Failed   []string    `json:"failed"`
	Notes    []string    `json:"notes"`
	Saved    []document  `json:"saved"`
}

type sitting struct {
	*testing.T
	outcome
	client  *ai.Client
	wire    *wire
	session *session.Session
	answers int
	stopped *finding
}

func play(t *testing.T, scenario string, kind artifact.Type, given []request) {
	t.Helper()
	first, last := 1, sessions
	if *pilot {
		scenario += "-pilot"
		first, last = 0, 0
	}
	verdicts := map[verdict]int{}
	for n := first; n <= last; n++ {
		t.Run(fmt.Sprintf("session%d", n), func(t *testing.T) {
			var script []move
			if *standIn {
				script = scriptOf(kind, given[n])
			}
			o := converse(t, scenario, n, kind, given[n], script)
			verdicts[o.Verdict]++
			if *standIn && o.Verdict != hit {
				t.Errorf("the script's session is a %s: %s", o.Verdict, o.Why)
			}
		})
	}
	for _, v := range []verdict{hit, miss, noResult} {
		t.Logf("TOTAL %s: %s: %d of %d", scenario, v, verdicts[v], last-first+1)
	}
}

func converse(t *testing.T, scenario string, n int, kind artifact.Type, r request, script []move) outcome {
	t.Helper()
	base, token := os.Getenv(live.Agent.Variable()), os.Getenv(live.TokenVariable)
	if *standIn {
		base, token = serve(t, script), standInToken
	}
	if base == "" {
		t.Skipf("%s is unset: set it to the agent alias's base URL, ending in /v1", live.Agent.Variable())
	}
	if token == "" {
		t.Skipf("%s is unset: run `mise run integration documents`, which is granted it from fnox.toml, or export a gateway key", live.TokenVariable)
	}
	w := &wire{base: http.DefaultTransport}
	call := live.Call{Alias: live.Agent, Format: agentResponses, Scenario: scenario, Run: max(n, 1)}
	client, err := ai.New(base, &http.Client{Transport: requests.Transport(w, call)}, agentResponses, ai.Options{
		Token:             func(context.Context) (string, error) { return token, nil },
		Retry:             ai.RetryPolicy{MaxAttempts: 3, BaseDelay: time.Second, MaxDelay: 30 * time.Second},
		StreamIdleTimeout: live.AgentIdleTimeout,
	})
	if err != nil {
		t.Fatal(err)
	}
	s := &sitting{T: t, Scenario: scenario, Session: n, client: client, wire: w}
	if s.session, err = newSession(t.Context()); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	s.ask(r.first)
	s.ask(r.second)
	s.read()
	found := judge(kind.Media, r.facts, r.changed, s.Saved)
	if s.stopped != nil {
		found = *s.stopped
	}
	s.Verdict, s.Why = found.verdict, found.why
	s.count(call, start)
	s.keep(kind)
	t.Logf("SESSION %s %d: %s: %s (harness fault: %t)", scenario, n, s.Verdict, s.Why, t.Failed())
	return s.outcome
}

func (s *sitting) ask(prompt string) {
	s.Helper()
	s.Logf("ASKED: %s", prompt)
	if s.stopped != nil {
		s.Log("not sent, since the session has stopped")
		return
	}
	s.answers++
	text, err := s.run(protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: prompt}}})
	if err != nil && strings.Contains(err.Error(), streamRefused) {
		s.Logf("go-ai refused the model's reply, so the answer is run again: %v\n%s", err, s.wire.reply())
		text, err = s.run()
	}
	switch {
	case err == nil:
	case strings.Contains(err.Error(), streamRefused):
		s.stopped = &finding{noResult, "go-ai refused the model's reply twice"}
	case errors.Is(err, agent.ErrMaxCalls), errors.Is(err, agent.ErrMaxOutputTokens):
		s.stopped = &finding{miss, fmt.Sprintf("answer %d was cut off: %v", s.answers, err)}
	default:
		s.Fatalf("the answer ended with %v", err)
	}
	s.Logf("ANSWERED: %s", text)
	for _, v := range session.Artifacts(s.session.Branch())[len(s.Saved):] {
		s.Saved = append(s.Saved, document{Name: v.Name, Version: v.Version, Type: v.Type, Answer: s.answers})
	}
}

func (s *sitting) run(input ...protocol.Item) (text string, err error) {
	s.Helper()
	a := agent.Agent{
		Client: s.client, Model: string(live.Agent), Instructions: instructions,
		Reasoning:       protocol.ReasoningParam{Effort: protocol.ReasoningEffortMedium},
		MaxOutputTokens: live.MaxOutputTokens, MaxCalls: maxCalls, MaxRepeats: 1,
		Trusted: []tool.Source{tools},
	}
	made, answered := 0, 0
	for e, err := range a.Run(s.Context(), agent.Answer{Session: s.session, Input: input}) {
		if err != nil {
			return text, err
		}
		switch e := e.(type) {
		case agent.Repeat:
			s.Logf("model call %d is repeated: %v", e.Call, e.Cause)
		case agent.ToolCall:
			made++
		case agent.ToolResult:
			answered++
			s.called(e.Call, e.Output.Output+textOf(e.Output.OutputParts))
		case agent.AnswerEnd:
			if len(e.Result.Pending)+len(e.Result.Suspended) > 0 {
				s.Errorf("the answer stopped at %d asked and %d suspended calls, though every tool is confined", len(e.Result.Pending), len(e.Result.Suspended))
			}
			if e.Result.Response != nil {
				text = e.Result.Response.OutputText()
			}
		}
	}
	if made != answered {
		s.Errorf("%d of the %d calls have an output, want each", answered, made)
	}
	return text, nil
}

func (s *sitting) called(call protocol.FunctionCall, output string) {
	s.Logf("CALLED %s %s\n%s", call.Name, call.Arguments, output)
	s.Calls = append(s.Calls, call.Name)
	var failure struct {
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(output), &failure) == nil && failure.Error != "" {
		if call.Name == saveTool {
			s.Refused = append(s.Refused, failure.Error)
		} else {
			s.Failed = append(s.Failed, call.Name+": "+failure.Error)
		}
		return
	}
	if note, _, ok := strings.Cut(output, "[artifact "); ok && call.Name == saveTool && note != "" {
		s.Notes = append(s.Notes, note)
	}
}

func (s *sitting) read() {
	for i, v := range session.Artifacts(s.session.Branch()) {
		body, err := s.session.OpenArtifact(s.Context(), v.Entry, v.Index)
		if err != nil {
			s.Fatal(err)
		}
		data, err := io.ReadAll(body)
		if err := errors.Join(err, body.Close()); err != nil {
			s.Fatal(err)
		}
		s.Saved[i].data = data
	}
}

func (s *sitting) count(call live.Call, since time.Time) {
	records, err := requests.Records()
	if err != nil {
		s.Fatal(err)
	}
	s.Seconds = time.Since(since).Round(time.Second / 10).Seconds()
	for _, r := range records {
		if r.Scenario != call.Scenario || r.Run != call.Run || r.Time.Before(since) {
			continue
		}
		s.Requests++
		if r.Tokens != nil {
			s.Tokens.Input += r.Tokens.Input
			s.Tokens.Cached += r.Tokens.Cached
			s.Tokens.Output += r.Tokens.Output
			s.Tokens.Reasoning += r.Tokens.Reasoning
		}
	}
	s.Logf("REQUESTS %s: %d sent; tokens: %d input (%d cached), %d output (%d reasoning); took %.1fs",
		call.Alias, s.Requests, s.Tokens.Input, s.Tokens.Cached, s.Tokens.Output, s.Tokens.Reasoning, s.Seconds)
}

func (s *sitting) keep(kind artifact.Type) {
	dir := filepath.Join(kept, fmt.Sprintf("%s-%d", s.Scenario, s.Session))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		s.Fatal(err)
	}
	for i, d := range s.Saved {
		name := filepath.Join(dir, fmt.Sprintf("%d-%s", i+1, d.Name))
		err := os.WriteFile(name, d.data, 0o600)
		if page, shown := kind.Show(d.data); shown == nil {
			err = errors.Join(err, os.WriteFile(name+".page.html", page, 0o600))
		}
		if err != nil {
			s.Fatal(err)
		}
	}
	line, err := json.Marshal(s.outcome)
	if err != nil {
		s.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(kept, "sessions.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		s.Fatal(err)
	}
	_, err = f.Write(append(line, '\n'))
	if err := errors.Join(err, f.Close()); err != nil {
		s.Fatal(err)
	}
}

type wire struct {
	base http.RoundTripper
	mu   sync.Mutex
	last *bytes.Buffer
}

func (w *wire) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := w.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	got := &bytes.Buffer{}
	w.mu.Lock()
	w.last = got
	w.mu.Unlock()
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.TeeReader(resp.Body, got), resp.Body}
	return resp, nil
}

func (w *wire) reply() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.last == nil {
		return ""
	}
	return w.last.String()
}
