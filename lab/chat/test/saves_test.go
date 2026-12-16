package chat_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"
	"github.com/standards-lab/go-core/event"
	"github.com/standards-lab/go-web-sdk"

	"github.com/JaimeStill/spike-go-harness/artifact"
	"github.com/JaimeStill/spike-go-harness/session"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
)

const checkedType = "text/plain; variant=x"

func checking(t *testing.T, check func(data []byte) (string, error)) stored {
	t.Helper()
	h := storing(t)
	types, err := artifact.NewTypes([]artifact.Type{{Media: checkedType, Suffix: ".x", Check: check}})
	if err != nil {
		t.Fatal(err)
	}
	h.service.Types = types
	return h
}

func passing([]byte) (string, error) { return "", nil }

func file(name, media, body string) session.Artifact {
	return session.Artifact{Name: name, Type: media, Data: []byte(body)}
}

func (h stored) post(t *testing.T, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return request(t, h.service, http.MethodPost, path, nil, body)
}

func (h stored) edit(t *testing.T, entry, body string) *httptest.ResponseRecorder {
	t.Helper()
	return h.post(t, h.url(entry, "artifacts", 0)+"/edits", body)
}

func (h stored) copy(t *testing.T, entry, name string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(chat.Copy{Name: name})
	if err != nil {
		t.Fatal(err)
	}
	return h.post(t, h.url(entry, "artifacts", 0)+"/copies", string(body))
}

func saved(t *testing.T, rec *httptest.ResponseRecorder) chat.Saved {
	t.Helper()
	if rec.Code != http.StatusCreated {
		t.Fatalf("the save = %d %s, want 201", rec.Code, rec.Body)
	}
	return decoded[chat.Saved](t, rec.Body.String())
}

