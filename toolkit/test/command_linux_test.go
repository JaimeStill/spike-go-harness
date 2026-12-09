package toolkit_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/task"
	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit"
	"github.com/JaimeStill/spike-go-harness/toolkit/internal/sandbox"
)

const (
	patience = 20 * time.Second
	untilGo  = "i=0; while [ ! -e go ] && [ $i -lt 2000 ]; do i=$((i+1)); sleep 0.01; done; "
	family   = `setsid sh -c 'echo $$ >detached.pid; exec sleep 300' & sleep 300 & echo $! >child.pid; echo $$ >shell.pid; wait`
)

var logNamed = regexp.MustCompile(`\.commands/[a-z2-7]+\.log`)

func commanding(t *testing.T, p toolkit.Permissions) *fixture {
	t.Helper()
	err := sandbox.Check()
	if sandbox.Host().Check() != nil || errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EBUSY) {
		t.Skip(err)
	}
	f := setUp(t, p)
	kit, err := toolkit.New(p)
	if err != nil {
		t.Fatal(err)
	}
	command, err := kit.Command()
	if err != nil {
		t.Fatal(err)
	}
	f.tools = append(f.tools, command)
	return f
}

func (f *fixture) command() tool.Tool { return f.tools[len(f.tools)-1] }

type answering struct {
	*fixture
	ctx  context.Context
	stop func()
}

func (f *fixture) inAnswer(t *testing.T) answering {
	t.Helper()
	ctx, group := task.NewGroup(t.Context(), task.Options{})
	t.Cleanup(group.Stop)
	return answering{fixture: f, ctx: ctx, stop: group.Stop}
}

func (a answering) sh(t *testing.T, command string, wait int) string {
	t.Helper()
	text, err := a.runIn(a.ctx, t, "run_command", args{"command": command, "description": "a test", "wait": wait})
	if err != nil {
		t.Fatalf("%s: %v", command, err)
	}
	return text
}

func is(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %q, want %q", what, got, want)
	}
}

func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(patience); !done(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s: not within %v", what, patience)
		}
	}
}

func (f *fixture) logIn(t *testing.T, text string) string {
	t.Helper()
	name := logNamed.FindString(text)
	if name == "" {
		t.Fatalf("%q names no log", text)
	}
	return f.path(name)
}

func (f *fixture) process(t *testing.T, name string) *os.Process {
	t.Helper()
	pid := 0
	eventually(t, name+" is written", func() bool {
		raw, _ := os.ReadFile(f.path(name))
		line, whole := strings.CutSuffix(string(raw), "\n")
		pid, _ = strconv.Atoi(line)
		return whole && pid > 1
	})
	p, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Release() })
	if !alive(p) {
		t.Fatalf("the process in %s isn't running", name)
	}
	return p
}

func alive(p *os.Process) bool { return p.Signal(syscall.Signal(0)) == nil }

func (f *fixture) family(t *testing.T) map[string]*os.Process {
	t.Helper()
	all := map[string]*os.Process{}
	for _, name := range []string{"detached.pid", "child.pid", "shell.pid"} {
		all[name] = f.process(t, name)
	}
	return all
}

func allGone(t *testing.T, when string, all map[string]*os.Process) {
	t.Helper()
	if len(all) == 0 {
		t.Errorf("%s: no process was started", when)
	}
	for name, p := range all {
		if alive(p) {
			t.Errorf("%s: the process in %s still runs", when, name)
		}
	}
}

func (f *fixture) records() string { return filepath.Join(filepath.Dir(f.space.Name()), ".runs") }

func (f *fixture) ownRecords() string {
	return filepath.Join(f.records(), filepath.Base(f.space.Name()))
}

