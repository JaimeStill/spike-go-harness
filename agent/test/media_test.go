package agent_test

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
)

func imageNote(number int) string {
	return fmt.Sprintf("[image %d not sent: this model cannot receive images]", number)
}

func clipNote(number int) string {
	return fmt.Sprintf("[clip %d not sent: this model cannot receive audio]", number)
}

func clip(data string) protocol.InputAudio {
	return protocol.InputAudio{Data: []byte(data), Format: protocol.AudioFormatWAV}
}

func picture(mediaType string, data string) protocol.InputImage {
	return protocol.InputImage{ImageURL: protocol.DataURL(mediaType, []byte(data))}
}

func drawing(name string, parts ...protocol.ContentPart) tool.Tool {
	return tool.Tool{Name: name, Facts: tool.Facts{ReadOnly: true}, Run: func(context.Context, tool.Call) (tool.Result, error) {
		return tool.Result{Parts: slices.Clone(parts)}, nil
	}}
}

func looking(texts ...protocol.ContentPart) protocol.Message {
	return protocol.Message{Role: protocol.RoleUser, Content: texts}
}

func roles(msgs []aitest.ChatMessage) []string {
	var r []string
	for _, m := range msgs {
		r = append(r, m.Role)
	}
	return r
}

func sentImages(msgs []aitest.ChatMessage) []aitest.ChatImage {
	var images []aitest.ChatImage
	for _, m := range msgs {
		images = append(images, m.Images...)
	}
	return images
}

func withheldEvents(r record) []agent.MediaWithheld {
	var w []agent.MediaWithheld
	for _, e := range r.events {
		if e, ok := e.(agent.MediaWithheld); ok {
			w = append(w, e)
		}
	}
	return w
}

func itemEntry(t *testing.T, s *session.Session, match func(protocol.Item) bool) string {
	t.Helper()
	var ids []string
	for _, e := range s.Branch() {
		if item, ok := e.Data.(session.Item); ok && match(item.Item) {
			ids = append(ids, e.ID)
		}
	}
	if len(ids) != 1 {
		t.Fatalf("the matching entries are %q, want one", ids)
	}
	return ids[0]
}

func outputEntry(t *testing.T, s *session.Session, callID string) string {
	t.Helper()
	return itemEntry(t, s, func(item protocol.Item) bool {
		out, ok := item.(protocol.FunctionCallOutput)
		return ok && out.CallID == callID
	})
}

func messageEntry(t *testing.T, s *session.Session, text string) string {
	t.Helper()
	return itemEntry(t, s, func(item protocol.Item) bool {
		m, ok := item.(protocol.Message)
		return ok && len(m.Content) > 0 && reflect.DeepEqual(m.Content[0], protocol.InputText{Text: text})
	})
}

