package chat_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"
	"github.com/standards-lab/go-core/event"

	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/tool"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
)

var (
	filler = strings.Repeat("word", 200)
	tight  = compact.Settings{Window: 2_000, Reserve: 1_000, Keep: 200}
)

func said(text string) session.Item {
	return session.Item{Item: protocol.Message{Role: protocol.RoleAssistant, Content: []protocol.ContentPart{protocol.OutputText{Text: text}}}}
}

func asked(text string) session.Item {
	return session.Item{Item: protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: text}}}}
}

func replied(input, output int) session.Response {
	return session.Response{Call: 1, Model: "agent", Usage: protocol.Usage{InputTokens: input, OutputTokens: output, TotalTokens: input + output}}
}

func (h stored) called(t *testing.T, id, output string, started bool) string {
	t.Helper()
	call := h.append(t, session.Item{Item: protocol.FunctionCall{CallID: id, Name: "read", Arguments: "{}"}})[0].ID
	if started {
		h.append(t, session.ToolStart{Entry: call, Arguments: []byte("{}"), RunKey: id})
	}
	return h.append(t, session.Item{Item: protocol.FunctionCallOutput{CallID: id, Output: output}, Answers: call})[0].ID
}

func (h stored) thread(t *testing.T) chat.Thread {
	t.Helper()
	th, err := h.service.Read(t.Context(), h.session.ID())
	if err != nil {
		t.Fatal(err)
	}
	return th
}

func line(items []chat.Item) []string {
	var out []string
	for _, it := range items {
		switch it["type"] {
		case "message":
			b, _ := json.Marshal(it["content"])
			var parts []struct{ Text string }
			_ = json.Unmarshal(b, &parts)
			out = append(out, parts[0].Text)
		case "function_call_output":
			out = append(out, fmt.Sprintf("%v: %v", it["outcome"], it["output"]))
		case "compaction":
			out = append(out, fmt.Sprintf("[%v %v>%v]", it["summary"], it["tokens_before"], it["tokens_after"]))
		}
	}
	return out
}

func wantLine(t *testing.T, what string, items []chat.Item, want ...string) {
	t.Helper()
	if got := line(items); !slices.Equal(got, want) {
		t.Errorf("%s shows %q, want %q", what, got, want)
	}
}

