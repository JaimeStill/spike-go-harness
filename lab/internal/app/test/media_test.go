package app_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
	"github.com/JaimeStill/spike-go-harness/lab/internal/config"
)

const (
	second        = 16000
	mostSamples   = 5 * 60 * second
	mostClipBytes = 44 + 2*mostSamples
	audioPart     = "go-ai:input_audio"
)

func put(b []byte, at int, v any) []byte {
	out := bytes.Clone(b)
	if text, ok := v.(string); ok {
		copy(out[at:], text)
		return out
	}
	if _, err := binary.Encode(out[at:], binary.LittleEndian, v); err != nil {
		panic(err)
	}
	return out
}

func wav(samples int, level byte) []byte {
	b := make([]byte, 44, 44+2*samples)
	b = append(b, bytes.Repeat([]byte{level}, 2*samples)...)
	for at, v := range map[int]any{
		0: "RIFF", 4: uint32(len(b) - 8), 8: "WAVE", 12: "fmt ", 16: uint32(16),
		20: uint16(1), 22: uint16(1), 24: uint32(second), 28: uint32(2 * second), 32: uint16(2), 34: uint16(16),
		36: "data", 40: uint32(2 * samples),
	} {
		b = put(b, at, v)
	}
	return b
}

func clipURL(data []byte) string { return protocol.DataURL("audio/wav", data) }

func partsIn(t *testing.T, addr string, it chat.Item, field string) []string {
	t.Helper()
	var out []string
	parts, _ := it[field].([]any)
	for _, p := range parts {
		m, _ := p.(map[string]any)
		switch m["type"] {
		case "input_text":
			out = append(out, fmt.Sprint(m["text"]))
		case "input_image":
			out = append(out, fetched(t, addr, m["image_url"]))
		case audioPart:
			if _, held := m["data"]; held || m["format"] != "wav" {
				t.Errorf("a clip's part is %.200v, want its format and no data", m)
			}
			out = append(out, fetched(t, addr, m["audio_url"]))
		}
	}
	return out
}

func clipsIn(t *testing.T, addr string, it chat.Item) []string {
	t.Helper()
	return slices.DeleteFunc(partsIn(t, addr, it, "content"), func(p string) bool { return !strings.HasPrefix(p, "data:audio/") })
}

func sentClips(req aitest.ChatRequest) []string {
	var out []string
	for _, m := range req.Messages {
		for _, a := range m.Audio {
			out = append(out, protocol.DataURL("audio/"+a.Format, a.Data))
		}
	}
	return out
}

func appendedItems(t *testing.T, ds []delivered) []chat.Item {
	t.Helper()
	var out []chat.Item
	for _, d := range ds {
		if d.event.Type == chat.TypeAppended {
			out = append(out, decode[chat.Appended](t, d.event.Data).Items...)
		}
	}
	return out
}

func idsOf(items []chat.Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, fmt.Sprint(it["id"]))
	}
	return out
}

func calls(items []chat.Item, name string) []string {
	var out []string
	for _, it := range items {
		if it["type"] == "function_call" && it["name"] == name {
			out = append(out, fmt.Sprint(it["call_id"]))
		}
	}
	return out
}

func shownOutputs(t *testing.T, addr string, items []chat.Item) []string {
	t.Helper()
	var out []string
	for _, it := range items {
		if it["type"] == "function_call_output" {
			text, _ := it["output"].(string)
			out = append(out, fmt.Sprintf("%v: %s", it["outcome"], text+strings.Join(partsIn(t, addr, it, "output"), "")))
		}
	}
	return out
}

func serveModel(t *testing.T, seen *requests, reply func(context.Context, aitest.ChatRequest) aitest.Reply) *aitest.Endpoint {
	t.Helper()
	return aitest.Serve(t, aitest.Routes{ChatCompletions: func(ctx context.Context, req aitest.ChatRequest) aitest.Reply {
		seen.add(req)
		return reply(ctx, req)
	}})
}

func describing(t *testing.T, cfg *config.Config, seen *requests) {
	t.Helper()
	cfg.Models.Vision.BaseURL = serveModel(t, seen, func(context.Context, aitest.ChatRequest) aitest.Reply {
		return aitest.ChatReply{Text: "A gray square."}
	}).URL()
}

func transcribing(t *testing.T, cfg *config.Config, seen *requests) {
	t.Helper()
	cfg.Models.Audio.BaseURL = serveModel(t, seen, func(context.Context, aitest.ChatRequest) aitest.Reply {
		return aitest.ChatReply{Text: "Hello from the clip."}
	}).URL()
}

func unsentOf(t *testing.T, addr, id string) []chat.Unsent {
	t.Helper()
	code, body := do(t, t.Context(), http.MethodGet, addr, "/api/sessions/"+id+"/unsent", nil)
	if code != http.StatusOK {
		t.Fatalf("GET unsent = %d %s, want 200", code, body)
	}
	return decode[chat.UnsentList](t, body).Messages
}

func stop(t *testing.T, addr, id string) {
	t.Helper()
	if code, body := do(t, t.Context(), http.MethodPost, addr, "/api/sessions/"+id+"/stop", nil); code != http.StatusAccepted {
		t.Fatalf("POST stop = %d %s, want 202", code, body)
	}
}

