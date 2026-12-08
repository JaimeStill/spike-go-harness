package session_test

import (
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

func TestAStopDecidesWhichCallsWait(t *testing.T) {
	a, b, c := call("c1", `{"n":1}`), call("c1", `{"n":2}`), call("c1", `{"n":3}`)
	other := call("c2", `{"n":4}`)
	type calls = []protocol.FunctionCall
	asks := func(listed ...protocol.FunctionCall) session.Stop {
		var s session.Stop
		for _, l := range listed {
			s.Pending = append(s.Pending, pending(l))
		}
		return s
	}
	suspends := func(listed ...protocol.FunctionCall) session.Stop { return session.Stop{Suspended: listed} }
	cases := map[string]struct {
		data              []session.Data
		waiting, stranded calls
	}{
		"the first ran, the second waits":         {[]session.Data{item(a), item(b), output("c1"), asks(b)}, calls{b}, nil},
		"the first waits, the second ran":         {[]session.Data{item(a), item(b), output("c1"), asks(a)}, calls{a}, nil},
		"the first suspended, the second ran":     {[]session.Data{item(a), item(b), output("c1"), suspends(a)}, calls{a}, nil},
		"the one that waits is then answered":     {[]session.Data{item(a), item(b), output("c1"), asks(b), output("c1")}, nil, nil},
		"the middle of three ran":                 {[]session.Data{item(a), item(b), item(c), output("c1"), asks(c, a)}, calls{a, c}, nil},
		"the middle of three waits":               {[]session.Data{item(a), item(b), item(c), output("c1"), output("c1"), asks(b)}, calls{b}, nil},
		"two wait":                                {[]session.Data{item(a), item(b), asks(a, b)}, calls{a, b}, nil},
		"two wait, one is answered":               {[]session.Data{item(a), item(b), asks(a, b), output("c1")}, calls{b}, nil},
		"two wait, both are answered":             {[]session.Data{item(a), item(b), asks(a, b), output("c1"), output("c1")}, nil, nil},
		"a resume suspends the first again":       {[]session.Data{item(a), item(b), asks(a, b), output("c1"), suspends(a)}, calls{a}, nil},
		"a resume suspends the second again":      {[]session.Data{item(a), item(b), asks(a, b), output("c1"), suspends(b)}, calls{b}, nil},
		"one resumed, suspended, and answered":    {[]session.Data{item(a), item(b), asks(a, b), output("c1"), suspends(a), output("c1")}, nil, nil},
		"one of each, in the branch's order":      {[]session.Data{item(a), item(other), item(b), session.Stop{Pending: asks(b, other).Pending, Suspended: calls{a}}}, calls{a, other, b}, nil},
		"a later turn reuses the id":              {[]session.Data{item(a), item(b), output("c1"), asks(a), output("c1"), item(c), asks(c)}, calls{c}, nil},
		"a later turn reuses the id twice":        {[]session.Data{item(a), output("c1"), item(b), item(c), output("c1"), asks(b)}, calls{b}, nil},
		"a later turn repeats the call":           {[]session.Data{item(a), output("c1"), item(a), item(b), output("c1"), asks(a)}, calls{a}, nil},
		"a stop can't reopen an earlier turn":     {[]session.Data{item(a), output("c1"), item(b), asks(a)}, nil, calls{b}},
		"a stop can't undo its turn's only run":   {[]session.Data{item(a), output("c1"), asks(a)}, nil, nil},
		"a crash after one call of a turn":        {[]session.Data{item(a), item(other), output("c1")}, nil, calls{other}},
		"a crash leaves a call beside a waiting":  {[]session.Data{item(a), item(other), asks(a)}, calls{a}, calls{other}},
		"an output answers the waiting one first": {[]session.Data{item(a), item(b), asks(a), output("c1")}, nil, calls{b}},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			sessions := inMemory()
			s := create(t, sessions)
			entries := add(t, s, test.data...)
			for held, s := range map[string]*session.Session{"held": s, "reopened": open(t, sessions, s.ID())} {
				waiting, stranded := s.Unanswered()
				equal(t, held+" waiting", waiting, test.waiting)
				equal(t, held+" stranded", stranded, test.stranded)
				if stop := s.Waiting(); len(stop.Pending)+len(stop.Suspended) != len(test.waiting) {
					t.Errorf("%s Waiting = %+v, want %+v", held, stop, test.waiting)
				}
			}
			err := s.Move(t.Context(), entries[len(entries)-1].ID)
			if len(test.stranded) > 0 {
				refused(t, "Move", err, session.ErrUnanswered)
			} else if err != nil {
				t.Errorf("Move = %v, want no call stranded", err)
			}
		})
	}
}

func TestWaitingKeepsThePendingOfASharedID(t *testing.T) {
	a, b := call("c1", `{"n":1}`), call("c1", `{"n":2}`)
	for _, waits := range []protocol.FunctionCall{a, b} {
		s := create(t, inMemory())
		stop := session.Stop{Pending: []session.Pending{pending(waits)}}
		add(t, s, item(a), item(b), output("c1"), stop)
		equal(t, "waiting", s.Waiting(), stop)
	}
}

func TestUnansweredTakesACallIDReusedAfterItsAnswerAsOpen(t *testing.T) {
	first, again, other := call("c1", `{"n":1}`), call("c1", `{"n":2}`), call("c2", `{"n":3}`)
	items := []protocol.Item{text("hi").Item, first, output("c1").Item, again, other, output("c2").Item}
	equal(t, "unanswered", session.Unanswered(items), []protocol.FunctionCall{again})
}
