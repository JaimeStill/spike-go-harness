package skill_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/compact"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/internal/jsonltest"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/skill"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/task"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const replaces = " has changed. What follows replaces its text earlier in this conversation"

type changing struct {
	files    fstest.MapFS
	versions map[string]string
	unlisted map[string]bool
	down     bool
	closed   bool

	mu     sync.Mutex
	opened []string
}

func (c *changing) List(ctx context.Context) ([]skill.Listed, error) {
	if c.down {
		return nil, errors.New("no route")
	}
	found, err := skill.FS(c.files).List(ctx)
	for i := range found {
		found[i].Version = c.versions[found[i].Name]
	}
	return slices.DeleteFunc(found, func(s skill.Listed) bool { return c.unlisted[s.Name] }), err
}

func (c *changing) Open(_ context.Context, name string) (fs.FS, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.opened = append(c.opened, name)
	if c.closed {
		return nil, errors.New("no answer")
	}
	return fs.Sub(c.files, name)
}

func (c *changing) edit(name, text string) {
	c.files[name+"/SKILL.md"] = &fstest.MapFile{Data: []byte(header(name, "d") + text + "\n")}
}

func (c *changing) mark(name, marks, text string) {
	c.files[name+"/SKILL.md"] = &fstest.MapFile{Data: []byte("---\nname: " + name + "\ndescription: d\n" + marks + "\n---\n" + text + "\n")}
}

func changingSkills(names ...string) *changing {
	c := &changing{files: fstest.MapFS{}, versions: map[string]string{}, unlisted: map[string]bool{}}
	for _, name := range names {
		c.edit(name, "first "+name)
	}
	return c
}

type host struct {
	library    *skill.Library
	session    *session.Session
	policy     policy.Policy
	hooks      []hook.Hooks
	compaction compact.Settings
}

func hostOf(t *testing.T, c *changing, opts skill.Options) *host {
	t.Helper()
	return &host{library: library(t, opts, skill.Named{Name: "s", Source: c}), session: newSession(t)}
}

func (h *host) agent(t *testing.T, turns ...[]step) (agent.Agent, func() []aitest.ChatRequest) {
	t.Helper()
	return h.agentWith(t, h.answer(t), turns...)
}

func (h *host) answer(t *testing.T) *skill.Answer {
	t.Helper()
	offered, err := h.library.Answer(t.Context(), h.session, h.policy)
	if err != nil {
		t.Fatal(err)
	}
	return offered
}

func (h *host) agentWith(t *testing.T, offered *skill.Answer, turns ...[]step) (agent.Agent, func() []aitest.ChatRequest) {
	t.Helper()
	var replies []aitest.Reply
	for _, turn := range turns {
		replies = append(replies, calling(t, turn...))
	}
	client, requests := serve(t, append(replies, aitest.ChatReply{Text: "done"})...)
	return agent.Agent{
		Client: client, Model: "agent", MaxCalls: len(turns) + 1, Policy: h.policy, Compaction: h.compaction,
		Trusted: []tool.Source{offered.Tools}, Hooks: append(slices.Clone(h.hooks), offered.Hooks),
	}, requests
}

func (h *host) ask(t *testing.T, turns ...[]step) ([]string, []aitest.ChatRequest) {
	t.Helper()
	a, requests := h.agent(t, turns...)
	texts, _ := outputs(t, a.Run(t.Context(), asking(h.session)))
	return texts, requests()
}

type reload struct{ arguments, text string }

func reloads(s *session.Session) []reload {
	var all []reload
	at := map[string]int{}
	for _, e := range s.Branch() {
		stored, _ := e.Data.(session.Item)
		switch item := stored.Item.(type) {
		case protocol.FunctionCall:
			if strings.HasPrefix(item.CallID, "reload_") && item.Name == "skill_load" {
				at[item.CallID] = len(all)
				all = append(all, reload{arguments: item.Arguments})
			}
		case protocol.FunctionCallOutput:
			if i, ok := at[item.CallID]; ok {
				all[i].text = item.OutputParts[0].(protocol.InputText).Text
			}
		}
	}
	return all
}