func TestAToolsImageIsABase64DataURLOfAnImageType(t *testing.T) {
	cases := map[string]struct {
		image protocol.InputImage
		media string
		err   string
	}{
		"png":            {image: picture("image/png", "png bytes"), media: "image/png"},
		"jpeg":           {image: picture("image/jpeg", "jpeg bytes"), media: "image/jpeg"},
		"gif":            {image: picture("image/gif", "gif bytes"), media: "image/gif"},
		"webp, detailed": {image: protocol.InputImage{ImageURL: protocol.DataURL("image/webp", []byte("webp bytes")), Detail: protocol.ImageDetailLow}, media: "image/webp"},
		"an http URL":    {image: protocol.InputImage{ImageURL: "http://example.com/a.png"}, err: "part 1 is an image that isn't a base64 data URL of image/png, image/jpeg, image/gif, or image/webp"},
		"an https URL":   {image: protocol.InputImage{ImageURL: "https://example.com/a.png"}, err: "part 1 is an image that isn't a base64 data URL"},
		"not base64":     {image: protocol.InputImage{ImageURL: "data:image/png,plain"}, err: "part 1 is an image that isn't a base64 data URL"},
		"bad base64":     {image: protocol.InputImage{ImageURL: "data:image/png;base64,***"}, err: "part 1 is an image whose data URL holds no valid base64 data"},
		"no data":        {image: protocol.InputImage{ImageURL: "data:image/png;base64,"}, err: "part 1 is an image whose data URL holds no valid base64 data"},
		"svg":            {image: picture("image/svg+xml", "<svg/>"), err: "part 1 is an image that isn't a base64 data URL"},
		"text":           {image: picture("text/plain", "words"), err: "part 1 is an image that isn't a base64 data URL"},
		"unknown detail": {image: protocol.InputImage{ImageURL: protocol.DataURL("image/png", []byte("png")), Detail: "huge"}, err: `part 1 is an image with detail "huge", not auto, low, or high`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, toolReply(t, call{"c1", "draw", ""}), textReply(t, "Done."))
			parts := []protocol.ContentPart{protocol.InputText{Text: "drawn"}, c.image}
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Images: true, Trusted: sources(drawing("draw", parts...))}
			r := answered(t, a.Run(t.Context(), hi(t)))
			if len(reqs()) != 2 {
				t.Fatalf("requests = %d, want 2", len(reqs()))
			}
			msgs := reqs()[1].Messages
			if c.err != "" {
				if msg := errorText(t, r.results[0].Output); !strings.Contains(msg, c.err) {
					t.Errorf("output = %+v, want an error naming %q", r.results[0], c.err)
				}
				if images := sentImages(msgs); len(images) != 0 || !slices.Equal(roles(msgs), []string{"user", "assistant", "tool"}) {
					t.Errorf("sent %v with images %+v, want the error output and no image", roles(msgs), images)
				}
				return
			}
			want := []protocol.FunctionCallOutput{{CallID: "c1", OutputParts: parts}}
			if !reflect.DeepEqual(r.results, want) || !reflect.DeepEqual(r.turns[0].ToolOutputs, want) {
				t.Errorf("yielded %+v, turn holds %+v, want the parts in both, %+v", r.results, r.turns[0].ToolOutputs, want)
			}
			wantImages := []aitest.ChatImage{{MediaType: c.media, Data: []byte(strings.TrimPrefix(c.media, "image/") + " bytes")}}
			if got := sentImages(msgs); !reflect.DeepEqual(got, wantImages) {
				t.Errorf("sent images %+v, want %+v", got, wantImages)
			}
		})
	}
}

