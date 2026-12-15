package session_test

import (
	"encoding/json/jsontext"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
)

var (
	itemTypes = []reflect.Type{
		reflect.TypeFor[protocol.Message](),
		reflect.TypeFor[protocol.FunctionCall](),
		reflect.TypeFor[protocol.FunctionCallOutput](),
		reflect.TypeFor[protocol.Reasoning](),
	}
	partTypes = []reflect.Type{
		reflect.TypeFor[protocol.InputText](),
		reflect.TypeFor[protocol.InputImage](),
		reflect.TypeFor[protocol.InputAudio](),
		reflect.TypeFor[protocol.OutputText](),
		reflect.TypeFor[protocol.Refusal](),
		reflect.TypeFor[protocol.ReasoningText](),
	}
)

func TestEveryGoAITypeIsTested(t *testing.T) {
	for union, tested := range map[reflect.Type][]reflect.Type{
		reflect.TypeFor[protocol.Item]():        itemTypes,
		reflect.TypeFor[protocol.ContentPart](): partTypes,
	} {
		want := declaring(t, union.Method(0).Name)
		var got []string
		for _, typ := range tested {
			got = append(got, typ.Name())
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("go-ai's %s types are %q, and the tests cover %q: teach session's codec and Clone the difference", union.Name(), want, got)
		}
	}
}

func declaring(t *testing.T, method string) []string {
	t.Helper()
	pkg, err := build.Import("github.com/standards-lab/go-ai/protocol", ".", build.FindOnly)
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(pkg.Dir, "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("found %d files in %q, %v", len(files), pkg.Dir, err)
	}
	types := map[string]bool{}
	for _, name := range files {
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			f, ok := d.(*ast.FuncDecl)
			if !ok || f.Recv == nil || f.Name.Name != method || f.Type.Params.NumFields()+f.Type.Results.NumFields() > 0 {
				continue
			}
			types[strings.TrimPrefix(fmt.Sprint(f.Recv.List[0].Type), "&")] = true
		}
	}
	return slices.Sorted(maps.Keys(types))
}

type filler struct{ n int }

func (f *filler) fill(t *testing.T, v reflect.Value) {
	t.Helper()
	f.n++
	switch {
	case v.Type() == reflect.TypeFor[jsontext.Value]():
		v.SetBytes(fmt.Appendf(nil, `{ "n":  %d.0 }`, f.n))
	case v.Type() == reflect.TypeFor[[]protocol.ContentPart]():
		for _, typ := range partTypes {
			part := reflect.New(typ).Elem()
			f.fill(t, part)
			v.Set(reflect.Append(v, part))
		}
	case v.Kind() == reflect.String:
		v.SetString(fmt.Sprintf("%d <é>\x00\u2028\"", f.n))
	case v.CanInt():
		v.SetInt(1<<60 + int64(f.n))
	case v.Kind() == reflect.Uint8:
		v.SetUint(uint64(250 + f.n%6))
	case v.Kind() == reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 2, 2))
		for i := range v.Len() {
			f.fill(t, v.Index(i))
		}
	case v.Kind() == reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		f.fill(t, v.Elem())
	case v.Kind() == reflect.Struct:
		for _, field := range v.Fields() {
			f.fill(t, field)
		}
	default:
		t.Fatalf("no way to fill a %s: teach the test and session's codec and Clone the type", v.Type())
	}
}

func filled(t *testing.T, typ reflect.Type) any {
	t.Helper()
	v := reflect.New(typ).Elem()
	new(filler).fill(t, v)
	return v.Interface()
}

func filledData(t *testing.T) map[string]session.Data {
	t.Helper()
	all := map[string]session.Data{
		"Response": filled(t, reflect.TypeFor[session.Response]()).(session.Data),
		"Usage":    filled(t, reflect.TypeFor[session.Usage]()).(session.Data),
		"Begin":    session.Begin{},
		"End":      session.End{Outcome: session.Failed},
	}
	for _, typ := range itemTypes {
		value := filled(t, typ)
		if out, ok := value.(protocol.FunctionCallOutput); ok {
			parts := out
			parts.Output = ""
			all["FunctionCallOutput with parts"] = item(parts)
			out.OutputParts = nil
			value = out
		}
		all[typ.Name()] = item(value.(protocol.Item))
	}
	return all
}

