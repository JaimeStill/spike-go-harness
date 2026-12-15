package media_test

import (
	"context"
	"net/http"
	"reflect"
	"testing"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/media"
	"github.com/JaimeStill/spike-go-harness/session"
)

func spending(r aitest.ChatReply, tokens int) aitest.Reply {
	r.PromptTokens, r.CompletionTokens, r.TotalTokens = tokens, 1, tokens+1
	return r
}

func spent(model string, tokens int) hook.Usage {
	return hook.Usage{Model: model, Tokens: protocol.Usage{InputTokens: tokens, OutputTokens: 1, TotalTokens: tokens + 1}}
}

func usages(s *session.Session) []hook.Usage {
	var all []hook.Usage
	for _, e := range s.Branch() {
		if u, ok := e.Data.(session.Usage); ok {
			all = append(all, hook.Usage(u))
		}
	}
	return all
}

func TestEachReplysUsageIsStoredAfterTheHandoffsOutputs(t *testing.T) {
	vision := serve(t, ai.Options{}, func(_ context.Context, req aitest.ChatRequest) aitest.Reply {
		return map[string]aitest.Reply{
			"cat":     spending(aitest.ChatReply{Text: "a cat"}, 10),
			"down":    aitest.ErrorReply{Status: http.StatusBadRequest},
			"refused": spending(aitest.ChatReply{Refusal: "No."}, 20),
			"empty":   spending(aitest.ChatReply{}, 30),
			"cut":     spending(aitest.ChatReply{Text: "a d", Finish: "length"}, 40),
		}[shown(t, req)]
	})
	s := create(t)
	h := over(script(t, spending(aitest.ChatReply{Text: "Done."}, 5)), vision)
	var end agent.AnswerEnd
	for e, err := range h.run(t.Context(), s, user(picture("cat"), picture("down"), picture("refused"), picture("empty"), picture("cut"))) {
		if err != nil {
			t.Fatal(err)
		}
		if e, ok := e.(agent.AnswerEnd); ok {
			end = e
		}
	}
	if got, want := usages(s), []hook.Usage{spent("vision", 10), spent("vision", 20), spent("vision", 30), spent("vision", 40)}; !reflect.DeepEqual(got, want) {
		t.Errorf("stored %+v, want %+v", got, want)
	}
	outputs := 0
	for _, e := range s.Branch() {
		switch data := e.Data.(type) {
		case session.Item:
			if _, ok := data.Item.(protocol.FunctionCallOutput); ok {
				outputs++
			}
		case session.Usage:
			if outputs != 5 {
				t.Errorf("a usage follows %d outputs, want all 5 of the handoff", outputs)
			}
		}
	}
	if want := (protocol.Usage{InputTokens: 100, OutputTokens: 4, TotalTokens: 104}); end.Usage["vision"] != want || end.Usage["agent"] != spent("agent", 5).Tokens || len(end.Usage) != 2 {
		t.Errorf("the answer used %+v, want vision's %+v and the agent's own", end.Usage, want)
	}
}

func TestALongClipsWindowsEachGiveTheirUsage(t *testing.T) {
	pcm := speech(70 * time.Second)
	audio := windowed(t, pcm, map[string]aitest.Reply{
		"0-30": spending(aitest.ChatReply{Text: "One."}, 10), "28-58": aitest.ErrorReply{Status: http.StatusBadRequest}, "56-70": spending(aitest.ChatReply{Text: "Three."}, 30),
	})
	s := create(t)
	listening(script(t, saying("Done.")), audio).answer(t, s, user(clip(wave(pcm))))
	if got, want := usages(s), []hook.Usage{spent("audio", 10), spent("audio", 30)}; !reflect.DeepEqual(got, want) || len(audio.requests()) != 3 {
		t.Errorf("%d requests stored %+v, want 3 and %+v", len(audio.requests()), got, want)
	}
}

func TestAReplyThatNamesNoModelIsCountedUnderTheModelsName(t *testing.T) {
	transport := inProcess(func(*http.Request) (*http.Response, error) {
		return respond(http.StatusOK, "application/json",
			`{"id":"chatcmpl-1","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"a cat"}}],"usage":{"prompt_tokens":10,"completion_tokens":1,"total_tokens":11}}`), nil
	})
	hooks, _ := media.Models{Vision: media.Model{Client: dial(t, local, transport, ai.Options{}), Name: "configured"}}.Answer(create(t, user(picture("cat"))), media.Options{})
	added, err := hooks.BeforeModel(t.Context(), 1, &protocol.Request{})
	if err != nil || len(added.Items) != 2 || !reflect.DeepEqual(added.Usage, []hook.Usage{spent("configured", 10)}) {
		t.Errorf("the hook returned %d items, %+v, and %v, want 2 and the configured model's usage", len(added.Items), added.Usage, err)
	}
}

func TestAFollowUpsUsageIsNotStored(t *testing.T) {
	vision := serve(t, ai.Options{}, func(context.Context, aitest.ChatRequest) aitest.Reply {
		return spending(aitest.ChatReply{Text: "a cat"}, 10)
	})
	s := create(t)
	over(script(t, calling(t, call{"c1", "describe_image", `{"image":1,"question":"What?"}`}), saying("Done.")), vision).answer(t, s, user(picture("cat")))
	if got := usages(s); len(got) != 1 || len(vision.requests()) != 2 {
		t.Errorf("%d requests stored %+v, want 2 and the handoff's alone", len(vision.requests()), got)
	}
}