func (h stored) versions(t *testing.T, id string) []string {
	t.Helper()
	all, err := h.service.Artifacts(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, a := range all {
		for _, v := range a.Versions {
			out = append(out, fmt.Sprintf("%s %d %s", v.Name, v.Version, v.SavedBy))
		}
	}
	return out
}

func (h stored) wantVersions(t *testing.T, id string, want ...string) {
	t.Helper()
	if got := h.versions(t, id); !slices.Equal(got, want) {
		t.Errorf("the session lists %q, want %q", got, want)
	}
}

func (h stored) eventsAfter(t *testing.T, cursor string) []event.Event {
	t.Helper()
	marker, all := created(t, h.service), errors.New("every event is read")
	ctx, cancel := context.WithTimeout(t.Context(), wait)
	defer cancel()
	var out []event.Event
	err := h.service.Follow(ctx, cursor, func(e chat.Event) error {
		ce, err := event.DecodeJSON(e.Document)
		switch {
		case err != nil:
			return err
		case ce.Subject == marker:
			return all
		case ce.Subject == h.session.ID():
			out = append(out, ce)
		}
		return nil
	})
	if !errors.Is(err, all) {
		t.Fatalf("Follow = %v before the last event", err)
	}
	return out
}

func (h stored) unchangedBy(t *testing.T, act func()) {
	t.Helper()
	before := h.thread(t)
	act()
	if after := h.thread(t); after.Session.Last != before.Session.Last || after.Session.Artifacts != before.Session.Artifacts {
		t.Errorf("a refused save left %+v, want the session as it was, %+v", after.Session, before.Session)
	}
	if got := h.eventsAfter(t, before.Cursor); len(got) != 0 {
		t.Errorf("a refused save published %d events, the first %s, want none", len(got), got[0].Type)
	}
}

func wantRefused(t *testing.T, rec *httptest.ResponseRecorder, status int, typ, detail string) (newest any) {
	t.Helper()
	wantProblem(t, rec, status, detail)
	p := decoded[web.Problem](t, rec.Body.String())
	if p.Type != typ {
		t.Errorf("the refusal's type is %q, want %q", p.Type, typ)
	}
	newest, has := p.Extras["newest"]
	if has != (typ == chat.SaveStaleType) {
		t.Errorf("a refusal of %s has a newest version: %t", typ, has)
	}
	return newest
}

func TestRoutes_AnEditAndACopyAreStoredAndReachAnotherPage(t *testing.T) {
	h := checking(t, func(data []byte) (string, error) { return "It has " + string(data) + ".", nil })
	h.append(t, asked("Write it"))
	first := h.save(t, file("a.x", checkedType, "one"))
	h.append(t, said("Done"))
	h.wantVersions(t, h.session.ID(), "a.x 1 assistant")

	for _, c := range []struct {
		name string
		save func() *httptest.ResponseRecorder
		note string
		want []string
	}{
		{"a.x", func() *httptest.ResponseRecorder { return h.edit(t, first, "two") }, "It has two.", []string{"a.x 2 user", "a.x 1 assistant"}},
		{"b.x", func() *httptest.ResponseRecorder { return h.copy(t, first, "b.x") }, "It has one.", []string{"b.x 1 user", "a.x 2 user", "a.x 1 assistant"}},
	} {
		cursor := h.thread(t).Cursor
		got := saved(t, c.save())
		if got.Note != c.note {
			t.Errorf("the save of %s has the note %q, want %q", c.name, got.Note, c.note)
		}
		h.wantVersions(t, h.session.ID(), c.want...)
		listed, err := h.service.Artifacts(t.Context(), h.session.ID())
		if err != nil || listed[0].Versions[0] != got.Version {
			t.Errorf("the save returned %+v, want the newest the list has, %+v, %v", got.Version, listed[0].Versions[0], err)
		}

		events := h.eventsAfter(t, cursor)
		if len(events) != 2 || events[0].Type != chat.TypeAppended || events[1].Type != chat.TypeUpdated {
			t.Fatalf("the save of %s published %d events, want its items and then the session", c.name, len(events))
		}
		items := decoded[chat.Appended](t, string(events[0].Data)).Items
		if len(items) != 2 || items[0]["type"] != "function_call" || items[1]["id"] != got.Version.Entry || items[1]["outcome"] != "User" {
			t.Errorf("the save's items are %v, want a call and the output that says User", items)
		}
		if links := fmt.Sprint(items[1]["artifacts"]); !strings.Contains(links, got.Version.URL) {
			t.Errorf("the save's output links %s, want %s", links, got.Version.URL)
		}
		if sum := decoded[chat.Summary](t, string(events[1].Data)); sum.Last != got.Version.Entry || sum.State != chat.Done || sum.Title != "Write it" {
			t.Errorf("the session is published as %+v, want it done and ending at the save", sum)
		}
		thread := h.thread(t).Items
		if last := thread[len(thread)-1]; last["outcome"] != "User" {
			t.Errorf("the thread read again says %v of the save, want User", last["outcome"])
		}
	}
}

func TestRoutes_AnEditKeepsItsBytesExactly(t *testing.T) {
	for name, body := range map[string]string{
		"CRLF":              "one\r\ntwo\r\n",
		"mixed endings":     "one\r\ntwo\nthree\rfour",
		"a byte order mark": "\ufeffone\r\n",
		"non-ASCII text":    "Ærøskøbing, 東京, 🙂 \x00end",
		"no text":           "",
		"the limit":         strings.Repeat("é", 250_000),
	} {
		t.Run(name, func(t *testing.T) {
			h := storing(t)
			got := saved(t, h.edit(t, h.save(t, file("a.txt", "text/plain", "one")), body))
			if rec := fetch(t, h.service, got.Version.URL); rec.Body.String() != body || got.Version.Size != int64(len(body)) {
				t.Errorf("the version holds %d bytes and says %d, want the %d sent, unchanged", rec.Body.Len(), got.Version.Size, len(body))
			}
		})
	}
}

func TestRoutes_ARefusedSaveSaysWhyAndStoresNothing(t *testing.T) {
	const (
		badName = `That name can't be used. A name is 1 to 255 bytes long, has no slash, backslash, or control character, and isn't "." or "..".`
		refused = "The file has no end; write one."
		waits   = "The session waits on your decisions. Make them, then save once the answer ends."
		cutOff  = "The last answer was cut off. Continue it, then save once it ends."
		strands = "A failed answer left a call with no output, so this branch can't go on. Edit or fork an earlier message to go on from there."
		off     = "The session's current branch doesn't have this version. Switch to the branch that has it, then save."
	)
	call := protocol.FunctionCall{CallID: "c9", Name: "ask", Arguments: `{}`}
	for name, c := range map[string]struct {
		leave  func(t *testing.T, h stored, entry string)
		save   func(t *testing.T, h stored, entry string) *httptest.ResponseRecorder
		status int
		typ    string
		detail string
	}{
		"text over the limit": {
			save: func(t *testing.T, h stored, entry string) *httptest.ResponseRecorder {
				return h.edit(t, entry, strings.Repeat("a", 500_001))
			},
			status: http.StatusRequestEntityTooLarge, typ: chat.SaveTooLargeType, detail: "The text is too large to save: it is more than 500000 bytes (500 kB).",
		},
		"bytes that aren't UTF-8": {
			save: func(t *testing.T, h stored, entry string) *httptest.ResponseRecorder {
				return h.edit(t, entry, "caf\xe9")
			},
			status: http.StatusUnprocessableEntity, typ: chat.SaveNotTextType, detail: "The text isn't valid UTF-8, so it can't be saved.",
		},
		"an edit the check refuses": {
			save:   func(t *testing.T, h stored, entry string) *httptest.ResponseRecorder { return h.edit(t, entry, "bad") },
			status: http.StatusUnprocessableEntity, typ: chat.SaveRefusedType, detail: refused,
		},
		"a copy whose new type refuses it": {
			leave: func(t *testing.T, h stored, _ string) { h.save(t, file("b.txt", "text/plain", "bad")) },
			save: func(t *testing.T, h stored, _ string) *httptest.ResponseRecorder {
				return h.copy(t, h.summary(t).Last, "b.x")
			},
			status: http.StatusUnprocessableEntity, typ: chat.SaveRefusedType, detail: refused,
		},
		"a name that is taken": {
			save:   func(t *testing.T, h stored, entry string) *httptest.ResponseRecorder { return h.copy(t, entry, "a.x") },
			status: http.StatusConflict, typ: chat.SaveNameTakenType, detail: "An artifact here already has that name. Choose another.",
		},
		"a name that isn't allowed": {
			save:   func(t *testing.T, h stored, entry string) *httptest.ResponseRecorder { return h.copy(t, entry, "a/b") },
			status: http.StatusUnprocessableEntity, typ: chat.SaveNameType, detail: badName,
		},
		"no name": {
			save:   func(t *testing.T, h stored, entry string) *httptest.ResponseRecorder { return h.copy(t, entry, "") },
			status: http.StatusUnprocessableEntity, typ: chat.SaveNameType, detail: badName,
		},
		"a copy of missing bytes": {
			leave: func(t *testing.T, h stored, _ string) {
				if err := os.RemoveAll(filepath.Join(h.service.ScratchDir, ".artifacts")); err != nil {
					t.Fatal(err)
				}
			},
			save:   func(t *testing.T, h stored, entry string) *httptest.ResponseRecorder { return h.copy(t, entry, "b.x") },
			status: http.StatusNotFound, typ: chat.SaveMissingType, detail: "The version's file is missing, so it can't be copied.",
		},
		"an edit of a name on another branch": {
			leave:  func(t *testing.T, h stored, _ string) { h.leaveBranch(t) },
			save:   func(t *testing.T, h stored, entry string) *httptest.ResponseRecorder { return h.edit(t, entry, "two") },
			status: http.StatusConflict, typ: chat.SaveNotOnBranchType, detail: off,
		},
		"a copy of a version on another branch": {
			leave:  func(t *testing.T, h stored, _ string) { h.leaveBranch(t) },
			save:   func(t *testing.T, h stored, entry string) *httptest.ResponseRecorder { return h.copy(t, entry, "b.x") },
			status: http.StatusConflict, typ: chat.SaveNotOnBranchType, detail: off,
		},
		"a call that waits": {
			leave: func(t *testing.T, h stored, _ string) {
				h.append(t, session.Begin{})
				at := h.append(t, session.Item{Item: call})[0].ID
				h.append(t, session.Stop{Suspended: []session.Suspended{{Entry: at, Call: call}}}, session.End{Outcome: session.Stopped})
			},
			save:   func(t *testing.T, h stored, entry string) *httptest.ResponseRecorder { return h.edit(t, entry, "two") },
			status: http.StatusConflict, typ: chat.SaveBusyType, detail: waits,
		},
		"an unfinished answer": {
			leave:  func(t *testing.T, h stored, _ string) { h.append(t, session.Begin{}) },
			save:   func(t *testing.T, h stored, entry string) *httptest.ResponseRecorder { return h.copy(t, entry, "b.x") },
			status: http.StatusConflict, typ: chat.SaveBusyType, detail: cutOff,
		},
		"a call a failed answer left": {
			leave: func(t *testing.T, h stored, _ string) {
				h.append(t, session.Begin{}, session.Item{Item: call}, session.End{Outcome: session.Failed})
			},
			save:   func(t *testing.T, h stored, entry string) *httptest.ResponseRecorder { return h.edit(t, entry, "two") },
			status: http.StatusConflict, typ: chat.SaveBusyType, detail: strands,
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := checking(t, func(data []byte) (string, error) {
				if string(data) == "bad" {
					return "", errors.New("the file has\n no end; write one")
				}
				return "", nil
			})
			h.append(t, asked("Write it"))
			entry := h.save(t, file("a.x", checkedType, "one"))
			if c.leave != nil {
				c.leave(t, h, entry)
			}
			h.unchangedBy(t, func() { wantRefused(t, c.save(t, h, entry), c.status, c.typ, c.detail) })
		})
	}
}

