package agent_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/tool"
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
	if b.names == nil {
		b.names = map[string]string{}
	}
	b.names[key] = name
	b.mu.Unlock()
	if strings.HasPrefix(name, "lost") {
		return nil
	}
	return b.Blobs.Put(ctx, key, strings.NewReader(name))
}

func (b *lossyBlobs) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	b.mu.Lock()
	b.opened = append(b.opened, b.names[key])
	broken := b.broken
	b.mu.Unlock()
	if broken != nil {
		return nil, broken
	}
	return b.Blobs.Open(ctx, key)
}

func (b *lossyBlobs) lose(t *testing.T, name string) {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	for key, held := range b.names {
		if held == name {
			if err := b.Delete(t.Context(), key); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func (b *lossyBlobs) take() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	opened := b.opened
	b.opened = nil
	return opened
}

func lossy(t *testing.T, items ...protocol.Item) (*session.Session, *lossyBlobs) {
	t.Helper()
	blobs := &lossyBlobs{}
	return create(t, session.Sessions{Streams: &memory.Streams{}, Blobs: blobs, ScratchDir: t.TempDir()}, items...), blobs
}

func missingImage(number int) string {
	return fmt.Sprintf("[image %d not sent: its file is missing]", number)
}

func missingClip(number int) string {
	return fmt.Sprintf("[clip %d not sent: its file is missing]", number)
}

type starter struct {
	agent   agent.Agent
	replies []aitest.Reply
	calls   int
	start   func(t *testing.T, a agent.Agent, s *session.Session) iter.Seq2[agent.Event, error]
}

func starters(t *testing.T) map[string]starter {
	t.Helper()
	asked := toolReply(t, call{"c9", "lookup", `{"q":"x"}`})
	tools := sources(lookup(new([]string)))
	run := func(t *testing.T, a agent.Agent, s *session.Session) iter.Seq2[agent.Event, error] {
		return a.Run(t.Context(), agent.Answer{Session: s, Input: []protocol.Item{user("go on")}})
	}
	return map[string]starter{
		"a first call and a later one": {agent.Agent{MaxCalls: 2, Trusted: tools}, []aitest.Reply{asked, textReply(t, "Done.")}, 2, run},
		"a call sent three times":      {agent.Agent{MaxCalls: 1, MaxRepeats: 2}, []aitest.Reply{dropped(asked, 1), dropped(asked, 1), textReply(t, "Done.")}, 1, run},
		"a forced call":                {agent.Agent{MaxCalls: 1, Trusted: tools, FinalTool: "lookup"}, []aitest.Reply{asked}, 1, run},
		"a resumed answer's call": {agent.Agent{MaxCalls: 1, Trusted: tools, Policy: policy.Rules{{Tool: "lookup", Effect: policy.Ask}}}, []aitest.Reply{textReply(t, "Done.")}, 1,
			func(t *testing.T, a agent.Agent, s *session.Session) iter.Seq2[agent.Event, error] {
				fc := protocol.FunctionCall{CallID: "c9", Name: "lookup", Arguments: `{"q":"x"}`}
				add(t, s, session.Item{Item: fc}, session.Stop{Pending: []session.Pending{{Call: fc, Arguments: []byte(fc.Arguments)}}})
				return a.Resume(t.Context(), agent.Answer{Session: s}, approving(t, s, "c9"))
			}},
		"an awaiting answer's call": {agent.Agent{MaxCalls: 1}, []aitest.Reply{textReply(t, "Done.")}, 1,
			func(t *testing.T, a agent.Agent, s *session.Session) iter.Seq2[agent.Event, error] {
				return a.Await(t.Context(), agent.Answer{Session: s}, starting("note", func(context.Context) []protocol.Item { return []protocol.Item{user("go on")} }))
			}},
		"an unfinished answer with nothing left to send": {agent.Agent{MaxCalls: 1}, nil, 0,
			func(t *testing.T, a agent.Agent, s *session.Session) iter.Seq2[agent.Event, error] {
				add(t, s, slices.Concat([]session.Data{session.Begin{}}, replied("Done."))...)
				return a.Run(t.Context(), agent.Answer{Session: s})
			}},
	}
}

func shownAndDrawn(image, sound, drawing string) []protocol.Item {
	return []protocol.Item{
		looking(protocol.InputText{Text: "look and listen"}, picture("image/png", image), clip(sound)),
		protocol.FunctionCall{CallID: "c1", Name: "draw", Arguments: `{}`},
		protocol.FunctionCallOutput{CallID: "c1", OutputParts: []protocol.ContentPart{protocol.InputText{Text: "drawn"}, picture("image/png", drawing)}},
	}
}

func TestEachModelCallLoadsTheMediaItSendsOnceAndNoOther(t *testing.T) {
	for name, c := range starters(t) {
		for _, images := range []bool{false, true} {
			for _, audio := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s, images %v, audio %v", name, images, audio), func(t *testing.T) {
					client, reqs := serve(t, c.replies...)
					s, blobs := lossy(t, shownAndDrawn("photo", "sound", "drawing")...)
					a := c.agent
					a.Client, a.Model, a.Images, a.Audio = client, "agent", images, audio
					answered(t, c.start(t, a, s))
					if len(reqs()) != len(c.replies) {
						t.Fatalf("requests = %d, want %d", len(reqs()), len(c.replies))
					}
					var each, want []string
					if images {
						each = append(each, "photo")
					}
					if audio {
						each = append(each, "sound")
					}
					if images {
						each = append(each, "drawing")
					}
					for range c.calls {
						want = append(want, each...)
					}
					if got := blobs.take(); !slices.Equal(got, want) {
						t.Errorf("the answer loaded %q, want %q", got, want)
					}
					for i, req := range reqs() {
						if len(sentImages(req.Messages)) > 0 != images || len(sentClips(req.Messages)) > 0 != audio {
							t.Errorf("request %d sends %d images and %d clips, want them as the agent takes them", i+1, len(sentImages(req.Messages)), len(sentClips(req.Messages)))
						}
					}
				})
			}
		}
	}
}

