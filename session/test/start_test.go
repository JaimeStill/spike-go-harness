package session_test

import (
	"encoding/json/jsontext"
	"reflect"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

func argumentsOf(key string) jsontext.Value { return jsontext.Value(`{ "run":  "` + key + `" }`) }

func start(called session.Entry, key string) session.ToolStart {
	return session.ToolStart{Entry: called.ID, Arguments: argumentsOf(key), RunKey: key}
}

func pick(called []session.Entry, n []int) []session.Entry {
	var picked []session.Entry
	for _, i := range n {
		picked = append(picked, called[i])
	}
	return picked
}

func TestACallsLastEntryGivesItsState(t *testing.T) {
	a, b, other := call("c1", `{"n":1}`), call("c1", `{"n":2}`), call("c2", `{"n":3}`)
	twin := a
	type (
		calls = []protocol.FunctionCall
		step  func(called []session.Entry) session.Data
		left  struct {
			call   int
			state  session.CallState
			args   jsontext.Value
			key    string
			starts int
		}
	)
	stores := func(d session.Data) step { return func([]session.Entry) session.Data { return d } }
	starts := func(n int, key string) step {
		return func(called []session.Entry) session.Data { return start(called[n], key) }
	}
	asks := func(n ...int) step {
		return func(called []session.Entry) session.Data { return asking(pick(called, n)...) }
	}
	suspends := func(n ...int) step {
		return func(called []session.Entry) session.Data { return suspending(pick(called, n)...) }
	}
	answers := func(n int) step {
		return func(called []session.Entry) session.Data { return outputOf("c1", called[n].ID) }
	}
	out := stores(output("c1"))
	asked := pending(a).Arguments
	never := func(n int) left { return left{call: n, state: session.NeverStarted} }
	cut := func(n int, key string, starts int) left {
		return left{n, session.CutOff, argumentsOf(key), key, starts}
	}
	waits := func(n int, args jsontext.Value) left { return left{call: n, state: session.Waiting, args: args} }
	cases := map[string]struct {
		calls calls
		steps []step
		want  []left
	}{
		"the call alone":                      {calls{a}, nil, []left{never(0)}},
		"started":                             {calls{a}, []step{starts(0, "k1")}, []left{cut(0, "k1", 1)}},
		"started and answered":                {calls{a}, []step{starts(0, "k1"), out}, nil},
		"started three times":                 {calls{a}, []step{starts(0, "k1"), starts(0, "k1"), starts(0, "k2")}, []left{cut(0, "k2", 3)}},
		"started twice and answered":          {calls{a}, []step{starts(0, "k1"), starts(0, "k1"), out}, nil},
		"asked":                               {calls{a}, []step{asks(0)}, []left{waits(0, asked)}},
		"suspended":                           {calls{a}, []step{starts(0, "k1"), suspends(0)}, []left{waits(0, argumentsOf("k1"))}},
		"suspended with no start":             {calls{a}, []step{suspends(0)}, []left{waits(0, nil)}},
		"asked, then suspended with no start": {calls{a}, []step{asks(0), suspends(0)}, []left{waits(0, asked)}},
		"approved and cut off":                {calls{a}, []step{asks(0), starts(0, "k1")}, []left{cut(0, "k1", 1)}},
		"suspended, approved, and cut off":    {calls{a}, []step{starts(0, "k1"), starts(0, "k1"), suspends(0), starts(0, "k2")}, []left{cut(0, "k2", 1)}},
		"approved and suspended":              {calls{a}, []step{asks(0), starts(0, "k1"), suspends(0)}, []left{waits(0, argumentsOf("k1"))}},
		"started and then asked":              {calls{a}, []step{starts(0, "k1"), asks(0)}, []left{waits(0, asked)}},
		"approved and answered":               {calls{a}, []step{asks(0), starts(0, "k1"), out}, nil},

		"one of two answered, the other cut off": {calls{a, other}, []step{starts(0, "k1"), out, starts(1, "k2")}, []left{cut(1, "k2", 1)}},
		"one of two suspended, the other cut":    {calls{a, other}, []step{starts(0, "k1"), suspends(0), starts(1, "k2")}, []left{waits(0, argumentsOf("k1")), cut(1, "k2", 1)}},

		"a shared id, the first started":            {calls{a, b}, []step{starts(0, "k1")}, []left{cut(0, "k1", 1), never(1)}},
		"a shared id, the first answered":           {calls{a, b}, []step{starts(0, "k1"), out}, []left{never(1)}},
		"a shared id, the second answered":          {calls{a, b}, []step{starts(1, "k1"), out}, []left{never(0)}},
		"a shared id, beside a waiting one":         {calls{a, b}, []step{asks(0), starts(1, "k1"), out}, []left{waits(0, asked)}},
		"a shared id, a waiting one approved":       {calls{a, b}, []step{asks(0, 1), starts(1, "k1"), out}, []left{waits(0, asked)}},
		"a shared id, the last started is answered": {calls{a, b}, []step{starts(1, "k1"), starts(0, "k2"), out}, []left{cut(1, "k1", 1)}},
		"a shared id, the second started last":      {calls{a, b}, []step{starts(0, "k1"), starts(1, "k2"), out}, []left{cut(0, "k1", 1)}},
		"a shared id, refused and then started":     {calls{a, b}, []step{out, starts(1, "k1")}, []left{cut(1, "k1", 1)}},
		"a shared id, refused beside a waiting one": {calls{a, b}, []step{starts(0, "k1"), suspends(0), answers(1)}, []left{waits(0, argumentsOf("k1"))}},
		"a shared id, the waiting one answered":     {calls{a, b}, []step{starts(0, "k1"), starts(1, "k2"), asks(0), answers(0)}, []left{cut(1, "k2", 1)}},
		"equal calls, the second started":           {calls{a, twin}, []step{starts(1, "k1"), out}, []left{never(0)}},
		"equal calls, one answered and one asked":   {calls{a, twin}, []step{starts(0, "k1"), out, asks(1)}, []left{waits(1, asked)}},
		"equal calls, both asked, one at a time":    {calls{a, twin}, []step{asks(1), asks(0)}, []left{waits(0, asked), waits(1, asked)}},
		"equal calls, one refused between two":      {calls{a, twin, twin}, []step{starts(0, "k1"), suspends(0), answers(1), starts(2, "k2"), suspends(2)}, []left{waits(0, argumentsOf("k1")), waits(2, argumentsOf("k2"))}},
		"equal calls, one cut off as another waits": {calls{a, twin}, []step{asks(0, 1), starts(0, "k1"), asks(1)}, []left{cut(0, "k1", 1), waits(1, asked)}},
	}
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		for name, test := range cases {
			t.Run(name, func(t *testing.T) {
				s := create(t, handle())
				var called []session.Entry
				for _, c := range test.calls {
					called = append(called, add(t, s, item(c))...)
				}
				leaf := called[len(called)-1].ID
				for _, step := range test.steps {
					leaf = add(t, s, step(called))[0].ID
				}
				var want []session.OpenCall
				var waiting, stranded calls
				for _, o := range test.want {
					c := test.calls[o.call]
					want = append(want, session.OpenCall{
						Entry: called[o.call].ID, Call: c, State: o.state, Arguments: o.args, RunKey: o.key, Starts: o.starts,
					})
					if o.state == session.Waiting {
						waiting = append(waiting, c)
					} else {
						stranded = append(stranded, c)
					}
				}
				holds := func(what string, s *session.Session) {
					t.Helper()
					equal(t, what+" unanswered", s.Unanswered(), want)
					stop := s.Waiting()
					var got calls
					for _, p := range stop.Pending {
						got = append(got, p.Call)
					}
					for _, c := range stop.Suspended {
						got = append(got, c.Call)
					}
					equal(t, what+" waiting", got, waiting)
				}
				holds("held", s)
				holds("reopened", open(t, handle(), s.ID()))

				forked, forking := s.Fork(t.Context(), handle(), leaf)
				moving := s.Move(t.Context(), leaf)
				if len(stranded) > 0 {
					refused(t, "Fork", forking, session.ErrUnanswered)
					refused(t, "Move", moving, session.ErrUnanswered)
					return
				}
				if forking != nil || moving != nil {
					t.Fatalf("Fork = %v and Move = %v, want neither refused", forking, moving)
				}
				holds("forked", forked)
				holds("fork reopened", open(t, handle(), forked.ID()))
			})
		}
	})
}