func checkReloads(t *testing.T, what string, s *session.Session, want ...string) {
	t.Helper()
	got := reloads(s)
	for i, r := range got {
		if i < len(want) && !strings.Contains(r.text, want[i]) {
			t.Errorf("%s: reload %d, of %s, gave %q, want %q", what, i, r.arguments, r.text, want[i])
		}
	}
	if len(got) != len(want) {
		t.Fatalf("%s: there are %d reloads, want %d", what, len(got), len(want))
	}
}

func userSays(text string) protocol.Message {
	return protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: text}}}
}

func TestAnEditBetweenAnswersIsLoadedAfterTheNextMessage(t *testing.T) {
	stores := map[string]session.Sessions{
		"memory": {Streams: &memory.Streams{}, ScratchDir: t.TempDir()},
		"jsonl":  {Streams: jsonltest.Open(t, t.TempDir()).Streams(), ScratchDir: t.TempDir()},
	}
	for name, sessions := range stores {
		for kind, versions := range map[string][2]string{"with versions": {"v1", "v2"}, "without": {}} {
			t.Run(name+" "+kind, func(t *testing.T) {
				c := changingSkills("a")
				c.files["a/notes.md"] = &fstest.MapFile{Data: []byte("old notes")}
				c.versions["a"] = versions[0]
				h := hostOf(t, c, skill.Options{})
				var err error
				if h.session, err = sessions.Create(t.Context()); err != nil {
					t.Fatal(err)
				}
				h.ask(t, []step{load("s:a")})
				h.ask(t)
				checkReloads(t, "with nothing changed", h.session)
				first := pins(h.session)[0]

				c.edit("a", "second a")
				c.files["a/notes.md"] = &fstest.MapFile{Data: []byte("new notes")}
				c.versions["a"], c.opened = versions[1], nil
				texts, requests := h.ask(t, []step{read("s:a", "notes.md"), load("s:a")})
				checkReloads(t, "after the edit", h.session, "second a")
				if want := map[bool]int{true: 1, false: 2}[versions[1] != ""]; len(c.opened) != want {
					t.Errorf("the source was opened %d times, want %d, for the reload and for a load of a skill with no version", len(c.opened), want)
				}
				if !strings.Contains(texts[0], "new notes") || !strings.Contains(texts[1], unchanged) {
					t.Errorf("then a read and a load gave %q, want the new file and a note", texts)
				}
				sent := requests[0].Messages
				last := sent[len(sent)-3:]
				if last[0].Text != "go" || last[1].Role != "assistant" || last[2].Role != "tool" || !strings.HasPrefix(last[2].Text, "The skill s:a"+replaces) {
					t.Errorf("the first request ends with %+v, want the message and then the reload", last)
				}
				if got := reloads(h.session)[0].arguments; got != `{"name":"s:a"}` {
					t.Errorf("the reload's call has the arguments %s", got)
				}
				reopened, err := sessions.Open(t.Context(), h.session.ID())
				if err != nil {
					t.Fatal(err)
				}
				inForce := session.Keyed(reopened.Branch())["skill/s:a"]
				if all := pins(h.session); len(all) != 2 || inForce != all[1] || inForce.Version == first.Version || versions[1] != "" && inForce.Version != versions[1] {
					t.Errorf("the pins are %+v and the one in force %+v, want a second, of the new version", all, inForce)
				}
				for _, e := range reopened.Branch() {
					if start, ok := e.Data.(session.ToolStart); ok && start.Entry == inForce.Entry {
						t.Error("the reload has a tool start")
					}
				}

				h.session = reopened
				h.ask(t)
				checkReloads(t, "at the message after", h.session, "second a")
			})
		}
	}
}

func TestAnEditDuringAnAnswerWaitsForTheNextMessage(t *testing.T) {
	c := changingSkills("a")
	h := hostOf(t, c, skill.Options{})
	h.hooks = []hook.Hooks{{BeforeModel: func(_ context.Context, call int, _ *protocol.Request) (hook.Added, error) {
		if call == 2 {
			c.edit("a", "second a")
		}
		return hook.Added{}, nil
	}}}
	h.ask(t, []step{load("s:a")}, []step{{"skill_list", "{}"}}, []step{{"skill_list", "{}"}})
	checkReloads(t, "in the same answer", h.session)
	h.hooks = nil
	h.ask(t)
	checkReloads(t, "at the next message", h.session, "second a")
}

