package compact_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/session"
)

func TestSettingsThatCannotWorkAreRefused(t *testing.T) {
	for what, c := range map[string]struct {
		settings compact.Settings
		says     string
	}{
		"none":                          {compact.Settings{}, ""},
		"a window alone":                {compact.Settings{Window: compact.DefaultReserve + 1}, ""},
		"a reserve with no window":      {compact.Settings{Reserve: 5}, ""},
		"a small window":                {compact.Settings{Window: 10, Reserve: 9, Keep: 100}, ""},
		"a window of the default":       {compact.Settings{Window: compact.DefaultReserve}, "leaves nothing"},
		"a reserve of the window":       {compact.Settings{Window: 10, Reserve: 10}, "leaves nothing"},
		"a reserve past the window":     {compact.Settings{Window: 10, Reserve: 11}, "leaves nothing"},
		"a window below zero":           {compact.Settings{Window: -1}, "Window is -1"},
		"a reserve below zero":          {compact.Settings{Window: 10, Reserve: -1}, "Reserve is -1"},
		"a keep below zero, though off": {compact.Settings{Keep: -1}, "Keep is -1"},
	} {
		if err := c.settings.Validate(); (err == nil) != (c.says == "") || err != nil && !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: Validate = %v, want it to say %q", what, err, c.says)
		}
	}
}

func TestTheLimitIsTheWindowLessTheReserve(t *testing.T) {
	for _, c := range []struct {
		settings compact.Settings
		most     int
	}{
		{compact.Settings{Window: 100, Reserve: 10}, 90},
		{compact.Settings{Window: 100_000}, 83_616},
	} {
		if got := c.settings.Limit(); got != c.most || c.settings.Passed(c.most) || !c.settings.Passed(c.most+1) {
			t.Errorf("the limit of %+v is %d, passed at %d %v and at one more %v, want %d, passed past it alone",
				c.settings, got, c.most, c.settings.Passed(c.most), c.settings.Passed(c.most+1), c.most)
		}
	}
	if off := (compact.Settings{Reserve: 10}); off.Limit() != 0 || off.Passed(1<<40) {
		t.Errorf("with no window the limit is %d, passed %v, want 0 and never", off.Limit(), off.Passed(1<<40))
	}
}

func keeping(names ...string) func(string) bool {
	return func(name string) bool { return strings.Contains(" "+strings.Join(names, " ")+" ", " "+name+" ") }
}

func checkClearing(t *testing.T, what string, s *session.Session, settings compact.Settings, want ...session.Entry) session.Clearing {
	t.Helper()
	var ids []string
	for _, e := range want {
		ids = append(ids, e.ID)
	}
	got, ok := settings.Clearing(s.Branch(), keeping("kept"))
	if !reflect.DeepEqual(got.Outputs, ids) || ok != (len(want) > 0) {
		t.Errorf("%s: Clearing = %q, %v, want %q", what, got.Outputs, ok, ids)
	}
	return got
}

func TestEveryOutputOlderThanTheNewestTokensIsCleared(t *testing.T) {
	onEachBackend(t, func(t *testing.T, sessions session.Sessions) {
		s := create(t, sessions)
		add(t, s, session.Begin{}, said(characters(4_000)))
		first := ran(t, s, "read", 400)
		second := ran(t, s, "read", 400)
		third := ran(t, s, "read", 400)
		add(t, s, reports(10, 10), said(characters(40)))
		checkClearing(t, "keeping the message", s, compact.Settings{Keep: 10}, first, second, third)
		checkClearing(t, "keeping one token of an output", s, compact.Settings{Keep: 11}, first, second)
		checkClearing(t, "keeping the output and its call", s, compact.Settings{Keep: 112}, first, second)
		checkClearing(t, "keeping one token more", s, compact.Settings{Keep: 113}, first)
		checkClearing(t, "keeping all", s, compact.Settings{Keep: 10_000})
		checkClearing(t, "keeping the default", s, compact.Settings{})
		add(t, s, checkClearing(t, "before one is stored", s, compact.Settings{Keep: 113}, first))
		checkClearing(t, "once cleared", s, compact.Settings{Keep: 113})
		checkClearing(t, "keeping less", s, compact.Settings{Keep: 11}, second)
	})
}

func TestTheOutputsThatAreNeverCleared(t *testing.T) {
	s := create(t, session.Sessions{Streams: jsonlStreams(t)})
	ran(t, s, "kept", 4_000)
	hooks := ran(t, s, "kept", 4_000).Data.(session.Item)
	hooks.Answers = ""
	add(t, s, called("c", "read"), hooks)
	ran(t, s, "read", 20)
	add(t, s, reports(10, 10), said(characters(400)))
	settings := compact.Settings{Keep: 10}
	checkClearing(t, "a tool's that keeps its outputs, a hook's, and a short one", s, settings)
	long := ran(t, s, "read", 4_000)
	add(t, s, reports(10, 10), said(characters(400)))
	checkClearing(t, "with another", s, settings, long)
}
