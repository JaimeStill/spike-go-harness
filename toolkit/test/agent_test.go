package toolkit_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"iter"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit"
	"github.com/JaimeStill/spike-go-harness/toolkit/internal/toolkittest"
)

var frame = toolkittest.Frame

type step struct {
	name string
	args args
}

func scripted(t *testing.T, steps []step) *ai.Client {
	t.Helper()
	e := aitest.Serve(t, aitest.Routes{ChatCompletions: func(_ context.Context, req aitest.ChatRequest) aitest.Reply {
		delta, finish := map[string]any{"role": "assistant", "content": "Done."}, "stop"
		if req.Arrival <= len(steps) {
			next := steps[req.Arrival-1]
			raw, err := json.Marshal(next.args)
			if err != nil {
				t.Error(err)
			}
			delta, finish = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{
				"index": 0, "id": "c", "type": "function", "function": map[string]any{"name": next.name, "arguments": string(raw)},
			}}}, "tool_calls"
		}
		return aitest.RawReply{Frames: []aitest.Frame{
			frame(t, map[string]any{"index": 0, "delta": delta, "finish_reason": nil}),
			frame(t, map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": finish}),
			{Data: "[DONE]"},
		}}
	}})
	client, err := ai.New(e.URL(), &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}, completions.New(completions.Options{}), ai.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func (f *fixture) answer(t *testing.T, decide policy.Policy, steps ...step) (outputs []string, result agent.Result) {
	t.Helper()
	a := agent.Agent{Client: scripted(t, steps), Model: "scripted", MaxCalls: len(steps) + 1, Trusted: []tool.Source{f.tools}, Policy: decide}
	in := agent.Answer{Session: f.session, Input: []protocol.Item{protocol.Message{
		Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: "go"}},
	}}}
	return collect(t, a.Run(t.Context(), in))
}

func collect(t *testing.T, events iter.Seq2[agent.Event, error]) (outputs []string, result agent.Result) {
	t.Helper()
	for e, err := range events {
		if err != nil {
			t.Fatal(err)
		}
		switch e := e.(type) {
		case agent.ToolResult:
			text := e.Output.Output
			for _, part := range e.Output.OutputParts {
				text += part.(protocol.InputText).Text
			}
			outputs = append(outputs, text)
		case agent.AnswerEnd:
			result = e.Result
		}
	}
	return outputs, result
}

func TestAnAgentUsesTheFileToolsWithoutAsking(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	put(t, filepath.Join(f.home, ".ssh", "id"), secret)
	outputs, result := f.answer(t, nil,
		step{"fs_write", args{"path": "src/main.go", "content": "package main\n"}},
		step{"fs_edit", args{"path": "src/main.go", "old": "main", "new": "lib"}},
		step{"fs_list", args{"depth": 2}},
		step{"fs_search", args{"pattern": "lib"}},
		step{"fs_read", args{"path": "src/main.go"}},
		step{"fs_read", args{"path": "~/.ssh/id"}},
		step{"fs_write", args{"path": "~/file", "content": "x"}},
		step{"fs_delete", args{"path": "src", "recursive": true}},
	)
	want := []string{
		"created src/main.go, 13 bytes", "replaced 1 occurrence in src/main.go", "src/\nsrc/main.go (12 bytes)",
		"src/main.go:1: package lib", "package lib", "it may hold credentials", "you may write only in your space", "deleted src",
	}
	if len(outputs) != len(want) || len(result.Pending) != 0 {
		t.Fatalf("the answer gave %q and %d pending, want %d outputs", outputs, len(result.Pending), len(want))
	}
	for i, w := range want {
		if !strings.Contains(outputs[i], w) || strings.Contains(outputs[i], secret) {
			t.Errorf("output %d = %q, want %q", i, outputs[i], w)
		}
	}
	only(t, f.space.Name())
	gone(t, filepath.Join(f.home, "file"))
}

