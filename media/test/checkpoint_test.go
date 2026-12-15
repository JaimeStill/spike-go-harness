package media_test

import (
	"bytes"
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"

	"github.com/JaimeStill/spike-go-harness/media"
	"github.com/JaimeStill/spike-go-harness/session"
)

func TestWhatACheckpointHasSummarizedIsNotHandedOverButCanBeAskedAbout(t *testing.T) {
	first, second := wave(speech(time.Second)), wave(speech(2*time.Second))
	vision := seeing(t)
	audio := serve(t, ai.Options{}, func(_ context.Context, req aitest.ChatRequest) aitest.Reply {
		if bytes.Equal(heard(t, req).Data, first) {
			return saying("One.")
		}
		return saying("Two.")
	})
	textual := script(t,
		calling(t, call{"c1", "describe_image", `{"image":1,"question":"What colour?"}`}, call{"c2", "transcribe_audio", `{"clip":1}`}),
		saying("Done."))
	h, s := over(textual, vision), create(t)
	h.audio = media.Model{Client: audio.client, Name: "audio"}
	var told []media.Handoff
	h.opts.OnHandoff = func(now media.Handoff) { told = append(told, now) }
	add(t, s, user(text("Old."), picture("cat"), clip(first)), user(text("Kept."), picture("dog"), clip(second)))
	kept, _ := s.Last()
	if _, err := s.Append(t.Context(), session.Checkpoint{Summary: "The person sent [image 1] and [clip 1].", First: kept.ID}); err != nil {
		t.Fatal(err)
	}
	h.answer(t, s, user(text("Go on.")))
	question := describe + serving + "Kept."
	checkAsked(t, vision, map[string][]string{"dog": {question}, "cat": {"What colour?"}})
	if want := []media.Handoff{{Images: 1, Clips: 1}, {}}; !reflect.DeepEqual(told, want) {
		t.Errorf("the host was told %+v, want %+v", told, want)
	}
	want := []string{
		"user: Go on.", "call describe 2", `call transcribe {"clip":2}`, "describe 2 gave saw dog", `transcribe {"clip":2} gave Two.`,
		"call describe 1", `call transcribe {"clip":1}`, "describe 1 gave saw cat", `transcribe {"clip":1} gave One.`, "assistant: Done.",
	}
	if lines := transcript(t, s); len(lines) != 2+len(want) || !slices.Equal(lines[2:], want) {
		t.Errorf("the answer added %q, want %q", lines[min(2, len(lines)):], want)
	}
}
