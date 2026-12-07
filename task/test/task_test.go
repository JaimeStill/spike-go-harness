package task_test

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/task"
)

func item(id string) protocol.Item {
	return protocol.FunctionCallOutput{CallID: id}
}

func ids(items []protocol.Item) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.(protocol.FunctionCallOutput).CallID)
	}
	return out
}

func start(t *testing.T, ctx context.Context, id string, work func(context.Context) []protocol.Item) {
	t.Helper()
	if err := task.Start(ctx, id, work); err != nil {
		t.Fatalf("Start(%s): %v", id, err)
	}
}

func held(release <-chan struct{}, items ...protocol.Item) func(context.Context) []protocol.Item {
	return func(ctx context.Context) []protocol.Item {
		select {
		case <-release:
			return items
		case <-ctx.Done():
			return nil
		}
	}
}

type waited struct {
	woke bool
	err  error
}

func wait(ctx context.Context, g *task.Group, wake <-chan struct{}) <-chan waited {
	done := make(chan waited, 1)
	go func() {
		woke, err := g.Wait(ctx, wake)
		done <- waited{woke, err}
	}()
	return done
}

func stillWaiting(t *testing.T, done <-chan waited) {
	t.Helper()
	synctest.Wait()
	select {
	case got := <-done:
		t.Fatalf("Wait returned %+v, want it still waiting", got)
	default:
	}
}

type interrupted struct {
	context.Context
	interrupt func()
}

func interruptedBy(ctx context.Context, f func()) context.Context {
	return interrupted{ctx, sync.OnceFunc(f)}
}

func (c interrupted) Err() error {
	err := c.Context.Err()
	c.interrupt()
	return err
}

func (c interrupted) Done() <-chan struct{} {
	c.interrupt()
	return c.Context.Done()
}

func TestStartOutsideAnAnswerErrs(t *testing.T) {
	err := task.Start(t.Context(), "a", func(context.Context) []protocol.Item {
		t.Error("the refused work ran")
		return nil
	})
	if err == nil {
		t.Fatal("Start outside an answer returned no error")
	}
	if errors.Is(err, task.ErrLimit) {
		t.Errorf("error = %v, want one that isn't ErrLimit", err)
	}
}

func TestStartAfterStopErrs(t *testing.T) {
	ctx, g := task.NewGroup(t.Context(), task.Options{})
	g.Stop()
	err := task.Start(ctx, "a", func(context.Context) []protocol.Item {
		t.Error("the refused work ran")
		return nil
	})
	g.Stop()
	if err == nil {
		t.Fatal("Start after Stop returned no error")
	}
}

func TestStartRequiresWork(t *testing.T) {
	defer func() {
		if got := recover(); got != "task: Start requires work" {
			t.Errorf("panic = %v, want it to name the missing work", got)
		}
	}()
	_ = task.Start(t.Context(), "a", nil)
}

func TestStartReturnsWhileItsTaskRuns(t *testing.T) {
	ctx, g := task.NewGroup(t.Context(), task.Options{})
	defer g.Stop()
	release := make(chan struct{})
	start(t, ctx, "a", held(release, item("a")))
	if running, ready := g.State(); running != 1 || ready {
		t.Errorf("State = %d, %t, want one running task and nothing ready", running, ready)
	}
	close(release)
	if woke, err := g.Wait(t.Context(), nil); !woke || err != nil {
		t.Fatalf("Wait = %t, %v, want true once the task ends with items", woke, err)
	}
	if running, ready := g.State(); running != 0 || !ready {
		t.Errorf("State = %d, %t, want no running task and its items ready", running, ready)
	}
}

func TestTasksEndedTogetherAreTakenTogether(t *testing.T) {
	ended := make(chan string, 2)
	ctx, g := task.NewGroup(t.Context(), task.Options{OnEnd: func(id string, _ []protocol.Item) { ended <- id }})
	defer g.Stop()
	first, second := make(chan struct{}), make(chan struct{})
	start(t, ctx, "a", held(second, item("a1"), item("a2")))
	start(t, ctx, "b", held(first, item("b")))
	close(first)
	<-ended
	close(second)
	<-ended
	if got := ids(g.Take()); !slices.Equal(got, []string{"b", "a1", "a2"}) {
		t.Errorf("Take = %q, want both tasks' items in the order the tasks ended", got)
	}
	if got := g.Take(); len(got) != 0 {
		t.Errorf("second Take = %q, want nothing", ids(got))
	}
}