func TestMissingMediaIsANoteAndTheAnswerGoesOn(t *testing.T) {
	for name, c := range starters(t) {
		for _, takes := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, taken %v", name, takes), func(t *testing.T) {
				client, reqs := serve(t, c.replies...)
				s, _ := lossy(t, shownAndDrawn("lost photo", "lost sound", "lost drawing")...)
				a := c.agent
				a.Client, a.Model, a.Images, a.Audio = client, "agent", takes, takes
				r := answered(t, c.start(t, a, s))
				photo, sound, drawn := imageNote(1), clipNote(1), imageNote(2)
				message, output := messageEntry(t, s, "look and listen"), outputEntry(t, s, "c1")
				held := []agent.Withheld{{Entry: message, Images: 1, Clips: 1}, {Entry: output, Images: 1}}
				if takes {
					photo, sound, drawn = missingImage(1), missingClip(1), missingImage(2)
					held = []agent.Withheld{{Entry: message, MissingImages: 1, MissingClips: 1}, {Entry: output, MissingImages: 1}}
				}
				for i, req := range reqs() {
					if got, want := sentTexts(req)[:4], []string{"user: look and listen" + photo + sound, "assistant: ", "tool: drawn\n" + drawn}; !slices.Equal(got[:3], want) || strings.Contains(got[3], "Image") {
						t.Errorf("request %d sends %q, want %q and no message of images", i+1, got, want)
					}
				}
				var want []agent.MediaWithheld
				for n := range c.calls {
					want = append(want, agent.MediaWithheld{Call: n + 1, Entries: held})
				}
				if got := withheldEvents(r); !reflect.DeepEqual(got, want) {
					t.Errorf("yielded %+v, want %+v", got, want)
				}
			})
		}
	}
}

func TestWhatIsNotMissingIsSentBesideTheNotes(t *testing.T) {
	client, reqs := serve(t, textReply(t, "Done."))
	s, _ := lossy(t,
		looking(protocol.InputText{Text: "first"}, picture("image/png", "one"), clip("lost a"), picture("image/png", "lost two"), clip("b")),
		protocol.FunctionCall{CallID: "c1", Name: "draw", Arguments: `{}`},
		protocol.FunctionCall{CallID: "c2", Name: "shoot", Arguments: `{}`},
		protocol.FunctionCall{CallID: "c3", Name: "scan", Arguments: `{}`},
		protocol.FunctionCallOutput{CallID: "c1", OutputParts: []protocol.ContentPart{picture("image/png", "lost three"), protocol.InputText{Text: "drawn"}, picture("image/png", "four")}},
		protocol.FunctionCallOutput{CallID: "c2", OutputParts: []protocol.ContentPart{picture("image/png", "lost five")}},
		protocol.FunctionCallOutput{CallID: "c3", OutputParts: []protocol.ContentPart{picture("image/png", "six")}},
	)
	r := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Images: true, Audio: true}.Run(t.Context(), agent.Answer{Session: s, Input: []protocol.Item{user("go on")}}))
	msgs := reqs()[0].Messages
	want := []string{
		"user: first" + missingClip(1) + missingImage(2), "assistant: ",
		"tool: " + missingImage(3) + "\ndrawn\n[image 4: sent in a user message after the tool outputs]",
		"tool: " + missingImage(5),
		"tool: [image 1: sent in a user message after the tool outputs]",
		"user: Image 4 from tool draw, call c1:Image 1 from tool scan, call c3:",
		"user: go on",
	}
	if got := sentTexts(reqs()[0]); !slices.Equal(got, want) {
		t.Errorf("sent %q, want %q", got, want)
	}
	if got, want := sentImages(msgs), []aitest.ChatImage{{MediaType: "image/png", Data: []byte("one")}, {MediaType: "image/png", Data: []byte("four")}, {MediaType: "image/png", Data: []byte("six")}}; !reflect.DeepEqual(got, want) {
		t.Errorf("sent images %+v, want %+v", got, want)
	}
	if got, want := sentClips(msgs), []aitest.ChatAudio{{Format: "wav", Data: []byte("b")}}; !reflect.DeepEqual(got, want) {
		t.Errorf("sent clips %+v, want %+v", got, want)
	}
	wantEvents := []agent.MediaWithheld{{Call: 1, Entries: []agent.Withheld{
		{Entry: messageEntry(t, s, "first"), MissingImages: 1, MissingClips: 1},
		{Entry: outputEntry(t, s, "c1"), MissingImages: 1}, {Entry: outputEntry(t, s, "c2"), MissingImages: 1},
	}}}
	if got := withheldEvents(r); !reflect.DeepEqual(got, wantEvents) {
		t.Errorf("yielded %+v, want %+v", got, wantEvents)
	}
}

