package media_test

import (
	"context"
	"encoding/json/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/media"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/memory"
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

func TestEachToolIsOfferedWhenItsModelIsNeededAndConfigured(t *testing.T) {
	const both = "describe_image transcribe_audio"
	cases := map[string]struct {
		vision, audio bool
		takes         media.Options
		want          string
	}{
		"a text model, both configured":          {vision: true, audio: true, want: both},
		"a text model, vision alone":             {vision: true, want: "describe_image"},
		"a text model, audio alone":              {audio: true, want: "transcribe_audio"},
		"a text model, neither":                  {},
		"takes images, both configured":          {vision: true, audio: true, takes: media.Options{Images: true}, want: "transcribe_audio"},
		"takes clips, both configured":           {vision: true, audio: true, takes: media.Options{Audio: true}, want: "describe_image"},
		"takes both, both configured":            {vision: true, audio: true, takes: media.Options{Images: true, Audio: true}},
		"takes images, vision alone":             {vision: true, takes: media.Options{Images: true}},
		"takes clips, audio alone":               {audio: true, takes: media.Options{Audio: true}},
		"takes images, with no model configured": {takes: media.Options{Images: true}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			textual, vision, audio := script(t, saying("Done.")), seeing(t), hearing(t, "heard")
			h := harness{text: textual.client, opts: c.takes}
			if c.vision {
				h.vision = media.Model{Client: vision.client, Name: "vision"}
			}
			if c.audio {
				h.audio = media.Model{Client: audio.client, Name: "audio"}
			}
			h.answer(t, create(t), user(picture("cat"), clip(wave(speech(time.Second)))))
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
			var offered, handed []string
			for _, offer := range body.Tools {
				offered = append(offered, offer.Function.Name)
			}
			if len(vision.requests()) == 1 {
				handed = append(handed, "describe_image")
			}
			if len(audio.requests()) == 1 {
				handed = append(handed, "transcribe_audio")
			}
			if got := strings.Join(offered, " "); got != c.want {
				t.Errorf("the model is offered %q, want %q", got, c.want)
			}
			if got := strings.Join(handed, " "); got != c.want {
				t.Errorf("the handoff made calls of %q, want %q", got, c.want)
			}
		})
	}
}

func TestWhatTheToolsDeclare(t *testing.T) {
	_, source := media.Models{
		Vision: media.Model{Client: seeing(t).client, Name: "vision"},
		Audio:  media.Model{Client: hearing(t, "heard").client, Name: "audio"},
	}.Answer(create(t), media.Options{})
	tools, err := source.Tools(t.Context())
	if err != nil || len(tools) != 2 {
		t.Fatalf("the source offers %+v and %v, want two tools", tools, err)
	}
	for _, offered := range tools {
		if want := (tool.Facts{ReadOnly: true, ReplaySafe: true, KeepOutput: true}); !reflect.DeepEqual(offered.Facts, want) {
			t.Errorf("%s has the facts %+v, want %+v", offered.Name, offered.Facts, want)
		}
	}
}

func TestTheToolsOutputsAreNeverClearedAfterASwitchToAModelThatIsNotOfferedThem(t *testing.T) {
	const cleared = "[output cleared to save room: the call can be made again if its result is needed]"
	sight, sound := strings.TrimSpace(strings.Repeat("seen ", 800)), strings.TrimSpace(strings.Repeat("heard ", 800))
	vision := serve(t, ai.Options{}, func(context.Context, aitest.ChatRequest) aitest.Reply { return saying(sight) })
	textual := script(t, calling(t,
		call{"c1", "describe_image", `{"image":1,"question":"What colour?"}`}, call{"c2", "transcribe_audio", `{"clip":1}`}, call{"c3", "pages", `{}`},
	), saying("Done."))
	h := over(textual, vision)
	h.audio = media.Model{Client: hearing(t, sound).client, Name: "audio"}
	h.trusted = []tool.Source{showing("pages", text(strings.Repeat("read ", 800)))}
	sessions := session.Sessions{Streams: &memory.Streams{}, ScratchDir: t.TempDir()}
	s, err := sessions.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	h.answer(t, s, user(text("Look."), picture("cat"), clip(wave(speech(time.Second)))))
	last, _ := s.Last()
	forked, err := s.Fork(t.Context(), sessions, last.ID)
	if err != nil {
		t.Fatal(err)
	}
	h.agent.Compaction.Window, h.agent.Compaction.Reserve, h.agent.Compaction.Keep = 2_000, 500, 3
	h.before = []hook.Hooks{{BeforeCompact: func(_ context.Context, what hook.Compaction, choice *hook.CompactionChoice) error {
		choice.Skip = what.Layer == hook.LayerCheckpoint
		return nil
	}}}
	for what, id := range map[string]string{"the session": s.ID(), "a fork": forked.ID()} {
		for _, takes := range []bool{true, false} {
			reopened, err := sessions.Open(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			h.opts = media.Options{Images: takes, Audio: takes}
			h.answer(t, reopened, user(text("And now?")))
			var got []string
			sent := textual.requests()
			for _, m := range sent[len(sent)-1].Messages {
				if m.Role == "tool" {
					got = append(got, m.Text)
				}
			}
			if want := []string{sight, sound, sight, sound, cleared}; !slices.Equal(got, want) {
				t.Errorf("%s, on a model that takes media %v, sends the outputs %.40q, want %.40q", what, takes, got, want)
			}
		}
	}
}
