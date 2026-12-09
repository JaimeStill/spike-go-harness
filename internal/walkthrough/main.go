// Command walkthrough uses the harness as a host would, one step per run, so a person can watch a
// session stop on an approval, outlive its process, resume, branch, fork, and be deleted. A second path
// kills the process inside an answer, finds the session it left unfinished, and continues it. The model
// is a script in the process, so it needs no key and no network. It keeps everything in the directory it
// is given, and each step prints the command of the next.
//
// Run it from the repository's root, and start with either of:
//
//	go run ./internal/walkthrough DIR start
//	go run ./internal/walkthrough DIR crash safe
//
// A crash is a real one: the process sends itself a kill, which go run reports as "signal: killed". The
// tools of that path write each run to runs.log in the session's scratch, with its process and run key,
// so what ran is shown from their record as well as from the session.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"
)

const (
	program = "go run ./internal/walkthrough"
	scope   = "rules/walkthrough"
	request = "publish home"
	recall  = "what did I ask?"
)

var usage = `usage: ` + program + ` DIR COMMAND

  start                          create a session and ask it to publish a page
  show SESSION                   show a session's entries and waiting calls
  approve SESSION once|always    approve the waiting calls and resume
  ask SESSION TEXT               ask for "publish PAGE", "run TOOL, TOOL", or anything else
  branch SESSION ENTRY           move to an earlier entry
  fork SESSION ENTRY             copy the path to an entry into a new session
  list                           list the sessions and the rules
  delete SESSION                 delete a session

  crash POINT                    start a session, and kill the process inside its answer
  unfinished                     list the sessions whose answer began and hasn't ended
  continue SESSION               continue an unfinished session

POINT is where the process is killed:
` + pointsText()

type host struct {
	dir      string
	sessions session.Sessions
	rules    policy.StoredRules
	agent    agent.Agent
}

var commands = map[string]struct {
	args int
	run  func(h host, ctx context.Context, args []string) error
}{
	"start":   {0, host.start},
	"show":    {1, host.show},
	"approve": {2, host.approve},
	"ask":     {2, host.ask},
	"branch":  {2, host.branch},
	"fork":    {2, host.fork},
	"list":    {0, host.list},
	"delete":  {1, host.delete},

	"crash":      {1, host.crash},
	"unfinished": {0, host.unfinished},
	"continue":   {1, host.takeUp},
}

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) (err error) {
	if len(args) < 2 {
		return errors.New(usage)
	}
	command, ok := commands[args[1]]
	if !ok || len(args)-2 != command.args {
		return errors.New(usage)
	}
	stored, err := jsonl.Open(filepath.Join(args[0], "store"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, stored.Close()) }()
	client, err := ai.New("http://scripted.invalid/v1", &http.Client{Transport: scripted{}}, completions.New(completions.Options{}), ai.Options{})
	if err != nil {
		return err
	}
	rules := policy.StoredRules{Streams: stored.Streams(), Scopes: []string{scope}}
	h := host{
		dir:      args[0],
		sessions: session.Sessions{Streams: stored.Streams(), ScratchDir: filepath.Join(args[0], "scratch")},
		rules:    rules,
		agent: agent.Agent{
			Client: client, Model: "scripted", MaxCalls: 4, MaxReruns: 2, Policy: rules,
		},
	}
	h.agent.Trusted = h.tools("")
	fmt.Printf("process %d\n", os.Getpid())
	return command.run(h, ctx, args[2:])
}

func (h host) start(ctx context.Context, _ []string) error {
	s, err := h.sessions.Create(ctx)
	if err != nil {
		return err
	}
	return h.answer(ctx, s, request)
}

func (h host) ask(ctx context.Context, args []string) error {
	s, err := h.sessions.Open(ctx, args[0])
	if err != nil {
		return err
	}
	return h.answer(ctx, s, args[1])
}

func (h host) answer(ctx context.Context, s *session.Session, text string) error {
	before, asked := s.Last()
	ran, err := printAnswer(s, h.agent.Run(ctx, question(s, text)))
	switch {
	case err != nil:
		return err
	case printWaiting(s):
		h.next("in a new process, see what waits", "show %s", s.ID())
	case ran && asked:
		h.next("go back to before this question", "branch %s %s", s.ID(), before.ID)
	default:
		last, _ := s.Last()
		h.next("copy this branch into a session of its own", "fork %s %s", s.ID(), last.ID)
	}
	return nil
}