func TestACommandReachesTheShellAsWritten(t *testing.T) {
	f := commanding(t, toolkit.Permissions{})
	a := f.inAnswer(t)
	for _, command := range []string{
		"cat /proc/$$/cmdline; :",
		"cat /proc/$$/cmdline; : 'single' \"double $HOME\" `true` \\$ \\\\ $(true) é\n\n: second | cat\n: <<'EOF'\n  $kept \"as\" is\\\nEOF\n",
		"  cat /proc/$$/cmdline; : --norc -c # trailing  ",
	} {
		text := a.sh(t, command, 60)
		if !strings.HasSuffix(text, "\x00"+command+"\x00") {
			t.Errorf("the shell was given %q, want it to end with %q", text, command)
		}
	}
	if text := a.sh(t, "-c", 60); !strings.Contains(text, "command not found") || !strings.Contains(text, "exit code 127") {
		t.Errorf("a command that looks like an option gave %q", text)
	}
	is(t, "the directory", a.sh(t, "pwd; pwd -P; cat", 60), f.space.Name()+"\n"+f.space.Name()+"\n")
	raw, err := f.command().Normalize(t.Context(), jsontext.Value(`{"command":" <a> && \"b\"\n","description":"x"}`))
	if got, _ := (policy.Call{Arguments: raw}).Value("command"); err != nil || got != " <a> && \"b\"\n" {
		t.Errorf("Normalize gave %s, %v", raw, err)
	}
}

func TestACommandsEnvironment(t *testing.T) {
	t.Setenv("TOOLKIT_TEST_SECRET", secret)
	t.Setenv("TOOLKIT_TEST_GIVEN", "given early")
	t.Setenv("BASH_ENV", "/absent")
	t.Setenv("LANG", "")
	t.Setenv("TZ", "UTC")
	for _, name := range []string{"LC_ALL", "LC_CTYPE"} {
		t.Setenv(name, "")
		_ = os.Unsetenv(name)
	}
	home := homeDir(t)
	marker := "echo a startup file ran\n"
	for _, name := range []string{".bashrc", ".bash_profile", ".profile"} {
		put(t, filepath.Join(home, name), marker)
	}
	put(t, filepath.Join(home, "notes"), "in the home")
	f := commanding(t, toolkit.Permissions{Env: []string{"TOOLKIT_TEST_GIVEN", "TOOLKIT_TEST_ABSENT"}})
	a := f.inAnswer(t)
	t.Setenv("TOOLKIT_TEST_GIVEN", "given = late")
	got := map[string]string{}
	for line := range strings.Lines(a.sh(t, "tr '\\0' '\\n' </proc/$$/environ", 60)) {
		name, value, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "=")
		got[name] = value
	}
	if got["USER"] == "" || got["USER"] != got["LOGNAME"] || !filepath.IsAbs(got["SHELL"]) {
		t.Errorf("USER is %q, LOGNAME %q, and SHELL %q", got["USER"], got["LOGNAME"], got["SHELL"])
	}
	want := map[string]string{
		"HOME": home, "PATH": os.Getenv("PATH"), "LANG": "C.UTF-8", "TERM": "dumb", "TZ": "UTC", "TOOLKIT_TEST_GIVEN": "given = late",
		"TMPDIR": f.path(".tmp"), "XDG_CACHE_HOME": f.path(".cache"), "npm_config_cache": f.path(".cache", "npm"),
		"USER": got["USER"], "LOGNAME": got["LOGNAME"], "SHELL": got["SHELL"],
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("the environment has %s=%s", name, got[name])
		}
	}
	for name, value := range want {
		is(t, name, got[name], value)
	}
	is(t, "the home", a.sh(t, "cat ~/notes", 60), "in the home")
	is(t, "temporary files and caches", a.sh(t, `made=$(mktemp) && dirname "$made"; echo x >"$XDG_CACHE_HOME/x" && echo cached`, 60), f.path(".tmp")+"\ncached\n")

	own := commanding(t, toolkit.Permissions{Env: []string{"TERM", "TMPDIR"}})
	t.Setenv("TERM", "the-hosts")
	t.Setenv("TMPDIR", "/the/hosts")
	is(t, "what Env names", own.inAnswer(t).sh(t, "echo $TERM $TMPDIR", 60), "the-hosts /the/hosts\n")
}

