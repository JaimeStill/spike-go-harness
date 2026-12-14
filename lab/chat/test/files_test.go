package chat_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"
	"github.com/standards-lab/go-web-sdk"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
)

func handler(s *chat.Service) http.Handler {
	g := web.NewGroup("/api")
	g.SetErrorWriter(web.NewErrorWriter(slog.New(slog.DiscardHandler), chat.Problem))
	chat.Routes{Service: s}.Mount(g)
	return web.NewModule(g)
}

func request(t *testing.T, s *chat.Service, method, url string, header map[string]string, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	for name, value := range header {
		req.Header.Set(name, value)
	}
	rec := httptest.NewRecorder()
	handler(s).ServeHTTP(rec, req)
	return rec
}

func fetch(t *testing.T, s *chat.Service, url string) *httptest.ResponseRecorder {
	t.Helper()
	return request(t, s, http.MethodGet, url, nil, "")
}

func dataURL(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("a file's URL answered %d %s, want 200", rec.Code, rec.Body)
	}
	return protocol.DataURL(rec.Header().Get("Content-Type"), rec.Body.Bytes())
}

func wantProblem(t *testing.T, rec *httptest.ResponseRecorder, status int, detail string) {
	t.Helper()
	var p web.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("the answer %d %s isn't a problem: %v", rec.Code, rec.Body, err)
	}
	if rec.Code != status || p.Status != status || p.Detail != detail {
		t.Errorf("the answer is %d %q, want %d %q", rec.Code, p.Detail, status, detail)
	}
	if got := rec.Header().Get("Cache-Control"); got != "" && got != "no-store" {
		t.Errorf("a problem's Cache-Control is %q, want none", got)
	}
}

func imageURLs(items []chat.Item) []string {
	var out []string
	for _, item := range items {
		parts, _ := item["content"].([]chat.Part)
		for _, p := range parts {
			if p["type"] == "input_image" {
				out = append(out, fmt.Sprint(p["image_url"]))
			}
		}
	}
	return out
}

func shownImages(t *testing.T, s *chat.Service, items []chat.Item) []string {
	t.Helper()
	var out []string
	for _, url := range imageURLs(items) {
		out = append(out, dataURL(t, fetch(t, s, url)))
	}
	return out
}

type stored struct {
	service *chat.Service
	session *session.Session
}

func storing(t *testing.T) stored {
	t.Helper()
	st, err := jsonl.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	s := serviceOver(t, st.Streams(), 0, 0, func(aitest.ChatRequest) aitest.Reply { return aitest.ChatReply{Text: "Done."} })
	t.Cleanup(func() { _ = s.Shutdown(t.Context()) })
	sess, err := session.Sessions{Streams: st.Streams(), ScratchDir: s.ScratchDir}.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return stored{s, sess}
}

func (h stored) append(t *testing.T, data ...session.Data) []session.Entry {
	t.Helper()
	added, err := h.session.Append(t.Context(), data...)
	if err != nil {
		t.Fatal(err)
	}
	return added
}

func (h stored) message(t *testing.T, parts ...protocol.ContentPart) string {
	t.Helper()
	return h.append(t, session.Item{Item: protocol.Message{Role: protocol.RoleUser, Content: parts}})[0].ID
}

func (h stored) save(t *testing.T, artifacts ...session.Artifact) string {
	t.Helper()
	call := h.append(t, session.Item{Item: protocol.FunctionCall{CallID: "c", Name: "save_artifact", Arguments: "{}"}})[0].ID
	out := protocol.FunctionCallOutput{CallID: "c", Output: "Saved."}
	return h.append(t, session.Item{Item: out, Answers: call, Artifacts: artifacts})[0].ID
}

func (h stored) url(entry, kind string, index int) string {
	return "/api/sessions/" + h.session.ID() + "/entries/" + entry + "/" + kind + "/" + strconv.Itoa(index)
}

func (h stored) summary(t *testing.T) chat.Summary {
	t.Helper()
	th, err := h.service.Read(t.Context(), h.session.ID())
	if err != nil {
		t.Fatal(err)
	}
	return th.Session
}

func wantHeaders(t *testing.T, rec *httptest.ResponseRecorder, want map[string]string) {
	t.Helper()
	all := map[string]string{
		"Cache-Control":           "private, max-age=31536000, immutable",
		"Content-Security-Policy": "sandbox; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'",
		"X-Content-Type-Options":  "nosniff",
		"Content-Disposition":     "",
	}
	if strings.HasPrefix(want["Content-Type"], "audio/") {
		all["Content-Security-Policy"] = strings.Replace(all["Content-Security-Policy"], "sandbox;", "sandbox allow-same-origin;", 1)
	}
	maps.Copy(all, want)
	for name, value := range all {
		if got := rec.Header().Get(name); got != value {
			t.Errorf("%s = %q, want %q", name, got, value)
		}
	}
}

