package media_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/media"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	coverage = "\n[only the first 30 seconds of the clip may be covered]"
	made     = `call transcribe {"clip":1}`
	gave     = `transcribe {"clip":1} gave `
)

func TestAClipIsHandedOverAheadOfTheModelCallAndOnce(t *testing.T) {
	audio, textual := hearing(t, "Hello there."), script(t, saying("A greeting."), saying("Yes."))
	h, s := listening(textual, audio), create(t)
	sent := wave(speech(2 * time.Second))
	h.answer(t, s, user(text("What is said?"), clip(sent)))
	h.answer(t, s, user(text("Sure?")))
	checkTranscript(t, s,
		"user: What is said?+a clip", made, gave+"Hello there.", "assistant: A greeting.",
		"user: Sure?", "assistant: Yes.",
	)
	if ids := callIDs(s); len(ids) != 1 || !strings.HasPrefix(ids[0], "handoff_") {
		t.Errorf("the calls' ids are %q, want one that starts with handoff_", ids)
	}
	if n := len(audio.requests()); n != 1 {
		t.Fatalf("audio got %d requests, want 1", n)
	}
	var body struct {
		Messages []struct {
			Role    string `json:"role"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"messages"`
	}
	req := audio.requests()[0]
	if err := json.Unmarshal(req.Body, &body); err != nil {
		t.Fatal(err)
	}
	parts := body.Messages[0].Content
	if body.Messages[0].Role != "user" || len(parts) != 2 || parts[0].Text != ai.TranscriptionInstruction("") || parts[1].Type != "input_audio" {
		t.Errorf("audio was sent %+v, want the user's instruction, then the clip", body.Messages[0])
	}
	if got := heard(t, req); got.Format != "wav" || !bytes.Equal(got.Data, sent) {
		t.Errorf("audio was sent %d bytes of %s, want the clip's own %d of wav", len(got.Data), got.Format, len(sent))
	}
}

func TestALongClipIsCutIntoWindowsWhoseTranscriptsAreJoined(t *testing.T) {
	cases := map[string]struct {
		pcm     []byte
		replies map[string]aitest.Reply
		want    string
	}{
		"no silence to end in": {
			pcm: speech(70 * time.Second),
			replies: map[string]aitest.Reply{
				"0-30":  saying("We begin with the budget for next year."),
				"28-58": saying("for next year. It grows by 4 percent. So we hire,"),
				"56-70": saying("so we hire two people. Thank you."),
			},
			want: "We begin with the budget for next year. It grows by 4 percent. So we hire two people. Thank you.",
		},
		"a silence to end in": {
			pcm: speech(40*time.Second, pause{24200 * time.Millisecond, 25200 * time.Millisecond}),
			replies: map[string]aitest.Reply{
				"0-24.7":  saying("One two three."),
				"22.7-40": saying("Two three. Four five."),
			},
			want: "One two three. Four five.",
		},
		"two seconds of fast speech": {
			pcm: speech(40 * time.Second),
			replies: map[string]aitest.Reply{
				"0-30":  saying("First, a b c d e f g h i j k l m n o p"),
				"28-40": saying("a b c d e f g h i j k l m n o p and last."),
			},
			want: "First, a b c d e f g h i j k l m n o p and last.",
		},
		"a phrase said again away from the seam": {
			pcm: speech(40 * time.Second),
			replies: map[string]aitest.Reply{
				"0-30":  saying("Very good. Now we count from one up to ten and then we go back down to one again."),
				"28-40": saying("Very good. The end."),
			},
			want: "Very good. Now we count from one up to ten and then we go back down to one again. Very good. The end.",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			audio := windowed(t, c.pcm, c.replies)
			s := create(t)
			listening(script(t, saying("Done.")), audio).answer(t, s, user(clip(wave(c.pcm))))
			checkTranscript(t, s, "user: a clip", made, gave+c.want, "assistant: Done.")
			if n := len(audio.requests()); n != len(c.replies) {
				t.Errorf("audio got %d requests, want one for each of %d windows", n, len(c.replies))
			}
		})
	}
}