func TestAHostsRulesStillDecide(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	put(t, f.path("a", "file"), "kept")
	outputs, result := f.answer(t, policy.Rules{
		{Tool: "fs_read", Argument: "path", Values: []string{filepath.Join("a", "file")}, Effect: policy.Deny},
		{Tool: "fs_search", Argument: "path", Values: []string{"."}, Effect: policy.Deny},
		{Tool: "fs_delete", Effect: policy.Ask},
	},
		step{"fs_read", args{"path": "./b/..//a/./file"}},
		step{"fs_search", args{"pattern": "kept"}},
		step{"fs_delete", args{"path": "a/file"}},
	)
	if len(outputs) != 2 || strings.Contains(strings.Join(outputs, ""), "kept") {
		t.Errorf("the denied calls gave %q", outputs)
	}
	if len(result.Pending) != 1 || result.Pending[0].Call.Name != "fs_delete" {
		t.Errorf("pending = %+v, want the delete", result.Pending)
	}
	holds(t, f.path("a", "file"), "kept")
}

func TestWhatEachToolDeclares(t *testing.T) {
	project := dir(t)
	f := setUp(t, toolkit.Permissions{Write: []string{project}})
	reading := tool.Facts{ReadOnly: true, ReplaySafe: true}
	want := map[string]tool.Facts{
		"fs_read": reading, "fs_list": reading, "fs_search": reading, "fs_view": reading,
		"fs_write": {Confined: true}, "fs_edit": {Confined: true}, "fs_delete": {Confined: true, Destructive: true},
		"save_artifact": {Confined: true, ReplaySafe: true}, "restore_artifact": {Confined: true},
	}
	if len(f.tools) != len(want) {
		t.Errorf("there are %d tools, want %d", len(f.tools), len(want))
	}
	for _, declared := range f.tools {
		facts, ok := want[declared.Name]
		key := "path"
		if declared.Name == "restore_artifact" {
			key = "name"
		}
		if !ok || declared.Facts != facts || declared.Key != key {
			t.Errorf("%s declares %+v and the key %q, want %+v and %q", declared.Name, declared.Facts, declared.Key, facts, key)
		}
		var schema struct {
			Type       string                    `json:"type"`
			Properties map[string]jsontext.Value `json:"properties"`
		}
		if err := json.Unmarshal(declared.Parameters, &schema); err != nil || schema.Type != "object" || schema.Properties[key] == nil {
			t.Errorf("%s has the schema %s: %v", declared.Name, declared.Parameters, err)
		}
		if writes := facts.Confined && strings.HasPrefix(declared.Name, "fs_"); writes != strings.Contains(declared.Description, project) {
			t.Errorf("%s says it writes in %s: %s; want that %v", declared.Name, project, declared.Description, writes)
		}
	}
}

func TestNormalizeGivesAPathOneSpelling(t *testing.T) {
	f := setUp(t, toolkit.Permissions{})
	link(t, "/etc", f.path("link"))
	for path, want := range map[string]string{
		"a/../b/./c//d": "b/c/d", "./a": "a", "a/": "a", ".": ".", "/a/../../b": "/b", "../x": "../x",
		"~": f.home, "~/a/..": f.home, "~/a": filepath.Join(f.home, "a"), "./~/a": "./~/a", "~other": "./~other", "link/a": "link/a",
	} {
		got := path
		for range 2 {
			raw, err := json.Marshal(args{"path": got})
			if err != nil {
				t.Fatal(err)
			}
			raw, err = f.tools[0].Normalize(t.Context(), raw)
			if err != nil {
				t.Fatal(err)
			}
			got, _ = policy.Call{Arguments: raw}.Value("path")
			if got != want {
				t.Errorf("%q became %q, want %q", path, got, want)
			}
		}
	}
	for _, raw := range []string{`{}`, `{"path":""}`, `{"path":3}`, `{"path":"a","extra":1}`, `{"path":"a\u0000"}`} {
		if got, err := f.tools[0].Normalize(t.Context(), jsontext.Value(raw)); err == nil || !regexp.MustCompile(`^the arguments of fs_read are wrong`).MatchString(err.Error()) {
			t.Errorf("%s became %s, %v, want an error", raw, got, err)
		}
	}
}