func TestMedia_AMessagesMediaIsStoredStreamedAndSentImagesFirst(t *testing.T) {
	seen, capable := &requests{}, &requests{}
	cfg := bothAliases(t, echoes(seen))
	cfg.Models.Frontier.Audio = new(true)
	describing(t, cfg, capable)
	transcribing(t, cfg, capable)
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	setSettings(t, addr, sum.ID, chat.Settings{Model: config.AliasFrontier})
	s := follow(t, addr, "")
	images := []string{protocol.DataURL("image/png", picture(t, "image/png")), protocol.DataURL("image/gif", picture(t, "image/gif"))}
	clips := []string{clipURL(wav(1, 1)), clipURL(wav(second, 2))}

	post(t, addr, sum.ID, chat.Message{Text: "Take these", Images: images, Clips: clips})
	got := appendedItems(t, s.until(t, "the answer to end", settled(t, sum.ID, chat.Done)))
	want := slices.Concat([]string{"Take these"}, images, clips)
	if parts := partsIn(t, addr, got[0], "content"); !slices.Equal(parts, want) {
		t.Errorf("the stream appended a message of %d parts, want its text, its images, and then its clips, unchanged", len(parts))
	}
	thread := readThread(t, addr, sum.ID).Items
	if parts := partsIn(t, addr, thread[0], "content"); !slices.Equal(parts, want) {
		t.Errorf("the thread's message has %d parts, want its text, its images, and then its clips, unchanged", len(parts))
	}
	if a, b := idsOf(got), idsOf(thread); !slices.Equal(a, b) {
		t.Errorf("the stream's items have ids %q and the thread's %q, want the same", a, b)
	}
	if reqs := seen.all(); len(reqs) != 1 || !slices.Equal(sentImages(reqs[0]), images) || !slices.Equal(sentClips(reqs[0]), clips) {
		t.Errorf("the model got %d requests, want one with both images and both clips", len(reqs))
	}
	if n := len(capable.all()); n != 0 {
		t.Errorf("the capability models got %d requests about media the model takes, want none", n)
	}
}

func TestMedia_AClipNoModelTakesIsWithheldAndKept(t *testing.T) {
	seen := &requests{}
	r := start(t, bothAliases(t, echoes(seen)))
	addr := waitForReady(t, r.log)
	for _, alias := range []string{config.AliasAgent, config.AliasFrontier} {
		t.Run(alias, func(t *testing.T) {
			sum := createSession(t, addr)
			setSettings(t, addr, sum.ID, chat.Settings{Model: alias})
			s := follow(t, addr, "")
			url := clipURL(wav(4, 1))
			post(t, addr, sum.ID, chat.Message{Text: "Listen", Clips: []string{url}})
			got := s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
			if failure := stateOf(t, got[len(got)-1]).Failure; failure != "" {
				t.Errorf("the answer failed: %s", failure)
			}
			if items := readThread(t, addr, sum.ID).Items; len(items) != 2 || !slices.Equal(clipsIn(t, addr, items[0]), []string{url}) {
				t.Errorf("the thread holds %d items, want the message with its clip, and the reply", len(items))
			}
			reqs := seen.all()
			if last := reqs[len(reqs)-1]; len(sentClips(last)) != 0 || !strings.Contains(lastUser(last), "clip 1 not sent") {
				t.Errorf("the model got %q and %d clips, want a note in the clip's place", lastUser(last), len(sentClips(last)))
			}
		})
	}
}

