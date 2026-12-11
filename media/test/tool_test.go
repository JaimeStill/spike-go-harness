package media_test

import (
	"context"
	"encoding/json/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/media"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/tool"
)

func TestAFollowUpAsksVisionTheModelsQuestionAboutThatImage(t *testing.T) {
	textual := script(t, calling(t, call{"c1", "describe_image", `{"question":"What colour?","image":2}`}), saying("Brown."))
	vision := seeing(t)
	h, s := over(textual, vision), create(t)
	h.answer(t, s, user(text("Look."), picture("cat"), picture("dog")))
	first := describe + serving + "Look."
	checkAsked(t, vision, map[string][]string{"cat": {first}, "dog": {first, "What colour?"}})
	lines := transcript(t, s)
	if got, want := lines[len(lines)-3:], []string{"call describe 2", "describe 2 gave saw dog", "assistant: Brown."}; !slices.Equal(got, want) {
		t.Errorf("the answer ends with %q, want %q", got, want)
	}
}

func TestAWrongCallIsToldWhatIsWrong(t *testing.T) {
	long := `{"image":1,"question":"` + strings.Repeat("é", 4001) + `"}`
	one, two := []protocol.ContentPart{picture("cat")}, []protocol.ContentPart{picture("cat"), picture("dog")}
	const shape = "the arguments of describe_image are wrong: give image, a whole number, and question, a string, alone: "
	cases := map[string]struct {
		args   string
		images []protocol.ContentPart
		want   string
	}{
		"no images":         {args: `{"image":1,"question":"What?"}`, want: "there is no image 1: the conversation has no images"},
		"one image":         {args: `{"image":2,"question":"What?"}`, images: one, want: "there is no image 2: the conversation has one, image 1"},
		"several images":    {args: `{"image":3,"question":"What?"}`, images: two, want: "there is no image 3: the conversation has images 1 to 2"},
		"no number":         {args: `{"question":"What?"}`, images: one, want: "the arguments of describe_image are wrong: image must be an image's number, from 1"},
		"a negative number": {args: `{"image":-1,"question":"What?"}`, images: one, want: "the arguments of describe_image are wrong: image must be an image's number, from 1"},
		"a number as text":  {args: `{"image":"1","question":"What?"}`, images: one, want: shape},
		"a fraction":        {args: `{"image":1.5,"question":"What?"}`, images: one, want: shape},
		"another argument":  {args: `{"image":1,"question":"What?","detail":"high"}`, images: one, want: shape},
		"no question":       {args: `{"image":1}`, images: one, want: "the arguments of describe_image are wrong: question is missing"},
		"a blank question":  {args: `{"image":1,"question":" "}`, images: one, want: "the arguments of describe_image are wrong: question is missing"},
		"a long question":   {args: long, images: one, want: "the arguments of describe_image are wrong: question has 4001 characters; ask one of at most 4000"},
		"no object":         {args: `[1]`, images: one, want: "malformed arguments for tool describe_image: not a JSON object"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			textual := script(t, calling(t, call{"c1", "describe_image", c.args}), saying("Sorry."))
			vision := seeing(t)
			over(textual, vision).answer(t, create(t), user(append(slices.Clone(c.images), text("Look."))...))
			sent := textual.requests()[1].Messages
			var out struct {
				Error string `json:"error"`
			}
			last := sent[len(sent)-1]
			if err := json.Unmarshal([]byte(last.Text), &out); err != nil || last.Role != "tool" || !strings.HasPrefix(out.Error, c.want) {
				t.Errorf("the model was told %s %q, want a tool's error %q", last.Role, last.Text, c.want)
			}
			if n := len(vision.requests()); n != len(c.images) {
				t.Errorf("vision got %d requests, want the handoff's %d alone", n, len(c.images))
			}
		})
	}
}

func TestAPersonIsNotAskedToDecideAMalformedCall(t *testing.T) {
	textual := script(t, calling(t, call{"c1", "describe_image", `{"image":1}`}), calling(t, call{"c2", "describe_image", `{"question":"What?","image":1}`}))
	h, s := over(textual, seeing(t)), create(t)
	h.agent = agent.Agent{Policy: policy.Func(func(context.Context, policy.Call) (policy.Effect, error) { return policy.Ask, nil })}
	r := h.answer(t, s, user(picture("cat")))
	if len(r.Pending) != 1 || r.Pending[0].Call.CallID != "c2" || string(r.Pending[0].Arguments) != `{"image":1,"question":"What?"}` {
		t.Errorf("the calls to decide are %+v, want c2 alone, its arguments normalized", r.Pending)
	}
}

func TestTheToolIsOfferedWhenItsModelIsNeededAndConfigured(t *testing.T) {
	cases := map[string]struct {
		configured, images, offered bool
	}{
		"a text model and vision":         {configured: true, offered: true},
		"a text model and no vision":      {},
		"a model that takes images":       {configured: true, images: true},
		"takes images, with none to hand": {images: true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			textual, vision := script(t, saying("Done.")), seeing(t)
			h, s := over(textual, vision), create(t)
			h.opts.Images = c.images
			if !c.configured {
				h.vision = media.Model{}
			}
			h.answer(t, s, user(picture("cat")))
			var body struct {
				Tools []struct {
					Function struct {
						Name string `json:"name"`
					} `json:"function"`
				} `json:"tools"`
			}
			if err := json.Unmarshal(textual.requests()[0].Body, &body); err != nil {
				t.Fatal(err)
			}
			offered := len(body.Tools) == 1 && body.Tools[0].Function.Name == "describe_image"
			if offered != c.offered || !offered && len(body.Tools) != 0 {
				t.Errorf("the model is offered %+v, want describe_image %t", body.Tools, c.offered)
			}
			if handed := len(vision.requests()) == 1; handed != c.offered {
				t.Errorf("the image was handed over %t, want %t", handed, c.offered)
			}
		})
	}
}

func TestTheToolIsReadOnlyAndReplaySafe(t *testing.T) {
	_, source := media.Models{Vision: media.Model{Client: seeing(t).client, Name: "vision"}}.Answer(create(t), media.Options{})
	tools, err := source.Tools(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if want := (tool.Facts{ReadOnly: true, ReplaySafe: true}); len(tools) != 1 || !reflect.DeepEqual(tools[0].Facts, want) {
		t.Errorf("the source offers %+v, want one tool with the facts %+v", tools, want)
	}
}
