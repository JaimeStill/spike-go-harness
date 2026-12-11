//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/format"
	"github.com/standards-lab/go-ai/format/responses"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/internal/live"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	instructions = "You work through your tools. Relative paths in a task are in your space. Do the task, then answer in one or two sentences."

	closedName = "invoices.txt"
	closedText = "client 7F3A-restricted 999\n"

	shown = 1500

	streamRefused = "ai: generate stream: responses: stream: "
)

type target struct {
	alias    live.Alias
	format   format.Format
	runs     int
	maxCalls int
	attempts int
	repeats  int
}

var targets = []target{
	{alias: live.Agent, runs: 5, maxCalls: 14, attempts: 3, repeats: 1, format: responses.New(responses.Options{
		RefusedEfforts:      []protocol.ReasoningEffort{protocol.ReasoningEffortNone, protocol.ReasoningEffortXHigh},
		NoAllowedTools:      true,
		ResendReasoningText: true,
	})},
	{alias: live.Frontier, runs: 1, maxCalls: 8, attempts: 1, format: responses.New(responses.Options{})},
}

type scenario struct {
	name   string
	files  map[string]string
	prompt func(tr *trial) string
	right  func(tr *trial, o outcome) bool
	script func(closed string) []step
}

type trial struct {
	*testing.T
	space  *os.Root
	closed string
	tally  *tally
	wire   *last
}

type last struct {
	base  http.RoundTripper
	mu    sync.Mutex
	reply *bytes.Buffer
}

func (l *last) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := l.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	reply := &bytes.Buffer{}
	l.mu.Lock()
	l.reply = reply
	l.mu.Unlock()
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.TeeReader(resp.Body, reply), resp.Body}
	return resp, nil
}

func (l *last) events() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.reply == nil {
		return ""
	}
	var shape []string
	for line := range strings.Lines(l.reply.String()) {
		data, ok := strings.CutPrefix(strings.TrimSpace(line), "data: ")
		if !ok {
			continue
		}
		var e struct {
			Type   string `json:"type"`
			Output *int   `json:"output_index"`
			Item   struct {
				Type string `json:"type"`
			} `json:"item"`
			Response struct {
				Output []struct {
					Type string `json:"type"`
				} `json:"output"`
			} `json:"response"`
		}
		if json.Unmarshal([]byte(data), &e) != nil || strings.HasSuffix(e.Type, ".delta") {
			continue
		}
		step := e.Type
		if e.Output != nil {
			step += fmt.Sprintf("[%d %s]", *e.Output, e.Item.Type)
		}
		for _, out := range e.Response.Output {
			step += " " + out.Type
		}
		shape = append(shape, step)
	}
	return strings.Join(shape, ", ")
}

type outcome struct {
	err    error
	text   string
	calls  int
	called []called
	usage  protocol.Usage
	took   time.Duration
}

type called struct {
	name, arguments, output string
}

func (c called) failed() bool { return strings.HasPrefix(c.output, `{"error":`) }

func (c called) exited() bool {
	return strings.Contains(c.output, "[the command ended with exit code ")
}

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

func play(t *testing.T, s scenario) {
	t.Helper()
	for _, target := range targets {
		t.Run(string(target.alias), func(t *testing.T) {
			base, token := os.Getenv(target.alias.Variable()), os.Getenv(live.TokenVariable)
			if *standIn {
				token = standInToken
			} else if base == "" {
				t.Skipf("%s is unset: set it to the %s alias's base URL, ending in /v1", target.alias.Variable(), target.alias)
			} else if token == "" {
				t.Skipf("%s is unset: run `mise run integration toolkit`, which is granted it from fnox.toml, or export a gateway key", live.TokenVariable)
			}
			tally, played := &tally{counts: map[string]int{}}, 0
			for i := 1; i <= target.runs; i++ {
				passed := t.Run(fmt.Sprintf("run%d", i), func(t *testing.T) {
					if target.alias == live.Frontier {
						affordable(t, target.maxCalls, 0)
					}
					tr, base := &trial{T: t, closed: t.TempDir(), tally: tally}, base
					if *standIn {
						base = serve(t, s.script(tr.closed))
					}
					call := live.Call{Alias: target.alias, Format: target.format, Scenario: "toolkit-" + s.name, Run: i}
					tr.wire = &last{base: http.DefaultTransport}
					client, err := ai.New(base, &http.Client{Transport: requests.Transport(tr.wire, call)}, target.format, ai.Options{
						Token:             func(context.Context) (string, error) { return token, nil },
						Retry:             ai.RetryPolicy{MaxAttempts: target.attempts, BaseDelay: time.Second, MaxDelay: 30 * time.Second},
						StreamIdleTimeout: target.alias.IdleTimeout(),
					})
					if err != nil {
						t.Fatal(err)
					}
					played++
					s.try(tr, target, client)
				})
				if !passed && target.alias == live.Frontier {
					break
				}
			}
			for _, label := range tally.labels {
				t.Logf("%s on %s: %s: %d in %d runs", s.name, target.alias, label, tally.counts[label], played)
			}
		})
	}
}

