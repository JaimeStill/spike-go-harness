package media_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"slices"
	"testing"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/media"
	"github.com/JaimeStill/spike-go-harness/session"
)

const rate = 16000

func samples(d time.Duration) int { return int(d * rate / time.Second) }

type pause struct{ from, to time.Duration }

func speech(d time.Duration, pauses ...pause) []byte {
	pcm := make([]byte, 0, 2*samples(d))
	for i := range samples(d) {
		value := int16(6000 + i%1999)
		at := time.Duration(i) * time.Second / rate
		if i%4800 >= 3200 || slices.ContainsFunc(pauses, func(p pause) bool { return p.from <= at && at < p.to }) {
			value = int16(i % 7)
		}
		pcm = binary.LittleEndian.AppendUint16(pcm, uint16(value))
	}
	return pcm
}

type shape struct{ encoding, channels, rate, bits int }

var spoken = shape{encoding: 1, channels: 1, rate: rate, bits: 16}

func (s shape) chunk() []byte {
	var b []byte
	b = binary.LittleEndian.AppendUint16(b, uint16(s.encoding))
	b = binary.LittleEndian.AppendUint16(b, uint16(s.channels))
	b = binary.LittleEndian.AppendUint32(b, uint32(s.rate))
	b = binary.LittleEndian.AppendUint32(b, uint32(s.rate*s.channels*s.bits/8))
	b = binary.LittleEndian.AppendUint16(b, uint16(s.channels*s.bits/8))
	b = binary.LittleEndian.AppendUint16(b, uint16(s.bits))
	return chunk("fmt ", uint32(len(b)), b)
}

func chunk(id string, claimed uint32, body []byte) []byte {
	return append(binary.LittleEndian.AppendUint32([]byte(id), claimed), body...)
}

func riff(chunks ...[]byte) []byte {
	body := slices.Concat(chunks...)
	return append(binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(4+len(body))), append([]byte("WAVE"), body...)...)
}

func wave(pcm []byte) []byte {
	return riff(spoken.chunk(), chunk("data", uint32(len(pcm)), pcm))
}

func clip(wav []byte) protocol.ContentPart {
	return protocol.InputAudio{Data: wav, Format: protocol.AudioFormatWAV}
}

func heard(t *testing.T, req aitest.ChatRequest) aitest.ChatAudio {
	t.Helper()
	if req.Model != "audio" || len(req.Messages) != 1 || len(req.Messages[0].Audio) != 1 || len(req.Messages[0].Images) != 0 {
		t.Errorf("a request for %q has %d messages, want one for audio, with one clip", req.Model, len(req.Messages))
		return aitest.ChatAudio{}
	}
	return req.Messages[0].Audio[0]
}

func hearing(t *testing.T, text string) *model {
	t.Helper()
	return serve(t, ai.Options{}, func(context.Context, aitest.ChatRequest) aitest.Reply { return saying(text) })
}

func place(t *testing.T, pcm, wav []byte) string {
	t.Helper()
	if len(wav) <= 44 || !bytes.Equal(wav, wave(wav[44:])) {
		t.Errorf("a window of %d bytes isn't a WAV of 16 kHz mono 16-bit PCM", len(wav))
		return ""
	}
	start := bytes.Index(pcm, wav[44:])
	if start < 0 {
		t.Errorf("a window of %d bytes isn't part of the clip", len(wav))
		return ""
	}
	return fmt.Sprintf("%g-%g", float64(start)/2/rate, float64(start+len(wav)-44)/2/rate)
}

func windowed(t *testing.T, pcm []byte, replies map[string]aitest.Reply) *model {
	t.Helper()
	return serve(t, ai.Options{}, func(_ context.Context, req aitest.ChatRequest) aitest.Reply {
		at := place(t, pcm, heard(t, req).Data)
		if replies[at] == nil {
			t.Errorf("the clip has a window at %s s, want those of %v", at, replies)
			return saying("")
		}
		return replies[at]
	})
}

func listening(text, audio *model) harness {
	return harness{text: text.client, audio: media.Model{Client: audio.client, Name: "audio"}}
}

func transcribed(t *testing.T, s *session.Session, audio *model) string {
	t.Helper()
	hooks, _ := media.Models{Audio: media.Model{Client: audio.client, Name: "audio"}}.Answer(s, media.Options{})
	added, err := hooks.BeforeModel(t.Context(), 1, &protocol.Request{})
	if err != nil || len(added.Items) != 2 {
		t.Fatalf("the hook returned %d items and %v, want one call and its output", len(added.Items), err)
	}
	return told(added.Items[1].(protocol.FunctionCallOutput))
}
