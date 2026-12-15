package session_test

import (
	"encoding/json/jsontext"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/internal/jsonltest"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/memory"
)

const handWritten = "0198c5f2-0000-7000-8000-000000000001"

func onEachBackend(t *testing.T, test func(t *testing.T, handle func() session.Sessions)) {
	t.Run("memory", func(t *testing.T) {
		streams, blobs := &memory.Streams{}, &memory.Blobs{}
		dir := t.TempDir()
		test(t, func() session.Sessions { return session.Sessions{Streams: streams, Blobs: blobs, ScratchDir: dir} })
	})
	t.Run("jsonl", func(t *testing.T) {
		dir, scratch := t.TempDir(), t.TempDir()
		test(t, func() session.Sessions {
			s := onDisk(t, dir)
			s.ScratchDir = scratch
			return s
		})
	})
}

func onDisk(t *testing.T, dir string) session.Sessions {
	t.Helper()
	return session.Sessions{Streams: jsonltest.Open(t, dir).Streams()}
}

func inMemory() session.Sessions {
	return session.Sessions{Streams: &memory.Streams{}, Blobs: &memory.Blobs{}}
}

func create(t *testing.T, s session.Sessions) *session.Session {
	t.Helper()
	created, err := s.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return created
}

func open(t *testing.T, s session.Sessions, id string) *session.Session {
	t.Helper()
	opened, err := s.Open(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return opened
}

func add(t *testing.T, s *session.Session, data ...session.Data) []session.Entry {
	t.Helper()
	entries, err := s.Append(t.Context(), data...)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(data) {
		t.Fatalf("Append returned %d entries for %d data", len(entries), len(data))
	}
	return entries
}

func asking(called ...session.Entry) session.Stop {
	var s session.Stop
	for _, e := range called {
		p := pending(e.Data.(session.Item).Item.(protocol.FunctionCall))
		p.Entry = e.ID
		s.Pending = append(s.Pending, p)
	}
	return s
}

func suspending(called ...session.Entry) session.Stop {
	var s session.Stop
	for _, e := range called {
		s.Suspended = append(s.Suspended, session.Suspended{Entry: e.ID, Call: e.Data.(session.Item).Item.(protocol.FunctionCall)})
	}
	return s
}

func move(t *testing.T, s *session.Session, entry string) {
	t.Helper()
	if err := s.Move(t.Context(), entry); err != nil {
		t.Fatal(err)
	}
}

func readAfter(t *testing.T, s session.Sessions, id string, after store.Position) []session.Entry {
	t.Helper()
	entries, err := collect(t, s, id, after)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func collect(t *testing.T, s session.Sessions, id string, after store.Position) ([]session.Entry, error) {
	t.Helper()
	var entries []session.Entry
	var failed error
	for e, err := range s.Read(t.Context(), id, after) {
		if failed != nil {
			t.Fatal("Read went on after an error")
		}
		if err != nil {
			if !reflect.DeepEqual(e, session.Entry{}) {
				t.Errorf("Read yielded %+v beside an error", e)
			}
			failed = err
			continue
		}
		entries = append(entries, e)
	}
	return entries, failed
}

func equal(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got %#v\nwant %#v", what, got, want)
	}
}

func refused(t *testing.T, what string, err, match error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Errorf("%s succeeded, want an error", what)
		return
	}
	if match != nil && !errors.Is(err, match) {
		t.Errorf("%s = %v, want an error matching %v", what, err, match)
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("%s = %v, want it to say %q", what, err, part)
		}
	}
}

func text(s string) session.Item {
	return session.Item{Item: protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: s}}}}
}

func call(id, arguments string) protocol.FunctionCall {
	return protocol.FunctionCall{ID: "fc_" + id, Status: protocol.StatusCompleted, CallID: id, Name: "fetch", Arguments: arguments}
}

func item(i protocol.Item) session.Item { return session.Item{Item: i} }

func output(id string) session.Item {
	return item(protocol.FunctionCallOutput{CallID: id, Output: `{"ok":true}`})
}

func outputOf(id, entry string) session.Item {
	out := output(id)
	out.Answers = entry
	return out
}

func pending(c protocol.FunctionCall) session.Pending {
	return session.Pending{
		Call:      c,
		Arguments: jsontext.Value(`{ "target": "a  é",  "n": 1.50 }`),
		Value:     "a  é",
		Always:    &policy.Rule{Tool: c.Name, Argument: "target", Values: []string{"a  é"}, Effect: policy.Allow},
	}
}

func unanswered(s *session.Session) (waiting, stranded []protocol.FunctionCall) {
	for _, open := range s.Unanswered() {
		if open.State == session.Waiting {
			waiting = append(waiting, open.Call)
		} else {
			stranded = append(stranded, open.Call)
		}
	}
	return waiting, stranded
}

func texts(items []protocol.Item) string {
	var all []string
	for _, i := range items {
		all = append(all, i.(protocol.Message).Content[0].(protocol.InputText).Text)
	}
	return strings.Join(all, " ")
}

func record(kind string, version int, payload string) store.Record {
	return store.Record{Kind: kind, Version: version, Payload: jsontext.Value(payload)}
}

func write(t *testing.T, s session.Sessions, records ...store.Record) {
	t.Helper()
	if _, err := s.Streams.Append(t.Context(), "sessions/"+handWritten, 0, records...); err != nil {
		t.Fatal(err)
	}
}

func stored(t *testing.T, s session.Sessions, id string) []store.Stored {
	t.Helper()
	var all []store.Stored
	for r, err := range s.Streams.Read(t.Context(), "sessions/"+id, 0) {
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, r)
	}
	return all
}