func TestToolImagesAreSentInOneUserMessageAfterTheTurnsOutputs(t *testing.T) {
	client, reqs := serve(t,
		toolReply(t, call{"c1", "draw", ""}, call{"c2", "shoot", ""}),
		toolReply(t, call{"c3", "lookup", `{"q":"x"}`}),
		textReply(t, "Done."),
	)
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 3, Images: true, Trusted: sources(
		drawing("draw", protocol.InputText{Text: "a drawing"}, picture("image/png", "one")),
		drawing("shoot", picture("image/jpeg", "two"), protocol.InputText{Text: "a photo"}, picture("image/gif", "three")),
		lookup(new([]string)),
	)}
	in := hi(t)
	r := answered(t, a.Run(t.Context(), in))
	if len(reqs()) != 3 {
		t.Fatalf("requests = %d, want 3", len(reqs()))
	}
	wantImages := []aitest.ChatImage{{MediaType: "image/png", Data: []byte("one")}, {MediaType: "image/jpeg", Data: []byte("two")}, {MediaType: "image/gif", Data: []byte("three")}}
	for i, req := range reqs()[1:] {
		msgs := req.Messages
		wantRoles := []string{"user", "assistant", "tool", "tool", "user"}
		if i == 1 {
			wantRoles = append(wantRoles, "assistant", "tool")
		}
		if !slices.Equal(roles(msgs), wantRoles) {
			t.Fatalf("request %d sends %v, want %v", i+2, roles(msgs), wantRoles)
		}
		wire := wireMessages(t, req)
		if got, want := sentText(t, wire[2]), "a drawing\n[image 1: sent in a user message after the tool outputs]"; got != want {
			t.Errorf("request %d sends c1's output %q, want %q", i+2, got, want)
		}
		if got, want := sentText(t, wire[3]), "[image 1: sent in a user message after the tool outputs]\na photo\n[image 2: sent in a user message after the tool outputs]"; got != want {
			t.Errorf("request %d sends c2's output %q, want %q", i+2, got, want)
		}
		if got, want := msgs[4].Text, "Image 1 from tool draw, call c1:Image 1 from tool shoot, call c2:Image 2 from tool shoot, call c2:"; got != want {
			t.Errorf("request %d's user message says %q, want %q", i+2, got, want)
		}
		if got := sentImages(msgs); !reflect.DeepEqual(got, wantImages) || !reflect.DeepEqual(msgs[4].Images, wantImages) {
			t.Errorf("request %d sends images %+v, want %+v in its last user message", i+2, got, wantImages)
		}
	}
	stored := wholeItems(t, in.Session)
	want := []protocol.Item{
		protocol.FunctionCallOutput{CallID: "c1", OutputParts: []protocol.ContentPart{protocol.InputText{Text: "a drawing"}, picture("image/png", "one")}},
		protocol.FunctionCallOutput{CallID: "c2", OutputParts: []protocol.ContentPart{picture("image/jpeg", "two"), protocol.InputText{Text: "a photo"}, picture("image/gif", "three")}},
	}
	if !reflect.DeepEqual(stored[3:5], want) {
		t.Errorf("the session holds %+v, want the outputs' parts, %+v", stored[3:5], want)
	}
	if w := withheldEvents(r); len(w) != 0 {
		t.Errorf("yielded %+v, want no MediaWithheld for a model that takes images", w)
	}
}

func TestAfterToolDropsOrReplacesAnImage(t *testing.T) {
	cases := map[string]struct {
		replace func(out *protocol.FunctionCallOutput)
		stored  []protocol.ContentPart
		sent    string
		images  []aitest.ChatImage
	}{
		"dropped": {
			replace: func(out *protocol.FunctionCallOutput) { out.OutputParts = out.OutputParts[:1] },
			stored:  []protocol.ContentPart{protocol.InputText{Text: "drawn"}},
			sent:    "drawn",
		},
		"replaced": {
			replace: func(out *protocol.FunctionCallOutput) { out.OutputParts[1] = picture("image/webp", "redacted") },
			stored:  []protocol.ContentPart{protocol.InputText{Text: "drawn"}, picture("image/webp", "redacted")},
			sent:    "drawn\n[image 1: sent in a user message after the tool outputs]",
			images:  []aitest.ChatImage{{MediaType: "image/webp", Data: []byte("redacted")}},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, toolReply(t, call{"c1", "draw", ""}), textReply(t, "Done."))
			var seen []protocol.ContentPart
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Images: true,
				Trusted: sources(drawing("draw", protocol.InputText{Text: "drawn"}, picture("image/png", "secret"))),
				Hooks: []hook.Hooks{{AfterTool: func(_ context.Context, _ protocol.FunctionCall, out *protocol.FunctionCallOutput) error {
					seen = slices.Clone(out.OutputParts)
					c.replace(out)
					return nil
				}}},
			}
			in := hi(t)
			r := answered(t, a.Run(t.Context(), in))
			if want := []protocol.ContentPart{protocol.InputText{Text: "drawn"}, picture("image/png", "secret")}; !reflect.DeepEqual(seen, want) {
				t.Errorf("AfterTool saw %+v, want the tool's parts, %+v", seen, want)
			}
			want := protocol.FunctionCallOutput{CallID: "c1", OutputParts: c.stored}
			if stored := wholeItems(t, in.Session)[2]; !reflect.DeepEqual(stored, want) || !reflect.DeepEqual(r.results[0], want) {
				t.Errorf("stored %+v and yielded %+v, want the hook's output, %+v", stored, r.results[0], want)
			}
			wire := wireMessages(t, reqs()[1])
			if got := sentText(t, wire[2]); got != c.sent {
				t.Errorf("sent output %q, want %q", got, c.sent)
			}
			if got := sentImages(reqs()[1].Messages); !reflect.DeepEqual(got, c.images) {
				t.Errorf("sent images %+v, want %+v", got, c.images)
			}
		})
	}
}

