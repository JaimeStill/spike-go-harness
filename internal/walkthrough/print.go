package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"os"
	"path/filepath"
	"strings"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
)

func printAnswer(s *session.Session, events iter.Seq2[agent.Event, error]) (ran bool, err error) {
	fmt.Printf("session %s\n", s.ID())
	for e, err := range events {
		if err != nil {
			return ran, err
		}
		switch e := e.(type) {
		case agent.ToolResult:
			ran = true
		case agent.Appended:
			for _, entry := range e.Entries {
				printEntry("+", entry)
			}
		}
	}
	return ran, nil
}

func (h host) printSession(ctx context.Context, s *session.Session) error {
	origin, err := h.sessions.Origin(ctx, s.ID())
	if err != nil {
		return err
	}
	fmt.Printf("session %s%s\n", s.ID(), originText(origin))
	current := map[string]bool{}
	for _, e := range s.Branch() {
		current[e.ID] = true
	}
	for e, err := range h.sessions.Read(ctx, s.ID(), 0) {
		if err != nil {
			return err
		}
		mark := " "
		if current[e.ID] {
			mark = "*"
		}
		printEntry(mark, e)
	}
	printWaiting(s)
	return printScratch(s)
}

func printWaiting(s *session.Session) bool {
	pending := s.Waiting().Pending
	for _, p := range pending {
		fmt.Printf("waiting: entry %s, call %s, %s %s", p.Entry, p.Call.CallID, p.Call.Name, p.Arguments)
		if p.Always != nil {
			fmt.Printf("; always would %s", ruleText(*p.Always))
		}
		fmt.Println()
	}
	return len(pending) > 0
}

func printScratch(s *session.Session) error {
	scratch, err := s.Scratch()
	if err != nil {
		return err
	}
	defer func() { _ = scratch.Close() }()
	files, err := fs.ReadDir(scratch.FS(), ".")
	if err != nil {
		return err
	}
	fmt.Printf("scratch %s: %d files\n", scratch.Name(), len(files))
	return nil
}

func printScratchDirectories(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, e := range entries {
		fmt.Printf("scratch %s\n", filepath.Join(dir, e.Name()))
	}
	return nil
}

func printEntry(mark string, e session.Entry) {
	fmt.Printf("  %s %s  %s\n", mark, e.ID, dataText(e.Data))
}

func dataText(data session.Data) string {
	switch data := data.(type) {
	case session.Item:
		if data.Answers != "" {
			return itemText(data.Item) + "; answers entry " + data.Answers
		}
		return itemText(data.Item)
	case session.Response:
		return fmt.Sprintf("response: model call %d, %d tokens", data.Call, data.Usage.TotalTokens)
	case session.Usage:
		return fmt.Sprintf("usage: %s, %d tokens", data.Model, data.Tokens.TotalTokens)
	case session.Stop:
		return "stop: " + stopText(data)
	case session.Begin:
		return "begin"
	case session.ToolStart:
		return fmt.Sprintf("tool start: entry %s, arguments %s, run key %s", data.Entry, data.Arguments, data.RunKey)
	case session.Clearing:
		return "clearing: entries " + strings.Join(data.Outputs, ", ")
	case session.Checkpoint:
		return fmt.Sprintf("checkpoint: keeps from entry %s, %d tokens before and %d after: %s", data.First, data.Before, data.After, data.Summary)
	case session.Pin:
		if data.Key == "" {
			return "pin: entry " + data.Entry
		}
		return fmt.Sprintf("pin: entry %s as %s, version %q", data.Entry, data.Key, data.Version)
	case session.End:
		return "end: " + string(data.Outcome)
	}
	return fmt.Sprintf("%T", data)
}

func stopText(stop session.Stop) string {
	var waits []string
	for _, p := range stop.Pending {
		waits = append(waits, "pending entry "+p.Entry)
	}
	for _, c := range stop.Suspended {
		waits = append(waits, "suspended entry "+c.Entry)
	}
	return strings.Join(waits, ", ")
}

func itemText(item protocol.Item) string {
	switch item := item.(type) {
	case protocol.Message:
		return string(item.Role) + ": " + partsText(item.Content)
	case protocol.FunctionCall:
		return fmt.Sprintf("call %s: %s %s", item.CallID, item.Name, item.Arguments)
	case protocol.FunctionCallOutput:
		return fmt.Sprintf("output of %s: %s%s", item.CallID, item.Output, partsText(item.OutputParts))
	}
	return fmt.Sprintf("%T", item)
}

func partsText(parts []protocol.ContentPart) string {
	var text strings.Builder
	for _, p := range parts {
		switch p := p.(type) {
		case protocol.InputText:
			text.WriteString(p.Text)
		case protocol.OutputText:
			text.WriteString(p.Text)
		}
	}
	return text.String()
}

func originText(origin session.Origin) string {
	if fork, ok := origin.(session.Fork); ok {
		return fmt.Sprintf(", a fork of %s with %d entries copied", fork.Session, fork.Copied)
	}
	return ""
}

func ruleText(r policy.Rule) string {
	if r.Argument == "" {
		return fmt.Sprintf("%s %s", r.Effect, r.Tool)
	}
	return fmt.Sprintf("%s %s when %s is %s", r.Effect, r.Tool, r.Argument, strings.Join(r.Values, " or "))
}