func TestEveryFieldSurvivesStorage(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		all := filledData(t)
		all["Stop"] = filled(t, reflect.TypeFor[session.Stop]()).(session.Data)
		named := all["FunctionCallOutput"].(session.Item)
		named.Answers = "its call"
		all["FunctionCallOutput that names its call"] = named
		given := all["Message"].(session.Item)
		given.Input = true
		all["Message given as input"] = given
		all["Clearing"] = filled(t, reflect.TypeFor[session.Clearing]()).(session.Data)
		all["Checkpoint"] = filled(t, reflect.TypeFor[session.Checkpoint]()).(session.Data)
		all["Pin"] = session.Pin{}
		all["Pin with a key"] = session.Pin{Key: "kéy", Version: "v é"}
		for name, data := range all {
			t.Run(name, func(t *testing.T) { survives(t, handle, data) })
		}
	})
}

func survives(t *testing.T, handle func() session.Sessions, data session.Data) {
	t.Helper()
	s := create(t, handle())
	data = calledFor(t, s, data)
	before := s.Branch()
	added := add(t, s, data)
	equal(t, "appended", added[0].Data, keptApart(data))
	equal(t, "its parts", wholeData(t, s, added[0]), data)
	all := append(before, added...)
	equal(t, "held", s.Branch(), all)
	equal(t, "reopened", open(t, handle(), s.ID()).Branch(), all)
	equal(t, "read", readAfter(t, handle(), s.ID(), 0), all)
}

func calledFor(t *testing.T, s *session.Session, data session.Data) session.Data {
	t.Helper()
	switch data := data.(type) {
	case session.Item:
		if data.Answers != "" {
			c := call(data.Item.(protocol.FunctionCallOutput).CallID, "{}")
			data.Answers = add(t, s, item(c))[0].ID
		}
		return data
	case session.Stop:
		data.Pending, data.Suspended = slices.Clone(data.Pending), slices.Clone(data.Suspended)
		for i, p := range data.Pending {
			data.Pending[i].Entry = add(t, s, item(p.Call))[0].ID
		}
		for i, c := range data.Suspended {
			data.Suspended[i].Entry = add(t, s, item(c.Call))[0].ID
		}
		return data
	case session.Clearing:
		data.Outputs = slices.Clone(data.Outputs)
		for i, id := range data.Outputs {
			data.Outputs[i] = add(t, s, output(id))[0].ID
		}
		return data
	case session.Pin:
		data.Entry = add(t, s, text("a"))[0].ID
		return data
	case session.Checkpoint:
		data.First = add(t, s, text("a"), text("b"))[1].ID
		return data
	}
	return data
}

func TestEmptyAndAbsentSurviveStorage(t *testing.T) {
	none, noParts := []protocol.ContentPart(nil), []protocol.ContentPart{}
	cases := map[string]session.Data{
		"message, zero":                 item(protocol.Message{}),
		"message, empty content":        item(protocol.Message{Content: noParts}),
		"message, empty parts":          item(protocol.Message{Content: []protocol.ContentPart{protocol.InputText{}, protocol.InputImage{}, protocol.InputAudio{}, protocol.InputAudio{Data: []byte{}}, protocol.OutputText{}, protocol.Refusal{}, protocol.ReasoningText{}}}),
		"call, zero":                    item(protocol.FunctionCall{}),
		"output, empty string":          item(protocol.FunctionCallOutput{OutputParts: none}),
		"output, no parts":              item(protocol.FunctionCallOutput{OutputParts: noParts}),
		"output, an empty part":         item(protocol.FunctionCallOutput{OutputParts: []protocol.ContentPart{protocol.InputText{}}}),
		"output, text like an array":    item(protocol.FunctionCallOutput{Output: `[{"type":"input_text","text":"a"}]`}),
		"reasoning, zero":               item(protocol.Reasoning{}),
		"reasoning, empty lists":        item(protocol.Reasoning{Content: []protocol.ReasoningText{}, Summary: []protocol.SummaryText{}}),
		"reasoning, empty parts":        item(protocol.Reasoning{Content: []protocol.ReasoningText{{}}, Summary: []protocol.SummaryText{{}}}),
		"response, zero":                session.Response{},
		"usage, zero":                   session.Usage{},
		"stop, zero":                    session.Stop{},
		"stop, empty lists":             session.Stop{Pending: []session.Pending{}, Suspended: []session.Suspended{}},
		"stop, zero calls":              session.Stop{Pending: []session.Pending{{}}, Suspended: []session.Suspended{{}}},
		"pending, a rule on every call": session.Stop{Pending: []session.Pending{{Always: &policy.Rule{Tool: "fetch", Effect: policy.Allow}}}},
		"pending, a rule with no value": session.Stop{Pending: []session.Pending{{Always: &policy.Rule{Values: []string{}}}}},
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			s := inMemory()
			survives(t, func() session.Sessions { return s }, data)
		})
	}
}