func TestOnlySpeechOver30SecondsIsCutAndAnyOtherClipMayNotBeCovered(t *testing.T) {
	long, half := speech(31*time.Second), speech(30*time.Second)
	size := uint32(len(long))
	other := func(change func(*shape)) protocol.ContentPart {
		s := spoken
		change(&s)
		return clip(riff(s.chunk(), chunk("data", size, long)))
	}
	renamed := func(at int, id string) protocol.ContentPart {
		file := wave(long)
		copy(file[at:], id)
		return clip(file)
	}
	twoWindows := []string{"0-30", "28-31"}
	cases := map[string]struct {
		clip    protocol.ContentPart
		windows []string
		covered bool
	}{
		"exactly 30 s":              {clip: clip(wave(half)), covered: true},
		"30 s and a stray byte":     {clip: clip(wave(append(slices.Clone(half), 1))), covered: true},
		"one sample over 30 s":      {clip: clip(wave(long[:len(half)+2])), windows: []string{"0-30", "28-30.0000625"}},
		"over 30 s":                 {clip: clip(wave(long)), windows: twoWindows},
		"chunks around the samples": {clip: clip(riff(chunk("LIST", 3, []byte("abc\x00")), spoken.chunk(), chunk("fact", 0, nil), chunk("data", size, long), chunk("LIST", 4, []byte("data")))), windows: twoWindows},
		"a data size past the file": {clip: clip(riff(spoken.chunk(), chunk("data", 0xFFFFFFFF, long))), windows: twoWindows},
		"a data size of 0":          {clip: clip(riff(spoken.chunk(), chunk("data", 0, long))), windows: twoWindows},
		"a data size short of it":   {clip: clip(riff(spoken.chunk(), chunk("data", 3200, long))), covered: true},

		"an MP3":                    {clip: protocol.InputAudio{Data: wave(long), Format: protocol.AudioFormatMP3}},
		"another rate":              {clip: other(func(s *shape) { s.rate = 8000 })},
		"two channels":              {clip: other(func(s *shape) { s.channels = 2 })},
		"another depth":             {clip: other(func(s *shape) { s.bits = 8 })},
		"another encoding":          {clip: other(func(s *shape) { s.encoding = 3 })},
		"no RIFF":                   {clip: renamed(0, "RIFX")},
		"another RIFF file":         {clip: renamed(8, "AVI ")},
		"samples ahead of a format": {clip: clip(riff(chunk("data", size, long), spoken.chunk()))},
		"a format of no size":       {clip: clip(riff(chunk("fmt ", 0, nil), chunk("data", size, long)))},
		"a format cut short":        {clip: clip(riff(chunk("fmt ", 14, spoken.chunk()[8:22]), chunk("data", size, long)))},
		"a format past the file":    {clip: clip(riff(chunk("fmt ", 0xFFFFFFFF, spoken.chunk()[8:]), chunk("data", size, long)))},
		"a chunk past the file":     {clip: clip(riff(spoken.chunk(), chunk("LIST", 0xFFFFFFFE, long)))},
		"an odd chunk at the end":   {clip: clip(riff(spoken.chunk(), chunk("LIST", 3, []byte("abc"))))},
		"chunks of no size":         {clip: clip(riff(spoken.chunk(), make([]byte, 8000)))},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			audio := hearing(t, "heard")
			output := transcribed(t, create(t, user(c.clip)), audio)
			var windows []string
			for _, req := range audio.requests() {
				if len(c.windows) > 0 {
					windows = append(windows, place(t, long, heard(t, req).Data))
				} else if got := heard(t, req).Data; !bytes.Equal(got, c.clip.(protocol.InputAudio).Data) {
					t.Errorf("audio was sent %d bytes, want the clip whole", len(got))
				}
			}
			slices.Sort(windows)
			if !slices.Equal(windows, c.windows) || len(windows) == 0 && len(audio.requests()) != 1 {
				t.Errorf("audio got %d requests, the windows %q, want %q", len(audio.requests()), windows, c.windows)
			}
			want := "heard"
			if c.windows != nil {
				want = "heard heard"
			} else if !c.covered {
				want += coverage
			}
			if output != want {
				t.Errorf("the output is %q, want %q", output, want)
			}
		})
	}
}

