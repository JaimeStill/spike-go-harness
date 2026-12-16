package session_test

import (
	"context"
	"fmt"
	"iter"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
)

func TestReadCatchesUpFromAnyPosition(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		first := add(t, s, text("a"), session.Response{Call: 1}, text("b"))
		move(t, s, first[0].ID)
		all := append(first, add(t, s, text("c"), session.Stop{})...)
		move(t, s, "")
		equal(t, "from the start", readAfter(t, handle(), s.ID(), 0), all)
		for i := range all {
			var position store.Position
			for e, err := range handle().Read(t.Context(), s.ID(), 0) {
				if err != nil {
					t.Fatal(err)
				}
				if position = e.Position; e.ID == all[i].ID {
					break
				}
			}
			rest := readAfter(t, handle(), s.ID(), position)
			if len(rest) != len(all)-i-1 || len(rest) > 0 && !reflect.DeepEqual(rest, all[i+1:]) {
				t.Errorf("after entry %d: %+v, want %+v", i, rest, all[i+1:])
			}
		}
		last := all[len(all)-1].Position
		next := add(t, s, text("d"))
		equal(t, "what came since", readAfter(t, handle(), s.ID(), last), next)
		if got := readAfter(t, handle(), s.ID(), 99); len(got) != 0 {
			t.Errorf("past the end: %+v, want nothing", got)
		}
	})
}

type recording struct {
	store.Streams
	read []store.Position
}

func (r *recording) Read(ctx context.Context, stream string, after store.Position) iter.Seq2[store.Stored, error] {
	return func(yield func(store.Stored, error) bool) {
		for stored, err := range r.Streams.Read(ctx, stream, after) {
			r.read = append(r.read, stored.Position)
			if !yield(stored, err) {
				return
			}
		}
	}
}

func TestReadCostsOnlyWhatItMissed(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		s := create(t, handle())
		add(t, s, text("a"), text("b"))
		add(t, s, text("c"), text("d"))
		for after, want := range map[store.Position][]store.Position{
			0: {1, 2, 3, 4, 5},
			1: {1, 2, 3, 4, 5},
			4: {1, 5},
			5: {1},
			9: {1},
		} {
			streams := &recording{Streams: handle().Streams}
			readAfter(t, session.Sessions{Streams: streams}, s.ID(), after)
			equal(t, fmt.Sprintf("positions read after %d", after), streams.read, want)
		}
	})
}

func TestReadIsLazyAndCanBeRangedAgain(t *testing.T) {
	sessions := inMemory()
	s := create(t, sessions)
	entries := sessions.Read(t.Context(), s.ID(), 0)
	for want := range 3 {
		n := 0
		for _, err := range entries {
			if err != nil {
				t.Fatal(err)
			}
			n++
		}
		if n != want {
			t.Errorf("a range yielded %d entries, want %d", n, want)
		}
		add(t, s, text("a"))
	}
}

func TestASessionTheStoreDoesNotHold(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		create(t, handle())
		for id, want := range map[string]error{
			handWritten:                              store.ErrNotFound,
			"":                                       store.ErrInvalidName,
			"a":                                      store.ErrInvalidName,
			"../rules/user":                          store.ErrInvalidName,
			handWritten + "/":                        store.ErrInvalidName,
			strings.ToUpper(handWritten):             store.ErrInvalidName,
			"{" + handWritten + "}":                  store.ErrInvalidName,
			"urn:uuid:" + handWritten:                store.ErrInvalidName,
			strings.ReplaceAll(handWritten, "-", ""): store.ErrInvalidName,
		} {
			opened, err := handle().Open(t.Context(), id)
			refused(t, fmt.Sprintf("Open(%q)", id), err, want)
			if opened != nil {
				t.Errorf("Open(%q) returned a session beside its error", id)
			}
			for _, after := range []store.Position{0, 5} {
				_, err := collect(t, handle(), id, after)
				refused(t, fmt.Sprintf("Read(%q, %d)", id, after), err, want)
			}
		}
	})
}

const (
	entryA = `{"id":"a","time":"2026-07-01T12:00:00Z","item":{"type":"message","role":"user","content":[{"type":"input_text","text":"a"}]}}`
	entryB = `{"id":"b","parent":"a","time":"2026-07-01T17:30:00.5+05:30","call":2,"model":"m","usage":{"input_tokens":1},"took_ns":1500000000}`
)

