package app_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"

	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"
	"github.com/JaimeStill/spike-go-harness/toolkit"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
	"github.com/JaimeStill/spike-go-harness/lab/internal/config"
)

// fcall is a tool call a stand-in model makes: the tool's name and its
// arguments' JSON.
type fcall struct {
	name, args string
}

// calling is a streamed reply that makes calls, in order.
func calling(t *testing.T, calls ...fcall) aitest.RawReply {
	t.Helper()
	chunk := func(delta map[string]any, finish any, usage any) aitest.Frame {
		c := map[string]any{
			"id": "chatcmpl-1", "object": "chat.completion.chunk", "model": config.AliasAgent,
			"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}},
		}
		if usage != nil {
			c["choices"], c["usage"] = []any{}, usage
		}
		b, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		return aitest.Frame{Data: string(b)}
	}
	var tc []any
	for i, c := range calls {
		tc = append(tc, map[string]any{
			"index": i, "id": "call-" + strings.Repeat("x", i+1), "type": "function",
			"function": map[string]any{"name": c.name, "arguments": c.args},
		})
	}
	return aitest.RawReply{Frames: []aitest.Frame{
		chunk(map[string]any{"role": "assistant"}, nil, nil),
		chunk(map[string]any{"tool_calls": tc}, nil, nil),
		chunk(map[string]any{}, "tool_calls", nil),
		chunk(nil, nil, map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}),
		{Data: "[DONE]"},
	}}
}

// script is a stand-in model that makes calls on the first request of each
// answer the test starts, as turns says by the person's message, and says
// "Done." on every other, recording each request.
func script(t *testing.T, seen *requests, turns map[string][]fcall) func(aitest.ChatRequest) aitest.Reply {
	return func(req aitest.ChatRequest) aitest.Reply {
		seen.add(req)
		if last := req.Messages[len(req.Messages)-1]; last.Role == "user" {
			if calls, ok := turns[last.Text]; ok {
				return calling(t, calls...)
			}
		}
		return aitest.ChatReply{Text: "Done."}
	}
}

// sandboxed skips the test where this machine's kernel can't hold a command
// to its permissions, as the toolkit finds.
func sandboxed(t *testing.T) {
	t.Helper()
	kit, err := toolkit.New(toolkit.Permissions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kit.Command(); err != nil {
		t.Skip(err)
	}
}

// labRule stores rule in the lab's scope of the store in dir, before the lab starts.
func labRule(t *testing.T, dir string, rule policy.Rule) {
	t.Helper()
	st, err := jsonl.Open(filepath.Join(dir, "store"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	if _, err := (policy.StoredRules{Streams: st.Streams(), Scopes: []string{"rules/lab"}}).Add(t.Context(), "rules/lab", rule); err != nil {
		t.Fatal(err)
	}
}

// outputs returns each function call output in items as its outcome and its
// output's text.
func outputs(items []chat.Item) []string {
	var out []string
	for _, it := range items {
		if it["type"] == "function_call_output" {
			o, _ := it["outcome"].(string)
			text, _ := it["output"].(string)
			out = append(out, o+": "+text)
		}
	}
	return out
}

func outcomesOf(items []chat.Item) []string {
	var out []string
	for _, o := range outputs(items) {
		label, _, _ := strings.Cut(o, ": ")
		out = append(out, label)
	}
	return out
}

// toolText returns the text of the tool outputs the request sent.
func toolText(req aitest.ChatRequest) []string {
	var out []string
	for _, m := range req.Messages {
		if m.Role == "tool" {
			out = append(out, m.Text)
		}
	}
	return out
}

func decide(t *testing.T, addr, id string, ds ...chat.Decision) (int, []byte) {
	t.Helper()
	return do(t, t.Context(), http.MethodPost, addr, "/api/sessions/"+id+"/decisions", chat.Decisions{Decisions: ds})
}

func TestTools_AFileCallRunsWithoutAsking(t *testing.T) {
	seen := &requests{}
	r := start(t, model(t, script(t, seen, map[string][]fcall{
		"Write it": {{"fs_write", `{"path":"note.txt","content":"kept"}`}},
	})))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	sendMessage(t, addr, sum.ID, "Write it")
	got := s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
	for _, d := range got {
		if stateOf(t, d).State == chat.Waiting {
			t.Fatalf("the file call waited on a person: %s", d.event.Data)
		}
	}

	if got := outcomesOf(readThread(t, addr, sum.ID).Items); !equal(got, []string{chat.Ran}) {
		t.Errorf("the outputs' outcomes = %q, want Ran", got)
	}
	b, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), "agent", "harness-lab", sum.ID, "note.txt"))
	if err != nil || string(b) != "kept" {
		t.Errorf("the session's space under agent/harness-lab holds %q, %v; want the file written", b, err)
	}
}