func TestStartOverTheLimitIsRefusedUntilATaskEnds(t *testing.T) {
	ended := make(chan string, 2)
	ctx, g := task.NewGroup(t.Context(), task.Options{
		Limit: 2,
		OnEnd: func(id string, _ []protocol.Item) { ended <- id },
	})
	defer g.Stop()
	release, never := make(chan struct{}), make(chan struct{})
	start(t, ctx, "a", held(release))
	start(t, ctx, "b", held(never))
	err := task.Start(ctx, "c", func(context.Context) []protocol.Item {
		t.Error("the refused work ran")
		return nil
	})
	if !errors.Is(err, task.ErrLimit) {
		t.Fatalf("error = %v, want ErrLimit", err)
	}
	if running, _ := g.State(); running != 2 {
		t.Errorf("running = %d, want the refused start uncounted", running)
	}
	close(release)
	if id := <-ended; id != "a" {
		t.Fatalf("ended = %q, want a", id)
	}
	start(t, ctx, "d", held(never))
	if err := task.Start(ctx, "e", held(never)); !errors.Is(err, task.ErrLimit) {
		t.Errorf("error = %v, want ErrLimit again once the freed place is taken", err)
	}
}

func TestWaitWithNothingRunningOrReadyReturnsFalse(t *testing.T) {
	_, g := task.NewGroup(t.Context(), task.Options{})
	defer g.Stop()
	if woke, err := g.Wait(t.Context(), nil); woke || err != nil {
		t.Errorf("Wait = %t, %v, want false", woke, err)
	}
}

func TestWaitReturnsOnceATaskEndsWithItemsWhileOthersRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, g := task.NewGroup(t.Context(), task.Options{})
		defer g.Stop()
		release := make(chan struct{})
		start(t, ctx, "a", held(release, item("a")))
		start(t, ctx, "b", held(nil))
		done := wait(ctx, g, nil)
		stillWaiting(t, done)
		close(release)
		if got := <-done; !got.woke || got.err != nil {
			t.Fatalf("Wait = %+v, want true", got)
		}
		if got := ids(g.Take()); !slices.Equal(got, []string{"a"}) {
			t.Errorf("Take = %q, want a's item", got)
		}
		stillWaiting(t, wait(ctx, g, nil))
	})
}

func TestATaskThatEndsWithNoItemsWakesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, g := task.NewGroup(t.Context(), task.Options{})
		defer g.Stop()
		first, second := make(chan struct{}), make(chan struct{})
		start(t, ctx, "a", held(first))
		start(t, ctx, "b", held(second))
		done := wait(ctx, g, nil)
		stillWaiting(t, done)
		close(first)
		stillWaiting(t, done)
		if running, ready := g.State(); running != 1 || ready {
			t.Errorf("State = %d, %t, want one running task and nothing ready", running, ready)
		}
		close(second)
		if got := <-done; got.woke || got.err != nil {
			t.Errorf("Wait = %+v, want false once every task ended with no items", got)
		}
	})
}

func TestATaskThatExitsItsGoroutineEndsWithNoItems(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var ended []string
		ctx, g := task.NewGroup(t.Context(), task.Options{Limit: 1, OnEnd: func(id string, items []protocol.Item) {
			ended = append(ended, fmt.Sprintf("%s %d", id, len(items)))
		}})
		defer g.Stop()
		release := make(chan struct{})
		start(t, ctx, "a", func(context.Context) []protocol.Item {
			<-release
			runtime.Goexit()
			return []protocol.Item{item("a")}
		})
		done := wait(ctx, g, nil)
		stillWaiting(t, done)
		close(release)
		synctest.Wait()
		select {
		case got := <-done:
			if got.woke || got.err != nil {
				t.Errorf("Wait = %+v, want false once the task exited", got)
			}
		default:
			t.Error("Wait still waits on a task that exited")
		}
		if !slices.Equal(ended, []string{"a 0"}) {
			t.Errorf("ends = %q, want the exited task's, with no items", ended)
		}
		start(t, ctx, "b", func(context.Context) []protocol.Item { return nil })
	})
}

func TestAWakeEndsTheWaitWhileTasksRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, g := task.NewGroup(t.Context(), task.Options{})
		defer g.Stop()
		wake := make(chan struct{})
		start(t, ctx, "a", held(nil))
		done := wait(ctx, g, wake)
		stillWaiting(t, done)
		wake <- struct{}{}
		if got := <-done; !got.woke || got.err != nil {
			t.Errorf("Wait = %+v, want true", got)
		}
		if running, ready := g.State(); running != 1 || ready {
			t.Errorf("State = %d, %t, want the task still running and nothing ready", running, ready)
		}
	})
}

