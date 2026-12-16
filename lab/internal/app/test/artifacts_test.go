package app_test

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"
	"github.com/standards-lab/go-core/graph"

	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/tool"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
	"github.com/JaimeStill/spike-go-harness/lab/internal/app"
	"github.com/JaimeStill/spike-go-harness/lab/internal/config"
	"github.com/JaimeStill/spike-go-harness/lab/internal/config/configtest"
)

func artifactsOf(t *testing.T, addr, id string) []chat.Versions {
	t.Helper()
	code, body := do(t, t.Context(), http.MethodGet, addr, "/api/sessions/"+id+"/artifacts", nil)
	if code != http.StatusOK {
		t.Fatalf("GET artifacts = %d %s, want 200", code, body)
	}
	return decode[chat.ArtifactList](t, body).Artifacts
}

func filesHolding(t *testing.T, root string, data []byte) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if bytes.Equal(b, data) {
			found = append(found, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestArtifacts_MediaIsStoredUnderTheProgramWithEitherBackend(t *testing.T) {
	for _, backend := range []string{config.BackendJSONL, config.BackendPostgres} {
		t.Run(backend, func(t *testing.T) {
			cfg := model(t, says("Hi."))
			cfg.Store.Backend = backend
			r := startWith(t, cfg, func(a *app.App) {
				if backend == config.BackendPostgres {
					a.Graph().Replace(a.Nodes().Streams, func(*graph.Scope) (store.Streams, error) { return &memory.Streams{}, nil })
				}
			})
			addr := waitForReady(t, r.log)
			sum := createSession(t, addr)
			s := follow(t, addr, "")
			data := picture(t, "image/png")
			post(t, addr, sum.ID, chat.Message{Text: "Look", Images: []string{protocol.DataURL("image/png", data)}})
			s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))

			blobs := filepath.Join(os.Getenv("HOME"), "agent", "harness-lab", ".artifacts")
			if found := filesHolding(t, blobs, data); len(found) != 1 {
				t.Errorf("%s holds the image in %q, want one file", blobs, found)
			}
			if found := filesHolding(t, cfg.Data.Dir, data); len(found) != 0 {
				t.Errorf("the data directory holds the image in %q, want none", found)
			}
		})
	}
}

func TestArtifacts_AMediaURLIsGoodAsItsEventArrives(t *testing.T) {
	gate := &aitest.Gate{}
	r := start(t, bothAliases(t, func(aitest.ChatRequest) aitest.Reply { return aitest.ChatReply{Text: "Seen.", Hold: gate} }))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	img, clip := protocol.DataURL("image/png", picture(t, "image/png")), clipURL(wav(4, 4))
	post(t, addr, sum.ID, chat.Message{Text: "Look", Images: []string{img}, Clips: []string{clip}})
	got := s.until(t, "the message's event", func(d delivered) bool { return d.event.Type == chat.TypeAppended })
	if parts, want := partsIn(t, addr, appendedItems(t, got)[0], "content"), []string{"Look", img, clip}; !slices.Equal(parts, want) {
		t.Errorf("the event's URLs give %d parts as it arrives, want the text, the image, and the clip", len(parts))
	}
	if event := got[len(got)-1].event.Data; bytes.Contains(event, []byte("base64")) || len(event) > 1<<10 {
		t.Errorf("the event is %d bytes, want it to carry no media: %.300s", len(event), event)
	}
	gate.Open()
	s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))
}