func TestMovingFollowsEachPathsStarts(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		c := call("c1", "{}")
		before := add(t, s, text("a"), item(c))
		before = append(before, add(t, s, asking(before[1]))...)
		started := add(t, s, start(before[1], "k1"))
		move(t, s, before[2].ID)
		waits := []session.OpenCall{{Entry: before[1].ID, Call: c, State: session.Waiting, Arguments: pending(c).Arguments}}
		equal(t, "moved back to the stop", s.Unanswered(), waits)
		equal(t, "moved back to the stop, reopened", open(t, handle(), s.ID()).Unanswered(), waits)
		for name, entry := range map[string]string{"never started": before[1].ID, "cut off": started[0].ID} {
			refused(t, "Move", s.Move(t.Context(), entry), session.ErrUnanswered, name, "c1", "fetch")
			_, err := s.Fork(t.Context(), handle(), entry)
			refused(t, "Fork", err, session.ErrUnanswered, name, "c1", "fetch")
		}
		move(t, s, before[0].ID)
		equal(t, "moved before the call", s.Unanswered(), []session.OpenCall(nil))
		_, err := s.Append(t.Context(), start(before[1], "k2"))
		refused(t, "a start of another branch's call", err, nil, before[1].ID)
		_, err = s.Append(t.Context(), asking(before[1]))
		refused(t, "a stop at another branch's call", err, nil, before[1].ID)
		_, err = s.Append(t.Context(), outputOf("c1", before[1].ID))
		refused(t, "an output of another branch's call", err, nil, before[1].ID)
		add(t, s, text("b"))
	})
}

