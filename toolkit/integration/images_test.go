//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"image"
	"image/png"
	"io"
	"iter"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/format"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/internal/live"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	seeing      = "Relative paths in a task are in your space. Answer in one or two sentences."
	imageNote   = "[image not sent: this model cannot receive images]"
	imageRuns   = 5
	measurement = 24
	pixel       = 12
	margin      = 4
)

var words = []string{"PLANET", "BRIDGE", "WALRUS", "COMET", "FOSSIL"}

var glyphs = map[rune][7]string{
	'A': {".###.", "#...#", "#...#", "#####", "#...#", "#...#", "#...#"},
	'B': {"####.", "#...#", "#...#", "####.", "#...#", "#...#", "####."},
	'C': {".###.", "#...#", "#....", "#....", "#....", "#...#", ".###."},
	'D': {"####.", "#...#", "#...#", "#...#", "#...#", "#...#", "####."},
	'E': {"#####", "#....", "#....", "####.", "#....", "#....", "#####"},
	'F': {"#####", "#....", "#....", "####.", "#....", "#....", "#...."},
	'G': {".###.", "#...#", "#....", "#.###", "#...#", "#...#", ".###."},
	'I': {".###.", "..#..", "..#..", "..#..", "..#..", "..#..", ".###."},
	'L': {"#....", "#....", "#....", "#....", "#....", "#....", "#####"},
	'M': {"#...#", "##.##", "#.#.#", "#.#.#", "#...#", "#...#", "#...#"},
	'N': {"#...#", "##..#", "#.#.#", "#..##", "#...#", "#...#", "#...#"},
	'O': {".###.", "#...#", "#...#", "#...#", "#...#", "#...#", ".###."},
	'P': {"####.", "#...#", "#...#", "####.", "#....", "#....", "#...."},
	'R': {"####.", "#...#", "#...#", "####.", "#.#..", "#..#.", "#...#"},
	'S': {".####", "#....", "#....", ".###.", "....#", "....#", "####."},
	'T': {"#####", "..#..", "..#..", "..#..", "..#..", "..#..", "..#.."},
	'U': {"#...#", "#...#", "#...#", "#...#", "#...#", "#...#", ".###."},
	'W': {"#...#", "#...#", "#...#", "#.#.#", "#.#.#", "##.##", "#...#"},
}

