package toolkittest

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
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
	// Interrupted is the output of a call that was cut off and isn't run again.
	Interrupted = `{"error":"the call was interrupted and may have run"}`
	// Counted starts a command: it appends to ran, writes its supervisor's pid and its shell's, and prints one.
	Counted  = "echo ran >>ran; echo $PPID >supervisor.pid; echo $$ >shell.pid; echo one; "
	answered = "answered"
)

// Where a Harness kills itself.
const (
	AtStart   = "once the start is stored"
	AtResult  = "once the call has its result"
	AtCleanup = "once the cleanups have run"
	AtOutput  = "once the output is stored"
	AtEnd     = "once the end is stored"
)

// Harness is how RunHarness answers: the model's URL, the session, the input, the policy's effect on
// run_command, whether that tool's source is untrusted, whether a waiting answer is approved, the limits on
// reruns and calls, and where the harness kills itself, if anywhere.
type Harness struct {
	URL, Session, Input string

	Effect    policy.Effect
	Untrusted bool
	Approve   bool
	MaxReruns int
	MaxCalls  int
	KillAt    string
}

func killSelf() {
	_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
	select {}
}

// RunHarness is a jsonltest.Child that gives one answer as the Harness in arguments[0] says, with the
// toolkit's command tool and a confirm tool, and prints each tool's output as JSON, then a last line.
func RunHarness(s *jsonl.Store, arguments []string) error {
	var h Harness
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

func (h Harness) reach(entries []session.Entry) {
	for _, e := range entries {
		at := ""
		switch data := e.Data.(type) {
		case session.ToolStart:
			at = AtStart
		case session.End:
			at = AtEnd
		case session.Item:
			if _, ok := data.Item.(protocol.FunctionCallOutput); ok {
				at = AtOutput
			}
		}
		if at != "" && at == h.KillAt {
			killSelf()
		}
	}
}

func (h Harness) dying(command tool.Tool) tool.Tool {
	around := func(do func(context.Context, tool.Call) (tool.Result, error)) func(context.Context, tool.Call) (tool.Result, error) {
		return func(ctx context.Context, call tool.Call) (tool.Result, error) {
			res, err := do(ctx, call)
			switch h.KillAt {
			case AtResult:
				killSelf()
			case AtCleanup:
				records := OwnRecords(call.Scratch)
				return res, errors.Join(err, task.Cleanup(ctx, func() {
					for {
						if entries, err := os.ReadDir(records); errors.Is(err, fs.ErrNotExist) || err == nil && len(entries) == 0 {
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

func textOf(out protocol.FunctionCallOutput) string {
	var text strings.Builder
	text.WriteString(out.Output)
	for _, part := range out.OutputParts {
		text.WriteString(part.(protocol.InputText).Text)
	}
	return text.String()
}

// Frame is the frame of a scripted chat completion's reply that holds choice.
func Frame(t testing.TB, choice map[string]any) aitest.Frame {
	t.Helper()
	b, err := json.Marshal(map[string]any{
		"id": "chatcmpl-1", "object": "chat.completion.chunk", "model": "scripted", "choices": []any{choice},
	})
	if err != nil {
		t.Fatal(err)
	}
	return aitest.Frame{Data: string(b)}
}

// Call is a tool call a scripted model makes.
type Call struct {
	Name string
	Args map[string]any
}

// RunCommand is a call of run_command with command and wait.
func RunCommand(command string, wait int) Call {
	return Call{"run_command", map[string]any{"command": command, "description": "a test", "wait": wait}}
}

// Crash is a session, over a JSONL store, whose answers harnesses give, each in a process of its own,
// as Harness says. Its model makes the calls it was made with in its first reply, and then ends the
// answer.
type Crash struct {
	Harness
	Sessions session.Sessions
	Space    *os.Root
	store    string
}

// Crashing makes a Crash whose model makes calls, in HOME when that is a temporary directory, and
// otherwise in one that Home makes.
func Crashing(t *testing.T, calls ...Call) *Crash {
	t.Helper()
	if !strings.HasPrefix(os.Getenv("HOME"), os.TempDir()) {
		Home(t)
	}
	c := &Crash{store: t.TempDir()}
	c.Sessions = session.Sessions{Streams: jsonltest.Open(t, c.store).Streams(), Program: "lab"}
	s, err := c.Sessions.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if c.Space, err = s.Scratch(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Space.Close() })
	e := aitest.Serve(t, aitest.Routes{ChatCompletions: func(_ context.Context, req aitest.ChatRequest) aitest.Reply {
		if req.Arrival > 1 {
			return aitest.RawReply{Frames: []aitest.Frame{
				Frame(t, map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "content": "Done."}, "finish_reason": nil}),
				Frame(t, map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}), {Data: "[DONE]"},
			}}
		}
		var made []any
		for i, next := range calls {
			raw, err := json.Marshal(next.Args)
			if err != nil {
				t.Error(err)
			}
			made = append(made, map[string]any{
				"index": i, "id": fmt.Sprint("c", i+1), "type": "function", "function": map[string]any{"name": next.Name, "arguments": string(raw)},
			})
		}
		return aitest.RawReply{Frames: []aitest.Frame{
			Frame(t, map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "tool_calls": made}, "finish_reason": nil}),
			Frame(t, map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "tool_calls"}), {Data: "[DONE]"},
		}}
	}})
	c.Harness = Harness{URL: e.URL(), Session: s.ID(), Input: "go", Effect: policy.Allow, MaxCalls: 3}
	return c
}

// Path is the path of names in the space.
func (c *Crash) Path(names ...string) string {
	return filepath.Join(append([]string{c.Space.Name()}, names...)...)
}

// Instance is a harness running in a process of its own.
type Instance struct {
	Cmd    *exec.Cmd
	out    bytes.Buffer
	errors bytes.Buffer
}

// Printed is what the harness has printed.
func (p *Instance) Printed() string { return p.out.String() }

// Reported is what the harness has written to standard error.
func (p *Instance) Reported() string { return p.errors.String() }

// Begin starts a harness that answers as c.Harness says. Only the first gives the session its input.
func (c *Crash) Begin(t *testing.T) *Instance {
	t.Helper()
	encoded, err := json.Marshal(c.Harness)
	if err != nil {
		t.Fatal(err)
	}
	p := &Instance{Cmd: jsonltest.Command(t, "harness", c.store, string(encoded))}
	p.Cmd.Stdout, p.Cmd.Stderr = &p.out, &p.errors
	if err := p.Cmd.Start(); err != nil {
		t.Fatal(err)
	}
	c.Input = ""
	return p
}

// Finish waits, within twice Patience, for the harness to end, and returns whether it was killed and the
// outputs it printed. The test ends when it failed.
func (p *Instance) Finish(t *testing.T) (killed bool, outputs []string) {
	t.Helper()
	bound := time.AfterFunc(2*Patience, func() { _ = p.Cmd.Process.Kill() })
	_ = p.Cmd.Wait()
	if !bound.Stop() {
		t.Fatalf("the harness was still running after %v", 2*Patience)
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
	status := p.Cmd.ProcessState.Sys().(syscall.WaitStatus)
	if killed = status.Signaled() && status.Signal() == syscall.SIGKILL; !killed && !done {
		t.Fatalf("the harness ended with %v:\n%s", p.Cmd.ProcessState, p.errors.String())
	}
	return killed, outputs
}

// Kill kills the harness, which must not have ended first.
func (p *Instance) Kill(t *testing.T) {
	t.Helper()
	if err := p.Cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if killed, outputs := p.Finish(t); !killed {
		t.Fatalf("the harness ended before it was killed, with %q", outputs)
	}
}

// Dies runs a harness that kills itself at, and checks that it did.
func (c *Crash) Dies(t *testing.T, at string) {
	t.Helper()
	c.KillAt = at
	killed, outputs := c.Begin(t).Finish(t)
	c.KillAt = ""
	if !killed {
		t.Fatalf("the harness didn't die %s, and gave %q", at, outputs)
	}
}

// Answers runs a harness to its end, checks that it finished the session, and returns its outputs.
func (c *Crash) Answers(t *testing.T) []string {
	t.Helper()
	killed, outputs := c.Begin(t).Finish(t)
	if killed {
		t.Fatal("the harness was killed")
	}
	if c.Reopened(t).Unfinished() {
		t.Error("the session is unfinished")
	}
	return outputs
}

// Gives checks that the next answer's outputs are want.
func (c *Crash) Gives(t *testing.T, want ...string) {
	t.Helper()
	if got := c.Answers(t); !slices.Equal(got, want) {
		t.Errorf("the next answer gave %q, want %q", got, want)
	}
}

// Reopened opens the session as it now is.
func (c *Crash) Reopened(t *testing.T) *session.Session {
	t.Helper()
	opened, err := c.Sessions.Open(t.Context(), c.Session)
	if err != nil {
		t.Fatal(err)
	}
	return opened
}

// Cleared checks that no record and no log is left.
func (c *Crash) Cleared(t *testing.T) {
	t.Helper()
	Only(t, Records(c.Space))
	Only(t, c.Path(".commands"))
}
