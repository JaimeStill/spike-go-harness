package agent_test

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
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/internal/jsonltest"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	killedReruns = 2
	childBound   = 30 * time.Second

	inModelCall  = "in a model call"
	betweenTurns = "between turns"

	reached = "reached its point"
	stopped = "stopped"
	refuses = "refused while a call waits"
	killed  = "signal: killed"
)

type answering struct {
	URL, Scratch, Runs, Session string

	Process int
	Input   string
	Hold    string
	Approve []string
}

func childAnswer(s *jsonl.Store, args []string) error {
	var a answering
	if err := json.Unmarshal([]byte(args[0]), &a); err != nil {
		return err
	}
	ctx := context.Background()
	client, err := ai.New(a.URL, &http.Client{}, completions.New(completions.Options{}), ai.Options{})
	if err != nil {
		return err
	}
	opened, err := session.Sessions{Streams: s.Streams(), ScratchDir: a.Scratch}.Open(ctx, a.Session)
	if err != nil {
		return err
	}
	in := agent.Answer{Session: opened}
	if a.Input != "" {
		in.Input = []protocol.Item{user(a.Input)}
	}
	answerer := a.agent(client)
	events := answerer.Run(ctx, in)
	if len(a.Approve) > 0 {
		var decisions []agent.Decision
		for _, c := range opened.Unanswered() {
			if slices.Contains(a.Approve, c.Call.CallID) {
				decisions = append(decisions, agent.Decision{Entry: c.Entry, Approve: true})
			}
		}
		events = answerer.Resume(ctx, in, decisions)
	}
	for e, err := range events {
		if errors.Is(err, agent.ErrPending) {
			fmt.Println(refuses)
			return nil
		}
		if err != nil {
			return err
		}
		switch e := e.(type) {
		case agent.ModelEvent:
			if _, ok := e.Event.(protocol.OutputTextDelta); ok {
				a.reach(inModelCall)
			}
		case agent.TurnEnd:
			a.reach(betweenTurns)
		case agent.AnswerEnd:
			if len(e.Result.Pending)+len(e.Result.Suspended) > 0 {
				fmt.Println(stopped)
			} else {
				fmt.Println(e.Result.Response.OutputText())
			}
		}
	}
	return nil
}

func (a answering) agent(client *ai.Client) agent.Agent {
	safe := tool.Facts{ReplaySafe: true}
	return agent.Agent{
		Client: client, Model: "agent", MaxCalls: 4, MaxReruns: killedReruns,
		Trusted: sources(
			a.tool("look", tool.Facts{}, nil),
			a.tool("safe", safe, nil),
			a.tool("unsafe", tool.Facts{}, nil),
			a.tool("asked-safe", safe, nil),
			a.tool("asked-unsafe", tool.Facts{}, nil),
			a.tool("suspend", tool.Facts{}, func() error {
				if a.Process == 1 {
					return tool.ErrSuspend
				}
				return nil
			}),
			a.tool("lethal", safe, killSelf),
			a.kept(),
		),
		Policy: policy.Func(func(_ context.Context, c policy.Call) (policy.Effect, error) {
			if strings.HasPrefix(c.Tool, "asked-") {
				return policy.Ask, nil
			}
			return policy.Allow, nil
		}),
	}
}

func (a answering) tool(name string, facts tool.Facts, then func() error) tool.Tool {
	return tool.Tool{
		Name: name, Facts: facts,
		Normalize: func(context.Context, jsontext.Value) (jsontext.Value, error) {
			return fmt.Appendf(nil, `{"normalized_by":%d}`, a.Process), nil
		},
		Run: func(_ context.Context, c tool.Call) (tool.Result, error) {
			if err := a.record(name, c); err != nil {
				panic(err)
			}
			a.reach(name)
			if then != nil {
				if err := then(); err != nil {
					return tool.Result{}, err
				}
			}
			return tool.Text(fmt.Sprintf("%s by %d", name, a.Process)), nil
		},
	}
}

func (a answering) kept() tool.Tool {
	kept, collected := a.tool("kept", tool.Facts{}, nil), a.tool("collect", tool.Facts{}, nil)
	kept.Collect = collected.Run
	return kept
}

func (a answering) record(name string, c tool.Call) error {
	f, err := os.OpenFile(a.Runs, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "%d %s %s %s %s\n", a.Process, name, c.ID, c.Arguments, c.RunKey)
	return errors.Join(err, f.Close())
}