func TestAnApprovedAnswerKeepsItsVersion(t *testing.T) {
	for name, c := range map[string]struct {
		input []protocol.Item
		want  []string
	}{
		"alone":          {nil, nil},
		"with a message": {[]protocol.Item{userSays("and this")}, []string{"second a"}},
	} {
		t.Run(name, func(t *testing.T) {
			from := changingSkills("a")
			h := hostOf(t, from, skill.Options{})
			h.ask(t, []step{load("s:a")})
			h.policy = policy.Rules{{Tool: "skill_list", Effect: policy.Ask}}
			a, _ := h.agent(t, []step{{"skill_list", "{}"}})
			_, result := outputs(t, a.Run(t.Context(), asking(h.session)))
			if len(result.Pending) != 1 {
				t.Fatalf("the answer ended with %+v, want a call to approve", result)
			}
			from.edit("a", "second a")
			a, _ = h.agent(t)
			outputs(t, a.Resume(t.Context(), agent.Answer{Session: h.session, Input: c.input}, []agent.Decision{{Entry: result.Pending[0].Entry, Approve: true}}))
			checkReloads(t, "once approved", h.session, c.want...)
			h.ask(t)
			checkReloads(t, "at the next message", h.session, "second a")
		})
	}
}

type dying struct {
	store.Streams
	dead bool
}

func (d *dying) Append(ctx context.Context, stream string, at store.Position, records ...store.Record) (store.Position, error) {
	if d.dead {
		return 0, errors.New("the process is gone")
	}
	return d.Streams.Append(ctx, stream, at, records...)
}

func TestAnAnswerCutOffIsJudgedByWhatItStored(t *testing.T) {
	for name, c := range map[string]struct {
		turns  [][]step
		dieAt  int
		finish bool
		alone  []string
	}{
		"before its reply":       {nil, 1, false, []string{"second a"}},
		"after a reply's calls":  {[][]step{{{"skill_list", "{}"}}}, 2, false, nil},
		"after a finished reply": {nil, 0, true, nil},
	} {
		for kind, streams := range map[string]store.Streams{"memory": &memory.Streams{}, "jsonl": jsonltest.Open(t, t.TempDir()).Streams()} {
			t.Run(name+" "+kind, func(t *testing.T) {
				from, d, scratch := changingSkills("a"), &dying{Streams: streams}, t.TempDir()
				h := hostOf(t, from, skill.Options{})
				var err error
				if h.session, err = (session.Sessions{Streams: d, ScratchDir: scratch}).Create(t.Context()); err != nil {
					t.Fatal(err)
				}
				h.ask(t, []step{load("s:a")})
				if c.finish {
					said := protocol.Message{Role: protocol.RoleAssistant, Content: []protocol.ContentPart{protocol.OutputText{Text: "done"}}}
					if _, err := h.session.Append(t.Context(), session.Begin{}, session.Item{Item: userSays("go"), Input: true}, session.Item{Item: said}, session.Response{Call: 1}); err != nil {
						t.Fatal(err)
					}
				} else {
					h.hooks = []hook.Hooks{{BeforeModel: func(_ context.Context, call int, _ *protocol.Request) (hook.Added, error) {
						if d.dead = call == c.dieAt; d.dead {
							return hook.Added{}, errors.New("cut off")
						}
						return hook.Added{}, nil
					}}}
					a, _ := h.agent(t, c.turns...)
					for _, err := range a.Run(t.Context(), asking(h.session)) {
						if err != nil && !strings.Contains(err.Error(), "cut off") {
							t.Fatal(err)
						}
					}
				}
				from.edit("a", "second a")
				h.hooks = nil
				sessions := session.Sessions{Streams: streams, ScratchDir: scratch}
				if h.session, err = sessions.Open(t.Context(), h.session.ID()); err != nil {
					t.Fatal(err)
				}
				if !h.session.Unfinished() {
					t.Fatal("the session is finished, want it cut off")
				}
				a, _ := h.agent(t)
				outputs(t, a.Run(t.Context(), agent.Answer{Session: h.session}))
				checkReloads(t, "going on alone", h.session, c.alone...)
				h.ask(t)
				checkReloads(t, "at the next message", h.session, "second a")
			})
		}
	}
}

