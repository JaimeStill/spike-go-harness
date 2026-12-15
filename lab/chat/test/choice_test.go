package chat_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/standards-lab/go-ai/aitest"

	"github.com/JaimeStill/spike-go-harness/media"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/skill"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/tool"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
)

type kitchen struct {
	mu     sync.Mutex
	files  fstest.MapFS
	down   error
	held   map[string]bool
	opened chan string
}

func (k *kitchen) write(name, fields, body string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	files := maps.Clone(k.files)
	files[name+"/SKILL.md"] = &fstest.MapFile{Data: []byte("---\nname: " + name + "\ndescription: Makes " + name + ".\n" + fields + "---\n" + body + "\n")}
	k.files = files
}

func (k *kitchen) fail(err error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.down = err
}

func (k *kitchen) hold(name string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.held[name] = true
}

func (k *kitchen) now() (fstest.MapFS, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.files, k.down
}

func (k *kitchen) List(ctx context.Context) ([]skill.Listed, error) {
	files, down := k.now()
	if down != nil {
		return nil, down
	}
	return skill.FS(files).List(ctx)
}

func (k *kitchen) Open(ctx context.Context, name string) (fs.FS, error) {
	k.mu.Lock()
	held := k.held[name]
	k.mu.Unlock()
	if held {
		k.opened <- name
		<-ctx.Done()
		return nil, ctx.Err()
	}
	files, down := k.now()
	if down != nil {
		return nil, down
	}
	return skill.FS(files).Open(ctx, name)
}

type appends struct {
	store.Streams
	mu      sync.Mutex
	batches [][]string
}

func (a *appends) Append(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
	end, err := a.Streams.Append(ctx, stream, at, records...)
	if err == nil {
		var batch []string
		for _, r := range records {
			batch = append(batch, string(r.Payload))
		}
		a.mu.Lock()
		a.batches = append(a.batches, batch)
		a.mu.Unlock()
	}
	return end, err
}

func (a *appends) holding(texts ...string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := 0
	for _, batch := range a.batches {
		all := strings.Join(batch, "\n")
		if !slices.ContainsFunc(texts, func(text string) bool { return !strings.Contains(all, text) }) {
			n++
		}
	}
	return n
}

type cooking struct {
	*chat.Service
	kitchen *kitchen
	stored  *appends
	id      string
}

func cook(t *testing.T, reply func(aitest.ChatRequest) aitest.Reply) cooking {
	t.Helper()
	k := &kitchen{files: fstest.MapFS{}, held: map[string]bool{}, opened: make(chan string, 8)}
	k.write("brew", "", "Steep it for three minutes.")
	k.write("fry", "", "Heat the oil.")
	k.write("bake", "user-invocable: false\n", "Heat the oven.")
	k.write("plate", "disable-model-invocation: true\n", "Warm the plates.")
	library, err := skill.New("lab", []skill.Named{{Name: "kitchen", Source: k}}, skill.Options{Cache: filepath.Join(t.TempDir(), "cache"), FetchWait: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	st := &appends{Streams: &memory.Streams{}}
	s := serviceOver(t, st, 0, 0, reply)
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	s.Skills = library
	return cooking{Service: s, kitchen: k, stored: st, id: created(t, s)}
}

func created(t *testing.T, s *chat.Service) string {
	t.Helper()
	sum, err := s.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return sum.ID
}

func (c cooking) post(t *testing.T, id, path string, body any) (int, string) {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	rec := request(t, c.Service, http.MethodPost, "/api/sessions/"+id+path, map[string]string{"Content-Type": "application/json"}, string(b))
	return rec.Code, rec.Body.String()
}

func (c cooking) send(t *testing.T, id string, m chat.Message) chat.Summary {
	t.Helper()
	code, body := c.post(t, id, "/messages", m)
	if code != http.StatusAccepted {
		t.Fatalf("sending %q with %q = %d %s, want 202", m.Text, m.Skills, code, body)
	}
	return decoded[chat.Summary](t, body)
}

func (c cooking) read(t *testing.T, id string) chat.Thread {
	t.Helper()
	return decoded[chat.Thread](t, fetch(t, c.Service, "/api/sessions/"+id).Body.String())
}

func (c cooking) ended(t *testing.T, id string) chat.Summary {
	t.Helper()
	settled(t, c.Service, id)
	return c.read(t, id).Session
}

func (c cooking) unsent(t *testing.T) []chat.Unsent {
	t.Helper()
	return decoded[chat.UnsentList](t, fetch(t, c.Service, "/api/sessions/"+c.id+"/unsent").Body.String()).Messages
}

func decoded[T any](t *testing.T, body string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("%s isn't a %T: %v", body, v, err)
	}
	return v
}

func (c cooking) branch(t *testing.T, id string) []session.Entry {
	t.Helper()
	sess, err := session.Sessions{Streams: c.Streams, ScratchDir: c.ScratchDir}.Open(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return sess.Branch()
}

func (c cooking) pins(t *testing.T, id string) []string {
	t.Helper()
	return slices.Sorted(maps.Keys(session.Keyed(c.branch(t, id))))
}

func until(t *testing.T, s *chat.Service, id, what string, ok func(chat.Summary) bool) chat.Summary {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), wait)
	defer cancel()
	var last chat.Summary
	found := errors.New("found")
	err := s.Follow(ctx, "", func(e chat.Event) error {
		if sum := summaryOf(t, e); sum.ID == id {
			last = sum
			if ok(sum) {
				return found
			}
		}
		return nil
	})
	if !errors.Is(err, found) {
		t.Fatalf("Follow = %v before %s; the last summary is %+v", err, what, last)
	}
	return last
}

