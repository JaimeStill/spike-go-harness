package session_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
)

const beforeKeys = "01a27a76-e8b3-71d3-92db-d1d170fdc9f2"

func TestALaterPinWithAKeyReplacesTheEarlierOnItsBranchAlone(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		first := add(t, s, text("a1"), text("b"), text("host's"))
		a1, b := session.Pin{Entry: first[0].ID, Key: "a", Version: "1"}, session.Pin{Entry: first[1].ID, Key: "b"}
		add(t, s, a1, b, session.Pin{Entry: first[2].ID})
		kept := add(t, s, text("c"))[0]
		between := add(t, s, session.Checkpoint{Summary: "S1", First: kept.ID})[0]
		out := add(t, s, item(call("c1", "{}")), session.Response{Call: 1})[0]
		a2 := session.Pin{Entry: out.ID, Key: "a", Version: "2"}
		add(t, s, answering(out, protocol.InputText{Text: "a2"}), a2)
		equal(t, "in force", session.Keyed(s.Branch()), map[string]session.Pin{"a": a2, "b": b})
		equal(t, "until the next compaction", sentOf(t, s), "<S1 and pins>, a1, b, host's, c, call c1, output a2")

		const twice = "<S2 and pins>, b, host's, call c1, output a2, d"
		later := add(t, s, text("d"))[0]
		second := add(t, s, session.Checkpoint{Summary: "S2", First: later.ID})[0]
		equal(t, "after the next checkpoint", sentOf(t, s), twice)
		equal(t, "reopened", sentOf(t, open(t, handle(), s.ID())), twice)
		last := add(t, s, text("e"))[0]
		add(t, s, session.Checkpoint{Summary: "S3", First: last.ID})
		equal(t, "after another", sentOf(t, s), "<S3 and pins>, b, host's, call c1, output a2, e")

		forked := open(t, handle(), fork(t, s, handle(), second.ID).ID())
		equal(t, "a fork", sentOf(t, forked), twice)
		equal(t, "in force in the fork", session.Keyed(forked.Branch()), map[string]session.Pin{"a": a2, "b": b})

		move(t, s, between.ID)
		equal(t, "in force between the two", session.Keyed(s.Branch()), map[string]session.Pin{"a": a1, "b": b})
		other := add(t, s, text("f"))[0]
		add(t, s, session.Checkpoint{Summary: "S4", First: other.ID})
		equal(t, "on a branch from between the two", sentOf(t, s), "<S4 and pins>, a1, b, host's, f")
	})
}

func TestAReplacedPinsEntryStaysWhileAnotherPinKeepsIt(t *testing.T) {
	s := create(t, inMemory())
	added := add(t, s, text("a"), text("b"))
	add(t, s, session.Pin{Entry: added[0].ID, Key: "k"}, session.Pin{Entry: added[0].ID}, session.Pin{Entry: added[1].ID, Key: "k"})
	equal(t, "by its other pin", session.Pinned(s.Branch()), map[string]bool{added[0].ID: true, added[1].ID: true})
	add(t, s, session.Pin{Entry: added[0].ID, Key: "k"})
	equal(t, "pinned again", session.Pinned(s.Branch()), map[string]bool{added[0].ID: true})
}

func TestAReplacedOutputCanBeCleared(t *testing.T) {
	s := create(t, inMemory())
	made := add(t, s, item(call("c1", "{}")), item(call("c2", "{}")))
	out := []session.Entry{add(t, s, answering(made[0], protocol.InputText{Text: "one"}))[0], add(t, s, answering(made[1], protocol.InputText{Text: "two"}))[0]}
	add(t, s, session.Pin{Entry: made[0].ID, Key: "k"})
	_, err := s.Append(t.Context(), session.Clearing{Outputs: []string{out[0].ID}})
	refused(t, "clearing it while it is pinned", err, nil, "is pinned")
	add(t, s, session.Pin{Entry: made[1].ID, Key: "k"}, session.Clearing{Outputs: []string{out[0].ID}})
	equal(t, "cleared", sentOf(t, s), "call c1, call c2, output "+cleared+", output two")
}

func TestAPinNamesAnEntryOfItsOwnAppend(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		add(t, s, text("before"))
		added := add(t, s, text("a"), text("b"), session.Pin{Ahead: 2, Key: "k", Version: "1"}, session.Pin{Ahead: 2})
		equal(t, "the pins", []session.Data{added[2].Data, added[3].Data}, []session.Data{session.Pin{Entry: added[0].ID, Key: "k", Version: "1"}, session.Pin{Entry: added[1].ID}})
		equal(t, "reopened", open(t, handle(), s.ID()).Branch(), s.Branch())

		before := s.Branch()
		for what, c := range map[string]struct {
			pin  session.Pin
			says string
		}{
			"an entry too":            {session.Pin{Entry: added[0].ID, Ahead: 1}, "want one of them"},
			"one after it":            {session.Pin{Ahead: -1}, "-1 ahead"},
			"one before the append":   {session.Pin{Ahead: 3}, "3 ahead of it, with 2"},
			"one that holds no item":  {session.Pin{Ahead: 1}, "isn't an item"},
			"a version with no key":   {session.Pin{Ahead: 2, Version: "1"}, "no key"},
			"a key that isn't text":   {session.Pin{Ahead: 2, Key: "\xff"}, "UTF-8"},
			"no entry and none ahead": {session.Pin{Key: "k"}, "names no entry"},
		} {
			_, err := s.Append(t.Context(), text("c"), session.Begin{}, c.pin)
			refused(t, what, err, nil, "entry 3 of 3", c.says)
		}
		equal(t, "the branch", s.Branch(), before)
	})
}

func TestASessionStoredBeforePinsHadKeysReadsAsItDid(t *testing.T) {
	was, err := os.ReadFile(filepath.Join("testdata", beforeKeys+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	streams := filepath.Join(dir, "streams", "sessions.d")
	if err := os.MkdirAll(streams, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(streams, beforeKeys+".jsonl"), was, 0o600); err != nil {
		t.Fatal(err)
	}
	sessions := onDisk(t, dir)
	s := open(t, sessions, beforeKeys)
	const first = "<S1 and pins>, the rules, call c1, output the guide, newer"
	equal(t, "read", sentOf(t, s), first)
	equal(t, "its keys", session.Keyed(s.Branch()), map[string]session.Pin{})
	end, _ := s.Last()
	forked := fork(t, s, sessions, end.ID)
	equal(t, "forked", open(t, sessions, forked.ID()).Branch(), copies(s.Branch()...))

	records := stored(t, sessions, beforeKeys)
	guide := add(t, s, text("a guide"), session.Pin{Ahead: 1, Key: "guide"})[0]
	newer := add(t, s, text("a newer guide"), session.Pin{Ahead: 1, Key: "guide"}, text("last"))
	add(t, s, session.Checkpoint{Summary: "S2", First: newer[2].ID})
	s = open(t, sessions, beforeKeys)
	equal(t, "gone on from", sentOf(t, s), "<S2 and pins>, the rules, call c1, output the guide, a newer guide, last")
	if session.Pinned(s.Branch())[guide.ID] {
		t.Error("the replaced guide is pinned")
	}
	equal(t, "the older records", stored(t, sessions, beforeKeys)[:len(records)], records)
}
