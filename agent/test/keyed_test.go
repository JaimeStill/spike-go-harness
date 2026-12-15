package agent_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/internal/jsonltest"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const unchanged = "the guide is unchanged"

func versions(t *testing.T) tool.Tool {
	runs := []func(context.Context, tool.Call) (tool.Result, error){
		pinned(guide, &tool.Pin{Key: "guide", Version: "1"}),
		pinned(unchanged, nil),
		pinned(guide2, &tool.Pin{Key: "guide", Version: "2"}),
	}
	return tool.Tool{Name: "guide", Facts: tool.Facts{ReadOnly: true}, Run: func(ctx context.Context, c tool.Call) (tool.Result, error) {
		if len(runs) == 0 {
			t.Error("the guide was read a fourth time")
			return tool.Result{}, nil
		}
		run := runs[0]
		runs = runs[1:]
		return run(ctx, c)
	}}
}

func TestALaterPinWithAKeyReplacesTheEarlierAtTheNextCompaction(t *testing.T) {
	const turns = 30
	stores := map[string]session.Sessions{
		"memory": inMemory(t),
		"jsonl":  {Streams: jsonltest.Open(t, t.TempDir()).Streams(), ScratchDir: t.TempDir()},
	}
	for name, sessions := range stores {
		t.Run(name, func(t *testing.T) {
			second := 0
			client, sent := route(t, func(n int, req aitest.ChatRequest) aitest.Reply {
				held := 0
				for _, m := range req.Messages {
					held += (len(m.Text) + 3) / 4
				}
				step := call{fmt.Sprintf("c%d", n), "read", `{}`}
				switch {
				case n <= 2:
					step = call{fmt.Sprintf("g%d", n), "guide", `{}`}
				case second == 0 && strings.HasPrefix(sentLine(req)[0], "user summary"):
					second, step = n, call{"g3", "guide", `{}`}
				case n%turns == 0:
					return reporting(t, held, 10, textReply(t, "Done."))
				}
				return reporting(t, held, 210, reply(t, "tool_calls", fmt.Sprintf("step %d %s", n, words), step))
			}, summedInTurn(t))
			in := agent.Answer{Session: create(t, sessions, user("hi"))}
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: turns, Compaction: small, Trusted: sources(reader(tool.Facts{}), versions(t))}
			answered(t, a.Run(t.Context(), in))

			models, summaries := sent.requests()
			if second == 0 || timesSent(models[second], guide) != 1 || timesSent(models[second], guide2) != 1 {
				t.Fatalf("the request after the second pin, %d, doesn't hold both guides", second+1)
			}
			for i, req := range models[1:second] {
				if timesSent(req, guide) != 1 || timesSent(req, guide2) != 0 {
					t.Errorf("request %d, ahead of the second pin, doesn't hold the first guide alone", i+2)
				}
			}
			for i, req := range models[second:] {
				if timesSent(req, guide2) != 1 {
					t.Errorf("request %d holds the second guide %d times, want once", second+i+1, timesSent(req, guide2))
				}
			}
			last := models[len(models)-1]
			if timesSent(last, guide) != 0 || timesSent(last, unchanged) != 0 {
				t.Error("the last request holds the replaced guide, or the output that was never pinned")
			}
			since := 0
			for _, e := range slices.Backward(in.Session.Branch()) {
				if _, ok := e.Data.(session.Pin); ok {
					break
				}
				if _, ok := e.Data.(session.Checkpoint); ok {
					since++
				}
			}
			if since < 2 {
				t.Fatalf("%d checkpoints follow the second pin, want two or more", since)
			}
			covering := 0
			for _, req := range summaries {
				covering += strings.Count(history(t, req), guide)
				if strings.Contains(history(t, req), guide2) {
					t.Error("a summary was asked to cover the guide in force")
				}
			}
			if covering != 1 {
				t.Errorf("the replaced guide was summarized %d times, want once", covering)
			}
			checkAnswersPaired(t, models)

			force := func(s *session.Session, call, version string) {
				t.Helper()
				want := map[string]session.Pin{"guide": {Entry: entryOf(t, s, call), Key: "guide", Version: version}}
				if got := session.Keyed(s.Branch()); !reflect.DeepEqual(got, want) {
					t.Errorf("the pins in force are %+v, want %+v", got, want)
				}
			}
			goOn := func(what string, s *session.Session, holds, lacks string) {
				t.Helper()
				was := len(checkpoints(s))
				answered(t, a.Run(t.Context(), agent.Answer{Session: s, Input: []protocol.Item{user("more")}}))
				if len(checkpoints(s)) < was+2 {
					t.Fatalf("%s: %d checkpoints, after %d, want two more", what, len(checkpoints(s)), was)
				}
				models, _ := sent.requests()
				if last := models[len(models)-1]; timesSent(last, holds) != 1 || timesSent(last, lacks) != 0 {
					t.Errorf("%s: the last request doesn't hold the guide in force there alone", what)
				}
			}
			reopened := open(t, sessions, in.Session.ID())
			force(reopened, "g3", "2")
			end, _ := reopened.Last()
			forked, err := reopened.Fork(t.Context(), sessions, end.ID)
			if err != nil {
				t.Fatal(err)
			}
			force(forked, "g3", "2")
			goOn("a fork", forked, guide2, guide)

			between := ""
			for _, e := range reopened.Branch() {
				if item, ok := e.Data.(session.Item); ok && item.Answers == entryOf(t, reopened, "g3") {
					break
				}
				if _, ok := e.Data.(session.Checkpoint); ok {
					between = e.ID
				}
			}
			if err := reopened.Move(t.Context(), between); err != nil {
				t.Fatal(err)
			}
			force(reopened, "g1", "1")
			goOn("a branch from between the pins", reopened, guide, guide2)
		})
	}
}