func TestMedia_TheServiceRefusesAClipItsClientWouldntMake(t *testing.T) {
	seen := &requests{}
	r := start(t, bothAliases(t, echoes(seen)))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	data := wav(8, 1)
	ok, img := clipURL(data), protocol.DataURL("image/png", picture(t, "image/png"))
	encoded := base64.StdEncoding.EncodeToString(data)
	listed := slices.Concat(data[:36], []byte("LIST\x04\x00\x00\x00abcd"), data[36:])
	listed = put(listed, 4, uint32(len(listed)-8))
	odd := put(put(append(bytes.Clone(data), 1), 4, uint32(len(data)-7)), 40, uint32(17))

	refused := map[string]struct {
		message chat.Message
		detail  string
	}{
		"another type":             {chat.Message{Clips: []string{ok, protocol.DataURL("audio/mpeg", data)}}, "clip 2 isn't a base64 data URL of audio/wav"},
		"a type with a parameter":  {chat.Message{Clips: []string{"data:audio/wav;codecs=1;base64," + encoded}}, "clip 1 isn't a base64 data URL of audio/wav"},
		"an http URL":              {chat.Message{Clips: []string{"https://example.com/a.wav"}}, "clip 1 isn't a base64 data URL of audio/wav"},
		"bad base64":               {chat.Message{Clips: []string{"data:audio/wav;base64," + encoded[:8] + "!" + encoded[9:]}}, "clip 1 holds no valid base64 data"},
		"base64 broken by a line":  {chat.Message{Clips: []string{"data:audio/wav;base64," + encoded[:8] + "\n" + encoded[8:]}}, "clip 1 holds no valid base64 data"},
		"no data":                  {chat.Message{Clips: []string{"data:audio/wav;base64,"}}, "clip 1 holds no valid base64 data"},
		"a cut header":             {chat.Message{Clips: []string{clipURL(data[:43])}}, "clip 1 isn't a WAV file"},
		"another RIFF file":        {chat.Message{Clips: []string{clipURL(put(data, 8, "AVI "))}}, "clip 1 isn't a WAV file"},
		"no RIFF":                  {chat.Message{Clips: []string{clipURL(put(data, 0, "RIFX"))}}, "clip 1 isn't a WAV file"},
		"another first chunk":      {chat.Message{Clips: []string{clipURL(put(data, 12, "bext"))}}, "clip 1 doesn't have a plain 44-byte WAV header"},
		"a chunk before the data":  {chat.Message{Clips: []string{clipURL(listed)}}, "clip 1 doesn't have a plain 44-byte WAV header"},
		"an extended format":       {chat.Message{Clips: []string{clipURL(put(data, 16, uint32(18)))}}, "clip 1 doesn't have a plain 44-byte WAV header"},
		"a float encoding":         {chat.Message{Clips: []string{clipURL(put(data, 20, uint16(3)))}}, "clip 1 isn't 16 kHz mono 16-bit PCM"},
		"stereo":                   {chat.Message{Clips: []string{clipURL(put(data, 22, uint16(2)))}}, "clip 1 isn't 16 kHz mono 16-bit PCM"},
		"44.1 kHz":                 {chat.Message{Clips: []string{clipURL(put(data, 24, uint32(44100)))}}, "clip 1 isn't 16 kHz mono 16-bit PCM"},
		"another byte rate":        {chat.Message{Clips: []string{clipURL(put(data, 28, uint32(second)))}}, "clip 1 isn't 16 kHz mono 16-bit PCM"},
		"another frame size":       {chat.Message{Clips: []string{clipURL(put(data, 32, uint16(4)))}}, "clip 1 isn't 16 kHz mono 16-bit PCM"},
		"8-bit":                    {chat.Message{Clips: []string{clipURL(put(data, 34, uint16(8)))}}, "clip 1 isn't 16 kHz mono 16-bit PCM"},
		"more samples than stored": {chat.Message{Clips: []string{clipURL(put(data, 40, uint32(18)))}}, "clip 1 doesn't hold the samples its header gives"},
		"the largest size":         {chat.Message{Clips: []string{clipURL(put(data, 40, ^uint32(0)))}}, "clip 1 doesn't hold the samples its header gives"},
		"fewer than stored":        {chat.Message{Clips: []string{clipURL(put(data, 40, uint32(14)))}}, "clip 1 doesn't hold the samples its header gives"},
		"another file size":        {chat.Message{Clips: []string{clipURL(put(data, 4, uint32(0)))}}, "clip 1 doesn't hold the samples its header gives"},
		"half a sample":            {chat.Message{Clips: []string{clipURL(odd)}}, "clip 1 doesn't hold the samples its header gives"},
		"no samples":               {chat.Message{Clips: []string{clipURL(wav(0, 0))}}, "clip 1 holds no sound"},
		"a sample past 5 minutes":  {chat.Message{Clips: []string{clipURL(wav(mostSamples+1, 1))}}, "clip 1 is longer than 5 minutes"},
		"five clips":               {chat.Message{Clips: []string{ok, ok, ok, ok, ok}}, "it has 5, more than 4"},
		"five of both kinds":       {chat.Message{Images: []string{img, img, img}, Clips: []string{ok, ok}}, "it has 5, more than 4"},
		"a bad image beside clips": {chat.Message{Images: []string{"nope"}, Clips: []string{ok}}, "image 1 isn't a base64 data URL"},
	}
	for name, c := range refused {
		t.Run(name, func(t *testing.T) {
			c.message.Text = "Listen"
			code, body := do(t, t.Context(), http.MethodPost, addr, "/api/sessions/"+sum.ID+"/messages", c.message)
			p := decode[struct {
				Detail string `json:"detail"`
			}](t, body)
			if code != http.StatusBadRequest || !strings.Contains(p.Detail, c.detail) {
				t.Errorf("POST messages = %d %.300s, want a 400 problem saying %q", code, body, c.detail)
			}
		})
	}
	if code, body := do(t, t.Context(), http.MethodPost, addr, "/api/sessions/"+sum.ID+"/messages", chat.Message{Clips: []string{ok}}); code != http.StatusBadRequest || !bytes.Contains(body, []byte("the message is empty")) {
		t.Errorf("POST a clip with no text = %d %s, want a 400 saying the message is empty", code, body)
	}
	if items := readThread(t, addr, sum.ID).Items; len(items) != 0 || len(seen.all()) != 0 {
		t.Errorf("the refused messages stored %d items and sent %d requests, want none", len(items), len(seen.all()))
	}
}

