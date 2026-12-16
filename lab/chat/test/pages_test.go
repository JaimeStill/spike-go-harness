package chat_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/session"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
)

const drawingType = "text/markdown; variant=drawing"

func showing(t *testing.T, show func(data []byte) ([]byte, error)) stored {
	t.Helper()
	h := storing(t)
	types, err := artifact.NewTypes([]artifact.Type{{Media: drawingType, Show: show}, artifact.SVG()})
	if err != nil {
		t.Fatal(err)
	}
	h.service.Types = types
	return h
}

func framed(data []byte) ([]byte, error) { return fmt.Appendf(nil, "<p>%s</p>", data), nil }

func drawing(body string) session.Artifact {
	return session.Artifact{Name: "a.md", Type: drawingType, Data: []byte(body)}
}

func (h stored) pages(t *testing.T) (listed, linked map[string]string) {
	t.Helper()
	listed, linked = map[string]string{}, map[string]string{}
	all, err := h.service.Artifacts(t.Context(), h.session.ID())
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range all {
		for _, a := range v.Versions {
			listed[fmt.Sprintf("%s %d", a.Name, a.Version)] = a.Page
		}
	}
	thread, err := h.service.Read(t.Context(), h.session.ID())
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range thread.Items {
		as, _ := it["artifacts"].([]chat.ArtifactLink)
		for _, a := range as {
			linked[fmt.Sprintf("%s %d", a.Name, a.Version)] = a.Page
		}
	}
	return listed, linked
}

func TestRoutes_AVersionWhoseTypeHasAShowSaysWhereItsPageIs(t *testing.T) {
	h := showing(t, framed)
	first := h.save(t, drawing("one"), session.Artifact{Name: "b.md", Type: "text/markdown", Data: []byte("b")})
	second := h.save(t, session.Artifact{Name: "a.md", Type: `Text/Markdown; charset=utf-8; variant="Drawing"`, Data: []byte("two")},
		session.Artifact{Name: "c.svg", Type: "image/svg+xml", Data: []byte("<svg/>")})
	want := map[string]string{
		"a.md 1": h.url(first, "artifacts", 0) + "/page", "a.md 2": h.url(second, "artifacts", 0) + "/page",
		"b.md 1": "", "c.svg 1": "",
	}
	listed, linked := h.pages(t)
	if fmt.Sprint(listed) != fmt.Sprint(want) || fmt.Sprint(linked) != fmt.Sprint(want) {
		t.Errorf("the list has the pages %v and the thread %v, want %v", listed, linked, want)
	}
	if raw := fetch(t, h.service, "/api/sessions/"+h.session.ID()+"/artifacts").Body.String(); strings.Count(raw, `"page"`) != 2 {
		t.Errorf("the list is sent as %s, want a page in two versions alone", raw)
	}

	h.service.Types = artifact.Types{}
	listed, linked = h.pages(t)
	for name := range want {
		if listed[name]+linked[name] != "" {
			t.Errorf("with no type registered %s has the pages %q and %q, want none", name, listed[name], linked[name])
		}
	}
	const none = "chat: the artifact's type has no page"
	wantProblem(t, fetch(t, h.service, want["a.md 1"]), http.StatusNotFound, none)
	if rec := fetch(t, h.service, h.url(first, "artifacts", 0)); rec.Body.String() != "one" {
		t.Errorf("GET the file of a type no longer registered = %d %s, want its bytes", rec.Code, rec.Body)
	}
}

func TestRoutes_APageIsSentAsASandboxedDownloadAndMadeEachTime(t *testing.T) {
	made := 0
	h := showing(t, func(data []byte) ([]byte, error) {
		made++
		return fmt.Appendf(nil, "<p>%s, drawing %d</p>", data, made), nil
	})
	url := h.url(h.save(t, drawing("one")), "artifacts", 0) + "/page"
	for n := 1; n <= 2; n++ {
		rec := fetch(t, h.service, url)
		if want := fmt.Sprintf("<p>one, drawing %d</p>", n); rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Errorf("GET %s = %d %q, want %q", url, rec.Code, rec.Body, want)
		}
		wantHeaders(t, rec, map[string]string{
			"Cache-Control": "no-store", "Content-Type": "text/html; charset=utf-8",
			"Content-Disposition": `attachment; filename="a.md.html"`, "ETag": "",
		})
	}
}