func TestCancellingTheAnswerCancelsEveryTaskThatEndsAsItCancels(t *testing.T) {
	for range 64 {
		answer, cancel := context.WithCancel(t.Context())
		ended := make(chan string, 2)
		ctx, g := task.NewGroup(answer, task.Options{OnEnd: func(id string, _ []protocol.Item) { ended <- id }})
		start(t, ctx, "a", held(nil))
		start(t, ctx, "b", held(nil))
		var got []string
		woke, err := g.Wait(interruptedBy(ctx, func() {
			cancel()
			got = append(got, <-ended, <-ended)
		}), nil)
		g.Stop()
		if woke || !errors.Is(err, context.Canceled) {
			t.Fatalf("Wait = %t, %v, want context.Canceled though both tasks ended as the answer cancelled", woke, err)
		}
		slices.Sort(got)
		if !slices.Equal(got, []string{"a", "b"}) {
			t.Fatalf("OnEnd was called for %q, want a and b", got)
		}
	}
}

func TestCancellingTheWaitOutrunsAWakeAndReadyItems(t *testing.T) {
	for range 64 {
		answer, cancel := context.WithCancel(t.Context())
		release := make(chan struct{})
		ended := make(chan struct{}, 1)
		wake := make(chan struct{}, 1)
		ctx, g := task.NewGroup(answer, task.Options{OnEnd: func(string, []protocol.Item) { ended <- struct{}{} }})
		start(t, ctx, "a", func(context.Context) []protocol.Item {
			<-release
			return []protocol.Item{item("a")}
		})
		woke, err := g.Wait(interruptedBy(ctx, func() {
			close(release)
			<-ended
			wake <- struct{}{}
			cancel()
		}), wake)
		if woke || !errors.Is(err, context.Canceled) {
			t.Fatalf("Wait = %t, %v, want context.Canceled though a wake and the task's items were ready", woke, err)
		}
		if woke, err := g.Wait(ctx, wake); woke || !errors.Is(err, context.Canceled) {
			t.Fatalf("Wait on a done ctx = %t, %v, want context.Canceled though the task's items were ready", woke, err)
		}
		g.Stop()
	}
}

func TestSettleWaitsAndReturnsTheUndeliveredItems(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ended := make(chan string, 2)
		ctx, g := task.NewGroup(t.Context(), task.Options{OnEnd: func(id string, _ []protocol.Item) { ended <- id }})
		defer g.Stop()
		release := make(chan struct{})
		start(t, ctx, "a", func(context.Context) []protocol.Item { return []protocol.Item{item("a")} })
		<-ended
		start(t, ctx, "b", held(release, item("b")))
		var items []protocol.Item
		var err error
		settled := make(chan struct{})
		go func() {
			items, err = g.Settle(ctx)
			close(settled)
		}()
		synctest.Wait()
		select {
		case <-settled:
			t.Fatal("Settle returned while a task ran")
		default:
		}
		close(release)
		<-settled
		if err != nil {
			t.Fatal(err)
		}
		if got := ids(items); !slices.Equal(got, []string{"a", "b"}) {
			t.Errorf("Settle = %q, want both tasks' items, undelivered", got)
		}
		if got := g.Take(); len(got) != 0 {
			t.Errorf("Take after Settle = %q, want nothing", ids(got))
		}
	})
}

func TestSettleReturnsEveryItemOfTasksStartedWhileItWaits(t *testing.T) {
	const tasks = 5000
	ctx, g := task.NewGroup(t.Context(), task.Options{})
	defer g.Stop()
	started := make(chan struct{})
	go func() {
		defer close(started)
		for i := range tasks {
			id := fmt.Sprint(i)
			if err := task.Start(ctx, id, func(context.Context) []protocol.Item { return []protocol.Item{item(id)} }); err != nil {
				t.Errorf("Start(%s): %v", id, err)
			}
		}
	}()
	taken := map[string]int{}
	settle := func() {
		items, err := g.Settle(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range ids(items) {
			taken[id]++
		}
	}
	for starting := true; starting; {
		select {
		case <-started:
			starting = false
		default:
		}
		settle()
	}
	for i := range tasks {
		if n := taken[fmt.Sprint(i)]; n != 1 {
			t.Fatalf("Settle returned task %d's item %d times, want once", i, n)
		}
	}
}

func TestSettleOnACancelledAnswerReturnsItsError(t *testing.T) {
	answer, cancel := context.WithCancel(t.Context())
	ctx, g := task.NewGroup(answer, task.Options{})
	defer g.Stop()
	start(t, ctx, "a", func(ctx context.Context) []protocol.Item {
		<-ctx.Done()
		return []protocol.Item{item("a")}
	})
	cancel()
	items, err := g.Settle(ctx)
	if !errors.Is(err, context.Canceled) || len(items) != 0 {
		t.Errorf("Settle = %q, %v, want context.Canceled and no items", ids(items), err)
	}
}

func TestStopCancelsEveryTaskAndReturnsOnceAllEnded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ended := make(chan string, 2)
		ctx, g := task.NewGroup(t.Context(), task.Options{OnEnd: func(id string, _ []protocol.Item) { ended <- id }})
		release := make(chan struct{})
		cancelled := make(chan struct{}, 1)
		start(t, ctx, "quick", held(nil))
		start(t, ctx, "slow", func(ctx context.Context) []protocol.Item {
			<-ctx.Done()
			cancelled <- struct{}{}
			<-release
			return nil
		})
		stopped := make(chan struct{})
		go func() {
			g.Stop()
			close(stopped)
		}()
		<-cancelled
		synctest.Wait()
		select {
		case <-stopped:
			t.Fatal("Stop returned while a task ran")
		default:
		}
		close(release)
		<-stopped
		if len(ended) != 2 {
			t.Fatalf("OnEnd calls = %d, want both tasks', before Stop returns", len(ended))
		}
		if got := []string{<-ended, <-ended}; !slices.Equal(got, []string{"quick", "slow"}) {
			t.Errorf("ended = %q, want quick, then slow", got)
		}
		if ctx.Err() == nil {
			t.Error("the group's context is live after Stop, want it cancelled")
		}
	})
}