func TestAModelThatTakesNoImagesIsSentANoteInPlaceOfEach(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c1", "draw", ""}), textReply(t, "Done."))
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 2,
		Trusted: sources(drawing("draw", picture("image/png", "one"), protocol.InputText{Text: "drawn"}, picture("image/gif", "two")))}
	in := hi(t)
	person := looking(protocol.InputText{Text: "look"}, picture("image/jpeg", "photo"), protocol.InputText{Text: "and draw"})
	in.Input = []protocol.Item{person}
	r := answered(t, a.Run(t.Context(), in))
	if len(reqs()) != 2 {
		t.Fatalf("requests = %d, want 2", len(reqs()))
	}
	for i, req := range reqs() {
		if images := sentImages(req.Messages); len(images) != 0 {
			t.Errorf("request %d sends images %+v, want none", i+1, images)
		}
		if got, want := req.Messages[1].Text, "look"+imageNote(1)+"and draw"; got != want {
			t.Errorf("request %d sends the person's message %q, want %q", i+1, got, want)
		}
	}
	msgs := reqs()[1].Messages
	if !slices.Equal(roles(msgs), []string{"user", "user", "assistant", "tool"}) {
		t.Fatalf("request 2 sends %v, want no added user message", roles(msgs))
	}
	if got, want := sentText(t, wireMessages(t, reqs()[1])[3]), imageNote(2)+"\ndrawn\n"+imageNote(3); got != want {
		t.Errorf("request 2 sends the output %q, want %q", got, want)
	}
	if stored := wholeItems(t, in.Session); !reflect.DeepEqual(stored[1], person) || len(stored[3].(protocol.FunctionCallOutput).OutputParts) != 3 {
		t.Errorf("the session holds %+v, want the images kept", stored)
	}
	if len(withheldEvents(r)) != 2 {
		t.Errorf("yielded %+v, want a MediaWithheld for each model call", withheldEvents(r))
	}
}

func TestMediaWithheldPrecedesItsModelCallsEvents(t *testing.T) {
	client, _ := serve(t,
		toolReply(t, call{"c1", "draw", ""}),
		dropped(toolReply(t, call{"c2", "lookup", `{"q":"x"}`}), 1),
		toolReply(t, call{"c2", "lookup", `{"q":"x"}`}),
		textReply(t, "Done."),
	)
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 3, MaxRepeats: 1, Trusted: sources(
		drawing("draw", picture("image/png", "one"), picture("image/png", "two")),
		lookup(new([]string)),
	)}
	in := hi(t)
	in.Input = []protocol.Item{looking(protocol.InputText{Text: "look"}, picture("image/jpeg", "photo"))}
	var calls []int
	a.Hooks = []hook.Hooks{{BeforeModel: func(_ context.Context, call int, _ *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
		calls = append(calls, call)
		return nil, nil, nil
	}}}
	r := answered(t, a.Run(t.Context(), in))
	person, drawn := messageEntry(t, in.Session, "look"), outputEntry(t, in.Session, "c1")
	want := []agent.MediaWithheld{
		{Call: 1, Entries: []agent.Withheld{{Entry: person, Images: 1}}},
		{Call: 2, Entries: []agent.Withheld{{Entry: person, Images: 1}, {Entry: drawn, Images: 2}}},
		{Call: 3, Entries: []agent.Withheld{{Entry: person, Images: 1}, {Entry: drawn, Images: 2}}},
	}
	if got := withheldEvents(r); !reflect.DeepEqual(got, want) || !slices.Equal(calls, []int{1, 2, 3}) {
		t.Errorf("yielded %+v after hooks at calls %v, want %+v, one per model call, numbered as the hooks are", got, calls, want)
	}
	var stored []string
	for i, e := range r.events {
		switch e := e.(type) {
		case agent.Appended:
			for _, s := range e.Entries {
				stored = append(stored, s.ID)
			}
		case agent.MediaWithheld:
			next, ok := r.events[i+1].(agent.ModelEvent)
			if !ok || next.Call != e.Call {
				t.Errorf("MediaWithheld for call %d is followed by %T, want that call's first ModelEvent", e.Call, r.events[i+1])
			}
			if _, ok := r.events[i-1].(agent.ModelEvent); ok {
				t.Errorf("MediaWithheld for call %d follows a ModelEvent, want it ahead of them", e.Call)
			}
			for _, w := range e.Entries {
				if !slices.Contains(stored, w.Entry) {
					t.Errorf("MediaWithheld for call %d names entry %s before its Appended", e.Call, w.Entry)
				}
			}
		}
	}
}

