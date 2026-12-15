package compact_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/session"
)

const pinnedNote = "[kept in the conversation word for word: leave it out of the summary]"

func TestTheLimitIsTheWindowLessTheReserve(t *testing.T) {
	for want, s := range map[int]compact.Settings{
		0:                                {Reserve: 10},
		90:                               {Window: 100, Reserve: 10},
		100_000 - compact.DefaultReserve: {Window: 100_000},
	} {
		if got := s.Limit(); got != want || want > 0 && (s.Passed(want) || !s.Passed(want+1)) {
			t.Errorf("the limit of %+v is %d, passed at it %v and past it %v, want %d, passed past it alone", s, got, s.Passed(want), s.Passed(want+1), want)
		}
	}
}

func TestAPinnedOutputIsNeverCleared(t *testing.T) {
	onEachBackend(t, func(t *testing.T, sessions session.Sessions) {
		s := create(t, sessions)
		byOutput, byCall, loose := ran(t, s, "read", 400), ran(t, s, "read", 400), ran(t, s, "read", 400)
		add(t, s, session.Pin{Entry: byOutput.ID}, session.Pin{Entry: byCall.Data.(session.Item).Answers})
		settings := compact.Settings{Keep: 10}
		add(t, s, said(characters(40)))
		if clearing, ok := settings.ClearingUnread(s.Branch(), keeping()); !ok || !slices.Equal(clearing.Outputs, []string{loose.ID}) {
			t.Errorf("unread, ClearingUnread = %q, %v, want the one that isn't pinned", clearing.Outputs, ok)
		}
		add(t, s, reports(10, 10))
		checkClearing(t, "read", s, settings, loose)
		add(t, s, session.Pin{Entry: loose.ID})
		checkClearing(t, "with every one pinned", s, settings)
	})
}

func TestASummaryIsToldOfWhatIsPinnedAndNotAskedToCoverIt(t *testing.T) {
	onEachBackend(t, func(t *testing.T, sessions session.Sessions) {
		s := create(t, sessions)
		image := protocol.InputImage{ImageURL: protocol.DataURL("image/png", []byte("a"))}
		first := add(t, s, message(protocol.RoleUser, protocol.InputText{Text: "PINNED"}, image), asks("Read them."))
		made := add(t, s, thinks("hm"), calls("c1", "read", `{"path":"PINNED"}`), calls("c2", "read", `{"path":"b"}`), reports(10, 10))
		out := add(t, s, gives(made[1], protocol.InputText{Text: "PINNED"}), gives(made[2], protocol.InputText{Text: "found b"}, image))
		add(t, s, session.Pin{Entry: first[0].ID}, session.Pin{Entry: out[0].ID}, asks("KEPT"))
		settings := compact.Settings{Window: 100_000, Keep: 1}
		summary := summaryOf(t, s, settings, compact.Writer{Model: "agent"})
		_, input := sent(t, summary)
		want := strings.Join([]string{
			"[user]\n" + pinnedNote,
			"[user]\nRead them.",
			"[call c1 of tool read]\n" + pinnedNote,
			"[call c2 of tool read]\n" + `{"path":"b"}`,
			"[output of call c1]\n" + pinnedNote,
			"[output of call c2]\nfound b\n[image 2]",
		}, "\n\n")
		if got := between(t, input, "history"); got != want {
			t.Errorf("the history is\n%s\nwant\n%s", got, want)
		}
		earlier, covered := summary.Covers()
		if want := []session.Entry{first[1], made[2], out[1]}; earlier != "" || !reflect.DeepEqual(covered, want) {
			t.Errorf("it covers %q and %+v, want no summary and %+v", earlier, covered, want)
		}

		add(t, s, whole(t, summary, "S1"), asks("later"))
		second := summaryOf(t, s, settings, compact.Writer{Model: "agent"})
		_, input = sent(t, second)
		if got := between(t, input, "history"); got != "[user]\nKEPT" || between(t, input, "summary_so_far") != "S1" {
			t.Errorf("the later request is\n%s\nwant S1 and the message kept, and nothing pinned", input)
		}
		if earlier, covered := second.Covers(); earlier != "S1" || len(covered) != 1 {
			t.Errorf("the later one covers %q and %+v, want S1 and the message kept", earlier, covered)
		}
	})
}

