package skill_test

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/standards-lab/go-ai/aitest"

	"github.com/JaimeStill/spike-go-harness/skill"
)

const (
	peopleOnly = "disable-model-invocation: true"
	modelOnly  = "user-invocable: false"
)

func TestASkillsMarksSayWhoMayRunIt(t *testing.T) {
	for marks, want := range map[string]skill.Summary{
		"later: 1": {},
		"disable-model-invocation: false\nuser-invocable: true": {},
		peopleOnly:                                {PeopleOnly: true},
		"disable-model-invocation: TRUE":          {PeopleOnly: true},
		modelOnly:                                 {ModelOnly: true},
		peopleOnly + "\n" + modelOnly:             {PeopleOnly: true, ModelOnly: true},
		"license: &no false\nuser-invocable: *no": {ModelOnly: true},
	} {
		c := changingSkills()
		c.mark("a", marks, "")
		want.Name, want.Description = "s:a", "d"
		got, reports, err := library(t, skill.Options{}, skill.Named{Name: "s", Source: c}).List(t.Context())
		if err != nil || len(reports) != 0 || !reflect.DeepEqual(got, []skill.Summary{want}) {
			t.Errorf("%q is listed as %+v, with the reports %v and the error %v, want %+v", marks, got, reports, err, want)
		}
	}
}

func TestAMarkNeitherTrueNorFalseSkipsTheSkill(t *testing.T) {
	for _, key := range []string{"disable-model-invocation", "user-invocable"} {
		for _, value := range []string{"", "null", "yes", "off", "1", `"true"`, "'false'", "[true]", "{a: true}", "tru", "!!bool maybe"} {
			c := changingSkills("kept")
			c.mark("a", key+": "+value, "")
			l := library(t, skill.Options{}, skill.Named{Name: "s", Source: c})
			got, reports, err := l.List(t.Context())
			if err != nil || len(got) != 1 || got[0].Name != "s:kept" {
				t.Errorf("%s: %s: the list is %+v, error %v, want the other skill alone", key, value, got, err)
			}
			want := fault{"s", "a", "SKILL.md: " + key + " is neither true nor false"}
			checkReports(t, reports, want)
			a := answer(t, l)
			checkReports(t, a.Reports, want)
			checkInstructions(t, a, intro+"- s:kept: d\n")
			if _, err := a.Choose(t.Context(), "s:a", userSays("go")); !errors.Is(err, skill.ErrUnknown) {
				t.Errorf("%s: %s: the choice's error is %v, want ErrUnknown", key, value, err)
			}
		}
	}
}

func told(requests []aitest.ChatRequest) []string {
	var texts []string
	for _, m := range requests[len(requests)-1].Messages {
		texts = append(texts, m.Role+": "+m.Text)
	}
	return texts
}

func TestAPeopleOnlySkillIsToTheModelAsIfItWereNotThere(t *testing.T) {
	steps := []step{
		{"skill_list", "{}"},
		{"skill_list", `{"after":"s:secret"}`}, {"skill_list", `{"after":"secret"}`},
		load("s:secret"), load("secret"), load("s:shared"), load("shared"),
		read("s:secret", "SKILL.md"), read("secret", "notes.md"),
		{"skill_list", `{"after":"s:n10"}`},
	}
	for name, fails := range map[string]int{"every source up": 0, "its source back for a retry": 1, "its source down": 99} {
		t.Run(name, func(t *testing.T) {
			var all [2][]string
			for i, hide := range []bool{true, false} {
				from := changingSkills("open")
				for n := range 30 {
					name := fmt.Sprintf("n%02d", n)
					from.files[name+"/SKILL.md"] = tree(map[string]string{"x": header(name, strings.Repeat("d", 900))})["x"]
				}
				if hide {
					for _, name := range []string{"secret", "shared", "n10a", "n99"} {
						from.mark(name, peopleOnly, "the hidden text")
					}
				}
				left := fails
				l := library(t, skill.Options{}, skill.Named{Name: "s", Source: failing{source{from.List, from.files}, &left}},
					skill.Named{Name: "other", Source: skill.FS(tree(map[string]string{"shared/SKILL.md": header("shared", "Seen.")}))})
				h := &host{library: l, session: newSession(t)}
				offered := h.answer(t)
				a, requests := h.agentWith(t, offered, steps)
				a.Instructions = offered.Instructions
				outputs(t, a.Run(t.Context(), asking(h.session)))
				all[i] = told(requests())
				for j, text := range all[i] {
					all[i][j] = strings.ReplaceAll(text, directoryIn(text), "")
				}
			}
			if !reflect.DeepEqual(all[0], all[1]) {
				t.Errorf("with people-only skills the model is sent\n%q, want what it is sent without them\n%q", all[0], all[1])
			}
			text := strings.Join(all[0], "\n")
			if len(all[0]) != 3+len(steps) || !strings.Contains(text, "Loaded the skill other:shared") {
				t.Errorf("the model was sent %q, want the calls' outputs and the skill that shares a name", text)
			}
		})
	}
}

