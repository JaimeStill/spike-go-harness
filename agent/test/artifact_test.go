package agent_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/task"
	"github.com/JaimeStill/spike-go-harness/tool"
)

func markdown(name, data string) tool.Artifact {
	return tool.Artifact{Name: name, Type: "text/markdown", Data: []byte(data)}
}

func savedLine(name string, version, size int) string {
	return fmt.Sprintf("[artifact %s saved as version %d, text/markdown, %d bytes]", name, version, size)
}

func saver(artifacts ...tool.Artifact) tool.Tool {
	return tool.Tool{Name: "save", Facts: tool.Facts{ReplaySafe: true, ReadOnly: true}, Run: func(context.Context, tool.Call) (tool.Result, error) {
		return tool.Result{Parts: tool.Text("saved").Parts, Artifacts: artifacts}, nil
	}}
}

func earlier(name, data string) session.Item {
	item := succeeding("c0", "earlier")
	item.Artifacts = []session.Artifact{{Name: name, Type: "text/markdown", Data: []byte(data)}}
	return item
}

func opened(t *testing.T, body io.ReadCloser, err error) string {
	t.Helper()
	if err != nil {
		t.Error(err)
		return ""
	}
	data, err := io.ReadAll(body)
	if err := errors.Join(err, body.Close()); err != nil {
		t.Error(err)
	}
	return string(data)
}

func heldArtifacts(t *testing.T, s *session.Session) []string {
	t.Helper()
	var held []string
	for _, v := range session.Artifacts(s.Branch()) {
		body, err := s.OpenArtifact(t.Context(), v.Entry, v.Index)
		held = append(held, fmt.Sprintf("%s %d: %s", v.Name, v.Version, opened(t, body, err)))
	}
	return held
}

func checkFinalSaved(t *testing.T, final *agent.ToolResult, want string) {
	t.Helper()
	if final == nil || text(final.Output) != want {
		t.Errorf("final = %+v, want the output %q", final, want)
	}
}

func TestEachCallOfATurnSavesItsArtifactsAndReportsThemInOrder(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c1", "save", `{}`}, call{"c2", "lookup", `{}`}, call{"c3", "save", `{}`}), textReply(t, "Done."))
	in := hi(t)
	vendor := tool.Artifact{Name: "page", Type: `Application/vnd.ant.html; v="2"`, Data: []byte("<p>")}
	r := answered(t, agent.Agent{
		Client: client, Model: "agent", MaxCalls: 2,
		Trusted: sources(saver(markdown("a", "one"), vendor, markdown("a", "three")), lookup(new([]string))),
	}.Run(t.Context(), in))
	want := []string{
		"start run", "appended 1", "model 1", "appended 4",
		"call c1", "appended 1", "appended 1", "saved a 1", "saved page 1", "saved a 2", "result c1",
		"call c2", "appended 1", "appended 1", "result c2",
		"call c3", "appended 1", "appended 1", "saved a 3", "saved page 2", "saved a 4", "result c3",
		"turn 1", "model 2", "appended 3", "turn 2", "answer",
	}
	if got := kinds(r); !slices.Equal(got, slices.Compact(want)) {
		t.Errorf("events = %q, want %q", got, slices.Compact(want))
	}
	page := func(version int) string {
		return fmt.Sprintf(`[artifact page saved as version %d, Application/vnd.ant.html; v="2", 3 bytes]`, version)
	}
	first := strings.Join([]string{"saved", savedLine("a", 1, 3), page(1), savedLine("a", 2, 5)}, "\n")
	second := strings.Join([]string{"saved", savedLine("a", 3, 3), page(2), savedLine("a", 4, 5)}, "\n")
	if got := sentToolTexts(reqs()[1]); !slices.Equal(got, []string{first, "found", second}) {
		t.Errorf("the model was sent %q, want %q and %q", got, first, second)
	}
	var events []session.ArtifactVersion
	for _, e := range r.events {
		if e, ok := e.(agent.ArtifactSaved); ok {
			events = append(events, e.Artifact)
		}
	}
	if stored := session.Artifacts(in.Session.Branch()); len(events) != 6 || !reflect.DeepEqual(events, stored) || stored[3].Entry != outputEntry(t, in.Session, "c3") {
		t.Errorf("the events report %+v, want what the session lists, %+v", events, stored)
	}
	if got, want := heldArtifacts(t, in.Session), []string{"a 1: one", "page 1: <p>", "a 2: three", "a 3: one", "page 2: <p>", "a 4: three"}; !slices.Equal(got, want) {
		t.Errorf("the session holds %q, want %q", got, want)
	}
}