func labels(items []chat.Item) []string {
	var out []string
	for _, it := range items {
		if it["type"] == "message" && it["role"] == "user" {
			b, _ := json.Marshal(it["skills"])
			out = append(out, line([]chat.Item{it})[0]+" "+string(b))
		}
	}
	return out
}

func wantLabels(t *testing.T, what string, items []chat.Item, want ...string) {
	t.Helper()
	if got := labels(items); !slices.Equal(got, want) {
		t.Errorf("%s labels its messages %q, want %q", what, got, want)
	}
}

func entryFor(t *testing.T, items []chat.Item, text string) string {
	t.Helper()
	for _, it := range items {
		if it["type"] == "message" && line([]chat.Item{it})[0] == text {
			id, _ := it["id"].(string)
			return id
		}
	}
	t.Fatalf("no message reads %q in %q", text, line(items))
	return ""
}

func toolCall(gate *aitest.Gate, name, arguments string) aitest.Reply {
	call := fmt.Sprintf(`{"choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":%q,"arguments":%q}}]}}]}`, name, arguments)
	r := aitest.RawReply{Frames: []aitest.Frame{{Data: call}, {Data: `{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`}, {Data: "[DONE]"}}}
	if gate != nil {
		r.Hold, r.HoldAfter = gate, 1
	}
	return r
}

func plain(aitest.ChatRequest) aitest.Reply { return aitest.ChatReply{Text: "Done."} }

func chose(name string) []string { return []string{"kitchen:" + name} }

func TestRoutes_SkillsListsEachSkillAndEachFaultWithNoSession(t *testing.T) {
	c := cook(t, plain)
	c.kitchen.write("stew", "user-invocable: maybe\n", "Simmer.")
	pantry := &kitchen{down: errors.New("the pantry is locked")}
	library, err := skill.New("lab", []skill.Named{{Name: "kitchen", Source: c.kitchen}, {Name: "pantry", Source: pantry}}, skill.Options{Cache: filepath.Join(t.TempDir(), "cache")})
	if err != nil {
		t.Fatal(err)
	}
	c.Skills = library
	rec := fetch(t, c.Service, "/api/skills")
	got := decoded[chat.SkillList](t, rec.Body.String())
	want := []chat.Skill{
		{Name: "kitchen:bake", Description: "Makes bake.", ModelOnly: true},
		{Name: "kitchen:brew", Description: "Makes brew."},
		{Name: "kitchen:fry", Description: "Makes fry."},
		{Name: "kitchen:plate", Description: "Makes plate.", PeopleOnly: true},
	}
	if rec.Code != http.StatusOK || !slices.Equal(got.Skills, want) {
		t.Errorf("GET /api/skills = %d %+v, want %+v", rec.Code, got.Skills, want)
	}
	if fs := got.Faults; len(fs) != 2 || fs[0].Source != "kitchen" || fs[0].Skill != "stew" || !strings.Contains(fs[0].Reason, "user-invocable") ||
		fs[1].Source != "pantry" || fs[1].Skill != "" || !strings.Contains(fs[1].Reason, "the pantry is locked") {
		t.Errorf("the faults are %+v, want the skill's and the source's, each with its reason", fs)
	}

	c.Skills = nil
	if body := fetch(t, c.Service, "/api/skills").Body.String(); strings.TrimSpace(body) != `{"skills":[],"faults":[]}` {
		t.Errorf("with no library the route gives %s, want empty lists", body)
	}
}

func TestRoutes_RefusesAMessageOrAnEditWithNothingInItOrSkillsItCantTake(t *testing.T) {
	c := cook(t, plain)
	c.send(t, c.id, chat.Message{Text: "One"})
	c.ended(t, c.id)
	one := entryFor(t, c.read(t, c.id).Items, "One")
	for _, refused := range []struct {
		text   string
		skills []string
		detail string
	}{
		{" \n", nil, chat.ErrEmpty.Error()},
		{"Two", []string{"kitchen:brew", "kitchen:fry"}, chat.ErrSkills.Error() + ": it has 2, more than 1"},
		{"Two", []string{""}, chat.ErrSkills.Error() + ": a skill has no name"},
		{"Two", []string{strings.Repeat("a", 130)}, chat.ErrSkills.Error() + ": a skill's name is longer than 129 bytes"},
	} {
		for path, body := range map[string]any{
			"/messages": chat.Message{Text: refused.text, Skills: refused.skills},
			"/edits":    chat.Edit{Entry: one, Text: refused.text, Skills: refused.skills},
		} {
			code, got := c.post(t, c.id, path, body)
			if p := decoded[struct{ Detail string }](t, got); code != http.StatusBadRequest || p.Detail != refused.detail {
				t.Errorf("POST %s of %q with %q = %d %s, want a 400 that says %q", path, refused.text, refused.skills, code, got, refused.detail)
			}
		}
	}
}