func TestRoutes_APageThatCantBeMadeSaysWhyAndTheServiceGoesOn(t *testing.T) {
	const fault = "Something went wrong while the page was made. The file itself is unharmed."
	for name, c := range map[string]struct {
		show   func([]byte) ([]byte, error)
		status int
		detail string
		logged bool
	}{
		"refused":  {func([]byte) ([]byte, error) { return nil, errors.New("the deck has\n  no content; write one slide") }, 422, "The deck has no content; write one slide.", false},
		"panicked": {func([]byte) ([]byte, error) { panic("secret of the panic") }, 500, fault, true},
		"empty":    {func([]byte) ([]byte, error) { return nil, nil }, 500, fault, false},
		"no words": {func([]byte) ([]byte, error) { return nil, errors.New("") }, 422, fault, false},
	} {
		t.Run(name, func(t *testing.T) {
			h := showing(t, func(data []byte) ([]byte, error) {
				if string(data) == "good" {
					return framed(data)
				}
				return c.show(data)
			})
			var log bytes.Buffer
			h.service.Logger = slog.New(slog.NewTextHandler(&log, nil))
			entry := h.save(t, drawing("bad"), drawing("good"))
			for range 3 {
				wantProblem(t, fetch(t, h.service, h.url(entry, "artifacts", 0)+"/page"), c.status, c.detail)
			}
			if got := strings.Contains(log.String(), "secret of the panic") && strings.Contains(log.String(), "pages_test.go"); got != c.logged {
				t.Errorf("the log is %q; the panic and its stack in it: %t, want %t", log.String(), got, c.logged)
			}
			if rec := fetch(t, h.service, h.url(entry, "artifacts", 0)); rec.Body.String() != "bad" {
				t.Errorf("GET the file = %d %s, want its bytes", rec.Code, rec.Body)
			}
			if rec := fetch(t, h.service, h.url(entry, "artifacts", 1)+"/page"); rec.Body.String() != "<p>good</p>" {
				t.Errorf("GET another page after three that failed = %d %s, want it", rec.Code, rec.Body)
			}
		})
	}
}

func TestRoutes_AFileOverTheLimitIsntReadForAPage(t *testing.T) {
	var asked []int
	h := showing(t, func(data []byte) ([]byte, error) {
		asked = append(asked, len(data))
		return []byte("<p>"), nil
	})
	entry := h.save(t, drawing(strings.Repeat("a", 500_000)), drawing(strings.Repeat("a", 500_001)), drawing(strings.Repeat("a", 32<<20)))
	if rec := fetch(t, h.service, h.url(entry, "artifacts", 0)+"/page"); rec.Code != http.StatusOK {
		t.Errorf("GET the page of a file at the limit = %d %s, want 200", rec.Code, rec.Body)
	}
	wantProblem(t, fetch(t, h.service, h.url(entry, "artifacts", 1)+"/page"), http.StatusUnprocessableEntity,
		"The file is too large to show: it is 500001 bytes, more than 500000 (500 kB).")
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	rec := fetch(t, h.service, h.url(entry, "artifacts", 2)+"/page")
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; rec.Code != http.StatusUnprocessableEntity || used > 1<<20 {
		t.Errorf("GET the page of 32 MiB = %d, allocating %d KiB, want it refused unread", rec.Code, used>>10)
	}
	if !slices.Equal(asked, []int{500_000}) {
		t.Errorf("pages were made of files of %d bytes, want the one at the limit alone", asked)
	}
}

func TestRoutes_APageOverTheLimitIsntSent(t *testing.T) {
	h := showing(t, func(data []byte) ([]byte, error) { return bytes.Repeat(data, 100_000), nil })
	entry := h.save(t, drawing("12345"), drawing("123456"))
	if rec := fetch(t, h.service, h.url(entry, "artifacts", 0)+"/page"); rec.Code != http.StatusOK || rec.Body.Len() != 500_000 {
		t.Errorf("GET a page at the limit = %d with %d bytes, want 200 with 500000", rec.Code, rec.Body.Len())
	}
	wantProblem(t, fetch(t, h.service, h.url(entry, "artifacts", 1)+"/page"), http.StatusUnprocessableEntity,
		"The page is too large to show: it is 600000 bytes, more than 500000 (500 kB).")
	if rec := fetch(t, h.service, h.url(entry, "artifacts", 1)); rec.Code != http.StatusOK || rec.Body.String() != "123456" {
		t.Errorf("GET the file itself = %d %s, want it whole", rec.Code, rec.Body)
	}
}

