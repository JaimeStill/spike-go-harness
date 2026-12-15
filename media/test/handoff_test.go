package media_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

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

func TestAttachedImagesAreHandedOverAheadOfTheModelCallAndOnce(t *testing.T) {
	textual := script(t, saying("Two animals."), saying("Still two."))
	vision := seeing(t)
	h, s := over(textual, vision), create(t)
	h.answer(t, s, user(text("What are these?"), picture("cat"), picture("dog")))
	h.answer(t, s, user(text("Sure?")))
	checkTranscript(t, s,
		"user: What are these?+an image+an image",
		"call describe 1", "call describe 2",
		"describe 1 gave saw cat", "describe 2 gave saw dog",
		"assistant: Two animals.",
		"user: Sure?",
		"assistant: Still two.",
	)
	question := describe + serving + "What are these?"
	checkAsked(t, vision, map[string][]string{"cat": {question}, "dog": {question}})
	for _, item := range s.Items() {
		if fc, ok := item.(protocol.FunctionCall); ok {
			var args described
			if err := json.Unmarshal([]byte(fc.Arguments), &args); err != nil || args.Question != question {
				t.Errorf("the stored call asks %q (%v), want what vision was asked, %q", args.Question, err, question)
			}
			if !strings.HasPrefix(fc.CallID, "handoff_") {
				t.Errorf("the handoff's call id is %q, want it to start with handoff_", fc.CallID)
			}
		}
	}
}

