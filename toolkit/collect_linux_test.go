package toolkit_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/task"
	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit"
	"github.com/JaimeStill/spike-go-harness/toolkit/internal/toolkittest"
)

func init() { children["harness"] = toolkittest.RunHarness }

type crash struct {
	*toolkittest.Crash
	kit *toolkit.Toolkit
}

func crashing(t *testing.T, calls ...toolkittest.Call) *crash {
	t.Helper()
	supported(t)
	kit, err := toolkit.New(toolkit.Permissions{})
	if err != nil {
		t.Fatal(err)
	}
	return &crash{Crash: toolkittest.Crashing(t, calls...), kit: kit}
}

func (c *crash) record(t *testing.T) string {
	t.Helper()
	for _, open := range c.Reopened(t).Unanswered() {
		if open.State == session.CutOff {
			record, err := c.kit.Record(c.Space, open.RunKey)
			if err != nil {
				t.Fatal(err)
			}
			return record
		}
	}
	t.Fatal("no call is cut off")
	return ""
}

func (c *crash) endsAlone(t *testing.T, record string) {
	t.Helper()
	toolkittest.Eventually(t, "the run is complete", func() bool {
		complete, err := toolkit.Complete(record)
		return err == nil && complete
	})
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

func (c *crash) process(t *testing.T, name string) *os.Process {
	t.Helper()
	return toolkittest.Process(t, c.Path(name))
}

const counted, untilGo = toolkittest.Counted, toolkittest.UntilGo

func TestACommandIsCollectedAfterItsHarnessIsKilled(t *testing.T) {
	for _, reruns := range []int{0, 3} {
		for _, effect := range []policy.Effect{policy.Allow, policy.Ask} {
			for _, ends := range []string{"as the next answer waits", "before the next answer"} {
				t.Run(fmt.Sprintf("%d reruns, %s, it ends %s", reruns, effect, ends), func(t *testing.T) {
					c := crashing(t, toolkittest.RunCommand(counted+untilGo+"echo two; exit 7", 60))
					first := c.Begin(t)
					shell := c.process(t, "shell.pid")
					first.Kill(t)
					c.Effect, c.MaxReruns = effect, reruns
					record := c.record(t)
					if ends == "before the next answer" {
						toolkittest.Put(t, c.Path("go"), "")
						c.endsAlone(t, record)
						c.Gives(t, "one\ntwo\n[the command ended with exit code 7]")
					} else {
						next := c.Begin(t)
						if !toolkittest.Alive(shell) {
							t.Error("the command ended with its harness")
						}
						toolkittest.Put(t, c.Path("go"), "")
						if _, outputs := next.Finish(t); !slices.Equal(outputs, []string{"one\ntwo\n[the command ended with exit code 7]"}) {
							t.Errorf("the next answer gave %q", outputs)
						}
					}
					toolkittest.Holds(t, c.Path("ran"), "ran\n")
					c.Cleared(t)
				})
			}
		}
	}
}

func TestWhereverTheHarnessDiesACommandStartsOnce(t *testing.T) {
	const command = "echo ran >>ran; echo one; exit 7"
	const result = "one\n[the command ended with exit code 7]"
	const unknown = "[how the command ended is unknown, since its supervisor is gone; it may have run, in whole or in part, and may still be running]"
	none := toolkit.Planted(-1)
	for name, c := range map[string]struct {
		at         string
		maxCalls   int
		plant      toolkit.Planted
		ran        bool
		want       []string
		unfinished bool
	}{
		"before the record is made":          {at: toolkittest.AtStart, plant: none, want: []string{toolkittest.Interrupted}, unfinished: true},
		"as the record is made":              {at: toolkittest.AtStart, plant: toolkit.RecordMade, want: []string{unknown}, unfinished: true},
		"before the supervisor starts":       {at: toolkittest.AtStart, plant: toolkit.RecordUnstarted, want: []string{unknown}, unfinished: true},
		"once the call has its result":       {at: toolkittest.AtResult, plant: none, ran: true, want: []string{result}, unfinished: true},
		"once the cleanups removed the file": {at: toolkittest.AtCleanup, plant: none, maxCalls: 1, ran: true, want: []string{toolkittest.Interrupted}, unfinished: true},
		"once the output is stored":          {at: toolkittest.AtOutput, plant: none, ran: true, unfinished: true},
		"once the end is stored":             {at: toolkittest.AtEnd, plant: none, maxCalls: 1, ran: true},
	} {
		t.Run(name, func(t *testing.T) {
			k := crashing(t, toolkittest.RunCommand(command, 60))
			k.MaxCalls = c.maxCalls
			if c.maxCalls == 0 {
				k.MaxCalls = 3
			}
			k.Dies(t, c.at)
			if got := k.Reopened(t).Unfinished(); got != c.unfinished {
				t.Errorf("the session is unfinished: %v, want %v", got, c.unfinished)
			}
			if c.plant != none {
				open := k.Reopened(t).Unanswered()
				if len(open) != 1 || open[0].State != session.CutOff {
					t.Fatalf("the session holds %+v, want one call cut off", open)
				}
				if err := k.kit.Plant(k.Space, open[0].RunKey, c.plant); err != nil {
					t.Fatal(err)
				}
			}
			k.MaxCalls, k.MaxReruns = 3, 5
			k.Gives(t, c.want...)
			if c.ran {
				toolkittest.Holds(t, k.Path("ran"), "ran\n")
			} else {
				toolkittest.Gone(t, k.Path("ran"))
			}
			k.Gives(t)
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
			f := crashing(t, toolkittest.RunCommand(command, 60))
			want := f.Answers(t)
			c := crashing(t, toolkittest.RunCommand(command, 60))
			c.Dies(t, toolkittest.AtResult)
			record := c.record(t)
			log := filepath.Join(".commands", filepath.Base(record)+".log")
			got := c.Answers(t)
			if len(want) != 1 || len(got) != 1 {
				t.Fatalf("the answers gave %q and %q", want, got)
			}
			named := toolkittest.LogNamed
			if named.ReplaceAllString(got[0], "LOG") != named.ReplaceAllString(want[0], "LOG") {
				t.Errorf("collected, it reads %q, and at first %q", got, want)
			}
			toolkittest.Only(t, toolkittest.Records(c.Space))
			if name != "long output" {
				toolkittest.Only(t, c.Path(".commands"))
				return
			}
			if found := named.FindString(got[0]); found != log {
				t.Errorf("it names the log %s, want %s", found, log)
			}
			toolkittest.Only(t, c.Path(".commands"), filepath.Base(log))
		})
	}
}

func TestAHarnessKilledAsItCollectsIsFollowedByAnother(t *testing.T) {
	c := crashing(t, toolkittest.RunCommand(counted+untilGo+"echo two; exit 7", 60))
	first := c.Begin(t)
	shell := c.process(t, "shell.pid")
	first.Kill(t)
	record := c.record(t)
	for range 3 {
		p := c.Begin(t)
		toolkittest.Eventually(t, "the next harness holds the run", func() bool { return c.hosts(t, record) == 1 })
		p.Kill(t)
		if !toolkittest.Alive(shell) {
			t.Fatal("the command ended with a harness that collected it")
		}
		if open := c.Reopened(t).Unanswered(); len(open) != 1 || open[0].Starts != 1 {
			t.Fatalf("the session holds %+v, want the call started once", open)
		}
	}
	toolkittest.Put(t, c.Path("go"), "")
	c.Gives(t, "one\ntwo\n[the command ended with exit code 7]")
	toolkittest.Holds(t, c.Path("ran"), "ran\n")
	c.Cleared(t)
}

func TestTwoHarnessesMayCollectACommandAtOnce(t *testing.T) {
	c := crashing(t, toolkittest.RunCommand(counted+untilGo+"echo two; exit 7", 60))
	first := c.Begin(t)
	shell := c.process(t, "shell.pid")
	first.Kill(t)
	record := c.record(t)
	a, b := c.Begin(t), c.Begin(t)
	toolkittest.Eventually(t, "both hold the run", func() bool { return c.hosts(t, record) == 2 })
	a.Kill(t)
	again := c.Begin(t)
	toolkittest.Eventually(t, "both hold the run again", func() bool { return c.hosts(t, record) == 2 })
	if !toolkittest.Alive(shell) {
		t.Fatal("the command ended with one of its harnesses")
	}
	toolkittest.Put(t, c.Path("go"), "")
	won := 0
	for _, p := range []*toolkittest.Instance{b, again} {
		bound := time.AfterFunc(2*toolkittest.Patience, func() { _ = p.Cmd.Process.Kill() })
		_ = p.Cmd.Wait()
		bound.Stop()
		switch out := p.Printed(); {
		case strings.Contains(out, "answered"):
			won++
			if want := `"one\ntwo\n[the command ended with exit code 7]"` + "\nanswered\n"; out != want {
				t.Errorf("the one that stored the output gave %q", out)
			}
		case !strings.Contains(p.Reported(), "the stream is at another position"):
			t.Errorf("the other ended with %s", p.Reported())
		}
	}
	if won != 1 {
		t.Errorf("%d harnesses stored the output, want one", won)
	}
	toolkittest.Holds(t, c.Path("ran"), "ran\n")
	c.Cleared(t)
}

func TestACancelledCollectorLeavesTheCommandToAnother(t *testing.T) {
	c := crashing(t, toolkittest.RunCommand(counted+untilGo+"echo two; exit 7", 60))
	first := c.Begin(t)
	shell := c.process(t, "shell.pid")
	first.Kill(t)
	record := c.record(t)
	open := c.Reopened(t).Unanswered()[0]
	other := c.Begin(t)
	toolkittest.Eventually(t, "the other harness holds the run", func() bool { return c.hosts(t, record) == 1 })
	command, err := c.kit.Command()
	if err != nil {
		t.Fatal(err)
	}
	ctx, group := task.NewGroup(t.Context(), task.Options{})
	defer group.Stop()
	done, cancel := context.WithCancel(ctx)
	cancel()
	_, err = command.Collect(done, tool.Call{Arguments: open.Arguments, RunKey: open.RunKey, Scratch: c.Space})
	if err == nil || !strings.Contains(err.Error(), "another harness that collects") || !toolkittest.Alive(shell) {
		t.Errorf("the cancelled call gave %v, and the command runs: %v", err, toolkittest.Alive(shell))
	}
	group.Stop()
	toolkittest.Put(t, c.Path("go"), "")
	if _, outputs := other.Finish(t); !slices.Equal(outputs, []string{"one\ntwo\n[the command ended with exit code 7]"}) {
		t.Errorf("the other harness gave %q", outputs)
	}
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
			k := crashing(t, toolkittest.RunCommand(counted+c.command, c.wait))
			p := k.Begin(t)
			k.process(t, "shell.pid")
			p.Kill(t)
			if c.ends != "" {
				toolkittest.Put(t, k.Path(c.ends), "")
			}
			k.endsAlone(t, k.record(t))
			k.Gives(t, c.want)
			toolkittest.Holds(t, k.Path("ran"), "ran\n")
			k.Cleared(t)
		})
	}
}

func TestAPlantedLogIsntFollowed(t *testing.T) {
	for name, plant := range map[string]func(log, target string) error{
		"a link":       func(log, target string) error { return os.Symlink(target, log) },
		"a named pipe": func(log, _ string) error { return syscall.Mkfifo(log, 0o600) },
		"nothing":      func(string, string) error { return nil },
	} {
		t.Run(name, func(t *testing.T) {
			c := crashing(t, toolkittest.RunCommand("echo one; exit 7", 60))
			target := toolkittest.Put(t, filepath.Join(t.TempDir(), "target"), secret)
			c.Dies(t, toolkittest.AtResult)
			log := c.Path(".commands", filepath.Base(c.record(t))+".log")
			if err := os.Remove(log); err != nil {
				t.Fatal(err)
			}
			if err := plant(log, target); err != nil {
				t.Fatal(err)
			}
			outputs := c.Answers(t)
			if len(outputs) != 1 || !strings.HasPrefix(outputs[0], "[what it wrote can't be shown") || !strings.HasSuffix(outputs[0], "is gone]\n[the command ended with exit code 7]") {
				t.Errorf("the next answer gave %q", outputs)
			}
			toolkittest.Holds(t, target, secret)
		})
	}
}