func TestArtifacts_ASavedFileIsCountedLinkedListedAndServed(t *testing.T) {
	const page = "<h1>Report</h1>"
	seen := &requests{}
	r := start(t, model(t, script(t, seen, map[string][]fcall{
		"Write it":   {{"fs_write", `{"path":"report.html","content":"<h1>Report</h1>"}`}},
		"Save it":    {{"save_artifact", `{"path":"report.html"}`}},
		"Change it":  {{"fs_write", `{"path":"report.html","content":"changed"}`}},
		"Restore it": {{"restore_artifact", `{"name":"report.html","version":1}`}},
	})))
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	answered(t, s, addr, sum.ID, "Write it")
	sendMessage(t, addr, sum.ID, "Save it")
	got := s.until(t, "the answer to end", settled(t, sum.ID, chat.Done))

	var links []any
	counted := -1
	for i, d := range got {
		if d.event.Type != chat.TypeAppended {
			continue
		}
		for _, it := range appendedItems(t, got[i:i+1]) {
			if as, ok := it["artifacts"].([]any); ok {
				links = append(links, as...)
				counted = stateOf(t, got[i+1]).Artifacts
			}
		}
	}
	if len(links) != 1 || counted != 1 {
		t.Fatalf("the stream links %v and the update after counts %d, want one artifact, counted", links, counted)
	}
	list := artifactsOf(t, addr, sum.ID)
	if len(list) != 1 || len(list[0].Versions) != 1 {
		t.Fatalf("the list = %+v, want one artifact with one version", list)
	}
	v := list[0].Versions[0]
	want := chat.Artifact{Entry: v.Entry, Name: "report.html", Version: 1, MediaType: "text/html", SavedBy: "assistant", Size: int64(len(page)),
		URL: "/api/sessions/" + sum.ID + "/entries/" + v.Entry + "/artifacts/0"}
	if v != want {
		t.Errorf("the version = %+v, want %+v", v, want)
	}
	link, _ := links[0].(map[string]any)
	if shown := map[string]any{"name": "report.html", "version": 1.0, "href": v.URL}; !maps.Equal(link, shown) {
		t.Errorf("the item links %v, want %v", link, shown)
	}
	code, header, body := get(t, addr, v.URL)
	if code != http.StatusOK || body != page || header.Get("Content-Disposition") != `attachment; filename="report.html"` ||
		header.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(header.Get("Content-Security-Policy"), "sandbox;") {
		t.Errorf("GET %s = %d %v %q, want the page as a sandboxed download", v.URL, code, header, body)
	}

	for _, text := range []string{"Change it", "Restore it"} {
		answered(t, s, addr, sum.ID, text)
	}
	thread := readThread(t, addr, sum.ID)
	if got, want := outcomesOf(thread.Items), []string{chat.Ran, chat.Ran, chat.Ran, chat.Ran}; !slices.Equal(got, want) || thread.Session.Artifacts != 1 {
		t.Errorf("the calls' outcomes are %q with %d artifacts, want %q with 1", got, thread.Session.Artifacts, want)
	}
	file := filepath.Join(os.Getenv("HOME"), "agent", "harness-lab", sum.ID, "report.html")
	if b, err := os.ReadFile(file); err != nil || string(b) != page {
		t.Errorf("the restored file holds %q, %v; want the version's bytes", b, err)
	}
}

func TestArtifacts_TheToolsAreOfferedToEverySessionUnderTheLabsRules(t *testing.T) {
	for name, network := range map[string]bool{"offline": false, "online": true} {
		t.Run(name, func(t *testing.T) {
			seen := &requests{}
			var outside fcall
			cfg := model(t, func(req aitest.ChatRequest) aitest.Reply {
				return script(t, seen, map[string][]fcall{
					"Save it":   {{"save_artifact", `{"path":"note.txt"}`}},
					"Save ours": {outside},
				})(req)
			})
			data, err := filepath.Abs(cfg.Data.Dir)
			if err != nil {
				t.Fatal(err)
			}
			labRule(t, cfg.Data.Dir, policy.Rule{Tool: "save_artifact", Argument: "path", Values: []string{"note.txt"}, Effect: policy.Deny})
			secret := filepath.Join(data, "secret.txt")
			if err := os.WriteFile(secret, []byte("secret"), 0o600); err != nil {
				t.Fatal(err)
			}
			outside = fcall{"save_artifact", `{"path":"` + secret + `"}`}
			r := start(t, cfg)
			addr := waitForReady(t, r.log)
			sum := createSession(t, addr)
			setSettings(t, addr, sum.ID, chat.Settings{Model: config.AliasAgent, Network: network})
			s := follow(t, addr, "")
			answered(t, s, addr, sum.ID, "Save it")
			answered(t, s, addr, sum.ID, "Save ours")

			if tools := offered(t, seen.all()[0]); !slices.Contains(tools, "save_artifact") || !slices.Contains(tools, "restore_artifact") {
				t.Errorf("the answer is offered %q, want both artifact tools", tools)
			}
			out := outputs(readThread(t, addr, sum.ID).Items)
			if len(out) != 2 || !strings.HasPrefix(out[0], chat.Refused) || !strings.Contains(out[1], "error") || len(artifactsOf(t, addr, sum.ID)) != 0 {
				t.Errorf("the calls answered %q; want the first refused by the rule, and the second failing on the lab's data", out)
			}
		})
	}
}