func TestACommandStillRunningIsFollowedInItsLog(t *testing.T) {
	for ending, want := range map[string]string{
		"exit 3":                "two\n[the command ended with exit code 3]\n",
		"printf three; exit 0":  "two\nthree\n[the command ended with exit code 0]\n",
		"kill -TERM $$":         "two\n[the command was ended by signal 15]\n",
		"sleep 300 & exit 0":    "two\n[the command ended with exit code 0]\n",
		"rm -r .commands; true": "",
	} {
		t.Run(ending, func(t *testing.T) {
			f := commanding(t, toolkit.Permissions{})
			a := f.inAnswer(t)
			text := a.sh(t, "echo one; "+untilGo+"echo two; "+ending, 1)
			if !strings.HasPrefix(text, "one\n[still running after 1 seconds;") {
				t.Errorf("the result is %q", text)
			}
			log := f.logIn(t, text)
			holds(t, log, "one\n")
			is(t, "fs_read", f.ok(t, "fs_read", args{"path": logNamed.FindString(text)}), "one\n")
			put(t, f.path("go"), "")
			if want == "" {
				a.stop()
				return
			}
			eventually(t, "the log says how it ended", func() bool {
				raw, _ := os.ReadFile(log)
				return strings.HasSuffix(string(raw), "]\n")
			})
			holds(t, log, "one\n"+want)
			a.stop()
			holds(t, log, "one\n"+want)
		})
	}
}

func TestTheLogSaysThatTheAnswersEndStoppedACommand(t *testing.T) {
	f := commanding(t, toolkit.Permissions{})
	a := f.inAnswer(t)
	text := a.sh(t, "printf begun; "+family, 0)
	log, all := f.logIn(t, text), f.family(t)
	only(t, f.records(), filepath.Base(f.space.Name()))
	only(t, f.ownRecords(), strings.TrimSuffix(filepath.Base(log), ".log"))
	for _, path := range []string{f.records(), f.ownRecords()} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("the records' directory %s: %v, want it closed to others", path, err)
		}
	}
	a.stop()
	allGone(t, "after the answer", all)
	holds(t, log, "begun\n[the command was stopped as the answer ended]\n")
	only(t, f.records())
}

func TestWhatACommandWritesIsShown(t *testing.T) {
	f := commanding(t, toolkit.Permissions{})
	for command, want := range map[string]string{
		"true":                           "[it succeeded, with no output]",
		"echo out; echo err >&2":         "out\nerr\n",
		"printf 'no newline'; exit 3":    "no newline\n[the command ended with exit code 3]",
		"exit 1":                         "[the command ended with exit code 1]",
		"kill -KILL $$":                  "[the command was ended by signal 9]",
		`printf 'a\377\376b\n'`:          "a�b\n[bytes that aren't valid UTF-8 are shown as �]",
		`printf 'a\0b\n'`:                "a\x00b\n",
		"echo x >/etc/toolkit-test || :": "",
	} {
		got := f.inAnswer(t).sh(t, command, 60)
		if want == "" {
			if !strings.Contains(got, "Permission denied") {
				t.Errorf("%s gave %q", command, got)
			}
			continue
		}
		is(t, command, got, want)
	}
	binary := f.inAnswer(t).sh(t, "head -c 200000 /dev/urandom", 60)
	if !utf8.ValidString(binary) || len(binary) > 120<<10 || !strings.Contains(binary, "the full log is") {
		t.Errorf("binary output gave %d bytes, valid %v", len(binary), utf8.ValidString(binary))
	}
}

func TestLongOutputIsShortenedAndItsLogKept(t *testing.T) {
	f := commanding(t, toolkit.Permissions{})
	a := f.inAnswer(t)
	short := a.sh(t, "ls .commands", 60)
	text := a.sh(t, "seq 1 100000", 60)
	if !strings.HasPrefix(text, "1\n2\n") || !strings.HasSuffix(text, "\n99999\n100000\n") || len(text) > 34<<10 {
		t.Errorf("the result has %d bytes, from %.20q", len(text), text)
	}
	found := regexp.MustCompile(`\[\.\.\. lines (\d+) to (\d+), \d+ bytes, not shown; the full log is (\S+) \.\.\.]`).FindStringSubmatch(text)
	if found == nil {
		t.Fatal("the result doesn't say what is missing")
	}
	from, _ := strconv.Atoi(found[1])
	if !strings.Contains(text, fmt.Sprintf("\n%d\n[...", from-1)) {
		t.Errorf("the line before %d isn't the last shown", from)
	}
	if next := f.ok(t, "fs_read", args{"path": found[3], "offset": from, "limit": 1}); !strings.HasPrefix(next, found[1]+"\n") {
		t.Errorf("line %d of the log is %q", from, next)
	}
	a.stop()
	raw, err := os.ReadFile(f.path(found[3]))
	if err != nil || strings.Count(string(raw), "\n") != 100000 {
		t.Errorf("the log has %d lines, %v", strings.Count(string(raw), "\n"), err)
	}
	only(t, f.path(".commands"), filepath.Base(found[3]))
	if strings.TrimSpace(short) == filepath.Base(found[3]) {
		t.Error("two commands shared a log")
	}
	only(t, f.records())
}