func TestAnOutputClearedBeforeItWasPinnedIsSummarized(t *testing.T) {
	s := create(t, session.Sessions{Streams: jsonlStreams(t)})
	out := ran(t, s, "read", 400)
	add(t, s, session.Clearing{Outputs: []string{out.ID}}, session.Pin{Entry: out.ID}, asks("KEPT"))
	summary := summaryOf(t, s, compact.Settings{Window: 100_000, Keep: 1}, compact.Writer{})
	_, input := sent(t, summary)
	if got := between(t, input, "history"); got != "[call c of tool read]\n"+pinnedNote+"\n\n[output of call c]\n"+characters(400).Text {
		t.Errorf("the history is\n%s\nwant the output's text as it was stored", got)
	}
	if _, covered := summary.Covers(); len(covered) != 1 || covered[0].ID != out.ID {
		t.Errorf("it covers %+v, want the output", covered)
	}
}

func TestPinsCountAgainstTheRoomASummaryMakes(t *testing.T) {
	settings := compact.Settings{Window: 1_100, Reserve: 100, Keep: 1}
	for name, c := range map[string]struct {
		size int
		pins bool
		want bool
	}{
		"with room beside them":    {3_900, true, true},
		"with none":                {4_100, true, false},
		"the same size not pinned": {4_100, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			s := create(t, session.Sessions{Streams: jsonlStreams(t)})
			large := add(t, s, said(characters(c.size)), asks("older"))[0]
			if c.pins {
				add(t, s, session.Pin{Entry: large.ID})
			}
			add(t, s, asks("kept"))
			if _, ok := settings.Summary(s.Branch(), compact.Writer{}); ok != c.want {
				t.Errorf("there is a summary to write: %v, want %v", ok, c.want)
			}
		})
	}
}

func TestThereIsNothingToSummarizeWhenAllOfItIsPinned(t *testing.T) {
	s := create(t, session.Sessions{Streams: jsonlStreams(t)})
	made := add(t, s, asks("a"), thinks("hm"), calls("c1", "read", `{}`))
	add(t, s, gives(made[2], protocol.InputText{Text: "found"}))
	add(t, s, session.Pin{Entry: made[0].ID}, session.Pin{Entry: made[2].ID}, asks("b"))
	settings := compact.Settings{Window: 100_000, Keep: 1}
	if _, ok := settings.Summary(s.Branch(), compact.Writer{}); ok {
		t.Error("there is a summary to write, want none")
	}
}

func TestASuppliedTextIsTheWholeSummary(t *testing.T) {
	s := create(t, session.Sessions{Streams: jsonlStreams(t)})
	add(t, s, asks("a"))
	kept := add(t, s, asks("b"))[0]
	summary := summaryOf(t, s, compact.Settings{Window: 100_000, Keep: 1}, compact.Writer{})
	for _, blank := range []string{"", " \n\t"} {
		summary.Supply(blank)
		if _, more := summary.Request(); !more {
			t.Fatalf("with %q supplied, no request is left, want the one to send", blank)
		}
	}
	summary.Supply("\nThe host's. \n")
	if _, more := summary.Request(); more {
		t.Error("a request is left, want none")
	}
	checkpoint, used := summary.Checkpoint()
	if want := (session.Checkpoint{Summary: "The host's.", First: kept.ID}); !reflect.DeepEqual(checkpoint, want) || len(used) != 0 {
		t.Errorf("the checkpoint is %+v and used %+v, want %+v and nothing", checkpoint, used, want)
	}
}