func question(s *session.Session, text string) agent.Answer {
	return agent.Answer{Session: s, Input: []protocol.Item{
		protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: text}}},
	}}
}

func (h host) approve(ctx context.Context, args []string) error {
	if args[1] != "once" && args[1] != "always" {
		return errors.New(usage)
	}
	s, err := h.sessions.Open(ctx, args[0])
	if err != nil {
		return err
	}
	var decisions []agent.Decision
	for _, p := range s.Waiting().Pending {
		if args[1] == "always" && p.Always != nil {
			id, err := h.rules.Add(ctx, scope, *p.Always)
			if err != nil {
				return err
			}
			fmt.Printf("rule %s: %s\n", id, ruleText(*p.Always))
		}
		decisions = append(decisions, agent.Decision{Entry: p.Entry, Approve: true})
	}
	resumed := h.agent.Resume(ctx, agent.Answer{Session: s}, decisions)
	if s.Unfinished() {
		return h.settle(s, resumed)
	}
	if _, err := printAnswer(s, resumed); err != nil {
		return err
	}
	printWaiting(s)
	h.next("ask for the same again; only an always approval lets it run unasked", "ask %s %q", s.ID(), request)
	return nil
}

func (h host) branch(ctx context.Context, args []string) error {
	s, err := h.sessions.Open(ctx, args[0])
	if err != nil {
		return err
	}
	if err := s.Move(ctx, args[1]); err != nil {
		return err
	}
	if err := h.printSession(ctx, s); err != nil {
		return err
	}
	h.next("ask on the new branch, whose model sees only the * entries", "ask %s %q", s.ID(), recall)
	return nil
}

func (h host) fork(ctx context.Context, args []string) error {
	s, err := h.sessions.Open(ctx, args[0])
	if err != nil {
		return err
	}
	forked, err := s.Fork(ctx, h.sessions, args[1])
	if err != nil {
		return err
	}
	if err := h.printSession(ctx, forked); err != nil {
		return err
	}
	h.next("see both sessions", "list")
	return nil
}

func (h host) show(ctx context.Context, args []string) error {
	s, err := h.sessions.Open(ctx, args[0])
	if err != nil {
		return err
	}
	if err := h.printSession(ctx, s); err != nil {
		return err
	}
	if len(s.Waiting().Pending) > 0 {
		h.next("approve the call, once or always, and resume", "approve %s always", s.ID())
	} else if s.Unfinished() {
		h.next("continue its unfinished answer", "continue %s", s.ID())
	} else {
		h.next("ask it something, or remove "+h.dir+" to finish", "ask %s %q", s.ID(), recall)
	}
	return nil
}

func (h host) list(ctx context.Context, _ []string) error {
	var ids []string
	for id, err := range h.sessions.List(ctx, "") {
		if err != nil {
			return err
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var forked, orphan string
	for _, id := range ids {
		origin, err := h.sessions.Origin(ctx, id)
		if err != nil {
			return err
		}
		fmt.Printf("session %s%s\n", id, originText(origin))
		if fork, ok := origin.(session.Fork); ok {
			if slices.Contains(ids, fork.Session) {
				forked = fork.Session
			} else {
				orphan = id
			}
		}
	}
	rules, err := h.rules.InForce(ctx, scope)
	if err != nil {
		return err
	}
	for _, r := range rules {
		fmt.Printf("rule %s: %s\n", r.ID, ruleText(r.Rule))
	}
	if err := printScratchDirectories(h.sessions.ScratchDir); err != nil {
		return err
	}
	switch {
	case forked != "":
		h.next("delete the session the fork came from", "delete %s", forked)
	case orphan != "":
		h.next("see that the fork is whole without the session it came from", "show %s", orphan)
	default:
		h.next("start a session", "start")
	}
	return nil
}

func (h host) delete(ctx context.Context, args []string) error {
	if err := h.sessions.Delete(ctx, args[0]); err != nil {
		return err
	}
	fmt.Printf("deleted %s\n", args[0])
	h.next("see what is left", "list")
	return nil
}

func (h host) next(why, command string, args ...any) {
	fmt.Printf("\nnext, %s:\n  %s %s %s\n", why, program, h.dir, fmt.Sprintf(command, args...))
}