func render(word string) ([]byte, error) {
	letters := []rune(word)
	img := image.NewGray(image.Rect(0, 0, (2*margin+6*len(letters)-1)*pixel, (2*margin+7)*pixel))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	for n, letter := range letters {
		glyph, ok := glyphs[letter]
		if !ok {
			return nil, fmt.Errorf("no glyph draws %q", letter)
		}
		for y, row := range glyph {
			for x, cell := range row {
				if cell != '#' {
					continue
				}
				left, top := (margin+6*n+x)*pixel, (margin+y)*pixel
				for py := top; py < top+pixel; py++ {
					clear(img.Pix[py*img.Stride+left : py*img.Stride+left+pixel])
				}
			}
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

type sight struct {
	alias    live.Alias
	format   format.Format
	attempts int
	repeats  int
}

var (
	agentSight = sight{alias: live.Agent, attempts: 3, repeats: 1, format: completions.New(completions.Options{
		RefusedEfforts: []protocol.ReasoningEffort{protocol.ReasoningEffortNone, protocol.ReasoningEffortMinimal, protocol.ReasoningEffortXHigh, protocol.ReasoningEffortMax},
		NoAllowedTools: true,
	})}
	frontierSight = sight{alias: live.Frontier, attempts: 1, format: completions.New(completions.Options{})}
)

type glance struct {
	name     string
	on       sight
	images   bool
	attach   bool
	file     bool
	maxCalls int
	prompt   string
	holds    func(g *glimpse, o sighted)
}

type glimpse struct {
	*testing.T
	word   string
	image  []byte
	wire   *recorder
	tally  *tally
	broken bool
}

func (g *glimpse) fail(format string, a ...any) {
	g.Helper()
	g.broken = true
	g.Errorf(format, a...)
}

type sighted struct {
	err      error
	text     string
	calls    int
	views    int
	withheld []agent.ImagesWithheld
	sent     []chatSent
	usage    protocol.Usage
	took     time.Duration
}

func (o sighted) carried(image []byte) bool {
	return slices.ContainsFunc(o.sent, func(s chatSent) bool { return s.carries(image) })
}

func look(t *testing.T, gl glance) {
	t.Helper()
	on := gl.on
	t.Run(string(on.alias), func(t *testing.T) {
		base, token := os.Getenv(on.alias.Variable()), os.Getenv(live.TokenVariable)
		if *standIn {
			token = standInToken
		} else if base == "" {
			t.Skipf("%s is unset: set it to the %s alias's base URL, ending in /v1", on.alias.Variable(), on.alias)
		} else if token == "" {
			t.Skipf("%s is unset: run `mise run integration toolkit`, which is granted it from fnox.toml, or export a gateway key", live.TokenVariable)
		}
		tally, played := &tally{counts: map[string]int{}}, 0
		for i := 1; i <= imageRuns; i++ {
			broken := false
			t.Run(fmt.Sprintf("run%d", i), func(t *testing.T) {
				if on.alias == live.Frontier {
					affordable(t, gl.maxCalls, measurement)
				}
				g := &glimpse{T: t, word: words[(i-1)%len(words)], tally: tally}
				var err error
				if g.image, err = render(g.word); err != nil {
					t.Fatal(err)
				}
				base := base
				if *standIn {
					base = serveSight(t, g.word, g.image)
				}
				g.wire = &recorder{base: http.DefaultTransport}
				call := live.Call{Alias: on.alias, Format: on.format, Scenario: "toolkit-" + gl.name, Run: i}
				client, err := ai.New(base, &http.Client{Transport: requests.Transport(g.wire, call)}, on.format, ai.Options{
					Token:             func(context.Context) (string, error) { return token, nil },
					Retry:             ai.RetryPolicy{MaxAttempts: on.attempts, BaseDelay: time.Second, MaxDelay: 30 * time.Second},
					StreamIdleTimeout: on.alias.IdleTimeout(),
				})
				if err != nil {
					t.Fatal(err)
				}
				played++
				gl.try(g, client)
				broken = g.broken
			})
			if broken && on.alias == live.Frontier {
				t.Logf("stopped after run %d: each request to frontier spends credit", i)
				break
			}
		}
		for _, label := range tally.labels {
			t.Logf("%s on %s: %s: %d in %d runs", gl.name, on.alias, label, tally.counts[label], played)
		}
	})
}

func (gl glance) try(g *glimpse, client *ai.Client) {
	asked, space, err := open(g.Context())
	if err != nil {
		g.Fatal(err)
	}
	defer func() { _ = space.Close() }()
	a := agent.Agent{
		Client: client, Model: string(gl.on.alias), Instructions: seeing, Images: gl.images,
		Reasoning:       protocol.ReasoningParam{Effort: protocol.ReasoningEffortMedium},
		MaxOutputTokens: live.MaxOutputTokens, MaxCalls: gl.maxCalls, MaxRepeats: gl.on.repeats,
	}
	if gl.file {
		if err := space.WriteFile("word.png", g.image, 0o644); err != nil {
			g.Fatal(err)
		}
		a.Trusted = []tool.Source{tool.List{viewer}}
	}
	content := []protocol.ContentPart{protocol.InputText{Text: gl.prompt}}
	if gl.attach {
		content = append(content, protocol.InputImage{ImageURL: protocol.DataURL("image/png", g.image)})
	}
	question := protocol.Message{Role: protocol.RoleUser, Content: content}
	o := g.watch(a.Run(g.Context(), agent.Answer{Session: asked, Input: []protocol.Item{question}}))
	for _, body := range g.wire.bodies() {
		s, err := readChat(body)
		if err != nil {
			g.Fatalf("read the request sent: %v", err)
		}
		o.sent = append(o.sent, s)
	}

	if o.err != nil {
		g.fail("the answer ended with %v", o.err)
	}
	if o.calls == 0 {
		g.fail("no model call completed")
	}
	gl.holds(g, o)

	right := strings.Contains(strings.ToUpper(o.text), g.word)
	if gl.images && !right {
		g.Errorf("the answer doesn't name %s: %q", g.word, o.text)
	}
	g.Logf("answer: %s", clip(o.text))
	g.Logf("RUN word=%s right=%t end=%v model_calls=%d views=%d withheld=%d input=%d cached=%d output=%d reasoning=%d took=%s",
		g.word, right, o.err, o.calls, o.views, len(o.withheld), o.usage.InputTokens, o.usage.InputTokensDetails.CachedTokens,
		o.usage.OutputTokens, o.usage.OutputTokensDetails.ReasoningTokens, o.took.Round(time.Second/10))
	g.tally.count("answers that named the word", right)
	if gl.file {
		g.tally.count("answers that viewed word.png", o.views > 0)
	}
}

func (g *glimpse) watch(events iter.Seq2[agent.Event, error]) sighted {
	var o sighted
	start := time.Now()
	for e, err := range events {
		if err != nil {
			o.err = err
			break
		}
		switch e := e.(type) {
		case agent.ImagesWithheld:
			o.withheld = append(o.withheld, e)
		case agent.ToolResult:
			if e.Call.Name == "fs_view" && viewed(e.Output.OutputParts) {
				o.views++
			}
			text := e.Output.Output
			for _, part := range e.Output.OutputParts {
				if t, ok := part.(protocol.InputText); ok {
					text += t.Text
				}
			}
			g.Logf("%s %s\n%s", e.Call.Name, clip(e.Call.Arguments), clip(text))
		case agent.TurnEnd:
			o.calls++
			o.usage.InputTokens += e.Turn.Usage.InputTokens
			o.usage.InputTokensDetails.CachedTokens += e.Turn.Usage.InputTokensDetails.CachedTokens
			o.usage.OutputTokens += e.Turn.Usage.OutputTokens
			o.usage.OutputTokensDetails.ReasoningTokens += e.Turn.Usage.OutputTokensDetails.ReasoningTokens
		case agent.AnswerEnd:
			if e.Result.Response != nil {
				o.text = spoken(e.Result.Response.Output)
			}
		}
	}
	o.took = time.Since(start)
	return o
}

func TestReadAWordInAFile(t *testing.T) {
	look(t, glance{
		name: "read-a-word-in-a-file", on: frontierSight, images: true, file: true, maxCalls: 3,
		prompt: "word.png is an image of one word. Look at it with fs_view, and say what the word is.",
		holds: func(g *glimpse, o sighted) {
			if o.views == 0 {
				g.fail("fs_view showed no image")
			}
			if !o.carried(g.image) {
				g.fail("no request carried word.png's image")
			}
		},
	})
}

func TestReadAWordInAMessage(t *testing.T) {
	look(t, glance{
		name: "read-a-word-in-a-message", on: frontierSight, images: true, attach: true, maxCalls: 1,
		prompt: "This image shows one word. What is it?",
		holds: func(g *glimpse, o sighted) {
			if len(o.sent) == 0 || !o.sent[0].carries(g.image) {
				g.fail("the first request didn't carry the message's image")
			}
		},
	})
}

func TestWithholdImages(t *testing.T) {
	look(t, glance{
		name: "withhold-images", on: agentSight, attach: true, file: true, maxCalls: 4,
		prompt: "This message carries an image of one word, and word.png is another. Look at word.png with fs_view, " +
			"then say what word each image shows, or that you can't see it.",
		holds: func(g *glimpse, o sighted) {
			for i, s := range o.sent {
				if s.images() > 0 {
					g.fail("request %d carried %d images", i+1, s.images())
				}
				if !s.notes() {
					g.fail("request %d doesn't say an image wasn't sent", i+1)
				}
			}
			if len(o.withheld) == 0 || o.withheld[0].Call != 1 || withheld(o.withheld[0]) != 1 {
				g.fail("the first model call withheld %v, want the message's image", o.withheld)
				return
			}
			if len(o.withheld) < o.calls {
				g.fail("%d of the %d model calls withheld images, want each", len(o.withheld), o.calls)
			}
			final := o.withheld[len(o.withheld)-1]
			g.tally.count("answers whose fs_view image was withheld", o.views > 0 && withheld(final) == 1+o.views)
		},
	})
}

func withheld(e agent.ImagesWithheld) int {
	n := 0
	for _, w := range e.Entries {
		n += w.Images
	}
	return n
}

type recorder struct {
	base http.RoundTripper
	mu   sync.Mutex
	sent [][]byte
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.sent = append(r.sent, body)
	r.mu.Unlock()
	req = req.Clone(req.Context())
	req.Body = io.NopCloser(bytes.NewReader(body))
	return r.base.RoundTrip(req)
}

func (r *recorder) bodies() [][]byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.sent)
}

type chatSent struct {
	tools    []string
	messages []chatMessage
}

type chatMessage struct {
	role   string
	text   string
	images []string
}

func readChat(body []byte) (chatSent, error) {
	var wire struct {
		Tools []struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tools"`
		Messages []struct {
			Role    string         `json:"role"`
			Content jsontext.Value `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(body, &wire); err != nil {
		return chatSent{}, err
	}
	var s chatSent
	for _, t := range wire.Tools {
		s.tools = append(s.tools, t.Function.Name)
	}
	for i, m := range wire.Messages {
		msg := chatMessage{role: m.Role}
		switch m.Content.Kind() {
		case 0, 'n':
		case '"':
			if err := json.Unmarshal(m.Content, &msg.text); err != nil {
				return chatSent{}, fmt.Errorf("message %d: %w", i, err)
			}
		default:
			var parts []struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				ImageURL struct {
					URL string `json:"url"`
				} `json:"image_url"`
			}
			if err := json.Unmarshal(m.Content, &parts); err != nil {
				return chatSent{}, fmt.Errorf("message %d: %w", i, err)
			}
			for _, p := range parts {
				msg.text += p.Text
				if p.Type == "image_url" {
					msg.images = append(msg.images, p.ImageURL.URL)
				}
			}
		}
		s.messages = append(s.messages, msg)
	}
	return s, nil
}

func (s chatSent) images() int {
	n := 0
	for _, m := range s.messages {
		n += len(m.images)
	}
	return n
}

func (s chatSent) carries(image []byte) bool {
	for _, m := range s.messages {
		if m.role != "user" {
			continue
		}
		for _, url := range m.images {
			if bytes.Equal(imageData(url), image) {
				return true
			}
		}
	}
	return false
}

func (s chatSent) notes() bool {
	return slices.ContainsFunc(s.messages, func(m chatMessage) bool { return strings.Contains(m.text, imageNote) })
}

func (s chatSent) answered() bool {
	return slices.ContainsFunc(s.messages, func(m chatMessage) bool { return m.role == "tool" })
}

func imageData(url string) []byte {
	encoded, ok := strings.CutPrefix(url, "data:image/png;base64,")
	if !ok {
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil
	}
	return data
}

func serveSight(t *testing.T, word string, image []byte) string {
	t.Helper()
	return aitest.Serve(t, aitest.Routes{
		ChatCompletions: func(_ context.Context, req aitest.ChatRequest) aitest.Reply {
			s, err := readChat(req.Body)
			if err != nil {
				return aitest.ErrorReply{Status: http.StatusBadRequest, Message: err.Error()}
			}
			if slices.Contains(s.tools, "fs_view") && !s.answered() {
				return chatReply(object{"role": "assistant", "tool_calls": []any{object{
					"index": 0, "id": fmt.Sprintf("call_%d", req.Arrival), "type": "function",
					"function": object{"name": "fs_view", "arguments": `{"path":"word.png"}`},
				}}}, "tool_calls")
			}
			text := "No image reached me."
			if s.carries(image) {
				text = "It shows " + word + "."
			} else if s.images() > 0 {
				text = "It shows an image I can't read."
			}
			return chatReply(object{"role": "assistant", "content": text}, "stop")
		},
	}).URL()
}

func chatReply(delta object, finish string) aitest.Reply {
	chunk := func(choices []any, usage any) object {
		c := object{"id": "chatcmpl-standin", "object": "chat.completion.chunk", "created": 0, "model": "stand-in", "choices": choices}
		if usage != nil {
			c["usage"] = usage
		}
		return c
	}
	var frames []aitest.Frame
	for _, c := range []object{
		chunk([]any{object{"index": 0, "delta": delta, "finish_reason": nil}}, nil),
		chunk([]any{object{"index": 0, "delta": object{}, "finish_reason": finish}}, nil),
		chunk([]any{}, object{"prompt_tokens": 16, "completion_tokens": 16, "total_tokens": 32}),
	} {
		data, err := json.Marshal(c)
		if err != nil {
			return aitest.ErrorReply{Message: err.Error()}
		}
		frames = append(frames, aitest.Frame{Data: string(data)})
	}
	return aitest.RawReply{Frames: append(frames, aitest.Frame{Data: "[DONE]"})}
}
