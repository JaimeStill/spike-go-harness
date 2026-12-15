package agent_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"iter"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const served = "served-model"

type call struct {
	id, name, args string
}

func chunk(t *testing.T, delta map[string]any, finish any, usage any) aitest.Frame {
	t.Helper()
	c := map[string]any{
		"id":     "chatcmpl-1",
		"object": "chat.completion.chunk",
		"model":  served,
		"choices": []any{map[string]any{
			"index": 0, "delta": delta, "finish_reason": finish,
		}},
	}
	if usage != nil {
		c["choices"] = []any{}
		c["usage"] = usage
	}
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	return aitest.Frame{Data: string(b)}
}

func reply(t *testing.T, finish, text string, calls ...call) aitest.RawReply {
	t.Helper()
	frames := []aitest.Frame{chunk(t, map[string]any{"role": "assistant"}, nil, nil)}
	if text != "" {
		frames = append(frames, chunk(t, map[string]any{"content": text}, nil, nil))
	}
	for i, c := range calls {
		frames = append(frames, chunk(t, map[string]any{"tool_calls": []any{map[string]any{
			"index": i, "id": c.id, "type": "function",
			"function": map[string]any{"name": c.name, "arguments": c.args},
		}}}, nil, nil))
	}
	return aitest.RawReply{Frames: append(frames,
		chunk(t, map[string]any{}, finish, nil),
		chunk(t, nil, nil, map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}),
		aitest.Frame{Data: "[DONE]"},
	)}
}

func textReply(t *testing.T, text string) aitest.RawReply {
	t.Helper()
	return reply(t, "stop", text)
}

func toolReply(t *testing.T, calls ...call) aitest.RawReply {
	t.Helper()
	return reply(t, "tool_calls", "", calls...)
}

func endpoint(t *testing.T, replies ...aitest.Reply) (string, func() []aitest.ChatRequest) {
	t.Helper()
	var mu sync.Mutex
	var reqs []aitest.ChatRequest
	e := aitest.Serve(t, aitest.Routes{
		ChatCompletions: func(_ context.Context, req aitest.ChatRequest) aitest.Reply {
			mu.Lock()
			reqs = append(reqs, req)
			mu.Unlock()
			return replies[min(req.Arrival, len(replies))-1]
		},
	})
	return e.URL(), func() []aitest.ChatRequest {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(reqs)
	}
}

type transport struct {
	http.Transport
	closed func()
}

func (tr *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := tr.Transport.RoundTrip(req)
	if err == nil && tr.closed != nil {
		resp.Body = &body{resp.Body, sync.OnceFunc(tr.closed)}
	}
	return resp, err
}

type body struct {
	io.ReadCloser
	closed func()
}

func (b *body) Close() error {
	err := b.ReadCloser.Close()
	b.closed()
	return err
}

func dial(t *testing.T, url string, closed func()) *ai.Client {
	t.Helper()
	rt := &transport{DisableKeepAlives: true, closed: closed}
	client, err := ai.New(url, &http.Client{Transport: rt}, completions.New(completions.Options{}), ai.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func serve(t *testing.T, replies ...aitest.Reply) (*ai.Client, func() []aitest.ChatRequest) {
	t.Helper()
	url, reqs := endpoint(t, replies...)
	return dial(t, url, nil), reqs
}

func beforeModel(before func(ctx context.Context, call int) ([]protocol.Item, error)) []hook.Hooks {
	if before == nil {
		return nil
	}
	return []hook.Hooks{{BeforeModel: func(ctx context.Context, call int, _ *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
		items, err := before(ctx, call)
		return items, nil, err
	}}}
}

func user(text string) protocol.Message {
	return protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: text}}}
}

func inMemory(t *testing.T) session.Sessions {
	t.Helper()
	return session.Sessions{Streams: &memory.Streams{}, ScratchDir: t.TempDir()}
}

func create(t *testing.T, s session.Sessions, items ...protocol.Item) *session.Session {
	t.Helper()
	created, err := s.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	add(t, created, data(items...)...)
	return created
}