func TestAHeaderTruncatedAnywhereIsSentWhole(t *testing.T) {
	const header = 44
	whole := wave(speech(time.Second))
	parts := make([]protocol.ContentPart, 0, header)
	for n := 1; n <= header; n++ {
		parts = append(parts, clip(whole[:n]))
	}
	audio, s := hearing(t, "heard"), create(t)
	listening(script(t, saying("Done.")), audio).answer(t, s, user(parts...))
	outputs := 0
	for _, item := range s.Items() {
		if out, ok := item.(protocol.FunctionCallOutput); ok {
			outputs++
			want := "heard" + coverage
			if outputs == header {
				want = "heard"
			}
			if got := told(out); got != want {
				t.Errorf("a header cut to %d bytes gave %q, want %q", outputs, got, want)
			}
		}
	}
	if n := len(audio.requests()); n != header || outputs != header {
		t.Errorf("%d clips gave %d requests and %d outputs", header, n, outputs)
	}
}

func TestALongClipKeepsWhatWasTranscribed(t *testing.T) {
	pcm := speech(70 * time.Second)
	s := create(t, user(clip(wave(pcm))))
	down, refused := aitest.ErrorReply{Status: 503, Message: "secret"}, aitest.ChatReply{Refusal: "I can't transcribe this."}
	const status = "the audio model's endpoint answered with status 503 Service Unavailable"
	cases := map[string]struct {
		first, second, third aitest.Reply
		want                 string
	}{
		"the first window fails": {
			down, saying("Middle words here."), saying("words here. Last."),
			"[0:00 to 0:28 not transcribed: " + status + "]\nMiddle words here. Last.",
		},
		"a window between fails": {
			saying("First words."), down, saying("Last words."),
			"First words.\n[0:30 to 0:56 not transcribed: " + status + "]\nLast words.",
		},
		"the last window fails": {
			saying("First words here."), saying("words here. Middle."), refused,
			"First words here. Middle.\n[0:58 to 1:10 not transcribed: the audio model refused: I can't transcribe this.]",
		},
		"two windows in a row fail": {
			saying("First words."), refused, down,
			"First words.\n[0:30 to 0:58 not transcribed: the audio model refused: I can't transcribe this.]\n" +
				"[0:56 to 1:10 not transcribed: " + status + "]",
		},
		"a window is silent": {saying("First words."), saying(" \n"), saying("Last words."), "First words. Last words."},
		"one fails among silent ones": {
			saying(""), down, saying(""), "[0:30 to 0:56 not transcribed: " + status + "]",
		},
		"a window is cut short": {
			saying("First words."), aitest.ChatReply{Text: "Middle words that", Finish: "length"}, saying("Last words."),
			"First words. Middle words that\n[cut: the reply for 0:28 to 0:58 reached its output limit]\nLast words.",
		},
		"the last window is cut short": {
			saying("First words."), saying("Middle words."), aitest.ChatReply{Text: "Last", Finish: "length"},
			"First words. Middle words. Last\n[cut: the reply for 0:56 to 1:10 reached its output limit]",
		},
		"a window is cut before its text": {
			saying("First words."), aitest.ChatReply{Finish: "length"}, saying("Last words."),
			"First words.\n[0:30 to 0:56 not transcribed: the audio model reached its output limit before it wrote any text]\nLast words.",
		},
		"every window fails": {down, down, down, `{"error":"no part of the clip was transcribed: ` + status + `"}`},
		"every window fails, each for its own reason": {
			down, refused, down,
			`{"error":"no part of the clip was transcribed: ` + status + `; the audio model refused: I can't transcribe this."}`,
		},
		"every window is silent": {saying(""), saying(""), saying(""), `{"error":"the audio model's reply was empty"}`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			audio := windowed(t, pcm, map[string]aitest.Reply{"0-30": c.first, "28-58": c.second, "56-70": c.third})
			if got := transcribed(t, s, audio); got != c.want {
				t.Errorf("the output is\n%s\nwant\n%s", got, c.want)
			}
			if n := len(audio.requests()); n != 3 {
				t.Errorf("audio got %d requests, want one for each window", n)
			}
		})
	}
}