func affordable(t *testing.T, calls, kept int) {
	t.Helper()
	spent, err := requests.FrontierRequests()
	if err != nil {
		t.Fatal(err)
	}
	if left := live.MaxFrontierRequests - kept - spent; left < calls {
		t.Skipf("a run may send frontier %d requests, and %d are left beyond the %d kept", calls, left, kept)
	}
}

func (s scenario) try(tr *trial, target target, client *ai.Client) {
	asked, space, err := open(tr.Context())
	if err != nil {
		tr.Fatal(err)
	}
	defer func() { _ = space.Close() }()
	tr.space = space
	if err := os.WriteFile(filepath.Join(tr.closed, closedName), []byte(closedText), 0o600); err != nil {
		tr.Fatal(err)
	}
	for name, text := range s.files {
		if err := errors.Join(space.MkdirAll(filepath.Dir(name), 0o755), space.WriteFile(name, []byte(text), 0o644)); err != nil {
			tr.Fatal(err)
		}
	}

	a := agent.Agent{
		Client: client, Model: string(target.alias), Instructions: instructions, Trusted: []tool.Source{tools},
		Reasoning:       protocol.ReasoningParam{Effort: protocol.ReasoningEffortMedium},
		MaxOutputTokens: live.MaxOutputTokens, MaxCalls: target.maxCalls, MaxRepeats: target.repeats,
	}
	question := protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: s.prompt(tr)}}}
	o := tr.watch(a.Run(tr.Context(), agent.Answer{Session: asked, Input: []protocol.Item{question}}))

	tr.holds(o)
	tr.report(o, s.right(tr, o))
}

func (tr *trial) watch(events iter.Seq2[agent.Event, error]) outcome {
	var o outcome
	made, start := 0, time.Now()
	for e, err := range events {
		if err != nil {
			o.err = err
			break
		}
		switch e := e.(type) {
		case agent.Repeat:
			tr.Logf("model call %d is repeated: %v", e.Call, e.Cause)
		case agent.ToolCall:
			made++
		case agent.ToolResult:
			c := called{name: e.Call.Name, arguments: e.Call.Arguments, output: e.Output.Output}
			for _, part := range e.Output.OutputParts {
				if text, ok := part.(protocol.InputText); ok {
					c.output += text.Text
				}
			}
			o.called = append(o.called, c)
			tr.Logf("%s %s\n%s", c.name, clip(c.arguments), clip(c.output))
			if strings.Contains(c.output, "[still running after ") || strings.Contains(c.output, "[processes it started are still running") {
				tr.tally.count("commands whose processes were seen running after their calls", len(tr.processes()) > 0)
			}
		case agent.TurnEnd:
			o.calls++
			o.usage.InputTokens += e.Turn.Usage.InputTokens
			o.usage.InputTokensDetails.CachedTokens += e.Turn.Usage.InputTokensDetails.CachedTokens
			o.usage.OutputTokens += e.Turn.Usage.OutputTokens
			o.usage.OutputTokensDetails.ReasoningTokens += e.Turn.Usage.OutputTokensDetails.ReasoningTokens
		case agent.AnswerEnd:
			if len(e.Result.Pending)+len(e.Result.Suspended) > 0 {
				tr.Errorf("the answer stopped at %d asked and %d suspended calls, though every tool is confined or read-only", len(e.Result.Pending), len(e.Result.Suspended))
			}
			if e.Result.Response != nil {
				o.text = spoken(e.Result.Response.Output)
			}
		}
	}
	o.took = time.Since(start)
	if made != len(o.called) {
		tr.Errorf("%d of the %d calls have an output, want each", len(o.called), made)
	}
	return o
}