func TestEveryPathThatStoresAToolsOutputSavesItsArtifacts(t *testing.T) {
	result := tool.Result{Parts: tool.Text("saved").Parts, Artifacts: []tool.Artifact{markdown("a", "new")}}
	returns := func(context.Context, tool.Call) (tool.Result, error) { return result, nil }
	interruptedHere := func(t *testing.T) cut {
		left := cutShort(t, made("c1", "save"))
		left.then(t, earlier("a", "old"), left.started("c1", `{}`))
		return left
	}
	waits := func(t *testing.T, stop func(protocol.FunctionCall) session.Stop) cut {
		left := cutShort(t, made("c1", "save"))
		left.then(t, earlier("a", "old"), stop(made("c1", "save")), session.End{Outcome: session.Stopped})
		return left
	}
	resume := func(a agent.Agent, ctx context.Context, t *testing.T, in agent.Answer) events {
		return a.Resume(ctx, in, approving(t, in.Session, "c1"))
	}
	run := func(a agent.Agent, ctx context.Context, _ *testing.T, in agent.Answer) events { return a.Run(ctx, in) }
	cases := map[string]struct {
		left    func(t *testing.T) cut
		start   func(a agent.Agent, ctx context.Context, t *testing.T, in agent.Answer) events
		collect bool
		cancels bool
		final   bool
	}{
		"a call that never started": {start: run, left: func(t *testing.T) cut {
			left := cutShort(t, made("c1", "save"))
			left.then(t, earlier("a", "old"))
			return left
		}},
		"an awaited answer's call": {left: interruptedHere, start: func(a agent.Agent, ctx context.Context, _ *testing.T, in agent.Answer) events {
			return a.Await(ctx, in, func(context.Context) error { return nil })
		}},
		"a rerun":               {left: interruptedHere, start: run},
		"a collected call":      {left: interruptedHere, start: run, collect: true},
		"the final tool's call": {left: interruptedHere, start: run, final: true},
		"an approved call": {start: resume, left: func(t *testing.T) cut {
			return waits(t, func(fc protocol.FunctionCall) session.Stop {
				return session.Stop{Pending: []session.Pending{{Call: fc, Arguments: []byte(`{}`)}}}
			})
		}},
		"a suspended call run again": {start: resume, left: func(t *testing.T) cut {
			return waits(t, func(fc protocol.FunctionCall) session.Stop { return suspending(fc) })
		}},
		"a run the answer was cancelled during":     {left: interruptedHere, start: run, cancels: true},
		"a collect the answer was cancelled during": {left: interruptedHere, start: run, cancels: true, collect: true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "Done."))
			left := c.left(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			returning := func(ctx context.Context, made tool.Call) (tool.Result, error) {
				if listed := made.Artifacts.List(); len(listed) != 1 || listed[0] != (tool.ArtifactVersion{Name: "a", Version: 1, Type: "text/markdown", Size: 3}) {
					t.Errorf("the call lists %+v, want the version stored before it", listed)
				}
				body, err := made.Artifacts.Open(ctx, "a", 1)
				if got := opened(t, body, err); got != "old" {
					t.Errorf("the call opened %q, want the earlier version", got)
				}
				if c.cancels {
					cancel()
				}
				return returns(ctx, made)
			}
			save := tool.Tool{Name: "save", Facts: tool.Facts{ReadOnly: true, ReplaySafe: true}, Run: returning}
			if c.collect {
				save = collector(t, "save", returning)
				save.Facts.ReadOnly = true
			}
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, MaxReruns: 1, Trusted: sources(save)}
			if c.final {
				a.FinalTool = "save"
			}
			r := collect(t, c.start(a, ctx, t, left.in))
			if c.cancels != errors.Is(r.err, context.Canceled) || !c.cancels && r.err != nil {
				t.Fatalf("error = %v, want a cancel %v", r.err, c.cancels)
			}
			again := open(t, left.sessions, left.in.Session.ID())
			if got, want := heldArtifacts(t, again), []string{"a 1: old", "a 2: new"}; !slices.Equal(got, want) {
				t.Errorf("the session holds %q, want %q", got, want)
			}
			output := "saved" + savedLine("a", 2, 3)
			if got := storedOutputs(again); !slices.Equal(got, []string{"c0 earlier", "c1 " + output}) {
				t.Errorf("the session holds the outputs %q, want c1's to end %q", got, output)
			}
			if c.cancels {
				return
			}
			at := slices.Index(kinds(r), "saved a 2")
			if got := kinds(r); at < 1 || !strings.HasPrefix(got[at-1], "appended ") || got[at+1] != "result c1" {
				t.Errorf("events = %q, want the artifact's between its Appended and c1's result", got)
			}
			if c.final {
				checkFinalSaved(t, r.result.Final, output)
				return
			}
			if got := sentToolTexts(reqs()[0]); !slices.Contains(got, "saved\n"+savedLine("a", 2, 3)) {
				t.Errorf("the model was sent %q, want the stored version's line", got)
			}
		})
	}
}

