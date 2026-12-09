package toolkit_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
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
	"github.com/JaimeStill/spike-go-harness/task"
	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit"
)

const (
	interrupted = `{"error":"the call was interrupted and may have run"}`
	counted     = "echo ran >>ran; echo $PPID >supervisor.pid; echo $$ >shell.pid; echo one; "
	answered    = "answered"

	atStart   = "once the start is stored"
	atResult  = "once the call has its result"
	atCleanup = "once the cleanups have run"
	atOutput  = "once the output is stored"
	atEnd     = "once the end is stored"
)

type harness struct {
	URL, Session, Input string

	Effect    policy.Effect
	Untrusted bool
	Approve   bool
	MaxReruns int
	MaxCalls  int
	KillAt    string
}

func init() { children["harness"] = runHarness }

func killSelf() {
	_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
	select {}
}

func runHarness(s *jsonl.Store, arguments []string) error {
	var h harness
	if err := json.Unmarshal([]byte(arguments[0]), &h); err != nil {
		return err
	}
	ctx := context.Background()
	client, err := ai.New(h.URL, &http.Client{}, completions.New(completions.Options{}), ai.Options{})
	if err != nil {
		return err
	}
	opened, err := session.Sessions{Streams: s.Streams(), Program: "lab"}.Open(ctx, h.Session)
	if err != nil {
		return err
	}
	kit, err := toolkit.New(toolkit.Permissions{})
	if err != nil {
		return err
	}
	command, err := kit.Command()
	if err != nil {
		return err
	}
	source := []tool.Source{tool.List{h.dying(command)}}
	a := agent.Agent{
		Client: client, Model: "scripted", MaxCalls: max(h.MaxCalls, 1), MaxReruns: h.MaxReruns, Trusted: source,
		Policy: policy.Rules{{Tool: "run_command", Effect: h.Effect}},
	}
	if h.Untrusted {
		a.Trusted, a.Untrusted = nil, source
	}
	a.Trusted = append(a.Trusted, tool.List{{Name: "confirm", Run: func(context.Context, tool.Call) (tool.Result, error) { return tool.Text("confirmed"), nil }}})
	in := agent.Answer{Session: opened}
	if h.Input != "" {
		in.Input = []protocol.Item{protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: h.Input}}}}
	}
	events := a.Run(ctx, in)
	if h.Approve {
		var decisions []agent.Decision
		for _, waits := range opened.Waiting().Pending {
			decisions = append(decisions, agent.Decision{Entry: waits.Entry, Approve: true})
		}
		events = a.Resume(ctx, in, decisions)
	}
	for e, err := range events {
		if err != nil {
			return err
		}
		switch e := e.(type) {
		case agent.Appended:
			h.reach(e.Entries)
		case agent.ToolResult:
			if err := json.MarshalWrite(os.Stdout, textOf(e.Output)); err != nil {
				return err
			}
			fmt.Println()
		}
	}
	fmt.Println(answered)
	return nil
}

func (h harness) reach(entries []session.Entry) {
	for _, e := range entries {
		at := ""
		switch data := e.Data.(type) {
		case session.ToolStart:
			at = atStart
		case session.End:
			at = atEnd
		case session.Item:
			if _, ok := data.Item.(protocol.FunctionCallOutput); ok {
				at = atOutput
			}
		}
		if at != "" && at == h.KillAt {
			killSelf()
		}
	}
}

func (h harness) dying(command tool.Tool) tool.Tool {
	around := func(do func(context.Context, tool.Call) (tool.Result, error)) func(context.Context, tool.Call) (tool.Result, error) {
		return func(ctx context.Context, call tool.Call) (tool.Result, error) {
			res, err := do(ctx, call)
			switch h.KillAt {
			case atResult:
				killSelf()
			case atCleanup:
				record := recordPath(call.Scratch.Name(), call.RunKey)
				return res, errors.Join(err, task.Cleanup(ctx, func() {
					for {
						if _, err := os.Lstat(record); errors.Is(err, os.ErrNotExist) {
							killSelf()
						}
						time.Sleep(time.Millisecond)
					}
				}))
			}
			return res, err
		}
	}
	command.Run, command.Collect = around(command.Run), around(command.Collect)
	return command
}

