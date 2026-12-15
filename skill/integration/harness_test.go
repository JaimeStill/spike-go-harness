//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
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
	"github.com/standards-lab/go-ai/format/responses"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/internal/live"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/skill"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	sessions     = 5
	maxCalls     = 14
	shown        = 1500
	instructions = "You help the people of a small company through your tools. Relative paths are in your space. Be brief."

	skillPin       = "skill/"
	reloadPrefix   = "reload_"
	failurePrefix  = `{"error":`
	streamRefused  = "ai: generate stream: responses: stream: "
	replyIsRefused = "go-ai refused the model's reply"
)

var agentResponses = responses.New(responses.Options{
	RefusedEfforts:      []protocol.ReasoningEffort{protocol.ReasoningEffortNone, protocol.ReasoningEffortXHigh},
	NoAllowedTools:      true,
	ResendReasoningText: true,
})

type verdict string

const (
	hit        verdict = "hit"
	miss       verdict = "miss"
	confounded verdict = "confounded"
	noResult   verdict = "no result"
)

type finding struct {
	verdict verdict
	why     string
}

func missed(format string, a ...any) finding { return finding{miss, fmt.Sprintf(format, a...)} }

type setting struct {
	sources    []skill.Named
	compaction compact.Settings
	effort     protocol.ReasoningEffort
	script     func(seen) move
	converse   func(s *sitting) finding
}

type sitting struct {
	*testing.T
	setting
	client  *ai.Client
	wire    *wire
	library *skill.Library
	session *session.Session
	cache   string
	models  map[string]bool
	told    string
	waiting []sent
	stopped *finding
}

type sent struct{ text, skill string }

type called struct {
	name, arguments, output string
}

func (c called) failed() bool { return strings.HasPrefix(c.output, failurePrefix) }

type reply struct {
	text   string
	called []called
}

