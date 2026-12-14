package session_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"testing"
	"time"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
)

type object = map[string]any

func inlineParts(t *testing.T, parts []protocol.ContentPart) []object {
	t.Helper()
	var all []object
	for _, part := range parts {
		switch part := part.(type) {
		case protocol.InputText:
			all = append(all, object{"type": "input_text", "text": part.Text})
		case protocol.InputImage:
			all = append(all, object{"type": "input_image", "image_url": part.ImageURL})
		case protocol.InputAudio:
			all = append(all, object{"type": "go-ai:input_audio", "data": part.Data, "format": part.Format})
		default:
			t.Fatalf("no inline form of a %T", part)
		}
	}
	return all
}

func itemVersion1(t *testing.T, i protocol.Item) object {
	t.Helper()
	switch i := i.(type) {
	case protocol.Message:
		return object{"type": "message", "role": i.Role, "content": inlineParts(t, i.Content)}
	case protocol.FunctionCall:
		return object{"type": "function_call", "id": i.ID, "status": i.Status, "call_id": i.CallID, "name": i.Name, "arguments": i.Arguments}
	case protocol.FunctionCallOutput:
		if i.OutputParts != nil {
			return object{"type": "function_call_output", "call_id": i.CallID, "output": inlineParts(t, i.OutputParts)}
		}
		return object{"type": "function_call_output", "call_id": i.CallID, "output": i.Output}
	}
	t.Fatalf("no version 1 of a %T", i)
	return nil
}

func version1(t *testing.T, id, parent string, data session.Data) store.Record {
	t.Helper()
	kind, payload := "", object{"id": id, "parent": parent, "time": "2026-07-01T12:00:00Z"}
	switch data := data.(type) {
	case session.Item:
		kind, payload["item"] = "session/item", itemVersion1(t, data.Item)
	case session.Response:
		kind, payload["call"], payload["usage"], payload["took_ns"] = "session/response", data.Call, object{}, 0
	case session.Stop:
		kind = "session/stop"
		if data.Pending != nil {
			var pending []object
			for _, p := range data.Pending {
				always := object{"tool": p.Always.Tool, "argument": p.Always.Argument, "values": p.Always.Values, "effect": p.Always.Effect}
				pending = append(pending, object{"call": itemVersion1(t, p.Call), "arguments": string(p.Arguments), "value": p.Value, "always": always})
			}
			payload["pending"] = pending
		}
		if data.Suspended != nil {
			var suspended []object
			for _, c := range data.Suspended {
				suspended = append(suspended, itemVersion1(t, c.Call))
			}
			payload["suspended"] = suspended
		}
	default:
		t.Fatalf("no version 1 of a %T", data)
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return record(kind, 1, string(encoded))
}

func asksUnnamed(listed ...protocol.FunctionCall) session.Stop {
	var s session.Stop
	for _, c := range listed {
		s.Pending = append(s.Pending, pending(c))
	}
	return s
}

func suspendsUnnamed(listed ...protocol.FunctionCall) session.Stop {
	var s session.Stop
	for _, c := range listed {
		s.Suspended = append(s.Suspended, session.Suspended{Call: c})
	}
	return s
}

func openVersion1(t *testing.T, sessions session.Sessions, data ...session.Data) (*session.Session, []session.Entry) {
	t.Helper()
	records := []store.Record{record("session/header", 1, `{}`)}
	var entries []session.Entry
	parent := ""
	for i, d := range data {
		id := fmt.Sprintf("e%d", i+1)
		records = append(records, version1(t, id, parent, d))
		entries = append(entries, session.Entry{
			ID: id, Parent: parent, Position: store.Position(i + 2), Time: time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC), Data: d,
		})
		parent = id
	}
	write(t, sessions, records...)
	return open(t, sessions, handWritten), entries
}

