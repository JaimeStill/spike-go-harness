package toolkit_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/task"
	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit"
	"github.com/JaimeStill/spike-go-harness/toolkit/internal/toolkittest"
)

func init() { children["harness"] = toolkittest.RunHarness }

type crash struct {
	*fixture
	*toolkittest.Crash
}

func crashing(t *testing.T, calls ...toolkittest.Call) *crash {
	t.Helper()
	commanding(t, toolkit.Permissions{})
	k := toolkittest.Crashing(t, calls...)
	return &crash{fixture: &fixture{home: os.Getenv("HOME"), sessions: k.Sessions, space: k.Space}, Crash: k}
}

func TestACollectedCommandMayGoOnAfterItsWait(t *testing.T) {
	c := crashing(t, toolkittest.RunCommand(strings.Replace(toolkittest.Counted, "echo one", "printf one", 1)+family, 3))
	first := c.Begin(t)
	all := c.family(t)
	first.Kill(t)
	outputs := c.Answers(t)
	if len(outputs) != 1 || !strings.HasPrefix(outputs[0], "one\n[still running after 3 more seconds; it goes on until your answer ends") {
		t.Fatalf("the next answer gave %q", outputs)
	}
	allGone(t, "after the answer that collected it", all)
	holds(t, c.logIn(t, outputs[0]), "one\n[the command was stopped as the answer ended]\n")
	holds(t, c.path("ran"), "ran\n")
	only(t, c.records())
}

func TestACommandWhoseSupervisorIsGoneTooMayHaveRun(t *testing.T) {
	c := crashing(t, toolkittest.RunCommand(toolkittest.Counted+"exec sleep 300", 60))
	first := c.Begin(t)
	shell, supervisor := c.process(t, "shell.pid"), c.process(t, "supervisor.pid")
	defer func() { _ = shell.Kill() }()
	first.Kill(t)
	if err := supervisor.Kill(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the supervisor ended", func() bool { return !alive(supervisor) })
	outputs := c.Answers(t)
	if len(outputs) != 1 || !strings.HasPrefix(outputs[0], "one\n[how the command ended is unknown") || !strings.Contains(outputs[0], "it may have run") {
		t.Errorf("the next answer gave %q", outputs)
	}
	holds(t, c.path("ran"), "ran\n")
	only(t, c.records())
}

func TestACutOffCommandThatIsntCollected(t *testing.T) {
	for name, adjust := range map[string]func(*toolkittest.Harness){
		"the policy denies it":     func(h *toolkittest.Harness) { h.Effect = policy.Deny },
		"its source isn't trusted": func(h *toolkittest.Harness) { h.Untrusted = true },
	} {
		t.Run(name, func(t *testing.T) {
			c := crashing(t, toolkittest.RunCommand(toolkittest.Counted+family, 5))
			first := c.Begin(t)
			all := c.family(t)
			first.Kill(t)
			adjust(&c.Harness)
			c.MaxReruns = 3
			c.Gives(t, toolkittest.Interrupted)
			if c.Effect == policy.Deny {
				allGone(t, "once the call was denied", all)
				c.Cleared(t)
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
			k := crashing(t, toolkittest.RunCommand(toolkittest.Counted+c.command, c.wait), toolkittest.RunCommand("echo held >held; sleep 300", 600))
			p := k.Begin(t)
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
			p.Kill(t)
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
	c.Answers(t)
	only(t, c.records())
}

func TestAResumeCollectsACommandBesideAPendingCall(t *testing.T) {
	c := crashing(t, toolkittest.Call{Name: "confirm", Args: args{}}, toolkittest.RunCommand(toolkittest.Counted+untilGo+"exit 7", 60))
	first := c.Begin(t)
	c.process(t, "shell.pid")
	first.Kill(t)
	put(t, c.path("go"), "")
	c.Approve = true
	c.Gives(t, "confirmed", "one\n[the command ended with exit code 7]")
	holds(t, c.path("ran"), "ran\n")
	c.Cleared(t)
}

func TestACommandIsCollectedThoughAnotherStartsFirst(t *testing.T) {
	c := crashing(t, toolkittest.RunCommand("echo first", 60), toolkittest.RunCommand(toolkittest.Counted+untilGo+"exit 7", 60))
	c.Effect = policy.Ask
	if outputs := c.Answers(t); len(outputs) != 0 {
		t.Fatalf("the first answer gave %q, want both asked", outputs)
	}
	waiting := c.Reopened(t)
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
	c.Gives(t, "first\n", "one\n[the command ended with exit code 7]")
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
			c := crashing(t, toolkittest.RunCommand("echo one", 60))
			c.Dies(t, toolkittest.AtOutput)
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

func TestOneRunKeyStartsACommandOnce(t *testing.T) {
	f := commanding(t, toolkit.Permissions{})
	a := f.inAnswer(t)
	call := tool.Call{Arguments: jsontext.Value(`{"command":"echo ran >>ran","description":"x"}`), RunKey: "one key", Scratch: f.space}
	if _, err := f.command().Run(a.ctx, call); err != nil {
		t.Fatal(err)
	}
	next, err := os.OpenRoot(f.space.Name())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = next.Close() }()
	call.Scratch = next
	if _, err := f.command().Run(f.inAnswer(t).ctx, call); err == nil || !strings.Contains(err.Error(), "already started") {
		t.Errorf("a second run with the key gave %v", err)
	}
	holds(t, f.path("ran"), "ran\n")
}