func (h stored) leaveBranch(t *testing.T) {
	t.Helper()
	if err := h.session.Move(t.Context(), h.session.Branch()[0].ID); err != nil {
		t.Fatal(err)
	}
	h.append(t, said("Another way"))
}

func TestRoutes_AStaleEditIsRefusedWithTheNewestVersionItCanBeSavedFrom(t *testing.T) {
	h := checking(t, passing)
	first := h.save(t, file("a.x", checkedType, "one"))
	newest := saved(t, h.edit(t, first, "two")).Version
	var refusedWith any
	h.unchangedBy(t, func() {
		refusedWith = wantRefused(t, h.edit(t, first, "three"), http.StatusConflict, chat.SaveStaleType, "The edit didn't begin from the newest version, which is version 2.")
	})
	given, err := json.Marshal(refusedWith)
	if err != nil {
		t.Fatal(err)
	}
	if got := decoded[chat.Artifact](t, string(given)); got != newest {
		t.Fatalf("the refusal has the newest version %+v, want %+v", got, newest)
	}
	saved(t, h.post(t, newest.URL+"/edits", "three"))
	h.wantVersions(t, h.session.ID(), "a.x 3 user", "a.x 2 user", "a.x 1 assistant")
}

func TestRoutes_ASaveOfNoArtifactIsNotFound(t *testing.T) {
	h := storing(t)
	entry := h.save(t, file("a.txt", "text/plain", "one"))
	const unknown = "01890a5d-ac96-774b-bcce-b302099a8057"
	for url, detail := range map[string]string{
		h.url(entry, "artifacts", 1):                                      "chat: the session has no artifact there",
		h.url(unknown, "artifacts", 0):                                    "chat: the session has no artifact there",
		"/api/sessions/" + unknown + "/entries/" + entry + "/artifacts/0": "No session has that id.",
		"/api/sessions/nope/entries/" + entry + "/artifacts/0":            "No session has that id.",
	} {
		wantProblem(t, h.post(t, url+"/edits", "two"), http.StatusNotFound, detail)
		wantProblem(t, h.post(t, url+"/copies", `{"name":"b.txt"}`), http.StatusNotFound, detail)
	}
	h.wantVersions(t, h.session.ID(), "a.txt 1 assistant")
}