func TestADenyKeepsTheLoadedTextAndAnAskDoesNot(t *testing.T) {
	for name, c := range map[string]struct {
		rule policy.Rule
		want []string
	}{
		"denied":          {policy.Rule{Tool: "skill_load", Argument: "name", Values: []string{"s:a"}, Effect: policy.Deny}, nil},
		"another denied":  {policy.Rule{Tool: "skill_load", Argument: "name", Values: []string{"s:b"}, Effect: policy.Deny}, []string{"second a"}},
		"asked":           {policy.Rule{Tool: "skill_load", Effect: policy.Ask}, []string{"second a"}},
		"its read denied": {policy.Rule{Tool: "skill_read", Effect: policy.Deny}, []string{"second a"}},
	} {
		t.Run(name, func(t *testing.T) {
			from := changingSkills("a")
			h := hostOf(t, from, skill.Options{})
			h.ask(t, []step{load("s:a")})
			from.edit("a", "second a")
			from.opened = nil
			h.policy = policy.Rules{c.rule}
			h.ask(t)
			checkReloads(t, "under the rule", h.session, c.want...)
			if len(c.want) == 0 && len(from.opened) > 0 {
				t.Error("a denied skill was read from its source")
			}
			h.policy = nil
			h.ask(t)
			checkReloads(t, "with the rule gone", h.session, "second a")
		})
	}
}

func TestThePolicyDecidesAReloadAsItDoesALoad(t *testing.T) {
	c := changingSkills("a", "b")
	c.versions["b"] = "v1"
	h := hostOf(t, c, skill.Options{})
	var seen []policy.Call
	var fails error
	h.policy = policy.Func(func(_ context.Context, call policy.Call) (policy.Effect, error) {
		call.Arguments = nil
		seen = append(seen, call)
		return policy.Default(call), fails
	})
	h.ask(t, []step{load("s:a"), load("s:b")})
	loaded := seen[0]
	seen = nil
	c.edit("a", "second a")
	h.ask(t)
	if want := []policy.Call{loaded}; !reflect.DeepEqual(seen, want) {
		t.Errorf("the policy saw %+v, want %+v for the skill with no version alone", seen, want)
	}
	fails = errors.New("no rules")
	a, _ := h.agent(t)
	var failed error
	for _, err := range a.Run(t.Context(), asking(h.session)) {
		failed = err
	}
	if !errors.Is(failed, fails) {
		t.Errorf("the answer ended with %v, want the policy's error", failed)
	}
}

func TestASourceThatFailsLeavesTheLoadedTextUntilItReturns(t *testing.T) {
	for name, fail := range map[string]func(c *changing, failing bool){
		"to list": func(c *changing, failing bool) { c.down = failing },
		"to open": func(c *changing, failing bool) { c.closed = failing },
	} {
		for kind, versions := range map[string][2]string{"with versions": {"v1", "v2"}, "without": {}} {
			t.Run(name+" "+kind, func(t *testing.T) {
				var told faults
				c := changingSkills("a")
				c.versions["a"] = versions[0]
				h := hostOf(t, c, skill.Options{Report: told.add})
				h.ask(t, []step{load("s:a")})
				before := pins(h.session)
				c.edit("a", "second a")
				c.versions["a"] = versions[1]
				fail(c, true)
				texts, requests := h.ask(t, []step{read("s:a", "")})
				checkReloads(t, "with the source down", h.session)
				if len(texts) != 1 || !strings.Contains(texts[0], "first a") || !reflect.DeepEqual(pins(h.session), before) {
					t.Errorf("a read gave %q and the pins are %+v, want the loaded version of both", texts, pins(h.session))
				}
				if !slices.ContainsFunc(requests[0].Messages, func(m aitest.ChatMessage) bool { return strings.Contains(m.Text, "first a") }) {
					t.Error("the model isn't sent the loaded text")
				}
				if c.closed && (len(told.all) != 1 || told.all[0] != "s:a: check the loaded skill for a change and load it again: no answer") {
					t.Errorf("the host was told %q, want why the check failed", told.all)
				}
				fail(c, false)
				h.ask(t)
				checkReloads(t, "once it is back", h.session, "second a")
			})
		}
	}
}