func (a answering) reach(point string) {
	if a.Hold != point {
		return
	}
	fmt.Println(reached)
	_, _ = io.Copy(io.Discard, os.Stdin)
	fmt.Fprintln(os.Stderr, "the test went away before it killed this process")
	os.Exit(1)
}

func killSelf() error {
	self, err := os.FindProcess(os.Getpid())
	if err == nil {
		err = self.Kill()
	}
	if err != nil {
		panic(err)
	}
	select {}
}

func runChild(t *testing.T, dir string, a answering) (printed, ended string) {
	t.Helper()
	encoded, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	cmd := jsonltest.Command(t, "answer", dir, string(encoded))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stdin.Close() }()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	bound := time.AfterFunc(childBound, func() { _ = cmd.Process.Kill() })
	var out bytes.Buffer
	for b := make([]byte, 256); err == nil; {
		var n int
		n, err = stdout.Read(b)
		out.Write(b[:n])
		if a.Hold != "" && strings.HasSuffix(out.String(), reached+"\n") {
			_ = cmd.Process.Kill()
		}
	}
	err = cmd.Wait()
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("process %d ended with %v, and printed:\n%s%s", a.Process, err, out.String(), stderr.String())
		}
	})
	if !bound.Stop() {
		t.Fatalf("process %d was still running after %v", a.Process, childBound)
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return strings.TrimSuffix(out.String(), "\n"), cmd.ProcessState.String()
}

func runsIn(t *testing.T, file string) []string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var runs, keys []string
	for line := range strings.Lines(string(b)) {
		fields := strings.Split(strings.TrimSuffix(line, "\n"), " ")
		key := fields[len(fields)-1]
		if key == "" {
			t.Errorf("a run has no key: %q", line)
		}
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
		fields[len(fields)-1] = fmt.Sprintf("key%d", slices.Index(keys, key)+1)
		runs = append(runs, strings.Join(fields, " "))
	}
	return runs
}

func sentMessages(t *testing.T, reqs []aitest.ChatRequest) [][]string {
	t.Helper()
	var all [][]string
	for _, req := range reqs {
		var sent []string
		for i, m := range wireMessages(t, req) {
			sent = append(sent, strings.Join(strings.Fields(m.Role+" "+m.ToolCallID+" "+req.Messages[i].Text), " "))
		}
		all = append(all, sent)
	}
	return all
}

func beginsIn(s *session.Session) int {
	begins := 0
	for _, e := range s.Branch() {
		if _, ok := e.Data.(session.Begin); ok {
			begins++
		}
	}
	return begins
}

type processStep struct {
	hold       string
	approve    []string
	prints     string
	ends       string
	unfinished bool
	untraced   bool
	open       []string
	sent       [][]string
}

