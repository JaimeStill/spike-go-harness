package task_test

import (
	"context"
	"runtime"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/task"
)

func register(t *testing.T, ctx context.Context, f func()) {
	t.Helper()
	if err := task.Cleanup(ctx, f); err != nil {
		t.Fatal(err)
	}
}

func TestStopRunsTheCleanupsAfterTheTasksAndWaitsForThem(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, g := task.NewGroup(t.Context(), task.Options{})
		taskEnded, cleaned := false, 0
		start(t, ctx, "a", func(ctx context.Context) []protocol.Item {
			<-ctx.Done()
			taskEnded = true
			return nil
		})
		both := make(chan struct{})
		register(t, ctx, func() {
			if !taskEnded || ctx.Err() == nil {
				t.Error("a cleanup ran before the tasks had ended")
			}
			both <- struct{}{}
			cleaned++
		})
		register(t, ctx, func() { <-both })
		if running, ready := g.State(); running != 1 || ready {
			t.Errorf("State = %d, %t, want the cleanups uncounted", running, ready)
		}
		g.Stop()
		if cleaned != 1 {
			t.Errorf("the cleanup had returned %d times as Stop did, want once", cleaned)
		}
		g.Stop()
		if cleaned != 1 {
			t.Errorf("a second Stop ran the cleanup again")
		}
	})
}

func TestACleanupDoesNotKeepTheAnswerWaiting(t *testing.T) {
	ctx, g := task.NewGroup(t.Context(), task.Options{Limit: 1})
	defer g.Stop()
	register(t, ctx, func() {})
	register(t, ctx, func() {})
	if woke, err := g.Wait(t.Context(), nil); woke || err != nil {
		t.Errorf("Wait = %t, %v, want false at once", woke, err)
	}
	if items, err := g.Settle(t.Context()); len(items) != 0 || err != nil {
		t.Errorf("Settle = %v, %v, want nothing at once", items, err)
	}
	start(t, ctx, "a", func(context.Context) []protocol.Item { return nil })
}

func TestCleanRunsWhatIsRegisteredByThenAndCancelsNothing(t *testing.T) {
	ctx, g := task.NewGroup(t.Context(), task.Options{})
	var first, nested, later atomic.Int32
	register(t, ctx, func() {
		first.Add(1)
		register(t, ctx, func() { nested.Add(1) })
	})
	g.Clean()
	if first.Load() != 1 || nested.Load() != 1 || ctx.Err() != nil {
		t.Errorf("after Clean the cleanups ran %d and %d times, and ctx has %v, want once each and no error", first.Load(), nested.Load(), ctx.Err())
	}
	register(t, ctx, func() { later.Add(1) })
	g.Stop()
	if first.Load() != 1 || nested.Load() != 1 || later.Load() != 1 {
		t.Errorf("the cleanups ran %d, %d, and %d times, want once each", first.Load(), nested.Load(), later.Load())
	}
}

func TestAPanicInACleanupSkipsNoOther(t *testing.T) {
	ctx, g := task.NewGroup(t.Context(), task.Options{})
	var ran atomic.Int32
	count := func() { ran.Add(1) }
	register(t, ctx, count)
	register(t, ctx, func() { panic("boom") })
	register(t, ctx, func() { runtime.Goexit() })
	register(t, ctx, count)
	raised := func() (raised any) {
		defer func() { raised = recover() }()
		g.Stop()
		return nil
	}()
	if raised != "boom" || ran.Load() != 2 {
		t.Errorf("Stop raised %v and ran %d of the others, want boom and both", raised, ran.Load())
	}
}

func TestCleanupIsRefusedOutsideAnAnswer(t *testing.T) {
	refused := func(where string, ctx context.Context) {
		t.Helper()
		if err := task.Cleanup(ctx, func() { t.Errorf("the cleanup refused %s ran", where) }); err == nil {
			t.Errorf("Cleanup %s returned no error", where)
		}
	}
	refused("outside an answer", t.Context())
	ctx, g := task.NewGroup(t.Context(), task.Options{})
	start(t, ctx, "a", func(ctx context.Context) []protocol.Item {
		refused("in a task", ctx)
		return nil
	})
	g.Stop()
	refused("after the answer", ctx)
	g.Stop()
}

func TestCleanupRequiresAFunction(t *testing.T) {
	defer func() {
		if got := recover(); got != "task: Cleanup requires a function" {
			t.Errorf("panic = %v, want it to name the missing function", got)
		}
	}()
	_ = task.Cleanup(t.Context(), nil)
}