func TestAGapIsGivenInWholeSecondsThatHoldIt(t *testing.T) {
	pcm := speech(39500*time.Millisecond, pause{24200 * time.Millisecond, 25200 * time.Millisecond})
	s := create(t, user(clip(wave(pcm))))
	cases := map[string]struct {
		first, second aitest.Reply
		want          string
	}{
		"to 22.7 s":         {aitest.ErrorReply{Status: 400}, saying("Last."), "[0:00 to 0:23 not transcribed: the audio model's endpoint answered with status 400 Bad Request]\nLast."},
		"from 24.7 to 39.5": {saying("First."), aitest.ErrorReply{Status: 400}, "First.\n[0:24 to 0:40 not transcribed: the audio model's endpoint answered with status 400 Bad Request]"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			audio := windowed(t, pcm, map[string]aitest.Reply{"0-24.7": c.first, "22.7-39.5": c.second})
			if got := transcribed(t, s, audio); got != c.want {
				t.Errorf("the output is %q, want %q", got, c.want)
			}
		})
	}
}

func TestAClipSentWholeThatComesToNothingIsItsCallsError(t *testing.T) {
	short := wave(speech(time.Second))
	mp3 := protocol.InputAudio{Data: []byte("ID3"), Format: protocol.AudioFormatMP3}
	cases := map[string]struct {
		clip  protocol.ContentPart
		reply aitest.Reply
		want  string
	}{
		"an error status":    {clip(short), aitest.ErrorReply{Status: 400, Message: "secret"}, `{"error":"the audio model's endpoint answered with status 400 Bad Request"}`},
		"a refusal":          {clip(short), aitest.ChatReply{Refusal: "No."}, `{"error":"the audio model refused: No."}`},
		"an empty reply":     {clip(short), saying(""), `{"error":"the audio model's reply was empty"}`},
		"a reply cut short":  {clip(short), aitest.ChatReply{Text: "Hello", Finish: "length"}, "Hello\n[cut: the reply reached its output limit]"},
		"an MP3's error":     {mp3, aitest.ErrorReply{Status: 400}, `{"error":"the audio model's endpoint answered with status 400 Bad Request"}`},
		"an MP3's cut reply": {mp3, aitest.ChatReply{Text: "Hello", Finish: "length"}, "Hello\n[cut: the reply reached its output limit]" + coverage},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			audio := serve(t, ai.Options{}, func(context.Context, aitest.ChatRequest) aitest.Reply { return c.reply })
			h, s := listening(script(t, saying("Done.")), audio), create(t)
			h.answer(t, s, user(c.clip))
			h.answer(t, s)
			checkTranscript(t, s, "user: a clip", made, gave+c.want, "assistant: Done.", "assistant: Done.")
			if n := len(audio.requests()); n != 1 {
				t.Errorf("audio got %d requests, want 1", n)
			}
		})
	}
}