func TestRoutes_AVersionOfAnyTypeIsCopiedUpToItsLimit(t *testing.T) {
	const most = 32 << 20
	h := storing(t)
	large := bytes.Repeat([]byte{0xff}, most+1)
	fits := h.save(t, session.Artifact{Name: "a.bin", Type: "application/octet-stream", Data: large[:most]})
	over := h.save(t, session.Artifact{Name: "b.bin", Type: "application/octet-stream", Data: large})
	got := saved(t, h.copy(t, fits, "c.bin")).Version
	if rec := fetch(t, h.service, got.URL); !bytes.Equal(rec.Body.Bytes(), large[:most]) || got.MediaType != "application/octet-stream" {
		t.Errorf("the copy holds %d bytes of %s, want those of its source", rec.Body.Len(), got.MediaType)
	}
	h.unchangedBy(t, func() {
		wantRefused(t, h.copy(t, over, "d.bin"), http.StatusRequestEntityTooLarge, chat.SaveTooLargeType,
			"The version is too large to copy: it is 33554433 bytes, more than 33554432 (32 MiB).")
	})
}

func TestRoutes_ACheckThatPanicsRefusesTheSaveAndFreesTheSession(t *testing.T) {
	h := checking(t, func(data []byte) (string, error) {
		if string(data) == "bad" {
			panic("secret of the panic")
		}
		return "", nil
	})
	var log bytes.Buffer
	h.service.Logger = slog.New(slog.NewTextHandler(&log, nil))
	entry := h.save(t, file("a.x", checkedType, "one"))
	h.unchangedBy(t, func() {
		wantRefused(t, h.edit(t, entry, "bad"), http.StatusInternalServerError, chat.SaveFaultType, "Something went wrong while the file was checked, so it wasn't saved.")
	})
	if got := log.String(); !strings.Contains(got, "secret of the panic") || !strings.Contains(got, "saves_test.go") {
		t.Errorf("the log is %q, want the panic and its stack", got)
	}
	saved(t, h.edit(t, entry, "good"))
	if _, err := h.service.Send(t.Context(), h.session.ID(), chat.Message{Text: "Go on"}); err != nil {
		t.Errorf("Send after the panic = %v, want the session free", err)
	}
}