func TestRoutes_AnArtifactIsShownOnlyWhenItIsAnImageOrAClip(t *testing.T) {
	for name, c := range map[string]struct {
		artifact    session.Artifact
		contentType string
		disposition string
	}{
		"PNG":               {session.Artifact{Name: "a.png", Type: "image/png"}, "image/png", ""},
		"JPEG":              {session.Artifact{Name: "a.jpg", Type: "image/jpeg"}, "image/jpeg", ""},
		"GIF":               {session.Artifact{Name: "a.gif", Type: "image/gif"}, "image/gif", ""},
		"WebP":              {session.Artifact{Name: "a.webp", Type: "Image/WebP"}, "image/webp", ""},
		"WAV":               {session.Artifact{Name: "a.wav", Type: "audio/wav"}, "audio/wav", ""},
		"a sniffed WAV":     {session.Artifact{Name: "a.wav", Type: "audio/wave"}, "audio/wave", ""},
		"MP3":               {session.Artifact{Name: "a.mp3", Type: "audio/mpeg"}, "audio/mpeg", ""},
		"HTML":              {session.Artifact{Name: "a.html", Type: "text/html; charset=utf-8"}, "text/html; charset=utf-8", `attachment; filename="a.html"`},
		"HTML named as PNG": {session.Artifact{Name: "a.png", Type: "TEXT/HTML"}, "text/html", `attachment; filename="a.png"`},
		"SVG":               {session.Artifact{Name: "a.svg", Type: "image/svg+xml"}, "image/svg+xml", `attachment; filename="a.svg"`},
		"PDF":               {session.Artifact{Name: "a.pdf", Type: "application/pdf"}, "application/pdf", `attachment; filename="a.pdf"`},
		"a non-ASCII name":  {session.Artifact{Name: "résumé \"1\".md", Type: "text/markdown"}, "text/markdown", `attachment; filename="r_sum_ \"1\".md"; filename*=UTF-8''r%C3%A9sum%C3%A9%20%221%22.md`},
		"a non-ASCII type":  {session.Artifact{Name: "a.txt", Type: `text/plain; title="é"`}, "text/plain; title*=utf-8''%C3%A9", `attachment; filename="a.txt"`},
	} {
		t.Run(name, func(t *testing.T) {
			h := storing(t)
			c.artifact.Data = []byte("<script>alert(1)</script>")
			url := h.url(h.save(t, session.Artifact{Name: "other", Type: "text/plain"}, c.artifact), "artifacts", 1)
			rec := fetch(t, h.service, url)
			if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), c.artifact.Data) {
				t.Errorf("GET %s = %d %q, want the artifact's bytes", url, rec.Code, rec.Body)
			}
			wantHeaders(t, rec, map[string]string{
				"Content-Type": c.contentType, "Content-Disposition": c.disposition, "Content-Length": strconv.Itoa(len(c.artifact.Data)),
			})
			again := request(t, h.service, http.MethodGet, url, map[string]string{"If-None-Match": rec.Header().Get("ETag")}, "")
			if again.Code != http.StatusNotModified || again.Body.Len() != 0 {
				t.Errorf("GET with the ETag it gave = %d with %d bytes, want 304 with none", again.Code, again.Body.Len())
			}
		})
	}
}

func TestRoutes_AStoredPartIsSentByItsKind(t *testing.T) {
	h := storing(t)
	svg := []byte("<svg onload='alert(1)'/>")
	clip := []byte("0123456789")
	entry := h.message(t,
		protocol.InputText{Text: "These"},
		protocol.InputImage{ImageURL: protocol.DataURL("image/svg+xml", svg)},
		protocol.InputAudio{Data: clip, Format: protocol.AudioFormatMP3},
		protocol.InputImage{ImageURL: "https://example.com/a.png"},
	)
	rec := fetch(t, h.service, h.url(entry, "parts", 1))
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), svg) {
		t.Errorf("GET an SVG image = %d %s, want its bytes", rec.Code, rec.Body)
	}
	wantHeaders(t, rec, map[string]string{"Content-Type": "image/svg+xml", "Content-Disposition": `attachment; filename="image"`})

	url := h.url(entry, "parts", 2)
	rec = fetch(t, h.service, url)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), clip) {
		t.Errorf("GET a clip = %d %q, want its bytes", rec.Code, rec.Body)
	}
	wantHeaders(t, rec, map[string]string{"Content-Type": "audio/mpeg", "Accept-Ranges": "bytes"})
	const none = "chat: the session has no image or clip there"
	wantProblem(t, fetch(t, h.service, h.url(entry, "parts", 0)), http.StatusNotFound, none)
	wantProblem(t, fetch(t, h.service, h.url(entry, "parts", 3)), http.StatusNotFound, none)
}

