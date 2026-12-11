package media_test

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"iter"
	"net/http"
	"reflect"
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
	"github.com/JaimeStill/spike-go-harness/media"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	describe = "Describe this image in detail for someone who can't see it, and transcribe all of its text exactly."
	serving  = "\n\nGive the most detail on what this message from the person asks about:\n\n"
)

type call struct {
	id, name, args string
}

func callFrames(t *testing.T, calls ...call) []aitest.Frame {
	t.Helper()
	var made []any
	for i, c := range calls {
		made = append(made, map[string]any{
			"index": i, "id": c.id, "type": "function", "function": map[string]any{"name": c.name, "arguments": c.args},
		})
	}
	var frames []aitest.Frame
	for _, choice := range []map[string]any{
		{"index": 0, "delta": map[string]any{"role": "assistant", "tool_calls": made}},
		{"index": 0, "delta": map[string]any{}, "finish_reason": "tool_calls"},
	} {
		b, err := json.Marshal(map[string]any{"id": "chatcmpl-1", "object": "chat.completion.chunk", "model": "agent", "choices": []any{choice}})
		if err != nil {
			t.Fatal(err)
		}
		frames = append(frames, aitest.Frame{Data: string(b)})
	}
	return append(frames, aitest.Frame{Data: "[DONE]"})
}

func calling(t *testing.T, calls ...call) aitest.Reply {
	t.Helper()
	return aitest.RawReply{Frames: callFrames(t, calls...)}
}

func saying(text string) aitest.Reply { return aitest.ChatReply{Text: text} }

type model struct {
	client *ai.Client
	mu     sync.Mutex
	got    []aitest.ChatRequest
}

func (m *model) requests() []aitest.ChatRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.got)
}

func (m *model) reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.got = nil
}

func serve(t *testing.T, opts ai.Options, answer func(context.Context, aitest.ChatRequest) aitest.Reply) *model {
	t.Helper()
	m := &model{}
	e := aitest.Serve(t, aitest.Routes{ChatCompletions: func(ctx context.Context, req aitest.ChatRequest) aitest.Reply {
		m.mu.Lock()
		m.got = append(m.got, req)
		m.mu.Unlock()
		return answer(ctx, req)
	}})
	m.client = dial(t, e.URL(), &http.Transport{DisableKeepAlives: true}, opts)
	return m
}