func TestADelistedSkillIsReloadedOnceItReturns(t *testing.T) {
	c := changingSkills("a", "b")
	h := hostOf(t, c, skill.Options{})
	h.ask(t, []step{load("s:a")})
	c.edit("a", "second a")
	c.unlisted["a"] = true
	texts, requests := h.ask(t, []step{load("s:a"), read("s:a", "")})
	checkReloads(t, "while it isn't listed", h.session)
	for _, text := range texts {
		if !strings.Contains(text, "no skill is named") {
			t.Errorf("a call with the skill delisted gave %q", text)
		}
	}
	if !slices.ContainsFunc(requests[0].Messages, func(m aitest.ChatMessage) bool { return strings.Contains(m.Text, "first a") }) {
		t.Error("the model isn't sent the loaded text")
	}
	c.unlisted["a"] = false
	h.ask(t)
	checkReloads(t, "once it returns", h.session, "second a")
}

func TestChangedSkillsAreReloadedInOneAppendInTheCatalogsOrder(t *testing.T) {
	c := changingSkills("a", "b", "c", "d")
	h := hostOf(t, c, skill.Options{})
	h.ask(t, []step{load("s:c"), load("s:b"), load("s:a")})
	for _, name := range []string{"c", "a", "d"} {
		c.edit(name, "second "+name)
	}
	a, _ := h.agent(t)
	var appended [][]session.Entry
	for e, err := range a.Run(t.Context(), asking(h.session)) {
		if err != nil {
			t.Fatal(err)
		}
		if stored, ok := e.(agent.Appended); ok {
			appended = append(appended, stored.Entries)
		}
	}
	checkReloads(t, "after two edits", h.session, "second a", "second c")
	var kinds []string
	for _, e := range appended[1] {
		switch data := e.Data.(type) {
		case session.Item:
			kinds = append(kinds, reflect.TypeOf(data.Item).Name())
		case session.Pin:
			kinds = append(kinds, data.Key)
		}
	}
	if want := []string{"FunctionCall", "FunctionCall", "FunctionCallOutput", "FunctionCallOutput", "skill/s:a", "skill/s:c"}; !slices.Equal(kinds, want) {
		t.Errorf("the append after the message's holds %q, want %q", kinds, want)
	}
}

func TestABranchThatNeverLoadedTheSkillReloadsNothing(t *testing.T) {
	c := changingSkills("a")
	h := hostOf(t, c, skill.Options{})
	h.ask(t)
	before, _ := h.session.Last()
	h.ask(t, []step{load("s:a")})
	loaded, _ := h.session.Last()
	c.edit("a", "second a")
	if err := h.session.Move(t.Context(), before.ID); err != nil {
		t.Fatal(err)
	}
	h.ask(t)
	checkReloads(t, "on the other branch", h.session)
	if err := h.session.Move(t.Context(), loaded.ID); err != nil {
		t.Fatal(err)
	}
	h.ask(t)
	checkReloads(t, "on the branch that loaded it", h.session, "second a")
}