func TestAMissingClipIsToldApartFromAnImageTheModelDoesNotTake(t *testing.T) {
	client, reqs := serve(t, textReply(t, "Done."))
	s, blobs := lossy(t, looking(protocol.InputText{Text: "look"}, picture("image/png", "lost photo"), clip("lost sound")))
	r := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, Audio: true}.Run(t.Context(), agent.Answer{Session: s, Input: []protocol.Item{user("go on")}}))
	if got, want := sentTexts(reqs()[0])[0], "user: look"+imageNote(1)+missingClip(1); got != want {
		t.Errorf("sent %q, want %q", got, want)
	}
	if got, want := withheldEvents(r), []agent.MediaWithheld{{Call: 1, Entries: []agent.Withheld{{Entry: messageEntry(t, s, "look"), Images: 1, MissingClips: 1}}}}; !reflect.DeepEqual(got, want) {
		t.Errorf("yielded %+v, want %+v", got, want)
	}
	if got := blobs.take(); !slices.Equal(got, []string{"lost sound"}) {
		t.Errorf("the answer looked for %q, want the clip alone", got)
	}
}

func TestAMissingClipOfAnOutputSentAsItIsIsANote(t *testing.T) {
	client, reqs := serve(t, textReply(t, "Done."))
	s, _ := lossy(t,
		protocol.FunctionCall{CallID: "c1", Name: "record", Arguments: `{}`},
		protocol.FunctionCallOutput{CallID: "c1", OutputParts: []protocol.ContentPart{clip("lost sound")}},
	)
	r := answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1}.Run(t.Context(), agent.Answer{Session: s, Input: []protocol.Item{user("go on")}}))
	if got, want := sentTexts(reqs()[0]), []string{"assistant: ", "tool: " + missingClip(1), "user: go on"}; !slices.Equal(got, want) {
		t.Errorf("sent %q, want %q", got, want)
	}
	if got, want := withheldEvents(r), []agent.MediaWithheld{{Call: 1, Entries: []agent.Withheld{{Entry: outputEntry(t, s, "c1"), MissingClips: 1}}}}; !reflect.DeepEqual(got, want) {
		t.Errorf("yielded %+v, want %+v", got, want)
	}
}