func TestTheTakeAfterATasksEndHoldsItsItems(t *testing.T) {
	for range 256 {
		ended := make(chan []protocol.Item)
		ctx, g := task.NewGroup(t.Context(), task.Options{OnEnd: func(_ string, items []protocol.Item) { ended <- items }})
		start(t, ctx, "a", func(context.Context) []protocol.Item { return []protocol.Item{item("a")} })
		reported := ids(<-ended)
		taken := ids(g.Take())
		g.Stop()
		if !slices.Equal(reported, []string{"a"}) || !slices.Equal(taken, reported) {
			t.Fatalf("OnEnd got %q and the next Take %q, want a's item from both", reported, taken)
		}
	}
}

func TestNoTakeHoldsATasksItemsBeforeItsEnd(t *testing.T) {
	const tasks = 64
	for range 32 {
		var seen sync.Map
		ctx, g := task.NewGroup(t.Context(), task.Options{OnEnd: func(id string, _ []protocol.Item) { seen.Store(id, true) }})
		release := make(chan struct{})
		for i := range tasks {
			id := fmt.Sprint(i)
			start(t, ctx, id, held(release, item(id)))
		}
		close(release)
		for taken := 0; taken < tasks; {
			for _, id := range ids(g.Take()) {
				if _, ok := seen.Load(id); !ok {
					t.Fatalf("Take returned task %s's item before OnEnd was called for it", id)
				}
				taken++
			}
			runtime.Gosched()
		}
		g.Stop()
	}
}

func TestATaskCannotStartAnother(t *testing.T) {
	outer, parent := task.NewGroup(t.Context(), task.Options{})
	defer parent.Stop()
	cases := map[string]context.Context{
		"in an answer":       t.Context(),
		"in a nested answer": outer,
	}
	for name, from := range cases {
		t.Run(name, func(t *testing.T) {
			ctx, g := task.NewGroup(from, task.Options{})
			defer g.Stop()
			var ran atomic.Bool
			errs := make(chan error, 1)
			start(t, ctx, "a", func(ctx context.Context) []protocol.Item {
				errs <- task.Start(ctx, "b", func(context.Context) []protocol.Item {
					ran.Store(true)
					return nil
				})
				return nil
			})
			if err := <-errs; err == nil {
				t.Error("Start from a task's context returned no error")
			}
			g.Stop()
			if _, err := parent.Settle(t.Context()); err != nil {
				t.Fatal(err)
			}
			if ran.Load() {
				t.Error("the work started from a task's context ran")
			}
		})
	}
}

func TestAnAnswerInsideATaskRunsItsOwnTasks(t *testing.T) {
	ctx, g := task.NewGroup(t.Context(), task.Options{Limit: 1})
	defer g.Stop()
	start(t, ctx, "child", func(ctx context.Context) []protocol.Item {
		ctx, nested := task.NewGroup(ctx, task.Options{Limit: 1})
		defer nested.Stop()
		if err := task.Start(ctx, "a", held(nil)); err != nil {
			t.Errorf("Start in the nested answer: %v", err)
		}
		nestedRunning, _ := nested.State()
		running, _ := g.State()
		if nestedRunning != 1 || running != 1 {
			t.Errorf("running = %d nested, %d outer, want one each", nestedRunning, running)
		}
		return []protocol.Item{item("child")}
	})
	items, err := g.Settle(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(items); !slices.Equal(got, []string{"child"}) {
		t.Errorf("Settle = %q, want the outer task's item", got)
	}
}