func TestImagesAndClipsAreOneHandoffInTheBranchsOrder(t *testing.T) {
	long := speech(31 * time.Second)
	vision, audio := seeing(t), windowed(t, long, map[string]aitest.Reply{"0-30": saying("Hello"), "28-31": saying("there.")})
	h, s := over(script(t, saying("Done.")), vision), create(t)
	h.audio = media.Model{Client: audio.client, Name: "audio"}
	var told []media.Handoff
	h.opts.OnHandoff = func(now media.Handoff) { told = append(told, now) }
	add(t, s, user(picture("cat"), clip(wave(long))))
	h.answer(t, s, user(text("And this?"), picture("dog")))
	checkTranscript(t, s,
		"user: an image+a clip", "user: And this?+an image",
		"call describe 1", made, "call describe 2",
		"describe 1 gave saw cat", gave+"Hello there.", "describe 2 gave saw dog",
		"assistant: Done.",
	)
	if want := []media.Handoff{{Images: 2, Clips: 1}, {}}; !reflect.DeepEqual(told, want) {
		t.Errorf("the host was told %+v, want %+v", told, want)
	}
}

func TestClipsAreHandedOverAfterASwitchToAModelThatTakesNone(t *testing.T) {
	audio := hearing(t, "Hello.")
	h, s := listening(script(t, saying("Done.")), audio), create(t)
	h.opts.Audio = true
	h.answer(t, s, user(clip(wave(speech(time.Second)))))
	if n := len(audio.requests()); n != 0 {
		t.Fatalf("audio got %d requests for a model that takes clips, want none", n)
	}
	h.opts.Audio = false
	h.answer(t, s, user(text("What was said?")))
	checkTranscript(t, s,
		"user: a clip", "assistant: Done.", "user: What was said?", made, gave+"Hello.", "assistant: Done.",
	)
}

func TestOnlyALaterCallOfItsOwnToolNamesAClip(t *testing.T) {
	audio := hearing(t, "Hello.")
	s := create(t, user(text("Hello.")),
		protocol.FunctionCall{CallID: "c1", Name: "transcribe_audio", Arguments: `{"clip":1}`},
		protocol.FunctionCallOutput{CallID: "c1", Output: `{"error":"there is no clip 1"}`},
		user(clip(wave(speech(time.Second)))),
		protocol.FunctionCall{CallID: "c2", Name: "describe_image", Arguments: `{"image":1,"question":"What?"}`},
		protocol.FunctionCallOutput{CallID: "c2", Output: `{"error":"there is no image 1"}`},
	)
	listening(script(t, saying("Done.")), audio).answer(t, s)
	if n := len(audio.requests()); n != 1 {
		t.Errorf("audio got %d requests, want 1", n)
	}
}

func TestAClipInAFunctionCallsOutputIsNotHandedOver(t *testing.T) {
	audio := hearing(t, "Hello.")
	s := create(t,
		protocol.FunctionCall{CallID: "c1", Name: "record", Arguments: `{}`},
		protocol.FunctionCallOutput{CallID: "c1", OutputParts: []protocol.ContentPart{clip(wave(speech(time.Second)))}},
	)
	hooks, _ := media.Models{Audio: media.Model{Client: audio.client, Name: "audio"}}.Answer(s, media.Options{})
	added, err := hooks.BeforeModel(t.Context(), 1, &protocol.Request{})
	if len(added.Items) != 0 || err != nil || len(audio.requests()) != 0 {
		t.Errorf("the hook returned %d items and %v after %d requests, want none", len(added.Items), err, len(audio.requests()))
	}
}

func TestAFollowUpTranscribesThatClipAgain(t *testing.T) {
	first, second := wave(speech(time.Second)), wave(speech(2*time.Second))
	audio := serve(t, ai.Options{}, func(_ context.Context, req aitest.ChatRequest) aitest.Reply {
		switch {
		case bytes.Equal(heard(t, req).Data, first):
			return saying("One.")
		case req.Arrival <= 2:
			return aitest.ErrorReply{Status: 503}
		}
		return saying("Two.")
	})
	textual := script(t, calling(t, call{"c1", "transcribe_audio", `{ "clip" : 2 }`}), saying("Done."))
	s := create(t)
	listening(textual, audio).answer(t, s, user(clip(first), clip(second)))
	checkTranscript(t, s,
		"user: a clip+a clip", made, `call transcribe {"clip":2}`,
		gave+"One.", `transcribe {"clip":2} gave {"error":"the audio model's endpoint answered with status 503 Service Unavailable"}`,
		`call transcribe { "clip" : 2 }`, `transcribe { "clip" : 2 } gave Two.`, "assistant: Done.",
	)
}