func TestTools_ACommandWaitsAndRunsOnceApproved(t *testing.T) {
	sandboxed(t)
	seen := &requests{}
	r := start(t, model(t, script(t, seen, map[string][]fcall{
		"Greet": {{"run_command", `{"command":"echo hello-from-the-sandbox","description":"Says hello"}`}},
	})))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	sendMessage(t, addr, sum.ID, "Greet")
	got := s.until(t, "the answer to wait", settled(t, sum.ID, chat.Waiting))

	waiting := stateOf(t, got[len(got)-1])
	want := chat.Pending{Tool: "run_command", Arguments: "echo hello-from-the-sandbox", Summary: "Says hello", Always: "Always allow echo hello-from-the-sandbox"}
	if len(waiting.Pending) != 1 || waiting.Waiting != 1 {
		t.Fatalf("the waiting session = %+v, want the one command pending", waiting)
	}
	p := waiting.Pending[0]
	want.Entry = p.Entry
	if p != want || p.Entry == "" {
		t.Errorf("the pending call = %+v, want %+v", p, want)
	}
	if read := readThread(t, addr, sum.ID).Session; read.State != chat.Waiting || len(read.Pending) != 1 || read.Pending[0] != p {
		t.Errorf("the session read again = %+v, want waiting with the same pending call", read)
	}
	if len(seen.all()) != 1 {
		t.Errorf("the model was called %d times while the call waited, want once", len(seen.all()))
	}

	if code, body := decide(t, addr, sum.ID, chat.Decision{Entry: p.Entry, Approve: true}); code != http.StatusAccepted {
		t.Fatalf("POST decisions = %d %s, want 202", code, body)
	}
	s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
	thread := readThread(t, addr, sum.ID)
	if got := outcomesOf(thread.Items); !equal(got, []string{chat.Ran}) {
		t.Errorf("the outputs' outcomes = %q, want Ran", got)
	}
	reqs := seen.all()
	if len(reqs) != 2 || !strings.Contains(strings.Join(toolText(reqs[1]), "\n"), "hello-from-the-sandbox") {
		t.Errorf("the model's second request's tool outputs = %q, want the command's output", toolText(reqs[len(reqs)-1]))
	}
	if len(thread.Session.Pending) != 0 {
		t.Errorf("the done session still lists %+v", thread.Session.Pending)
	}
}

func TestTools_ADenialSendsItsNoteToTheModel(t *testing.T) {
	seen := &requests{}
	cfg := model(t, script(t, seen, map[string][]fcall{
		"Write it": {{"fs_write", `{"path":"note.txt","content":"kept"}`}},
	}))
	labRule(t, cfg.Data.Dir, policy.Rule{Tool: "fs_write", Effect: policy.Ask})
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	sendMessage(t, addr, sum.ID, "Write it")
	got := s.until(t, "the answer to wait", settled(t, sum.ID, chat.Waiting))
	p := stateOf(t, got[len(got)-1]).Pending
	if len(p) != 1 || p[0].Tool != "fs_write" || p[0].Summary != "" || p[0].Network {
		t.Fatalf("pending = %+v, want the file call, with no summary or network", p)
	}

	if code, body := decide(t, addr, sum.ID, chat.Decision{Entry: p[0].Entry, Note: "Not that file."}); code != http.StatusAccepted {
		t.Fatalf("POST decisions = %d %s, want 202", code, body)
	}
	s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
	if got := outcomesOf(readThread(t, addr, sum.ID).Items); !equal(got, []string{chat.Denied}) {
		t.Errorf("the outputs' outcomes = %q, want Denied", got)
	}
	reqs := seen.all()
	if len(reqs) != 2 || !strings.Contains(strings.Join(toolText(reqs[1]), "\n"), "Not that file.") {
		t.Errorf("the model's last request's tool outputs = %q, want the denial's note", toolText(reqs[len(reqs)-1]))
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), "agent", "harness-lab", sum.ID, "note.txt")); err == nil {
		t.Error("the denied call wrote its file")
	}
}