func TestAModelCallWithNoImagesYieldsNoMediaWithheld(t *testing.T) {
	client, _ := serve(t, toolReply(t, call{"c1", "lookup", `{"q":"x"}`}), textReply(t, "Done."))
	r := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Trusted: sources(lookup(new([]string)))}.Run(t.Context(), hi(t)))
	if w := withheldEvents(r); len(w) != 0 {
		t.Errorf("yielded %+v, want no MediaWithheld", w)
	}
}

func TestAResumedSessionsImagesAreWithheldOrSentByTheAgent(t *testing.T) {
	for _, images := range []bool{false, true} {
		name := "withheld"
		if images {
			name = "sent"
		}
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, toolReply(t, call{"c1", "draw", ""}), textReply(t, "Done."))
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Images: !images,
				Trusted: sources(drawing("draw", protocol.InputText{Text: "drawn"}, picture("image/png", "drawing"))),
				Policy:  policy.Rules{{Tool: "draw", Effect: policy.Ask}},
			}
			in := hi(t)
			in.Input = []protocol.Item{looking(protocol.InputText{Text: "look"}, picture("image/jpeg", "photo"))}
			answered(t, a.Run(t.Context(), in))
			in.Input = nil
			a.Images = images
			r := answered(t, a.Resume(t.Context(), in, approving(t, in.Session, "c1")))
			if len(reqs()) != 2 {
				t.Fatalf("requests = %d, want 2", len(reqs()))
			}
			msgs := reqs()[1].Messages
			output := sentText(t, wireMessages(t, reqs()[1])[3])
			got := withheldEvents(r)
			if !images {
				want := []agent.MediaWithheld{{Call: 1, Entries: []agent.Withheld{
					{Entry: messageEntry(t, in.Session, "look"), Images: 1}, {Entry: outputEntry(t, in.Session, "c1"), Images: 1},
				}}}
				if len(sentImages(msgs)) != 0 || msgs[1].Text != "look"+imageNote(1) || output != "drawn\n"+imageNote(2) || !reflect.DeepEqual(got, want) {
					t.Errorf("sent %+v and output %q, yielded %+v, want notes in place of the images and %+v", msgs, output, got, want)
				}
				return
			}
			wantImages := []aitest.ChatImage{{MediaType: "image/jpeg", Data: []byte("photo")}, {MediaType: "image/png", Data: []byte("drawing")}}
			if !slices.Equal(roles(msgs), []string{"user", "user", "assistant", "tool", "user"}) || !reflect.DeepEqual(sentImages(msgs), wantImages) || len(got) != 0 {
				t.Errorf("sent %v with images %+v, yielded %+v, want both images and no MediaWithheld", roles(msgs), sentImages(msgs), got)
			}
		})
	}
}