func TestService_AChosenSkillStartsTheAnswerInOneAppendWithItsMessage(t *testing.T) {
	requests := make(chan aitest.ChatRequest, 1)
	c := cook(t, func(req aitest.ChatRequest) aitest.Reply {
		requests <- req
		return aitest.ChatReply{Text: "Done."}
	})
	sent := c.send(t, c.id, chat.Message{Skills: []string{"plate"}})
	if want := []chat.Queued{{Skills: []string{"plate"}}}; !reflect.DeepEqual(sent.Queued, want) {
		t.Errorf("as its skill loads the session queues %+v, want %+v", sent.Queued, want)
	}
	if done := c.ended(t, c.id); done.Title != "/kitchen:plate" || len(done.Unsent) != 0 || len(done.Queued) != 0 {
		t.Errorf("the session is %+v, want it titled by the command with nothing waiting", done)
	}
	th := c.read(t, c.id)
	shown := line(th.Items)
	if len(shown) != 3 || shown[0] != "/kitchen:plate" || !strings.HasPrefix(shown[1], "Ran: ") || !strings.Contains(shown[1], "Warm the plates.") || shown[2] != "Done." {
		t.Errorf("the thread shows %q, want the command, its load, and the reply", shown)
	}
	wantLabels(t, "the thread", th.Items, `/kitchen:plate ["kitchen:plate"]`)
	if n := c.stored.holding("/kitchen:plate", "choice_", "Warm the plates.", "skill/kitchen:plate"); n != 1 {
		t.Errorf("%d appends hold the message, the load, and its pin, want one that holds all of them", n)
	}
	if got := c.pins(t, c.id); !slices.Equal(got, []string{"skill/kitchen:plate"}) {
		t.Errorf("the pins are %q, want the skill's", got)
	}
	for _, e := range types(t, c.Service, chat.TypeAppended) {
		if e.Type == chat.TypeAppended {
			wantLabels(t, "the event", decoded[chat.Appended](t, string(e.Data)).Items, `/kitchen:plate ["kitchen:plate"]`)
		}
	}
	if req := <-requests; !slices.ContainsFunc(req.Messages, func(m aitest.ChatMessage) bool { return strings.Contains(m.Text, "Warm the plates.") }) {
		t.Errorf("the model was sent %+v, want the skill's text", req.Messages)
	}
}

func TestService_FourWaitingMessagesKeepTheirOrderSkillsAndPinsWhenOneFails(t *testing.T) {
	for _, joins := range []bool{true, false} {
		t.Run(fmt.Sprintf("joins=%v", joins), func(t *testing.T) {
			first, second := &aitest.Gate{}, &aitest.Gate{}
			c := cook(t, func(req aitest.ChatRequest) aitest.Reply {
				switch {
				case req.Arrival == 1 && joins:
					return toolCall(first, "look", "{}")
				case req.Arrival == 1:
					return aitest.ChatReply{Chunks: []string{"Half", " way"}, Hold: first, HoldAfter: 1}
				}
				return aitest.ChatReply{Chunks: []string{"Go", " on"}, Hold: second, HoldAfter: 1}
			})
			if got := c.send(t, c.id, chat.Message{Text: "Start"}).Queued; got != nil {
				t.Errorf("a message with no skill that starts an answer is queued as %+v, want none", got)
			}
			first.Await(t, 1)
			picture := paddedPNG(t, 200)
			for _, m := range []chat.Message{
				{Text: "One", Skills: chose("brew")},
				{Text: "Two", Skills: chose("gone"), Images: []string{picture}},
				{Skills: chose("fry")},
				{Text: "Four", Skills: chose("plate")},
			} {
				c.send(t, c.id, m)
			}
			want := []chat.Queued{{Text: "One", Skills: chose("brew")}, {Text: "Two", Skills: chose("gone"), Images: 1}, {Skills: chose("fry")}, {Text: "Four", Skills: chose("plate")}}
			if got := c.read(t, c.id).Session.Queued; !reflect.DeepEqual(got, want) {
				t.Errorf("the waiting messages are %+v, want %+v", got, want)
			}
			first.Open()
			second.Await(t, 1)

			during := until(t, c.Service, c.id, "the message came back", func(sum chat.Summary) bool { return len(sum.Unsent) > 0 })
			if u := during.Unsent[0]; during.State != chat.Running || u.Text != "Two" || u.Images != 1 || !slices.Equal(u.Skills, chose("gone")) || !strings.Contains(u.Reason, `no skill is named "kitchen:gone"`) {
				t.Errorf("as the answer runs the session is %s with %+v unsent, want it running with the message, its skill, and the reason", during.State, during.Unsent)
			}
			wantLabels(t, "the thread", c.read(t, c.id).Items, "Start null", `One ["kitchen:brew"]`, `/kitchen:fry ["kitchen:fry"]`, `Four ["kitchen:plate"]`)
			branch := c.branch(t, c.id)
			loads := map[string]string{}
			for _, e := range branch {
				loads[e.ID] = loadOf(e)
			}
			for key, pin := range session.Keyed(branch) {
				if got := loads[pin.Entry]; "skill/"+got != key {
					t.Errorf("the pin %s names the load of %q, want its own", key, got)
				}
			}
			if got := c.pins(t, c.id); !slices.Equal(got, []string{"skill/kitchen:brew", "skill/kitchen:fry", "skill/kitchen:plate"}) {
				t.Errorf("the pins are %q, want the three loaded skills'", got)
			}
			if n := c.stored.holding("One", "/kitchen:fry", "Four", "Steep it", "Heat the oil", "Warm the plates"); n != 1 {
				t.Errorf("%d appends hold the three messages and their loads, want one that holds all of them", n)
			}

			c.send(t, c.id, chat.Message{Text: "Late", Skills: chose("brew")})
			if _, err := c.Stop(t.Context(), c.id); err != nil {
				t.Fatal(err)
			}
			c.ended(t, c.id)
			unsent := c.unsent(t)
			if len(unsent) != 2 || unsent[0].Text != "Two" || unsent[0].Reason == "" || !slices.Equal(unsent[0].Skills, chose("gone")) || !slices.Equal(unsent[0].Images, []string{picture}) ||
				unsent[1].Text != "Late" || unsent[1].Reason != "" || !slices.Equal(unsent[1].Skills, chose("brew")) {
				t.Errorf("the unsent messages are %+v, want the returned one whole with its reason, then the one that waited", unsent)
			}
		})
	}
}