func TestACommandMayLeaveProcessesUntilTheAnswerEnds(t *testing.T) {
	f := commanding(t, toolkit.Permissions{})
	a := f.inAnswer(t)
	began := time.Now()
	text := a.sh(t, "sleep 300 & echo $! >child.pid; echo left", 60)
	if took := time.Since(began); took > 30*time.Second {
		t.Errorf("the call took %v, held by a process that has its output open", took)
	}
	if !strings.HasPrefix(text, "left\n[processes it started are still running") {
		t.Errorf("the result is %q", text)
	}
	child, log := f.process(t, "child.pid"), f.logIn(t, text)
	is(t, "another command", a.sh(t, "kill $(cat child.pid) 2>/dev/null || echo refused", 60), "refused\n")
	if !alive(child) {
		t.Error("the process ended before the answer did")
	}
	a.stop()
	allGone(t, "after the answer", map[string]*os.Process{"child.pid": child})
	holds(t, log, "left\n")
}

func TestACommandWhoseSupervisorWasKilledIsUnknown(t *testing.T) {
	for name, wait := range map[string]int{"as the call waits": 60, "after the call": 0} {
		t.Run(name, func(t *testing.T) {
			f := commanding(t, toolkit.Permissions{})
			a := f.inAnswer(t)
			result := make(chan string, 1)
			go func() {
				text, err := f.runIn(a.ctx, t, "run_command", args{
					"command": "echo $PPID >supervisor.pid; echo $$ >shell.pid; exec sleep 300", "description": "a test", "wait": wait,
				})
				result <- fmt.Sprint(text, err)
			}()
			shell, supervisor := f.process(t, "shell.pid"), f.process(t, "supervisor.pid")
			defer func() { _ = shell.Kill() }()
			text := ""
			if wait == 0 {
				text = <-result
			}
			if err := supervisor.Kill(); err != nil {
				t.Fatal(err)
			}
			if wait == 0 {
				log := f.logIn(t, text)
				eventually(t, "the log says so", func() bool {
					raw, _ := os.ReadFile(log)
					text = string(raw)
					return text != ""
				})
			} else {
				text = <-result
			}
			if !strings.Contains(text, "how the command ended is unknown") || !strings.Contains(text, "may still be running") {
				t.Errorf("it says %q", text)
			}
			a.stop()
		})
	}
}

func TestACancelledCallStopsItsCommandBeforeItReturns(t *testing.T) {
	f := commanding(t, toolkit.Permissions{})
	a := f.inAnswer(t)
	ctx, cancel := context.WithCancel(a.ctx)
	defer cancel()
	failed := make(chan error, 1)
	go func() {
		_, err := f.runIn(ctx, t, "run_command", args{"command": family, "description": "a test"})
		failed <- err
	}()
	all := f.family(t)
	cancel()
	if err := <-failed; !errors.Is(err, context.Canceled) {
		t.Errorf("the call returned %v", err)
	}
	allGone(t, "as the call returned", all)
	a.stop()
	only(t, f.path(".commands"))
	only(t, f.records())
}