func recordPath(space, runKey string) string {
	sum := sha256.Sum256([]byte(runKey))
	id := strings.ToLower(base32.StdEncoding.EncodeToString(sum[:])[:20])
	return filepath.Join(filepath.Dir(space), ".runs", filepath.Base(space), id)
}

func textOf(out protocol.FunctionCallOutput) string {
	text := out.Output
	for _, part := range out.OutputParts {
		text += part.(protocol.InputText).Text
	}
	return text
}

type crash struct {
	*fixture
	harness
	store string
}

func crashing(t *testing.T, calls ...step) *crash {
	t.Helper()
	commanding(t, toolkit.Permissions{})
	c := &crash{store: t.TempDir()}
	home := os.Getenv("HOME")
	if !strings.HasPrefix(home, os.TempDir()) {
		t.Fatalf("HOME is %s, not a temporary directory", home)
	}
	c.fixture = setUpIn(t, home, session.Sessions{Streams: jsonltest.Open(t, c.store).Streams(), Program: "lab"}, toolkit.Permissions{})
	e := aitest.Serve(t, aitest.Routes{ChatCompletions: func(_ context.Context, req aitest.ChatRequest) aitest.Reply {
		if req.Arrival > 1 {
			return aitest.RawReply{Frames: []aitest.Frame{
				frame(t, map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "content": "Done."}, "finish_reason": nil}),
				frame(t, map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}), {Data: "[DONE]"},
			}}
		}
		var made []any
		for i, next := range calls {
			raw, err := json.Marshal(next.args)
			if err != nil {
				t.Error(err)
			}
			made = append(made, map[string]any{
				"index": i, "id": fmt.Sprint("c", i+1), "type": "function", "function": map[string]any{"name": next.name, "arguments": string(raw)},
			})
		}
		return aitest.RawReply{Frames: []aitest.Frame{
			frame(t, map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "tool_calls": made}, "finish_reason": nil}),
			frame(t, map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "tool_calls"}), {Data: "[DONE]"},
		}}
	}})
	c.harness = harness{URL: e.URL(), Session: c.session.ID(), Input: "go", Effect: policy.Allow, MaxCalls: 3}
	return c
}

func running(command string, wait int) step {
	return step{"run_command", args{"command": command, "description": "a test", "wait": wait}}
}

type process struct {
	*exec.Cmd
	out    bytes.Buffer
	errors bytes.Buffer
}

func (c *crash) begin(t *testing.T) *process {
	t.Helper()
	encoded, err := json.Marshal(c.harness)
	if err != nil {
		t.Fatal(err)
	}
	p := &process{Cmd: jsonltest.Command(t, "harness", c.store, string(encoded))}
	p.Stdout, p.Stderr = &p.out, &p.errors
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	c.Input = ""
	return p
}

func (p *process) wait(t *testing.T) (killed bool, outputs []string) {
	t.Helper()
	bound := time.AfterFunc(2*patience, func() { _ = p.Process.Kill() })
	_ = p.Wait()
	if !bound.Stop() {
		t.Fatalf("the harness was still running after %v", 2*patience)
	}
	done := false
	for lines := bufio.NewScanner(&p.out); lines.Scan(); {
		var text string
		if done = lines.Text() == answered; done {
			break
		}
		if err := json.Unmarshal(lines.Bytes(), &text); err != nil {
			t.Fatal(err)
		}
		outputs = append(outputs, text)
	}
	status := p.ProcessState.Sys().(syscall.WaitStatus)
	if killed = status.Signaled() && status.Signal() == syscall.SIGKILL; !killed && !done {
		t.Fatalf("the harness ended with %v:\n%s", p.ProcessState, p.errors.String())
	}
	return killed, outputs
}