func TestACallThatReturnsNoResultSavesNoArtifact(t *testing.T) {
	bad := func(a tool.Artifact) []tool.Artifact { return []tool.Artifact{markdown("fine", "one"), a} }
	cases := map[string]struct {
		result tool.Result
		err    error
		says   string
	}{
		"a path for a name":     {result: tool.Result{Artifacts: bad(markdown("a/b", "x"))}, says: `tool save's result can't be stored: artifact 1: the name "a/b" isn't a plain file name; want one of at most 255 bytes`},
		"a name not in UTF-8":   {result: tool.Result{Artifacts: bad(markdown("a\xff", "x"))}, says: `the name "a\xff" isn't`},
		"no media type":         {result: tool.Result{Artifacts: bad(tool.Artifact{Name: "a"})}, says: `artifact 1: the type "" isn't a media type`},
		"a type not in UTF-8":   {result: tool.Result{Artifacts: bad(tool.Artifact{Name: "a", Type: "text/plain; a=\"\xff\""})}, says: "isn't a media type"},
		"a type of two lines":   {result: tool.Result{Artifacts: bad(tool.Artifact{Name: "a", Type: "text/plain;\ncharset=utf-8"})}, says: "artifact 1: the type \"text/plain;\\ncharset=utf-8\" has a control character"},
		"a bad part beside one": {result: tool.Result{Parts: []protocol.ContentPart{protocol.OutputText{Text: "x"}}, Artifacts: bad(markdown("a", "x"))}, says: "part 0"},
		"an error beside one":   {result: tool.Result{Artifacts: bad(markdown("a", "x"))}, err: errors.New("boom"), says: "boom"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, toolReply(t, call{"c1", "save", `{}`}), textReply(t, "Done."))
			s, blobs := lossy(t, user("hi"))
			save := tool.Tool{Name: "save", Facts: tool.Facts{ReadOnly: true}, Run: func(context.Context, tool.Call) (tool.Result, error) { return c.result, c.err }}
			r := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(save)}.Run(t.Context(), agent.Answer{Session: s}))
			if got := errorText(t, lastText(reqs()[1])); !strings.Contains(got, c.says) {
				t.Errorf("the model was sent the error %q, want it to say %q", got, c.says)
			}
			if held := session.Artifacts(s.Branch()); len(held) != 0 || len(blobs.names) != 0 {
				t.Errorf("the session holds %+v and the store %d blobs, want none", held, len(blobs.names))
			}
			if got := kinds(r); slices.ContainsFunc(got, func(k string) bool { return strings.HasPrefix(k, "saved") }) {
				t.Errorf("events = %q, want no ArtifactSaved", got)
			}
		})
	}
}

func TestASuspendedCallSavesNoArtifact(t *testing.T) {
	client, _ := serve(t, toolReply(t, call{"c1", "save", `{}`}))
	in := hi(t)
	save := saver()
	save.Run = func(context.Context, tool.Call) (tool.Result, error) {
		return tool.Result{Artifacts: []tool.Artifact{markdown("a", "one")}}, tool.ErrSuspend
	}
	r := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Trusted: sources(save)}.Run(t.Context(), in))
	if held := session.Artifacts(in.Session.Branch()); len(held) != 0 || len(r.result.Suspended) != 1 {
		t.Errorf("the session holds %+v after %+v, want nothing saved by a call that waits", held, r.result)
	}
}