func TestAChosenPeopleOnlySkillIsUsedAsAnyOther(t *testing.T) {
	for kind, versions := range map[string][2]string{"with versions": {"v1", "v2"}, "without": {}} {
		t.Run(kind, func(t *testing.T) {
			c := changingSkills()
			c.mark("a", peopleOnly, "first a")
			c.mark("b", peopleOnly, "first b")
			c.versions["a"] = versions[0]
			h := hostOf(t, c, skill.Options{})
			checkInstructions(t, h.answer(t), intro+"No skills are available now.\n")
			use := []step{{"skill_list", "{}"}, load("s:a"), load("a"), read("s:a", "SKILL.md"), load("s:b")}
			check := func(what string, texts []string, body string) {
				t.Helper()
				if strings.Contains(texts[0], "s:a") || !strings.Contains(texts[1], unchanged) || !strings.Contains(texts[2], unchanged) ||
					!strings.Contains(texts[3], body) || !strings.Contains(texts[4], `no skill is named \"s:b\"`) {
					t.Errorf("%s the model's calls gave %q", what, texts)
				}
			}
			texts, requests := h.choose(t, "a", "go", use)
			if text := told(requests)[2]; !strings.HasPrefix(text, "tool: "+chosenLine) || !strings.Contains(text, "first a") {
				t.Errorf("the model was sent %q, want the chosen skill", text)
			}
			check("after the choice", texts, "first a")
			chosenAt := pins(h.session)

			c.mark("a", peopleOnly, "second a")
			c.versions["a"] = versions[1]
			texts, _ = h.ask(t, use)
			checkReloads(t, "after the edit", h.session, "second a")
			check("after the edit", texts, "second a")
			if all := pins(h.session); len(all) != 2 || all[0] != chosenAt[0] {
				t.Errorf("the pins are %+v, want the choice's and the reload's", all)
			}

			if err := h.session.Move(t.Context(), ""); err != nil {
				t.Fatal(err)
			}
			if got, _ := h.ask(t, []step{load("s:a"), read("s:a", "SKILL.md")}); !strings.Contains(got[0], `no skill is named \"s:a\"`) || !strings.Contains(got[1], `no skill is named \"s:a\"`) {
				t.Errorf("on a branch without the choice the model's calls gave %q", got)
			}
		})
	}
}

func TestALoadedPeopleOnlySkillLeavesABareNameToAVisibleOne(t *testing.T) {
	c := changingSkills()
	c.mark("a", peopleOnly, "the person's")
	h := hostOf(t, c, skill.Options{})
	h.library = library(t, skill.Options{}, skill.Named{Name: "s", Source: c}, skill.Named{Name: "other", Source: changingSkills("a")})
	texts, _ := h.choose(t, "s:a", "go", []step{load("a")}, []step{load("s:a")})
	if !strings.Contains(texts[0], "Loaded the skill other:a") || !strings.Contains(texts[1], "s:a "+unchanged) {
		t.Errorf("the loads gave %q, want the visible skill and then a note", texts)
	}
}

func TestAMarkThatChangesKeepsALoadedSkill(t *testing.T) {
	c := changingSkills("a", "b")
	h := hostOf(t, c, skill.Options{})
	h.ask(t, []step{load("s:a")})
	c.mark("a", peopleOnly, "second a")
	c.mark("b", peopleOnly, "second b")
	checkInstructions(t, h.answer(t), intro+"No skills are available now.\n")
	texts, _ := h.ask(t, []step{load("s:a"), load("s:b")})
	checkReloads(t, "once for people only", h.session, "second a")
	if !strings.Contains(texts[0], unchanged) || !strings.Contains(texts[1], `no skill is named \"s:b\"`) {
		t.Errorf("once for people only the loads gave %q, want a note, and an unknown name", texts)
	}
	c.mark("a", modelOnly, "third a")
	checkInstructions(t, h.answer(t), intro+"- s:a: d\n")
	if _, err := h.answer(t).Choose(t.Context(), "s:a", userSays("go")); !errors.Is(err, skill.ErrModelOnly) {
		t.Errorf("the choice's error is %v, want ErrModelOnly", err)
	}
	h.ask(t)
	checkReloads(t, "once for the model alone", h.session, "second a", "third a")
}