func TestEveryWayAnAnswerEndsStopsItsCommands(t *testing.T) {
	boom := errors.New("boom")
	serve := step{"run_command", args{"command": family, "description": "serve", "wait": 0}}
	serveAndWait := step{"run_command", args{"command": family, "description": "serve", "wait": 600}}
	second := func(run func(context.Context, tool.Call) (tool.Result, error)) tool.Tool {
		return tool.Tool{Name: "second", Facts: tool.Facts{ReadOnly: true}, Run: run}
	}
	cases := map[string]struct {
		steps    []step
		adjust   func(*agent.Agent)
		second   tool.Tool
		onResult func(cancel func()) (leave bool)
		waiting  bool
		fails    bool
		raises   any
	}{
		"its normal end": {steps: []step{serve}},
		"an ask":         {steps: []step{serve, {"second", nil}}, second: tool.Tool{Name: "second", Run: func(context.Context, tool.Call) (tool.Result, error) { return tool.Result{}, nil }}},
		"its final tool": {
			steps:  []step{serve, {"second", nil}},
			adjust: func(a *agent.Agent) { a.FinalTool = "second" },
			second: second(func(context.Context, tool.Call) (tool.Result, error) { return tool.Text("done"), nil }),
		},
		"MaxCalls": {
			steps: []step{serve, {"second", nil}}, adjust: func(a *agent.Agent) { a.MaxCalls = 2 }, fails: true,
			second: second(func(context.Context, tool.Call) (tool.Result, error) { return tool.Text("done"), nil }),
		},
		"a panic": {
			steps: []step{serve, {"second", nil}}, raises: boom,
			second: second(func(context.Context, tool.Call) (tool.Result, error) { panic(boom) }),
		},
		"a break":                {steps: []step{serve}, onResult: func(func()) bool { return true }},
		"a cancel":               {steps: []step{serve}, onResult: func(cancel func()) bool { cancel(); return false }, fails: true},
		"a cancel as it waits":   {steps: []step{serveAndWait}, waiting: true, fails: true},
		"a command that did end": {steps: []step{{"run_command", args{"command": strings.TrimSuffix(family, "wait"), "description": "leave"}}}, onResult: func(func()) bool { return false }},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := commanding(t, toolkit.Permissions{})
			a := agent.Agent{Client: scripted(t, c.steps), Model: "scripted", MaxCalls: len(c.steps) + 1, Trusted: []tool.Source{f.tools}}
			if c.second.Name != "" {
				a.Trusted = append(a.Trusted, tool.List{c.second})
			}
			if c.adjust != nil {
				c.adjust(&a)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			all := map[string]*os.Process{}
			found := make(chan struct{})
			if c.waiting {
				go func() {
					defer close(found)
					defer cancel()
					for _, name := range []string{"detached.pid", "child.pid", "shell.pid"} {
						all[name] = f.process(t, name)
					}
				}()
			} else {
				close(found)
			}
			var failed error
			raised := func() (raised any) {
				defer func() { raised = recover() }()
				for e, err := range a.Run(ctx, agent.Answer{Session: f.session, Input: []protocol.Item{protocol.Message{
					Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: "go"}},
				}}}) {
					if failed = err; err != nil {
						break
					}
					switch e := e.(type) {
					case agent.ToolResult:
						if e.Call.Name != "run_command" {
							continue
						}
						if name == "a command that did end" {
							all["detached.pid"], all["child.pid"] = f.process(t, "detached.pid"), f.process(t, "child.pid")
						} else {
							all = f.family(t)
						}
						if c.onResult != nil && c.onResult(cancel) {
							return nil
						}
					case agent.AnswerEnd:
						allGone(t, "at AnswerEnd", all)
					}
				}
				return nil
			}()
			<-found
			if raised != c.raises || (failed != nil) != c.fails {
				t.Errorf("the answer raised %v and failed with %v", raised, failed)
			}
			allGone(t, "after the answer", all)
			only(t, f.records())
			if f.session.Unfinished() {
				t.Error("the session is unfinished")
			}
		})
	}
}

func TestPolicyDecidesCommands(t *testing.T) {
	run := step{"run_command", args{"command": "echo ran >made", "description": "make a file"}}
	for name, c := range map[string]struct {
		network bool
		decide  policy.Policy
		ran     bool
		asked   int
	}{
		"network off":           {ran: true},
		"network on":            {network: true, asked: 1},
		"a host's deny":         {decide: policy.Rules{{Tool: "run_command", Argument: "command", Values: []string{"echo ran >made"}, Effect: policy.Deny}}},
		"a host's ask":          {decide: policy.Rules{{Tool: "run_command", Effect: policy.Ask}}, asked: 1},
		"a host's allow":        {network: true, decide: policy.Rules{{Tool: "run_command", Effect: policy.Allow}}, ran: true},
		"a deny of another one": {decide: policy.Rules{{Tool: "run_command", Argument: "command", Values: []string{"echo"}, Effect: policy.Deny}}, ran: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := commanding(t, toolkit.Permissions{Network: c.network})
			if got, want := f.command().Facts, (tool.Facts{Destructive: true, Confined: !c.network}); got != want || f.command().Key != "command" {
				t.Errorf("it declares %+v and the key %q, want %+v", got, f.command().Key, want)
			}
			outputs, result := f.answer(t, c.decide, run)
			_, err := os.Stat(f.path("made"))
			if len(result.Pending) != c.asked || (err == nil) != c.ran {
				t.Errorf("%d calls were asked and the command ran: %v, with %q", len(result.Pending), err == nil, outputs)
			}
		})
	}
}