func TestMedia_AClipIsKeptWhereverAnImageIs(t *testing.T) {
	gate := &aitest.Gate{}
	r := start(t, bothAliases(t, func(req aitest.ChatRequest) aitest.Reply {
		if lastUser(req) == "Go" {
			return aitest.ChatReply{Chunks: []string{"Half", " way"}, Hold: gate, HoldAfter: 1}
		}
		return aitest.ChatReply{Text: "Done."}
	}))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	img := protocol.DataURL("image/png", picture(t, "image/png"))
	clips := []string{clipURL(wav(1, 1)), clipURL(wav(2, 2)), clipURL(wav(3, 3))}
	post(t, addr, sum.ID, chat.Message{Text: "Go"})
	gate.Await(t, 1)

	waiting := post(t, addr, sum.ID, chat.Message{Text: "Then this", Images: []string{img}, Clips: clips})
	if want := []chat.Queued{{Text: "Then this", Images: 1, Clips: 3}}; !reflect.DeepEqual(waiting.Queued, want) {
		t.Errorf("the running answer queues %+v, want %+v", waiting.Queued, want)
	}
	stop(t, addr, sum.ID)
	s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
	unsent := unsentOf(t, addr, sum.ID)
	if len(unsent) != 1 || unsent[0].Text != "Then this" || !slices.Equal(unsent[0].Images, []string{img}) || !slices.Equal(unsent[0].Clips, clips) {
		t.Fatalf("the stopped session has %d unsent messages, want the one that waited, with its image and its clips", len(unsent))
	}

	post(t, addr, sum.ID, unsent[0].Message)
	s.until(t, "the second answer to end", settled(t, sum.ID, chat.Done))
	want := slices.Concat([]string{"Then this", img}, clips)
	items := readThread(t, addr, sum.ID).Items
	entry := entryOf(t, items, "user: Then this")
	if items := readThread(t, addr, forked(t, addr, sum.ID, chat.Fork{Entry: entry}).ID).Items; !slices.Equal(partsIn(t, addr, items[len(items)-1], "content"), want) {
		t.Errorf("the fork's last message has %d parts, want the message with its image and clips", len(partsIn(t, addr, items[len(items)-1], "content")))
	}
	edited(t, s, addr, sum.ID, chat.Edit{Entry: entry, Text: "Then that"})
	want[0] = "Then that"
	found := slices.ContainsFunc(readThread(t, addr, sum.ID).Items, func(it chat.Item) bool { return slices.Equal(partsIn(t, addr, it, "content"), want) })
	if !found {
		t.Error("the thread holds no edited message with the image and the clips of the one it replaces")
	}
}

func TestMedia_AMessagesBodyFitsFourOfTheLongestClips(t *testing.T) {
	gate := &aitest.Gate{}
	r := start(t, bothAliases(t, func(aitest.ChatRequest) aitest.Reply {
		return aitest.ChatReply{Chunks: []string{"Half", " way"}, Hold: gate, HoldAfter: 1}
	}))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	sendMessage(t, addr, sum.ID, "Go")
	gate.Await(t, 1)
	longest, text := clipURL(wav(mostSamples, 1)), strings.Repeat("\x01", 64<<10)
	queued := post(t, addr, sum.ID, chat.Message{Text: text, Clips: []string{longest, longest, longest, longest}}).Queued
	if want := []chat.Queued{{Text: text, Clips: 4}}; !reflect.DeepEqual(queued, want) {
		t.Errorf("the running answer queues %d messages, want the largest, with its four clips", len(queued))
	}
}

func TestMedia_TheModelListSaysWhatEachAliasTakesAndWhatIsCovered(t *testing.T) {
	for name, c := range map[string]struct{ vision, audio bool }{
		"neither": {}, "vision": {vision: true}, "audio": {audio: true}, "both": {true, true},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := bothAliases(t, says("Hi."))
			cfg.Models.Agent.Audio = new(true)
			if c.vision {
				describing(t, cfg, &requests{})
			}
			if c.audio {
				transcribing(t, cfg, &requests{})
			}
			r := start(t, cfg)
			addr := waitForReady(t, r.log)
			_, body := do(t, t.Context(), http.MethodGet, addr, "/api/models", nil)
			want := []map[string]any{
				{"name": "agent", "images": false, "audio": true, "images_covered": c.vision, "audio_covered": c.audio},
				{"name": "frontier", "images": true, "audio": false, "images_covered": c.vision, "audio_covered": c.audio},
			}
			if got := decode[map[string][]map[string]any](t, body)["models"]; !slices.EqualFunc(got, want, maps.Equal) {
				t.Errorf("GET /api/models = %v, want %v", got, want)
			}
		})
	}
}