func (p *process) kill(t *testing.T) {
	t.Helper()
	if err := p.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if killed, outputs := p.wait(t); !killed {
		t.Fatalf("the harness ended before it was killed, with %q", outputs)
	}
}

func (c *crash) dies(t *testing.T, at string) {
	t.Helper()
	c.KillAt = at
	killed, outputs := c.begin(t).wait(t)
	c.KillAt = ""
	if !killed {
		t.Fatalf("the harness didn't die %s, and gave %q", at, outputs)
	}
}

func (c *crash) answers(t *testing.T) []string {
	t.Helper()
	killed, outputs := c.begin(t).wait(t)
	if killed {
		t.Fatal("the harness was killed")
	}
	if c.reopened(t).Unfinished() {
		t.Error("the session is unfinished")
	}
	return outputs
}

func (c *crash) gives(t *testing.T, want ...string) {
	t.Helper()
	if got := c.answers(t); !slices.Equal(got, want) {
		t.Errorf("the next answer gave %q, want %q", got, want)
	}
}

func (c *crash) reopened(t *testing.T) *session.Session {
	t.Helper()
	opened, err := c.sessions.Open(t.Context(), c.Session)
	if err != nil {
		t.Fatal(err)
	}
	return opened
}

func (c *crash) record(t *testing.T) string {
	t.Helper()
	for _, open := range c.reopened(t).Unanswered() {
		if open.State == session.CutOff {
			return recordPath(c.space.Name(), open.RunKey)
		}
	}
	t.Fatal("no call is cut off")
	return ""
}

func (c *crash) endsAlone(t *testing.T, record string) {
	t.Helper()
	const complete = 4
	eventually(t, "the run is complete", func() bool {
		raw, err := os.ReadFile(record)
		return err == nil && len(raw) > 48 && binary.NativeEndian.Uint64(raw[8*complete:]) != 0
	})
}

func (c *crash) cleared(t *testing.T) {
	t.Helper()
	only(t, c.records())
	only(t, c.path(".commands"))
}

func TestACommandIsCollectedAfterItsHarnessIsKilled(t *testing.T) {
	for _, reruns := range []int{0, 3} {
		for _, effect := range []policy.Effect{policy.Allow, policy.Ask} {
			for _, ends := range []string{"as the next answer waits", "before the next answer"} {
				t.Run(fmt.Sprintf("%d reruns, %s, it ends %s", reruns, effect, ends), func(t *testing.T) {
					c := crashing(t, running(counted+untilGo+"echo two; exit 7", 60))
					first := c.begin(t)
					shell := c.process(t, "shell.pid")
					first.kill(t)
					c.Effect, c.MaxReruns = effect, reruns
					record := c.record(t)
					if ends == "before the next answer" {
						put(t, c.path("go"), "")
						c.endsAlone(t, record)
						c.gives(t, "one\ntwo\n[the command ended with exit code 7]")
					} else {
						next := c.begin(t)
						if !alive(shell) {
							t.Error("the command ended with its harness")
						}
						put(t, c.path("go"), "")
						if _, outputs := next.wait(t); !slices.Equal(outputs, []string{"one\ntwo\n[the command ended with exit code 7]"}) {
							t.Errorf("the next answer gave %q", outputs)
						}
					}
					holds(t, c.path("ran"), "ran\n")
					c.cleared(t)
				})
			}
		}
	}
}