func TestMediaLostMidAnswerIsReportedOnceAheadOfEachCallThatMissesIt(t *testing.T) {
	client, reqs := serve(t,
		toolReply(t, call{"c1", "lookup", `{"q":"x"}`}),
		dropped(toolReply(t, call{"c2", "lookup", `{"q":"x"}`}), 1),
		toolReply(t, call{"c2", "lookup", `{"q":"x"}`}),
		textReply(t, "Done."),
	)
	s, blobs := lossy(t, looking(protocol.InputText{Text: "look"}, picture("image/png", "photo")))
	a := agent.Agent{Client: client, Model: "agent", MaxCalls: 3, MaxRepeats: 1, Images: true, Trusted: sources(lookup(new([]string))),
		Hooks: []hook.Hooks{{BeforeModel: func(_ context.Context, call int, _ *protocol.Request) ([]protocol.Item, error) {
			if call == 1 {
				blobs.lose(t, "photo")
				return []protocol.Item{looking(protocol.InputText{Text: "added"}, picture("image/png", "lost two"), picture("image/png", "three"))}, nil
			}
			return nil, nil
		}}}}
	r := answered(t, a.Run(t.Context(), agent.Answer{Session: s, Input: []protocol.Item{user("go on")}}))
	look, added := messageEntry(t, s, "look"), messageEntry(t, s, "added")
	want := []agent.MediaWithheld{
		{Call: 1, Entries: []agent.Withheld{{Entry: added, MissingImages: 1}}},
		{Call: 2, Entries: []agent.Withheld{{Entry: look, MissingImages: 1}, {Entry: added, MissingImages: 1}}},
		{Call: 3, Entries: []agent.Withheld{{Entry: look, MissingImages: 1}, {Entry: added, MissingImages: 1}}},
	}
	if got := withheldEvents(r); !reflect.DeepEqual(got, want) || len(r.repeats) != 1 {
		t.Errorf("yielded %+v and %d repeats, want %+v and one repeat", got, len(r.repeats), want)
	}
	for i, e := range r.events {
		if e, ok := e.(agent.MediaWithheld); ok {
			if next, ok := r.events[i+1].(agent.ModelEvent); !ok || next.Call != e.Call {
				t.Errorf("MediaWithheld for call %d is followed by %T, want that call's first ModelEvent", e.Call, r.events[i+1])
			}
		}
	}
	var looks, adds []string
	for _, req := range reqs() {
		texts := sentTexts(req)
		looks, adds = append(looks, texts[0]), append(adds, texts[2])
	}
	lost := "user: look" + missingImage(1)
	if want := []string{"user: look", lost, lost, lost}; !slices.Equal(looks, want) {
		t.Errorf("the requests send the first message as %q, want %q", looks, want)
	}
	if want := slices.Repeat([]string{"user: added" + missingImage(2)}, 4); !slices.Equal(adds, want) {
		t.Errorf("the requests send the hook's message as %q, want %q", adds, want)
	}
}

func TestMediaThatCannotBeReadFailsTheAnswer(t *testing.T) {
	down := errors.New("the store is down")
	for name, c := range starters(t) {
		if c.calls == 0 {
			continue
		}
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, c.replies...)
			s, blobs := lossy(t, shownAndDrawn("photo", "sound", "drawing")...)
			blobs.broken = down
			a := c.agent
			a.Client, a.Model, a.Images = client, "agent", true
			r := collect(t, c.start(t, a, s))
			if !errors.Is(r.err, down) || len(reqs()) != 0 || len(withheldEvents(r)) != 0 {
				t.Errorf("the answer ended with %v after %d requests and %+v, want the store's error alone", r.err, len(reqs()), withheldEvents(r))
			}
		})
	}
}

type discarding struct{ replies []string }

func (d *discarding) RoundTrip(req *http.Request) (*http.Response, error) {
	if _, err := io.Copy(io.Discard, req.Body); err != nil {
		return nil, err
	}
	reply := d.replies[0]
	d.replies = d.replies[1:]
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(reply)), Request: req}, req.Body.Close()
}

func streamOf(r aitest.RawReply) string {
	var b strings.Builder
	for _, f := range r.Frames {
		b.WriteString("data: " + f.Data + "\n\n")
	}
	return b.String()
}

func heap() int64 {
	var m runtime.MemStats
	for range 3 {
		runtime.GC()
	}
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

func TestTheMediaACallSentIsNotHeldOnceItsReplyIsIn(t *testing.T) {
	const size = 16 << 20
	s := create(t, inMemory(t), looking(protocol.InputText{Text: "look"}, picture("image/png", strings.Repeat("a", size))))
	rt := &discarding{replies: []string{streamOf(toolReply(t, call{"c1", "measure", `{}`})), streamOf(textReply(t, "Done."))}}
	client, err := ai.New("http://model.test", &http.Client{Transport: rt}, completions.New(completions.Options{}), ai.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var grown int64
	before := heap()
	measure := tool.Tool{Name: "measure", Facts: tool.Facts{ReadOnly: true}, Run: func(context.Context, tool.Call) (tool.Result, error) {
		grown = heap() - before
		return tool.Text("measured"), nil
	}}
	answered(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 2, Images: true, Trusted: sources(measure)}.Run(t.Context(), agent.Answer{Session: s, Input: []protocol.Item{user("go on")}}))
	if len(rt.replies) != 0 {
		t.Fatalf("%d replies were not asked for", len(rt.replies))
	}
	if grown > size/4 {
		t.Errorf("the heap grew by %d KiB as the first call's tool ran, want the %d KiB image it sent gone", grown>>10, size>>10)
	}
}