func loadOf(e session.Entry) string {
	item, _ := e.Data.(session.Item)
	b, _ := json.Marshal(item.Item)
	var call struct{ Arguments string }
	_ = json.Unmarshal(b, &call)
	var args struct{ Name string }
	_ = json.Unmarshal([]byte(call.Arguments), &args)
	return args.Name
}

func TestService_AMessageWhoseSkillCantBeLoadedComesBackAndStartsNoAnswer(t *testing.T) {
	for name, why := range map[string]struct {
		skill  string
		reason string
		before func(cooking)
	}{
		"denied": {"kitchen:fry", "denies", func(c cooking) {
			c.Rules = policy.Rules{{Tool: "skill_load", Argument: "name", Values: chose("fry"), Effect: policy.Deny}}
		}},
		"gone":       {"kitchen:gone", "no skill is named", func(cooking) {}},
		"model only": {"kitchen:bake", "no person may run", func(cooking) {}},
		"down":       {"kitchen:brew", "unavailable now", func(c cooking) { c.kitchen.fail(errors.New("the kitchen is closed")) }},
		"no library": {"kitchen:brew", "no skills", func(c cooking) { c.Skills = nil }},
	} {
		t.Run(name, func(t *testing.T) {
			called := make(chan struct{}, 8)
			c := cook(t, func(aitest.ChatRequest) aitest.Reply {
				called <- struct{}{}
				return aitest.ChatReply{Text: "Done."}
			})
			why.before(c)
			picture := paddedPNG(t, 200)
			c.send(t, c.id, chat.Message{Skills: []string{why.skill}, Images: []string{picture}})
			done := c.ended(t, c.id)
			unsent := c.unsent(t)
			if len(unsent) != 1 || unsent[0].Text != "" || !slices.Equal(unsent[0].Skills, []string{why.skill}) || !slices.Equal(unsent[0].Images, []string{picture}) || !strings.Contains(unsent[0].Reason, why.reason) {
				t.Errorf("the unsent messages are %+v, want the message as it was sent and a reason that has %q", unsent, why.reason)
			}
			if done.State != chat.Done || done.Failure != "" || done.Last != "" || len(called) != 0 {
				t.Errorf("the session is %+v after %d model calls, want it done with nothing stored and no call", done, len(called))
			}
		})
	}
}