func TestHandWrittenRecords(t *testing.T) {
	sessions := inMemory()
	write(t, sessions,
		record("session/header", 1, `{}`),
		record("session/item", 1, entryA),
		record("session/response", 1, entryB),
		record("session/move", 1, `{"entry":"a"}`),
	)
	a := session.Entry{ID: "a", Position: 2, Time: time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC), Data: text("a")}
	entries := readAfter(t, sessions, handWritten, 0)
	if len(entries) != 2 {
		t.Fatalf("read %d entries, want 2", len(entries))
	}
	equal(t, "branch", open(t, sessions, handWritten).Branch(), []session.Entry{a})
	equal(t, "a", entries[0], a)
	response := session.Response{Call: 2, Model: "m", Took: 1500 * time.Millisecond}
	response.Usage.InputTokens = 1
	want := session.Entry{ID: "b", Parent: "a", Position: 3, Time: time.Date(2026, 7, 1, 12, 0, 0, 5e8, time.UTC), Data: response}
	if entries[1] != want {
		t.Errorf("b = %+v, want %+v", entries[1], want)
	}
}

func TestAnUnreadableSession(t *testing.T) {
	entry := func(rest string) string { return `{"id":"b","parent":"a","time":"2026-07-01T12:00:00Z",` + rest + `}` }
	itemOf := func(i string) store.Record { return record("session/item", 1, entry(`"item":`+i)) }
	stop := func(rest string) store.Record { return record("session/stop", 1, entry(rest)) }
	start := func(version int, rest string) store.Record { return record("session/tool_start", version, entry(rest)) }
	const (
		aCall    = `{"type":"function_call","call_id":"c","name":"n","arguments":""}`
		anOutput = `{"type":"function_call_output","call_id":"c","output":""}`
	)
	blobsOf := func(version int, blobs string) store.Record {
		return record("session/item", version, entry(`"item":{"type":"message","role":"user","content":[{"type":"input_text","text":"t"},{"type":"input_image","image_url":""},{"type":"go-ai:input_audio","format":"wav"}]},"blobs":`+blobs))
	}
	artifactsOf := func(version int, item, artifacts string) store.Record {
		return record("session/item", version, entry(`"item":`+item+`,"artifacts":`+artifacts))
	}
	checkpoint := func(version int, rest string) store.Record {
		return record("session/checkpoint", version, entry(rest))
	}
	onlyOpen := map[string]bool{"a repeated id": true, "an unknown parent": true, "its own parent": true, "a move to an unknown entry": true, "a start of a message": true, "a stop at a message": true, "an output of a message": true, "a clearing of a message": true, "a checkpoint at the first item": true, "a checkpoint at no entry held": true, "a pin at no entry held": true}
	cases := map[string]struct {
		record store.Record
		says   string
	}{
		"an unknown kind":                   {record("session/budget", 1, `{}`), `unknown kind "session/budget"`},
		"a newer item":                      {record("session/item", 7, strings.Replace(entryA, `"a"`, `"b"`, 1)), "version 7"},
		"a version 4 item given as input":   {record("session/item", 4, entry(`"item":{"type":"message","role":"user"},"input":true`)), "input"},
		"a version 5 output with a role":    {artifactsOf(5, anOutput, `[{"name":"a","type":"text/plain","size":1}],"saved_by":"user"`), "saved_by"},
		"an output saved by another role":   {artifactsOf(6, anOutput, `[{"name":"a","type":"text/plain","size":1}],"saved_by":"system"`), `the role "system"`},
		"a role on an output alone":         {record("session/item", 6, entry(`"item":`+anOutput+`,"saved_by":"user"`)), "with no artifacts"},
		"a role on a message":               {record("session/item", 6, entry(`"item":{"type":"message","role":"user"},"saved_by":"user"`)), "with no artifacts"},
		"an older item given as input":      {record("session/item", 5, entry(`"item":`+anOutput+`,"older":true,"input":true`)), "older"},
		"a version 3 output to keep":        {record("session/item", 3, entry(`"item":`+anOutput+`,"keep_output":true`)), "keep_output"},
		"a message to keep":                 {record("session/item", 4, entry(`"item":{"type":"message","role":"user"},"keep_output":true`)), "isn't a function call output"},
		"an older output to keep":           {record("session/item", 4, entry(`"item":`+anOutput+`,"older":true,"keep_output":true`)), "older"},
		"a version 2 item with blobs":       {blobsOf(2, `[{"part":1,"type":"image/png","size":1}]`), "blobs"},
		"a blob of no part":                 {blobsOf(3, `[{"part":3,"type":"image/png","size":1}]`), "blob 1"},
		"a blob of a part before":           {blobsOf(3, `[{"part":2,"type":"audio/wav","size":1},{"part":1,"type":"image/png","size":1}]`), "blob 2"},
		"a blob of a text":                  {blobsOf(3, `[{"part":0,"type":"image/png","size":1}]`), "part 0"},
		"a blob of no type":                 {blobsOf(3, `[{"part":1,"size":1}]`), "type"},
		"a blob of a negative size":         {blobsOf(3, `[{"part":1,"type":"image/png","size":-1}]`), "size -1"},
		"an unknown member of a blob":       {blobsOf(3, `[{"part":1,"type":"image/png","size":1,"until":1}]`), "until"},
		"an older output with answers":      {record("session/item", 3, entry(`"item":`+anOutput+`,"answers":"a","older":true`)), "older"},
		"a version 2 item with artifacts":   {artifactsOf(2, anOutput, `[{"name":"a","type":"text/plain","size":1}]`), "artifacts"},
		"a message with artifacts":          {artifactsOf(3, `{"type":"message","role":"user"}`, `[{"name":"a","type":"text/plain","size":1}]`), "isn't a function call output"},
		"an artifact of no name":            {artifactsOf(3, anOutput, `[{"name":"a","type":"text/plain","size":1},{"type":"text/plain","size":1}]`), "artifact 2"},
		"an artifact of no type":            {artifactsOf(3, anOutput, `[{"name":"a","size":1}]`), "media type"},
		"an artifact of a negative size":    {artifactsOf(3, anOutput, `[{"name":"a","type":"text/plain","size":-1}]`), "size -1"},
		"an unknown member of an artifact":  {artifactsOf(3, anOutput, `[{"name":"a","type":"text/plain","size":1,"until":1}]`), "until"},
		"an older output with artifacts":    {artifactsOf(3, anOutput, `[{"name":"a","type":"text/plain","size":1}],"older":true`), "older"},
		"a newer response":                  {record("session/response", 2, entryB), "version 2"},
		"a newer stop":                      {record("session/stop", 3, entry(`"pending":[]`)), "version 3"},
		"an older item with answers":        {record("session/item", 1, entry(`"item":`+anOutput+`,"answers":"a"`)), "answers"},
		"an older stop with an entry":       {stop(`"pending":[{"entry":"a","call":` + aCall + `}]`), "entry"},
		"a stop at a call alone":            {record("session/stop", 2, entry(`"suspended":[`+aCall+`]`)), "/suspended/0"},
		"a stop with an unknown member":     {record("session/stop", 2, entry(`"suspended":[{"entry":"a","call":`+aCall+`,"until":1}]`)), "until"},
		"a stop that names no entry":        {record("session/stop", 2, entry(`"pending":[{"call":`+aCall+`}]`)), "names no entry"},
		"a stop that lists a call twice":    {record("session/stop", 2, entry(`"pending":[{"entry":"a","call":`+aCall+`}],"suspended":[{"entry":"a","call":`+aCall+`}]`)), `"a" twice`},
		"a message that answers a call":     {record("session/item", 2, entry(`"item":{"type":"message","role":"user"},"answers":"a"`)), "isn't a function call output"},
		"a stop at a message":               {record("session/stop", 2, entry(`"pending":[{"entry":"a","call":`+aCall+`}]`)), `entry "a"`},
		"an output of a message":            {record("session/item", 2, entry(`"item":`+anOutput+`,"answers":"a"`)), `entry "a"`},
		"a newer move":                      {record("session/move", 2, `{"entry":"a"}`), "version 2"},
		"a newer begin":                     {record("session/begin", 2, entry(`"until":1`)), "version 2"},
		"a newer end":                       {record("session/end", 2, entry(`"outcome":"failed"`)), "version 2"},
		"a newer start":                     {start(2, `"entry":"a","arguments":"{}","run_key":"k"`), "version 2"},
		"an unknown member of a begin":      {record("session/begin", 1, entry(`"until":1`)), "until"},
		"an unknown member of an end":       {record("session/end", 1, entry(`"outcome":"failed","until":1`)), "until"},
		"an unknown member of a start":      {start(1, `"entry":"a","arguments":"{}","run_key":"k","until":1`), "until"},
		"an end of an unknown outcome":      {record("session/end", 1, entry(`"outcome":"paused"`)), `"paused"`},
		"a start that names no entry":       {start(1, `"arguments":"{}","run_key":"k"`), "names no entry"},
		"a start with no object":            {start(1, `"entry":"a","arguments":"[]","run_key":"k"`), "JSON object"},
		"a start with no run key":           {start(1, `"entry":"a","arguments":"{}"`), "no run key"},
		"a start of a message":              {start(1, `"entry":"a","arguments":"{}","run_key":"k"`), `entry "a"`},
		"a newer clearing":                  {record("session/clearing", 2, entry(`"outputs":["a"]`)), "version 2"},
		"an unknown member of a clearing":   {record("session/clearing", 1, entry(`"outputs":["a"],"until":1`)), "until"},
		"a clearing of nothing":             {record("session/clearing", 1, entry(`"outputs":[]`)), "names no output"},
		"a clearing that names one twice":   {record("session/clearing", 1, entry(`"outputs":["a","a"]`)), `entry "a"`},
		"a clearing that names no entry":    {record("session/clearing", 1, entry(`"outputs":[""]`)), `entry ""`},
		"a clearing of a message":           {record("session/clearing", 1, entry(`"outputs":["a"]`)), `entry "a"`},
		"a newer checkpoint":                {checkpoint(2, `"summary":"s","first":"a","before":1,"after":1`), "version 2"},
		"an unknown member of a checkpoint": {checkpoint(1, `"summary":"s","first":"a","before":1,"after":1,"until":1`), "until"},
		"a checkpoint with no summary":      {checkpoint(1, `"first":"a","before":1,"after":1`), "no summary"},
		"a checkpoint that names no entry":  {checkpoint(1, `"summary":"s","before":1,"after":1`), "names no first entry"},
		"a checkpoint below zero":           {checkpoint(1, `"summary":"s","first":"a","before":-1,"after":1`), "-1 tokens"},
		"a checkpoint of a file of no path": {checkpoint(1, `"summary":"s","first":"a","files":[""],"before":1,"after":1`), "no path"},
		"a checkpoint at the first item":    {checkpoint(1, `"summary":"s","first":"a","before":1,"after":1`), `entry "a"`},
		"a checkpoint at no entry held":     {checkpoint(1, `"summary":"s","first":"z","before":1,"after":1`), `entry "z"`},
		"a newer pin":                       {record("session/pin", 3, entry(`"entry":"a"`)), "version 3"},
		"an older pin with a key":           {record("session/pin", 1, entry(`"entry":"a","key":"k"`)), "key"},
		"an older pin with a version":       {record("session/pin", 1, entry(`"entry":"a","version":"1"`)), "version"},
		"a pin with a version and no key":   {record("session/pin", 2, entry(`"entry":"a","version":"1"`)), "no key"},
		"an unknown member of a pin":        {record("session/pin", 2, entry(`"entry":"a","until":1`)), "until"},
		"a pin that names no entry":         {record("session/pin", 2, entry(`"entry":""`)), "names no entry"},
		"a pin at no entry held":            {record("session/pin", 1, entry(`"entry":"z"`)), `entry "z"`},
		"a second header":                   {record("session/header", 1, `{}`), "second header"},
		"a repeated id":                     {record("session/item", 1, entryA), `the id "a"`},
		"an entry with no id":               {record("session/response", 1, strings.Replace(entryB, `"b"`, `""`, 1)), "no id"},
		"an entry with no time":             {record("session/stop", 1, `{"id":"b","parent":"a"}`), "no time"},
		"an unknown parent":                 {record("session/response", 1, strings.Replace(entryB, `"a"`, `"z"`, 1)), `the parent "z"`},
		"its own parent":                    {record("session/response", 1, strings.Replace(entryB, `"a"`, `"b"`, 1)), `the parent "b"`},
		"a move to an unknown entry":        {record("session/move", 1, `{"entry":"z"}`), `"z"`},
		"a move that names no entry":        {record("session/move", 1, `{}`), "no entry"},
		"a payload that is no object":       {record("session/item", 1, `null`), "want an object"},
		"an unknown member of an entry":     {record("session/response", 1, strings.Replace(entryB, `"call"`, `"until"`, 1)), "until"},
		"an unknown member of a move":       {record("session/move", 1, `{"entry":"a","until":1}`), "until"},
		"an unknown member of a stop":       {stop(`"until":1`), "until"},
		"an unknown member of a pending":    {stop(`"pending":[{"call":` + aCall + `,"until":1}]`), "until"},
		"an unknown member of a rule":       {stop(`"pending":[{"call":` + aCall + `,"always":{"until":1}}]`), "until"},
		"a pending call of another type":    {stop(`"pending":[{"call":{"type":"message"}}]`), `"message"`},
		"a pending with no call":            {stop(`"pending":[{}]`), "pending call 1"},
		"a suspended call of no type":       {stop(`"suspended":[{}]`), "suspended call 1"},
		"no item":                           {record("session/item", 1, entry(`"item":null`)), "an item"},
		"an unknown item type":              {itemOf(`{"type":"file_search_call"}`), `"file_search_call"`},
		"an unknown member, message":        {itemOf(`{"type":"message","role":"user","until":1}`), "until"},
		"an unknown member, call":           {itemOf(`{"type":"function_call","until":1}`), "until"},
		"an unknown member, output":         {itemOf(`{"type":"function_call_output","output":"","until":1}`), "until"},
		"an unknown member, reasoning":      {itemOf(`{"type":"reasoning","until":1}`), "until"},
		"an output of neither form":         {itemOf(`{"type":"function_call_output","output":{}}`), "neither"},
		"an unknown part type":              {itemOf(`{"type":"message","content":[{"type":"input_file"}]}`), `"input_file"`},
		"an unknown part, output":           {itemOf(`{"type":"function_call_output","output":[{"type":"input_file"}]}`), `"input_file"`},
		"an unknown member of a part":       {itemOf(`{"type":"message","content":[{"type":"output_text","text":"","annotations":[]}]}`), "annotations"},
		"a summary of another type":         {itemOf(`{"type":"reasoning","summary":[{"type":"reasoning_text","text":""}]}`), "summary part 1"},
		"reasoning of another type":         {itemOf(`{"type":"reasoning","content":[{"type":"output_text","text":""}]}`), "content part 1"},
		"audio that isn't base64":           {itemOf(`{"type":"message","content":[{"type":"go-ai:input_audio","data":"*"}]}`), "base64"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			sessions := inMemory()
			write(t, sessions, record("session/header", 1, `{}`), record("session/item", 1, entryA), c.record)
			opened, err := sessions.Open(t.Context(), handWritten)
			refused(t, "Open", err, nil, handWritten, "position 3", c.says)
			if opened != nil {
				t.Error("Open returned a session beside its error")
			}
			for after, want := range []int{1, 1, 0} {
				got, err := collect(t, sessions, handWritten, store.Position(after))
				if onlyOpen[name] {
					if err != nil {
						t.Errorf("Read after %d = %v, want only Open to find the fault", after, err)
					}
					continue
				}
				refused(t, "Read", err, nil, handWritten, "position 3", c.says)
				if len(got) != want {
					t.Errorf("Read after %d yielded %d entries before the error, want %d", after, len(got), want)
				}
			}
			if got := readAfter(t, sessions, handWritten, 3); len(got) != 0 {
				t.Errorf("Read after the fault = %+v, want nothing", got)
			}
		})
	}
	for name, c := range map[string]struct {
		record store.Record
		says   string
	}{
		"no header":                     {record("session/item", 1, entryA), "not a header"},
		"a move in place of the header": {record("session/move", 1, `{"entry":""}`), "not a header"},
		"a newer header":                {record("session/header", 2, `{}`), "version 2"},
		"an unknown member of a header": {record("session/header", 1, `{"until":1}`), "until"},
		"an unknown member of a fork":   {record("session/header", 1, `{"fork":{"session":"`+handWritten+`","copied":0,"until":1}}`), "until"},
		"a fork of no session":          {record("session/header", 1, `{"fork":{"copied":0}}`), "a fork's session"},
		"a fork with a negative count":  {record("session/header", 1, `{"fork":{"session":"`+handWritten+`","entry":"a","copied":-1}}`), "-1 copied"},
		"a fork that copied no entry":   {record("session/header", 1, `{"fork":{"session":"`+handWritten+`","entry":"a","copied":0}}`), "0 copied"},
		"a child with a top-level id":   {record("session/header", 1, `{"child":{"call":"c"}}`), "disagree"},
		"a child that names no call":    {record("session/header", 1, `{"child":{}}`), "names no call"},
		"a fork that is a child":        {record("session/header", 1, `{"fork":{"session":"`+handWritten+`","copied":0},"child":{"call":"c"}}`), "both"},
	} {
		t.Run(name, func(t *testing.T) {
			sessions := inMemory()
			write(t, sessions, c.record)
			_, err := sessions.Open(t.Context(), handWritten)
			refused(t, "Open", err, nil, "position 1", c.says)
			for _, after := range []store.Position{0, 1} {
				_, err = collect(t, sessions, handWritten, after)
				refused(t, "Read", err, nil, "position 1", c.says)
			}
		})
	}
}