func TestAKilledProcessIsContinuedByAnother(t *testing.T) {
	const done, finished = "Done.", "exit status 0"
	asks := []string{"user hi"}
	then := func(more ...string) []string { return append([]string{"user hi", "assistant"}, more...) }
	interruptedCall := func(id string) string { return "tool " + id + " " + interrupted }
	deadly := processStep{ends: killed, unfinished: true, open: []string{"c1 lethal cut off"}}
	deadlyFirst := deadly
	deadlyFirst.sent = [][]string{asks}
	half := textReply(t, "Lost.")
	half.Hold, half.HoldAfter = &aitest.Gate{}, 2

	cases := map[string]struct {
		replies []aitest.Reply
		steps   []processStep
		runs    []string
	}{
		"in the first model call": {
			replies: []aitest.Reply{half, textReply(t, done)},
			steps: []processStep{
				{hold: inModelCall, prints: reached, ends: killed, unfinished: true, sent: [][]string{asks}},
				{prints: done, ends: finished, sent: [][]string{asks}},
			},
		},
		"in a model call that had no new input, twice": {
			replies: []aitest.Reply{textReply(t, "First."), half, half, textReply(t, done)},
			steps: []processStep{
				{prints: "First.", ends: finished, sent: [][]string{asks}},
				{hold: inModelCall, prints: reached, ends: killed, unfinished: true, sent: [][]string{{"user hi", "assistant First."}}},
				{hold: inModelCall, prints: reached, ends: killed, unfinished: true, sent: [][]string{{"user hi", "assistant First."}}},
				{prints: done, ends: finished, sent: [][]string{{"user hi", "assistant First."}}},
			},
		},
		"in a replay-safe tool after another's output": {
			replies: []aitest.Reply{toolReply(t, call{"c1", "look", `{}`}, call{"c2", "safe", `{}`}, call{"c3", "look", `{}`}), textReply(t, done)},
			steps: []processStep{
				{hold: "safe", prints: reached, ends: killed, unfinished: true, open: []string{"c2 safe cut off", "c3 look never started"}, sent: [][]string{asks}},
				{prints: done, ends: finished, sent: [][]string{then("tool c1 look by 1", "tool c2 safe by 2", "tool c3 look by 2")}},
			},
			runs: []string{
				`1 look c1 {"normalized_by":1} key1`,
				`1 safe c2 {"normalized_by":1} key2`,
				`2 safe c2 {"normalized_by":1} key2`,
				`2 look c3 {"normalized_by":2} key3`,
			},
		},
		"in a tool that isn't replay-safe after another's output": {
			replies: []aitest.Reply{toolReply(t, call{"c1", "look", `{}`}, call{"c2", "unsafe", `{}`}, call{"c3", "look", `{}`}), textReply(t, done)},
			steps: []processStep{
				{hold: "unsafe", prints: reached, ends: killed, unfinished: true, open: []string{"c2 unsafe cut off", "c3 look never started"}, sent: [][]string{asks}},
				{prints: done, ends: finished, sent: [][]string{then("tool c1 look by 1", interruptedCall("c2"), "tool c3 look by 2")}},
			},
			runs: []string{
				`1 look c1 {"normalized_by":1} key1`,
				`1 unsafe c2 {"normalized_by":1} key2`,
				`2 look c3 {"normalized_by":2} key3`,
			},
		},
		"in a tool whose result is collected, and twice as it is": {
			replies: []aitest.Reply{toolReply(t, call{"c1", "look", `{}`}, call{"c2", "kept", `{}`}, call{"c3", "look", `{}`}), textReply(t, done)},
			steps: []processStep{
				{hold: "kept", prints: reached, ends: killed, unfinished: true, open: []string{"c2 kept cut off", "c3 look never started"}, sent: [][]string{asks}},
				{hold: "collect", prints: reached, ends: killed, unfinished: true, open: []string{"c2 kept cut off", "c3 look never started"}, untraced: true},
				{hold: "collect", prints: reached, ends: killed, unfinished: true, open: []string{"c2 kept cut off", "c3 look never started"}, untraced: true},
				{prints: done, ends: finished, sent: [][]string{then("tool c1 look by 1", "tool c2 collect by 4", "tool c3 look by 4")}},
			},
			runs: []string{
				`1 look c1 {"normalized_by":1} key1`,
				`1 kept c2 {"normalized_by":1} key2`,
				`2 collect c2 {"normalized_by":1} key2`,
				`3 collect c2 {"normalized_by":1} key2`,
				`4 collect c2 {"normalized_by":1} key2`,
				`4 look c3 {"normalized_by":4} key3`,
			},
		},
		"in an approved call that is replay-safe": {
			replies: []aitest.Reply{toolReply(t, call{"c1", "look", `{}`}, call{"c2", "asked-safe", `{}`}), textReply(t, done)},
			steps: []processStep{
				{prints: stopped, ends: finished, open: []string{"c2 asked-safe waiting"}, sent: [][]string{asks}},
				{approve: []string{"c2"}, hold: "asked-safe", prints: reached, ends: killed, unfinished: true, open: []string{"c2 asked-safe cut off"}},
				{prints: done, ends: finished, sent: [][]string{then("tool c1 look by 1", "tool c2 asked-safe by 3")}},
			},
			runs: []string{
				`1 look c1 {"normalized_by":1} key1`,
				`2 asked-safe c2 {"normalized_by":1} key2`,
				`3 asked-safe c2 {"normalized_by":1} key2`,
			},
		},
		"in an approved call that isn't replay-safe": {
			replies: []aitest.Reply{toolReply(t, call{"c1", "look", `{}`}, call{"c2", "asked-unsafe", `{}`}), textReply(t, done)},
			steps: []processStep{
				{prints: stopped, ends: finished, open: []string{"c2 asked-unsafe waiting"}, sent: [][]string{asks}},
				{approve: []string{"c2"}, hold: "asked-unsafe", prints: reached, ends: killed, unfinished: true, open: []string{"c2 asked-unsafe cut off"}},
				{prints: done, ends: finished, sent: [][]string{then("tool c1 look by 1", interruptedCall("c2"))}},
			},
			runs: []string{
				`1 look c1 {"normalized_by":1} key1`,
				`2 asked-unsafe c2 {"normalized_by":1} key2`,
			},
		},
		"beside a suspended call": {
			replies: []aitest.Reply{toolReply(t, call{"c1", "suspend", `{}`}, call{"c2", "look", `{}`}, call{"c3", "safe", `{}`}), textReply(t, done)},
			steps: []processStep{
				{hold: "safe", prints: reached, ends: killed, unfinished: true, open: []string{"c1 suspend waiting", "c3 safe cut off"}, sent: [][]string{asks}},
				{prints: refuses, ends: finished, unfinished: true, open: []string{"c1 suspend waiting", "c3 safe cut off"}},
				{approve: []string{"c1"}, prints: done, ends: finished, sent: [][]string{then("tool c2 look by 1", "tool c1 suspend by 3", "tool c3 safe by 3")}},
			},
			runs: []string{
				`1 suspend c1 {"normalized_by":1} key1`,
				`1 look c2 {"normalized_by":1} key2`,
				`1 safe c3 {"normalized_by":1} key3`,
				`3 suspend c1 {"normalized_by":1} key4`,
				`3 safe c3 {"normalized_by":1} key3`,
			},
		},
		"between turns": {
			replies: []aitest.Reply{toolReply(t, call{"c1", "look", `{}`}, call{"c2", "safe", `{}`}), textReply(t, done)},
			steps: []processStep{
				{hold: betweenTurns, prints: reached, ends: killed, unfinished: true, sent: [][]string{asks}},
				{prints: done, ends: finished, sent: [][]string{then("tool c1 look by 1", "tool c2 safe by 1")}},
			},
			runs: []string{
				`1 look c1 {"normalized_by":1} key1`,
				`1 safe c2 {"normalized_by":1} key2`,
			},
		},
		"in a tool that kills every process that runs it": {
			replies: []aitest.Reply{toolReply(t, call{"c1", "lethal", `{}`}), textReply(t, done)},
			steps: append(append([]processStep{deadlyFirst}, slices.Repeat([]processStep{deadly}, killedReruns)...),
				processStep{prints: done, ends: finished, sent: [][]string{then("tool c1 " + interruptedTimes(killedReruns+1))}}),
			runs: []string{
				`1 lethal c1 {"normalized_by":1} key1`,
				`2 lethal c1 {"normalized_by":1} key1`,
				`3 lethal c1 {"normalized_by":1} key1`,
			},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir, scratch := t.TempDir(), t.TempDir()
			sessions := session.Sessions{Streams: jsonltest.Open(t, dir).Streams(), ScratchDir: scratch}
			url, reqs := endpoint(t, c.replies...)
			a := answering{URL: url, Scratch: scratch, Runs: filepath.Join(t.TempDir(), "runs"), Session: create(t, sessions).ID(), Input: "hi"}
			begins := 0
			for i, step := range c.steps {
				before := len(reqs())
				a.Process, a.Hold, a.Approve = i+1, step.hold, step.approve
				printed, ended := runChild(t, dir, a)
				if printed != step.prints || ended != step.ends {
					t.Fatalf("process %d printed %q and ended with %s, want %q and %s", a.Process, printed, ended, step.prints, step.ends)
				}
				left := open(t, sessions, a.Session)
				var calls []string
				for _, call := range left.Unanswered() {
					calls = append(calls, fmt.Sprintf("%s %s %s", call.Call.CallID, call.Call.Name, call.State))
				}
				if left.Unfinished() != step.unfinished || !slices.Equal(calls, step.open) {
					t.Errorf("process %d left the session unfinished %v with the open calls %q, want %v and %q", a.Process, left.Unfinished(), calls, step.unfinished, step.open)
				}
				if step.prints != refuses && !step.untraced {
					begins++
				}
				if got := beginsIn(left); got != begins {
					t.Errorf("process %d left %d Begins, want %d, one for each answer so far", a.Process, got, begins)
				}
				if sent := sentMessages(t, reqs()[before:]); !reflect.DeepEqual(sent, step.sent) {
					t.Errorf("process %d sent the model %q, want %q", a.Process, sent, step.sent)
				}
				a.Input = ""
			}
			if runs := runsIn(t, a.Runs); !slices.Equal(runs, c.runs) {
				t.Errorf("the tools ran as\n%s\nwant\n%s", strings.Join(runs, "\n"), strings.Join(c.runs, "\n"))
			}
		})
	}
}