func TestService_AMessageThatComesBackAloneShowsWhileTheAnswerRuns(t *testing.T) {
	first, second := &aitest.Gate{}, &aitest.Gate{}
	c := cook(t, func(req aitest.ChatRequest) aitest.Reply {
		if req.Arrival == 1 {
			return toolCall(first, "look", "{}")
		}
		return aitest.ChatReply{Chunks: []string{"Go", " on"}, Hold: second, HoldAfter: 1}
	})
	c.send(t, c.id, chat.Message{Text: "Start"})
	first.Await(t, 1)
	c.send(t, c.id, chat.Message{Text: "Back", Skills: chose("gone")})
	first.Open()
	during := until(t, c.Service, c.id, "the message came back", func(sum chat.Summary) bool { return len(sum.Unsent) > 0 })
	if during.State != chat.Running || during.Unsent[0].Text != "Back" || len(during.Queued) != 0 {
		t.Errorf("the session is %s with %+v unsent and %+v queued, want it running with the message unsent alone", during.State, during.Unsent, during.Queued)
	}
	second.Open()
	if done := c.ended(t, c.id); done.Failure != "" || !slices.Equal(labels(c.read(t, c.id).Items), []string{"Start null"}) {
		t.Errorf("the session is %+v, want its answer ended without the message", done)
	}
}

func TestService_AMessageThatCameBackIsKeptThroughADecision(t *testing.T) {
	gate, again := &aitest.Gate{}, &aitest.Gate{}
	c := cook(t, func(req aitest.ChatRequest) aitest.Reply {
		switch req.Arrival {
		case 1:
			return toolCall(gate, "look", "{}")
		case 2:
			return toolCall(nil, "change", "{}")
		case 3:
			return toolCall(again, "look", "{}")
		}
		return aitest.ChatReply{Text: "Done."}
	})
	c.Tools = []tool.Source{tool.List{{
		Name: "change", Parameters: []byte(`{"type":"object"}`),
		Run: func(context.Context, tool.Call) (tool.Result, error) { return tool.Text("Changed."), nil },
	}}}
	c.send(t, c.id, chat.Message{Text: "Start"})
	gate.Await(t, 1)
	c.send(t, c.id, chat.Message{Text: "Back", Skills: chose("gone")})
	gate.Open()
	waiting := c.ended(t, c.id)
	if waiting.State != chat.Waiting || len(waiting.Unsent) != 1 {
		t.Fatalf("the session is %s with %+v unsent, want it waiting with the message that came back", waiting.State, waiting.Unsent)
	}
	decisions := chat.Decisions{Decisions: []chat.Decision{{Entry: waiting.Pending[0].Entry, Approve: true}}}
	if code, body := c.post(t, c.id, "/decisions", decisions); code != http.StatusAccepted {
		t.Fatalf("POST decisions = %d %s, want 202", code, body)
	}
	again.Await(t, 1)
	c.send(t, c.id, chat.Message{Text: "Also back", Skills: chose("bake")})
	again.Open()
	done := c.ended(t, c.id)
	if u := done.Unsent; done.State != chat.Done || len(u) != 2 || !reflect.DeepEqual(u[:1], waiting.Unsent) || u[1].Text != "Also back" || !strings.Contains(u[1].Reason, "no person may run") {
		t.Errorf("after the decision the session is %s with %+v unsent, want it done with both messages that came back", done.State, u)
	}
}

func TestService_AMessageSentBesideOneThatComesBackStartsTheNextAnswer(t *testing.T) {
	c := cook(t, plain)
	c.kitchen.hold("brew")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	library, err := skill.New("lab", []skill.Named{{Name: "kitchen", Source: released{c.kitchen, ctx}}}, skill.Options{Cache: filepath.Join(t.TempDir(), "cache")})
	if err != nil {
		t.Fatal(err)
	}
	c.Skills = library
	c.send(t, c.id, chat.Message{Text: "First", Skills: chose("brew")})
	<-c.kitchen.opened
	c.send(t, c.id, chat.Message{Text: "Second", Skills: chose("fry")})
	cancel()
	c.ended(t, c.id)
	wantLabels(t, "the thread", c.read(t, c.id).Items, `Second ["kitchen:fry"]`)
	if unsent := c.unsent(t); len(unsent) != 1 || unsent[0].Text != "First" || !strings.Contains(unsent[0].Reason, "the oven is cold") {
		t.Errorf("the unsent messages are %+v, want the first alone, with the source's reason", unsent)
	}
}

type released struct {
	*kitchen
	ctx context.Context
}

func (r released) Open(ctx context.Context, name string) (fs.FS, error) {
	r.mu.Lock()
	held := r.held[name]
	r.mu.Unlock()
	if !held {
		return r.kitchen.Open(ctx, name)
	}
	r.opened <- name
	<-r.ctx.Done()
	return nil, errors.New("the oven is cold")
}