func TestAnInvalidPinOfATrustedToolIsItsCallsError(t *testing.T) {
	for name, pin := range map[string]tool.Pin{"a version with no key": {Version: "1"}, "a key": {Key: "\xff"}, "a version": {Key: "k", Version: "\xff"}} {
		t.Run(name, func(t *testing.T) {
			client, _ := serve(t, toolReply(t, call{"c1", "guide", `{}`}), textReply(t, "Done."))
			in := hi(t)
			guides := pinning(pin)
			r := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(guides)}.Run(t.Context(), in))
			if got := errorText(t, text(r.results[0])); !strings.Contains(got, "tool guide's result can't be stored: its pin") || len(pins(in.Session)) != 0 {
				t.Errorf("the output is the error %q, with the pins %q, want one of the pin and none", got, pins(in.Session))
			}
		})
	}
}

func adding(added hook.Added) []hook.Hooks {
	return []hook.Hooks{{BeforeModel: func(context.Context, int, *protocol.Request) (hook.Added, error) { return added, nil }}}
}

func TestAHooksPinsAndAnInputsAreStoredWithTheirItems(t *testing.T) {
	items := []protocol.Item{user("first"), user("second"), user("third")}
	pinning := []hook.Pin{{Item: 2, Key: "k", Version: "1"}, {Item: 0}}
	used := []hook.Usage{{Model: "vision", Tokens: tokens(7, 3)}}
	for name, c := range map[string]struct {
		give  func(*agent.Agent, *agent.Answer)
		batch []string
	}{
		"a hook's": {func(a *agent.Agent, _ *agent.Answer) {
			a.Hooks = adding(hook.Added{Items: items, Usage: used, Pins: pinning})
		}, []string{"begin", "item", "item", "item", "pin", "pin", "usage"}},
		"the input's": {func(_ *agent.Agent, in *agent.Answer) { in.Input, in.Pins = items, pinning }, []string{"begin", "item", "item", "item", "pin", "pin"}},
	} {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "Done."))
			s, w, in := watching(t, user("hi"))
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1}
			c.give(&a, &in)

			w.during = func([]string) error { return errFull }
			before := len(in.Session.Branch())
			if r := collect(t, a.Run(t.Context(), in)); !errors.Is(r.err, errFull) {
				t.Fatalf("error = %v, want the full disk's", r.err)
			}
			w.during = nil
			in.Session = open(t, s, in.Session.ID())
			if n := len(in.Session.Branch()); n != before {
				t.Fatalf("the session holds %d entries after the crash, want the %d before it", n, before)
			}

			answered(t, a.Run(t.Context(), in))
			checkBatches(t, w, c.batch, []string{"item", "response", "end"})
			branch := open(t, s, in.Session.ID()).Branch()
			var held []session.Data
			for _, e := range branch {
				if _, ok := e.Data.(session.Pin); ok {
					held = append(held, e.Data)
				}
			}
			if want := []session.Data{session.Pin{Entry: branch[4].ID, Key: "k", Version: "1"}, session.Pin{Entry: branch[2].ID}}; !reflect.DeepEqual(held, want) {
				t.Errorf("the pins are %+v, want %+v", held, want)
			}
			if got, want := sentTexts(reqs()[0]), []string{"user: hi", "user: first", "user: second", "user: third"}; !slices.Equal(got, want) {
				t.Errorf("sent %q, want %q", got, want)
			}
		})
	}
}