func TestTheTextModelIsSentTheCallsThenTheirToolMessages(t *testing.T) {
	textual := script(t, saying("Two animals."))
	h, s := over(textual, seeing(t)), create(t)
	h.answer(t, s, user(text("What are these?"), picture("cat"), picture("dog")))
	var body struct {
		Messages []struct {
			Role      string         `json:"role"`
			Content   jsontext.Value `json:"content"`
			ToolCalls []struct {
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
			ToolCallID string `json:"tool_call_id"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(textual.requests()[0].Body, &body); err != nil {
		t.Fatal(err)
	}
	var roles []string
	for _, m := range body.Messages {
		roles = append(roles, m.Role)
	}
	if want := []string{"user", "assistant", "tool", "tool"}; !slices.Equal(roles, want) {
		t.Fatalf("the request's roles are %q, want %q", roles, want)
	}
	if sent := string(body.Messages[0].Content); !strings.Contains(sent, "[image 1 not sent") || !strings.Contains(sent, "[image 2 not sent") {
		t.Errorf("the person's message is sent as %s, want a note for each image", sent)
	}
	made := body.Messages[1].ToolCalls
	if len(made) != 2 {
		t.Fatalf("the assistant message has %d tool calls, want 2", len(made))
	}
	for i, want := range []string{`"saw cat"`, `"saw dog"`} {
		c, out := made[i], body.Messages[2+i]
		var args described
		if err := json.Unmarshal([]byte(c.Function.Arguments), &args); err != nil || args.Image != i+1 || args.Question == "" {
			t.Errorf("call %d's arguments are %s, want image %d and a question", i+1, c.Function.Arguments, i+1)
		}
		if c.Type != "function" || c.Function.Name != "describe_image" || c.ID == "" || c.ID != out.ToolCallID || string(out.Content) != want {
			t.Errorf("call %+v is followed by tool message %+v, want describe_image answered by its id with %s", c, out, want)
		}
	}
}

func TestAMessageSentMidAnswerIsHandedOver(t *testing.T) {
	textual := script(t, calling(t, call{"c1", "look", `{}`}), saying("A cat."))
	vision := seeing(t)
	h, s := over(textual, vision), create(t)
	h.trusted = []tool.Source{showing("look", text("looked"))}
	h.before = []hook.Hooks{{BeforeModel: func(_ context.Context, call int, _ *protocol.Request) ([]protocol.Item, []hook.Usage, error) {
		if call == 2 {
			return []protocol.Item{user(text("And this?"), picture("cat"))}, nil, nil
		}
		return nil, nil, nil
	}}}
	h.answer(t, s, user(text("Look.")))
	checkTranscript(t, s,
		"user: Look.", "call look", "look gave looked",
		"user: And this?+an image", "call describe 1", "describe 1 gave saw cat",
		"assistant: A cat.",
	)
	checkAsked(t, vision, map[string][]string{"cat": {describe + serving + "And this?"}})
}

func TestAnImageInAToolsOutputIsHandedOverWithTheLastMessage(t *testing.T) {
	textual := script(t, calling(t, call{"c1", "fs_view", `{}`}), calling(t, call{"c2", "look", `{}`}), saying("A cat."))
	vision := seeing(t)
	h := over(textual, vision)
	s := create(t, user(text("An older message.")))
	h.trusted = []tool.Source{showing("fs_view", text("cat.png"), picture("cat")), showing("look", text("looked"))}
	h.answer(t, s, user(text("Open cat.png.")))
	checkTranscript(t, s,
		"user: An older message.", "user: Open cat.png.",
		"call fs_view", "fs_view gave cat.png+an image",
		"call describe 1", "describe 1 gave saw cat",
		"call look", "look gave looked",
		"assistant: A cat.",
	)
	checkAsked(t, vision, map[string][]string{"cat": {describe + serving + "Open cat.png."}})
}

func TestOlderImagesAreHandedOverAfterASwitchToAModelThatTakesNone(t *testing.T) {
	textual := script(t, saying("A cat."), saying("It was a cat."))
	vision := seeing(t)
	h, s := over(textual, vision), create(t)
	h.opts.Images = true
	h.answer(t, s, user(text("What is this?"), picture("cat")))
	if n := len(vision.requests()); n != 0 {
		t.Fatalf("vision got %d requests for a model that takes images, want none", n)
	}
	h.opts.Images = false
	h.answer(t, s, user(text("What was it?")))
	checkTranscript(t, s,
		"user: What is this?+an image", "assistant: A cat.",
		"user: What was it?", "call describe 1", "describe 1 gave saw cat",
		"assistant: It was a cat.",
	)
	checkAsked(t, vision, map[string][]string{"cat": {describe + serving + "What is this?"}})
}

func TestAForkKeepsTheResultsAndAnEditedMessageIsHandedOverAgain(t *testing.T) {
	textual := script(t, saying("A cat."))
	vision := seeing(t)
	h, s := over(textual, vision), create(t, user(text("Hello.")))
	start, _ := s.Last()
	h.answer(t, s, user(text("What is this?"), picture("cat")))
	end, _ := s.Last()
	vision.reset()

	forked, err := s.Fork(t.Context(), session.Sessions{Streams: &memory.Streams{}, ScratchDir: t.TempDir()}, end.ID)
	if err != nil {
		t.Fatal(err)
	}
	h.answer(t, forked, user(text("Sure?")))
	if n := len(vision.requests()); n != 0 {
		t.Errorf("an answer on the fork sent vision %d requests, want none", n)
	}

	firstIDs := callIDs(s)
	if err := s.Move(t.Context(), start.ID); err != nil {
		t.Fatal(err)
	}
	h.answer(t, s, user(text("What colour is this?"), picture("cat")))
	checkTranscript(t, s,
		"user: Hello.", "user: What colour is this?+an image",
		"call describe 1", "describe 1 gave saw cat", "assistant: A cat.",
	)
	checkAsked(t, vision, map[string][]string{"cat": {describe + serving + "What colour is this?"}})
	if ids := callIDs(s); len(ids) != 1 || slices.Contains(firstIDs, ids[0]) {
		t.Errorf("the edited message's call ids are %q, want one that the first branch's %q don't use", ids, firstIDs)
	}
}

func callIDs(s *session.Session) []string {
	var ids []string
	for _, item := range s.Items() {
		if fc, ok := item.(protocol.FunctionCall); ok {
			ids = append(ids, fc.CallID)
		}
	}
	return ids
}

func TestACallMadeBeforeAnImageDoesNotNameIt(t *testing.T) {
	vision := seeing(t)
	s := create(t,
		protocol.FunctionCall{CallID: "c1", Name: "describe_image", Arguments: `{"image":1,"question":"What is it?"}`},
		protocol.FunctionCallOutput{CallID: "c1", Output: `{"error":"there is no image 1"}`},
	)
	over(script(t, saying("A cat.")), vision).answer(t, s, user(picture("cat")))
	checkAsked(t, vision, map[string][]string{"cat": {describe}})
}

func TestTheQuestionHoldsThePersonsText(t *testing.T) {
	long := strings.Repeat("é", 4000)
	cases := map[string]struct {
		items []protocol.Item
		want  string
	}{
		"the message's own text parts": {
			items: []protocol.Item{user(text("Older.")), user(text("First."), picture("cat"), text("Second."))},
			want:  describe + serving + "First.\nSecond.",
		},
		"a message with no text": {items: []protocol.Item{user(text("Older.")), user(picture("cat"))}, want: describe},
		"no person's message": {
			items: []protocol.Item{protocol.Message{Role: protocol.RoleDeveloper, Content: []protocol.ContentPart{text("Rules."), picture("cat")}}},
			want:  describe,
		},
		"another role's message": {
			items: []protocol.Item{
				user(text("The person's.")),
				protocol.Message{Role: protocol.RoleAssistant, Content: []protocol.ContentPart{protocol.OutputText{Text: "Reply."}}},
				protocol.Message{Role: protocol.RoleDeveloper, Content: []protocol.ContentPart{text("Rules."), picture("cat")}},
				user(text("Later.")),
			},
			want: describe + serving + "The person's.",
		},
		"4,000 characters": {items: []protocol.Item{user(text(long), picture("cat"))}, want: describe + serving + long},
		"more than 4,000 characters": {
			items: []protocol.Item{user(text("Start."+long+"What is it?"), picture("cat"))},
			want: describe + serving + "Start." + strings.Repeat("é", 1994) + "\n[the middle of the message is cut]\n" +
				strings.Repeat("é", 1989) + "What is it?",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			vision := seeing(t)
			over(script(t, saying("Done.")), vision).answer(t, create(t, c.items...))
			checkAsked(t, vision, map[string][]string{"cat": {c.want}})
		})
	}
}

func TestThePolicyIsNotAskedAboutTheHandoff(t *testing.T) {
	textual := script(t, calling(t, call{"c1", "describe_image", `{"image":1,"question":"What colour?"}`}), saying("Done."))
	vision := seeing(t)
	var asked []string
	h, s := over(textual, vision), create(t)
	h.agent = agent.Agent{Policy: policy.Func(func(_ context.Context, c policy.Call) (policy.Effect, error) {
		asked = append(asked, c.Tool+string(c.Arguments))
		return policy.Deny, nil
	})}
	h.answer(t, s, user(picture("cat")))
	if want := []string{`describe_image{"image":1,"question":"What colour?"}`}; !slices.Equal(asked, want) {
		t.Errorf("the policy was asked about %q, want the model's own call alone, %q", asked, want)
	}
	checkTranscript(t, s,
		"user: an image", "call describe 1", "describe 1 gave saw cat",
		"call describe 1", `describe 1 gave {"error":"the policy denies this call of tool describe_image"}`,
		"assistant: Done.",
	)
	checkAsked(t, vision, map[string][]string{"cat": {describe}})
}

func TestTheHostIsToldWhatAHandoffAsksAboutAndThatItIsOver(t *testing.T) {
	textual := script(t, calling(t, call{"c1", "look", `{}`}), saying("Done."))
	var told []media.Handoff
	vision := serve(t, ai.Options{}, func(context.Context, aitest.ChatRequest) aitest.Reply {
		return aitest.ErrorReply{Status: 500}
	})
	h := over(textual, vision)
	h.trusted = []tool.Source{showing("look", text("looked"))}
	h.opts.OnHandoff = func(now media.Handoff) { told = append(told, now) }
	h.answer(t, create(t), user(picture("cat"), picture("dog")))
	if want := []media.Handoff{{Images: 2}, {}}; !reflect.DeepEqual(told, want) {
		t.Errorf("the host was told %+v, want %+v", told, want)
	}
}

func TestAnswerRequiresASessionAndWholeModels(t *testing.T) {
	client := seeing(t).client
	cases := map[string]struct {
		models  media.Models
		session *session.Session
		want    string
	}{
		"no session": {want: "media: Models.Answer requires a Session"},
		"no client for images": {
			models: media.Models{Vision: media.Model{Name: "vision"}}, session: create(t),
			want: "media: Models.Answer requires Vision.Client",
		},
		"no name for images": {
			models: media.Models{Vision: media.Model{Client: client}}, session: create(t),
			want: "media: Models.Answer requires Vision.Name",
		},
		"no client for clips": {
			models: media.Models{Audio: media.Model{Name: "audio"}}, session: create(t),
			want: "media: Models.Answer requires Audio.Client",
		},
		"no name for clips": {
			models: media.Models{Audio: media.Model{Client: client}}, session: create(t),
			want: "media: Models.Answer requires Audio.Name",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if got := recover(); got != c.want {
					t.Errorf("Answer panicked with %v, want %q", got, c.want)
				}
			}()
			c.models.Answer(c.session, media.Options{Images: true, Audio: true})
		})
	}
}

func TestAnImageInAClearedOutputIsHandedOverAfterASwitchToAModelThatTakesNone(t *testing.T) {
	vision := seeing(t)
	textual := script(t, calling(t, call{"c1", "view", `{}`}), saying("Nice."))
	h, s := over(textual, vision), create(t)
	h.trusted = []tool.Source{showing("view", picture("cat"))}
	h.opts.Images = true
	h.answer(t, s, user(text("Look.")))
	h.agent.Compaction.Window, h.agent.Compaction.Reserve, h.agent.Compaction.Keep = 1_000, 100, 3
	h.answer(t, s, user(text("And now, at more length?")))
	if last := textual.requests()[2].Messages; !slices.ContainsFunc(last, func(m aitest.ChatMessage) bool { return strings.HasPrefix(m.Text, "[output cleared") }) {
		t.Fatalf("the model was sent %+v, want the output cleared", last)
	}
	h.opts.Images = false
	h.answer(t, s, user(text("What was it?")))
	checkAsked(t, vision, map[string][]string{"cat": {describe + serving + "Look."}})
}