func TestMedia_AMessageShowsAheadOfItsHandoff(t *testing.T) {
	gate, vision, audio, agent := &aitest.Gate{}, &requests{}, &requests{}, &requests{}
	cfg := bothAliases(t, echoes(agent))
	cfg.Models.Token = "key"
	seeing := serveModel(t, vision, func(ctx context.Context, _ aitest.ChatRequest) aitest.Reply {
		_ = gate.Wait(ctx)
		return aitest.ChatReply{Text: "A gray square."}
	})
	cfg.Models.Vision.BaseURL = seeing.URL()
	transcribing(t, cfg, audio)
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	img, clip := protocol.DataURL("image/png", picture(t, "image/png")), clipURL(wav(second, 1))
	post(t, addr, sum.ID, chat.Message{Text: "What are these?", Images: []string{img, img}, Clips: []string{clip}})
	want := chat.Handoff{Images: 2, Clips: 1}

	got := s.until(t, "the handoff", func(d delivered) bool { return stateOf(t, d).Handoff != nil })
	if h := *stateOf(t, got[len(got)-1]).Handoff; h != want {
		t.Errorf("the handoff asks about %+v, want %+v", h, want)
	}
	if items := appendedItems(t, got); len(items) != 1 || !slices.Equal(messages(items), []string{"user: What are these?"}) {
		t.Errorf("ahead of the handoff the stream appended %d items, want the message alone", len(items))
	}
	gate.Await(t, 2)
	thread := readThread(t, addr, sum.ID)
	if items := thread.Items; len(items) != 1 || !slices.Equal(messages(items), []string{"user: What are these?"}) {
		t.Errorf("the thread read during the handoff holds %d items, want the message alone", len(items))
	}
	if h := thread.Session.Handoff; h == nil || *h != want || thread.Session.State != chat.Running {
		t.Errorf("the session read during the handoff = %+v, want it running with the handoff", thread.Session)
	}
	if h := listed(t, addr)[sum.ID].Handoff; h == nil || *h != want {
		t.Errorf("the session listed during the handoff has %+v, want %+v", h, want)
	}
	if n := len(agent.all()); n != 0 {
		t.Errorf("the model got %d requests during the handoff, want none", n)
	}

	gate.Open()
	rest := s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
	over := slices.IndexFunc(rest, func(d delivered) bool {
		return d.event.Type == chat.TypeUpdated && stateOf(t, d).State == chat.Running && stateOf(t, d).Handoff == nil
	})
	if over < 0 || slices.ContainsFunc(rest[over:], func(d delivered) bool { return stateOf(t, d).Handoff != nil }) {
		t.Errorf("the handoff's end wasn't published while the answer ran, for good: %s", describe(rest))
	}
	if h := readThread(t, addr, sum.ID).Session.Handoff; h != nil {
		t.Errorf("the ended answer's session still has the handoff %+v", *h)
	}
	items := readThread(t, addr, sum.ID).Items
	shown := []string{"Ran: A gray square.", "Ran: A gray square.", "Ran: Hello from the clip."}
	if got := shownOutputs(t, addr, items); !slices.Equal(got, shown) {
		t.Errorf("the handoff's outputs show %q, want %q", got, shown)
	}
	if got := shownOutputs(t, addr, appendedItems(t, rest)); !slices.Equal(got, shown) {
		t.Errorf("the handoff's outputs streamed %q, want %q", got, shown)
	}
	if n, m := len(calls(items, "describe_image")), len(calls(items, "transcribe_audio")); n != 2 || m != 1 || len(items) != 8 {
		t.Errorf("the thread has %d describe_image and %d transcribe_audio calls in %d items, want 2 and 1 in 8", n, m, len(items))
	}
	reqs := agent.all()
	if len(reqs) != 1 || !slices.Equal(toolText(reqs[0]), []string{"A gray square.", "A gray square.", "Hello from the clip."}) {
		t.Errorf("the model got %d requests, want one with the three results", len(reqs))
	}
	if v, a := vision.all(), audio.all(); len(v) != 2 || v[0].Model != "vision" || len(a) != 1 || a[0].Model != "audio" || !slices.Equal(sentClips(a[0]), []string{clip}) {
		t.Errorf("vision got %d requests and audio %d, want 2 and 1, each asking for its own model", len(v), len(a))
	}
	if got := seeing.Requests()[0].Header.Get("Authorization"); got != "Bearer key" {
		t.Errorf("vision's request is authorized by %q, want the gateway's token", got)
	}
}

func TestMedia_AStoppedHandoffNeitherLosesNorRepeatsAMessage(t *testing.T) {
	gate, agent, vision := &aitest.Gate{}, &requests{}, &requests{}
	cfg := bothAliases(t, func(req aitest.ChatRequest) aitest.Reply {
		agent.add(req)
		if req.Arrival == 1 {
			reply := calling(t, fcall{"look", "{}"})
			reply.Hold, reply.HoldAfter = gate, 1
			return reply
		}
		return aitest.ChatReply{Text: "Done."}
	})
	held := &aitest.Gate{}
	cfg.Models.Vision.BaseURL = serveModel(t, vision, func(ctx context.Context, _ aitest.ChatRequest) aitest.Reply {
		_ = held.Wait(ctx)
		return aitest.ChatReply{Text: "A gray square."}
	}).URL()
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	img := protocol.DataURL("image/png", picture(t, "image/png"))
	post(t, addr, sum.ID, chat.Message{Text: "One"})
	gate.Await(t, 1)
	post(t, addr, sum.ID, chat.Message{Text: "Two", Images: []string{img}})
	gate.Open()
	held.Await(t, 1)

	during := readThread(t, addr, sum.ID)
	if want := []string{"user: One", "user: Two"}; !slices.Equal(messages(during.Items), want) || len(during.Session.Queued) != 0 || during.Session.Handoff == nil {
		t.Errorf("during the handoff the thread = %q with %d queued, want %q with none", messages(during.Items), len(during.Session.Queued), want)
	}
	if late := post(t, addr, sum.ID, chat.Message{Text: "Three"}); !reflect.DeepEqual(late.Queued, []chat.Queued{{Text: "Three"}}) {
		t.Errorf("a message sent during the handoff leaves %+v queued, want it alone", late.Queued)
	}
	stop(t, addr, sum.ID)
	got := s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
	done := stateOf(t, got[len(got)-1])
	if done.Handoff != nil || done.Failure != "" || len(done.Unsent) != 1 || done.Unsent[0].Text != "Three" {
		t.Errorf("the stopped session = %+v, want no handoff, no failure, and only the last message unsent", done)
	}
	items := readThread(t, addr, sum.ID).Items
	if want := []string{"user: One", "user: Two"}; !slices.Equal(messages(items), want) || len(calls(items, "describe_image")) != 0 {
		t.Errorf("the stopped session's thread = %q with %d handoff calls, want %q with none", messages(items), len(calls(items, "describe_image")), want)
	}

	held.Open()
	post(t, addr, sum.ID, chat.Message{Text: done.Unsent[0].Text})
	s.until(t, "the next answer to end", settled(t, sum.ID, chat.Done))
	items = readThread(t, addr, sum.ID).Items
	if want := []string{"user: One", "user: Two", "user: Three", "assistant: Done."}; !slices.Equal(messages(items), want) {
		t.Errorf("the thread after the next message = %q, want %q", messages(items), want)
	}
	if n := len(calls(items, "describe_image")); n != 1 || len(vision.all()) != 2 {
		t.Errorf("the next answer made %d handoff calls and vision got %d requests in all, want the stopped one asked again", n, len(vision.all()))
	}
}