func TestAnInputsPinsNameItsItemsAndNotATasks(t *testing.T) {
	client, _ := serve(t, textReply(t, "Done."))
	in := hi(t)
	in.Input, in.Pins = []protocol.Item{user("mine")}, []hook.Pin{{Item: 0, Key: "k"}}
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1}
	answered(t, a.Await(t.Context(), in, starting("child", func(context.Context) []protocol.Item { return []protocol.Item{user("the task's")} })))
	for _, e := range in.Session.Branch() {
		if e.ID == session.Keyed(in.Session.Branch())["k"].Entry {
			if got := texts([]protocol.Item{e.Data.(session.Item).Item}); got[0] != "mine" {
				t.Errorf("the pin names %q, want the input's item", got)
			}
			return
		}
	}
	t.Error("no pin with the key k names an item")
}

func TestAPinThatIsNotAllowedFailsTheAnswerAndStoresNothingOfIt(t *testing.T) {
	items := []protocol.Item{protocol.Reasoning{ID: "r"}, user("given")}
	for name, c := range map[string]struct {
		pin  hook.Pin
		says string
	}{
		"below the first item":  {hook.Pin{Item: -1}, "pin 0 names item -1, of 2"},
		"past the last":         {hook.Pin{Item: 2}, "pin 0 names item 2, of 2"},
		"a version with no key": {hook.Pin{Item: 1, Version: "1"}, "no key"},
		"reasoning":             {hook.Pin{Item: 0, Key: "k"}, "is reasoning"},
		"a key not in UTF-8":    {hook.Pin{Item: 1, Key: "\xff"}, "UTF-8"},
	} {
		for from, give := range map[string]func(*agent.Agent, *agent.Answer){
			"a hook's": func(a *agent.Agent, _ *agent.Answer) {
				a.Hooks = adding(hook.Added{Items: items, Pins: []hook.Pin{c.pin}})
			},
			"the input's": func(_ *agent.Agent, in *agent.Answer) { in.Input, in.Pins = items, []hook.Pin{c.pin} },
		} {
			t.Run(name+", "+from, func(t *testing.T) {
				client, reqs := serve(t, textReply(t, "never"))
				s, _, in := watching(t, user("hi"))
				a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1}
				give(&a, &in)
				r := collect(t, a.Run(t.Context(), in))
				if r.err == nil || !strings.Contains(r.err.Error(), c.says) || len(reqs()) != 0 {
					t.Errorf("error = %v after %d model calls, want one that says %q after none", r.err, len(reqs()), c.says)
				}
				checkHolds(t, s, in.Session.ID(), "hi")
			})
		}
	}
}

func TestAToolsOutputAndItsPinAreLostTogetherInACrash(t *testing.T) {
	client, _ := serve(t, toolReply(t, call{"c1", "guide", `{}`}), textReply(t, "Done."))
	s, w, in := watching(t, user("hi"))
	guides := pinning(tool.Pin{Key: "guide", Version: "1"})
	guides.Facts.ReplaySafe = true
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 2, MaxReruns: 1, Trusted: sources(guides), Policy: policy.Rules{{Tool: "guide", Effect: policy.Allow}}}
	dead := false
	w.during = func(batch []string) error {
		if dead = dead || slices.Contains(batch, "pin"); dead {
			return errFull
		}
		return nil
	}
	if r := collect(t, a.Run(t.Context(), in)); !errors.Is(r.err, errFull) {
		t.Fatalf("error = %v, want the full disk's", r.err)
	}
	w.during = nil
	in.Session = open(t, s, in.Session.ID())
	if open := in.Session.Unanswered(); len(open) != 1 || open[0].State != session.CutOff || len(pins(in.Session)) != 0 {
		t.Fatalf("after the crash %+v are open, with the pins %q, want the call cut off and none", open, pins(in.Session))
	}
	answered(t, a.Run(t.Context(), in))
	if got, want := session.Keyed(in.Session.Branch())["guide"], (session.Pin{Entry: entryOf(t, in.Session, "c1"), Key: "guide", Version: "1"}); got != want {
		t.Errorf("the pin in force is %+v, want %+v", got, want)
	}
	if !slices.ContainsFunc(w.batches, func(b []string) bool { return slices.Equal(b, []string{"item", "pin"}) }) {
		t.Errorf("appends = %q, want the output and its pin in one", w.batches)
	}
}