func TestService_AThreadMarksEachCheckpointAndKeepsEveryItemWhole(t *testing.T) {
	h := storing(t)
	h.append(t, asked("one"))
	pinned := h.append(t, said("pinned"))[0].ID
	h.append(t, replied(10, 5), session.Pin{Entry: pinned})
	second := h.append(t, asked("two"))[0].ID
	ran := h.called(t, "c1", filler, true)
	third := h.append(t, said("three"))[0].ID
	first := h.append(t, session.Clearing{Outputs: []string{ran}}, session.Checkpoint{Summary: "S1", First: second, Before: 900, After: 300})[1].ID
	later := h.append(t, asked("four"), session.Checkpoint{Summary: "S2", First: third, Before: 800, After: 200})

	items := h.thread(t).Items
	wantLine(t, "the thread", items, "one", "pinned", "[S1 900>300]", "two", "Ran · cleared: "+filler, "[S2 800>200]", "three", "four")
	if items[2]["id"] != first || items[6]["id"] != later[1].ID {
		t.Errorf("the markers' ids are %v and %v, want their checkpoints' entries, %s and %s", items[2]["id"], items[6]["id"], first, later[1].ID)
	}

	fork, err := h.service.Fork(t.Context(), h.session.ID(), chat.Fork{Entry: later[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	copied, err := h.service.Read(t.Context(), fork.ID)
	if err != nil {
		t.Fatal(err)
	}
	wantLine(t, "a fork from after the first checkpoint", copied.Items, "one", "pinned", "[S1 900>300]", "two", "Ran · cleared: "+filler, "three", "four")
	if fork, err = h.service.Fork(t.Context(), h.session.ID(), chat.Fork{Entry: third}); err != nil {
		t.Fatal(err)
	}
	if copied, err = h.service.Read(t.Context(), fork.ID); err != nil {
		t.Fatal(err)
	}
	wantLine(t, "a fork from before any", copied.Items, "one", "pinned", "two", "Ran: "+filler, "three")
}

func TestService_AnEditFromBeforeACheckpointHasNoneOfItAndAMoveBackHasItAll(t *testing.T) {
	h := storing(t)
	h.service.Models[0].Compaction = compact.Settings{Window: 100_000}
	h.append(t, asked("one"))
	ran := h.called(t, "c1", filler, true)
	h.append(t, replied(900, 5))
	second := h.append(t, asked("two"))[0].ID
	last := h.append(t, session.Clearing{Outputs: []string{ran}}, session.Checkpoint{Summary: "S", First: second, Before: 905, After: 50})[1].ID
	compacted := h.thread(t)

	edited, err := h.service.Edit(t.Context(), h.session.ID(), chat.Edit{Entry: second, Text: "deux"})
	if err != nil {
		t.Fatal(err)
	}
	done(t, h.service, edited)
	th := h.thread(t)
	wantLine(t, "the edit's branch", th.Items, "one", "Ran: "+filler, "deux", "Done.")
	if b, a := compacted.Session.Usage.Context, edited.Usage.Context; b >= 905 || a != 905 {
		t.Errorf("the context is %d after the checkpoint and %d as the edit leaves it, want less than the 905 it starts again from", b, a)
	}
	if _, err := h.service.Move(t.Context(), h.session.ID(), chat.Move{Entry: last}); err != nil {
		t.Fatal(err)
	}
	if back := h.thread(t); !reflect.DeepEqual(back.Items, compacted.Items) || *back.Session.Usage != *compacted.Session.Usage {
		t.Errorf("the branch moved back to shows %q with %+v, want %q with %+v", line(back.Items), back.Session.Usage, line(compacted.Items), compacted.Session.Usage)
	}
}

func TestService_AMarkerWithNoEstimatesLeavesThemOut(t *testing.T) {
	h := storing(t)
	h.append(t, asked("one"))
	second := h.append(t, asked("two"))[0].ID
	h.append(t, session.Checkpoint{Summary: "S", First: second})
	mark := h.thread(t).Items[1]
	for _, field := range []string{"tokens_before", "tokens_after"} {
		if v, ok := mark[field]; ok {
			t.Errorf("the marker has %s = %v, want the field absent", field, v)
		}
	}
}

func TestService_AClearedOutputKeepsItsOutcomeAndSaysItIsCleared(t *testing.T) {
	h := storing(t)
	h.append(t, session.Begin{}, asked("go"))
	ran := h.called(t, "c1", "ran", true)
	denied := h.called(t, "c2", `{"error":"the person denied the call"}`, false)
	refused := h.called(t, "c3", `{"error":"no such tool"}`, false)
	handed := h.append(t, session.Item{Item: protocol.FunctionCall{CallID: "h", Name: "describe_image", Arguments: "{}"}},
		session.Item{Item: protocol.FunctionCallOutput{CallID: "h", Output: "a square"}}, session.Usage{Model: "vision"}, said("done"), replied(10, 5), session.End{Outcome: session.Finished})[1].ID
	h.append(t, session.Begin{}, asked("again"))
	closed := h.called(t, "c4", `{"error":"not run"}`, false)
	h.append(t, session.End{Outcome: session.Failed})

	texts := []string{"ran", `{"error":"the person denied the call"}`, `{"error":"no such tool"}`, "a square"}
	wantLine(t, "the thread before", h.thread(t).Items, "go", "Ran: "+texts[0], "Denied: "+texts[1], "Refused: "+texts[2], "Ran: "+texts[3], "done", "again", `<nil>: {"error":"not run"}`)
	h.append(t, session.Clearing{Outputs: []string{ran, denied}})
	h.append(t, session.Clearing{Outputs: []string{ran, refused, handed, closed}})
	wantLine(t, "the thread after", h.thread(t).Items, "go", "Ran · cleared: "+texts[0], "Denied · cleared: "+texts[1], "Refused · cleared: "+texts[2],
		"Ran · cleared: "+texts[3], "done", "again", `Cleared: {"error":"not run"}`)
}

func compacting(req aitest.ChatRequest) (summary bool, held int) {
	for _, m := range req.Messages {
		held += (len(m.Text) + 3) / 4
	}
	return strings.HasPrefix(req.Messages[0].Text, "You write the summary"), held
}

func reads(t *testing.T, text string, input, output int) aitest.Reply {
	t.Helper()
	frame := func(v any) aitest.Frame {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return aitest.Frame{Data: string(b)}
	}
	choice := func(delta map[string]any, finish any) map[string]any {
		return map[string]any{"model": "agent", "choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}}
	}
	return aitest.RawReply{Frames: []aitest.Frame{
		frame(choice(map[string]any{"role": "assistant", "content": text}, nil)),
		frame(choice(map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "c", "type": "function", "function": map[string]any{"name": "read", "arguments": "{}"}}}}, nil)),
		frame(choice(map[string]any{}, "tool_calls")),
		frame(map[string]any{"model": "agent", "choices": []any{}, "usage": map[string]any{"prompt_tokens": input, "completion_tokens": output, "total_tokens": input + output}}),
		{Data: "[DONE]"},
	}}
}

func reader(output string) tool.Source {
	return tool.List{{Name: "read", Facts: tool.Facts{ReadOnly: true}, Run: func(context.Context, tool.Call) (tool.Result, error) { return tool.Text(output), nil }}}
}

func followed(t *testing.T, s *chat.Service, id string) []event.Event {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), wait)
	defer cancel()
	var got []event.Event
	ended, ran := errors.New("ended"), false
	err := s.Follow(ctx, "", func(e chat.Event) error {
		ce, err := event.DecodeJSON(e.Document)
		if err != nil || ce.Subject != id {
			return err
		}
		got = append(got, ce)
		if ce.Type != chat.TypeUpdated {
			return nil
		}
		switch summaryOf(t, e).State {
		case chat.Running:
			ran = true
		case chat.Done:
			if ran {
				return ended
			}
		}
		return nil
	})
	if !errors.Is(err, ended) {
		t.Fatalf("Follow = %v before the answer ended; read %d events", err, len(got))
	}
	return got
}

