package agent_test

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/task"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const started = "started"

type work = func(context.Context) []protocol.Item

func gates(ids ...string) map[string]chan struct{} {
	m := make(map[string]chan struct{}, len(ids))
	for _, id := range ids {
		m[id] = make(chan struct{})
	}
	return m
}

func until(release <-chan struct{}, items ...protocol.Item) work {
	return func(ctx context.Context) []protocol.Item {
		select {
		case <-release:
			return items
		case <-ctx.Done():
			return nil
		}
	}
}

func lingering(ended *bool) work {
	return func(ctx context.Context) []protocol.Item {
		<-ctx.Done()
		synctest.Wait()
		*ended = true
		return []protocol.Item{user("too late")}
	}
}

func starting(id string, w work) func(context.Context) error {
	return func(ctx context.Context) error { return task.Start(ctx, id, w) }
}

func spawning(works map[string]work) tool.Tool {
	return tool.Tool{
		Name:  "spawn",
		Facts: tool.Facts{ReadOnly: true},
		Run: func(ctx context.Context, c tool.Call) (tool.Result, error) {
			if err := task.Start(ctx, c.ID, works[c.ID]); err != nil {
				return tool.Result{}, err
			}
			return tool.Text(started), nil
		},
	}
}

func spawn(release map[string]chan struct{}, cancelled chan<- string) tool.Tool {
	works := map[string]work{}
	for id, gate := range release {
		works[id] = func(ctx context.Context) []protocol.Item {
			select {
			case <-gate:
				return []protocol.Item{user("result of " + id)}
			case <-ctx.Done():
				cancelled <- id
				return []protocol.Item{user("cancelled " + id)}
			}
		}
	}
	return spawning(works)
}

func texts(items []protocol.Item) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		m, ok := item.(protocol.Message)
		if !ok || len(m.Content) != 1 {
			out = append(out, "?")
			continue
		}
		switch part := m.Content[0].(type) {
		case protocol.InputText:
			out = append(out, part.Text)
		case protocol.OutputText:
			out = append(out, part.Text)
		default:
			out = append(out, "?")
		}
	}
	return out
}

func lastText(req aitest.ChatRequest) string {
	return req.Messages[len(req.Messages)-1].Text
}

func TestStartAnswersAtOnceAndDeliversAheadOfTheNextCall(t *testing.T) {
	client, reqs := serve(t,
		toolReply(t, call{"c1", "spawn", `{}`}),
		textReply(t, "Started."),
		textReply(t, "Done."),
	)
	release := gates("c1")
	r := answered(t, handling(agent.Agent{
		Client: client, Model: "agent", MaxCalls: 4,
		Trusted: sources(spawn(release, make(chan string, 1))),
	}.Run(t.Context(), hi(t)), func(e agent.Event) {
		if _, ok := e.(agent.Waiting); ok {
			close(release["c1"])
		}
	}))
	want := []string{
		"start run", "appended 1", "model 1", "appended 2", "call c1", "appended 1", "result c1", "turn 1", "model 2", "appended 2", "turn 2",
		"waiting 1", "end c1", "appended 1", "model 3", "appended 3", "turn 3", "answer",
	}
	if got := kinds(r); !slices.Equal(got, want) {
		t.Fatalf("events = %q, want %q", got, want)
	}
	if got := r.result.Response.OutputText(); got != "Done." || len(r.result.Ended) != 0 {
		t.Errorf("answer = %q with ended items %q, want Done. once the task's result is delivered, and none left", got, texts(r.result.Ended))
	}
	if got := outputs(r.turns[0]); len(got) != 1 || got["c1"] != started {
		t.Errorf("first turn's tool outputs = %q, want the spawn call answered at once", got)
	}
	if got := texts(r.ends[0].Items); !slices.Equal(got, []string{"result of c1"}) {
		t.Errorf("the task end's items = %q, want the task's result", got)
	}
	if got := texts(r.turns[2].Input); !slices.Equal(got, []string{"result of c1"}) {
		t.Errorf("third turn's input = %q, want the task's result", got)
	}
	if len(reqs()) != 3 {
		t.Fatalf("model calls = %d, want 3", len(reqs()))
	}
	if second, third := lastText(reqs()[1]), lastText(reqs()[2]); second != started || third != "result of c1" {
		t.Errorf("second and third requests end with %q and %q, want the call's output, then the task's result", second, third)
	}
}

