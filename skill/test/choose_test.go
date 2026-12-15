package skill_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/internal/jsonltest"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/skill"
	"github.com/JaimeStill/spike-go-harness/store/memory"
)

const (
	chosenLine    = "The person chose the skill s:a for their message just before this, so it was loaded for you: you didn't call skill_load yourself."
	argumentsLine = "Where the skill's text says $ARGUMENTS, it means the person's message just before this."
	inPlace       = "What follows replaces its text earlier in this conversation"
)

func choosing(t *testing.T, a *skill.Answer, name string, m protocol.Message) hook.Added {
	t.Helper()
	added, err := a.Choose(t.Context(), name, m)
	if err != nil {
		t.Fatal(err)
	}
	return added
}

func (h *host) choose(t *testing.T, name, text string, turns ...[]step) ([]string, []aitest.ChatRequest) {
	t.Helper()
	offered := h.answer(t)
	added := choosing(t, offered, name, userSays(text))
	a, requests := h.agentWith(t, offered, turns...)
	texts, _ := outputs(t, a.Run(t.Context(), agent.Answer{Session: h.session, Input: added.Items, Pins: added.Pins}))
	return texts, requests()
}

func chosenText(t *testing.T, added hook.Added) string {
	t.Helper()
	if len(added.Items) != 3 {
		t.Fatalf("the choice gave %d items, want the message, the call, and the output", len(added.Items))
	}
	return added.Items[2].(protocol.FunctionCallOutput).OutputParts[0].(protocol.InputText).Text
}

func appendHolding(t *testing.T, appends [][]session.Entry, text string) []session.Entry {
	t.Helper()
	for _, entries := range appends {
		for _, e := range entries {
			item, _ := e.Data.(session.Item)
			if m, ok := item.Item.(protocol.Message); ok && m.Role == protocol.RoleUser && m.Content[0] == (protocol.InputText{Text: text}) {
				return entries
			}
		}
	}
	t.Fatalf("no append holds the message %q", text)
	return nil
}

func checkChoiceStored(t *testing.T, entries []session.Entry, input bool) {
	t.Helper()
	if _, begins := entries[0].Data.(session.Begin); begins {
		entries = entries[1:]
	}
	if len(entries) != 4 {
		t.Fatalf("the append holds %+v, want the message, the call, its output, and the pin", entries)
	}
	call, _ := entries[1].Data.(session.Item)
	output, _ := entries[2].Data.(session.Item)
	made, _ := call.Item.(protocol.FunctionCall)
	answered, _ := output.Item.(protocol.FunctionCallOutput)
	if !strings.HasPrefix(made.CallID, "choice_") || made.Name != "skill_load" || made.Arguments != `{"name":"s:a"}` || answered.CallID != made.CallID {
		t.Errorf("after the message come %+v and %+v, want the load and its output", made, answered)
	}
	if pin, _ := entries[3].Data.(session.Pin); pin.Entry != entries[1].ID || pin.Key != "skill/s:a" || pin.Version == "" {
		t.Errorf("the pin is %+v, want one of the load", pin)
	}
	for _, e := range entries[:3] {
		if e.Data.(session.Item).Input != input {
			t.Errorf("the item %+v has Input %v, want %v", e.Data, !input, input)
		}
	}
}