func TestRoutes_APageOfAnotherBranchIsMadeAndAForksIsItsOwn(t *testing.T) {
	h := showing(t, framed)
	start := h.message(t, protocol.InputText{Text: "Go"})
	left := h.url(h.save(t, drawing("left")), "artifacts", 0) + "/page"
	if err := h.session.Move(t.Context(), start); err != nil {
		t.Fatal(err)
	}
	h.save(t, drawing("right"))
	at := h.message(t, protocol.InputText{Text: "Here"})
	if rec := fetch(t, h.service, left); rec.Body.String() != "<p>left</p>" {
		t.Errorf("GET the page of the branch left = %d %s, want it", rec.Code, rec.Body)
	}
	fork, err := h.service.Fork(t.Context(), h.session.ID(), chat.Fork{Entry: at})
	if err != nil {
		t.Fatal(err)
	}
	all, err := h.service.Artifacts(t.Context(), fork.ID)
	if err != nil || len(all) != 1 || !strings.HasPrefix(all[0].Versions[0].Page, "/api/sessions/"+fork.ID+"/") {
		t.Fatalf("the fork lists %+v, %v; want a page of its own", all, err)
	}
	if rec := fetch(t, h.service, all[0].Versions[0].Page); rec.Body.String() != "<p>right</p>" {
		t.Errorf("GET the fork's page = %d %s, want it", rec.Code, rec.Body)
	}
}

func TestRoutes_APagesWrongIDsAndMissingBytesAreNotFound(t *testing.T) {
	h := showing(t, framed)
	entry := h.save(t, drawing("one"), session.Artifact{Name: "c.svg", Type: "image/svg+xml", Data: []byte("<svg/>")})
	const unknown = "01890a5d-ac96-774b-bcce-b302099a8057"
	const noArtifact = "chat: the session has no artifact there"
	for url, detail := range map[string]string{
		h.url(entry, "artifacts", 1) + "/page":                                 "chat: the artifact's type has no page",
		h.url(entry, "artifacts", 2) + "/page":                                 noArtifact,
		h.url(unknown, "artifacts", 0) + "/page":                               noArtifact,
		"/api/sessions/" + unknown + "/entries/" + entry + "/artifacts/0/page": "No session has that id.",
		"/api/sessions/nope/entries/" + entry + "/artifacts/0/page":            "No session has that id.",
	} {
		wantProblem(t, fetch(t, h.service, url), http.StatusNotFound, detail)
	}
	if err := os.RemoveAll(filepath.Join(h.service.ScratchDir, ".artifacts")); err != nil {
		t.Fatal(err)
	}
	wantProblem(t, fetch(t, h.service, h.url(entry, "artifacts", 0)+"/page"), http.StatusNotFound, `chat: a stored file is missing: artifact "a.md"`)
}

func TestRoutes_TwoPagesAreMadeAtOnceAndAnotherWaitsWhileItsRequestLasts(t *testing.T) {
	var started atomic.Int32
	entered, release := make(chan struct{}), make(chan struct{})
	h := showing(t, func(data []byte) ([]byte, error) {
		started.Add(1)
		entered <- struct{}{}
		<-release
		return framed(data)
	})
	url := h.url(h.save(t, drawing("one")), "artifacts", 0) + "/page"
	api := handler(h.service)
	get := func(ctx context.Context) <-chan *httptest.ResponseRecorder {
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() {
			rec := httptest.NewRecorder()
			api.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, url, nil))
			done <- rec
		}()
		return done
	}
	first, second := get(t.Context()), get(t.Context())
	<-entered
	<-entered
	leaving, leave := context.WithCancel(t.Context())
	left, third := get(leaving), get(t.Context())
	leave()
	if rec := <-left; rec.Code != http.StatusInternalServerError {
		t.Errorf("a request that ended as it waited = %d, want it given up", rec.Code)
	}
	h.message(t, protocol.InputText{Text: "Still here"})
	if _, err := h.service.Read(t.Context(), h.session.ID()); err != nil {
		t.Errorf("reading the session while its pages are made = %v", err)
	}
	if n := started.Load(); n != 2 {
		t.Errorf("%d pages are made at once, want 2", n)
	}
	release <- struct{}{}
	<-entered
	close(release)
	for _, done := range []<-chan *httptest.ResponseRecorder{first, second, third} {
		if rec := <-done; rec.Body.String() != "<p>one</p>" {
			t.Errorf("GET the page = %d %s, want it", rec.Code, rec.Body)
		}
	}
	if n := started.Load(); n != 3 {
		t.Errorf("%d pages were made, want the 3 whose requests lasted", n)
	}
}