func TestWhereverTheHarnessDiesACommandStartsOnce(t *testing.T) {
	const command = "echo ran >>ran; echo one; exit 7"
	const result = "one\n[the command ended with exit code 7]"
	for name, c := range map[string]struct {
		at         string
		maxCalls   int
		plant      []byte
		ran        bool
		want       []string
		unfinished bool
	}{
		"before the record is made":          {at: atStart, want: []string{interrupted}, unfinished: true},
		"as the record is made":              {at: atStart, plant: []byte{}, want: []string{"[how the command ended is unknown, since its supervisor is gone; it may have run, in whole or in part, and may still be running]"}, unfinished: true},
		"before the supervisor starts":       {at: atStart, plant: make([]byte, 4096), want: []string{"[how the command ended is unknown, since its supervisor is gone; it may have run, in whole or in part, and may still be running]"}, unfinished: true},
		"once the call has its result":       {at: atResult, ran: true, want: []string{result}, unfinished: true},
		"once the cleanups removed the file": {at: atCleanup, maxCalls: 1, ran: true, want: []string{interrupted}, unfinished: true},
		"once the output is stored":          {at: atOutput, ran: true, unfinished: true},
		"once the end is stored":             {at: atEnd, maxCalls: 1, ran: true},
	} {
		t.Run(name, func(t *testing.T) {
			k := crashing(t, running(command, 60))
			k.MaxCalls = c.maxCalls
			if c.maxCalls == 0 {
				k.MaxCalls = 3
			}
			k.dies(t, c.at)
			if got := k.reopened(t).Unfinished(); got != c.unfinished {
				t.Errorf("the session is unfinished: %v, want %v", got, c.unfinished)
			}
			if c.plant != nil {
				record := k.record(t)
				if err := os.MkdirAll(filepath.Dir(record), 0o700); err != nil {
					t.Fatal(err)
				}
				put(t, record, string(c.plant))
				put(t, k.path(".commands", filepath.Base(record)+".log"), "")
				if err := os.Chmod(k.path(".commands"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			k.MaxCalls, k.MaxReruns = 3, 5
			k.gives(t, c.want...)
			if c.ran {
				holds(t, k.path("ran"), "ran\n")
			} else {
				gone(t, k.path("ran"))
			}
			k.gives(t)
		})
	}
}

func TestACollectedResultReadsAsTheFirstWould(t *testing.T) {
	for name, command := range map[string]string{
		"nothing":         "true",
		"a failure":       "echo out; exit 3",
		"a signal":        "echo out; kill -TERM $$",
		"long output":     "seq 1 100000; exit 2",
		"invalid text":    `printf 'a\377b\n'`,
		"its own signal9": "kill -KILL $$",
	} {
		t.Run(name, func(t *testing.T) {
			f := crashing(t, running(command, 60))
			want := f.answers(t)
			c := crashing(t, running(command, 60))
			c.dies(t, atResult)
			record := c.record(t)
			log := filepath.Join(".commands", filepath.Base(record)+".log")
			got := c.answers(t)
			if len(want) != 1 || len(got) != 1 {
				t.Fatalf("the answers gave %q and %q", want, got)
			}
			if logNamed.ReplaceAllString(got[0], "LOG") != logNamed.ReplaceAllString(want[0], "LOG") {
				t.Errorf("collected, it reads %q, and at first %q", got, want)
			}
			only(t, c.records())
			if name != "long output" {
				only(t, c.path(".commands"))
				return
			}
			if named := logNamed.FindString(got[0]); named != log {
				t.Errorf("it names the log %s, want %s", named, log)
			}
			only(t, c.path(".commands"), filepath.Base(log))
		})
	}
}

func TestAHarnessKilledAsItCollectsIsFollowedByAnother(t *testing.T) {
	c := crashing(t, running(counted+untilGo+"echo two; exit 7", 60))
	first := c.begin(t)
	shell := c.process(t, "shell.pid")
	first.kill(t)
	record := c.record(t)
	until := func() uint64 {
		const word = 5
		raw, err := os.ReadFile(record)
		errIsNil(t, err)
		return binary.NativeEndian.Uint64(raw[8*word:])
	}
	for range 3 {
		before := until()
		p := c.begin(t)
		eventually(t, "the next harness renewed the wait", func() bool { return until() > before })
		p.kill(t)
		if !alive(shell) {
			t.Fatal("the command ended with a harness that collected it")
		}
		if open := c.reopened(t).Unanswered(); len(open) != 1 || open[0].Starts != 1 {
			t.Fatalf("the session holds %+v, want the call started once", open)
		}
	}
	put(t, c.path("go"), "")
	c.gives(t, "one\ntwo\n[the command ended with exit code 7]")
	holds(t, c.path("ran"), "ran\n")
	c.cleared(t)
}

func (c *crash) hosts(t *testing.T, record string) int {
	t.Helper()
	info, err := os.Stat(record)
	if err != nil {
		return 0
	}
	locks, err := os.ReadFile("/proc/locks")
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for line := range strings.Lines(string(locks)) {
		fields := strings.Fields(line)
		if len(fields) == 8 && strings.HasSuffix(fields[5], fmt.Sprintf(":%d", info.Sys().(*syscall.Stat_t).Ino)) && fields[3] == "READ" {
			found++
		}
	}
	return found
}

func TestTwoHarnessesMayCollectACommandAtOnce(t *testing.T) {
	c := crashing(t, running(counted+untilGo+"echo two; exit 7", 60))
	first := c.begin(t)
	shell := c.process(t, "shell.pid")
	first.kill(t)
	record := c.record(t)
	a, b := c.begin(t), c.begin(t)
	eventually(t, "both hold the run", func() bool { return c.hosts(t, record) == 2 })
	a.kill(t)
	again := c.begin(t)
	eventually(t, "both hold the run again", func() bool { return c.hosts(t, record) == 2 })
	if !alive(shell) {
		t.Fatal("the command ended with one of its harnesses")
	}
	put(t, c.path("go"), "")
	won := 0
	for _, p := range []*process{b, again} {
		bound := time.AfterFunc(2*patience, func() { _ = p.Process.Kill() })
		_ = p.Wait()
		bound.Stop()
		switch out := p.out.String(); {
		case strings.Contains(out, answered):
			won++
			if want := `"one\ntwo\n[the command ended with exit code 7]"` + "\n" + answered + "\n"; out != want {
				t.Errorf("the one that stored the output gave %q", out)
			}
		case !strings.Contains(p.errors.String(), "the stream is at another position"):
			t.Errorf("the other ended with %s", p.errors.String())
		}
	}
	if won != 1 {
		t.Errorf("%d harnesses stored the output, want one", won)
	}
	holds(t, c.path("ran"), "ran\n")
	c.cleared(t)
}

func TestACancelledCollectorLeavesTheCommandToAnother(t *testing.T) {
	c := crashing(t, running(counted+untilGo+"echo two; exit 7", 60))
	first := c.begin(t)
	shell := c.process(t, "shell.pid")
	first.kill(t)
	record := c.record(t)
	open := c.reopened(t).Unanswered()[0]
	other := c.begin(t)
	eventually(t, "the other harness holds the run", func() bool { return c.hosts(t, record) == 1 })
	command := commanding(t, toolkit.Permissions{}).command()
	ctx, group := task.NewGroup(t.Context(), task.Options{})
	defer group.Stop()
	done, cancel := context.WithCancel(ctx)
	cancel()
	_, err := command.Collect(done, tool.Call{Arguments: open.Arguments, RunKey: open.RunKey, Scratch: c.space})
	if err == nil || !strings.Contains(err.Error(), "another harness that collects") || !alive(shell) {
		t.Errorf("the cancelled call gave %v, and the command runs: %v", err, alive(shell))
	}
	group.Stop()
	put(t, c.path("go"), "")
	if _, outputs := other.wait(t); !slices.Equal(outputs, []string{"one\ntwo\n[the command ended with exit code 7]"}) {
		t.Errorf("the other harness gave %q", outputs)
	}
}

func TestACollectedCommandMayGoOnAfterItsWait(t *testing.T) {
	c := crashing(t, running(strings.Replace(counted, "echo one", "printf one", 1)+family, 3))
	first := c.begin(t)
	all := c.family(t)
	first.kill(t)
	outputs := c.answers(t)
	if len(outputs) != 1 || !strings.HasPrefix(outputs[0], "one\n[still running after 3 more seconds; it goes on until your answer ends") {
		t.Fatalf("the next answer gave %q", outputs)
	}
	allGone(t, "after the answer that collected it", all)
	holds(t, c.logIn(t, outputs[0]), "one\n[the command was stopped as the answer ended]\n")
	holds(t, c.path("ran"), "ran\n")
	only(t, c.records())
}

func TestACommandWhoseSupervisorIsGoneTooMayHaveRun(t *testing.T) {
	c := crashing(t, running(counted+"exec sleep 300", 60))
	first := c.begin(t)
	shell, supervisor := c.process(t, "shell.pid"), c.process(t, "supervisor.pid")
	defer func() { _ = shell.Kill() }()
	first.kill(t)
	if err := supervisor.Kill(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the supervisor ended", func() bool { return !alive(supervisor) })
	outputs := c.answers(t)
	if len(outputs) != 1 || !strings.HasPrefix(outputs[0], "one\n[how the command ended is unknown") || !strings.Contains(outputs[0], "it may have run") {
		t.Errorf("the next answer gave %q", outputs)
	}
	holds(t, c.path("ran"), "ran\n")
	only(t, c.records())
}

func TestACutOffCommandThatIsntCollected(t *testing.T) {
	for name, adjust := range map[string]func(*harness){
		"the policy denies it":     func(h *harness) { h.Effect = policy.Deny },
		"its source isn't trusted": func(h *harness) { h.Untrusted = true },
	} {
		t.Run(name, func(t *testing.T) {
			c := crashing(t, running(counted+family, 5))
			first := c.begin(t)
			all := c.family(t)
			first.kill(t)
			adjust(&c.harness)
			c.MaxReruns = 3
			c.gives(t, interrupted)
			if c.Effect == policy.Deny {
				allGone(t, "once the call was denied", all)
				c.cleared(t)
			} else {
				c.allEnd(t, all)
			}
			holds(t, c.path("ran"), "ran\n")
		})
	}
}

func (c *crash) allEnd(t *testing.T, all map[string]*os.Process) {
	t.Helper()
	for name, p := range all {
		eventually(t, "the process in "+name+" ended", func() bool { return !alive(p) })
	}
}

func TestNothingOutlivesAHarnessThatIsGoneForGood(t *testing.T) {
	leaves := strings.TrimSuffix(family, "wait")
	for name, c := range map[string]struct {
		command  string
		wait     int
		returned bool
	}{
		"a call that was cut off":       {command: family, wait: 4},
		"a call that had returned":      {command: family, wait: 0, returned: true},
		"processes that a command left": {command: leaves, wait: 600, returned: true},
	} {
		t.Run(name, func(t *testing.T) {
			k := crashing(t, running(counted+c.command, c.wait), running("echo held >held; sleep 300", 600))
			p := k.begin(t)
			names := []string{"detached.pid", "child.pid"}
			if c.command == family {
				names = append(names, "shell.pid")
			}
			all := map[string]*os.Process{}
			for _, name := range names {
				all[name] = k.process(t, name)
			}
			if c.returned {
				eventually(t, "the next command runs", func() bool { _, err := os.Stat(k.path("held")); return err == nil })
			}
			began := time.Now()
			p.kill(t)
			if !c.returned {
				for name, p := range all {
					if !alive(p) {
						t.Errorf("the process in %s ended before its call's wait had passed", name)
					}
				}
			}
			k.allEnd(t, all)
			if took := time.Since(began); took > 12*time.Second {
				t.Errorf("they ended %v after the harness", took)
			}
			k.stopLeft(t)
		})
	}
}

func (c *crash) stopLeft(t *testing.T) {
	t.Helper()
	c.Effect = policy.Deny
	c.answers(t)
	only(t, c.records())
}

func TestACommandEndedForWantOfAHarnessSaysSo(t *testing.T) {
	leaves := "(sleep 300 & echo $! >child.pid); " + untilGo
	for name, c := range map[string]struct {
		command, ends, want string
		wait                int
	}{
		"the command":           {command: "exec sleep 300", wait: 1, want: "one\n[the command was stopped before it ended, since the harness that ran it had ended and none collected its result within its wait]"},
		"only what it had left": {command: leaves + "exit 5", ends: "go", wait: 4, want: "one\n[the command ended with exit code 5]\n[processes it started were stopped, since the harness that ran it had ended]"},
	} {
		t.Run(name, func(t *testing.T) {
			k := crashing(t, running(counted+c.command, c.wait))
			p := k.begin(t)
			k.process(t, "shell.pid")
			p.kill(t)
			if c.ends != "" {
				put(t, k.path(c.ends), "")
			}
			k.endsAlone(t, k.record(t))
			k.gives(t, c.want)
			holds(t, k.path("ran"), "ran\n")
			k.cleared(t)
		})
	}
}

func TestAResumeCollectsACommandBesideAPendingCall(t *testing.T) {
	c := crashing(t, step{"confirm", args{}}, running(counted+untilGo+"exit 7", 60))
	first := c.begin(t)
	c.process(t, "shell.pid")
	first.kill(t)
	put(t, c.path("go"), "")
	c.Approve = true
	c.gives(t, "confirmed", "one\n[the command ended with exit code 7]")
	holds(t, c.path("ran"), "ran\n")
	c.cleared(t)
}

func TestACommandIsCollectedThoughAnotherStartsFirst(t *testing.T) {
	c := crashing(t, running("echo first", 60), running(counted+untilGo+"exit 7", 60))
	c.Effect = policy.Ask
	if outputs := c.answers(t); len(outputs) != 0 {
		t.Fatalf("the first answer gave %q, want both asked", outputs)
	}
	waiting := c.reopened(t)
	second := waiting.Waiting().Pending[1]
	if _, err := waiting.Append(t.Context(), session.Begin{}, session.ToolStart{Entry: second.Entry, Arguments: second.Arguments, RunKey: "cut off"}); err != nil {
		t.Fatal(err)
	}
	command := commanding(t, toolkit.Permissions{}).command()
	ctx, group := task.NewGroup(t.Context(), task.Options{})
	defer group.Stop()
	ran := make(chan string, 1)
	go func() {
		res, err := command.Run(ctx, tool.Call{Arguments: second.Arguments, RunKey: "cut off", Scratch: c.space})
		ran <- fmt.Sprint(res, err)
	}()
	c.process(t, "shell.pid")
	put(t, c.path("go"), "")
	<-ran
	c.Approve = true
	c.gives(t, "first\n", "one\n[the command ended with exit code 7]")
	holds(t, c.path("ran"), "ran\n")
}

func TestAnAnswersEarlierRecordsGoAsItGoesOn(t *testing.T) {
	f := commanding(t, toolkit.Permissions{})
	a := f.inAnswer(t)
	a.sh(t, "echo one", 60)
	server := a.sh(t, "sleep 300", 0)
	a.sh(t, "echo two", 60)
	a.sh(t, "echo three", 60)
	for dir, kept := range map[string]int{f.ownRecords(): 2, f.path(".commands"): 2} {
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != kept {
			t.Errorf("%s holds %v, %v, want the server's and the last command's", dir, entries, err)
		}
	}
	a.stop()
	only(t, f.records())
	only(t, f.path(".commands"), filepath.Base(f.logIn(t, server)))
}

func TestWhatAKilledHarnessLeftIsRemoved(t *testing.T) {
	for name, then := range map[string]func(*testing.T, *crash){
		"as the session's next command ends": func(t *testing.T, c *crash) {
			text, err := commandIn(t, c.space, "echo next")
			is(t, "the next command", fmt.Sprint(text, err), "next\n<nil>")
		},
		"as another session's command starts, once the session is deleted": func(t *testing.T, c *crash) {
			_, space := c.another(t)
			text, err := commandIn(t, space, "echo other")
			is(t, "another's command", fmt.Sprint(text, err), "other\n<nil>")
			if entries, err := os.ReadDir(c.ownRecords()); err != nil || len(entries) == 0 {
				t.Errorf("another session's command removed the records, %v", err)
			}
			if err := c.sessions.Delete(t.Context(), c.Session); err != nil {
				t.Fatal(err)
			}
			text, err = commandIn(t, space, "echo other")
			is(t, "another's next command", fmt.Sprint(text, err), "other\n<nil>")
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := crashing(t, running("echo one", 60))
			c.dies(t, atOutput)
			if entries, err := os.ReadDir(c.ownRecords()); err != nil || len(entries) != 1 {
				t.Fatalf("the killed harness left %v, %v, want one record", entries, err)
			}
			then(t, c)
			only(t, c.records())
		})
	}
}

func commandIn(t *testing.T, space *os.Root, command string) (string, error) {
	t.Helper()
	tools := commanding(t, toolkit.Permissions{}).command()
	ctx, group := task.NewGroup(t.Context(), task.Options{})
	defer group.Stop()
	raw, err := json.Marshal(args{"command": command, "description": "a test"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := tools.Run(ctx, tool.Call{Arguments: raw, RunKey: t.Name() + command + space.Name(), Scratch: space})
	if err != nil {
		return "", err
	}
	return res.Parts[0].(protocol.InputText).Text, nil
}

func TestAPlantedLogIsntFollowed(t *testing.T) {
	for name, plant := range map[string]func(*testing.T, string, string){
		"a link":       func(t *testing.T, log, target string) { link(t, target, log) },
		"a named pipe": func(t *testing.T, log, _ string) { errIsNil(t, syscall.Mkfifo(log, 0o600)) },
		"nothing":      func(*testing.T, string, string) {},
	} {
		t.Run(name, func(t *testing.T) {
			c := crashing(t, running("echo one; exit 7", 60))
			target := put(t, filepath.Join(dir(t), "target"), secret)
			c.dies(t, atResult)
			log := c.path(".commands", filepath.Base(c.record(t))+".log")
			errIsNil(t, os.Remove(log))
			plant(t, log, target)
			outputs := c.answers(t)
			if len(outputs) != 1 || !strings.HasPrefix(outputs[0], "[what it wrote can't be shown") || !strings.HasSuffix(outputs[0], "is gone]\n[the command ended with exit code 7]") {
				t.Errorf("the next answer gave %q", outputs)
			}
			holds(t, target, secret)
		})
	}
}

func errIsNil(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestOneRunKeyStartsACommandOnce(t *testing.T) {
	f := commanding(t, toolkit.Permissions{})
	a := f.inAnswer(t)
	call := tool.Call{Arguments: jsontext.Value(`{"command":"echo ran >>ran","description":"x"}`), RunKey: "one key", Scratch: f.space}
	if _, err := f.command().Run(a.ctx, call); err != nil {
		t.Fatal(err)
	}
	next, err := os.OpenRoot(f.space.Name())
	errIsNil(t, err)
	defer func() { _ = next.Close() }()
	call.Scratch = next
	if _, err := f.command().Run(f.inAnswer(t).ctx, call); err == nil || !strings.Contains(err.Error(), "already started") {
		t.Errorf("a second run with the key gave %v", err)
	}
	holds(t, f.path("ran"), "ran\n")
}