func TestAChosenSkillIsStoredWithItsMessage(t *testing.T) {
	stores := map[string]session.Sessions{
		"memory": {Streams: &memory.Streams{}, ScratchDir: t.TempDir()},
		"jsonl":  {Streams: jsonltest.Open(t, t.TempDir()).Streams(), ScratchDir: t.TempDir()},
	}
	for name, sessions := range stores {
		for rule, decide := range map[string]policy.Policy{
			"allowed": nil,
			"asked":   policy.Rules{{Tool: "skill_load", Effect: policy.Ask}},
		} {
			t.Run(name+" "+rule, func(t *testing.T) {
				c := changingSkills("a")
				c.edit("a", "Work on $ARGUMENTS.")
				h := hostOf(t, c, skill.Options{})
				h.policy = decide
				var err error
				if h.session, err = sessions.Create(t.Context()); err != nil {
					t.Fatal(err)
				}
				typed := "  /a the $ARGUMENTS page\n"
				m := userSays(typed)
				m.Content = append(m.Content, protocol.InputImage{ImageURL: "data:image/png;base64,iVBORw0KGgo="})
				offered := h.answer(t)
				added := choosing(t, offered, "a", m)
				if !reflect.DeepEqual(added.Items[0], protocol.Item(m)) {
					t.Errorf("the message became %+v, want %+v", added.Items[0], m)
				}
				if len(h.session.Branch()) != 0 {
					t.Fatal("the choice stored something itself")
				}
				a, requests := h.agentWith(t, offered, []step{read("s:a", "SKILL.md")})
				a.Images = true
				var appends [][]session.Entry
				var texts []string
				for e, err := range a.Run(t.Context(), agent.Answer{Session: h.session, Input: added.Items, Pins: added.Pins}) {
					if err != nil {
						t.Fatal(err)
					}
					switch e := e.(type) {
					case agent.Appended:
						appends = append(appends, e.Entries)
					case agent.ToolResult:
						texts = append(texts, e.Output.OutputParts[0].(protocol.InputText).Text)
					}
				}
				checkChoiceStored(t, appendHolding(t, appends, typed), true)
				if len(texts) != 1 || !strings.Contains(texts[0], "Work on $ARGUMENTS.") {
					t.Errorf("a read of the chosen skill gave %q", texts)
				}
				sent := requests()[0].Messages
				if len(sent) != 3 || sent[0].Role != "user" || sent[0].Text != typed || len(sent[0].Images) != 1 || sent[1].Role != "assistant" || sent[2].Role != "tool" {
					t.Fatalf("the model was sent %+v, want the message as typed and the load", sent)
				}
				if text := sent[2].Text; !strings.HasPrefix(text, chosenLine+"\n"+argumentsLine+"\nLoaded the skill s:a") || !strings.Contains(text, "Work on $ARGUMENTS.") {
					t.Errorf("the model read %q, want the skill's text under a line about the choice", text)
				}
				reopened, err := sessions.Open(t.Context(), h.session.ID())
				if err != nil {
					t.Fatal(err)
				}
				if reopened.Unfinished() || len(reopened.Unanswered()) != 0 {
					t.Errorf("the session is left unfinished, or with the open calls %+v", reopened.Unanswered())
				}
				h.session = reopened
				h.ask(t)
				checkReloads(t, "at the next message", h.session)
			})
		}
	}
}