func TestRoutes_ASaveIsRefusedWhileAnAnswerRuns(t *testing.T) {
	h, gate := checking(t, passing), &aitest.Gate{}
	h.answeredBy(t, func(aitest.ChatRequest) aitest.Reply {
		return aitest.ChatReply{Chunks: []string{"Half", " way"}, Hold: gate, HoldAfter: 1}
	})
	entry := h.save(t, file("a.x", checkedType, "one"))
	if _, err := h.service.Send(t.Context(), h.session.ID(), chat.Message{Text: "Go on"}); err != nil {
		t.Fatal(err)
	}
	gate.Await(t, 1)
	const runs = "An answer is running. Save once it ends."
	wantRefused(t, h.edit(t, entry, "two"), http.StatusConflict, chat.SaveBusyType, runs)
	wantRefused(t, h.copy(t, entry, "b.x"), http.StatusConflict, chat.SaveBusyType, runs)
	h.wantVersions(t, h.session.ID(), "a.x 1 assistant")
	gate.Open()
	settled(t, h.service, h.session.ID())
	saved(t, h.edit(t, entry, "two"))
}

func (h stored) answeredBy(t *testing.T, reply func(aitest.ChatRequest) aitest.Reply) {
	t.Helper()
	h.service.Models[0].Client = service(t, 0, reply).Models[0].Client
}

func TestRoutes_WhatComesDuringASaveWaitsForItAndIsNotLost(t *testing.T) {
	var held atomic.Bool
	entered, release := make(chan struct{}), make(chan struct{})
	h := checking(t, func([]byte) (string, error) {
		if held.CompareAndSwap(true, false) {
			entered <- struct{}{}
			<-release
		}
		return "", nil
	})
	sent := make(chan string, 1)
	h.answeredBy(t, func(req aitest.ChatRequest) aitest.Reply {
		sent <- fmt.Sprint(req.Messages)
		return aitest.ChatReply{Text: "Done."}
	})
	s, id := h.service, h.session.ID()
	entry := h.save(t, file("a.x", checkedType, "one"))
	last := h.thread(t).Session.Last
	held.Store(true)
	edited := make(chan *httptest.ResponseRecorder, 1)
	go func() { edited <- h.edit(t, entry, "two") }()
	<-entered

	for what, act := range map[string]func(ctx context.Context) error{
		"Send":   func(ctx context.Context) error { _, err := s.Send(ctx, id, chat.Message{Text: "Too soon"}); return err },
		"Move":   func(ctx context.Context) error { _, err := s.Move(ctx, id, chat.Move{Entry: last}); return err },
		"Delete": func(ctx context.Context) error { return s.Delete(ctx, id) },
		"a copy": func(ctx context.Context) error {
			_, err := s.SaveCopy(ctx, id, entry, 0, chat.Copy{Name: "b.x"})
			return err
		},
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		if err := act(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s during a save = %v, want it to wait until its ctx ends", what, err)
		}
		cancel()
	}
	if got := atOnce(t, "Read", func() (chat.Thread, error) { return s.Read(t.Context(), id) }); got.Session.State != chat.Done {
		t.Errorf("the session being saved to is %s, want done", got.Session.State)
	}
	other := created(t, s)
	atOnce(t, "Send to another session", func() (chat.Summary, error) { return s.Send(t.Context(), other, chat.Message{Text: "One"}) })
	<-sent

	answered := make(chan error, 1)
	go func() {
		_, err := s.Send(t.Context(), id, chat.Message{Text: "Go on"})
		answered <- err
	}()
	close(release)
	saved(t, <-edited)
	if err := <-answered; err != nil {
		t.Fatalf("Send during a save = %v, want the message taken", err)
	}
	if got := <-sent; !strings.Contains(got, "The person edited") || !strings.Contains(got, "Go on") || strings.Contains(got, "Too soon") {
		t.Errorf("the model was sent %s, want the edit and then the message", got)
	}
	if sum := settled(t, s, id); sum.State != chat.Done || sum.Failure != "" || len(sum.Unsent) != 0 {
		t.Errorf("the session is %+v, want the message answered", sum)
	}
}