func TestADoneContext(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		sessions := handle()
		s := create(t, sessions)
		before := add(t, s, text("a"))
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := sessions.Create(ctx)
		refused(t, "Create", err, context.Canceled)
		_, err = sessions.Open(ctx, s.ID())
		refused(t, "Open", err, context.Canceled)
		for _, err := range sessions.Read(ctx, s.ID(), 0) {
			refused(t, "Read", err, context.Canceled)
		}
		_, err = s.Append(ctx, text("b"))
		refused(t, "Append", err, context.Canceled)
		refused(t, "Move", s.Move(ctx, ""), context.Canceled)
		_, err = s.Fork(ctx, sessions, "")
		refused(t, "Fork", err, context.Canceled)
		_, err = s.Child(ctx, "c1")
		refused(t, "Child", err, context.Canceled)
		for _, err := range sessions.List(ctx, "") {
			refused(t, "List", err, context.Canceled)
		}
		refused(t, "Delete", sessions.Delete(ctx, s.ID()), context.Canceled)
		equal(t, "held", s.Branch(), before)
		equal(t, "stored", readAfter(t, sessions, s.ID(), 0), before)
	})
}

func TestSessionsPanicsWithoutStreams(t *testing.T) {
	for method, call := range map[string]func(session.Sessions){
		"Create": func(s session.Sessions) { _, _ = s.Create(t.Context()) },
		"Open":   func(s session.Sessions) { _, _ = s.Open(t.Context(), handWritten) },
		"Read":   func(s session.Sessions) { s.Read(t.Context(), handWritten, 0) },
		"Origin": func(s session.Sessions) { _, _ = s.Origin(t.Context(), handWritten) },
		"List":   func(s session.Sessions) { s.List(t.Context(), "") },
		"Delete": func(s session.Sessions) { _ = s.Delete(t.Context(), handWritten) },
	} {
		t.Run(method, func(t *testing.T) {
			want := "session: Sessions." + method + " requires Streams"
			defer func() {
				if got := recover(); got != want {
					t.Errorf("panic = %v, want %q", got, want)
				}
			}()
			call(session.Sessions{})
		})
	}
}

func TestAMessageOfAnEarlierVersionIsReadAsNoAnswersInput(t *testing.T) {
	sessions := inMemory()
	write(t, sessions, record("session/header", 1, `{}`),
		record("session/item", 4, `{"id":"a","time":"2026-07-01T12:00:00Z","item":{"type":"message","role":"user","content":[{"type":"input_text","text":"old"}]}}`),
		record("session/item", 5, `{"id":"b","parent":"a","time":"2026-07-01T12:00:00Z","item":{"type":"message","role":"user","content":[{"type":"input_text","text":"new"}]},"input":true}`))
	given := text("new")
	given.Input = true
	branch := open(t, sessions, handWritten).Branch()
	equal(t, "the messages", []session.Data{branch[0].Data, branch[1].Data}, []session.Data{text("old"), given})
}