func TestRoutes_AClipAnswersARangeRequest(t *testing.T) {
	h := storing(t)
	clip := []byte("0123456789")
	message := h.message(t, protocol.InputAudio{Data: clip, Format: protocol.AudioFormatWAV})
	output := h.save(t, session.Artifact{Name: "a.wav", Type: "audio/wav", Data: clip})
	for _, url := range []string{h.url(message, "parts", 0), h.url(output, "artifacts", 0)} {
		rec := request(t, h.service, http.MethodGet, url, map[string]string{"Range": "bytes=4-6"}, "")
		if rec.Code != http.StatusPartialContent || rec.Body.String() != "456" {
			t.Errorf("GET bytes 4 to 6 of %s = %d %q, want 206 with them", url, rec.Code, rec.Body)
		}
		wantHeaders(t, rec, map[string]string{"Content-Type": "audio/wav", "Content-Range": "bytes 4-6/10"})
		rec = request(t, h.service, http.MethodGet, url, map[string]string{"Range": "bytes=10-"}, "")
		if rec.Code != http.StatusRequestedRangeNotSatisfiable {
			t.Errorf("GET past the end of %s = %d, want 416", url, rec.Code)
		}
	}
}

func TestRoutes_WrongIDsAreNotFound(t *testing.T) {
	h := storing(t)
	message := h.message(t, protocol.InputImage{ImageURL: paddedPNG(t, 200)})
	output := h.save(t, session.Artifact{Name: "a.txt", Type: "text/plain", Data: []byte("a")})
	other, err := h.service.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	const (
		noSession  = "No session has that id."
		noPart     = "chat: the session has no image or clip there"
		noArtifact = "chat: the session has no artifact there"
		unknown    = "01a00000-0000-7000-8000-000000000000"
	)
	own := "/api/sessions/" + h.session.ID()
	for url, detail := range map[string]string{
		own + "/entries/" + message + "/parts/1":                            noPart,
		own + "/entries/" + message + "/parts/-1":                           noPart,
		own + "/entries/" + message + "/parts/x":                            noPart,
		own + "/entries/" + message + "/parts/99999999999999999999":         noPart,
		own + "/entries/" + output + "/parts/0":                             noPart,
		own + "/entries/" + unknown + "/parts/0":                            noPart,
		own + "/entries/nope/parts/0":                                       noPart,
		own + "/entries/" + output + "/artifacts/1":                         noArtifact,
		own + "/entries/" + output + "/artifacts/-1":                        noArtifact,
		own + "/entries/" + message + "/artifacts/0":                        noArtifact,
		own + "/entries/" + unknown + "/artifacts/0":                        noArtifact,
		"/api/sessions/" + other.ID + "/entries/" + message + "/parts/0":    noPart,
		"/api/sessions/" + other.ID + "/entries/" + output + "/artifacts/0": noArtifact,
		"/api/sessions/" + unknown + "/entries/" + message + "/parts/0":     noSession,
		"/api/sessions/" + unknown + "/entries/" + output + "/artifacts/0":  noSession,
		"/api/sessions/nope/entries/" + message + "/parts/0":                noSession,
		"/api/sessions/nope/entries/" + output + "/artifacts/0":             noSession,
		"/api/sessions/" + unknown + "/artifacts":                           noSession,
		"/api/sessions/nope/artifacts":                                      noSession,
	} {
		t.Run(url, func(t *testing.T) { wantProblem(t, fetch(t, h.service, url), http.StatusNotFound, detail) })
	}
	if rec := fetch(t, h.service, own+"/entries/"+message+"/parts/0"); rec.Code != http.StatusOK {
		t.Errorf("GET the right ids = %d %s, want 200", rec.Code, rec.Body)
	}
}