func TestService_ASaveThatHasBegunIsStoredThoughItsCallerLeavesAndShutdownWaitsForIt(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	h := checking(t, func([]byte) (string, error) {
		entered <- struct{}{}
		<-release
		return "", nil
	})
	entry := h.save(t, file("a.x", checkedType, "one"))
	ctx, leave := context.WithCancel(t.Context())
	edited := make(chan error, 1)
	go func() {
		_, err := h.service.SaveEdit(ctx, h.session.ID(), entry, 0, []byte("two"))
		edited <- err
	}()
	<-entered
	leave()
	short, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := h.service.Shutdown(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Shutdown during a save = %v, want it to wait", err)
	}
	close(release)
	if err := <-edited; err != nil {
		t.Errorf("SaveEdit whose caller left = %v, want it stored", err)
	}
	if err := h.service.Shutdown(t.Context()); err != nil {
		t.Errorf("Shutdown after the save = %v", err)
	}
	h.wantVersions(t, h.session.ID(), "a.x 2 user", "a.x 1 assistant")
	if rec := h.edit(t, entry, "three"); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("a save after Shutdown = %d %s, want 503", rec.Code, rec.Body)
	}
}

func TestRoutes_OfTwoSavesAtOnceOneIsStored(t *testing.T) {
	h := checking(t, passing)
	first := h.save(t, file("a.x", checkedType, "one"))
	both := func(save func(n int) *httptest.ResponseRecorder) (stored, refused *httptest.ResponseRecorder) {
		t.Helper()
		var recs [2]*httptest.ResponseRecorder
		var wg sync.WaitGroup
		for n := range recs {
			wg.Go(func() { recs[n] = save(n) })
		}
		wg.Wait()
		if recs[0].Code != http.StatusCreated {
			recs[0], recs[1] = recs[1], recs[0]
		}
		return recs[0], recs[1]
	}
	from := first
	for round := range 10 {
		one, other := both(func(n int) *httptest.ResponseRecorder {
			return h.edit(t, from, fmt.Sprintf("round %d by %d", round, n))
		})
		from = saved(t, one).Version.Entry
		given := wantRefused(t, other, http.StatusConflict, chat.SaveStaleType, fmt.Sprintf("The edit didn't begin from the newest version, which is version %d.", round+2))
		if newest, _ := given.(map[string]any); newest["entry"] != from {
			t.Errorf("the refused edit is given %v, want the version that was stored, %s", newest, from)
		}
		name := fmt.Sprintf("copy %d.x", round)
		one, other = both(func(int) *httptest.ResponseRecorder { return h.copy(t, first, name) })
		saved(t, one)
		wantRefused(t, other, http.StatusConflict, chat.SaveNameTakenType, "An artifact here already has that name. Choose another.")
	}
	if got := len(h.versions(t, h.session.ID())); got != 1+10+10 {
		t.Errorf("the session has %d versions, want one stored of each two", got)
	}
}

func TestRoutes_ASaveIsStoredAfterAnotherProcessChangesTheSession(t *testing.T) {
	var h stored
	var changed atomic.Bool
	h = checking(t, func([]byte) (string, error) {
		if changed.CompareAndSwap(false, true) {
			h.append(t, said("From elsewhere"))
		}
		return "", nil
	})
	entry := h.save(t, file("a.x", checkedType, "one"))
	saved(t, h.edit(t, entry, "two"))
	items := h.thread(t).Items
	if got := line(items); len(got) != 3 || got[1] != "From elsewhere" || !strings.HasPrefix(got[2], "User: ") {
		t.Errorf("the thread shows %q, want the edit after what the other process stored", got)
	}
}