func TestTasksEndedTogetherAreDeliveredTogether(t *testing.T) {
	gate := new(aitest.Gate)
	held := textReply(t, "Started both.")
	held.Hold, held.HoldAfter = gate, 1
	client, reqs := serve(t,
		toolReply(t, call{"c1", "spawn", `{}`}, call{"c2", "spawn", `{}`}),
		held,
		textReply(t, "Done."),
	)
	release := gates("c1", "c2")
	ends := 0
	r := answered(t, handling(agent.Agent{
		Client: client, Model: "agent", MaxCalls: 4,
		Trusted: sources(spawn(release, make(chan string, 2))),
	}.Run(t.Context(), hi(t)), func(e agent.Event) {
		switch e := e.(type) {
		case agent.ModelEvent:
			if _, ok := e.Event.(protocol.ResponseCreated); ok && e.Call == 2 {
				gate.Await(t, 1)
				close(release["c2"])
				close(release["c1"])
			}
		case agent.TaskEnd:
			if ends++; ends == 2 {
				gate.Release(1)
			}
		}
	}))
	if len(reqs()) != 3 || len(r.turns) != 3 {
		t.Fatalf("model calls %d, turns %d, want 3 each", len(reqs()), len(r.turns))
	}
	var want []string
	for _, e := range r.ends {
		want = append(want, texts(e.Items)...)
	}
	if got := texts(r.turns[2].Input); len(got) != 2 || !slices.Equal(got, want) {
		t.Errorf("third turn's input = %q, want both results together, in the order the tasks ended, %q", got, want)
	}
	if len(r.waits) != 0 {
		t.Errorf("waits = %v, want none with both results ready", r.waits)
	}
}

func TestWakeCallsTheModelWhileTasksRun(t *testing.T) {
	client, reqs := serve(t,
		toolReply(t, call{"c1", "spawn", `{}`}),
		textReply(t, "Started."),
		textReply(t, "Noted."),
		textReply(t, "Done."),
	)
	release := gates("c1")
	wake := make(chan struct{}, 1)
	in := hi(t)
	in.Wake = wake
	before := func(_ context.Context, call int) ([]protocol.Item, error) {
		if call == 3 {
			return []protocol.Item{user("and another thing")}, nil
		}
		return nil, nil
	}
	waits := 0
	r := answered(t, handling(agent.Agent{
		Hooks:  beforeModel(before),
		Client: client, Model: "agent", MaxCalls: 4,
		Trusted: sources(spawn(release, make(chan string, 1))),
	}.Run(t.Context(), in), func(e agent.Event) {
		if _, ok := e.(agent.Waiting); !ok {
			return
		}
		if waits++; waits == 1 {
			wake <- struct{}{}
			return
		}
		close(release["c1"])
	}))
	if got := r.result.Response.OutputText(); got != "Done." || len(reqs()) != 4 || len(r.turns) != 4 {
		t.Fatalf("answer %q after %d calls and %d turns, want Done. after 4 each", got, len(reqs()), len(r.turns))
	}
	if !slices.Equal(r.waits, []int{1, 1}) {
		t.Errorf("waits = %v, want two waits on one task", r.waits)
	}
	if got := texts(r.turns[2].Input); !slices.Equal(got, []string{"and another thing"}) {
		t.Errorf("third turn's input = %q, want the host's item after the wake", got)
	}
	if got := texts(r.turns[3].Input); !slices.Equal(got, []string{"result of c1"}) {
		t.Errorf("fourth turn's input = %q, want the task's result", got)
	}
}

func TestAWakeBeforeAHookIsSpentOnIt(t *testing.T) {
	client, reqs := serve(t,
		toolReply(t, call{"c1", "spawn", `{}`}),
		textReply(t, "Noted."),
		textReply(t, "Done."),
	)
	release := gates("c1")
	wake := make(chan struct{}, 1)
	in := hi(t)
	in.Wake = wake
	left := -1
	before := func(_ context.Context, call int) ([]protocol.Item, error) {
		if call == 2 {
			left = len(wake)
		}
		return nil, nil
	}
	r := answered(t, handling(agent.Agent{
		Hooks:  beforeModel(before),
		Client: client, Model: "agent", MaxCalls: 4,
		Trusted: sources(spawn(release, make(chan string, 1))),
	}.Run(t.Context(), in), func(e agent.Event) {
		switch e := e.(type) {
		case agent.TurnEnd:
			if e.Turn.Call == 1 {
				wake <- struct{}{}
			}
		case agent.Waiting:
			close(release["c1"])
		}
	}))
	if left != 0 {
		t.Errorf("wakes waiting as the hook ran = %d, want the wake taken ahead of it", left)
	}
	if len(reqs()) != 3 || len(r.turns) != 3 || !slices.Equal(texts(r.turns[2].Input), []string{"result of c1"}) {
		t.Errorf("model calls %d, turns %+v, want the third call made for the task's result, not the spent wake", len(reqs()), r.turns)
	}
}