func TestService_ASkillThatWaitsOnItsSourceBlocksNoSession(t *testing.T) {
	for _, joins := range []bool{false, true} {
		t.Run(fmt.Sprintf("joins=%v", joins), func(t *testing.T) {
			gate := &aitest.Gate{}
			c := cook(t, func(req aitest.ChatRequest) aitest.Reply {
				if joins && req.Arrival == 1 {
					return toolCall(gate, "look", "{}")
				}
				return aitest.ChatReply{Text: "Done."}
			})
			c.kitchen.hold("brew")
			if joins {
				c.send(t, c.id, chat.Message{Text: "Start"})
				gate.Await(t, 1)
			}
			slow := chat.Message{Text: "Slow", Images: []string{paddedPNG(t, 200)}, Skills: chose("brew")}
			c.send(t, c.id, slow)
			if joins {
				c.send(t, c.id, chat.Message{Text: "Denied", Skills: chose("gone")})
				gate.Open()
			}
			if got := <-c.kitchen.opened; got != "brew" {
				t.Fatalf("the source opens %q, want brew", got)
			}

			waiting := c.read(t, c.id).Session
			if q := waiting.Queued; waiting.State != chat.Running || len(q) == 0 || q[0].Text != "Slow" || !slices.Equal(q[0].Skills, chose("brew")) {
				t.Errorf("as the skill loads the session is %s with %+v queued, want it running with the message", waiting.State, q)
			}
			c.send(t, c.id, chat.Message{Text: "Behind"})
			other := created(t, c.Service)
			c.send(t, other, chat.Message{Text: "Elsewhere", Skills: chose("fry")})
			if sum := c.ended(t, other); sum.State != chat.Done || len(sum.Unsent) != 0 {
				t.Errorf("another session is %+v, want its answer done", sum)
			}
			wantLabels(t, "another session", c.read(t, other).Items, `Elsewhere ["kitchen:fry"]`)
			if err := c.Delete(t.Context(), c.id); !errors.Is(err, chat.ErrRunning) {
				t.Errorf("Delete as the skill loads = %v, want ErrRunning at once", err)
			}
			if err := c.Delete(t.Context(), other); err != nil {
				t.Errorf("Delete of another session = %v", err)
			}

			if code, body := c.post(t, c.id, "/stop", nil); code != http.StatusAccepted {
				t.Fatalf("POST stop = %d %s, want 202", code, body)
			}
			if got := c.ended(t, c.id); got.State != chat.Done || got.Failure != "" {
				t.Errorf("the stopped session is %s, %q, want it done", got.State, got.Failure)
			}
			back := map[string]chat.Unsent{}
			for _, u := range c.unsent(t) {
				back[u.Text] = u
			}
			if got := back["Slow"]; got.Reason != "" || !reflect.DeepEqual(got.Message, slow) {
				t.Errorf("the stopped message came back as %+v, want it as it was sent", got)
			}
			if _, ok := back["Behind"]; !ok || joins != strings.Contains(back["Denied"].Reason, "no skill is named") {
				t.Errorf("the unsent messages are %+v, want each that waited, and the one with no such skill with its reason", back)
			}
			if got := labels(c.read(t, c.id).Items); slices.ContainsFunc(got, func(l string) bool { return !strings.HasPrefix(l, "Start") }) {
				t.Errorf("the thread holds %q, want none of the messages that came back", got)
			}
			if err := c.Delete(t.Context(), c.id); err != nil {
				t.Errorf("Delete once stopped = %v", err)
			}
		})
	}
}

func TestService_AnEditCarriesItsOwnSkillAsItIsNow(t *testing.T) {
	c := cook(t, plain)
	picture := paddedPNG(t, 200)
	c.send(t, c.id, chat.Message{Text: "Tea", Images: []string{picture}, Skills: chose("brew")})
	c.ended(t, c.id)
	original := c.read(t, c.id)
	c.kitchen.write("brew", "", "Steep it for five minutes.")
	for _, e := range []struct {
		edit  chat.Edit
		label string
		load  string
	}{
		{chat.Edit{Skills: chose("brew")}, `/kitchen:brew ["kitchen:brew"]`, "five minutes"},
		{chat.Edit{Text: "Eggs", Skills: chose("fry")}, `Eggs ["kitchen:fry"]`, "Heat the oil"},
		{chat.Edit{Text: "Nothing"}, "Nothing null", ""},
	} {
		before := c.read(t, c.id)
		e.edit.Entry = entryFor(t, before.Items, line(before.Items)[0])
		if code, body := c.post(t, c.id, "/edits", e.edit); code != http.StatusAccepted {
			t.Fatalf("POST edits %+v = %d %s, want 202", e.edit, code, body)
		}
		c.ended(t, c.id)
		th := c.read(t, c.id)
		wantLabels(t, "the edited branch", th.Items, e.label)
		if got := strings.Join(line(th.Items), "\n"); !strings.Contains(got, e.load) || strings.Contains(got, "three minutes") {
			t.Errorf("the edited branch shows %q, want %q loaded and not the version before", got, e.load)
		}
		edited, err := c.Read(t.Context(), c.id)
		if err != nil {
			t.Fatal(err)
		}
		if got := shownImages(t, c.Service, edited.Items); !slices.Equal(got, []string{picture}) {
			t.Errorf("the edited message has %d images, want its one", len(got))
		}
	}
	if _, err := c.Move(t.Context(), c.id, chat.Move{Entry: original.Session.Last}); err != nil {
		t.Fatal(err)
	}
	wantLabels(t, "the first branch", c.read(t, c.id).Items, `Tea ["kitchen:brew"]`)
}