func TestOnlyAPersonsMessageBringsAReload(t *testing.T) {
	news := func(ctx context.Context) error {
		return task.Start(ctx, "news", func(context.Context) []protocol.Item { return []protocol.Item{userSays("the build ended")} })
	}
	noting := []hook.Hooks{{BeforeModel: func(context.Context, int, *protocol.Request) (hook.Added, error) {
		return hook.Added{Items: []protocol.Item{userSays("a note")}}, nil
	}}}
	handing := []hook.Hooks{{BeforeModel: func(context.Context, int, *protocol.Request) (hook.Added, error) {
		return hook.Added{Items: []protocol.Item{
			protocol.FunctionCall{CallID: "handoff_1", Name: "describe_image", Arguments: `{"image":1}`},
			protocol.FunctionCallOutput{CallID: "handoff_1", Output: "a cat"},
		}}, nil
	}}}
	for name, c := range map[string]struct {
		hooks []hook.Hooks
		run   func(t *testing.T, h *host, a agent.Agent)
		want  []string
	}{
		"a task's wake": {nil, func(t *testing.T, h *host, a agent.Agent) {
			outputs(t, a.Await(t.Context(), agent.Answer{Session: h.session}, news))
		}, nil},
		"a task's wake with a message": {nil, func(t *testing.T, h *host, a agent.Agent) {
			outputs(t, a.Await(t.Context(), asking(h.session), news))
		}, []string{"second a"}},
		"another hook's message": {noting, func(t *testing.T, h *host, a agent.Agent) {
			outputs(t, a.Run(t.Context(), agent.Answer{Session: h.session}))
		}, nil},
		"a handoff": {handing, func(t *testing.T, h *host, a agent.Agent) {
			outputs(t, a.Run(t.Context(), agent.Answer{Session: h.session}))
		}, nil},
		"a handoff after a message": {handing, func(t *testing.T, h *host, a agent.Agent) {
			outputs(t, a.Run(t.Context(), asking(h.session)))
		}, []string{"second a"}},
		"a developer's message": {nil, func(t *testing.T, h *host, a agent.Agent) {
			m := userSays("be brief")
			m.Role = protocol.RoleDeveloper
			outputs(t, a.Run(t.Context(), agent.Answer{Session: h.session, Input: []protocol.Item{m}}))
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			from := changingSkills("a")
			h := hostOf(t, from, skill.Options{})
			h.ask(t, []step{load("s:a")})
			from.edit("a", "second a")
			h.hooks = c.hooks
			a, requests := h.agent(t)
			c.run(t, h, a)
			if len(requests()) != 1 {
				t.Fatalf("the model was called %d times, want once", len(requests()))
			}
			checkReloads(t, name, h.session, c.want...)
		})
	}
}

func TestATasksWakeDuringAnAnswerReloadsNothing(t *testing.T) {
	c := changingSkills("a")
	h := hostOf(t, c, skill.Options{})
	h.ask(t, []step{load("s:a")})
	h.hooks = []hook.Hooks{{BeforeModel: func(ctx context.Context, call int, _ *protocol.Request) (hook.Added, error) {
		if call > 1 {
			return hook.Added{}, nil
		}
		return hook.Added{}, task.Start(ctx, "news", func(context.Context) []protocol.Item {
			return []protocol.Item{userSays("the build ended")}
		})
	}}}
	a, requests := h.agent(t)
	a.MaxCalls = 2
	for e, err := range a.Run(t.Context(), asking(h.session)) {
		if err != nil {
			t.Fatal(err)
		}
		if _, replied := e.(agent.ModelEvent); replied {
			c.edit("a", "second a")
		}
	}
	if len(requests()) != 2 {
		t.Fatalf("the model was called %d times, want a second for the task", len(requests()))
	}
	checkReloads(t, "in the answer", h.session)
}

func TestTheReplacedTextLeavesAtTheNextCheckpoint(t *testing.T) {
	c := changingSkills("a")
	c.edit("a", "first a "+strings.Repeat("word ", 3_000))
	h := hostOf(t, c, skill.Options{})
	if _, err := h.session.Append(t.Context(), session.Item{Item: userSays(strings.Repeat("word ", 3_000))}); err != nil {
		t.Fatal(err)
	}
	h.ask(t, []step{load("s:a")})
	h.ask(t)

	c.edit("a", "second a "+strings.Repeat("word ", 3_000))
	summaries := 0
	h.hooks = []hook.Hooks{{BeforeCompact: func(_ context.Context, what hook.Compaction, choice *hook.CompactionChoice) error {
		if choice.Skip = what.Layer == hook.LayerClearing; !choice.Skip {
			summaries++
			choice.Summary = "what was said"
		}
		return nil
	}}}
	h.compaction = compact.Settings{Window: 7_000, Reserve: 1_000, Keep: 1}
	holds := func(req aitest.ChatRequest) (texts []bool) {
		for _, text := range []string{"what was said", "first a", "second a"} {
			texts = append(texts, slices.ContainsFunc(req.Messages, func(m aitest.ChatMessage) bool { return strings.Contains(m.Text, text) }))
		}
		return texts
	}
	_, requests := h.ask(t)
	checkReloads(t, "beside a checkpoint", h.session, "second a")
	if got := holds(requests[0]); summaries != 1 || !slices.Equal(got, []bool{true, true, true}) {
		t.Errorf("after %d checkpoints the model is sent the summary, the old text, and the new one: %v, want all three after one", summaries, got)
	}
	_, requests = h.ask(t)
	checkReloads(t, "at the next checkpoint", h.session, "second a")
	if got := holds(requests[0]); summaries != 2 || !slices.Equal(got, []bool{true, false, true}) {
		t.Errorf("after %d checkpoints the model is sent the summary, the old text, and the new one: %v, want all but the old one after two", summaries, got)
	}
}