func TestABareNameIsThePersonsAmongTheSkillsTheyMayRun(t *testing.T) {
	c := changingSkills()
	c.mark("a", modelOnly, "the model's")
	l := library(t, skill.Options{}, skill.Named{Name: "s", Source: c}, skill.Named{Name: "other", Source: changingSkills("a")})
	added := choosing(t, answer(t, l), "a", userSays("go"))
	if text := chosenText(t, added); !strings.Contains(text, "Loaded the skill other:a") {
		t.Errorf("the choice gave %q, want the skill that a person may run", text)
	}
}

func TestOnlyAChoiceExplainsItsArguments(t *testing.T) {
	far := strings.Repeat(strings.Repeat("é", 99)+"\n", 900)
	for body, want := range map[string]bool{
		"Write about $ARGUMENTS.":         true,
		"$ARGUMENTS":                      true,
		"Take \"$ARGUMENTS\" as given":    true,
		"See $ARGUMENTS[if any]":          true,
		far + "$ARGUMENTS":                true,
		"Nothing":                         false,
		"Take $1, $ARGUMENTS[0] and $0":   false,
		"Set $ARGUMENTS_DIR or ARGUMENTS": false,
		"$arguments":                      false,
	} {
		for kind, version := range map[string]string{"with a version": "v1", "without": ""} {
			t.Run(fmt.Sprintf("%.20s %s", body, kind), func(t *testing.T) {
				c := changingSkills()
				c.mark("a", "argument-hint: $ARGUMENTS", body)
				c.versions["a"] = version
				h := hostOf(t, c, skill.Options{})
				texts, _ := h.ask(t, []step{load("s:a"), load("s:a")})
				if strings.Contains(strings.Join(texts, ""), argumentsLine) {
					t.Errorf("the model's own loads gave %q", texts)
				}
				note := chosenText(t, choosing(t, h.answer(t), "a", userSays("one")))
				h.session = newSession(t)
				h.choose(t, "a", "two")
				first := chosenText(t, choosing(t, hostOf(t, c, skill.Options{}).answer(t), "a", userSays("two")))
				second := chosenText(t, choosing(t, h.answer(t), "a", userSays("three")))
				for what, text := range map[string]string{"after the model's load": note, "at first": first, "after a choice": second} {
					if got := strings.HasPrefix(text, chosenLine+"\n"+argumentsLine+"\n"); got != want || strings.Contains(text, argumentsLine) != want {
						t.Errorf("%s the choice gave %.400q, want the line about the arguments: %v", what, text, want)
					}
				}
				if !strings.Contains(note, unchanged) || !strings.Contains(second, unchanged) || strings.Contains(first, unchanged) {
					t.Error("the notes and the text aren't where they were meant to be")
				}
			})
		}
	}
}

func TestANoteExplainsTheArgumentsWhenTheSkillCantBeRead(t *testing.T) {
	for name, fail := range map[string]func(c *changing){
		"its source can't open it":   func(c *changing) { c.closed = true },
		"its text can't be read now": func(c *changing) { c.edit("a", "\x00") },
	} {
		for body, want := range map[string]bool{"Write about $ARGUMENTS.": true, "Nothing": false} {
			t.Run(name+" "+body, func(t *testing.T) {
				dir := t.TempDir()
				write(t, dir, map[string]string{"file": ""})
				c := changingSkills("a")
				c.edit("a", body)
				c.versions["a"] = "v1"
				h := hostOf(t, c, skill.Options{Cache: filepath.Join(dir, "file")})
				h.ask(t, []step{load("s:a")})
				fail(c)
				text := chosenText(t, choosing(t, h.answer(t), "a", userSays("go")))
				if !strings.Contains(text, unchanged) || strings.Contains(text, argumentsLine) != want {
					t.Errorf("the choice of %q gave %q, want a note with the line: %v", body, text, want)
				}
			})
		}
	}
}
