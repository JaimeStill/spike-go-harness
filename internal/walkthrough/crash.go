package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"os"
	"slices"
	"strings"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const runsFile = "runs.log"

type point struct {
	name, where string
	request     string
	tool        string
	at          func(agent.Event) bool
}

var points = []point{
	{name: "model", where: "in the first model call", request: recall, at: is[agent.ModelEvent]},
	{name: "safe", where: "in a replay-safe tool, after another finished", request: "run build, upload", tool: "upload"},
	{name: "unsafe", where: "in a tool that isn't replay-safe, after another finished", request: "run build, notify", tool: "notify"},
	{name: "approved", where: "in a call that was approved, after another finished", request: "run build, send", tool: "send"},
	{name: "waiting", where: "in a tool, while another call waits for approval", request: "run send, notify", tool: "notify"},
	{name: "turns", where: "between a turn and the next model call", request: "run build", at: is[agent.TurnEnd]},
	{name: "always", where: "in a tool that kills every process that runs it", request: "run build, detonate"},
}

func is[E agent.Event](e agent.Event) bool {
	_, ok := e.(E)
	return ok
}

func pointsText() string {
	var lines strings.Builder
	for _, p := range points {
		fmt.Fprintf(&lines, "\n  %-30s %s", p.name, p.where)
	}
	return lines.String()
}

func (h host) tools(kills string) []tool.Source {
	list := tool.List{publish}
	for _, t := range []tool.Tool{
		{Name: "build", Description: "Builds the site.", Facts: tool.Facts{ScratchOnly: true}},
		{Name: "upload", Description: "Uploads the site.", Facts: tool.Facts{ScratchOnly: true, ReplaySafe: true}},
		{Name: "notify", Description: "Notifies the readers.", Facts: tool.Facts{ScratchOnly: true}},
		{Name: "send", Description: "Sends the invoice."},
		{Name: "detonate", Description: "Kills its process.", Facts: tool.Facts{ScratchOnly: true, ReplaySafe: true}},
	} {
		t.Run = func(_ context.Context, call tool.Call) (tool.Result, error) {
			if err := record(call, t.Name, "started"); err != nil {
				return tool.Result{}, err
			}
			if t.Name == kills || t.Name == "detonate" {
				h.die("in " + t.Name)
			}
			if err := record(call, t.Name, "finished"); err != nil {
				return tool.Result{}, err
			}
			return tool.Text(t.Name + " finished"), nil
		}
		list = append(list, t)
	}
	return []tool.Source{list}
}

func record(call tool.Call, name, what string) error {
	f, err := call.Scratch.OpenFile(runsFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "process %d %s %s, %s, run key %s\n", os.Getpid(), what, call.ID, name, call.RunKey)
	return errors.Join(err, f.Close())
}

func (h host) die(where string) {
	fmt.Printf("process %d kills itself %s\n", os.Getpid(), where)
	h.next("in a new process, list the sessions left unfinished", "unfinished")
	self, err := os.FindProcess(os.Getpid())
	if err == nil {
		err = self.Kill()
	}
	if err != nil {
		panic(err)
	}
	select {}
}

func (h host) dyingAt(p point, events iter.Seq2[agent.Event, error]) iter.Seq2[agent.Event, error] {
	return func(yield func(agent.Event, error) bool) {
		for e, err := range events {
			if p.at != nil && p.at(e) {
				h.die(p.where)
			}
			if !yield(e, err) {
				return
			}
		}
	}
}

func (h host) crash(ctx context.Context, args []string) error {
	i := slices.IndexFunc(points, func(p point) bool { return p.name == args[0] })
	if i < 0 {
		return errors.New(usage)
	}
	p := points[i]
	h.agent.Trusted = h.tools(p.tool)
	s, err := h.sessions.Create(ctx)
	if err != nil {
		return err
	}
	if _, err := printAnswer(s, h.dyingAt(p, h.agent.Run(ctx, question(s, p.request)))); err != nil {
		return err
	}
	if printWaiting(s) {
		var decisions []agent.Decision
		for _, waiting := range s.Waiting().Pending {
			fmt.Printf("approving call %s once\n", waiting.Call.CallID)
			decisions = append(decisions, agent.Decision{CallID: waiting.Call.CallID, Approve: true})
		}
		if _, err := printAnswer(s, h.agent.Resume(ctx, agent.Answer{Session: s}, decisions)); err != nil {
			return err
		}
	}
	return fmt.Errorf("the answer ended without reaching the point %s", p.name)
}