func TestAWrongClipCallIsToldWhatIsWrong(t *testing.T) {
	one := clip(wave(speech(time.Second)))
	const (
		shape  = "the arguments of transcribe_audio are wrong: give clip, a whole number, alone: "
		number = "the arguments of transcribe_audio are wrong: clip must be a clip's number, from 1"
	)
	cases := map[string]struct {
		args  string
		clips []protocol.ContentPart
		want  string
	}{
		"no clips":          {args: `{"clip":1}`, want: "there is no clip 1: the conversation has no clips"},
		"one clip":          {args: `{"clip":2}`, clips: []protocol.ContentPart{one}, want: "there is no clip 2: the conversation has one, clip 1"},
		"several clips":     {args: `{"clip":3}`, clips: []protocol.ContentPart{one, one}, want: "there is no clip 3: the conversation has clips 1 to 2"},
		"no number":         {args: `{}`, want: number},
		"a negative number": {args: `{"clip":-1}`, want: number},
		"a number as text":  {args: `{"clip":"1"}`, want: shape},
		"another argument":  {args: `{"clip":1,"question":"What?"}`, want: shape},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			audio := hearing(t, "Hello.")
			textual := script(t, calling(t, call{"c1", "transcribe_audio", c.args}), saying("Sorry."))
			listening(textual, audio).answer(t, create(t), user(append(slices.Clone(c.clips), picture("cat"))...))
			sent := textual.requests()[1].Messages
			var out struct {
				Error string `json:"error"`
			}
			last := sent[len(sent)-1]
			if err := json.Unmarshal([]byte(last.Text), &out); err != nil || last.Role != "tool" || !strings.HasPrefix(out.Error, c.want) {
				t.Errorf("the model was told %s %q, want a tool's error %q", last.Role, last.Text, c.want)
			}
			if n := len(audio.requests()); n != len(c.clips) {
				t.Errorf("audio got %d requests, want the handoff's %d alone", n, len(c.clips))
			}
		})
	}
}

func TestImagesWindowsAndFollowUpsShareFourRequestsAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		held := &holding{release: make(chan struct{})}
		client := dial(t, local, held, ai.Options{})
		s := create(t, user(picture("cat"), picture("dog"), clip(wave(speech(70*time.Second)))))
		hooks, source := media.Models{
			Vision: media.Model{Client: client, Name: "vision"}, Audio: media.Model{Client: client, Name: "audio"},
		}.Answer(s, media.Options{})
		tools, err := source.Tools(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		wg.Go(func() {
			if added, err := hooks.BeforeModel(t.Context(), 1, &protocol.Request{}); err != nil || len(added.Items) != 6 {
				t.Errorf("the hook returned %d items and %v, want 6", len(added.Items), err)
			}
		})
		for i, args := range []string{`{"image":1,"question":"What?"}`, `{"clip":1}`} {
			wg.Go(func() {
				if _, err := tools[i].Run(t.Context(), tool.Call{Arguments: []byte(args)}); err != nil {
					t.Error(err)
				}
			})
		}
		const requests = 2 + 3 + 1 + 3
		for ended := range requests - 3 {
			synctest.Wait()
			if inFlight, begun := held.counts(); inFlight != 4 || begun != 4+ended {
				t.Errorf("with %d ended, %d requests are in flight of %d begun, want 4 of %d", ended, inFlight, begun, 4+ended)
			}
			held.release <- struct{}{}
		}
		close(held.release)
		wg.Wait()
		if _, begun := held.counts(); begun != requests {
			t.Errorf("%d requests were sent, want %d", begun, requests)
		}
	})
}