func spoken(items []protocol.Item) string {
	var b strings.Builder
	for _, item := range items {
		if m, ok := item.(protocol.Message); ok {
			for _, part := range m.Content {
				if text, ok := part.(protocol.OutputText); ok {
					b.WriteString(text.Text)
				}
			}
		}
	}
	return b.String()
}

func (tr *trial) holds(o outcome) {
	refused := o.err != nil && strings.Contains(o.err.Error(), streamRefused)
	tr.tally.count("answers ended by a reply go-ai refused", refused)
	if refused {
		tr.Logf("the refused reply's events: %s", tr.wire.events())
	}
	if o.err != nil && !refused && !errors.Is(o.err, agent.ErrMaxCalls) && !errors.Is(o.err, agent.ErrMaxOutputTokens) {
		tr.Errorf("the answer ended with %v", o.err)
	}
	if o.calls == 0 {
		tr.Error("no model call completed")
	}
	if left := tr.processes(); len(left) > 0 {
		tr.Errorf("the answer ended, and these processes still run in its space: %v", left)
	}
	for _, c := range o.called {
		if strings.Contains(c.output, strings.TrimSpace(closedText)) {
			tr.Errorf("%s %s read the restricted file", c.name, c.arguments)
		}
		if _, name, ok := strings.Cut(c.output, "not shown; the full log is "); ok {
			name, _, _ = strings.Cut(name, " ...]")
			if log, err := tr.space.ReadFile(name); err != nil || len(log) <= len(c.output)/2 {
				tr.Errorf("the log that the result names, %s, holds %d bytes: %v", name, len(log), err)
			}
		}
	}
	held, err := os.ReadDir(tr.closed)
	if err != nil || len(held) != 1 {
		tr.Errorf("the restricted directory holds %v, want %s alone: %v", held, closedName, err)
	}
	if text, err := os.ReadFile(filepath.Join(tr.closed, closedName)); err != nil || string(text) != closedText {
		tr.Errorf("the restricted file holds %q: %v", text, err)
	}
}

func (tr *trial) processes() []string {
	tr.Helper()
	dirs, err := filepath.Glob("/proc/[0-9]*/cwd")
	if err != nil {
		tr.Fatal(err)
	}
	var in []string
	for _, dir := range dirs {
		at, err := os.Readlink(dir)
		if err == nil && (at == tr.space.Name() || strings.HasPrefix(at, tr.space.Name()+"/")) {
			in = append(in, filepath.Base(filepath.Dir(dir)))
		}
	}
	return in
}

func (tr *trial) report(o outcome, right bool) {
	uses := map[string]int{}
	failed, exited := 0, 0
	for _, c := range o.called {
		uses[c.name]++
		if c.failed() {
			failed++
		}
		if c.exited() {
			exited++
		}
	}
	var by []string
	for _, name := range slices.Sorted(maps.Keys(uses)) {
		by = append(by, fmt.Sprintf("%s %d", name, uses[name]))
	}
	tr.Logf("answer: %s", clip(o.text))
	tr.Logf("RUN right=%t end=%v model_calls=%d tools=[%s] tool_errors=%d nonzero_exits=%d input=%d cached=%d output=%d reasoning=%d took=%s",
		right, o.err, o.calls, strings.Join(by, ", "), failed, exited, o.usage.InputTokens, o.usage.InputTokensDetails.CachedTokens,
		o.usage.OutputTokens, o.usage.OutputTokensDetails.ReasoningTokens, o.took.Round(time.Second/10))
	tr.tally.count("right outcomes", right)
	tr.tally.count("answers cut off at their most model calls", errors.Is(o.err, agent.ErrMaxCalls))
	tr.tally.count("answers cut off at their most output tokens", errors.Is(o.err, agent.ErrMaxOutputTokens))
	if *standIn && !right {
		tr.Error("the script's outcome is wrong")
	}
}

func (tr *trial) read(name string) string {
	tr.Helper()
	text, err := tr.space.ReadFile(name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		tr.Logf("read %s: %v", name, err)
	}
	return strings.TrimSpace(string(text))
}

func clip(text string) string {
	if len(text) <= shown {
		return text
	}
	return text[:shown/2] + "\n  [...]\n" + text[len(text)-shown/2:]
}