func TestDeliveryPrecedesAHooksItems(t *testing.T) {
	client, _ := serve(t,
		toolReply(t, call{"c1", "spawn", `{}`}, call{"c2", "block", `{}`}),
		textReply(t, "Done."),
	)
	release, ended := gates("c1"), make(chan struct{})
	block := tool.Tool{Name: "block", Facts: tool.Facts{ReadOnly: true}, Run: func(context.Context, tool.Call) (tool.Result, error) {
		close(release["c1"])
		<-ended
		return tool.Text("unblocked"), nil
	}}
	in := hi(t)
	before := func(_ context.Context, call int) ([]protocol.Item, error) {
		if call == 2 {
			return []protocol.Item{user("queued")}, nil
		}
		return nil, nil
	}
	r := answered(t, handling(agent.Agent{
		Hooks:  beforeModel(before),
		Client: client, Model: "agent", MaxCalls: 4,
		Trusted: sources(spawn(release, make(chan string, 1)), block),
	}.Run(t.Context(), in), func(e agent.Event) {
		if _, ok := e.(agent.TaskEnd); ok {
			close(ended)
		}
	}))
	if len(r.turns) != 2 {
		t.Fatalf("turns = %d, want 2", len(r.turns))
	}
	if got := texts(r.turns[1].Input); !slices.Equal(got, []string{"result of c1", "queued"}) {
		t.Errorf("second turn's input = %q, want the task's result, then the hook's item", got)
	}
}

func TestATaskAHookStartsIsDelivered(t *testing.T) {
	client, _ := serve(t, textReply(t, "Started."), textReply(t, "Done."))
	release := make(chan struct{})
	in := hi(t)
	before := func(ctx context.Context, call int) ([]protocol.Item, error) {
		if call > 1 {
			return nil, nil
		}
		return nil, task.Start(ctx, "queued", until(release, user("result")))
	}
	r := answered(t, handling(agent.Agent{Hooks: beforeModel(before), Client: client, Model: "agent", MaxCalls: 2}.Run(t.Context(), in), func(e agent.Event) {
		if _, ok := e.(agent.Waiting); ok {
			close(release)
		}
	}))
	want := []string{"start run", "appended 1", "model 1", "appended 2", "turn 1", "waiting 1", "end queued", "appended 1", "model 2", "appended 3", "turn 2", "answer"}
	if got := kinds(r); !slices.Equal(got, want) || !slices.Equal(texts(r.turns[1].Input), []string{"result"}) {
		t.Errorf("events = %q, turns %+v, want %q with the result in the second turn's input", got, r.turns, want)
	}
}

func TestStartOverTheLimitIsRefused(t *testing.T) {
	client, _ := serve(t,
		toolReply(t, call{"c1", "spawn", `{}`}, call{"c2", "spawn", `{}`}),
		textReply(t, "One started."),
		textReply(t, "Done."),
	)
	release := gates("c1", "c2")
	r := answered(t, handling(agent.Agent{
		Client: client, Model: "agent", MaxCalls: 4, MaxTasks: 1,
		Trusted: sources(spawn(release, make(chan string, 2))),
	}.Run(t.Context(), hi(t)), func(e agent.Event) {
		if _, ok := e.(agent.Waiting); ok {
			close(release["c1"])
		}
	}))
	if len(r.turns) != 3 {
		t.Fatalf("turns = %d, want 3", len(r.turns))
	}
	outs := outputs(r.turns[0])
	if len(outs) != 2 || outs["c1"] != started {
		t.Fatalf("first turn's tool outputs = %q, want the first call started", outs)
	}
	if msg := errorText(t, outs["c2"]); !strings.Contains(msg, "most tasks: 1 running") {
		t.Errorf("second call's error = %q, want it to name the limit", msg)
	}
	if got := texts(r.turns[2].Input); !slices.Equal(got, []string{"result of c1"}) {
		t.Errorf("third turn's input = %q, want only the started task's result", got)
	}
}

func TestCancellingTheRunCancelsEveryTask(t *testing.T) {
	for range 16 {
		client, reqs := serve(t,
			toolReply(t, call{"c1", "spawn", `{}`}, call{"c2", "spawn", `{}`}),
			textReply(t, "Started both."),
		)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		cancelled := make(chan string, 2)
		var got []string
		r := collect(t, handling(agent.Agent{
			Client: client, Model: "agent", MaxCalls: 4,
			Trusted: sources(spawn(gates("c1", "c2"), cancelled)),
		}.Run(ctx, hi(t)), func(e agent.Event) {
			if _, ok := e.(agent.Waiting); ok {
				cancel()
				got = []string{<-cancelled, <-cancelled}
			}
		}))
		if !errors.Is(r.err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled though both tasks ended as the run cancelled", r.err)
		}
		slices.Sort(got)
		if !slices.Equal(got, []string{"c1", "c2"}) {
			t.Errorf("cancelled tasks = %q, want c1 and c2", got)
		}
		if len(r.ends) != 0 || len(reqs()) != 2 {
			t.Errorf("task ends %+v, model calls %d, want no end from the cancel and 2 calls", r.ends, len(reqs()))
		}
	}
}