func (h stored) forkedAt(t *testing.T, entry string) chat.Thread {
	t.Helper()
	rec := request(t, h.service, http.MethodPost, "/api/sessions/"+h.session.ID()+"/forks", map[string]string{"Content-Type": "application/json"}, fmt.Sprintf(`{"entry":%q}`, entry))
	if rec.Code != http.StatusCreated {
		t.Fatalf("the fork = %d %s, want 201", rec.Code, rec.Body)
	}
	thread, err := h.service.Read(t.Context(), decoded[chat.Summary](t, rec.Body.String()).ID)
	if err != nil {
		t.Fatal(err)
	}
	return thread
}

func TestRoutes_AForkFromTheLastMessageBringsTheSavesAfterIt(t *testing.T) {
	h := checking(t, passing)
	question := h.append(t, asked("Write it"))[0].ID
	first := h.save(t, file("a.x", checkedType, "one"))
	answer := h.append(t, said("Done"))[0].ID
	h.append(t, replied(10, 5), session.End{Outcome: session.Finished})

	h.wantVersions(t, h.forkedAt(t, answer).Session.ID, "a.x 1 assistant")
	edit := saved(t, h.edit(t, first, "two")).Version.Entry
	h.wantVersions(t, h.forkedAt(t, answer).Session.ID, "a.x 2 user", "a.x 1 assistant")
	last := saved(t, h.copy(t, edit, "b.x")).Version.Entry
	fork := h.forkedAt(t, answer)
	h.wantVersions(t, fork.Session.ID, "b.x 1 user", "a.x 2 user", "a.x 1 assistant")
	if o := fork.Session.Origin; o == nil || o.Entry != last || fork.Session.Last != last {
		t.Errorf("the fork's origin is %+v and its last entry %s, want the last save, %s", o, fork.Session.Last, last)
	}
	if got := fork.Items[len(fork.Items)-1]["outcome"]; got != "User" {
		t.Errorf("the fork says %v of the save, want User", got)
	}
	h.wantVersions(t, h.forkedAt(t, question).Session.ID)

	s, id := h.service, h.session.ID()
	if _, err := s.Send(t.Context(), id, chat.Message{Text: "Again"}); err != nil {
		t.Fatal(err)
	}
	settled(t, s, id)
	h.wantVersions(t, h.forkedAt(t, answer).Session.ID, "a.x 1 assistant")
	if _, err := s.Send(t.Context(), fork.Session.ID, chat.Message{Text: "Go on"}); err != nil {
		t.Fatal(err)
	}
	if sum := settled(t, s, fork.Session.ID); sum.State != chat.Done || sum.Failure != "" {
		t.Errorf("the fork went on as %+v, want it answered", sum)
	}
}

func TestRoutes_AForkFromTheLastMessageBringsTheFailedAnswerBeforeASave(t *testing.T) {
	h := checking(t, passing)
	first := h.save(t, file("a.x", checkedType, "one"))
	h.append(t, session.Begin{})
	question := h.append(t, asked("Change it"))[0].ID
	h.called(t, "c1", `{"error":"the answer failed"}`, true)
	h.append(t, session.End{Outcome: session.Failed})
	saved(t, h.edit(t, first, "two"))

	fork := h.forkedAt(t, question)
	h.wantVersions(t, fork.Session.ID, "a.x 2 user", "a.x 1 assistant")
	if got := line(fork.Items); len(got) != 4 || got[2] != `Ran: {"error":"the answer failed"}` {
		t.Errorf("the fork shows %q, want the failed answer's call before the edit", got)
	}
	if _, err := h.service.Send(t.Context(), fork.Session.ID, chat.Message{Text: "Go on"}); err != nil {
		t.Fatal(err)
	}
	if sum := settled(t, h.service, fork.Session.ID); sum.State != chat.Done || sum.Failure != "" {
		t.Errorf("the fork went on as %+v, want it answered", sum)
	}
}

func TestRoutes_AForkFromAnotherBranchsLastMessageBringsNoSave(t *testing.T) {
	h := checking(t, passing)
	start := h.append(t, asked("Write it"))[0].ID
	first := h.save(t, file("a.x", checkedType, "one"))
	left := h.append(t, said("Done"))[0].ID
	saved(t, h.edit(t, first, "two"))
	moved, err := session.Sessions{Streams: h.service.Streams, ScratchDir: h.service.ScratchDir}.Open(t.Context(), h.session.ID())
	if err != nil {
		t.Fatal(err)
	}
	if err := moved.Move(t.Context(), start); err != nil {
		t.Fatal(err)
	}
	h.wantVersions(t, h.forkedAt(t, left).Session.ID, "a.x 1 assistant")
}