func TestAwaitWithholdsOrSendsATasksImages(t *testing.T) {
	for _, images := range []bool{false, true} {
		name := "withheld"
		if images {
			name = "sent"
		}
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "Seen."))
			shot := looking(protocol.InputText{Text: "a screenshot"}, picture("image/webp", "screen"))
			in := hi(t)
			r := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Images: images}.Await(t.Context(), in,
				starting("shot", func(context.Context) []protocol.Item { return []protocol.Item{shot} }),
			))
			if len(reqs()) != 1 {
				t.Fatalf("requests = %d, want 1", len(reqs()))
			}
			msgs, got := reqs()[0].Messages, withheldEvents(r)
			if !images {
				want := []agent.MediaWithheld{{Call: 1, Entries: []agent.Withheld{{Entry: messageEntry(t, in.Session, "a screenshot"), Images: 1}}}}
				if len(sentImages(msgs)) != 0 || msgs[1].Text != "a screenshot"+imageNote(1) || !reflect.DeepEqual(got, want) {
					t.Errorf("sent %+v, yielded %+v, want the note in place of the image and %+v", msgs, got, want)
				}
				return
			}
			if want := []aitest.ChatImage{{MediaType: "image/webp", Data: []byte("screen")}}; !reflect.DeepEqual(sentImages(msgs), want) || len(got) != 0 {
				t.Errorf("sent images %+v, yielded %+v, want %+v and no MediaWithheld", sentImages(msgs), got, want)
			}
		})
	}
}

func TestTheImagesABeforeModelHookReturnsAreMovedOrWithheld(t *testing.T) {
	items := []protocol.Item{
		protocol.FunctionCall{CallID: "h1", Name: "shoot", Arguments: `{}`},
		protocol.FunctionCallOutput{CallID: "h1", OutputParts: []protocol.ContentPart{protocol.InputText{Text: "shot"}, picture("image/png", "screen")}},
		looking(protocol.InputText{Text: "compare"}, picture("image/jpeg", "photo")),
	}
	cases := map[string]struct {
		images  bool
		roles   []string
		output  string
		message string
		sent    []aitest.ChatImage
	}{
		"moved": {
			images: true, roles: []string{"user", "assistant", "tool", "user", "user"},
			output: "shot\n[image 1: sent in a user message after the tool outputs]", message: "compare",
			sent: []aitest.ChatImage{{MediaType: "image/png", Data: []byte("screen")}, {MediaType: "image/jpeg", Data: []byte("photo")}},
		},
		"withheld": {
			roles:  []string{"user", "assistant", "tool", "user"},
			output: "shot\n" + imageNote(1), message: "compare" + imageNote(2),
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, textReply(t, "Done."))
			var seen []protocol.Item
			a := agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Images: c.images, Hooks: []hook.Hooks{
				{BeforeModel: func(context.Context, int, *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
					return items, nil, nil
				}},
				{BeforeModel: func(_ context.Context, _ int, req *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
					seen = slices.Clone(req.Input)
					return nil, nil, nil
				}},
			}}
			in := hi(t)
			r := answered(t, a.Run(t.Context(), in))
			msgs := reqs()[0].Messages
			if !slices.Equal(roles(msgs), c.roles) || len(seen) != len(c.roles) {
				t.Fatalf("sent %v, the next hook seeing %d items, want %v in both", roles(msgs), len(seen), c.roles)
			}
			if got := sentText(t, wireMessages(t, reqs()[0])[2]); got != c.output {
				t.Errorf("sent the hook's output %q, want %q", got, c.output)
			}
			if got := msgs[len(msgs)-1].Text; got != c.message {
				t.Errorf("sent the hook's message %q, want %q", got, c.message)
			}
			if got := sentImages(msgs); !reflect.DeepEqual(got, c.sent) {
				t.Errorf("sent images %+v, want %+v", got, c.sent)
			}
			if c.images && msgs[3].Text != "Image 1 from tool shoot, call h1:" {
				t.Errorf("the moved image's message says %q, want its tool and call", msgs[3].Text)
			}
			if stored := wholeItems(t, in.Session)[1:4]; !reflect.DeepEqual(stored, items) {
				t.Errorf("the session holds %+v, want the hook's items as it returned them", stored)
			}
			var want []agent.MediaWithheld
			if !c.images {
				want = []agent.MediaWithheld{{Call: 1, Entries: []agent.Withheld{
					{Entry: outputEntry(t, in.Session, "h1"), Images: 1}, {Entry: messageEntry(t, in.Session, "compare"), Images: 1},
				}}}
			}
			if got := withheldEvents(r); !reflect.DeepEqual(got, want) {
				t.Errorf("yielded %+v, want %+v", got, want)
			}
		})
	}
}