func TestACommandReachesTheNetworkOnlyWhenPermitted(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			c, err := listener.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	connect := fmt.Sprintf("exec 3<>/dev/tcp/127.0.0.1/%d && echo connected", listener.Addr().(*net.TCPAddr).Port)
	for _, on := range []bool{false, true} {
		t.Run(fmt.Sprintf("network %v", on), func(t *testing.T) {
			got := commanding(t, toolkit.Permissions{Network: on}).inAnswer(t).sh(t, connect, 60)
			if connected := strings.HasPrefix(got, "connected\n"); connected != on {
				t.Errorf("with Network %v the command gave %q", on, got)
			}
		})
	}
}

func TestAPlantedLinkDoesNotRedirectALog(t *testing.T) {
	f := commanding(t, toolkit.Permissions{})
	outside := dir(t)
	target := put(t, filepath.Join(outside, "target"), "kept")
	again := func(want string) string {
		t.Helper()
		ctx, group := task.NewGroup(t.Context(), task.Options{})
		defer group.Stop()
		res, err := f.command().Run(ctx, tool.Call{
			Arguments: jsontext.Value(`{"command":"echo ran >>ran; seq 1 20000","description":"x"}`), RunKey: "the same key", Scratch: f.space,
		})
		if want == "" {
			if err != nil {
				t.Fatal(err)
			}
			return f.logIn(t, res.Parts[0].(protocol.InputText).Text)
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the call gave %v, want an error that says %q", err, want)
		}
		return ""
	}
	log := again("")
	for _, to := range []string{target, filepath.Join(outside, "new"), f.path("inside"), "beside"} {
		if err := os.Remove(log); err != nil {
			t.Fatal(err)
		}
		link(t, to, log)
		again("making its log")
	}
	only(t, f.path(".commands"), filepath.Base(log))
	if err := os.RemoveAll(f.path(".commands")); err != nil {
		t.Fatal(err)
	}
	link(t, outside, f.path(".commands"))
	again("is a link and not a directory; delete it")
	only(t, outside, "target")
	holds(t, target, "kept")
	holds(t, f.path("ran"), "ran\n")
	gone(t, f.path("inside"))
	f.ok(t, "fs_delete", args{"path": ".commands"})
	again("")
}

func TestNoCommandReachesTheRecords(t *testing.T) {
	f := commanding(t, toolkit.Permissions{Write: []string{dir(t)}})
	a := f.inAnswer(t)
	text := a.sh(t, "for r in ../.runs/*/*; do cat $r; echo forged >$r; rm -f $r; done; echo x >../.runs/new; for s in ../.runs/*; do echo x >$s/new; done", 60)
	if strings.Count(text, "Permission denied") < 5 {
		t.Errorf("the command gave %q, want each attempt refused", text)
	}
	f.refused(t, "fs_list", args{"path": f.records()}, "restricted")
	a.stop()
	only(t, f.records())

	if err := f.sessions.Delete(t.Context(), f.session.ID()); err != nil {
		t.Fatal(err)
	}
	gone(t, f.space.Name())
	only(t, f.records())
	if err := os.Chmod(f.records(), 0o755); err != nil {
		t.Fatal(err)
	}
	f.session, f.space = f.another(t)
	if text, err := f.runIn(f.inAnswer(t).ctx, t, "run_command", args{"command": "echo ran", "description": "x"}); err == nil || !strings.Contains(err.Error(), "only the current user") {
		t.Errorf("with records open to others, the call gave %q, %v", text, err)
	}
}