func TestService_AnEditWhoseSkillCantBeLoadedComesBackToWhereItWouldGo(t *testing.T) {
	c := cook(t, plain)
	c.send(t, c.id, chat.Message{Text: "One"})
	c.ended(t, c.id)
	c.send(t, c.id, chat.Message{Text: "Two"})
	c.ended(t, c.id)
	two := entryFor(t, c.read(t, c.id).Items, "Two")
	if code, body := c.post(t, c.id, "/edits", chat.Edit{Entry: two, Text: "Deux", Skills: chose("gone")}); code != http.StatusAccepted {
		t.Fatalf("POST edits = %d %s, want 202", code, body)
	}
	c.ended(t, c.id)
	if unsent := c.unsent(t); len(unsent) != 1 || unsent[0].Text != "Deux" || unsent[0].Reason == "" {
		t.Errorf("the unsent messages are %+v, want the edit with its reason", unsent)
	}
	if code, body := c.post(t, c.id, "/edits", chat.Edit{Entry: two, Text: "Deux"}); code != http.StatusBadRequest || len(c.unsent(t)) != 1 {
		t.Errorf("an edit of a message off the branch = %d %s with %d unsent, want a 400 that keeps the one", code, body, len(c.unsent(t)))
	}
	c.send(t, c.id, chat.Message{Text: "Deux"})
	if done := c.ended(t, c.id); done.Branches != 2 || len(done.Unsent) != 0 {
		t.Errorf("the session has %d branches and %+v unsent, want the edit's branch beside the first and none", done.Branches, done.Unsent)
	}
	wantLabels(t, "the branch", c.read(t, c.id).Items, "One null", "Deux null")
}

func TestService_AnEditOfTheFirstMessageThatComesBackLeavesTheEarlierBranchToMoveTo(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(fmt.Sprintf("stop=%v", stop), func(t *testing.T) {
			c := cook(t, plain)
			c.send(t, c.id, chat.Message{Text: "One"})
			c.ended(t, c.id)
			before := c.read(t, c.id)
			edit := chat.Edit{Entry: entryFor(t, before.Items, "One"), Text: "Un", Skills: chose("gone")}
			if stop {
				edit.Skills = chose("brew")
				c.kitchen.hold("brew")
			}
			if code, body := c.post(t, c.id, "/edits", edit); code != http.StatusAccepted {
				t.Fatalf("POST edits = %d %s, want 202", code, body)
			}
			if stop {
				<-c.kitchen.opened
				if _, err := c.Stop(t.Context(), c.id); err != nil {
					t.Fatal(err)
				}
			}
			if got := c.ended(t, c.id); got.State != chat.Done || got.Last != "" || got.Branches != 1 || len(got.Unsent) != 1 {
				t.Errorf("the session is %+v, want it done before its first message, the edit unsent, one branch listed", got)
			}
			bs, err := c.Branches(t.Context(), c.id)
			if err != nil || len(bs) != 1 || bs[0].Current || bs[0].Text != "One" || bs[0].Last != before.Session.Last {
				t.Fatalf("Branches = %+v, %v, want the earlier branch, not the current one", bs, err)
			}
			if _, err := c.Move(t.Context(), c.id, chat.Move{Entry: bs[0].Last}); err != nil {
				t.Fatal(err)
			}
			if got := c.read(t, c.id); !slices.Equal(line(got.Items), line(before.Items)) || got.Session.Last != before.Session.Last {
				t.Errorf("after the move the thread shows %q, want %q", line(got.Items), line(before.Items))
			}
		})
	}
}