func add(t *testing.T, s *session.Session, data ...session.Data) {
	t.Helper()
	for _, d := range data {
		if stop, ok := d.(session.Stop); ok {
			d = named(s, stop)
		}
		if _, err := s.Append(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
}

func suspending(calls ...protocol.FunctionCall) session.Stop {
	var stop session.Stop
	for _, fc := range calls {
		stop.Suspended = append(stop.Suspended, session.Suspended{Call: fc})
	}
	return stop
}

func named(s *session.Session, stop session.Stop) session.Stop {
	open := s.Unanswered()
	entry := func(given string, fc protocol.FunctionCall) string {
		if given != "" {
			return given
		}
		i := slices.IndexFunc(open, func(o session.OpenCall) bool { return o.Call == fc })
		if i < 0 {
			return ""
		}
		id := open[i].Entry
		open = slices.Delete(open, i, i+1)
		return id
	}
	stop.Pending, stop.Suspended = slices.Clone(stop.Pending), slices.Clone(stop.Suspended)
	for i, p := range stop.Pending {
		stop.Pending[i].Entry = entry(p.Entry, p.Call)
	}
	for i, c := range stop.Suspended {
		stop.Suspended[i].Entry = entry(c.Entry, c.Call)
	}
	return stop
}

func data(items ...protocol.Item) []session.Data {
	var all []session.Data
	for _, item := range items {
		all = append(all, session.Item{Item: item})
	}
	return all
}

func holding(t *testing.T, items ...protocol.Item) agent.Answer {
	t.Helper()
	return agent.Answer{Session: create(t, inMemory(t), items...)}
}

func hi(t *testing.T) agent.Answer {
	t.Helper()
	return holding(t, user("hi"))
}

type wireMessage struct {
	Role       string         `json:"role"`
	Content    jsontext.Value `json:"content"`
	ToolCallID string         `json:"tool_call_id"`
}

func wireMessages(t *testing.T, req aitest.ChatRequest) []wireMessage {
	t.Helper()
	var body struct {
		Messages []wireMessage `json:"messages"`
	}
	if err := json.Unmarshal(req.Body, &body); err != nil {
		t.Fatal(err)
	}
	return body.Messages
}

func sentText(t *testing.T, m wireMessage) string {
	t.Helper()
	var s string
	if err := json.Unmarshal(m.Content, &s); err != nil {
		t.Fatalf("sent content %s is not a string: %v", m.Content, err)
	}
	return s
}

func returning(text string, got *[]string) func(context.Context, tool.Call) (tool.Result, error) {
	return func(_ context.Context, c tool.Call) (tool.Result, error) {
		*got = append(*got, string(c.Arguments))
		return tool.Text(text), nil
	}
}

func lookup(got *[]string) tool.Tool {
	return tool.Tool{
		Name:        "lookup",
		Description: "Looks a term up.",
		Parameters:  jsontext.Value(`{"type":"object","properties":{"q":{"type":"string"}}}`),
		Facts:       tool.Facts{ReadOnly: true},
		Run:         returning("found", got),
	}
}

func fetch(got *[]string, facts tool.Facts) tool.Tool {
	return tool.Tool{Name: "fetch", Facts: facts, Run: returning("fetched", got)}
}

func sources(tools ...tool.Tool) []tool.Source {
	return []tool.Source{tool.List(tools)}
}

type record struct {
	events  []agent.Event
	deltas  string
	repeats []agent.Repeat
	calls   []protocol.FunctionCall
	results []protocol.FunctionCallOutput
	stored  []session.Entry
	turns   []agent.Turn
	waits   []int
	ends    []agent.TaskEnd
	result  agent.Result
	end     agent.AnswerEnd
	err     error
}

func (r *record) add(t *testing.T, e agent.Event, err error) {
	t.Helper()
	if r.err != nil {
		t.Errorf("pair (%T, %v) follows the error %v, want the error last", e, err, r.err)
	}
	if n := len(r.events); n > 0 {
		if end, ok := r.events[n-1].(agent.AnswerEnd); ok != (err != nil) || ok && end.Outcome != session.Failed && end.Outcome != session.Cancelled {
			t.Errorf("pair (%T, %v) follows %T, want an error after the AnswerEnd of a failed or cancelled answer, and there alone", e, err, r.events[n-1])
		}
	}
	if (e == nil) == (err == nil) {
		t.Errorf("pair (%T, %v), want an event or an error", e, err)
	}
	if err != nil {
		r.err = err
		return
	}
	if _, start := e.(agent.AnswerStart); start != (len(r.events) == 0) {
		t.Errorf("event %d is %T, want AnswerStart first and only first", len(r.events)+1, e)
	}
	r.events = append(r.events, e)
	switch e := e.(type) {
	case agent.ModelEvent:
		if d, ok := e.Event.(protocol.OutputTextDelta); ok {
			r.deltas += d.Delta
		}
	case agent.Repeat:
		r.repeats = append(r.repeats, e)
	case agent.ToolCall:
		if !slices.ContainsFunc(r.stored, func(s session.Entry) bool {
			return s.ID == e.Entry && reflect.DeepEqual(s.Data, session.Item{Item: e.Call})
		}) {
			t.Errorf("%+v names no entry the answer stored the call at", e)
		}
		r.calls = append(r.calls, e.Call)
	case agent.ToolResult:
		if !slices.ContainsFunc(r.stored, func(s session.Entry) bool {
			item, _ := s.Data.(session.Item)
			return item.Answers == e.Entry && reflect.DeepEqual(item.Item, bare(e.Output))
		}) {
			t.Errorf("%+v names another entry than its stored output answers", e)
		}
		r.results = append(r.results, e.Output)
	case agent.Appended:
		if len(e.Entries) == 0 {
			t.Error("an Appended has no entries")
		}
		r.stored = append(r.stored, e.Entries...)
	case agent.TurnEnd:
		r.turns = append(r.turns, e.Turn)
	case agent.Waiting:
		r.waits = append(r.waits, e.Running)
	case agent.TaskEnd:
		r.ends = append(r.ends, e)
	case agent.AnswerEnd:
		r.result, r.end = e.Result, e
	}
}

func collect(t *testing.T, seq iter.Seq2[agent.Event, error]) record {
	t.Helper()
	var r record
	for e, err := range seq {
		r.add(t, e, err)
	}
	if r.err == nil {
		if n := len(r.events); n == 0 {
			t.Error("the answer yielded nothing, want AnswerEnd or an error last")
		} else if end, ok := r.events[n-1].(agent.AnswerEnd); !ok || end.Outcome != session.Finished && end.Outcome != session.Stopped {
			t.Errorf("the answer ended with %#v, want the AnswerEnd of an answer that succeeded, or an error last", r.events[n-1])
		}
	}
	return r
}

func answered(t *testing.T, seq iter.Seq2[agent.Event, error]) record {
	t.Helper()
	r := collect(t, seq)
	if r.err != nil {
		t.Fatal(r.err)
	}
	return r
}

func handling(seq iter.Seq2[agent.Event, error], handle func(agent.Event)) iter.Seq2[agent.Event, error] {
	return func(yield func(agent.Event, error) bool) {
		for e, err := range seq {
			if err == nil {
				handle(e)
			}
			if !yield(e, err) {
				return
			}
		}
	}
}

func text(out protocol.FunctionCallOutput) string {
	var b strings.Builder
	b.WriteString(out.Output)
	for _, p := range out.OutputParts {
		b.WriteString(p.(protocol.InputText).Text)
	}
	return b.String()
}

func bare(out protocol.FunctionCallOutput) protocol.Item {
	out.OutputParts = slices.Clone(out.OutputParts)
	for i, part := range out.OutputParts {
		if image, ok := part.(protocol.InputImage); ok {
			image.ImageURL = ""
			out.OutputParts[i] = image
		}
	}
	return out
}

func wholeItems(t *testing.T, s *session.Session) []protocol.Item {
	t.Helper()
	var items []protocol.Item
	for _, e := range s.Branch() {
		item, ok := e.Data.(session.Item)
		if !ok {
			continue
		}
		var parts []protocol.ContentPart
		switch held := item.Item.(type) {
		case protocol.Message:
			parts = held.Content
		case protocol.FunctionCallOutput:
			parts = held.OutputParts
		}
		for _, b := range item.Blobs {
			whole, err := s.Part(t.Context(), e.ID, b.Part)
			if err != nil {
				t.Fatal(err)
			}
			parts[b.Part] = whole
		}
		items = append(items, item.Item)
	}
	return items
}

func entryOf(t *testing.T, s *session.Session, id string) string {
	t.Helper()
	var entries []string
	for _, e := range s.Branch() {
		item, _ := e.Data.(session.Item)
		if fc, ok := item.Item.(protocol.FunctionCall); ok && fc.CallID == id {
			entries = append(entries, e.ID)
		}
	}
	if len(entries) != 1 {
		t.Fatalf("the entries of call %s are %q, want one", id, entries)
	}
	return entries[0]
}

func approving(t *testing.T, s *session.Session, ids ...string) []agent.Decision {
	t.Helper()
	var decisions []agent.Decision
	for _, id := range ids {
		decisions = append(decisions, agent.Decision{Entry: entryOf(t, s, id), Approve: true})
	}
	return decisions
}

func outputsByEntry(r record) map[string]string {
	m := map[string]string{}
	for _, e := range r.events {
		if e, ok := e.(agent.ToolResult); ok {
			m[e.Entry] = text(e.Output)
		}
	}
	return m
}

func outputs(turn agent.Turn) map[string]string {
	m := map[string]string{}
	for _, o := range turn.ToolOutputs {
		m[o.CallID] = text(o)
	}
	return m
}

func errorText(t *testing.T, output string) string {
	t.Helper()
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(output), &body); err != nil || body.Error == "" {
		t.Fatalf("output %q is not an error object", output)
	}
	return body.Error
}
