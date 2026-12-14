package media_test

import (
	"context"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/media"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/memory"
)

const (
	lostImage = "lost image"
	lostClip  = "lost clip"
)

type lossyBlobs struct {
	memory.Blobs
	mu     sync.Mutex
	names  map[string]string
	opened []string
	broken error
}

func (b *lossyBlobs) Put(ctx context.Context, key string, body io.Reader) error {
	data, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	name := string(data)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.names == nil {
		b.names = map[string]string{}
	}
	b.names[key] = name
	if name == lostImage || name == lostClip {
		return nil
	}
	return b.Blobs.Put(ctx, key, strings.NewReader(name))
}

func (b *lossyBlobs) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.opened = append(b.opened, b.names[key])
	if b.broken != nil {
		return nil, b.broken
	}
	return b.Blobs.Open(ctx, key)
}

func lossy(t *testing.T, items ...protocol.Item) (*session.Session, *lossyBlobs) {
	t.Helper()
	blobs := &lossyBlobs{}
	s, err := session.Sessions{Streams: &memory.Streams{}, Blobs: blobs, ScratchDir: t.TempDir()}.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	add(t, s, items...)
	return s, blobs
}

func TestAMissingImageOrClipIsItsCallsErrorAndIsNotHandedOverAgain(t *testing.T) {
	textual, vision, audio := script(t, saying("One of each."), saying("Still.")), seeing(t), hearing(t, "Hello.")
	h := over(textual, vision)
	h.audio = media.Model{Client: audio.client, Name: "audio"}
	var told []media.Handoff
	h.opts.OnHandoff = func(now media.Handoff) { told = append(told, now) }
	s, blobs := lossy(t)
	h.answer(t, s, user(text("What are these?"), picture(lostImage), picture("dog"), clip([]byte(lostClip)), clip([]byte("sound"))))
	want := []string{
		"user: What are these?+an image+an image+a clip+a clip",
		"call describe 1", "call describe 2", `call transcribe {"clip":1}`, `call transcribe {"clip":2}`,
		`describe 1 gave {"error":"the file of image 1 is missing"}`, "describe 2 gave saw dog",
		`transcribe {"clip":1} gave {"error":"the file of clip 1 is missing"}`,
		`transcribe {"clip":2} gave Hello.` + "\n[only the first 30 seconds of the clip may be covered]",
		"assistant: One of each.",
	}
	checkTranscript(t, s, want...)
	if n, m := len(vision.requests()), len(audio.requests()); n != 1 || m != 1 {
		t.Errorf("vision got %d requests and audio %d, want one each", n, m)
	}
	if want := []media.Handoff{{Images: 1, Clips: 1}, {}}; !slices.Equal(told, want) {
		t.Errorf("the host was told %+v, want %+v", told, want)
	}
	if want := []string{lostImage, "dog", lostClip, "sound"}; !slices.Equal(blobs.opened, want) {
		t.Errorf("the answer loaded %q, want %q", blobs.opened, want)
	}

	h.answer(t, s, user(text("Sure?")))
	checkTranscript(t, s, append(want, "user: Sure?", "assistant: Still.")...)
	if len(blobs.opened) != 4 {
		t.Errorf("the next answer loaded %q, want nothing", blobs.opened[4:])
	}
}

func TestOnlyMissingMediaTellsTheHostOfNoHandoff(t *testing.T) {
	textual, vision := script(t, saying("Nothing.")), seeing(t)
	h := over(textual, vision)
	var told []media.Handoff
	h.opts.OnHandoff = func(now media.Handoff) { told = append(told, now) }
	s, _ := lossy(t)
	h.answer(t, s, user(text("What is it?"), picture(lostImage)))
	checkTranscript(t, s, "user: What is it?+an image", "call describe 1", `describe 1 gave {"error":"the file of image 1 is missing"}`, "assistant: Nothing.")
	if len(told) != 0 || len(vision.requests()) != 0 {
		t.Errorf("the host was told %+v and vision got %d requests, want neither", told, len(vision.requests()))
	}
}

func TestAFollowUpOnMissingMediaIsToldWhatTheHandoffSays(t *testing.T) {
	textual := script(t, calling(t, call{"c1", "describe_image", `{"image":1,"question":"What colour?"}`}, call{"c2", "transcribe_audio", `{"clip":1}`}), saying("Sorry."))
	h := over(textual, seeing(t))
	h.audio = media.Model{Client: hearing(t, "Hello.").client, Name: "audio"}
	s, _ := lossy(t)
	h.answer(t, s, user(text("Look."), picture(lostImage), clip([]byte(lostClip))))
	outputs := map[string][]string{}
	for _, item := range s.Items() {
		if out, ok := item.(protocol.FunctionCallOutput); ok {
			outputs[out.Output] = append(outputs[out.Output], out.CallID)
		}
	}
	for output, followUp := range map[string]string{`{"error":"the file of image 1 is missing"}`: "c1", `{"error":"the file of clip 1 is missing"}`: "c2"} {
		if ids := outputs[output]; len(ids) != 2 || ids[1] != followUp {
			t.Errorf("%s is the output of %q, want the handoff's call and then %s", output, ids, followUp)
		}
	}
}

func TestMediaThatCannotBeReadFailsTheHookAndIsHandedOverLater(t *testing.T) {
	down := errors.New("the store is down")
	vision := seeing(t)
	h := over(script(t, saying("A dog.")), vision)
	s, blobs := lossy(t)
	blobs.broken = down
	var failed error
	for _, err := range h.run(t.Context(), s, user(text("What is it?"), picture("dog"))) {
		failed = err
	}
	if !errors.Is(failed, down) || len(vision.requests()) != 0 {
		t.Errorf("the answer ended with %v after %d requests to vision, want the store's error and none", failed, len(vision.requests()))
	}
	checkTranscript(t, s, "user: What is it?+an image")
	blobs.broken = nil
	h.answer(t, s)
	checkTranscript(t, s, "user: What is it?+an image", "call describe 1", "describe 1 gave saw dog", "assistant: A dog.")
}

func TestTheAgentLoadsNoneOfWhatIsHandedOver(t *testing.T) {
	h := over(script(t, saying("A dog.")), seeing(t))
	s, blobs := lossy(t)
	var withheld []agent.Withheld
	for e, err := range h.run(t.Context(), s, user(text("What are these?"), picture("dog"), picture(lostImage))) {
		if err != nil {
			t.Fatal(err)
		}
		if e, ok := e.(agent.MediaWithheld); ok {
			withheld = append(withheld, e.Entries...)
		}
	}
	if want := []string{"dog", lostImage}; !slices.Equal(blobs.opened, want) {
		t.Errorf("the answer loaded %q, want the handoff's alone, %q", blobs.opened, want)
	}
	if want := []agent.Withheld{{Entry: s.Branch()[1].ID, Images: 2}}; !reflect.DeepEqual(withheld, want) {
		t.Errorf("the agent withheld %+v, want %+v", withheld, want)
	}
}