func TestAnImageAHookWritesIntoTheRequestIsSentAsWrittenToAModelThatTakesNone(t *testing.T) {
	client, reqs := serve(t, textReply(t, "Done."))
	write := func(_ context.Context, _ int, req *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
		req.Input = append(req.Input, looking(protocol.InputText{Text: "look"}, picture("image/png", "written")))
		return []protocol.Item{user("returned")}, nil, nil
	}
	in := hi(t)
	r := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Hooks: []hook.Hooks{{BeforeModel: write}}}.Run(t.Context(), in))
	if got, want := sentTexts(reqs()[0]), []string{"user: hi", "user: look", "user: returned"}; !slices.Equal(got, want) {
		t.Errorf("sent %q, want %q", got, want)
	}
	if got, want := sentImages(reqs()[0].Messages), []aitest.ChatImage{{MediaType: "image/png", Data: []byte("written")}}; !reflect.DeepEqual(got, want) {
		t.Errorf("sent images %+v, want %+v", got, want)
	}
	if got, want := texts(in.Session.Items()), []string{"hi", "returned", "Done."}; !slices.Equal(got, want) || len(withheldEvents(r)) != 0 {
		t.Errorf("the session holds %q and the answer yielded %+v, want %q and no MediaWithheld", got, withheldEvents(r), want)
	}
}

func sentClips(msgs []aitest.ChatMessage) []aitest.ChatAudio {
	var clips []aitest.ChatAudio
	for _, m := range msgs {
		clips = append(clips, m.Audio...)
	}
	return clips
}

func TestClipsAndImagesAreEachWithheldOrSentByTheAgent(t *testing.T) {
	for _, images := range []bool{false, true} {
		for _, audio := range []bool{false, true} {
			t.Run(fmt.Sprintf("images %v, audio %v", images, audio), func(t *testing.T) {
				client, reqs := serve(t, textReply(t, "Heard."))
				in := hi(t)
				message := looking(protocol.InputText{Text: "look and listen"}, clip("one"), picture("image/png", "photo"), clip("two"))
				in.Input = []protocol.Item{message}
				r := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Images: images, Audio: audio}.Run(t.Context(), in))
				var wantImages []aitest.ChatImage
				var wantClips []aitest.ChatAudio
				first, photo, second := clipNote(1), imageNote(1), clipNote(2)
				held := agent.Withheld{Entry: messageEntry(t, in.Session, "look and listen"), Images: 1, Clips: 2}
				if images {
					photo, held.Images = "", 0
					wantImages = []aitest.ChatImage{{MediaType: "image/png", Data: []byte("photo")}}
				}
				if audio {
					first, second, held.Clips = "", "", 0
					wantClips = []aitest.ChatAudio{{Format: "wav", Data: []byte("one")}, {Format: "wav", Data: []byte("two")}}
				}
				msgs := reqs()[0].Messages
				if got, want := msgs[1].Text, "look and listen"+first+photo+second; got != want {
					t.Errorf("sent the message %q, want %q", got, want)
				}
				if gotImages, gotClips := sentImages(msgs), sentClips(msgs); !reflect.DeepEqual(gotImages, wantImages) || !reflect.DeepEqual(gotClips, wantClips) {
					t.Errorf("sent images %+v and clips %+v, want %+v and %+v", gotImages, gotClips, wantImages, wantClips)
				}
				var want []agent.MediaWithheld
				if held.Images+held.Clips > 0 {
					want = []agent.MediaWithheld{{Call: 1, Entries: []agent.Withheld{held}}}
				}
				if got := withheldEvents(r); !reflect.DeepEqual(got, want) {
					t.Errorf("yielded %+v, want %+v", got, want)
				}
				if got := wholeItems(t, in.Session)[1]; !reflect.DeepEqual(got, message) {
					t.Errorf("the session holds %+v, want the message as given, %+v", got, message)
				}
			})
		}
	}
}