func TestMedia_AWaitingMessageTheNextAnswerCantStartOnIsUnsent(t *testing.T) {
	gate := &aitest.Gate{}
	r := start(t, model(t, func(aitest.ChatRequest) aitest.Reply {
		return aitest.ChatReply{Chunks: []string{"First", "."}, Hold: gate, HoldAfter: 1}
	}))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	post(t, addr, sum.ID, chat.Message{Text: "One"})
	gate.Await(t, 1)
	post(t, addr, sum.ID, chat.Message{Text: "Two"})
	space := filepath.Join(os.Getenv("HOME"), "agent", "harness-lab", sum.ID)
	if err := os.RemoveAll(space); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(space, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	gate.Open()

	got := s.until(t, "the next answer to fail", settled(t, sum.ID, chat.Done))
	last := stateOf(t, got[len(got)-1])
	if last.Failure == "" || len(last.Unsent) != 1 || last.Unsent[0].Text != "Two" {
		t.Errorf("the session = %+v, want a failure and the message that waited unsent", last)
	}
	if want := []string{"user: One", "assistant: First."}; !slices.Equal(messages(readThread(t, addr, sum.ID).Items), want) {
		t.Errorf("thread = %q, want %q", messages(readThread(t, addr, sum.ID).Items), want)
	}
}

func TestMedia_AFailedHandoffRanAndTheAnswerGoesOn(t *testing.T) {
	agent := &requests{}
	cfg := bothAliases(t, echoes(agent))
	cfg.Models.Vision.BaseURL = serveModel(t, &requests{}, func(context.Context, aitest.ChatRequest) aitest.Reply {
		return aitest.ErrorReply{Status: http.StatusBadRequest, Message: "no"}
	}).URL()
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	post(t, addr, sum.ID, chat.Message{Text: "Look", Images: []string{protocol.DataURL("image/png", picture(t, "image/png"))}})
	got := s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
	last := stateOf(t, got[len(got)-1])
	if last.Failure != "" || last.Handoff != nil {
		t.Errorf("the session = %+v, want no failure and no handoff", last)
	}
	out := shownOutputs(t, addr, readThread(t, addr, sum.ID).Items)
	if len(out) != 1 || !strings.HasPrefix(out[0], `Ran: {"error":`) || len(agent.all()) != 1 {
		t.Errorf("the outputs show %q after %d model calls, want the failure, Ran, after one", out, len(agent.all()))
	}
}

func lookalike(t *testing.T, calls ...fcall) aitest.Reply {
	t.Helper()
	reply := calling(t, calls...)
	for i := range reply.Frames {
		reply.Frames[i].Data = strings.ReplaceAll(reply.Frames[i].Data, "call-x", "handoff_x")
	}
	return reply
}

func TestMedia_PolicyDecidesAFollowUpAndNotTheHandoff(t *testing.T) {
	for name, c := range map[string]struct {
		rule    *policy.Rule
		follow  string
		visions int
	}{
		"no rule":  {nil, "Ran: A gray square.", 2},
		"a denial": {&policy.Rule{Tool: "describe_image", Effect: policy.Deny}, "Refused: ", 1},
	} {
		t.Run(name, func(t *testing.T) {
			vision := &requests{}
			cfg := bothAliases(t, func(req aitest.ChatRequest) aitest.Reply {
				if req.Arrival == 1 {
					return lookalike(t, fcall{"describe_image", `{"image":1,"question":"What color?"}`})
				}
				return aitest.ChatReply{Text: "Gray."}
			})
			describing(t, cfg, vision)
			if c.rule != nil {
				labRule(t, cfg.Data.Dir, *c.rule)
			}
			r := start(t, cfg)
			addr := waitForReady(t, r.log)
			sum := createSession(t, addr)
			s := follow(t, addr, "")
			post(t, addr, sum.ID, chat.Message{Text: "Look", Images: []string{protocol.DataURL("image/png", picture(t, "image/png"))}})
			s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
			items := readThread(t, addr, sum.ID).Items
			if ids := calls(items, "describe_image"); len(ids) != 2 || !strings.HasPrefix(ids[0], "handoff_") || ids[1] != "handoff_x" {
				t.Fatalf("the describe_image calls have ids %q, want the handoff's, then the model's lookalike", ids)
			}
			out := shownOutputs(t, addr, items)
			if len(out) != 2 || out[0] != "Ran: A gray square." || !strings.HasPrefix(out[1], c.follow) {
				t.Errorf("the outputs show %q, want the handoff's Ran, then %q", out, c.follow)
			}
			if reqs := vision.all(); len(reqs) != c.visions || !strings.HasSuffix(lastUser(reqs[0]), "Look") || c.visions == 2 && lastUser(reqs[1]) != "What color?" {
				t.Errorf("vision was asked %q, want %d questions, the model's own last", userTexts(reqs), c.visions)
			}
		})
	}
}

func TestMedia_AnOutputStoredWithNoCallNamedIsNotAHandoffs(t *testing.T) {
	cfg := model(t, says("Hi."))
	st, err := jsonl.Open(filepath.Join(cfg.Data.Dir, "store"))
	if err != nil {
		t.Fatal(err)
	}
	sess, err := session.Sessions{Streams: st.Streams()}.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sess.Append(t.Context(), session.Item{Item: protocol.FunctionCall{CallID: "handoff_x", Name: "look", Arguments: "{}"}},
		session.Response{Call: 1, Model: "agent"}, session.Item{Item: protocol.FunctionCallOutput{CallID: "handoff_x", Output: "Seen."}}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	if got, want := shownOutputs(t, addr, readThread(t, addr, sess.ID()).Items), []string{"<nil>: Seen."}; !slices.Equal(got, want) {
		t.Errorf("the output shows %q, want %q", got, want)
	}
}

func TestMedia_FSViewIsOfferedToAModelWhoseImagesAreDescribed(t *testing.T) {
	for _, vision := range []bool{false, true} {
		for _, alias := range []string{config.AliasAgent, config.AliasFrontier} {
			t.Run(fmt.Sprintf("%s, vision %t", alias, vision), func(t *testing.T) {
				seen, described := &requests{}, &requests{}
				cfg := bothAliases(t, script(t, seen, map[string][]fcall{"View it": {{"fs_view", `{"path":"word.png"}`}}}))
				if vision {
					describing(t, cfg, described)
				}
				r := start(t, cfg)
				addr := waitForReady(t, r.log)
				sum := createSession(t, addr)
				space := filepath.Join(os.Getenv("HOME"), "agent", "harness-lab", sum.ID)
				if err := os.MkdirAll(space, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(space, "word.png"), picture(t, "image/png"), 0o600); err != nil {
					t.Fatal(err)
				}
				setSettings(t, addr, sum.ID, chat.Settings{Model: alias})
				s := follow(t, addr, "")
				sendMessage(t, addr, sum.ID, "View it")
				s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))

				takes := alias == config.AliasFrontier
				reqs := seen.all()
				tools := offered(t, reqs[0])
				if slices.Contains(tools, "fs_view") != (takes || vision) || slices.Contains(tools, "describe_image") != (vision && !takes) {
					t.Errorf("the answer is offered %q; want fs_view %t and describe_image %t", tools, takes || vision, vision && !takes)
				}
				want := 0
				if vision && !takes {
					want = 1
				}
				last := toolText(reqs[len(reqs)-1])
				if n := len(described.all()); n != want || slices.Contains(last, "A gray square.") != (want == 1) {
					t.Errorf("vision described %d images and the model's last request holds %q, want %d described", n, last, want)
				}
			})
		}
	}
}