func TestAnUnchangedSkillWhoseCopyIsGoneIsNotReloaded(t *testing.T) {
	for name, version := range map[string]string{"with a version": "v1", "without": ""} {
		t.Run(name, func(t *testing.T) {
			c, cache := changingSkills("a"), t.TempDir()
			c.versions["a"] = version
			h := hostOf(t, c, skill.Options{Cache: cache})
			h.ask(t, []step{load("s:a")})
			if err := os.RemoveAll(cache); err != nil {
				t.Fatal(err)
			}
			c.opened = nil
			h.ask(t)
			checkReloads(t, "with the copy gone", h.session)
			if version != "" && len(c.opened) > 0 {
				t.Error("a skill whose version is the loaded one was read")
			}
			if _, err := os.Lstat(cache); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("the check made a copy: %v", err)
			}
		})
	}
}

func TestLoadedSkillsAreCheckedAtOnceAndWithinTheWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var told faults
		files := tree(map[string]string{"a/SKILL.md": header("a", "d"), "b/SKILL.md": header("b", "d"), "c/SKILL.md": header("c", "d") + "second"})
		var slow time.Duration
		held := watched{files, func(name string) {
			if name == "a/SKILL.md" || name == "b/SKILL.md" {
				time.Sleep(slow)
			}
		}}
		l := library(t, skill.Options{FetchWait: 2 * time.Second, Report: told.add}, skill.Named{Name: "s", Source: source{
			list: listing(listed("a", "d"), listed("b", "d"), listed("c", "d")).list, files: held,
		}})
		s := newSession(t)
		for _, name := range []string{"a", "b", "c"} {
			if _, err := s.Append(t.Context(), session.Item{Item: userSays(name)}, session.Pin{Ahead: 1, Key: "skill/s:" + name, Version: "old"}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.Append(t.Context(), session.Response{Call: 1}, session.Item{Item: userSays("go"), Input: true}); err != nil {
			t.Fatal(err)
		}
		a := answerOn(t, t.Context(), l, s)
		slow = time.Hour
		start := time.Now()
		added, err := a.Hooks.BeforeModel(t.Context(), 1, nil)
		if took := time.Since(start); err != nil || took != 2*time.Second {
			t.Errorf("the checks took %v, error %v, want 2s", took, err)
		}
		if len(added.Items) != 2 || len(added.Pins) != 1 || added.Pins[0].Key != "skill/s:c" {
			t.Errorf("the hook added %+v, want the one skill that answered", added)
		}
		if slices.Sort(told.all); len(told.all) != 2 || !strings.HasPrefix(told.all[0], "s:a: ") || !strings.HasSuffix(told.all[1], "it took longer than 2s to read the skill from its source") {
			t.Errorf("the host was told %q, want the two waits that ran out", told.all)
		}

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		told.all = nil
		if added, err := a.Hooks.BeforeModel(ctx, 1, nil); !errors.Is(err, context.DeadlineExceeded) || len(added.Items) > 0 || len(told.all) > 0 {
			t.Errorf("a cancelled check added %+v with error %v and told the host %q, want the error alone", added, err, told.all)
		}
		time.Sleep(2 * time.Hour)
	})
}