func TestAnOlderSessionIsReadAndGoesOn(t *testing.T) {
	const at = `"time":"2026-07-01T12:00:00Z"`
	made := func(n int) string {
		return fmt.Sprintf(`{"type":"function_call","status":"completed","call_id":"c1","name":"fetch","arguments":"{\"n\":%d}"}`, n)
	}
	records := []store.Record{
		record("session/header", 1, `{}`),
		record("session/item", 1, `{"id":"a",`+at+`,"item":{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}}`),
		record("session/item", 1, `{"id":"b","parent":"a",`+at+`,"item":`+made(1)+`}`),
		record("session/item", 1, `{"id":"c","parent":"b",`+at+`,"item":`+made(2)+`}`),
		record("session/item", 1, `{"id":"d","parent":"c",`+at+`,"item":`+made(3)+`}`),
		record("session/response", 1, `{"id":"e","parent":"d",`+at+`,"call":1,"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2,"input_tokens_details":{"cached_tokens":0},"output_tokens_details":{"reasoning_tokens":0}},"took_ns":1}`),
		record("session/item", 1, `{"id":"f","parent":"e",`+at+`,"item":{"type":"function_call_output","call_id":"c1","output":"found"}}`),
		record("session/stop", 1, `{"id":"g","parent":"f",`+at+`,"pending":[{"call":`+made(1)+`,"arguments":"{\"n\": 1}","value":"1","always":{"tool":"fetch","argument":"n","values":["1"],"effect":"allow"}}],"suspended":[`+made(3)+`]}`),
	}
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		write(t, handle(), records...)
		s := open(t, handle(), handWritten)
		branch := s.Branch()
		old := branch[len(branch)-1].Data.(session.Stop)
		if len(old.Pending) != 1 || len(old.Suspended) != 1 || old.Pending[0].Entry != "" || old.Suspended[0].Entry != "" {
			t.Fatalf("the stored stop reads as %+v, want its two calls with no entry", old)
		}
		equal(t, "read", readAfter(t, handle(), handWritten, 0), branch)
		want := session.Stop{Pending: []session.Pending{old.Pending[0]}, Suspended: []session.Suspended{{Entry: "d", Call: old.Suspended[0].Call}}}
		want.Pending[0].Entry = "b"
		equal(t, "waiting", s.Waiting(), want)

		forked := fork(t, s, handle(), "g")
		equal(t, "forked", forked.Branch(), copies(branch...))
		equal(t, "fork reopened", open(t, handle(), forked.ID()).Branch(), copies(branch...))
		equal(t, "waiting in the fork", open(t, handle(), forked.ID()).Waiting(), want)
		again := fork(t, open(t, handle(), forked.ID()), handle(), "g")
		equal(t, "waiting in a fork of the fork", open(t, handle(), again.ID()).Waiting(), want)

		before := stored(t, handle(), handWritten)
		add(t, s, s.Waiting())
		equal(t, "waiting once stored again", open(t, handle(), handWritten).Waiting(), want)
		add(t, s, outputOf("c1", "d"))
		equal(t, "waiting after an output", open(t, handle(), handWritten).Waiting(), session.Stop{Pending: want.Pending})
		add(t, s, outputOf("c1", "b"))
		equal(t, "open once both are answered", open(t, handle(), handWritten).Unanswered(), []session.OpenCall(nil))
		equal(t, "the older records", stored(t, handle(), handWritten)[:len(before)], before)
	})
}

func TestNewerRecordsGoOnFromWhatAnOlderTurnLeft(t *testing.T) {
	charge, refund := call("c1", `{"n":1}`), call("c1", `{"n":2}`)
	start := func(entry string) session.ToolStart {
		return session.ToolStart{Entry: entry, Arguments: jsontext.Value(`{"n":1}`), RunKey: "key " + entry}
	}
	stopped := []session.Data{item(charge), item(refund), item(charge), output("c1"), suspendsUnnamed(charge, refund)}
	running := []session.Data{item(charge), item(refund), item(charge), output("c1")}
	again := func(entry string, c protocol.FunctionCall) session.Stop {
		return session.Stop{Suspended: []session.Suspended{{Entry: entry, Call: c}}}
	}
	cases := map[string]struct {
		older, newer []session.Data
		want         []string
	}{
		"nothing newer":                            {stopped, nil, []string{"e1 waiting", "e2 waiting"}},
		"the first is started":                     {stopped, []session.Data{start("e1")}, []string{"e1 cut off", "e2 waiting"}},
		"the first is answered":                    {stopped, []session.Data{start("e1"), outputOf("c1", "e1")}, []string{"e2 waiting"}},
		"the second is answered":                   {stopped, []session.Data{start("e2"), outputOf("c1", "e2")}, []string{"e1 waiting"}},
		"the first is stopped at again":            {stopped, []session.Data{start("e1"), again("e1", charge), outputOf("c1", "e2")}, []string{"e1 waiting"}},
		"an output names neither":                  {stopped, []session.Data{output("c1")}, []string{"e2 waiting"}},
		"an output names neither, one is cut off":  {stopped, []session.Data{start("e2"), output("c1")}, []string{"e1 waiting"}},
		"an output names neither, none is stopped": {running, []session.Data{output("c1")}, []string{"e2 never started"}},
		"a stop names one with no older stop":      {running, []session.Data{again("e2", refund)}, []string{"e1 never started", "e2 waiting"}},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			sessions := inMemory()
			s, _ := openVersion1(t, sessions, test.older...)
			add(t, s, test.newer...)
			holds := func(held string, s *session.Session) {
				t.Helper()
				var got []string
				for _, c := range s.Unanswered() {
					got = append(got, c.Entry+" "+string(c.State))
				}
				equal(t, held, got, test.want)
			}
			holds("appended", s)
			holds("reopened", open(t, sessions, s.ID()))
			if _, stranded := unanswered(s); stranded == nil {
				branch := s.Branch()
				forked := fork(t, s, sessions, branch[len(branch)-1].ID)
				holds("forked", forked)
				holds("forked and reopened", open(t, sessions, forked.ID()))
			}
		})
	}

	s, _ := openVersion1(t, inMemory(), running...)
	_, err := s.Append(t.Context(), start("e3"))
	refused(t, "starting the call the older output answers", err, nil, "e3")
}
