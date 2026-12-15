//go:build integration

package integration_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/internal/live"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/memory"
)

const (
	switchScenario = "switch-reasoning"
	switchRuns     = 2
	switchFrontier = 4

	firstQuestion = "How many whole numbers from 1 to 100 are divisible by 3 or by 5, but not by both? Answer in one sentence."
	nextQuestion  = "And from 1 to 200?"
	nextAnswer    = "80"
)

func TestSwitchedReasoning(t *testing.T) {
	for _, d := range []struct {
		name        string
		first, next target
	}{
		{"agent-to-frontier", agentCompletions, frontierCompletions},
		{"frontier-to-agent", frontierResponses, agentResponses},
	} {
		t.Run(d.name, func(t *testing.T) {
			for _, variable := range []string{live.Agent.Variable(), live.Frontier.Variable(), live.TokenVariable} {
				if os.Getenv(variable) == "" {
					t.Skipf("%s is unset: a switch needs both aliases' base URLs and the gateway's key", variable)
				}
			}
			for i := 1; i <= switchRuns; i++ {
				if !t.Run(fmt.Sprintf("run%d", i), func(t *testing.T) { switchOver(t, d.first, d.next, i) }) {
					t.Logf("stopped after run %d: what failed is recorded, and each request to frontier spends credit", i)
					break
				}
			}
		})
	}
}

func switchOver(t *testing.T, first, next target, run int) {
	t.Helper()
	if spent := switchesSpent(t); spent >= switchFrontier {
		t.Skipf("the reasoning check has sent frontier %d requests, its most", spent)
	}
	asked, err := session.Sessions{Streams: &memory.Streams{}, ScratchDir: t.TempDir()}.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	before := say(t, asked, first, run, firstQuestion)
	returned, pieces := returnedReasoning(t, first, asked, before)
	if pieces == 0 {
		t.Fatalf("%s returned no reasoning, so there is none to send %s", first.alias, next.alias)
	}
	after := say(t, asked, next, run, nextQuestion)
	sent := sentReasoningOf(t, after)
	if len(sent) != pieces {
		t.Errorf("%s was sent %d pieces of reasoning, want the %d that %s returned", next.alias, len(sent), pieces, first.alias)
	}
	for _, reasoning := range sent {
		if !returned[reasoning] {
			t.Errorf("%s was sent %d bytes of reasoning that %s didn't return", next.alias, len(reasoning), first.alias)
		}
	}
	t.Logf("%s was sent %d pieces of %s's reasoning, over %s; its answer is right: %t",
		next.alias, len(sent), first.alias, next.name, strings.Contains(spokenIn(asked), nextAnswer))
}

func say(t *testing.T, asked *session.Session, on target, run int, prompt string) *exchange {
	t.Helper()
	wire := &capture{base: http.DefaultTransport}
	call := live.Call{Alias: on.alias, Format: on.format, Scenario: switchScenario, Run: run}
	client, err := ai.New(os.Getenv(on.alias.Variable()), &http.Client{Transport: requests.Transport(wire, call)}, on.format, ai.Options{
		Token:             func(context.Context) (string, error) { return os.Getenv(live.TokenVariable), nil },
		StreamIdleTimeout: on.alias.IdleTimeout(),
	})
	if err != nil {
		t.Fatal(err)
	}
	a := agent.Agent{
		Client: client, Model: string(on.alias), MaxCalls: 1, MaxOutputTokens: live.MaxOutputTokens,
		Reasoning: protocol.ReasoningParam{Effort: protocol.ReasoningEffortMedium},
	}
	question := protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: prompt}}}
	var usage protocol.Usage
	model := ""
	var failure error
	for e, err := range a.Run(t.Context(), agent.Answer{Session: asked, Input: []protocol.Item{question}}) {
		if err != nil {
			failure = err
			break
		}
		switch e := e.(type) {
		case agent.TurnEnd:
			usage = e.Turn.Usage
		case agent.AnswerEnd:
			if e.Result.Response != nil {
				model = e.Result.Response.Model
			}
		}
	}
	if refused, ok := errors.AsType[*ai.APIError](failure); ok {
		t.Fatalf("%s refused, over %s, with status %d: %s", on.alias, on.name, refused.Status, refused.Body)
	}
	if failure != nil {
		t.Fatalf("%s failed, over %s: %v", on.alias, on.name, failure)
	}
	t.Logf("%s over %s: status 200 from %s, input=%d output=%d reasoning=%d: %s", on.alias, on.name, model,
		usage.InputTokens, usage.OutputTokens, usage.OutputTokensDetails.ReasoningTokens, spokenIn(asked))
	sent := wire.distinct()
	if len(sent) != 1 {
		t.Fatalf("%s was sent %d requests, want one", on.alias, len(sent))
	}
	return sent[0]
}

func returnedReasoning(t *testing.T, from target, asked *session.Session, x *exchange) (returned map[string]bool, pieces int) {
	t.Helper()
	var text strings.Builder
	for _, item := range asked.Items() {
		if r, ok := item.(protocol.Reasoning); ok {
			pieces++
			for _, part := range r.Content {
				text.WriteString(part.Text)
			}
		}
	}
	if from.alias == live.Frontier {
		returned, err := returnedEncrypted(x.reply.Bytes())
		if err != nil {
			t.Fatalf("read %s's reply: %v", from.alias, err)
		}
		return returned, pieces
	}
	return map[string]bool{text.String(): true}, min(pieces, 1)
}

func sentReasoningOf(t *testing.T, x *exchange) []string {
	t.Helper()
	var body struct {
		Messages []struct {
			Reasoning string `json:"reasoning_content"`
		} `json:"messages"`
		Input []struct {
			Encrypted string `json:"encrypted_content"`
		} `json:"input"`
	}
	if err := json.Unmarshal(x.body, &body); err != nil {
		t.Fatalf("read the request sent: %v", err)
	}
	var sent []string
	for _, m := range body.Messages {
		sent = append(sent, m.Reasoning)
	}
	for _, item := range body.Input {
		sent = append(sent, item.Encrypted)
	}
	return slices.DeleteFunc(sent, func(reasoning string) bool { return reasoning == "" })
}

func spokenIn(s *session.Session) string {
	items := s.Items()
	for _, item := range slices.Backward(items) {
		if m, ok := item.(protocol.Message); ok && m.Role == protocol.RoleAssistant {
			var b strings.Builder
			for _, part := range m.Content {
				if text, ok := part.(protocol.OutputText); ok {
					b.WriteString(text.Text)
				}
			}
			return b.String()
		}
	}
	return ""
}

func switchesSpent(t *testing.T) int {
	t.Helper()
	records, err := requests.Records()
	if err != nil {
		t.Fatal(err)
	}
	spent := 0
	for _, r := range records {
		if r.Alias == live.Frontier && r.Scenario == switchScenario {
			spent++
		}
	}
	return spent
}