func TestRoutes_ArtifactsAreListedAndCountedByNameOnTheCurrentBranch(t *testing.T) {
	h := storing(t)
	list := func() (shown []string) {
		t.Helper()
		rec := fetch(t, h.service, "/api/sessions/"+h.session.ID()+"/artifacts")
		var l chat.ArtifactList
		if err := json.Unmarshal(rec.Body.Bytes(), &l); rec.Code != http.StatusOK || err != nil {
			t.Fatalf("GET artifacts = %d %s, want a list", rec.Code, rec.Body)
		}
		for _, v := range l.Artifacts {
			for _, a := range v.Versions {
				body := fetch(t, h.service, a.URL).Body.String()
				if a.Name != v.Name || a.MediaType != "text/plain" || a.Size != int64(len(body)) || a.URL != h.url(a.Entry, "artifacts", a.Index) {
					t.Errorf("a version of %q is %+v, want its name, type, size of %d, and URL", v.Name, a, len(body))
				}
				shown = append(shown, fmt.Sprintf("%s %d %s", a.Name, a.Version, body))
			}
		}
		return shown
	}
	text := func(name, body string) session.Artifact {
		return session.Artifact{Name: name, Type: "text/plain", Data: []byte(body)}
	}
	if rec := fetch(t, h.service, "/api/sessions/"+h.session.ID()+"/artifacts"); strings.TrimSpace(rec.Body.String()) != `{"artifacts":[]}` {
		t.Errorf("a session with none lists %s, want an empty list", rec.Body)
	}
	if n := h.summary(t).Artifacts; n != 0 {
		t.Errorf("a session with none counts %d", n)
	}

	start := h.message(t, protocol.InputText{Text: "Go"})
	first := h.save(t, text("a", "one"), text("b", "beta"))
	left := h.save(t, text("a", "two"))
	if got, want := list(), []string{"a 2 two", "a 1 one", "b 1 beta"}; !slices.Equal(got, want) {
		t.Errorf("the branch lists %q, want %q", got, want)
	}
	if n := h.summary(t).Artifacts; n != 2 {
		t.Errorf("the summary counts %d, want the 2 names", n)
	}
	items, err := h.service.Read(t.Context(), h.session.ID())
	if err != nil {
		t.Fatal(err)
	}
	held := map[any][]string{}
	for _, it := range items.Items {
		as, _ := it["artifacts"].([]chat.ArtifactLink)
		for _, a := range as {
			held[it["id"]] = append(held[it["id"]], fmt.Sprintf("%s %d %s", a.Name, a.Version, fetch(t, h.service, a.Href).Body))
		}
	}
	if want := []string{"a 1 one", "b 1 beta"}; len(held) != 2 || !slices.Equal(held[first], want) || !slices.Equal(held[left], []string{"a 2 two"}) {
		t.Errorf("the outputs' items hold %q, want %q and then a 2", held, want)
	}

	if err := h.session.Move(t.Context(), start); err != nil {
		t.Fatal(err)
	}
	h.save(t, text("c", "gamma"))
	if got, want := list(), []string{"c 1 gamma"}; !slices.Equal(got, want) {
		t.Errorf("the other branch lists %q, want %q", got, want)
	}
	if n := h.summary(t).Artifacts; n != 1 {
		t.Errorf("the other branch's summary counts %d, want 1", n)
	}
	if rec := fetch(t, h.service, h.url(left, "artifacts", 0)); rec.Body.String() != "two" {
		t.Errorf("GET a version on the branch left = %d %s, want its bytes", rec.Code, rec.Body)
	}
	moved, err := h.service.Move(t.Context(), h.session.ID(), chat.Move{Entry: left})
	if err != nil || moved.Artifacts != 2 {
		t.Errorf("the move back counts %d, %v; want 2", moved.Artifacts, err)
	}
}

func TestRoutes_AMissingFileIsNamed(t *testing.T) {
	h := storing(t)
	png := paddedPNG(t, 200)
	clip := protocol.InputAudio{Data: []byte("sound"), Format: protocol.AudioFormatWAV}
	message := h.message(t, protocol.InputText{Text: "Look"}, protocol.InputImage{ImageURL: png}, protocol.InputImage{ImageURL: png}, clip)
	output := h.save(t, session.Artifact{Name: "résumé.md", Type: "text/markdown", Data: []byte("me")})
	before := h.summary(t)
	lose := func(entry, blob string) {
		t.Helper()
		files, err := filepath.Glob(filepath.Join(h.service.ScratchDir, ".artifacts", "blobs", "sessions*", "*", entry+"*", blob+".blob"))
		if err != nil || len(files) != 1 {
			t.Fatalf("the files of %s are %q, %v; want one", blob, files, err)
		}
		if err := os.Remove(files[0]); err != nil {
			t.Fatal(err)
		}
	}
	lose(message, "part-2")
	lose(message, "part-3")
	lose(output, "artifact-0")
	wantProblem(t, fetch(t, h.service, h.url(message, "parts", 2)), http.StatusNotFound, "chat: a stored file is missing: that of the image")
	wantProblem(t, fetch(t, h.service, h.url(message, "parts", 3)), http.StatusNotFound, "chat: a stored file is missing: that of the clip")
	wantProblem(t, fetch(t, h.service, h.url(output, "artifacts", 0)), http.StatusNotFound, `chat: a stored file is missing: that of the artifact "résumé.md"`)

	edit := request(t, h.service, http.MethodPost, "/api/sessions/"+h.session.ID()+"/edits",
		map[string]string{"Content-Type": "application/json"}, fmt.Sprintf(`{"entry":%q,"text":"Again"}`, message))
	wantProblem(t, edit, http.StatusConflict, "chat: the message can't be edited, since files it holds are missing: image 2, clip 1")
	if after := h.summary(t); after.Last != before.Last || after.Branches != before.Branches || after.State != chat.Done {
		t.Errorf("after the refused edit the session = %+v, want it as it was, %+v", after, before)
	}

	if err := os.RemoveAll(filepath.Join(h.service.ScratchDir, ".artifacts")); err != nil {
		t.Fatal(err)
	}
	wantProblem(t, fetch(t, h.service, h.url(message, "parts", 1)), http.StatusNotFound, "chat: a stored file is missing: that of the image")
}