func TestAForksCopiedStartNamesItsCall(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		c := call("c1", "{}")
		add(t, s, text("left behind"))
		move(t, s, "")
		path := add(t, s, session.Begin{}, item(c))
		path = append(path, add(t, s, start(path[1], "k1"), suspending(path[1]))...)
		forked := fork(t, s, handle(), path[3].ID)
		equal(t, "copied", open(t, handle(), forked.ID()).Branch(), copies(path...))
		add(t, forked, start(path[1], "k2"))
		want := []session.OpenCall{{Entry: path[1].ID, Call: c, State: session.CutOff, Arguments: argumentsOf("k2"), RunKey: "k2", Starts: 1}}
		equal(t, "started in the fork", forked.Unanswered(), want)
		equal(t, "started in the fork, reopened", open(t, handle(), forked.ID()).Unanswered(), want)
		if got := s.Unanswered(); len(got) != 1 || got[0].State != session.Waiting {
			t.Errorf("the session forked holds %+v, want its call still waiting", got)
		}
		add(t, forked, outputOf("c1", path[1].ID))
		equal(t, "answered in the fork", forked.Unanswered(), []session.OpenCall(nil))
	})
}

func TestOnlyAnOpenCallIsStarted(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		held := add(t, s, text("a"), item(call("c1", "{}")), item(call("c2", "{}")))
		refuses := func(what string, entry session.Entry, data ...session.Data) {
			t.Helper()
			before := s.Branch()
			got, err := s.Append(t.Context(), append(data, start(entry, "k1"))...)
			refused(t, what, err, nil, s.ID(), entry.ID)
			if got != nil {
				t.Errorf("%s: Append returned %+v beside its error", what, got)
			}
			equal(t, what+", held", s.Branch(), before)
			equal(t, what+", stored", open(t, handle(), s.ID()).Branch(), before)
		}
		refuses("a start of a message", held[0])
		refuses("a start of a call its own append answers", held[1], output("c1"))
		add(t, s, output("c1"))
		refuses("a start of an answered call", held[1])
		started := add(t, s, start(held[2], "k1"))
		refuses("a start of a start", started[0])
		add(t, s, output("c2"))
		refuses("a start of a call answered after its start", held[2])
	})
}

func TestAToolStartIsStoredWholeAndSharesNoMemory(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		c := call("c1", "{}")
		called := add(t, s, item(c))[0]
		whole := func() session.ToolStart {
			data := filled(t, reflect.TypeFor[session.ToolStart]()).(session.ToolStart)
			data.Entry = called.ID
			return data
		}
		given := whole()
		added := add(t, s, given)
		equal(t, "read", readAfter(t, handle(), s.ID(), called.Position), added)
		equal(t, "reopened", open(t, handle(), s.ID()).Branch()[1:], added)
		want := []session.OpenCall{{
			Entry: called.ID, Call: c, State: session.CutOff, Arguments: whole().Arguments, RunKey: whole().RunKey, Starts: 1,
		}}
		for what, value := range map[string]any{
			"given": &given, "Append's": &added, "Branch's": new(s.Branch()), "Unanswered's": new(s.Unanswered()),
		} {
			scramble(reflect.ValueOf(value))
			equal(t, "held after changing "+what, s.Branch()[1].Data, session.Data(whole()))
			equal(t, "unanswered after changing "+what, s.Unanswered(), want)
		}
	})
}