func TestArgumentsKeepTheirBytes(t *testing.T) {
	onEachBackend(t, func(t *testing.T, handle func() session.Sessions) {
		for _, arguments := range []string{
			``, ` `, `null`, `[1, 2]`, `"{\"a\":"`, `{"a":`, `{ "b" : 1.0e2,  "a":"\u00e9", "a":12345678901234567890.10 }` + "\n",
		} {
			c := call("c1", arguments)
			survives(t, handle, item(c))
			survives(t, handle, session.Stop{Suspended: []session.Suspended{{Call: c}}, Pending: []session.Pending{{Call: c, Arguments: jsontext.Value(`{ "b" : 1.0e2 }`)}}})
		}
	})
}

func TestItemsAreStoredInOpenResponsesShape(t *testing.T) {
	cases := map[string]struct {
		item  protocol.Item
		want  string
		blobs string
	}{
		"message": {
			protocol.Message{ID: "m1", Status: "completed", Role: "assistant", Content: []protocol.ContentPart{
				protocol.OutputText{Text: "a"}, protocol.Refusal{Refusal: "b"}, protocol.InputText{Text: "c"},
				protocol.InputImage{ImageURL: "d", Detail: "low"}, protocol.InputAudio{Data: []byte{1, 2, 255}, Format: "wav"},
				protocol.ReasoningText{Text: "e"}, protocol.InputImage{ImageURL: "data:image/png;base64,AQL/", Detail: "high"},
			}},
			`{"type":"message","id":"m1","status":"completed","role":"assistant","content":[
				{"type":"output_text","text":"a"},{"type":"refusal","refusal":"b"},{"type":"input_text","text":"c"},
				{"type":"input_image","image_url":"d","detail":"low"},{"type":"go-ai:input_audio","format":"wav"},
				{"type":"reasoning_text","text":"e"},{"type":"input_image","image_url":"","detail":"high"}]}`,
			`,"blobs":[{"part":4,"type":"audio/wav","size":3},{"part":6,"type":"image/png","size":3}]`,
		},
		"function call": {
			protocol.FunctionCall{ID: "f1", CallID: "c1", Name: "fetch", Arguments: `{"a": 1}`},
			`{"type":"function_call","id":"f1","call_id":"c1","name":"fetch","arguments":"{\"a\": 1}"}`, "",
		},
		"output": {
			protocol.FunctionCallOutput{CallID: "c1", Output: "a"},
			`{"type":"function_call_output","call_id":"c1","output":"a"}`, "",
		},
		"output parts": {
			protocol.FunctionCallOutput{CallID: "c1", OutputParts: []protocol.ContentPart{protocol.InputText{Text: "a"}}},
			`{"type":"function_call_output","call_id":"c1","output":[{"type":"input_text","text":"a"}]}`, "",
		},
		"reasoning": {
			protocol.Reasoning{ID: "r1", Content: []protocol.ReasoningText{{Text: "a"}}, Summary: []protocol.SummaryText{{Text: "b"}}, EncryptedContent: "c"},
			`{"type":"reasoning","id":"r1","content":[{"type":"reasoning_text","text":"a"}],"summary":[{"type":"summary_text","text":"b"}],"encrypted_content":"c"}`, "",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := inMemory()
			e := add(t, create(t, s), item(c.item))[0]
			written := stored(t, s, streamOf(t, s))[1].Payload
			want := jsontext.Value(fmt.Sprintf(`{"id":%q,"time":%q,"item":%s%s}`, e.ID, e.Time.Format("2006-01-02T15:04:05.999999999Z07:00"), c.want, c.blobs))
			if err := written.Canonicalize(); err != nil {
				t.Fatal(err)
			}
			if err := want.Canonicalize(); err != nil {
				t.Fatal(err)
			}
			if string(written) != string(want) {
				t.Errorf("stored\n     %s\nwant %s", written, want)
			}
		})
	}
}