func TestAChoiceThatCantBeMadeSaysWhy(t *testing.T) {
	ruled := errors.New("no rules")
	gone := errors.New("the person left")
	deny := policy.Rules{{Tool: "skill_load", Argument: "name", Values: []string{"s:a"}, Effect: policy.Deny}}
	fails := policy.Func(func(context.Context, policy.Call) (policy.Effect, error) { return "", ruled })
	for name, c := range map[string]struct {
		choice string
		m      protocol.Message
		policy policy.Policy
		down   bool
		closed bool
		leave  bool
		want   error
		text   string
	}{
		"denied":                           {choice: "s:a", policy: deny, want: skill.ErrDenied},
		"denied by its bare name":          {choice: "a", policy: deny, want: skill.ErrDenied},
		"denied with its source down":      {choice: "s:a", policy: deny, down: true, want: skill.ErrDenied},
		"unknown":                          {choice: "nothing", want: skill.ErrUnknown, text: `no skill is named "nothing"`},
		"unknown to its source":            {choice: "s:nothing", want: skill.ErrUnknown},
		"unknown to a source that is up":   {choice: "other:a", down: true, want: skill.ErrUnknown},
		"of an unknown source":             {choice: "nowhere:a", want: skill.ErrUnknown},
		"no name":                          {want: skill.ErrUnknown},
		"shared by two sources":            {choice: "both", want: skill.ErrUnknown, text: "one of s:both, other:both"},
		"its source down":                  {choice: "s:a", down: true, want: skill.ErrUnavailable, text: "unavailable now: s"},
		"a bare name with a source down":   {choice: "a", down: true, want: skill.ErrUnavailable, text: "unavailable now: s"},
		"its source can't open it":         {choice: "s:a", closed: true, want: skill.ErrUnavailable, text: "no answer"},
		"for the model alone":              {choice: "s:model", want: skill.ErrModelOnly, text: `no person may run the skill "s:model"`},
		"for the model alone, bare":        {choice: "model", want: skill.ErrModelOnly},
		"for nobody":                       {choice: "s:nobody", want: skill.ErrModelOnly},
		"for the model alone, denied":      {choice: "s:model", policy: policy.Rules{{Tool: "skill_load", Effect: policy.Deny}}, want: skill.ErrModelOnly},
		"for the model, source down":       {choice: "s:model", down: true, want: skill.ErrUnavailable},
		"shared, one for people only":      {choice: "mixed", want: skill.ErrUnknown, text: "one of s:mixed, other:mixed"},
		"the policy fails":                 {choice: "s:a", policy: fails, want: ruled},
		"the context is done":              {choice: "s:a", leave: true, want: gone},
		"the context is done, source down": {choice: "s:a", leave: true, down: true, want: gone},
		"a message with no parts":          {choice: "s:a", m: protocol.Message{Role: protocol.RoleUser}, text: "no content"},
		"a message of another role":        {choice: "s:a", m: protocol.Message{Role: protocol.RoleDeveloper, Content: userSays("go").Content}, text: `"developer"`},
		"a message that can't be sent":     {choice: "s:a", m: protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputImage{}}}, text: "image has no URL"},
	} {
		t.Run(name, func(t *testing.T) {
			from := changingSkills("a", "both")
			from.mark("model", "user-invocable: false", "")
			from.mark("nobody", "user-invocable: false\ndisable-model-invocation: true", "")
			from.mark("mixed", "disable-model-invocation: true", "")
			from.down, from.closed = c.down, c.closed
			other := changingSkills("both", "mixed")
			l := library(t, skill.Options{}, skill.Named{Name: "s", Source: from}, skill.Named{Name: "other", Source: other})
			s := newSession(t)
			a, err := l.Answer(t.Context(), s, c.policy)
			if err != nil {
				t.Fatal(err)
			}
			if c.m.Role == "" {
				c.m = userSays("go")
			}
			ctx, leave := context.WithCancelCause(t.Context())
			defer leave(nil)
			if c.leave {
				leave(gone)
			}
			added, err := a.Choose(ctx, c.choice, c.m)
			if err == nil || !strings.Contains(err.Error(), c.text) {
				t.Fatalf("the choice's error is %v, want one that says %q", err, c.text)
			}
			if c.want != nil && !errors.Is(err, c.want) {
				t.Errorf("the choice's error is %v, want %v", err, c.want)
			}
			for _, kind := range []error{skill.ErrUnknown, skill.ErrModelOnly, skill.ErrDenied, skill.ErrUnavailable} {
				if kind != c.want && errors.Is(err, kind) {
					t.Errorf("the error %v matches %v too", err, kind)
				}
			}
			if !reflect.DeepEqual(added, hook.Added{}) || len(s.Branch()) != 0 {
				t.Errorf("the failed choice gave %+v, and the session holds %+v", added, s.Branch())
			}
			if !c.closed && !c.leave && len(from.opened) > 0 {
				t.Error("the skill was read from its source")
			}
		})
	}
}

func TestAChoiceTriesAFailedSourceAgain(t *testing.T) {
	for _, name := range []string{"s:a", "a"} {
		from := changingSkills("a")
		from.down = true
		a := hostOf(t, from, skill.Options{}).answer(t)
		if _, err := a.Choose(t.Context(), name, userSays("go")); !errors.Is(err, skill.ErrUnavailable) {
			t.Fatalf("%s: with its source down the choice's error is %v", name, err)
		}
		from.down = false
		if text := chosenText(t, choosing(t, a, name, userSays("go"))); !strings.Contains(text, "first a") {
			t.Errorf("%s: with its source back the choice gave %q", name, text)
		}
	}
}