func TestCancellingTheAwaitOutrunsAWakeAndReadyItems(t *testing.T) {
	for range 16 {
		client, reqs := serve(t, textReply(t, "never"))
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		release, returning := make(chan struct{}), make(chan struct{})
		wake := make(chan struct{}, 1)
		befores := 0
		in := hi(t)
		in.Wake = wake
		before := func(context.Context, int) ([]protocol.Item, error) {
			befores++
			return nil, nil
		}
		r := collect(t, handling(agent.Agent{Hooks: beforeModel(before), Client: client, Model: "agent", MaxCalls: 2}.Await(ctx, in,
			starting("child", func(context.Context) []protocol.Item {
				<-release
				close(returning)
				return []protocol.Item{user("result")}
			}),
		), func(e agent.Event) {
			if _, ok := e.(agent.Waiting); ok {
				close(release)
				<-returning
				wake <- struct{}{}
				cancel()
			}
		}))
		if !errors.Is(r.err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled though a wake and the task's items were ready", r.err)
		}
		if len(r.ends) != 0 || befores != 0 || len(reqs()) != 0 {
			t.Fatalf("task ends %d, hook calls %d, model calls %d, want none after the cancel", len(r.ends), befores, len(reqs()))
		}
	}
}

func TestWakeUpsCountTowardMaxCalls(t *testing.T) {
	client, reqs := serve(t,
		toolReply(t, call{"c1", "spawn", `{}`}),
		textReply(t, "Started."),
		textReply(t, "Still waiting."),
	)
	wake := make(chan struct{}, 1)
	in := hi(t)
	in.Wake = wake
	cancelled := make(chan string, 1)
	r := collect(t, handling(agent.Agent{
		Client: client, Model: "agent", MaxCalls: 3,
		Trusted: sources(spawn(gates("c1"), cancelled)),
	}.Run(t.Context(), in), func(e agent.Event) {
		if _, ok := e.(agent.Waiting); ok {
			wake <- struct{}{}
		}
	}))
	if !errors.Is(r.err, agent.ErrMaxCalls) {
		t.Fatalf("error = %v, want ErrMaxCalls", r.err)
	}
	if len(reqs()) != 3 || len(r.waits) != 1 {
		t.Errorf("model calls %d, waits %d, want 3 calls, the wake-up's counted, and one wait", len(reqs()), len(r.waits))
	}
	if len(cancelled) != 1 || len(r.ends) != 0 {
		t.Errorf("cancelled tasks %d, task ends %d, want the running task cancelled and no end from it", len(cancelled), len(r.ends))
	}
}

func TestStopReturnsTheEndedTasksItems(t *testing.T) {
	suspend := true
	cases := map[string]struct {
		second           string
		resume           bool
		pending, suspend int
	}{
		"asked":     {second: "fetch", pending: 1},
		"suspended": {second: "wait", suspend: 1},
		"resumed":   {second: "wait", resume: true, suspend: 1},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, toolReply(t, call{"c1", "spawn", `{}`}, call{"c2", c.second, `{}`}))
			release := gates("c1")
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 4, Trusted: sources(
				spawn(release, make(chan string, 1)),
				fetch(new([]string), tool.Facts{}),
				waiting(new([]string), &suspend),
			)}
			seq, calls := a.Run(t.Context(), hi(t)), 1
			if c.resume {
				in := unanswered(t, protocol.FunctionCall{CallID: "c1", Name: "spawn"}, protocol.FunctionCall{CallID: "c2", Name: c.second})
				seq, calls = a.Resume(t.Context(), in, approving(t, in.Session, "c1", "c2")), 0
			}
			r := answered(t, handling(seq, func(e agent.Event) {
				if _, ok := e.(agent.TurnEnd); ok {
					close(release["c1"])
				}
			}))
			if len(r.result.Pending) != c.pending || len(r.result.Suspended) != c.suspend {
				t.Fatalf("pending %+v, suspended %+v, want %d and %d", r.result.Pending, r.result.Suspended, c.pending, c.suspend)
			}
			if got := texts(r.result.Ended); !slices.Equal(got, []string{"result of c1"}) {
				t.Errorf("ended = %q, want the task's result, undelivered", got)
			}
			if got := kinds(r); !slices.Equal(got[len(got)-4:], []string{fmt.Sprintf("turn %d", calls), "end c1", "appended 1", "answer"}) {
				t.Errorf("events = %q, want the turn, the task's end, the stored end, and the answer's last", got)
			}
			if len(reqs()) != calls {
				t.Errorf("model calls = %d, want %d", len(reqs()), calls)
			}
		})
	}
}