func (h host) unfinished(ctx context.Context, _ []string) error {
	var first string
	for id, err := range h.sessions.List(ctx, "") {
		if err != nil {
			return err
		}
		s, err := h.sessions.Open(ctx, id)
		if err != nil {
			return err
		}
		if !s.Unfinished() {
			continue
		}
		fmt.Printf("session %s is unfinished\n", id)
		printOpen(s)
		if err := printRuns(s); err != nil {
			return err
		}
		if first == "" {
			first = id
		}
	}
	if first != "" {
		h.next("continue it in a new process", "continue %s", first)
		return nil
	}
	fmt.Println("no session is unfinished")
	fmt.Printf("\nnext, crash an answer at one of these points, or remove %s to finish:\n", h.dir)
	for _, p := range points {
		fmt.Printf("  %s %s crash %s\n", program, h.dir, p.name)
	}
	return nil
}

func (h host) takeUp(ctx context.Context, args []string) error {
	s, err := h.sessions.Open(ctx, args[0])
	if err != nil {
		return err
	}
	if len(s.Waiting().Pending) > 0 {
		fmt.Printf("session %s can't continue until its waiting calls are decided\n", s.ID())
		printOpen(s)
		h.next("approve what waits, and settle any other open call", "approve %s once", s.ID())
		return nil
	}
	if !s.Unfinished() {
		return fmt.Errorf("session %s isn't unfinished, so there is nothing to continue", s.ID())
	}
	return h.settle(s, h.agent.Run(ctx, agent.Answer{Session: s}))
}

func (h host) settle(s *session.Session, events iter.Seq2[agent.Event, error]) error {
	printOpen(s)
	open, before := s.Unanswered(), len(s.Branch())
	if _, err := printAnswer(s, events); err != nil {
		return err
	}
	for _, call := range open {
		fmt.Printf("settled: %s, %s, %s\n", call.Call.CallID, call.Call.Name, settledText(call, s.Branch()[before:]))
	}
	if err := printRuns(s); err != nil {
		return err
	}
	if printWaiting(s) {
		h.next("approve what waits", "approve %s once", s.ID())
		return nil
	}
	h.next("see what is still unfinished", "unfinished")
	return nil
}

func settledText(call session.OpenCall, added []session.Entry) string {
	ran, output := "wasn't run", "it has no output yet"
	if call.State == session.CutOff {
		ran = "wasn't run again"
	}
	for _, e := range added {
		switch data := e.Data.(type) {
		case session.ToolStart:
			if data.Entry != call.Entry {
				continue
			}
			ran = "ran with run key " + data.RunKey
			if data.RunKey == call.RunKey {
				ran = "ran again with the same run key, " + data.RunKey
			}
		case session.Item:
			if out, ok := data.Item.(protocol.FunctionCallOutput); ok && out.CallID == call.Call.CallID {
				output = "its output is " + out.Output + partsText(out.OutputParts)
			}
		}
	}
	return fmt.Sprintf("was %s: it %s, and %s", call.State, ran, output)
}

func printOpen(s *session.Session) {
	for _, call := range s.Unanswered() {
		fmt.Printf("open: %s, %s, %s", call.Call.CallID, call.Call.Name, call.State)
		if call.State == session.CutOff {
			fmt.Printf(" in run %d, run key %s", call.Starts, call.RunKey)
		}
		fmt.Println()
	}
}

func printRuns(s *session.Session) error {
	scratch, err := s.Scratch()
	if err != nil {
		return err
	}
	defer func() { _ = scratch.Close() }()
	runs, err := scratch.ReadFile(runsFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Println("the tools recorded:")
	for line := range strings.Lines(string(runs)) {
		fmt.Print("  ", line)
	}
	return nil
}