func TestEachWindowHasTwoMinutesOfItsOwn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		begun := 0
		audio := inProcess(func(req *http.Request) (*http.Response, error) {
			mu.Lock()
			begun++
			n := begun
			mu.Unlock()
			if n <= 4 {
				<-req.Context().Done()
				return nil, req.Context().Err()
			}
			time.Sleep(time.Minute)
			return completion("Last words."), nil
		})
		textual := inProcess(func(*http.Request) (*http.Response, error) { return streamed("Done."), nil })
		h := harness{text: dial(t, local, textual, ai.Options{}), audio: media.Model{Client: dial(t, local, audio, ai.Options{}), Name: "audio"}}
		s, start := create(t), time.Now()
		h.answer(t, s, user(clip(wave(speech(130*time.Second)))))
		if took := time.Since(start); took != 3*time.Minute || begun != 5 {
			t.Errorf("the answer took %v and %d requests, want 3m and 5", took, begun)
		}
		lines := transcript(t, s)
		const late = " not transcribed: the audio model didn't answer within 2 minutes]"
		if out := lines[2]; strings.Count(out, late) != 4 || strings.Count(out, "Last words.") != 1 {
			t.Errorf("the output is %q, want four windows out of time and the text of one", out)
		}
	})
}

func TestCancellingPartwayThroughALongClipStoresNothingAndTheNextAnswerRepeatsIt(t *testing.T) {
	pcm := speech(70 * time.Second)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var answered sync.WaitGroup
	answered.Add(2)
	words := map[string]string{"0-30": "First.", "28-58": "Second.", "56-70": "Third."}
	audio := serve(t, ai.Options{}, func(reqCtx context.Context, req aitest.ChatRequest) aitest.Reply {
		at := place(t, pcm, heard(t, req).Data)
		if ctx.Err() != nil {
			return saying(words[at])
		}
		if at != "56-70" {
			answered.Done()
			return saying(words[at])
		}
		answered.Wait()
		cancel()
		<-reqCtx.Done()
		return saying("too late")
	})
	textual := script(t, saying("Done."))
	h, s := listening(textual, audio), create(t)
	cancelled := false
	for _, err := range h.run(ctx, s, user(clip(wave(pcm)))) {
		if err != nil {
			cancelled = errors.Is(err, context.Canceled)
		}
	}
	if !cancelled || len(textual.requests()) != 0 {
		t.Errorf("the answer ended cancelled %t after %d model calls, want cancelled before the first", cancelled, len(textual.requests()))
	}
	checkTranscript(t, s, "user: a clip")
	h.answer(t, s)
	checkTranscript(t, s, "user: a clip", made, gave+"First. Second. Third.", "assistant: Done.")
}

func TestCancellingALongFollowUpIsItsError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		held := &holding{release: make(chan struct{})}
		s := create(t, user(clip(wave(speech(70*time.Second)))))
		_, source := media.Models{Audio: media.Model{Client: dial(t, local, held, ai.Options{}), Name: "audio"}}.Answer(s, media.Options{})
		tools, err := source.Tools(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		var wg sync.WaitGroup
		wg.Go(func() {
			if _, err := tools[0].Run(ctx, tool.Call{Arguments: []byte(`{"clip":1}`)}); !errors.Is(err, context.Canceled) {
				t.Errorf("a cancelled follow-up returned %v, want the cancel", err)
			}
		})
		synctest.Wait()
		held.release <- struct{}{}
		synctest.Wait()
		cancel()
		wg.Wait()
	})
}

func TestAPanicOfAWindowsRequestIsTheAnswers(t *testing.T) {
	client := dial(t, local, http.DefaultTransport, ai.Options{Token: func(context.Context) (string, error) { panic("no token") }})
	h := harness{text: script(t, saying("Done.")).client, audio: media.Model{Client: client, Name: "audio"}}
	defer func() {
		if got := recover(); got != "no token" {
			t.Errorf("the answer panicked with %v, want the client's panic", got)
		}
	}()
	h.answer(t, create(t), user(clip(wave(speech(40*time.Second)))))
}