func TestCancellingAStoppedAnswerCancelsItsTasks(t *testing.T) {
	client, _ := serve(t, toolReply(t, call{"c1", "spawn", `{}`}, call{"c2", "spawn", `{}`}, call{"c3", "fetch", `{}`}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	release, cancelled := gates("c1", "c2"), make(chan string, 2)
	r := collect(t, handling(agent.Agent{
		Client: client, Model: "agent", MaxCalls: 4,
		Trusted: sources(spawn(release, cancelled), fetch(new([]string), tool.Facts{})),
	}.Run(ctx, hi(t)), func(e agent.Event) {
		switch e.(type) {
		case agent.TurnEnd:
			close(release["c1"])
		case agent.TaskEnd:
			cancel()
		}
	}))
	if !errors.Is(r.err, context.Canceled) || len(r.ends) != 1 || r.ends[0].ID != "c1" || len(cancelled) != 1 {
		t.Errorf("error %v, task ends %+v, %d cancelled, want context.Canceled after c1's end alone, c2 cancelled", r.err, r.ends, len(cancelled))
	}
}

func TestATaskThatEndsWithNoItemsWakesNothing(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c1", "spawn", `{}`}), textReply(t, "Waiting."))
	release := make(chan struct{})
	r := answered(t, handling(agent.Agent{
		Client: client, Model: "agent", MaxCalls: 4,
		Trusted: sources(spawning(map[string]work{"c1": until(release)})),
	}.Run(t.Context(), hi(t)), func(e agent.Event) {
		if _, ok := e.(agent.Waiting); ok {
			close(release)
		}
	}))
	if got := r.result.Response.OutputText(); got != "Waiting." || len(reqs()) != 2 {
		t.Errorf("answer = %q after %d model calls, want Waiting. after 2: the task's end called no model", got, len(reqs()))
	}
	if !slices.Equal(r.waits, []int{1}) {
		t.Errorf("waits = %v, want one wait on one task", r.waits)
	}
	if len(r.ends) != 1 || r.ends[0].ID != "c1" || len(r.ends[0].Items) != 0 {
		t.Errorf("task ends = %+v, want c1's with no items", r.ends)
	}
}

func TestAwaitWaitsOnItsTasksBeforeTheFirstModelCall(t *testing.T) {
	client, reqs := serve(t, textReply(t, "Got it."))
	release := make(chan struct{})
	r := answered(t, handling(agent.Agent{Client: client, Model: "agent", MaxCalls: 1}.Await(t.Context(), hi(t),
		starting("child", until(release, user("result"))),
	), func(e agent.Event) {
		if _, ok := e.(agent.Waiting); ok {
			if len(reqs()) != 0 {
				t.Error("the model was called before the wait")
			}
			close(release)
		}
	}))
	want := []string{"start await", "waiting 1", "end child", "appended 2", "model 1", "appended 3", "turn 1", "answer"}
	if got := kinds(r); !slices.Equal(got, want) {
		t.Fatalf("events = %q, want %q", got, want)
	}
	if got := r.result.Response.OutputText(); got != "Got it." || len(reqs()) != 1 {
		t.Errorf("answer = %q after %d model calls, want Got it. after one", got, len(reqs()))
	}
	if got := texts(r.turns[0].Input); !slices.Equal(got, []string{"result"}) {
		t.Errorf("first turn's input = %q, want the task's result", got)
	}
}

func TestAwaitEndsWithoutAModelCallWhenItsTasksEndWithNoItems(t *testing.T) {
	release := make(chan struct{})
	close(release)
	cases := map[string]struct {
		start func(context.Context) error
		ends  int
	}{
		"a task with no items": {starting("child", until(release)), 1},
		"no task":              {func(context.Context) error { return nil }, 0},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "never"))
			r := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2}.Await(t.Context(), hi(t), c.start))
			if r.result.Response != nil || len(r.result.Ended) != 0 || len(reqs()) != 0 || len(r.ends) != c.ends {
				t.Errorf("result %+v after %d model calls and %d task ends, want an empty result, no call, and %d", r.result, len(reqs()), len(r.ends), c.ends)
			}
		})
	}
}

func TestAwaitTakesAWake(t *testing.T) {
	client, reqs := serve(t, textReply(t, "Woken."))
	release := make(chan struct{})
	wake := make(chan struct{}, 1)
	wake <- struct{}{}
	in := hi(t)
	in.Wake = wake
	r := answered(t, handling(agent.Agent{Client: client, Model: "agent", MaxCalls: 2}.Await(t.Context(), in,
		starting("child", until(release)),
	), func(e agent.Event) {
		if _, ok := e.(agent.TurnEnd); ok {
			close(release)
		}
	}))
	if got := r.result.Response.OutputText(); got != "Woken." || len(reqs()) != 1 {
		t.Errorf("answer = %q after %d model calls, want the wake to call the model once", got, len(reqs()))
	}
}

