package media_test

import (
	"context"
	"testing"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"

	"github.com/JaimeStill/spike-go-harness/media"
	"github.com/JaimeStill/spike-go-harness/session"
)

func TestPinnedMediaIsHandedOverPastACheckpointUnderItsNumber(t *testing.T) {
	vision := seeing(t)
	audio := serve(t, ai.Options{}, func(context.Context, aitest.ChatRequest) aitest.Reply { return saying("Two.") })
	h, s := over(script(t, saying("Done.")), vision), create(t)
	h.audio = media.Model{Client: audio.client, Name: "audio"}
	add(t, s, user(text("Old."), picture("cat"), clip(wave(speech(time.Second)))))
	add(t, s, user(text("Pinned."), picture("dog"), clip(wave(speech(2*time.Second)))))
	pinned, _ := s.Last()
	if _, err := s.Append(t.Context(), session.Pin{Entry: pinned.ID}); err != nil {
		t.Fatal(err)
	}
	add(t, s, user(text("Kept.")))
	kept, _ := s.Last()
	if _, err := s.Append(t.Context(), session.Checkpoint{Summary: "S", First: kept.ID}); err != nil {
		t.Fatal(err)
	}
	h.answer(t, s, user(text("Go on.")))
	checkAsked(t, vision, map[string][]string{"dog": {describe + serving + "Pinned."}})
	if n := len(audio.requests()); n != 1 {
		t.Errorf("%d clips were transcribed, want the pinned one", n)
	}
	lines := transcript(t, s)
	want := []string{"user: Go on.", "call describe 2", `call transcribe {"clip":2}`, "describe 2 gave saw dog", `transcribe {"clip":2} gave Two.`, "assistant: Done."}
	checkTranscript(t, s, append(lines[:3:3], want...)...)
}