func streamOf(t *testing.T, s session.Sessions) string {
	t.Helper()
	for name, err := range s.Streams.List(t.Context(), "sessions/") {
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimPrefix(name, "sessions/")
	}
	t.Fatal("the store holds no session")
	return ""
}

type foreignItem struct{ protocol.Item }

type foreignPart struct{ protocol.ContentPart }

type foreignData struct{ session.Data }

func TestAppendRefusesWhatItCannotStoreWhole(t *testing.T) {
	message := func(part protocol.ContentPart) session.Data {
		return item(protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: "a"}, part}})
	}
	const utf8 = "invalid UTF-8"
	cases := map[string]struct {
		data session.Data
		says []string
	}{
		"no data":                          {nil, []string{"<nil>"}},
		"a pointer to data":                {&session.Response{}, []string{"*session.Response"}},
		"data of another type":             {foreignData{}, []string{"foreignData"}},
		"no item":                          {session.Item{}, []string{"<nil>"}},
		"a pointer to an item":             {item(&protocol.FunctionCall{}), []string{"*protocol.FunctionCall"}},
		"an item of another type":          {item(foreignItem{protocol.FunctionCall{}}), []string{"foreignItem"}},
		"no part":                          {message(nil), []string{"message", "part 2", "<nil>"}},
		"a part of another type":           {message(foreignPart{protocol.InputText{}}), []string{"part 2", "foreignPart"}},
		"an output of two forms":           {item(protocol.FunctionCallOutput{Output: "a", OutputParts: []protocol.ContentPart{protocol.InputText{Text: "a"}}}), []string{"both"}},
		"an image's URL of no type":        {message(protocol.InputImage{ImageURL: "data:;base64,AAAA"}), []string{"part 2", "media type"}},
		"an image's URL of a wrong type":   {message(protocol.InputImage{ImageURL: "data:png;base64,AAAA"}), []string{"part 2", "media type"}},
		"an image's URL not in base64":     {message(protocol.InputImage{ImageURL: "DATA:image/svg+xml,plain"}), []string{"part 2", "base64"}},
		"an image's URL of bad base64":     {message(protocol.InputImage{ImageURL: "data:image/png;base64,AAAA*"}), []string{"part 2", "base64"}},
		"another entry's blobs":            {session.Item{Item: protocol.Message{}, Blobs: []session.Blob{{Type: "image/png", Size: 1}}}, []string{"Blobs", "whole"}},
		"invalid UTF-8 in a part":          {message(protocol.InputText{Text: "\xff"}), []string{"message", "part 2", "/text", utf8}},
		"invalid UTF-8 in arguments":       {item(call("c1", "\xff")), []string{"function_call", "/arguments", utf8}},
		"invalid UTF-8 in an output":       {item(protocol.FunctionCallOutput{Output: "\xff"}), []string{"function_call_output", utf8}},
		"invalid UTF-8 in reasoning":       {item(protocol.Reasoning{EncryptedContent: "\xff"}), []string{"reasoning", "/encrypted_content", utf8}},
		"invalid UTF-8 in a model":         {session.Response{Model: "\xff"}, []string{"/model", utf8}},
		"invalid UTF-8 in a usage's model": {session.Usage{Model: "\xff"}, []string{"/model", utf8}},
		"invalid UTF-8 in a stop's call":   {session.Stop{Suspended: []session.Suspended{{Call: protocol.FunctionCall{CallID: "\xff"}}}}, []string{"suspended call 1", "/call_id", utf8}},
		"an end with no outcome":           {session.End{}, []string{`unknown outcome ""`}},
		"an end of an unknown outcome":     {session.End{Outcome: "paused"}, []string{`unknown outcome "paused"`}},
		"a start of no entry":              {session.ToolStart{Arguments: jsontext.Value(`{}`), RunKey: "k"}, []string{"names no entry"}},
		"a start of an unknown entry":      {session.ToolStart{Entry: "z", Arguments: jsontext.Value(`{}`), RunKey: "k"}, []string{`"z"`}},
		"a start with no arguments":        {session.ToolStart{Entry: "z", RunKey: "k"}, []string{"JSON object"}},
		"a start with an array":            {session.ToolStart{Entry: "z", Arguments: jsontext.Value(`[]`), RunKey: "k"}, []string{"JSON object"}},
		"a start that repeats a name":      {session.ToolStart{Entry: "z", Arguments: jsontext.Value(`{"a":1,"a":2}`), RunKey: "k"}, []string{"JSON object"}},
		"a start with no run key":          {session.ToolStart{Entry: "z", Arguments: jsontext.Value(`{}`)}, []string{"no run key"}},
		"invalid UTF-8 in a run key":       {session.ToolStart{Entry: "z", Arguments: jsontext.Value(`{}`), RunKey: "\xff"}, []string{"/run_key", utf8}},
		"a stop at a pending of no entry":  {session.Stop{Pending: []session.Pending{{}}}, []string{"pending call 1", "names no entry"}},
		"a stop at a suspended of none":    {session.Stop{Suspended: []session.Suspended{{}}}, []string{"suspended call 1", "names no entry"}},
		"a stop that names one of two":     {session.Stop{Pending: []session.Pending{{Entry: "z"}}, Suspended: []session.Suspended{{}}}, []string{"suspended call 1", "names no entry"}},
		"a stop at an unknown entry":       {session.Stop{Pending: []session.Pending{{Entry: "z"}}}, []string{"a stop", `"z"`}},
		"an output of an unknown entry":    {outputOf("c1", "z"), []string{"an output", `"z"`}},
		"a message that answers a call":    {session.Item{Item: protocol.Message{}, Answers: "z"}, []string{"isn't a function call output", `"z"`}},
		"a call that answers a call":       {session.Item{Item: protocol.FunctionCall{}, Answers: "z"}, []string{"isn't a function call output", `"z"`}},
		"invalid UTF-8 in an answers":      {outputOf("c1", "\xff"), []string{"/answers", utf8}},
		"invalid UTF-8 in a pending":       {session.Stop{Pending: []session.Pending{{Value: "\xff"}}}, []string{"/pending/0/value", utf8}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			store := inMemory()
			s := create(t, store)
			before := add(t, s, text("one"))
			got, err := s.Append(t.Context(), text("two"), c.data)
			refused(t, "Append", err, nil, append(c.says, s.ID(), "entry 2 of 2")...)
			if got != nil {
				t.Errorf("Append returned %+v beside its error", got)
			}
			equal(t, "held", s.Branch(), before)
			equal(t, "stored", readAfter(t, store, s.ID(), 0), before)
			add(t, s, text("three"))
		})
	}
}