func TestWithheldMediaIsNumberedByItsPlaceOnTheBranch(t *testing.T) {
	client, reqs := serve(t, toolReply(t, call{"c1", "draw", ""}), textReply(t, "Done."), textReply(t, "Again."))
	in := holding(t,
		looking(protocol.InputText{Text: "first"}, picture("image/png", "one"), clip("one")),
		protocol.FunctionCall{CallID: "c0", Name: "draw", Arguments: `{}`},
		protocol.FunctionCallOutput{CallID: "c0", OutputParts: []protocol.ContentPart{protocol.InputText{Text: "drawn"}, picture("image/png", "two"), picture("image/png", "three")}},
	)
	in.Input = []protocol.Item{looking(protocol.InputText{Text: "second"}, clip("two"), picture("image/png", "four"))}
	added := []protocol.Item{
		protocol.FunctionCall{CallID: "h1", Name: "shoot", Arguments: `{}`},
		protocol.FunctionCallOutput{CallID: "h1", OutputParts: []protocol.ContentPart{picture("image/png", "five")}},
		looking(protocol.InputText{Text: "third"}, picture("image/png", "six"), clip("three")),
	}
	var seen []protocol.Item
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 2,
		Trusted: sources(drawing("draw", picture("image/png", "seven"))),
		Hooks: []hook.Hooks{
			{BeforeModel: func(_ context.Context, call int, _ *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
				if call > 1 {
					return nil, nil, nil
				}
				return added, nil, nil
			}},
			{BeforeModel: func(_ context.Context, call int, req *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
				if call == 1 {
					seen = slices.Clone(req.Input[4:])
				}
				return nil, nil, nil
			}},
		},
	}
	answered(t, a.Run(t.Context(), in))
	branch := []string{
		"user: first" + imageNote(1) + clipNote(1),
		"assistant: ", "tool: drawn\n" + imageNote(2) + "\n" + imageNote(3),
		"user: second" + clipNote(2) + imageNote(4),
		"assistant: ", "tool: " + imageNote(5),
		"user: third" + imageNote(6) + clipNote(3),
	}
	if len(reqs()) != 2 {
		t.Fatalf("requests = %d, want 2", len(reqs()))
	}
	if got := sentTexts(reqs()[0]); !slices.Equal(got, branch) {
		t.Errorf("the first request sends %q, want %q", got, branch)
	}
	if got, want := sentTexts(reqs()[1]), append(slices.Clone(branch), "assistant: ", "tool: "+imageNote(7)); !slices.Equal(got, want) {
		t.Errorf("the second request sends %q, want %q", got, want)
	}
	wantSeen := []protocol.Item{
		added[0], protocol.FunctionCallOutput{CallID: "h1", Output: imageNote(5)},
		looking(protocol.InputText{Text: "third"}, protocol.InputText{Text: imageNote(6)}, protocol.InputText{Text: clipNote(3)}),
	}
	if !reflect.DeepEqual(seen, wantSeen) {
		t.Errorf("the next hook sees the first's items as %+v, want %+v", seen, wantSeen)
	}

	forked, err := in.Session.Fork(t.Context(), inMemory(t), messageEntry(t, in.Session, "second"))
	if err != nil {
		t.Fatal(err)
	}
	a.Hooks = nil
	answered(t, a.Run(t.Context(), agent.Answer{Session: forked, Input: []protocol.Item{looking(protocol.InputText{Text: "fourth"}, clip("other"), picture("image/png", "other"))}}))
	if got, want := sentTexts(reqs()[2]), append(slices.Clone(branch[:4]), "user: fourth"+clipNote(3)+imageNote(5)); !slices.Equal(got, want) {
		t.Errorf("the fork sends %q, want its copied path's numbers kept and the new ones after them, %q", got, want)
	}
}