func TestMedia_SummariesCountTheUnsentMediaAndTheRouteGivesItWhole(t *testing.T) {
	gate := &aitest.Gate{}
	r := start(t, bothAliases(t, func(aitest.ChatRequest) aitest.Reply {
		return aitest.ChatReply{Chunks: []string{"Half", " way"}, Hold: gate, HoldAfter: 1}
	}))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	if code, body := do(t, t.Context(), http.MethodGet, addr, "/api/sessions/"+sum.ID+"/unsent", nil); code != http.StatusOK || string(bytes.TrimSpace(body)) != `{"messages":[]}` {
		t.Errorf("GET unsent of a session with none = %d %s, want 200 with no messages", code, body)
	}
	s := follow(t, addr, "")
	img, clip := protocol.DataURL("image/png", picture(t, "image/png")), clipURL(wav(4, 4))
	post(t, addr, sum.ID, chat.Message{Text: "Go"})
	gate.Await(t, 1)
	post(t, addr, sum.ID, chat.Message{Text: "Then this", Images: []string{img}, Clips: []string{clip}})
	stop(t, addr, sum.ID)
	got := s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))

	want := []chat.Queued{{Text: "Then this", Images: 1, Clips: 1}}
	_, listed := do(t, t.Context(), http.MethodGet, addr, "/api/sessions", nil)
	_, read := do(t, t.Context(), http.MethodGet, addr, "/api/sessions/"+sum.ID, nil)
	for name, body := range map[string][]byte{"the update": got[len(got)-1].event.Data, "the list": listed, "the read": read} {
		if bytes.Contains(body, []byte(img)) || bytes.Contains(body, []byte(clip)) {
			t.Errorf("%s carries the unsent message's media", name)
		}
	}
	if unsent := stateOf(t, got[len(got)-1]).Unsent; !reflect.DeepEqual(unsent, want) {
		t.Errorf("the update counts %+v unsent, want %+v", unsent, want)
	}
	if unsent := decode[chat.Listing](t, listed).Sessions[0].Unsent; !reflect.DeepEqual(unsent, want) {
		t.Errorf("the list counts %+v unsent, want %+v", unsent, want)
	}
	if unsent := decode[chat.Thread](t, read).Session.Unsent; !reflect.DeepEqual(unsent, want) {
		t.Errorf("the read counts %+v unsent, want %+v", unsent, want)
	}
	whole := unsentOf(t, addr, sum.ID)
	if len(whole) != 1 || whole[0].Text != "Then this" || !slices.Equal(whole[0].Images, []string{img}) || !slices.Equal(whole[0].Clips, []string{clip}) {
		t.Errorf("GET unsent = %d messages, want the one that waited, with its image and its clip", len(whole))
	}
	if code, body := do(t, t.Context(), http.MethodGet, addr, "/api/sessions/01a00000-0000-7000-8000-000000000000/unsent", nil); code != http.StatusNotFound {
		t.Errorf("GET unsent of no session = %d %s, want 404", code, body)
	}
}