func play(t *testing.T, scenario string, prepare func(t *testing.T, n int) setting) {
	t.Helper()
	base, token := os.Getenv(live.Agent.Variable()), os.Getenv(live.TokenVariable)
	if !*standIn && base == "" {
		t.Skipf("%s is unset: set it to the agent alias's base URL, ending in /v1", live.Agent.Variable())
	}
	if !*standIn && token == "" {
		t.Skipf("%s is unset: run `mise run integration skill`, which is granted it from fnox.toml, or export a gateway key", live.TokenVariable)
	}
	first, last := 1, sessions
	if *pilot {
		scenario += "-pilot"
		first, last = 0, 0
	}
	verdicts := map[verdict]int{}
	for n := first; n <= last; n++ {
		t.Run(fmt.Sprintf("session%d", n), func(t *testing.T) {
			set := prepare(t, n)
			base, token := base, token
			if *standIn {
				base, token = serve(t, set.script), standInToken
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
			s := &sitting{T: t, setting: set, client: client, wire: w, cache: filepath.Join(t.TempDir(), "skills"), models: map[string]bool{}}
			s.library, err = skill.New(program, set.sources, skill.Options{
				Cache: s.cache,
				Report: func(_ context.Context, r skill.Report) {
					t.Errorf("the library reported %s:%s: %v", r.Source, r.Skill, r.Err)
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if s.session, err = newSession(t.Context()); err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			defer s.reportRequests(call, start)
			found := set.converse(s)
			if s.stopped != nil {
				found = *s.stopped
			}
			verdicts[found.verdict]++
			t.Logf("SESSION %s %d: %s: %s (harness fault: %t)", scenario, n, found.verdict, found.why, t.Failed())
			if *standIn && found.verdict != hit {
				t.Error("the script's session isn't a hit")
			}
		})
	}
	for _, v := range []verdict{hit, miss, confounded, noResult} {
		t.Logf("TOTAL %s: %s: %d of %d", scenario, v, verdicts[v], last-first+1)
	}
}

func (s *sitting) ask(prompt string) reply { return s.send(sent{text: prompt}) }

func (s *sitting) send(first sent) reply {
	s.Helper()
	s.Logf("ASKED: %s%s", clip(first.text), first.with())
	if s.stopped != nil {
		s.Log("not sent, since the session has stopped")
		return reply{}
	}
	r, err := s.run(first)
	if err != nil && strings.Contains(err.Error(), streamRefused) {
		s.Logf("%s, so the answer is run again: %v\n%s", replyIsRefused, err, s.wire.reply())
		again, aerr := s.run()
		r.text, r.called, err = again.text, append(r.called, again.called...), aerr
	}
	switch {
	case err == nil:
	case strings.Contains(err.Error(), streamRefused):
		s.stopped = &finding{noResult, replyIsRefused + " twice"}
	case errors.Is(err, agent.ErrMaxCalls), errors.Is(err, agent.ErrMaxOutputTokens):
		s.stopped = &finding{miss, fmt.Sprintf("an answer was cut off: %v", err)}
	default:
		s.Fatalf("the answer ended with %v", err)
	}
	s.Logf("ANSWERED: %s", r.text)
	return r
}

func (m sent) with() string {
	if m.skill == "" {
		return ""
	}
	return " [with the skill " + m.skill + "]"
}

func join(ctx context.Context, skills *skill.Answer, messages []sent) (hook.Added, error) {
	var joined hook.Added
	for _, m := range messages {
		message := protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: m.text}}}
		added := hook.Added{Items: []protocol.Item{message}}
		if m.skill != "" {
			var err error
			if added, err = skills.Choose(ctx, m.skill, message); err != nil {
				return hook.Added{}, err
			}
		}
		for _, p := range added.Pins {
			p.Item += len(joined.Items)
			joined.Pins = append(joined.Pins, p)
		}
		joined.Items = append(joined.Items, added.Items...)
	}
	return joined, nil
}

func (s *sitting) queued(skills *skill.Answer) hook.Hooks {
	return hook.Hooks{BeforeModel: func(ctx context.Context, call int, _ *protocol.Request) (hook.Added, error) {
		if call == 1 || len(s.waiting) == 0 {
			return hook.Added{}, nil
		}
		messages := s.waiting
		s.waiting = nil
		for _, m := range messages {
			s.Logf("JOINED ahead of model call %d: %s%s", call, m.text, m.with())
		}
		return join(ctx, skills, messages)
	}}
}

func (s *sitting) run(messages ...sent) (reply, error) {
	s.Helper()
	skills, err := s.library.Answer(s.Context(), s.session, nil)
	if err != nil {
		s.Fatal(err)
	}
	for _, r := range skills.Reports {
		s.Errorf("the library reported %s:%s: %v", r.Source, r.Skill, r.Err)
	}
	s.told = skills.Instructions
	input, err := join(s.Context(), skills, messages)
	if err != nil {
		s.Fatal(err)
	}
	a := agent.Agent{
		Client: s.client, Model: string(live.Agent), Instructions: instructions + "\n\n" + skills.Instructions,
		Reasoning: protocol.ReasoningParam{Effort: s.effort}, Compaction: s.compaction,
		MaxOutputTokens: live.MaxOutputTokens, MaxCalls: maxCalls, MaxRepeats: 1,
		Trusted: []tool.Source{tools, skills.Tools}, Hooks: []hook.Hooks{s.queued(skills), skills.Hooks},
	}
	var r reply
	made := 0
	for e, err := range a.Run(s.Context(), agent.Answer{Session: s.session, Input: input.Items, Pins: input.Pins}) {
		if err != nil {
			return r, err
		}
		switch e := e.(type) {
		case agent.Repeat:
			s.Logf("model call %d is repeated: %v", e.Call, e.Cause)
		case agent.SummaryFailed:
			s.Logf("call %d: the summary failed: %v", e.Call, e.Cause)
		case agent.Compacted:
			s.Logf("compacted by %s: %d tokens before, %d after", e.Layer, e.Before, e.After)
		case agent.ToolCall:
			made++
		case agent.ToolResult:
			c := called{e.Call.Name, e.Call.Arguments, e.Output.Output + textOf(e.Output.OutputParts)}
			r.called = append(r.called, c)
			s.Logf("CALLED %s %s\n%s", c.name, clip(c.arguments), clip(c.output))
			if c.name == "skill_load" && c.failed() && strings.Contains(c.output, "can't load") {
				s.Errorf("a skill in the catalog can't be loaded: %s", c.output)
			}
		case agent.TurnEnd:
			s.models[e.Turn.Model] = true
		case agent.AnswerEnd:
			if len(e.Result.Pending)+len(e.Result.Suspended) > 0 {
				s.Errorf("the answer stopped at %d asked and %d suspended calls, though every tool is confined or read-only", len(e.Result.Pending), len(e.Result.Suspended))
			}
			if e.Result.Response != nil {
				r.text = e.Result.Response.OutputText()
			}
		}
	}
	if made != len(r.called) {
		s.Errorf("%d of the %d calls have an output, want each", len(r.called), made)
	}
	return r, nil
}

func (s *sitting) loaded() []string {
	var names []string
	for _, key := range slices.Sorted(maps.Keys(session.Keyed(s.session.Branch()))) {
		if name, ok := strings.CutPrefix(key, skillPin); ok {
			names = append(names, name)
		}
	}
	return names
}

func (s *sitting) reloads() []string {
	var outputs []string
	for _, e := range s.session.Branch() {
		item, _ := e.Data.(session.Item)
		if out, ok := item.Item.(protocol.FunctionCallOutput); ok && strings.HasPrefix(out.CallID, reloadPrefix) {
			outputs = append(outputs, out.Output+textOf(out.OutputParts))
		}
	}
	return outputs
}

func (s *sitting) reportRequests(call live.Call, since time.Time) {
	s.Helper()
	records, err := requests.Records()
	if err != nil {
		s.Fatal(err)
	}
	sent := 0
	var tokens live.Tokens
	statuses := map[int]int{}
	for _, r := range records {
		if r.Scenario != call.Scenario || r.Run != call.Run || r.Time.Before(since) {
			continue
		}
		sent++
		statuses[r.Status]++
		if r.Tokens != nil {
			tokens.Input += r.Tokens.Input
			tokens.Cached += r.Tokens.Cached
			tokens.Output += r.Tokens.Output
			tokens.Reasoning += r.Tokens.Reasoning
		}
	}
	s.Logf("REQUESTS %s: %d sent, by status %v; tokens: %d input (%d cached), %d output (%d reasoning); models reported: %v; took %s",
		call.Alias, sent, statuses, tokens.Input, tokens.Cached, tokens.Output, tokens.Reasoning,
		slices.Sorted(maps.Keys(s.models)), time.Since(since).Round(time.Second/10))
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

var typography = strings.NewReplacer("‐", "-", "‑", "-", "‒", "-", "–", "-",
	" ", " ", " ", " ", " ", " ", "’", "'", "*", "", "`", "")

func holds(text, want string) bool {
	plain := func(s string) string { return strings.ToLower(typography.Replace(s)) }
	return strings.Contains(plain(text), plain(want))
}

func clip(text string) string {
	if len(text) <= shown {
		return text
	}
	return text[:shown/2] + "\n  [...]\n" + text[len(text)-shown/2:]
}