func TestTools_ACallThePolicyDeniesIsRefused(t *testing.T) {
	seen := &requests{}
	cfg := model(t, script(t, seen, map[string][]fcall{
		"Write it": {{"fs_write", `{"path":"note.txt","content":"kept"}`}, {"fs_list", `{}`}},
	}))
	labRule(t, cfg.Data.Dir, policy.Rule{Tool: "fs_write", Effect: policy.Deny})
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	sendMessage(t, addr, sum.ID, "Write it")
	s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))

	if got := outcomesOf(readThread(t, addr, sum.ID).Items); !equal(got, []string{chat.Refused, chat.Ran}) {
		t.Errorf("the outputs' outcomes = %q, want Refused, then Ran", got)
	}
}

func TestTools_AlwaysStoresARuleAndTheNextMatchingCallRuns(t *testing.T) {
	sandboxed(t)
	seen := &requests{}
	greet := fcall{"run_command", `{"command":"echo again","description":"Says again"}`}
	r := start(t, model(t, script(t, seen, map[string][]fcall{
		"First":  {greet},
		"Second": {greet, {"run_command", `{"command":"echo other","description":"Says other"}`}},
	})))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	sendMessage(t, addr, sum.ID, "First")
	got := s.until(t, "the first answer to wait", settled(t, sum.ID, chat.Waiting))
	p := stateOf(t, got[len(got)-1]).Pending
	if len(p) != 1 || p[0].Always != "Always allow echo again" {
		t.Fatalf("pending = %+v, want the command, with its Always label", p)
	}
	if code, body := decide(t, addr, sum.ID, chat.Decision{Entry: p[0].Entry, Approve: true, Always: true}); code != http.StatusAccepted {
		t.Fatalf("POST decisions = %d %s, want 202", code, body)
	}
	s.until(t, "the first answer to end", settled(t, sum.ID, chat.Done))

	sendMessage(t, addr, sum.ID, "Second")
	got = s.until(t, "the second answer to wait", settled(t, sum.ID, chat.Waiting))
	p = stateOf(t, got[len(got)-1]).Pending
	if len(p) != 1 || p[0].Arguments != "echo other" {
		t.Fatalf("pending = %+v, want only the other command: the one allowed for good runs", p)
	}
	if got := outcomesOf(readThread(t, addr, sum.ID).Items); !equal(got, []string{chat.Ran, chat.Ran}) {
		t.Errorf("the outputs' outcomes before the decision = %q, want Ran for the first answer's call and the allowed one", got)
	}
}