func TestMedia_AMessagePastFourWaitingIsRefusedAndTheUnsentStayWithinThem(t *testing.T) {
	gate := &aitest.Gate{}
	r := start(t, bothAliases(t, func(aitest.ChatRequest) aitest.Reply {
		return aitest.ChatReply{Chunks: []string{"Half", " way"}, Hold: gate, HoldAfter: 1}
	}))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	img := protocol.DataURL("image/png", picture(t, "image/png"))
	post(t, addr, sum.ID, chat.Message{Text: "Go"})
	gate.Await(t, 1)
	for i := range 4 {
		post(t, addr, sum.ID, chat.Message{Text: fmt.Sprintf("Waiting %d", i+1), Images: []string{img}})
	}
	code, body := do(t, t.Context(), http.MethodPost, addr, "/api/sessions/"+sum.ID+"/messages", chat.Message{Text: "Waiting 5", Images: []string{img}})
	if p := decode[map[string]any](t, body); code != http.StatusConflict || p["detail"] != chat.ErrQueueFull.Error() {
		t.Errorf("POST of a fifth waiting message = %d %s, want 409 saying %q", code, body, chat.ErrQueueFull)
	}

	stop(t, addr, sum.ID)
	got := s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
	if unsent := stateOf(t, got[len(got)-1]).Unsent; len(unsent) != 4 || unsent[3].Text != "Waiting 4" {
		t.Errorf("the stopped session counts %+v unsent, want the four that waited", unsent)
	}
	if whole := unsentOf(t, addr, sum.ID); len(whole) != 4 {
		t.Errorf("GET unsent = %d messages, want the four that waited", len(whole))
	}
	gate.Open()
	if next := post(t, addr, sum.ID, chat.Message{Text: "Again", Images: []string{img}}); next.State != chat.Running || len(next.Unsent) != 0 {
		t.Errorf("the next message's summary = %+v, want running with nothing unsent", next)
	}
	if whole := unsentOf(t, addr, sum.ID); len(whole) != 0 {
		t.Errorf("GET unsent after the next message = %d messages, want none", len(whole))
	}
}

func TestMedia_AFollowUpsOutputIsNotClearedOnAnAliasThatTakesImages(t *testing.T) {
	cfg := bothAliases(t, func(req aitest.ChatRequest) aitest.Reply {
		if req.Arrival == 1 {
			return calling(t, fcall{"describe_image", `{"image":1,"question":"What color?"}`})
		}
		return aitest.ChatReply{Text: strings.Repeat("Gray. ", 15_000), PromptTokens: 30_000, CompletionTokens: 1, TotalTokens: 30_001}
	})
	seen := strings.Repeat("A gray square. ", 20)
	cfg.Models.Vision.BaseURL = serveModel(t, &requests{}, func(context.Context, aitest.ChatRequest) aitest.Reply {
		return aitest.ChatReply{Text: seen}
	}).URL()
	cfg.Models.Frontier.Window = new(40_000)
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	post(t, addr, sum.ID, chat.Message{Text: "Look", Images: []string{protocol.DataURL("image/png", picture(t, "image/png"))}})
	s.until(t, "the first answer to end", settled(t, sum.ID, chat.Done))
	setSettings(t, addr, sum.ID, chat.Settings{Model: config.AliasFrontier})
	post(t, addr, sum.ID, chat.Message{Text: "And now?"})
	s.until(t, "the answer on frontier to end", settled(t, sum.ID, chat.Done))
	items := readThread(t, addr, sum.ID).Items
	if !slices.ContainsFunc(items, func(it chat.Item) bool { return it["type"] == "compaction" }) {
		t.Error("frontier's context wasn't compacted, want it past its limit")
	}
	ran := "Ran: " + strings.TrimSpace(seen)
	if out := shownOutputs(t, addr, items); !slices.Equal(out, []string{ran, ran}) {
		t.Errorf("the outputs show %.40q, want neither cleared", out)
	}
}