func TestRoutes_AForksItemsNameItsOwnFiles(t *testing.T) {
	h := storing(t)
	png := paddedPNG(t, 200)
	h.message(t, protocol.InputImage{ImageURL: png})
	h.save(t, session.Artifact{Name: "a.txt", Type: "text/plain", Data: []byte("kept")})
	at := h.message(t, protocol.InputText{Text: "Here"})
	fork, err := h.service.Fork(t.Context(), h.session.ID(), chat.Fork{Entry: at})
	if err != nil || fork.Artifacts != 1 {
		t.Fatalf("the fork counts %d artifacts, %v; want 1", fork.Artifacts, err)
	}
	if err := h.service.Delete(t.Context(), h.session.ID()); err != nil {
		t.Fatal(err)
	}
	thread, err := h.service.Read(t.Context(), fork.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := shownImages(t, h.service, thread.Items); !slices.Equal(got, []string{png}) {
		t.Errorf("the fork shows %d images once its source is deleted, want its one", len(got))
	}
	as, _ := thread.Items[2]["artifacts"].([]chat.ArtifactLink)
	if len(as) != 1 || !strings.HasPrefix(as[0].Href, "/api/sessions/"+fork.ID+"/") || fetch(t, h.service, as[0].Href).Body.String() != "kept" {
		t.Errorf("the fork's output holds %+v, want its own copy", as)
	}
}

func TestRoutes_ADeletedSessionsFilesAreNotFound(t *testing.T) {
	h := storing(t)
	message := h.message(t, protocol.InputImage{ImageURL: paddedPNG(t, 200)})
	url := h.url(message, "parts", 0)
	if rec := fetch(t, h.service, url); rec.Code != http.StatusOK {
		t.Fatalf("GET = %d, want 200", rec.Code)
	}
	if err := h.service.Delete(t.Context(), h.session.ID()); err != nil {
		t.Fatal(err)
	}
	wantProblem(t, fetch(t, h.service, url), http.StatusNotFound, "No session has that id.")
}

type discarding struct{ header http.Header }

func (d discarding) Header() http.Header         { return d.header }
func (d discarding) Write(b []byte) (int, error) { return len(b), nil }
func (d discarding) WriteHeader(int)             {}

func TestRoutes_AnArtifactIsStreamed(t *testing.T) {
	const size = 32 << 20
	h := storing(t)
	entry := h.save(t, session.Artifact{Name: "a.zip", Type: "application/zip", Data: make([]byte, size)},
		session.Artifact{Name: "a.wav", Type: "audio/wav", Data: make([]byte, size)})
	for index := range 2 {
		f, err := h.service.Artifact(t.Context(), h.session.ID(), entry, index)
		if err != nil || f.Size != size {
			t.Fatalf("Artifact = %d bytes, %v; want %d", f.Size, err, size)
		}
		_ = f.Body.Close()
		api := handler(h.service)
		w := discarding{http.Header{}}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		api.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, h.url(entry, "artifacts", index), nil))
		runtime.ReadMemStats(&after)
		if got := w.header.Get("Content-Length"); got != strconv.Itoa(size) {
			t.Errorf("Content-Length = %q, want %d", got, size)
		}
		if used := after.TotalAlloc - before.TotalAlloc; used > 1<<20 {
			t.Errorf("sending %d MiB allocated %d KiB, want it streamed", size>>20, used>>10)
		}
	}
}