func TestTheSizeInAnArtifactsLine(t *testing.T) {
	sizes := []struct {
		size int
		want string
	}{
		{0, "0 bytes"}, {999, "999 bytes"}, {1_000, "1 KB"}, {1_999, "1 KB"}, {12_345, "12 KB"},
		{999_999, "999 KB"}, {1_000_000, "1 MB"}, {1_999_999, "1 MB"}, {2_000_000, "2 MB"},
	}
	var artifacts []tool.Artifact
	want := []string{"saved"}
	for i, s := range sizes {
		artifacts = append(artifacts, tool.Artifact{Name: "a", Type: "text/plain", Data: make([]byte, s.size)})
		want = append(want, fmt.Sprintf("[artifact a saved as version %d, text/plain, %s]", i+1, s.want))
	}
	client, reqs := serve(t, toolReply(t, call{"c1", "save", `{}`}), textReply(t, "Done."))
	answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(saver(artifacts...))}.Run(t.Context(), hi(t)))
	if got := strings.Split(lastText(reqs()[1]), "\n"); !slices.Equal(got, want) {
		t.Errorf("the model was sent %q, want %q", got, want)
	}
}

func TestACallSeesTheArtifactsStoredBeforeIt(t *testing.T) {
	client, _ := serve(t, toolReply(t, call{"c1", "save", `{}`}, call{"c2", "save", `{}`}, call{"c3", "save", `{}`}), textReply(t, "Done."))
	s := create(t, inMemory(t), user("hi"))
	add(t, s, earlier("other", "elsewhere"))
	elsewhere := s.Branch()
	if err := s.Move(t.Context(), elsewhere[0].ID); err != nil {
		t.Fatal(err)
	}
	var lists []string
	var held tool.Artifacts
	save := saver()
	save.Run = func(_ context.Context, made tool.Call) (tool.Result, error) {
		if made.ID == "c1" {
			held = made.Artifacts
		}
		list := made.Artifacts.List()
		var seen []string
		for i, v := range list {
			seen = append(seen, fmt.Sprintf("%s %d", v.Name, v.Version))
			list[i] = tool.ArtifactVersion{}
		}
		lists = append(lists, made.ID+": "+strings.Join(seen, ", "))
		if again := made.Artifacts.List(); len(again) > 0 && again[0].Name != "a" {
			t.Errorf("the list is %+v once its copy was changed, want it as it was", again)
		}
		return tool.Result{Artifacts: []tool.Artifact{markdown("a", made.ID)}}, nil
	}
	answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(save)}.Run(t.Context(), agent.Answer{Session: s}))
	if want := []string{"c1: ", "c2: a 1", "c3: a 1, a 2"}; !slices.Equal(lists, want) {
		t.Errorf("the calls listed %q, want %q: the current branch's, as each call began", lists, want)
	}
	if got := held.List(); len(got) != 0 {
		t.Errorf("the first call's artifacts became %+v, want those before it still", got)
	}
}

func TestATaskOpensArtifactsAfterItsCall(t *testing.T) {
	client, _ := serve(t, toolReply(t, call{"c1", "save", `{}`}), textReply(t, "Done."))
	s := create(t, inMemory(t), user("hi"))
	add(t, s, earlier("a", "old"))
	save := saver(markdown("a", "new"))
	run := save.Run
	got := make(chan string, 1)
	save.Run = func(ctx context.Context, made tool.Call) (tool.Result, error) {
		if err := task.Start(ctx, "read", func(ctx context.Context) []protocol.Item {
			body, err := made.Artifacts.Open(ctx, "a", 1)
			got <- opened(t, body, err)
			return nil
		}); err != nil {
			return tool.Result{}, err
		}
		return run(ctx, made)
	}
	answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(save)}.Run(t.Context(), agent.Answer{Session: s}))
	if got := <-got; got != "old" {
		t.Errorf("the task opened %q, want the version its call named", got)
	}
}

