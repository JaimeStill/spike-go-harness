package app_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
	"github.com/JaimeStill/spike-go-harness/lab/internal/config"
)

const mostImageBytes = 5 << 20

func picture(t *testing.T, mediaType string) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 4, 3))
	var b bytes.Buffer
	var err error
	switch mediaType {
	case "image/png":
		err = png.Encode(&b, img)
	case "image/jpeg":
		err = jpeg.Encode(&b, img, nil)
	case "image/gif":
		err = gif.Encode(&b, img, nil)
	case "image/webp":
		b.WriteString("RIFF\x1a\x00\x00\x00WEBPVP8L\x0d\x00\x00\x00\x2f\x00\x00\x00\x10\x07\x10\x11\x11\x88\x88\xfe\x07\x00")
	default:
		t.Fatalf("no picture of %s", mediaType)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func pngOf(t *testing.T, size int) string {
	t.Helper()
	data := picture(t, "image/png")
	return protocol.DataURL("image/png", append(data, make([]byte, size-len(data))...))
}

func fetched(t *testing.T, addr string, url any) string {
	t.Helper()
	path, _ := url.(string)
	if !strings.HasPrefix(path, "/api/sessions/") {
		t.Fatalf("an item's URL is %.80q, want a path of the API", path)
	}
	code, header, body := get(t, addr, path)
	if code != http.StatusOK {
		t.Fatalf("GET %s = %d %s, want 200", path, code, body)
	}
	return protocol.DataURL(header.Get("Content-Type"), []byte(body))
}

func imagesIn(t *testing.T, addr string, it chat.Item, field string) []string {
	t.Helper()
	var out []string
	parts, _ := it[field].([]any)
	for _, p := range parts {
		if m, ok := p.(map[string]any); ok && m["type"] == "input_image" {
			out = append(out, fetched(t, addr, m["image_url"]))
		}
	}
	return out
}

func sentImages(req aitest.ChatRequest) []string {
	var out []string
	for _, m := range req.Messages {
		for _, img := range m.Images {
			out = append(out, protocol.DataURL(img.MediaType, img.Data))
		}
	}
	return out
}

func offered(t *testing.T, req aitest.ChatRequest) []string {
	t.Helper()
	var body struct {
		Tools []struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(req.Body, &body); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, tl := range body.Tools {
		out = append(out, tl.Function.Name)
	}
	return out
}

func bothAliases(t *testing.T, reply func(aitest.ChatRequest) aitest.Reply) *config.Config {
	t.Helper()
	cfg := model(t, reply)
	cfg.Models.Frontier.BaseURL = cfg.Models.Agent.BaseURL
	return cfg
}

func TestImages_AMessagesImagesAreStoredAndSentToAModelThatTakesThem(t *testing.T) {
	seen := &requests{}
	r := start(t, bothAliases(t, echoes(seen)))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	setSettings(t, addr, sum.ID, chat.Settings{Model: config.AliasFrontier})
	s := follow(t, addr, "")
	var urls []string
	for _, mediaType := range []string{"image/png", "image/jpeg", "image/gif", "image/webp"} {
		urls = append(urls, protocol.DataURL(mediaType, picture(t, mediaType)))
	}

	post(t, addr, sum.ID, chat.Message{Text: "Look", Images: urls})
	got := s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
	var appended []string
	for _, d := range got {
		if d.event.Type == chat.TypeAppended {
			for _, it := range decode[chat.Appended](t, d.event.Data).Items {
				appended = append(appended, imagesIn(t, addr, it, "content")...)
			}
		}
	}
	if !slices.Equal(appended, urls) {
		t.Errorf("the stream appended %d images, want the message's four, unchanged and in order", len(appended))
	}
	thread := readThread(t, addr, sum.ID)
	if got := imagesIn(t, addr, thread.Items[0], "content"); !slices.Equal(got, urls) {
		t.Errorf("the thread's message holds %d images, want its four, unchanged and in order", len(got))
	}
	if got := messages(thread.Items); got[0] != "user: Look" || thread.Session.Title != "Look" {
		t.Errorf("the message = %q, titling the session %q; want its text beside its images", got[0], thread.Session.Title)
	}
	if reqs := seen.all(); len(reqs) != 1 || !slices.Equal(sentImages(reqs[0]), urls) || lastUser(reqs[0]) != "Look" {
		t.Errorf("the model got %d requests, want one with the text and the four images", len(reqs))
	}
}

func TestImages_AreWithheldFromAModelThatTakesNoneAndSentOnceTheSessionsModelDoes(t *testing.T) {
	seen := &requests{}
	r := start(t, bothAliases(t, echoes(seen)))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	url := protocol.DataURL("image/png", picture(t, "image/png"))

	post(t, addr, sum.ID, chat.Message{Text: "Look", Images: []string{url}})
	got := s.until(t, "agent's answer to end", settled(t, sum.ID, chat.Done))
	if done := stateOf(t, got[len(got)-1]); done.Failure != "" {
		t.Errorf("the answer failed: %s", done.Failure)
	}
	if text := streamedText(t, got, 1); !strings.HasPrefix(text, "Re Look") {
		t.Errorf("the reply streamed %q, want it whole past the withheld images", text)
	}
	thread := readThread(t, addr, sum.ID)
	if got := imagesIn(t, addr, thread.Items[0], "content"); !slices.Equal(got, []string{url}) || len(thread.Items) != 2 {
		t.Errorf("the thread = %d items, its message with %d images; want the message keeping its image, and the reply", len(thread.Items), len(got))
	}
	reqs := seen.all()
	if len(reqs) != 1 || len(sentImages(reqs[0])) != 0 || bytes.Contains(reqs[0].Body, []byte("image_url")) || bytes.Contains(reqs[0].Body, []byte("data:image")) {
		t.Fatalf("agent got %d requests, the first %s; want one with no image part", len(reqs), reqs[0].Body)
	}

	setSettings(t, addr, sum.ID, chat.Settings{Model: config.AliasFrontier})
	post(t, addr, sum.ID, chat.Message{Text: "Again"})
	s.until(t, "frontier's answer to end", settled(t, sum.ID, chat.Done))
	if reqs = seen.all(); len(reqs) != 2 || !slices.Equal(sentImages(reqs[1]), []string{url}) {
		t.Errorf("frontier's request holds %d images, want the session's one", len(sentImages(reqs[len(reqs)-1])))
	}
}

func TestImages_TheServiceRefusesWhatAMessageMayNotCarry(t *testing.T) {
	seen := &requests{}
	r := start(t, bothAliases(t, echoes(seen)))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	data := picture(t, "image/png")
	ok := protocol.DataURL("image/png", data)
	encoded := base64.StdEncoding.EncodeToString(data)

	refused := map[string]struct {
		message chat.Message
		status  int
		detail  string
	}{
		"another type":          {chat.Message{Text: "Look", Images: []string{ok, protocol.DataURL("image/svg+xml", []byte("<svg/>"))}}, 400, "image 2 isn't a base64 data URL of a PNG, JPEG, GIF, or WebP image"},
		"an http URL":           {chat.Message{Text: "Look", Images: []string{"https://example.com/a.png"}}, 400, "image 1 isn't a base64 data URL"},
		"a URL not in base64":   {chat.Message{Text: "Look", Images: []string{"data:image/png,abc"}}, 400, "image 1 isn't a base64 data URL"},
		"bad base64":            {chat.Message{Text: "Look", Images: []string{"data:image/png;base64," + encoded[:8] + "!" + encoded[9:]}}, 400, "image 1 holds no valid base64 data"},
		"base64 broken by line": {chat.Message{Text: "Look", Images: []string{"data:image/png;base64," + encoded[:8] + "\n" + encoded[8:]}}, 400, "image 1 holds no valid base64 data"},
		"no data":               {chat.Message{Text: "Look", Images: []string{"data:image/png;base64,"}}, 400, "image 1 holds no valid base64 data"},
		"bytes of another type": {chat.Message{Text: "Look", Images: []string{protocol.DataURL("image/jpeg", data)}}, 400, "image 1 is named image/jpeg, but its bytes aren't"},
		"a byte past 5 MiB":     {chat.Message{Text: "Look", Images: []string{pngOf(t, mostImageBytes+1)}}, 400, "image 1 is larger than 5 MiB"},
		"five images":           {chat.Message{Text: "Look", Images: []string{ok, ok, ok, ok, ok}}, 400, "it has 5, more than 4"},
		"no text":               {chat.Message{Images: []string{ok}}, 400, "the message is empty"},
		"blank text":            {chat.Message{Text: " \n", Images: []string{ok}}, 400, "the message is empty"},
		"text past 64 KiB":      {chat.Message{Text: strings.Repeat("a", 64<<10+1)}, 413, "text is larger than 64 KiB"},
	}
	for name, c := range refused {
		t.Run(name, func(t *testing.T) {
			code, body := do(t, t.Context(), http.MethodPost, addr, "/api/sessions/"+sum.ID+"/messages", c.message)
			p := decode[struct {
				Status int    `json:"status"`
				Detail string `json:"detail"`
			}](t, body)
			if code != c.status || p.Status != c.status || !strings.Contains(p.Detail, c.detail) {
				t.Errorf("POST messages = %d %s, want a %d problem saying %q", code, body, c.status, c.detail)
			}
		})
	}
	if items := readThread(t, addr, sum.ID).Items; len(items) != 0 || len(seen.all()) != 0 {
		t.Errorf("the refused messages stored %d items and sent %d requests, want none", len(items), len(seen.all()))
	}
}

func TestImages_OnlyAMessagesBodyFitsImages(t *testing.T) {
	gate := &aitest.Gate{}
	r := start(t, bothAliases(t, func(aitest.ChatRequest) aitest.Reply {
		return aitest.ChatReply{Chunks: []string{"Half", " way"}, Hold: gate, HoldAfter: 1}
	}))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	sendMessage(t, addr, sum.ID, "Go")
	gate.Await(t, 1)
	largest, text := pngOf(t, mostImageBytes), strings.Repeat("\x01", 64<<10)

	code, body := do(t, t.Context(), http.MethodPost, addr, "/api/sessions/"+sum.ID+"/messages",
		chat.Message{Text: text, Images: []string{largest, largest, largest, largest}})
	if code != http.StatusAccepted {
		t.Fatalf("POST the largest message = %d %s, want 202", code, body)
	}
	if got, want := decode[chat.Summary](t, body).Queued, []chat.Queued{{Text: text, Images: 4}}; !reflect.DeepEqual(got, want) {
		t.Errorf("the running answer queues %d messages, want the largest, with its four images", len(got))
	}

	over := map[string]int{
		"/messages":  4*base64.StdEncoding.EncodedLen(mostClipBytes) + 512<<10,
		"/edits":     64<<10 + 1,
		"/decisions": 64<<10 + 1,
		"/move":      64<<10 + 1,
		"/forks":     64<<10 + 1,
		"/settings":  64<<10 + 1,
	}
	for path, size := range over {
		t.Run(path, func(t *testing.T) {
			method, field := http.MethodPost, "entry"
			switch path {
			case "/settings":
				method, field = http.MethodPut, "model"
			case "/messages":
				field = "text"
			case "/decisions":
				field = "decisions"
			}
			body := map[string]any{field: strings.Repeat("a", size)}
			if field == "decisions" {
				body[field] = []chat.Decision{{Entry: strings.Repeat("a", size)}}
			}
			if code, b := do(t, t.Context(), method, addr, "/api/sessions/"+sum.ID+path, body); code != http.StatusRequestEntityTooLarge || bytes.Contains(b, []byte("64 KiB")) {
				t.Errorf("%s %s of %d bytes = %d %s, want the body refused with 413", method, path, size, code, b)
			}
		})
	}
}

func TestImages_AMessageQueuedMidAnswerCarriesItsImages(t *testing.T) {
	first := &aitest.Gate{}
	seen := &requests{}
	r := start(t, bothAliases(t, func(req aitest.ChatRequest) aitest.Reply {
		seen.add(req)
		if req.Arrival == 1 {
			reply := calling(t, fcall{"look", "{}"})
			reply.Hold, reply.HoldAfter = first, 1
			return reply
		}
		return aitest.ChatReply{Text: "Both."}
	}))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	setSettings(t, addr, sum.ID, chat.Settings{Model: config.AliasFrontier})
	s := follow(t, addr, "")
	post(t, addr, sum.ID, chat.Message{Text: "One"})
	first.Await(t, 1)
	urls := []string{protocol.DataURL("image/png", picture(t, "image/png")), protocol.DataURL("image/gif", picture(t, "image/gif"))}

	queued := post(t, addr, sum.ID, chat.Message{Text: "Two", Images: urls})
	if want := []chat.Queued{{Text: "Two", Images: 2}}; !reflect.DeepEqual(queued.Queued, want) {
		t.Errorf("the queue = %+v, want %+v", queued.Queued, want)
	}
	first.Open()
	s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
	if reqs := seen.all(); len(reqs) != 2 || lastUser(reqs[1]) != "Two" || !slices.Equal(sentImages(reqs[1]), urls) {
		t.Errorf("the second model call ends with user %q and %d images, want Two with its two", lastUser(reqs[len(reqs)-1]), len(sentImages(reqs[len(reqs)-1])))
	}
	for _, it := range readThread(t, addr, sum.ID).Items {
		if slices.Equal(messages([]chat.Item{it}), []string{"user: Two"}) && slices.Equal(imagesIn(t, addr, it, "content"), urls) {
			return
		}
	}
	t.Error("the thread holds no message Two with its images")
}

func TestImages_AMessageAStoppedAnswerLeftUnsentKeepsItsImages(t *testing.T) {
	gate := &aitest.Gate{}
	r := start(t, bothAliases(t, func(aitest.ChatRequest) aitest.Reply {
		return aitest.ChatReply{Chunks: []string{"Half", " way"}, Hold: gate, HoldAfter: 1}
	}))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	post(t, addr, sum.ID, chat.Message{Text: "Go"})
	gate.Await(t, 1)
	url := protocol.DataURL("image/png", picture(t, "image/png"))
	post(t, addr, sum.ID, chat.Message{Text: "Then this", Images: []string{url}})

	if code, body := do(t, t.Context(), http.MethodPost, addr, "/api/sessions/"+sum.ID+"/stop", nil); code != http.StatusAccepted {
		t.Fatalf("POST stop = %d %s, want 202", code, body)
	}
	got := s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
	if counted, want := stateOf(t, got[len(got)-1]).Unsent, []chat.Queued{{Text: "Then this", Images: 1}}; !reflect.DeepEqual(counted, want) {
		t.Errorf("the stopped session counts %+v unsent, want %+v", counted, want)
	}
	unsent := unsentOf(t, addr, sum.ID)
	if len(unsent) != 1 || unsent[0].Text != "Then this" || !slices.Equal(unsent[0].Images, []string{url}) {
		t.Errorf("the stopped session's unsent messages = %+v, want the one that waited, with its image", unsent)
	}
}

func TestImages_AnEditAndAForkKeepTheMessagesImages(t *testing.T) {
	seen := &requests{}
	r := start(t, bothAliases(t, echoes(seen)))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	setSettings(t, addr, sum.ID, chat.Settings{Model: config.AliasFrontier})
	s := follow(t, addr, "")
	urls := []string{protocol.DataURL("image/png", picture(t, "image/png")), protocol.DataURL("image/jpeg", picture(t, "image/jpeg"))}
	post(t, addr, sum.ID, chat.Message{Text: "Look", Images: urls})
	s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
	entry := entryOf(t, readThread(t, addr, sum.ID).Items, "user: Look")

	copied := forked(t, addr, sum.ID, chat.Fork{Entry: entry})
	if items := readThread(t, addr, copied.ID).Items; len(items) != 1 || !slices.Equal(imagesIn(t, addr, items[0], "content"), urls) {
		t.Errorf("the fork holds %d items, want the message with its images", len(items))
	}

	edited(t, s, addr, sum.ID, chat.Edit{Entry: entry, Text: "Look closer"})
	items := readThread(t, addr, sum.ID).Items
	if got := messages(items); got[0] != "user: Look closer" || !slices.Equal(imagesIn(t, addr, items[0], "content"), urls) {
		t.Errorf("the edited message = %q with %d images, want its new text and its two images", got[0], len(imagesIn(t, addr, items[0], "content")))
	}
	if reqs := seen.all(); !slices.Equal(sentImages(reqs[len(reqs)-1]), urls) {
		t.Errorf("the edit's request holds %d images, want the message's two", len(sentImages(reqs[len(reqs)-1])))
	}
}

func TestImages_FSViewIsOfferedOnlyToAModelThatTakesImages(t *testing.T) {
	for _, network := range []bool{false, true} {
		for alias, want := range map[string]bool{config.AliasAgent: false, config.AliasFrontier: true} {
			t.Run(alias+map[bool]string{false: " offline", true: " online"}[network], func(t *testing.T) {
				seen := &requests{}
				r := start(t, bothAliases(t, script(t, seen, map[string][]fcall{
					"View it": {{"fs_view", `{"path":"word.png"}`}},
				})))
				addr := waitForReady(t, r.log)
				sum := createSession(t, addr)
				data := picture(t, "image/png")
				space := filepath.Join(os.Getenv("HOME"), "agent", "harness-lab", sum.ID)
				if err := os.MkdirAll(space, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(space, "word.png"), data, 0o600); err != nil {
					t.Fatal(err)
				}
				setSettings(t, addr, sum.ID, chat.Settings{Model: alias, Network: network})
				s := follow(t, addr, "")
				sendMessage(t, addr, sum.ID, "View it")
				s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))

				reqs := seen.all()
				tools := offered(t, reqs[0])
				if slices.Contains(tools, "fs_view") != want || !slices.Contains(tools, "fs_read") {
					t.Errorf("the answer is offered %q; want fs_read, and fs_view %t", tools, want)
				}
				url := protocol.DataURL("image/png", data)
				var shown []string
				for _, it := range readThread(t, addr, sum.ID).Items {
					shown = append(shown, imagesIn(t, addr, it, "output")...)
				}
				if got := slices.Equal(shown, []string{url}); got != want {
					t.Errorf("the thread's outputs hold %d images, want the file's: %t", len(shown), want)
				}
				if got := slices.Equal(sentImages(reqs[len(reqs)-1]), []string{url}); got != want {
					t.Errorf("the second model call holds %d images, want the file's: %t", len(sentImages(reqs[len(reqs)-1])), want)
				}
			})
		}
	}
}