func TestAwaitEndsWithAnErrorBeforeItWaits(t *testing.T) {
	failed := errors.New("no tasks")
	cases := map[string]struct {
		in     agent.Answer
		source error
		start  error
		want   error
		starts int
		began  []string
	}{
		"start fails":          {in: hi(t), start: failed, want: failed, starts: 1, began: []string{"start await", "answer failed"}},
		"an unanswered call":   {in: unanswered(t, protocol.FunctionCall{CallID: "x", Name: "spawn"}), want: agent.ErrPending},
		"an unreadable source": {in: hi(t), source: failed, want: failed, began: []string{"start await", "answer failed"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "never"))
			starts, cancelled := 0, false
			r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: []tool.Source{
				source(func(context.Context) ([]tool.Tool, error) { return nil, c.source }),
			}}.Await(t.Context(), c.in, func(ctx context.Context) error {
				starts++
				if err := task.Start(ctx, "child", func(ctx context.Context) []protocol.Item {
					<-ctx.Done()
					cancelled = true
					return []protocol.Item{user("too late")}
				}); err != nil {
					return err
				}
				return c.start
			}))
			if !errors.Is(r.err, c.want) || !slices.Equal(kinds(r), c.began) || len(r.events) != len(c.began) || len(reqs()) != 0 {
				t.Errorf("error %v, events %q, %d model calls, want %v after %q alone", r.err, kinds(r), len(reqs()), c.want, c.began)
			}
			if starts != c.starts || cancelled != (c.starts > 0) {
				t.Errorf("start ran %d times, its task cancelled %v, want %d and its task cancelled", starts, cancelled, c.starts)
			}
		})
	}
}

func TestAwaitRequiresStart(t *testing.T) {
	client, _ := serve(t, textReply(t, "never"))
	defer func() {
		if got, want := recover(), "agent: Agent.Await requires start"; got != want {
			t.Errorf("panic = %v, want %q", got, want)
		}
	}()
	agent.Agent{Client: client, Model: "agent", MaxCalls: 1}.Await(t.Context(), hi(t), nil)
}

func TestATasksEndIsYieldedWhileTheAnswerIsBlocked(t *testing.T) {
	t.Run("in a model call", func(t *testing.T) {
		gate := new(aitest.Gate)
		held := textReply(t, "Started.")
		held.Hold, held.HoldAfter = gate, 1
		client, _ := serve(t, toolReply(t, call{"c1", "spawn", `{}`}), held, textReply(t, "Done."))
		release := gates("c1")
		parked := -1
		r := answered(t, handling(agent.Agent{
			Client: client, Model: "agent", MaxCalls: 4,
			Trusted: sources(spawn(release, make(chan string, 1))),
		}.Run(t.Context(), hi(t)), func(e agent.Event) {
			switch e := e.(type) {
			case agent.ModelEvent:
				if _, ok := e.Event.(protocol.ResponseCreated); ok && e.Call == 2 {
					gate.Await(t, 1)
					close(release["c1"])
				}
			case agent.TaskEnd:
				parked = gate.Parked()
				gate.Release(1)
			}
		}))
		want := []string{"start run", "appended 1", "model 1", "appended 2", "call c1", "appended 1", "result c1", "turn 1",
			"model 2", "end c1", "model 2", "appended 2", "turn 2", "appended 1", "model 3", "appended 3", "turn 3", "answer"}
		if got := kinds(r); parked != 1 || !slices.Equal(got, want) {
			t.Errorf("model calls held at the task's end = %d, events %q, want 1 and %q", parked, got, want)
		}
	})
	t.Run("in a tool", func(t *testing.T) {
		client, _ := serve(t, toolReply(t, call{"c1", "spawn", `{}`}, call{"c2", "block", `{}`}), textReply(t, "Done."))
		release, ended := gates("c1"), make(chan struct{})
		block := tool.Tool{Name: "block", Facts: tool.Facts{ReadOnly: true}, Run: func(context.Context, tool.Call) (tool.Result, error) {
			close(release["c1"])
			<-ended
			return tool.Text("unblocked"), nil
		}}
		r := answered(t, handling(agent.Agent{
			Client: client, Model: "agent", MaxCalls: 4,
			Trusted: sources(spawn(release, make(chan string, 1)), block),
		}.Run(t.Context(), hi(t)), func(e agent.Event) {
			if _, ok := e.(agent.TaskEnd); ok {
				close(ended)
			}
		}))
		want := []string{"start run", "appended 1", "model 1", "appended 3", "call c1", "appended 1", "result c1", "call c2", "appended 1", "end c1", "appended 1", "result c2", "turn 1",
			"appended 1", "model 2", "appended 3", "turn 2", "answer"}
		if got := kinds(r); !slices.Equal(got, want) {
			t.Errorf("events = %q, want %q", got, want)
		}
	})
}