func data[T any](t *testing.T, b []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestService_TheStreamCarriesWhatACompactionChangesAndTheFiguresAsTheyGrow(t *testing.T) {
	const turns = 7
	var calls, spent atomic.Int64
	s := serviceOver(t, &memory.Streams{}, 0, 0, func(req aitest.ChatRequest) aitest.Reply {
		summary, held := compacting(req)
		n := calls.Add(1)
		if summary {
			calls.Add(-1)
			spent.Add(int64(held + 7))
			return aitest.ChatReply{Text: "S", PromptTokens: held, CompletionTokens: 7, TotalTokens: held + 7}
		}
		spent.Add(int64(held + 210))
		if n == turns {
			return aitest.ChatReply{Text: "Done.", PromptTokens: held, CompletionTokens: 210, TotalTokens: held + 210}
		}
		return reads(t, fmt.Sprintf("step %d %s", n, filler), held, 210)
	})
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	s.Models[0].Compaction = tight
	s.Tools = []tool.Source{reader(filler + filler + filler)}
	sum, err := s.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if sum.Usage != nil {
		t.Errorf("a new session's usage is %+v, want none", sum.Usage)
	}
	if _, err := s.Send(t.Context(), sum.ID, chat.Message{Text: "Read it all"}); err != nil {
		t.Fatal(err)
	}

	var items []chat.Item
	var totals []int
	outcomes, markers := 0, 0
	for _, e := range followed(t, s, sum.ID) {
		switch e.Type {
		case chat.TypeUpdated:
			u := data[chat.Summary](t, e.Data).Usage
			if u == nil {
				if len(totals) > 0 {
					t.Error("the figures went once they had come")
				}
				continue
			}
			if u.Window != tight.Window || u.Context <= 0 {
				t.Errorf("the usage is %+v, want a context of the window", u)
			}
			if len(totals) == 0 || totals[len(totals)-1] != u.Total {
				totals = append(totals, u.Total)
			}
		case chat.TypeAppended:
			a := data[chat.Appended](t, e.Data)
			items = append(items, a.Items...)
			for _, it := range items {
				id, _ := it["id"].(string)
				if o, ok := a.Outcomes[id]; ok {
					it["outcome"] = o
					outcomes++
				}
			}
			for _, m := range a.Markers {
				markers++
				at := slices.IndexFunc(items, func(it chat.Item) bool { return it["id"] == m.Before })
				if at < 0 {
					t.Fatalf("a marker goes before %q, which the stream hasn't sent", m.Before)
				}
				items = slices.Insert(items, at, m.Item)
			}
		}
	}
	if outcomes == 0 || markers < 2 {
		t.Fatalf("the stream changed %d outcomes and placed %d markers, want some and several", outcomes, markers)
	}
	th, err := s.Read(t.Context(), sum.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(th.Items)
	if err != nil {
		t.Fatal(err)
	}
	if read := data[[]chat.Item](t, b); !reflect.DeepEqual(items, read) {
		t.Errorf("the stream's thread is %q, want the read's, %q", line(items), line(read))
	}
	if n := len(line(th.Items)); n != 2*turns+markers {
		t.Errorf("the thread shows %d messages, outputs, and markers, want every one of %d and %d", n, 2*turns, markers)
	}
	u := th.Session.Usage
	if len(totals) < turns || !slices.IsSorted(totals) || u.Total != int(spent.Load()) || u.Input+u.Output != u.Total {
		t.Errorf("the totals are %v, ending as %+v, want one for each reply, up to the %d the endpoint reported", totals, u, spent.Load())
	}
}

func TestService_AnAnswerWhoseSummaryFailsGoesOnAndLogsNoneOfTheHistory(t *testing.T) {
	const secret = "the-history's-words"
	for name, reply := range map[string]aitest.Reply{
		"refused":   aitest.ChatReply{Refusal: "I won't repeat " + secret},
		"answered":  aitest.ErrorReply{Status: http.StatusBadRequest, Message: "can't take " + secret},
		"cut short": aitest.ChatReply{Text: secret, Finish: "length"},
	} {
		t.Run(name, func(t *testing.T) {
			s := serviceOver(t, &memory.Streams{}, 0, 0, func(req aitest.ChatRequest) aitest.Reply {
				if summary, _ := compacting(req); summary {
					return reply
				}
				return aitest.ChatReply{Text: "Fine.", PromptTokens: 5_000, CompletionTokens: 5, TotalTokens: 5_005}
			})
			var log bytes.Buffer
			s.Logger = slog.New(slog.NewTextHandler(&log, nil))
			s.Models[0].Compaction = tight
			sum, err := s.Create(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			for i := range 2 {
				sent, err := s.Send(t.Context(), sum.ID, chat.Message{Text: fmt.Sprintf("%d %s %s", i, secret, filler)})
				if err != nil {
					t.Fatal(err)
				}
				done(t, s, sent)
			}
			if err := s.Shutdown(t.Context()); err != nil {
				t.Fatal(err)
			}
			th, err := s.Read(t.Context(), sum.ID)
			if err != nil {
				t.Fatal(err)
			}
			if th.Session.State != chat.Done || th.Session.Failure != "" || len(th.Items) != 4 {
				t.Errorf("the session is %s, %q, with %d items; want its answer to have gone on", th.Session.State, th.Session.Failure, len(th.Items))
			}
			if got := log.String(); strings.Count(got, "a summary can't be written") != 1 || strings.Contains(got, secret) {
				t.Errorf("the log holds %s, want one line on the summary with none of the history", got)
			}
		})
	}
}

func TestService_TheFiguresFollowTheBranchAndTotalEveryOne(t *testing.T) {
	h := storing(t)
	h.service.Models[0].Compaction = compact.Settings{Window: 1_000, Reserve: 100}
	h.service.Models = append(h.service.Models, chat.Model{Name: "other", Client: h.service.Models[0].Client})
	root := h.append(t, asked("one"))[0].ID
	if got := h.summary(t).Usage; got != nil {
		t.Errorf("before the first reply the usage is %+v, want none", got)
	}
	want := func(what string, got *chat.Usage, want chat.Usage) {
		t.Helper()
		if got == nil || *got != want {
			t.Errorf("%s: the usage is %+v, want %+v", what, got, want)
		}
	}
	if err := h.session.Move(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	h.append(t, session.Begin{}, session.Usage{Model: "vision", Tokens: protocol.Usage{InputTokens: 40, OutputTokens: 2}})
	if got := h.summary(t).Usage; got != nil {
		t.Errorf("after a handoff alone the usage is %+v, want none", got)
	}
	long := h.append(t, asked("two"), said("a"), replied(600, 20), session.End{Outcome: session.Finished})
	want("the first answer", h.summary(t).Usage, chat.Usage{Context: 620, Window: 1_000, Total: 662, Input: 640, Output: 22})
	if err := h.session.Move(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	h.append(t, session.Begin{}, said("b"), replied(1_100, 5), session.End{Outcome: session.Finished})
	want("another branch, past the window", h.summary(t).Usage, chat.Usage{Context: 1_105, Window: 1_000, Total: 1_767, Input: 1_100, Output: 5})
	moved, err := h.service.Move(t.Context(), h.session.ID(), chat.Move{Entry: long[len(long)-1].ID})
	if err != nil {
		t.Fatal(err)
	}
	want("back on the first", moved.Usage, chat.Usage{Context: 620, Window: 1_000, Total: 1_767, Input: 640, Output: 22})

	set, err := h.service.SetSettings(t.Context(), h.session.ID(), chat.Settings{Model: "other"})
	if err != nil {
		t.Fatal(err)
	}
	want("an alias that compacts nothing", set.Usage, chat.Usage{Context: 620, Total: 1_767, Input: 640, Output: 22})
	if b, err := json.Marshal(set.Usage); err != nil || strings.Contains(string(b), "window") {
		t.Errorf("the usage with no window is %s, %v; want the field absent", b, err)
	}

	fork, err := h.service.Fork(t.Context(), h.session.ID(), chat.Fork{Entry: long[1].ID})
	if err != nil {
		t.Fatal(err)
	}
	if fork.Usage != nil {
		t.Errorf("a fork from before the reply's usage has %+v, want none", fork.Usage)
	}
	if h.session, err = (session.Sessions{Streams: h.service.Streams, ScratchDir: h.service.ScratchDir}).Open(t.Context(), h.session.ID()); err != nil {
		t.Fatal(err)
	}
	h.append(t, asked("three"))
	if fork, err = h.service.Fork(t.Context(), h.session.ID(), chat.Fork{Entry: h.thread(t).Items[2]["id"].(string)}); err != nil {
		t.Fatal(err)
	}
	if got := fork.Usage; got == nil || got.Total != 0 || got.Input != 0 || got.Context != 622 {
		t.Errorf("a fork of a replied branch has %+v, want its context and no tokens of its own", got)
	}
}

type listed struct {
	tool.Source
	times atomic.Int64
}

func (l *listed) Tools(ctx context.Context) ([]tool.Tool, error) {
	l.times.Add(1)
	return l.Source.Tools(ctx)
}

func TestService_AContextIsEstimatedOncePerStoredEntryAndCountsTheToolsAfterACompaction(t *testing.T) {
	h := storing(t)
	source := &listed{Source: reader("")}
	h.service.Tools = []tool.Source{source}
	h.append(t, asked("one"), said("a"), replied(600, 20))
	before := h.summary(t).Usage
	for range 5 {
		h.summary(t)
	}
	if n := source.times.Load(); n != 1 {
		t.Errorf("six reads of one state estimated the context %d times, want once", n)
	}
	second := h.append(t, asked("two"))[0].ID
	h.append(t, session.Checkpoint{Summary: "S", First: second, Before: 620, After: 100})
	after := h.summary(t).Usage
	bare := compact.Estimate(h.session.Branch(), "", nil)
	if before.Context != 620 || after.Context <= bare {
		t.Errorf("the context is %d, then %d, want 620, then more than the %d without the tools", before.Context, after.Context, bare)
	}
	if n := source.times.Load(); n != 2 {
		t.Errorf("a new state estimated the context %d times in all, want twice", n)
	}
}