func scramble(v reflect.Value) {
	switch v.Kind() {
	case reflect.Interface:
		if !v.IsNil() {
			inner := reflect.New(v.Elem().Type()).Elem()
			inner.Set(v.Elem())
			scramble(inner)
			if v.CanSet() {
				v.Set(reflect.Zero(v.Type()))
			}
		}
	case reflect.Pointer:
		if !v.IsNil() {
			scramble(v.Elem())
		}
	case reflect.Slice:
		for i := range v.Len() {
			scramble(v.Index(i))
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				scramble(v.Field(i))
			}
		}
	default:
		if v.CanSet() {
			v.SetZero()
		}
	}
}

func TestASessionSharesNoMemory(t *testing.T) {
	for name, data := range filledData(t) {
		t.Run(name, func(t *testing.T) {
			s := create(t, inMemory())
			called := add(t, s, item(call("c8", "{}")), item(call("c9", "{}")))
			stop := func() session.Stop {
				return session.Stop{Pending: asking(called[0]).Pending, Suspended: suspending(called[1]).Suspended}
			}
			given := []session.Data{data, stop()}
			want := []session.Data{keptApart(filledData(t)[name]), stop()}
			added := add(t, s, given...)
			last, _ := s.Last()
			returned := map[string]any{
				"given": &given, "Append's": &added, "Last's": &last, "Branch's": new(s.Branch()), "Items'": new(s.Items()), "Waiting's": new(s.Waiting()),
			}
			for what, value := range returned {
				scramble(reflect.ValueOf(value))
				var got []session.Data
				for _, e := range s.Branch()[2:] {
					got = append(got, e.Data)
				}
				equal(t, "held after changing "+what, got, want)
				equal(t, "waiting after changing "+what, s.Waiting(), stop())
			}
		})
	}
}