func TestService_AForkAndAnEditKeepTheSkillsLoadedAheadOfThem(t *testing.T) {
	gate := &aitest.Gate{}
	c := cook(t, func(req aitest.ChatRequest) aitest.Reply {
		if req.Arrival == 1 {
			return aitest.ChatReply{Chunks: []string{"Half", " way"}, Hold: gate, HoldAfter: 1}
		}
		return aitest.ChatReply{Text: "Done."}
	})
	c.send(t, c.id, chat.Message{Text: "Start"})
	gate.Await(t, 1)
	c.send(t, c.id, chat.Message{Text: "Tea", Skills: chose("brew")})
	c.send(t, c.id, chat.Message{Text: "Eggs", Skills: chose("fry")})
	c.send(t, c.id, chat.Message{Text: "Last"})
	gate.Open()
	c.ended(t, c.id)
	th := c.read(t, c.id)

	tea, eggs := `Tea ["kitchen:brew"]`, `Eggs ["kitchen:fry"]`
	for _, at := range []struct {
		text   string
		labels []string
		pins   []string
	}{
		{"Start", []string{"Start null"}, nil},
		{"Tea", []string{"Start null", tea}, []string{"skill/kitchen:brew"}},
		{"Eggs", []string{"Start null", tea, eggs}, []string{"skill/kitchen:brew", "skill/kitchen:fry"}},
		{"Last", []string{"Start null", tea, eggs, "Last null"}, []string{"skill/kitchen:brew", "skill/kitchen:fry"}},
		{"Done.", []string{"Start null", tea, eggs, "Last null"}, []string{"skill/kitchen:brew", "skill/kitchen:fry"}},
	} {
		code, body := c.post(t, c.id, "/forks", chat.Fork{Entry: entryFor(t, th.Items, at.text)})
		if code != http.StatusCreated {
			t.Fatalf("POST forks at %q = %d %s, want 201", at.text, code, body)
		}
		fork := decoded[chat.Summary](t, body)
		wantLabels(t, "the fork at "+at.text, c.read(t, fork.ID).Items, at.labels...)
		if got := c.pins(t, fork.ID); !slices.Equal(got, at.pins) {
			t.Errorf("the fork at %q has the pins %q, want %q", at.text, got, at.pins)
		}
		c.send(t, fork.ID, chat.Message{Text: "More"})
		if sum := c.ended(t, fork.ID); sum.Failure != "" {
			t.Errorf("the fork at %q can't go on: %s", at.text, sum.Failure)
		}
	}

	if code, body := c.post(t, c.id, "/edits", chat.Edit{Entry: entryFor(t, th.Items, "Last"), Text: "Finally"}); code != http.StatusAccepted {
		t.Fatalf("POST edits = %d %s, want 202", code, body)
	}
	c.ended(t, c.id)
	wantLabels(t, "the edited branch", c.read(t, c.id).Items, "Start null", tea, eggs, "Finally null")
	if got := c.pins(t, c.id); !slices.Equal(got, []string{"skill/kitchen:brew", "skill/kitchen:fry"}) {
		t.Errorf("the edited branch has the pins %q, want both skills'", got)
	}
}

func TestService_AChangedSkillsReloadIsNoChoice(t *testing.T) {
	gate := &aitest.Gate{}
	c := cook(t, func(req aitest.ChatRequest) aitest.Reply {
		if req.Arrival == 2 {
			return aitest.ChatReply{Chunks: []string{"Half", " way"}, Hold: gate, HoldAfter: 1}
		}
		return aitest.ChatReply{Text: "Done."}
	})
	c.send(t, c.id, chat.Message{Text: "Tea", Skills: chose("brew")})
	c.ended(t, c.id)
	c.send(t, c.id, chat.Message{Text: "Wait"})
	gate.Await(t, 1)
	c.kitchen.write("brew", "", "Steep it for five minutes.")
	c.send(t, c.id, chat.Message{Text: "Eggs", Skills: chose("fry")})
	gate.Open()
	c.ended(t, c.id)
	c.kitchen.write("brew", "", "Steep it for nine minutes.")
	c.send(t, c.id, chat.Message{Text: "Plain"})
	c.ended(t, c.id)

	th := c.read(t, c.id)
	wantLabels(t, "the thread", th.Items, `Tea ["kitchen:brew"]`, "Wait null", `Eggs ["kitchen:fry"]`, "Plain null")
	shown := strings.Join(line(th.Items), "\n")
	places := []int{strings.Index(shown, "Eggs"), strings.Index(shown, "five minutes"), strings.Index(shown, "Plain"), strings.Index(shown, "nine minutes")}
	if places[0] < 0 || !slices.IsSorted(places) {
		t.Errorf("the thread shows %s, want each changed text after the message that brought it", shown)
	}
}

func TestService_AChosenSkillsMessageHasItsImagesHandedOn(t *testing.T) {
	asked := make(chan string, 1)
	c := cook(t, func(req aitest.ChatRequest) aitest.Reply {
		if req.Model == "vision" {
			asked <- fmt.Sprint(len(req.Messages))
			return aitest.ChatReply{Text: "A grey square."}
		}
		return aitest.ChatReply{Text: "Done."}
	})
	c.Media = media.Models{Vision: media.Model{Client: c.Models[0].Client, Name: "vision"}}
	c.send(t, c.id, chat.Message{Images: []string{paddedPNG(t, 200)}, Skills: chose("brew")})
	c.ended(t, c.id)
	shown := line(c.read(t, c.id).Items)
	if len(asked) != 1 || len(shown) != 4 || shown[0] != "/kitchen:brew" || !strings.Contains(shown[1], "Steep it") || !strings.Contains(shown[2], "A grey square.") || shown[3] != "Done." {
		t.Errorf("the thread shows %q after %d handoffs, want the command, its load, the image's description, and the reply", shown, len(asked))
	}
}

func TestService_AMessageTheStoreRefusesAsItStartsAnAnswerIsUnsent(t *testing.T) {
	s := serviceOver(t, &refusing{text: []byte("One")}, 0, 0, plain)
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	id := created(t, s)
	if _, err := s.Send(t.Context(), id, chat.Message{Text: "One"}); err != nil {
		t.Fatal(err)
	}
	done := settled(t, s, id)
	if want := []chat.Queued{{Text: "One"}}; done.Failure == "" || !reflect.DeepEqual(done.Unsent, want) {
		t.Errorf("the session is %+v, want its answer failed and the message unsent", done)
	}
}