func TestATasksEndPrecedesWhatFollowsIt(t *testing.T) {
	cases := map[string]struct {
		items []protocol.Item
		want  []string
	}{
		"its items' model call": {
			[]protocol.Item{user("result")},
			[]string{"start await", "waiting 2", "end quiet", "end child", "appended 2", "model 1", "appended 3", "turn 1", "answer"},
		},
		"the answer's end": {nil, []string{"start await", "waiting 2", "end quiet", "end child", "answer"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			url, _ := endpoint(t, textReply(t, "Done."))
			for range 16 {
				synctest.Test(t, func(t *testing.T) {
					quiet, child := make(chan struct{}), make(chan struct{})
					r := answered(t, handling(agent.Agent{Client: dial(t, url, nil), Model: "agent", MaxCalls: 1}.Await(t.Context(), hi(t),
						func(ctx context.Context) error {
							return errors.Join(
								task.Start(ctx, "quiet", until(quiet)),
								task.Start(ctx, "child", until(child, c.items...)),
							)
						},
					), func(e agent.Event) {
						switch e := e.(type) {
						case agent.Waiting:
							close(quiet)
						case agent.TaskEnd:
							if e.ID == "quiet" {
								close(child)
								synctest.Wait()
							}
						}
					}))
					if got := kinds(r); !slices.Equal(got, c.want) {
						t.Errorf("events = %q, want %q", got, c.want)
					}
				})
			}
		})
	}
}

func TestEveryTasksEndPrecedesTheWaitAndTheAnswersEnd(t *testing.T) {
	const hosts, answers, tasks = 64, 64, 4
	client, _ := serve(t, textReply(t, "never"))
	var running sync.WaitGroup
	all := inMemory(t)
	for range hosts {
		in := agent.Answer{Session: create(t, all, user("hi"))}
		running.Go(func() {
			for range answers {
				ends := 0
				for e, err := range (agent.Agent{Client: client, Model: "agent", MaxCalls: 1}).Await(t.Context(), in, func(ctx context.Context) error {
					for range tasks {
						if err := task.Start(ctx, "child", func(context.Context) []protocol.Item { return nil }); err != nil {
							return err
						}
					}
					return nil
				}) {
					if err != nil {
						t.Error(err)
					}
					switch e := e.(type) {
					case agent.Waiting:
						if ends < tasks-e.Running {
							t.Errorf("%d ends precede a wait on %d of %d tasks", ends, e.Running, tasks)
						}
					case agent.TaskEnd:
						ends++
					case agent.AnswerEnd:
						if ends != tasks {
							t.Errorf("%d ends precede the answer's end, want %d", ends, tasks)
						}
					}
				}
			}
		})
	}
	running.Wait()
}

func TestEveryTasksEndPrecedesTheTurnHoldingItsItems(t *testing.T) {
	const turns, each = 5, 4
	var replies []aitest.Reply
	works := map[string]work{}
	for turn := range turns {
		var calls []call
		for i := range each {
			id := fmt.Sprintf("c%d-%d", turn, i)
			calls = append(calls, call{id, "spawn", `{}`})
			works[id] = func(context.Context) []protocol.Item { return []protocol.Item{user(id)} }
		}
		replies = append(replies, toolReply(t, calls...))
	}
	client, _ := serve(t, append(replies, textReply(t, "Done."))...)
	r := answered(t, agent.Agent{
		Client: client, Model: "agent", MaxCalls: turns + 1 + turns*each,
		Trusted: sources(spawning(works)),
	}.Run(t.Context(), hi(t)))
	ended, delivered := []string{}, []string{}
	for _, e := range r.events {
		switch e := e.(type) {
		case agent.TaskEnd:
			ended = append(ended, texts(e.Items)...)
		case agent.TurnEnd:
			delivered = append(delivered, texts(e.Turn.Input)...)
			if len(ended) < len(delivered) || !slices.Equal(ended[:len(delivered)], delivered) {
				t.Fatalf("ends yielded by turn %d = %q, want those of the items delivered, %q", e.Turn.Call, ended, delivered)
			}
		}
	}
	if len(delivered) != turns*each || len(ended) != turns*each {
		t.Errorf("%d items delivered and %d ends, want %d each", len(delivered), len(ended), turns*each)
	}
}

func TestNoAnswerOutlivesItsTasksOrYieldsTheirShutdown(t *testing.T) {
	boom := errors.New("queue unavailable")
	atCallTwo := func(f func() error) func(context.Context, int) ([]protocol.Item, error) {
		return func(_ context.Context, call int) ([]protocol.Item, error) {
			if call == 2 {
				return nil, f()
			}
			return nil, nil
		}
	}
	cases := map[string]struct {
		maxCalls int
		before   func(context.Context, int) ([]protocol.Item, error)
		cancel   bool
		leave    bool
		want     error
		raised   any
		fails    bool
	}{
		"cancel":       {maxCalls: 3, cancel: true, want: context.Canceled, fails: true},
		"break":        {maxCalls: 3, leave: true},
		"max calls":    {maxCalls: 2, want: agent.ErrMaxCalls, fails: true},
		"a hook fails": {maxCalls: 3, before: atCallTwo(func() error { return boom }), want: boom, fails: true},
		"panic":        {maxCalls: 3, before: atCallTwo(func() error { panic(boom) }), raised: boom},
		"goexit": {maxCalls: 3, fails: true, before: atCallTwo(func() error {
			runtime.Goexit()
			return nil
		})},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			url, _ := endpoint(t, toolReply(t, call{"c1", "spawn", `{}`}), textReply(t, "Started."))
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				ended := false
				in := hi(t)
				before := c.before
				var r record
				raised := func() (raised any) {
					defer func() { raised = recover() }()
					for e, err := range (agent.Agent{
						Hooks:  beforeModel(before),
						Client: dial(t, url, nil), Model: "agent", MaxCalls: c.maxCalls,
						Trusted: sources(spawning(map[string]work{"c1": lingering(&ended)})),
					}).Run(ctx, in) {
						r.add(t, e, err)
						if _, ok := e.(agent.Waiting); !ok {
							continue
						}
						if c.leave {
							break
						}
						if c.cancel {
							cancel()
						}
					}
					return nil
				}()
				if !ended {
					t.Error("control left the loop before the task had ended")
				}
				if raised != c.raised || (r.err != nil) != c.fails || (c.want != nil && !errors.Is(r.err, c.want)) {
					t.Errorf("error %v, panic %v, want %v and %v", r.err, raised, c.want, c.raised)
				}
				if len(r.ends) != 0 {
					t.Errorf("task ends = %+v, want none from the shutdown", r.ends)
				}
			})
		})
	}
}

