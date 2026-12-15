package toolkit

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/JaimeStill/spike-go-harness/internal/filetext"
	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit/internal/sandbox"
)

const (
	commandName = "run_command"
	defaultWait = 120
	maxWait     = 600
)

var supported = sandbox.Check

type commandArguments struct {
	Command     string `json:"command"`
	Description string `json:"description"`
	Wait        *int   `json:"wait,omitzero"`
}

func (a *commandArguments) check(string) error {
	switch {
	case strings.TrimSpace(a.Command) == "":
		return errors.New("command is missing")
	case strings.ContainsRune(a.Command, 0):
		return errors.New("command has a zero byte")
	case strings.TrimSpace(a.Description) == "":
		return errors.New("description is missing")
	case a.Wait != nil && (*a.Wait < 0 || *a.Wait > maxWait):
		return fmt.Errorf("wait is %d, and it takes 0 to %d seconds; a command still running then goes on", *a.Wait, maxWait)
	}
	return nil
}

func (a *commandArguments) wait() time.Duration {
	if a.Wait == nil {
		return defaultWait * time.Second
	}
	return time.Duration(*a.Wait) * time.Second
}

type shell struct {
	path string
	args []string
}

func findShell() (shell, error) {
	if path, err := exec.LookPath("bash"); err == nil {
		return shell{path: path, args: []string{"--noprofile", "--norc", "-c", "--"}}, nil
	}
	if path, err := exec.LookPath("sh"); err == nil {
		return shell{path: path, args: []string{"-c", "--"}}, nil
	}
	return shell{}, errors.New("neither bash nor sh is in a directory that the host's PATH names")
}