func dial(t *testing.T, url string, transport http.RoundTripper, opts ai.Options) *ai.Client {
	t.Helper()
	client, err := ai.New(url, &http.Client{Transport: transport}, completions.New(completions.Options{}), opts)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func script(t *testing.T, replies ...aitest.Reply) *model {
	t.Helper()
	return serve(t, ai.Options{}, func(_ context.Context, req aitest.ChatRequest) aitest.Reply {
		return replies[min(req.Arrival, len(replies))-1]
	})
}

func shown(t *testing.T, req aitest.ChatRequest) string {
	t.Helper()
	if len(req.Messages) != 1 || len(req.Messages[0].Images) != 1 {
		t.Errorf("vision got %+v, want one message with one image", req.Messages)
		return ""
	}
	return string(req.Messages[0].Images[0].Data)
}

func seeing(t *testing.T) *model {
	t.Helper()
	return serve(t, ai.Options{}, func(_ context.Context, req aitest.ChatRequest) aitest.Reply {
		return saying("saw " + shown(t, req))
	})
}

func questions(t *testing.T, vision *model) map[string][]string {
	t.Helper()
	asked := map[string][]string{}
	for _, req := range vision.requests() {
		if req.Model != "vision" {
			t.Errorf("a request names model %q, want vision", req.Model)
		}
		name := shown(t, req)
		asked[name] = append(asked[name], req.Messages[0].Text)
	}
	return asked
}

func checkAsked(t *testing.T, vision *model, want map[string][]string) {
	t.Helper()
	if got := questions(t, vision); !reflect.DeepEqual(got, want) {
		t.Errorf("vision was asked %q, want %q", got, want)
	}
}

func text(s string) protocol.ContentPart { return protocol.InputText{Text: s} }

func picture(name string) protocol.ContentPart {
	return protocol.InputImage{ImageURL: protocol.DataURL("image/png", []byte(name))}
}

func user(parts ...protocol.ContentPart) protocol.Message {
	return protocol.Message{Role: protocol.RoleUser, Content: parts}
}

func create(t *testing.T, items ...protocol.Item) *session.Session {
	t.Helper()
	s, err := session.Sessions{Streams: &memory.Streams{}, ScratchDir: t.TempDir()}.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	add(t, s, items...)
	return s
}

func add(t *testing.T, s *session.Session, items ...protocol.Item) {
	t.Helper()
	for _, item := range items {
		if _, err := s.Append(t.Context(), session.Item{Item: item}); err != nil {
			t.Fatal(err)
		}
	}
}

type harness struct {
	text    *ai.Client
	vision  media.Model
	audio   media.Model
	opts    media.Options
	before  []hook.Hooks
	trusted []tool.Source
	agent   agent.Agent
}

func over(text, vision *model) harness {
	return harness{text: text.client, vision: media.Model{Client: vision.client, Name: "vision"}}
}

func (h harness) run(ctx context.Context, s *session.Session, input ...protocol.Item) iter.Seq2[agent.Event, error] {
	hooks, source := media.Models{Vision: h.vision, Audio: h.audio}.Answer(s, h.opts)
	a := h.agent
	a.Client, a.Model, a.MaxCalls, a.Images, a.Audio = h.text, "agent", 4, h.opts.Images, h.opts.Audio
	a.Hooks = append(slices.Clone(h.before), hooks)
	a.Trusted = append(slices.Clone(h.trusted), source)
	return a.Run(ctx, agent.Answer{Session: s, Input: input})
}

func (h harness) answer(t *testing.T, s *session.Session, input ...protocol.Item) agent.Result {
	t.Helper()
	var r agent.Result
	for e, err := range h.run(t.Context(), s, input...) {
		if err != nil {
			t.Fatal(err)
		}
		if end, ok := e.(agent.AnswerEnd); ok {
			r = end.Result
		}
	}
	return r
}

type described struct {
	Image    int    `json:"image"`
	Question string `json:"question"`
}

func told(out protocol.FunctionCallOutput) string {
	texts := []string{}
	if out.Output != "" {
		texts = append(texts, out.Output)
	}
	for _, part := range out.OutputParts {
		texts = append(texts, partText(part))
	}
	return strings.Join(texts, "+")
}

func partText(part protocol.ContentPart) string {
	switch part := part.(type) {
	case protocol.InputText:
		return part.Text
	case protocol.OutputText:
		return part.Text
	case protocol.InputImage:
		return "an image"
	case protocol.InputAudio:
		return "a clip"
	}
	return fmt.Sprintf("%T", part)
}

func transcript(t *testing.T, s *session.Session) []string {
	t.Helper()
	var lines []string
	names := map[string]string{}
	for _, item := range s.Items() {
		switch item := item.(type) {
		case protocol.Message:
			texts := []string{}
			for _, part := range item.Content {
				texts = append(texts, partText(part))
			}
			lines = append(lines, string(item.Role)+": "+strings.Join(texts, "+"))
		case protocol.FunctionCall:
			if names[item.CallID] != "" {
				t.Errorf("call id %q is used twice", item.CallID)
			}
			names[item.CallID] = item.Name
			if item.Name == "describe_image" {
				var args described
				if err := json.Unmarshal([]byte(item.Arguments), &args); err != nil {
					t.Fatal(err)
				}
				names[item.CallID] = fmt.Sprintf("describe %d", args.Image)
			}
			if item.Name == "transcribe_audio" {
				names[item.CallID] = "transcribe " + item.Arguments
			}
			lines = append(lines, "call "+names[item.CallID])
		case protocol.FunctionCallOutput:
			lines = append(lines, names[item.CallID]+" gave "+told(item))
		}
	}
	return lines
}

func checkTranscript(t *testing.T, s *session.Session, want ...string) {
	t.Helper()
	if got := transcript(t, s); !slices.Equal(got, want) {
		t.Errorf("the session holds\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func showing(name string, parts ...protocol.ContentPart) tool.Source {
	return tool.List{{Name: name, Facts: tool.Facts{ReadOnly: true}, Run: func(context.Context, tool.Call) (tool.Result, error) {
		return tool.Result{Parts: slices.Clone(parts)}, nil
	}}}
}

type inProcess func(req *http.Request) (*http.Response, error)

func (f inProcess) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer func() { _ = req.Body.Close() }()
	}
	return f(req)
}

func respond(status int, contentType, body string) *http.Response {
	return &http.Response{
		StatusCode: status, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: http.Header{"Content-Type": {contentType}}, Body: io.NopCloser(strings.NewReader(body)),
	}
}

func completion(text string) *http.Response {
	return respond(http.StatusOK, "application/json",
		fmt.Sprintf(`{"id":"chatcmpl-1","model":"vision","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":%q}}]}`, text))
}

func streamed(text string) *http.Response {
	return respond(http.StatusOK, "text/event-stream", fmt.Sprintf(
		"data: {\"id\":\"chatcmpl-1\",\"model\":\"agent\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":%q},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", text))
}