func TestRoutes_ABranchLeftWithAnOpenCallGoesOnFromAnEarlierMessageAsItsRefusalSays(t *testing.T) {
	h := checking(t, passing)
	first := h.save(t, file("a.x", checkedType, "one"))
	h.append(t, asked("One"))
	earlier := h.append(t, said("Two"))[0].ID
	question := h.append(t, asked("Three"))[0].ID
	h.append(t, session.Item{Item: protocol.FunctionCall{CallID: "c9", Name: "ask", Arguments: `{}`}}, session.End{Outcome: session.Failed})
	s, id := h.service, h.session.ID()
	if _, err := s.Send(t.Context(), id, chat.Message{Text: "Go on"}); err != nil {
		t.Fatal(err)
	}
	if sum := settled(t, s, id); sum.State != chat.Done || !strings.Contains(sum.Failure, "can't go on") {
		t.Fatalf("the session answers as %+v, want the failure the refusal tells of", sum)
	}
	h.wantVersions(t, h.forkedAt(t, earlier).Session.ID, "a.x 1 assistant")
	if _, err := s.Edit(t.Context(), id, chat.Edit{Entry: question, Text: "Four"}); err != nil {
		t.Fatal(err)
	}
	if sum := settled(t, s, id); sum.State != chat.Done || sum.Failure != "" {
		t.Fatalf("the edited message is answered as %+v, want it done", sum)
	}
	saved(t, h.edit(t, first, "two"))
}

func TestService_ABranchThatEndsInASaveIsEditedMovedAndCompactedAsAnyOther(t *testing.T) {
	h := checking(t, passing)
	first := h.save(t, file("a.x", checkedType, "one"))
	question := h.append(t, asked("One"))[0].ID
	h.append(t, said("Two"), replied(100, 5), session.Checkpoint{Summary: "S", First: question, Before: 900, After: 300}, session.End{Outcome: session.Finished})
	before := h.summary(t)
	edit := saved(t, h.edit(t, first, "two")).Version.Entry
	s, id := h.service, h.session.ID()

	thread := h.thread(t)
	if got := line(thread.Items); len(got) != 5 || got[1] != "[S 900>300]" || got[2] != "One" || got[3] != "Two" {
		t.Errorf("the thread shows %q, want the marker still before One", got)
	}
	sum := thread.Session
	if sum.Title != "One" || sum.Usage == nil || sum.Usage.Context <= before.Usage.Context || sum.Usage.Total != before.Usage.Total {
		t.Errorf("the session is titled %q with the usage %+v, want One and more context than %+v", sum.Title, sum.Usage, before.Usage)
	}
	if bs, err := s.Branches(t.Context(), id); err != nil || len(bs) != 1 || bs[0].Last != edit || bs[0].Entry != question || bs[0].Messages != 2 {
		t.Errorf("Branches = %+v, %v; want the one, ending at the edit", bs, err)
	}

	if _, err := s.Edit(t.Context(), id, chat.Edit{Entry: question, Text: "Uno"}); err != nil {
		t.Fatal(err)
	}
	if sum := settled(t, s, id); sum.Branches != 2 || sum.Failure != "" {
		t.Errorf("the message edited leaves %+v, want a second branch", sum)
	}
	h.wantVersions(t, id, "a.x 1 assistant")
	if _, err := s.Move(t.Context(), id, chat.Move{Entry: edit}); err != nil {
		t.Fatal(err)
	}
	h.wantVersions(t, id, "a.x 2 user", "a.x 1 assistant")
	if _, err := s.Send(t.Context(), id, chat.Message{Text: "Three"}); err != nil {
		t.Fatal(err)
	}
	settled(t, s, id)
	messages := h.thread(t).Items
	last := messages[len(messages)-2]["id"].(string)
	if _, err := s.Edit(t.Context(), id, chat.Edit{Entry: last, Text: "Tres"}); err != nil {
		t.Fatal(err)
	}
	settled(t, s, id)
	h.wantVersions(t, id, "a.x 2 user", "a.x 1 assistant")
}