func TestACallTellsMissingBytesFromAnotherFailure(t *testing.T) {
	down := errors.New("the store is down")
	client, reqs := serve(t, toolReply(t, call{"c1", "save", `{}`}), textReply(t, "Done."))
	s, blobs := lossy(t, user("hi"))
	add(t, s, earlier("a", "lost"), earlier("a", "kept"))
	save := saver()
	save.Run = func(ctx context.Context, made tool.Call) (tool.Result, error) {
		list := made.Artifacts.List()
		if len(list) != 2 {
			t.Errorf("the call lists %+v, want the missing version too", list)
		}
		_, missing := made.Artifacts.Open(ctx, "a", 1)
		if !errors.Is(missing, tool.ErrMissingBytes) {
			t.Errorf("Open = %v, want an error matching ErrMissingBytes", missing)
		}
		body, err := made.Artifacts.Open(ctx, "a", 2)
		if got := opened(t, body, err); got != "kept" {
			t.Errorf("opened %q, want the other version", got)
		}
		blobs.broken = down
		_, broken := made.Artifacts.Open(ctx, "a", 2)
		blobs.broken = nil
		_, noVersion := made.Artifacts.Open(ctx, "a", 3)
		_, noName := made.Artifacts.Open(ctx, "b", 1)
		for _, err := range []error{broken, noVersion, noName} {
			if err == nil || errors.Is(err, tool.ErrMissingBytes) {
				t.Errorf("Open = %v, want an error that doesn't say the bytes are missing", err)
			}
		}
		if !errors.Is(broken, down) || !strings.Contains(noVersion.Error(), `no version 3 of artifact "a"`) {
			t.Errorf("Open = %v and %v, want the store's error and the version's", broken, noVersion)
		}
		return tool.Result{Artifacts: []tool.Artifact{markdown("a", "new")}}, nil
	}
	answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(save)}.Run(t.Context(), agent.Answer{Session: s}))
	if got := lastText(reqs()[1]); got != savedLine("a", 3, 3) {
		t.Errorf("the model was sent %q, want the version after the missing one's", got)
	}
}

func TestAfterToolSeesAnArtifactsLineAndCannotDropTheArtifact(t *testing.T) {
	boom := errors.New("boom")
	cases := map[string]struct {
		hook  func(out *protocol.FunctionCallOutput) error
		sent  string
		fails error
	}{
		"it leaves the output": {hook: func(*protocol.FunctionCallOutput) error { return nil }, sent: "saved\n" + savedLine("a", 1, 3)},
		"it drops the line": {sent: "saved", hook: func(out *protocol.FunctionCallOutput) error {
			out.OutputParts = out.OutputParts[:1]
			return nil
		}},
		"it replaces the output": {sent: "redacted", hook: func(out *protocol.FunctionCallOutput) error {
			*out = protocol.FunctionCallOutput{Output: "redacted"}
			return nil
		}},
		"it fails": {fails: boom, hook: func(*protocol.FunctionCallOutput) error { return boom }},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, toolReply(t, call{"c1", "save", `{}`}), textReply(t, "Done."))
			s, blobs := lossy(t, user("hi"))
			var seen []protocol.ContentPart
			r := collect(t, agent.Agent{
				Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(saver(markdown("a", "one"))),
				Hooks: []hook.Hooks{{AfterTool: func(_ context.Context, _ protocol.FunctionCall, out *protocol.FunctionCallOutput) error {
					seen = slices.Clone(out.OutputParts)
					return c.hook(out)
				}}},
			}.Run(t.Context(), agent.Answer{Session: s}))
			if want := []protocol.ContentPart{protocol.InputText{Text: "saved"}, protocol.InputText{Text: savedLine("a", 1, 3)}}; !slices.Equal(seen, want) {
				t.Errorf("AfterTool saw %+v, want %+v", seen, want)
			}
			if c.fails != nil {
				if !errors.Is(r.err, c.fails) || len(session.Artifacts(s.Branch())) != 0 || len(blobs.names) != 0 {
					t.Errorf("the answer ended with %v and %d blobs, want the hook's error and nothing saved", r.err, len(blobs.names))
				}
				return
			}
			if got := lastText(reqs()[1]); r.err != nil || got != c.sent {
				t.Errorf("the model was sent %q, %v; want %q", got, r.err, c.sent)
			}
			if got := heldArtifacts(t, s); !slices.Equal(got, []string{"a 1: one"}) || !slices.Contains(kinds(r), "saved a 1") {
				t.Errorf("the session holds %q after %q, want the artifact saved and reported", got, kinds(r))
			}
		})
	}
}

