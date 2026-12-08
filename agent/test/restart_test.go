package agent_test

import (
	"errors"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"testing"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"
	"github.com/JaimeStill/spike-go-harness/tool"
)

func onDisk(t *testing.T, dir string) store.Streams {
	t.Helper()
	s, err := jsonl.Open(dir)
	if errors.Is(err, errors.ErrUnsupported) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s.Streams()
}

func open(t *testing.T, s session.Sessions, id string) *session.Session {
	t.Helper()
	opened, err := s.Open(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return opened
}

func fetching(client *ai.Client, fetched *[]string) agent.Agent {
	keyed := fetch(fetched, tool.Facts{})
	keyed.Key = "target"
	return agent.Agent{Client: client, Model: "agent", MaxCalls: 4, Trusted: sources(keyed)}
}

func TestResumeInAnotherProcess(t *testing.T) {
	dir, scratch := t.TempDir(), t.TempDir()
	streams := onDisk(t, dir)
	url, reqs := endpoint(t, toolReply(t, call{"c1", "fetch", `{"target":"a"}`}), textReply(t, "Done."))
	cmd := exec.CommandContext(t.Context(), os.Args[0], url, dir, scratch)
	cmd.Env = append(os.Environ(), childEnv+"=1", "GORACE=atexit_sleep_ms=0")
	cmd.Stderr = os.Stderr
	id, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs()) != 1 {
		t.Fatalf("the other process made %d model calls, want 1", len(reqs()))
	}
	in := agent.Answer{Session: open(t, session.Sessions{Streams: streams, ScratchDir: scratch}, string(id))}
	var fetched []string
	r := answered(t, fetching(dial(t, url, nil), &fetched).Resume(t.Context(), in, []agent.Decision{{CallID: "c1", Approve: true}}))
	if r.result.Response.OutputText() != "Done." || !slices.Equal(fetched, []string{`{"target":"a"}`}) {
		t.Errorf("answer %q after fetches %q, want Done. after the approved one", r.result.Response.OutputText(), fetched)
	}
	if len(reqs()) != 2 {
		t.Fatalf("model calls = %d, want 2", len(reqs()))
	}
	var roles []string
	for _, m := range reqs()[1].Messages {
		roles = append(roles, m.Role)
	}
	if !slices.Equal(roles, []string{"user", "assistant", "tool"}) || lastText(reqs()[1]) != "fetched" {
		t.Errorf("the resumed request has %q, want the other process's question and call, then the output", roles)
	}
}

func TestAnAlwaysApprovalOutlivesARestart(t *testing.T) {
	const scope = "rules/project"
	dir, scratch := t.TempDir(), t.TempDir()
	client, reqs := serve(t,
		toolReply(t, call{"c1", "fetch", `{"target":"a"}`}),
		toolReply(t, call{"c2", "fetch", `{"target":"a"}`}),
		toolReply(t, call{"c3", "fetch", `{"target":"b"}`}),
	)
	var fetched []string
	start := func() (agent.Agent, session.Sessions, policy.StoredRules) {
		streams := onDisk(t, dir)
		rules := policy.StoredRules{Streams: streams, Scopes: []string{scope}}
		a := fetching(client, &fetched)
		a.Policy = rules
		return a, session.Sessions{Streams: streams, ScratchDir: scratch}, rules
	}
	a, sessions, _ := start()
	created := create(t, sessions)
	stopped := answered(t, a.Run(t.Context(), agent.Answer{Session: created, Input: []protocol.Item{user("hi")}}))
	if len(stopped.result.Pending) != 1 || len(fetched) != 0 {
		t.Fatalf("pending %+v after %d fetches, want c1 asked", stopped.result.Pending, len(fetched))
	}

	a, sessions, rules := start()
	reopened := open(t, sessions, created.ID())
	waiting := reopened.Waiting()
	if !reflect.DeepEqual(waiting.Pending, stopped.result.Pending) || waiting.Pending[0].Always == nil {
		t.Fatalf("reopened, the session waits on %+v, want %+v with its always rule", waiting.Pending, stopped.result.Pending)
	}
	if _, err := rules.Add(t.Context(), scope, *waiting.Pending[0].Always); err != nil {
		t.Fatal(err)
	}
	r := answered(t, a.Resume(t.Context(), agent.Answer{Session: reopened}, []agent.Decision{{CallID: "c1", Approve: true}}))
	if want := []string{`{"target":"a"}`, `{"target":"a"}`}; !slices.Equal(fetched, want) || len(reqs()) != 3 {
		t.Errorf("fetch ran with %q over %d model calls, want %q over 3", fetched, len(reqs()), want)
	}
	if len(r.result.Pending) != 1 || r.result.Pending[0].Call.CallID != "c3" {
		t.Errorf("pending = %+v, want c3, whose target no rule allows", r.result.Pending)
	}
}