func TestACommandRunsOnlyInAnAnswer(t *testing.T) {
	f := commanding(t, toolkit.Permissions{})
	a := f.inAnswer(t)
	a.stop()
	for when, ctx := range map[string]context.Context{"outside an answer": t.Context(), "after the answer": a.ctx} {
		if text, err := f.runIn(ctx, t, "run_command", args{"command": "echo ran >made", "description": "x"}); err == nil {
			t.Errorf("%s the call gave %q", when, text)
		}
	}
	gone(t, f.path("made"))
	gone(t, f.records())
}

func TestWrongCommandArgumentsAreRefused(t *testing.T) {
	f := commanding(t, toolkit.Permissions{})
	for raw, want := range map[string]string{
		`{"description":"x"}`:                               "command is missing",
		`{"command":" \n","description":"x"}`:               "command is missing",
		`{"command":"a\u0000b","description":"x"}`:          "zero byte",
		`{"command":"true"}`:                                "description is missing",
		`{"command":"true","description":"x","wait":-1}`:    "wait is -1, and it takes 0 to 600 seconds",
		`{"command":"true","description":"x","wait":601}`:   "wait is 601, and it takes 0 to 600 seconds",
		`{"command":"true","description":"x","timeout":60}`: "timeout",
	} {
		if got, err := f.command().Normalize(t.Context(), jsontext.Value(raw)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s became %s, %v, want an error that says %q", raw, got, err, want)
		}
	}
}

func TestTheCommandToolDescribesItself(t *testing.T) {
	project := dir(t)
	put(t, filepath.Join(project, "deep", "closed"), secret)
	plain := commanding(t, toolkit.Permissions{}).command()
	f := commanding(t, toolkit.Permissions{Write: []string{project}, Restrict: []string{filepath.Join(project, "deep", "closed")}, Network: true})
	for _, c := range []struct {
		tool        tool.Tool
		says, omits []string
	}{
		{plain, []string{"Runs a command in bash (/", "It has no network.", "$TMPDIR", "no terminal", "end with your answer"}, []string{"can't create", project}},
		{f.command(), []string{"It has the network.", "may write only there, and in " + project + ".", "can't create, delete, or rename", project + ", " + filepath.Join(project, "deep") + "."}, []string{"no network"}},
	} {
		for _, want := range c.says {
			if !strings.Contains(c.tool.Description, want) {
				t.Errorf("the description doesn't say %q: %s", want, c.tool.Description)
			}
		}
		for _, other := range c.omits {
			if strings.Contains(c.tool.Description, other) {
				t.Errorf("the description says %q: %s", other, c.tool.Description)
			}
		}
		var schema struct {
			Properties map[string]struct{ Minimum, Maximum, Default int } `json:"properties"`
			Required   []string                                           `json:"required"`
		}
		if err := json.Unmarshal(c.tool.Parameters, &schema, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatal(err)
		}
		if wait := schema.Properties["wait"]; wait.Maximum != 600 || wait.Default != 120 || !slices.Equal(schema.Required, []string{"command", "description"}) {
			t.Errorf("the schema is %s", c.tool.Parameters)
		}
	}
}

func TestTheShellIsFoundAsTheToolIsMade(t *testing.T) {
	commanding(t, toolkit.Permissions{})
	kit, err := toolkit.New(toolkit.Permissions{})
	if err != nil {
		t.Fatal(err)
	}
	bin := dir(t)
	t.Setenv("PATH", bin)
	t.Setenv("SHELL", "/bin/bash")
	if _, err := kit.Command(); err == nil || !strings.Contains(err.Error(), "no shell") {
		t.Errorf("with no shell, Command gave %v", err)
	}
	f := setUp(t, toolkit.Permissions{})
	f.ok(t, "fs_write", args{"path": "file", "content": "x"})
	link(t, "/bin/sh", filepath.Join(bin, "sh"))
	command, err := kit.Command()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(command.Description, "Runs a command in sh ("+filepath.Join(bin, "sh")+")") {
		t.Errorf("the description is %s", command.Description)
	}
	f.tools = append(f.tools, command)
	is(t, "sh", f.inAnswer(t).sh(t, "-c 2>/dev/null; echo $0 $SHELL", 60), filepath.Join(bin, "sh")+" "+filepath.Join(bin, "sh")+"\n")
}