// Command returns the command tool, run_command, which runs a command in the machine's shell while the
// kernel holds it, and everything it starts, to the Permissions. It fails with the reason when this
// machine's kernel can't do that, which takes Linux 6.12 or later with Landlock, on amd64 or arm64, and
// when the host's PATH has neither bash nor sh. No command ever runs unconfined, and Files needs none of
// this.
//
// The tool names its command argument as its key and declares that it is destructive. With
// Permissions.Network off it also declares that it is confined, so policy.Default allows it, and with it
// on policy.Default asks. Its description names the Write places, and the directories in them whose
// entries a command can't change, as Permissions.Write says, both as they are when Command runs. Such a
// directory that appears later is missing from it, as is one that holds a session's space. The Run panics
// when its Call has no Scratch, and runs nothing when its context belongs to no answer.
//
// # The shell
//
// The shell is bash, or sh where there is no bash, as the host's PATH finds it when Command runs, whatever
// the user's own shell is. It reads no profile or rc file. The model's text reaches it as one argument,
// unchanged. A command starts in the session's space, with no input and no terminal, and in the
// environment that Permissions.Env describes.
//
// # Waiting
//
// A call waits for its command up to 120 seconds, or as long as the model asks, up to 600. A command still
// running then goes on in the background. The answer doesn't wait for it, and no other command can signal
// it. A command that ends and leaves processes running, as "server &" does, leaves them to go on in the
// same way, and the result says so.
//
// All of them are stopped as the answer ends, however it ends and however they detached themselves,
// before it reports its end. A call that is cancelled stops its command, and everything the command
// started, before it returns. "When the harness dies" says what follows a crash. The exception is a run
// whose supervisor, the process named sandbox, was killed from outside, as by the system when memory runs
// out: its command may go on, still confined, and the result or the log says that the result is unknown.
//
// # The output
//
// A command's output and errors go to one file, .commands/<id>.log in the session's space, where <id> is
// derived from the call's RunKey. The result shows it whole up to 32 KiB, and otherwise its start and end.
// The log stays when the output was shortened, or when the command or a process it left was still running.
// Otherwise it is removed as the answer's next command starts or the answer ends. When a command that was
// still running ends, a last line is added that says how. The size of a log has no limit.
//
// # When the harness dies
//
// A command goes on when the harness's process dies while its call waits for it. The next answer on the
// session, in any process, collects the result through the tool's Collect, and never starts the command
// again. The result reads as the first one would have, with the same log, and the wait starts over. A
// command still running after it goes on until that answer ends. These are the differences:
//
//   - A command is stopped when its call's wait passes with no harness to collect it, and the result says
//     so. When it had ended by then and left processes, they are stopped, and the result says that.
//   - When the run left no record, the model reads that the call was interrupted and may have run. That is
//     so when the harness died just before it started the command, and when it died as the answer ended,
//     after it removed the record and before the output was stored.
//   - When the record has no result, because the supervisor was killed too or never started, the result
//     shows the log and says that the command may have run, and may still be running.
//   - When the log is gone, the result says so and how the command ended.
//
// Once its call has returned, what still runs is stopped within about a second of the harness's death. Its
// log then has no last line.
//
// When the policy now denies the call, its command is stopped. Without Collect, as when the toolkit is an
// untrusted source, the command goes on until its wait has passed. Two harnesses may collect one command at
// the same time: each reads the whole result, and the command is stopped only as the last of them is done
// with it.
//
// # The records
//
// Beside the sessions' spaces, in .runs, where no command and no file tool reaches, each session has a
// directory named as its space is, with a small file for each run that records how it ended. A run's file
// is removed as its log would be, as the answer's next command starts or the answer ends, and an empty
// directory goes with it. A harness that is killed leaves the files of its last command and of those still
// running. They go as the next answer on the session that runs or collects a command ends, which also stops
// what still runs of them, and keeps their logs. Deleting a session leaves its directory in .runs, which
// goes as the next command of any session in the same location starts.
func (t *Toolkit) Command() (tool.Tool, error) {
	if err := supported(); err != nil {
		return tool.Tool{}, fmt.Errorf("toolkit: commands can't be held to the permissions: %w", err)
	}
	found, err := findShell()
	if err != nil {
		return tool.Tool{}, fmt.Errorf("toolkit: there is no shell to run commands: %w", err)
	}
	fixed, err := t.fixed()
	if err != nil {
		return tool.Tool{}, fmt.Errorf("toolkit: reading where commands may write: %w", err)
	}
	return decoding(t, tool.Tool{
		Name:        commandName,
		Description: t.describeCommand(found, fixed),
		Parameters: jsontext.Value(fmt.Sprintf(`{"type":"object","properties":{`+
			`"command":{"type":"string","description":"The command, as you would type it in %s. It may have several lines."},`+
			`"description":{"type":"string","description":"What it does, in a few words, for the person who may be asked to approve it."},`+
			`"wait":{"type":"integer","minimum":0,"maximum":%d,"default":%d,"description":"How long to wait for it to end, in seconds, not milliseconds: from 0 to %d, and %d when omitted. One still running then goes on in the background."}},`+
			`"required":["command","description"],"additionalProperties":false}`, filepath.Base(found.path), maxWait, defaultWait, maxWait, defaultWait)),
		Key:   "command",
		Facts: tool.Facts{Destructive: true, Confined: !t.network},
		Collect: func(ctx context.Context, call tool.Call) (tool.Result, error) {
			requireScratch(commandName, call)
			a, err := decode[commandArguments](t, commandName, call.Arguments)
			if err != nil {
				return tool.Result{}, uncollected(err)
			}
			text, err := t.collect(ctx, call, a)
			if err != nil {
				return tool.Result{}, err
			}
			return tool.Text(text), nil
		},
	}, func(ctx context.Context, call tool.Call, a commandArguments) (tool.Result, error) {
		text, err := t.command(ctx, call, found, a)
		if err != nil {
			return tool.Result{}, err
		}
		return tool.Text(text), nil
	}), nil
}

func (t *Toolkit) describeCommand(found shell, fixed []string) string {
	network := "It has no network."
	if t.network {
		network = "It has the network."
	}
	parts := []string{
		fmt.Sprintf("Runs a command in %s (%s).", filepath.Base(found.path), filetext.Label(found.path)),
		"Each starts in a new shell in your space, the session's own directory, and may write only there" + t.places.alsoWrite() + ".",
		"For temporary files use $TMPDIR, not /tmp.",
		network,
		"It has no input and no terminal, so a program that needs one fails.",
		"A command still running after the wait goes on, and the result names its log. No other command can stop it; it and everything it started end with your answer.",
		"Long output is shortened to its start and end, and the result names the full log.",
	}
	if len(fixed) > 0 {
		names := make([]string, len(fixed))
		for i, path := range fixed {
			names[i] = filetext.Label(path)
		}
		parts = append(parts, "Directly in these directories a command can't create, delete, or rename anything, though it can change the files there and work in the other directories below: "+strings.Join(names, ", ")+".")
	}
	return strings.Join(parts, " ")
}