func TestAnAnswerWithNoSkillsKnowsNoChoice(t *testing.T) {
	if _, err := answer(t, library(t, skill.Options{})).Choose(t.Context(), "a", userSays("go")); !errors.Is(err, skill.ErrUnknown) {
		t.Errorf("the choice's error is %v, want ErrUnknown", err)
	}
}

func TestAChoiceOfALoadedSkillIsANoteUntilItChanges(t *testing.T) {
	for kind, versions := range map[string][2]string{"with versions": {"v1", "v2"}, "without": {}} {
		t.Run(kind, func(t *testing.T) {
			c := changingSkills("a", "b")
			c.versions["a"] = versions[0]
			h := hostOf(t, c, skill.Options{})
			h.choose(t, "s:a", "one")
			_, requests := h.choose(t, "s:a", "two")
			sent := requests[0].Messages
			if text := sent[len(sent)-1].Text; !strings.HasPrefix(text, chosenLine+"\n") || !strings.Contains(text, unchanged) || strings.Contains(text, "first a") || strings.Contains(text, inPlace) {
				t.Errorf("the second choice gave %q, want a note", text)
			}
			if sent[len(sent)-3].Text != "two" {
				t.Errorf("the message ahead of the note is %q", sent[len(sent)-3].Text)
			}
			if all := pins(h.session); len(all) != 1 {
				t.Errorf("after the second choice the pins are %+v, want the first alone", all)
			}

			h.choose(t, "s:b", "three")
			c.edit("a", "second a")
			c.versions["a"] = versions[1]
			_, requests = h.choose(t, "s:a", "four")
			sent = requests[0].Messages
			if text := sent[len(sent)-1].Text; !strings.HasPrefix(text, chosenLine+" "+inPlace) || !strings.Contains(text, "second a") {
				t.Errorf("the choice of the changed skill gave %q, want its new text", text)
			}
			all := pins(h.session)
			if len(all) != 3 || session.Keyed(h.session.Branch())["skill/s:a"] != all[2] || all[2].Version == all[0].Version {
				t.Errorf("the pins are %+v, want a's, b's, and a's new one in force", all)
			}
			checkReloads(t, "with the changed skill chosen", h.session)
		})
	}
}

func TestAChosenSkillIsNotReloadedBesideItsChoice(t *testing.T) {
	for kind, versions := range map[string][3]string{"with versions": {"v1", "v2", "v3"}, "without": {}} {
		t.Run(kind, func(t *testing.T) {
			c := changingSkills("a", "b")
			c.versions["a"] = versions[0]
			h := hostOf(t, c, skill.Options{})
			h.ask(t, []step{load("s:a"), load("s:b")})
			c.edit("a", "second a")
			c.edit("b", "second b")
			c.versions["a"] = versions[1]

			offered := h.answer(t)
			added := choosing(t, offered, "a", userSays("go"))
			c.edit("a", "third a")
			c.versions["a"], c.opened = versions[2], nil
			a, requests := h.agentWith(t, offered)
			outputs(t, a.Run(t.Context(), agent.Answer{Session: h.session, Input: added.Items, Pins: added.Pins}))
			checkReloads(t, "beside the choice", h.session, "second b")
			if slices.Contains(c.opened, "a") {
				t.Error("the chosen skill was read again for the reload")
			}
			loaded := 0
			for _, m := range requests()[0].Messages {
				loaded += strings.Count(m.Text, "second a")
			}
			if loaded != 1 {
				t.Errorf("the model was sent the chosen text %d times, want once", loaded)
			}
			h.ask(t)
			checkReloads(t, "at the next message", h.session, "second b", "third a")
		})
	}
}

func TestAChoiceThatIsntStoredLeavesTheReload(t *testing.T) {
	c := changingSkills("a")
	h := hostOf(t, c, skill.Options{})
	h.ask(t, []step{load("s:a")})
	c.edit("a", "second a")
	offered := h.answer(t)
	choosing(t, offered, "a", userSays("dropped"))
	a, _ := h.agentWith(t, offered)
	outputs(t, a.Run(t.Context(), asking(h.session)))
	checkReloads(t, "with the choice dropped", h.session, "second a")
}