func TestTools_RefusesDecisionsThatDontDecideEachCallOnce(t *testing.T) {
	cfg := model(t, script(t, &requests{}, map[string][]fcall{
		"Write both": {{"fs_write", `{"path":"a.txt","content":"a"}`}, {"fs_write", `{"path":"b.txt","content":"b"}`}},
	}))
	labRule(t, cfg.Data.Dir, policy.Rule{Tool: "fs_write", Effect: policy.Ask})
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")

	if code, body := decide(t, addr, sum.ID); code != http.StatusConflict {
		t.Errorf("decisions on a session that waits on none = %d %s, want 409", code, body)
	}
	sendMessage(t, addr, sum.ID, "Write both")
	got := s.until(t, "the answer to wait", settled(t, sum.ID, chat.Waiting))
	p := stateOf(t, got[len(got)-1]).Pending
	if len(p) != 2 {
		t.Fatalf("pending = %+v, want both calls", p)
	}
	a, b := p[0].Entry, p[1].Entry
	for name, ds := range map[string][]chat.Decision{
		"missing a call":       {{Entry: a, Approve: true}},
		"deciding one twice":   {{Entry: a, Approve: true}, {Entry: a}, {Entry: b}},
		"naming no such call":  {{Entry: a, Approve: true}, {Entry: b}, {Entry: "nope"}},
		"always on a denial":   {{Entry: a, Always: true}, {Entry: b}},
		"a note on approval":   {{Entry: a, Approve: true, Note: "fine"}, {Entry: b}},
		"no decisions at all":  nil,
		"an empty entry named": {{Entry: ""}, {Entry: a}, {Entry: b}},
	} {
		if code, body := decide(t, addr, sum.ID, ds...); code != http.StatusBadRequest {
			t.Errorf("decisions %s = %d %s, want 400", name, code, body)
		}
	}
	if read := readThread(t, addr, sum.ID).Session; read.State != chat.Waiting || len(read.Pending) != 2 {
		t.Errorf("after the refused decisions the session = %+v, want it still waiting on both", read)
	}
	if code, body := decide(t, addr, sum.ID, chat.Decision{Entry: b}, chat.Decision{Entry: a, Approve: true}); code != http.StatusAccepted {
		t.Fatalf("decisions on both, in another order = %d %s, want 202", code, body)
	}
	s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
	if got := outcomesOf(readThread(t, addr, sum.ID).Items); !equal(got, []string{chat.Ran, chat.Denied}) {
		t.Errorf("the outputs' outcomes = %q, want Ran, then Denied", got)
	}
}

// commandDescription returns the description of run_command among the
// tools the request offered.
func commandDescription(t *testing.T, req aitest.ChatRequest) string {
	t.Helper()
	var body struct {
		Tools []struct {
			Function struct {
				Name        string `json:"name"`
				Description string `json:"description"`
			} `json:"function"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(req.Body, &body); err != nil {
		t.Fatal(err)
	}
	for _, tl := range body.Tools {
		if tl.Function.Name == "run_command" {
			return tl.Function.Description
		}
	}
	return ""
}

func TestTools_TheNetworkToggleGivesTheAnswerTheNetworkToolkit(t *testing.T) {
	sandboxed(t)
	seen := &requests{}
	r := start(t, model(t, script(t, seen, map[string][]fcall{
		"Online": {{"run_command", `{"command":"true","description":"Nothing"}`}},
	})))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	post(t, addr, sum.ID, chat.Message{Text: "Offline", Model: config.AliasAgent})
	s.until(t, "the offline answer to end", settled(t, sum.ID, chat.Done))
	post(t, addr, sum.ID, chat.Message{Text: "Online", Model: config.AliasAgent, Network: true})
	got := s.until(t, "the online answer to wait", settled(t, sum.ID, chat.Waiting))

	reqs := seen.all()
	if off := commandDescription(t, reqs[0]); !strings.Contains(off, "It has no network.") {
		t.Errorf("the offline answer's run_command says %q, want no network", off)
	}
	if on := commandDescription(t, reqs[1]); !strings.Contains(on, "It has the network.") {
		t.Errorf("the online answer's run_command says %q, want the network", on)
	}
	if p := stateOf(t, got[len(got)-1]).Pending; len(p) != 1 || !p[0].Network {
		t.Errorf("the online answer's pending = %+v, want the command marked with the network", p)
	}
}

func TestTools_TheLabsDataIsRestricted(t *testing.T) {
	seen := &requests{}
	var look fcall
	cfg := model(t, func(req aitest.ChatRequest) aitest.Reply {
		return script(t, seen, map[string][]fcall{"Look": {look}})(req)
	})
	data, err := filepath.Abs(cfg.Data.Dir)
	if err != nil {
		t.Fatal(err)
	}
	args, err := json.Marshal(map[string]string{"path": data})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Data.Dir, look = data, fcall{"fs_list", string(args)}
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	sendMessage(t, addr, sum.ID, "Look")
	s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))

	out := outputs(readThread(t, addr, sum.ID).Items)
	if len(out) != 1 || strings.Contains(out[0], "store") || !strings.Contains(out[0], "error") {
		t.Errorf("listing the data directory = %q, want an error that names nothing in it", out)
	}
	if reqs := seen.all(); slices.ContainsFunc(toolText(reqs[len(reqs)-1]), func(s string) bool { return strings.Contains(s, "store") }) {
		t.Error("the model was sent the data directory's contents")
	}
}