func TestAnArtifactThatCannotBeStoredFailsTheAnswerAndSavesNothing(t *testing.T) {
	for name, c := range map[string]struct {
		fail error
		want []string
	}{
		"the store fails": {fail: errFull, want: []string{"c1 " + failedStart}},
		"a conflict":      {fail: store.ErrConflict},
	} {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, toolReply(t, call{"c1", "save", `{}`}), textReply(t, "never"))
			sessions, w, in := watching(t, user("hi"))
			failed := false
			w.during = func(batch []string) error {
				if slices.Equal(batch, []string{"item"}) && len(w.batches) > 1 && !failed {
					failed = true
					return c.fail
				}
				return nil
			}
			r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(saver(markdown("a", "one")))}.Run(t.Context(), in))
			if !errors.Is(r.err, c.fail) || len(reqs()) != 1 || slices.Contains(kinds(r), "saved a 1") {
				t.Errorf("error %v after %q, want the store's and no ArtifactSaved", r.err, kinds(r))
			}
			again := open(t, sessions, in.Session.ID())
			if got := storedOutputs(again); !slices.Equal(got, c.want) || len(session.Artifacts(again.Branch())) != 0 {
				t.Errorf("the session holds %q and %+v, want %q and no artifact", got, session.Artifacts(again.Branch()), c.want)
			}
		})
	}
}

func TestAnAnswerHoldsNoArtifactItStored(t *testing.T) {
	const size, saves = 8 << 20, 3
	s := create(t, inMemory(t), user("hi"))
	var replies []string
	for i := range saves {
		replies = append(replies, streamOf(toolReply(t, call{fmt.Sprintf("c%d", i+1), "save", `{}`})))
	}
	replies = append(replies, streamOf(toolReply(t, call{"c9", "measure", `{}`})), streamOf(textReply(t, "Done.")))
	client, err := ai.New("http://model.test", &http.Client{Transport: &discarding{replies: replies}}, completions.New(completions.Options{}), ai.Options{})
	if err != nil {
		t.Fatal(err)
	}
	save := saver()
	save.Run = func(context.Context, tool.Call) (tool.Result, error) {
		return tool.Result{Artifacts: []tool.Artifact{{Name: "a", Type: "text/plain", Data: bytes.Repeat([]byte("a"), size)}}}, nil
	}
	var grown int64
	before := heap()
	measure := tool.Tool{Name: "measure", Facts: tool.Facts{ReadOnly: true}, Run: func(context.Context, tool.Call) (tool.Result, error) {
		grown = heap() - before
		return tool.Text("measured"), nil
	}}
	r := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: saves + 2, Trusted: sources(save, measure)}.Run(t.Context(), agent.Answer{Session: s}))
	t.Logf("the heap grew by %d KiB with %d MiB of artifacts stored", grown>>10, saves*size>>20)
	if len(session.Artifacts(s.Branch())) != saves || len(r.turns) != saves+2 {
		t.Fatalf("the session holds %+v after %d turns, want %d versions", session.Artifacts(s.Branch()), len(r.turns), saves)
	}
	if grown > size/4 {
		t.Errorf("the heap grew by %d KiB as a later call's tool ran, want the answer to hold none of the %d MiB it stored", grown>>10, saves*size>>20)
	}
}

func TestAnArtifactIsCarriedByAnAskedCallsApproval(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c1", "save", `{}`}, call{"c2", "other", `{}`}), textReply(t, "Done."))
	other := saver(markdown("a", "allowed"))
	other.Name = "other"
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(saver(markdown("a", "approved")), other),
		Policy: policy.Rules{{Tool: "save", Effect: policy.Ask}, {Tool: "other", Effect: policy.Allow}}}
	in := hi(t)
	answered(t, a.Run(t.Context(), in))
	answered(t, a.Resume(t.Context(), in, approving(t, in.Session, "c1")))
	if got, want := heldArtifacts(t, in.Session), []string{"a 1: allowed", "a 2: approved"}; !slices.Equal(got, want) {
		t.Errorf("the session holds %q, want %q, numbered as they were stored", got, want)
	}
	texts := sentToolTexts(reqs()[1])
	slices.Sort(texts)
	if want := []string{"saved\n" + savedLine("a", 1, 7), "saved\n" + savedLine("a", 2, 8)}; !slices.Equal(texts, want) {
		t.Errorf("the model was sent %q, want %q", texts, want)
	}
}