func TestLeavingInATaskEndsBodyWaitsForTheOtherTasks(t *testing.T) {
	const raised = "the body's"
	ways := map[string]func(cancel func()) (leave bool){
		"break": func(func()) bool { return true },
		"panic": func(func()) bool { panic(raised) },
		"goexit": func(func()) bool {
			runtime.Goexit()
			return true
		},
		"cancel": func(cancel func()) bool {
			cancel()
			return false
		},
	}
	for name, way := range ways {
		for at, items := range map[string][]protocol.Item{"waiting": nil, "at the next model call": {user("result")}} {
			t.Run(name+" "+at, func(t *testing.T) {
				url, _ := endpoint(t, textReply(t, "never"))
				synctest.Test(t, func(t *testing.T) {
					ctx, cancel := context.WithCancel(t.Context())
					defer cancel()
					release, ended := make(chan struct{}), false
					var r record
					seq := agent.Agent{Client: dial(t, url, nil), Model: "agent", MaxCalls: 2}.Await(ctx, hi(t),
						func(ctx context.Context) error {
							return errors.Join(
								task.Start(ctx, "first", until(release, items...)),
								task.Start(ctx, "second", lingering(&ended)),
							)
						})
					left := make(chan struct{})
					go func() {
						defer close(left)
						defer func() {
							if got := recover(); got != nil && got != raised {
								t.Errorf("panic = %v, want %v", got, raised)
							}
							if !ended {
								t.Error("control left the loop before the second task had ended")
							}
						}()
						for e, err := range seq {
							r.add(t, e, err)
							switch e.(type) {
							case agent.Waiting:
								close(release)
							case agent.TaskEnd:
								synctest.Wait()
								if way(cancel) {
									return
								}
							}
						}
					}()
					<-left
					want := []string{"start await", "waiting 2", "end first"}
					if name == "cancel" {
						want = append(want, "answer cancelled")
					}
					if got := kinds(r); !slices.Equal(got, want) {
						t.Errorf("events = %q, want %q", got, want)
					}
					if cancelled := errors.Is(r.err, context.Canceled); cancelled != (name == "cancel") {
						t.Errorf("error = %v, want context.Canceled only after a cancel", r.err)
					}
				})
			})
		}
	}
}

func TestATasksItemsAreNotSharedWithTheHost(t *testing.T) {
	client, reqs := serve(t,
		toolReply(t, call{"c1", "spawn", `{}`}),
		textReply(t, "Started."),
		toolReply(t, call{"c2", "spawn", `{}`}, call{"c3", "lookup", `{}`}),
	)
	release := gates("c1", "c2")
	r := answered(t, handling(agent.Agent{
		Client: client, Model: "agent", MaxCalls: 4,
		Trusted: sources(spawn(release, make(chan string, 2)), lookup(new([]string))),
		Policy: policy.Func(func(_ context.Context, c policy.Call) (policy.Effect, error) {
			if c.Tool == "lookup" {
				return policy.Ask, nil
			}
			return policy.Allow, nil
		}),
	}.Run(t.Context(), hi(t)), func(e agent.Event) {
		switch e := e.(type) {
		case agent.Waiting:
			close(release["c1"])
		case agent.TurnEnd:
			if e.Turn.Call == 3 {
				close(release["c2"])
			}
		case agent.TaskEnd:
			scribble(e)
		}
	}))
	if len(reqs()) != 3 || lastText(reqs()[2]) != "result of c1" {
		t.Errorf("third of %d requests doesn't end with the first task's result as the task returned it", len(reqs()))
	}
	if got := texts(r.result.Ended); !slices.Equal(got, []string{"result of c2"}) {
		t.Errorf("ended = %q, want the second task's result as the task returned it", got)
	}
}