func TestAChoiceForAMessageQueuedDuringAnAnswer(t *testing.T) {
	for name, at := range map[string]int{"ahead of the first model call": 1, "ahead of a later one": 2} {
		t.Run(name, func(t *testing.T) {
			c := changingSkills("a")
			h := hostOf(t, c, skill.Options{})
			h.ask(t, []step{load("s:a")})
			if at == 1 {
				c.edit("a", "second a")
			}
			offered := h.answer(t)
			var refused error
			h.hooks = []hook.Hooks{{BeforeModel: func(ctx context.Context, call int, _ *protocol.Request) (hook.Added, error) {
				if call != at {
					return hook.Added{}, nil
				}
				if at == 2 {
					c.edit("a", "second a")
				}
				_, refused = offered.Choose(ctx, "nothing", userSays("queued"))
				return offered.Choose(ctx, "a", userSays("queued"))
			}}}
			a, requests := h.agentWith(t, offered, []step{{"skill_list", "{}"}}, []step{load("s:a")})
			var appends [][]session.Entry
			var texts []string
			for e, err := range a.Run(t.Context(), asking(h.session)) {
				if err != nil {
					t.Fatal(err)
				}
				switch e := e.(type) {
				case agent.Appended:
					appends = append(appends, e.Entries)
				case agent.ToolResult:
					texts = append(texts, e.Output.OutputParts[0].(protocol.InputText).Text)
				}
			}
			if !errors.Is(refused, skill.ErrUnknown) {
				t.Errorf("the unknown choice's error is %v", refused)
			}
			checkChoiceStored(t, appendHolding(t, appends, "queued"), false)
			checkReloads(t, "beside the choice", h.session)
			sent := requests()[at-1].Messages
			last := sent[len(sent)-3:]
			if last[0].Text != "queued" || last[1].Role != "assistant" || !strings.HasPrefix(last[2].Text, chosenLine+" "+inPlace) || !strings.Contains(last[2].Text, "second a") {
				t.Errorf("model call %d's request ends with %+v, want the message and its skill", at, last)
			}
			if !strings.Contains(texts[1], unchanged) {
				t.Errorf("a load after the choice gave %q, want a note", texts[1])
			}
		})
	}
}

func TestAChoiceIsMadeAgainAfterARunThatStoredNothing(t *testing.T) {
	h := hostOf(t, changingSkills("a"), skill.Options{})
	offered := h.answer(t)
	first := choosing(t, offered, "a", userSays("go"))
	a, _ := h.agentWith(t, offered)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var failed error
	for _, err := range a.Run(ctx, agent.Answer{Session: h.session, Input: first.Items, Pins: first.Pins}) {
		failed = err
	}
	if failed == nil || len(h.session.Branch()) != 0 {
		t.Fatalf("the run ended with %v and stored %+v, want an error and nothing", failed, h.session.Branch())
	}
	again := choosing(t, offered, "a", userSays("go"))
	if text := chosenText(t, again); text != chosenText(t, first) || !reflect.DeepEqual(again.Pins, first.Pins) {
		t.Errorf("the second choice gave %q with %+v, want what the first gave", text, again.Pins)
	}
	h.choose(t, "a", "go")
	messages := 0
	for _, e := range h.session.Branch() {
		item, _ := e.Data.(session.Item)
		if m, ok := item.Item.(protocol.Message); ok && m.Role == protocol.RoleUser {
			messages++
		}
	}
	if len(pins(h.session)) != 1 || messages != 1 {
		t.Errorf("there are %d pins and %d messages, want one of each", len(pins(h.session)), messages)
	}
}

func TestAChoiceWithAnEmptyMessageIsSent(t *testing.T) {
	_, requests := hostOf(t, changingSkills("a"), skill.Options{}).choose(t, "a", "")
	if sent := requests[0].Messages; len(sent) != 3 || sent[0].Role != "user" || sent[0].Text != "" || !strings.Contains(sent[2].Text, "first a") {
		t.Errorf("the model was sent %+v, want an empty message and the skill", sent)
	}
}