func saveParameters(t *testing.T, sources []tool.Source) string {
	t.Helper()
	for _, source := range sources {
		listed, err := source.Tools(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, tl := range listed {
			if tl.Name == "save_artifact" {
				return string(tl.Parameters)
			}
		}
	}
	t.Fatal("no save_artifact is offered")
	return ""
}

func TestArtifacts_TheModelIsOfferedTheTypesTheServiceShows(t *testing.T) {
	own, err := artifact.NewTypes([]artifact.Type{{Media: "text/x-own", Create: "A file of our own."}})
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		replace func(*app.App)
		shown   map[string]bool
	}{
		"the lab's": {func(*app.App) {}, map[string]bool{
			"text/html": false, "application/xhtml+xml": false, "image/svg+xml": false,
			"text/markdown; variant=slides": true, "application/vnd.jsoncanvas+json": true,
		}},
		"another list": {func(a *app.App) {
			a.Graph().Replace(a.Nodes().Types, func(*graph.Scope) (artifact.Types, error) { return own, nil })
		}, map[string]bool{"text/x-own": false}},
	} {
		t.Run(name, func(t *testing.T) {
			a := app.New(configtest.Config(t), io.Discard)
			c.replace(a)
			sys, err := a.Graph().Build(a.Nodes().Chat)
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			service := sys.Get(a.Nodes().Chat)
			shown := map[string]bool{}
			for _, typ := range service.Types.All() {
				shown[typ.Media] = typ.Show != nil
				for network, sources := range map[string][]tool.Source{"off": service.Tools, "on": service.NetworkTools} {
					if said := saveParameters(t, sources); typ.Create == "" || !strings.Contains(said, typ.Media) {
						t.Errorf("with the network %s save_artifact says %q, want it to name %s", network, said, typ.Media)
					}
				}
			}
			if !maps.Equal(shown, c.shown) {
				t.Errorf("the service's types, and whether each is shown as a page, are %v, want %v", shown, c.shown)
			}
		})
	}
}

func TestArtifacts_ADeckAndABoardAreSavedAndShownAsPages(t *testing.T) {
	const deck = "# One\n\n---\n\n# Two\n"
	const board = `{"nodes":[{"id":"a","type":"text","x":0,"y":0,"width":200,"height":80,"text":"Hello"}]}`
	cfg := model(t, script(t, &requests{}, map[string][]fcall{
		"Write": {
			{"fs_write", arguments(t, map[string]string{"path": "talk.slides.md", "content": deck})},
			{"fs_write", arguments(t, map[string]string{"path": "plan.canvas", "content": board})},
		},
		"Save": {{"save_artifact", `{"path":"talk.slides.md"}`}, {"save_artifact", `{"path":"plan.canvas"}`}},
	}))
	r := start(t, cfg)
	addr := waitForReady(t, r.log)
	sum := createSession(t, addr)
	s := follow(t, addr, "")
	answered(t, s, addr, sum.ID, "Write")
	sendMessage(t, addr, sum.ID, "Save")
	linked := map[string]any{}
	for _, d := range s.until(t, "the answer to end", settled(t, sum.ID, chat.Done)) {
		if d.event.Type != chat.TypeAppended {
			continue
		}
		for _, it := range appendedItems(t, []delivered{d}) {
			as, _ := it["artifacts"].([]any)
			for _, a := range as {
				link, _ := a.(map[string]any)
				linked[fmt.Sprint(link["name"])] = link["page"]
			}
		}
	}
	want := map[string]struct{ media, file, holds string }{
		"talk.slides.md": {"text/markdown; variant=slides", deck, "Slide 2 of 2"},
		"plan.canvas":    {"application/vnd.jsoncanvas+json", board, "Hello"},
	}
	list := artifactsOf(t, addr, sum.ID)
	if len(list) != len(want) {
		t.Fatalf("the list = %+v, want the deck and the board", list)
	}
	for _, a := range list {
		v, w := a.Versions[0], want[a.Name]
		if v.MediaType != w.media || v.Page != v.URL+"/page" || linked[a.Name] != v.Page {
			t.Errorf("%s = %+v, its link's page %v; want it of type %s, with one page", a.Name, v, linked[a.Name], w.media)
		}
		code, header, page := get(t, addr, v.Page)
		if code != http.StatusOK || !strings.Contains(page, w.holds) || header.Get("Cache-Control") != "no-store" ||
			!strings.HasPrefix(header.Get("Content-Security-Policy"), "sandbox;") || !strings.HasPrefix(header.Get("Content-Disposition"), "attachment;") {
			t.Errorf("GET %s = %d %v %q, want a page that holds %q as a sandboxed download", v.Page, code, header, page, w.holds)
		}
		if code, _, file := get(t, addr, v.URL); code != http.StatusOK || file != w.file {
			t.Errorf("GET %s = %d %q, want the file itself", v.URL, code, file)
		}
	}
}
