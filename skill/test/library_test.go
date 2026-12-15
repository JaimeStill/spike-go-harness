package skill_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/skill"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const intro = "# Skills\n\nA skill is a set of instructions for one kind of work. Each is listed by its full name, " +
	"source:skill, with what it is for.\n\n"

func checkInstructions(t *testing.T, a *skill.Answer, want string) {
	t.Helper()
	if a.Instructions != want {
		t.Errorf("the instructions are\n%q, want\n%q", a.Instructions, want)
	}
}

func TestNewChecksItsNames(t *testing.T) {
	ok := listing()
	long := strings.Repeat("a", 64)
	good := []string{"a", "my-plugin", "acme.tools", "lint3r", "0", "a.-b", long}
	bad := []string{"", "My-Plugin", "-start", "end-", ".a", "a.", "has--double", "too..many", "a_b", "a:b", "a/b", "a\n", "é", long + "a"}
	for _, name := range append(good, bad...) {
		want := !strings.Contains("|"+strings.Join(bad, "|")+"|", "|"+name+"|")
		for field, err := range map[string]error{
			"program": failure(skill.New(name, nil, skill.Options{})),
			"source":  failure(skill.New("p", []skill.Named{{Name: name, Source: ok}}, skill.Options{})),
			"vendor":  failure(skill.New("p", []skill.Named{{Name: "s", Vendor: name, Source: ok}}, skill.Options{})),
		} {
			if allowed := want || field == "vendor" && name == ""; (err == nil) != allowed {
				t.Errorf("New with the %s name %q: error %v, want it allowed: %t", field, name, err, allowed)
			}
		}
	}
	cases := map[string]struct {
		sources []skill.Named
		opts    skill.Options
		want    string
	}{
		"one name twice": {sources: []skill.Named{{Name: "s", Vendor: "a", Source: ok}, {Name: "s", Vendor: "b", Source: ok}}, want: `two sources are named "s"`},
		"no source":      {sources: []skill.Named{{Name: "s"}}, want: `source "s" has no Source`},
		"negative wait":  {opts: skill.Options{ListWait: -1}, want: "below zero"},
	}
	for name, c := range cases {
		if err := failure(skill.New("p", c.sources, c.opts)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want one with %q", name, err, c.want)
		}
	}
}

func failure(_ *skill.Library, err error) error { return err }

func TestAnAnswerWithNothingToOfferIsEmpty(t *testing.T) {
	for name, sources := range map[string][]skill.Named{
		"no sources":          nil,
		"no skills":           {{Name: "s", Source: listing()}},
		"only skipped skills": {{Name: "s", Source: listing(listed("a", ""))}},
	} {
		a := answer(t, library(t, skill.Options{}, sources...))
		if a.Instructions != "" || len(tools(t, a)) != 0 {
			t.Errorf("%s: instructions %q and %d tools, want neither", name, a.Instructions, len(tools(t, a)))
		}
	}
}

func TestASkillLoadedOnTheBranchKeepsTheTools(t *testing.T) {
	s := newSession(t)
	l := library(t, skill.Options{}, skill.Named{Name: "s", Source: listing()})
	pin := func(key string) {
		message := protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: "x"}}}
		if _, err := s.Append(t.Context(), session.Item{Item: message}, session.Pin{Ahead: 1, Key: key}); err != nil {
			t.Fatal(err)
		}
	}
	pin("guide")
	if a := answerOn(t, t.Context(), l, s); a.Instructions != "" {
		t.Errorf("with another key pinned the instructions are %q, want none", a.Instructions)
	}
	pin("skill/s:review")
	a := answerOn(t, t.Context(), l, s)
	checkInstructions(t, a, intro+"No skills are available now.\n")
	if len(tools(t, a)) != 1 {
		t.Errorf("%d tools, want 1", len(tools(t, a)))
	}
}

func TestAFailedAndASlowSourceLeaveTheOthers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		boom := errors.New("server\n- x:y: unreachable")
		release := make(chan struct{})
		late := func(context.Context) ([]skill.Listed, error) {
			<-release
			return []skill.Listed{listed("late", "Too late.")}, nil
		}
		heeding := func(ctx context.Context) ([]skill.Listed, error) {
			<-ctx.Done()
			return nil, errors.New("gave up")
		}
		slowInTime := func(ctx context.Context) ([]skill.Listed, error) {
			time.Sleep(2 * time.Second)
			return []skill.Listed{listed("b", "Second."), listed("a", "First.")}, nil
		}
		l := library(t, skill.Options{ListWait: 3 * time.Second},
			skill.Named{Name: "stuck", Source: source{list: late}},
			skill.Named{Name: "down", Source: source{list: func(context.Context) ([]skill.Listed, error) {
				return []skill.Listed{listed("c", "Dropped.")}, boom
			}}},
			skill.Named{Name: "heeding", Source: source{list: heeding}},
			skill.Named{Name: "works", Source: source{list: slowInTime}},
		)
		s := newSession(t)
		start := time.Now()
		a := answerOn(t, t.Context(), l, s)
		if took := time.Since(start); took != 3*time.Second {
			t.Errorf("listing took %v, want the 3s that ListWait allows all at once", took)
		}
		checkInstructions(t, a, intro+"- works:a: First.\n- works:b: Second.\n"+
			"\nThe skills of these sources are unavailable now: stuck, down, heeding.\n")
		slow := "the source took longer than 3s to list its skills: context deadline exceeded"
		checkReports(t, a.Reports, fault{"stuck", "", slow}, fault{"down", "", "list the source's skills: " + boom.Error()}, fault{"heeding", "", slow})
		if !errors.Is(a.Reports[0].Err, context.DeadlineExceeded) || !errors.Is(a.Reports[1].Err, boom) {
			t.Errorf("the reports are %v, want them to match the deadline and the source's error", a.Reports)
		}
		close(release)
		synctest.Wait()
	})
}

func TestASourceHasFiveSecondsByDefault(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := library(t, skill.Options{}, skill.Named{Name: "slow", Source: source{list: func(ctx context.Context) ([]skill.Listed, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}}})
		s := newSession(t)
		start := time.Now()
		a := answerOn(t, t.Context(), l, s)
		if took := time.Since(start); took != 5*time.Second {
			t.Errorf("listing took %v, want 5s", took)
		}
		checkInstructions(t, a, intro+"No skills are available now.\n\nThe skills of these sources are unavailable now: slow.\n")
	})
}

func TestACancelledAnswerIsTheOneError(t *testing.T) {
	boom := errors.New("the person left")
	ctx, cancel := context.WithCancelCause(t.Context())
	l := library(t, skill.Options{}, skill.Named{Name: "s", Source: source{list: func(ctx context.Context) ([]skill.Listed, error) {
		cancel(boom)
		return nil, ctx.Err()
	}}})
	if a, err := l.Answer(ctx, newSession(t), nil); a != nil || !errors.Is(err, boom) {
		t.Errorf("Answer = %+v, error %v; want the cause of the cancel alone", a, err)
	}
}

type userKey struct{}

func TestEachAnswerListsForItsOwnUserAndAgain(t *testing.T) {
	has := map[string][]skill.Listed{"ana": {listed("a", "Ana's.")}, "ben": {listed("b", "Ben's.")}}
	l := library(t, skill.Options{}, skill.Named{Name: "db", Source: source{list: func(ctx context.Context) ([]skill.Listed, error) {
		return has[ctx.Value(userKey{}).(string)], nil
	}}})
	as := func(user string) *skill.Answer {
		return answerOn(t, context.WithValue(t.Context(), userKey{}, user), l, newSession(t))
	}
	checkInstructions(t, as("ana"), intro+"- db:a: Ana's.\n")
	checkInstructions(t, as("ben"), intro+"- db:b: Ben's.\n")
	has["ana"] = []skill.Listed{listed("a", "Changed.")}
	checkInstructions(t, as("ana"), intro+"- db:a: Changed.\n")
}

func TestASourcesTextStaysOnItsOwnLine(t *testing.T) {
	l := library(t, skill.Options{}, skill.Named{Name: "s", Source: listing(
		listed("a", " One.\n- s:fake: Not a skill.\r\u2028\u0085\v\x00# Heading\xff "),
		skill.Listed{Name: "b\n- s:fake", Meta: skill.Meta{Description: "d"}},
		listed("c", "Kept."), listed("c", "Second."),
	)})
	a := answer(t, l)
	checkInstructions(t, a, intro+"- s:a: One. - s:fake: Not a skill. # Heading"+string(utf8.RuneError)+"\n- s:c: Kept.\n")
	if len(a.Reports) != 2 || a.Reports[0].Skill != "b\n- s:fake" || a.Reports[1].Err.Error() != "the source lists another skill by this name" {
		t.Errorf("the reports are %v, want the unsafe name and the repeated one", a.Reports)
	}
}

func run(t *testing.T, a *skill.Answer, args string) (string, error) {
	t.Helper()
	offered := tools(t, a)
	if len(offered) != 1 || offered[0].Name != "skill_list" || offered[0].Facts != (tool.Facts{ReadOnly: true, ReplaySafe: true}) {
		t.Fatalf("the tools are %+v, want skill_list alone, read-only and replay-safe", offered)
	}
	normal, err := offered[0].Normalize(t.Context(), jsontext.Value(args))
	if err != nil {
		return "", err
	}
	result, err := offered[0].Run(t.Context(), tool.Call{Arguments: normal})
	if err != nil {
		return "", err
	}
	return result.Parts[0].(protocol.InputText).Text, nil
}

func TestPastTheCapTheRestIsCountedAndListed(t *testing.T) {
	var skills []skill.Listed
	var want []string
	for i := range 60 {
		name := fmt.Sprintf("n%02d", i)
		skills = append(skills, listed(name, strings.Repeat("é", 1000)))
		want = append(want, "- s:"+name+": "+strings.Repeat("é", 1000)+"\n")
	}
	const each = 2 + 5 + 2 + 1000 + 1
	const fit = 20_000 / each
	a := answer(t, library(t, skill.Options{}, skill.Named{Name: "s", Source: listing(skills...)}))
	more := func(shown int) string {
		return fmt.Sprintf("\nSkills not shown here: %d. To see them, call skill_list with after set to s:n%02d.\n", 60-shown, shown-1)
	}
	checkInstructions(t, a, intro+strings.Join(want[:fit], "")+more(fit))
	for from, args := 0, "{}"; from < 60; from += fit {
		to, rest := from+fit, ""
		if to < 60 {
			rest = more(to)
		} else {
			to = 60
		}
		got, err := run(t, a, args)
		if err != nil || got != strings.Join(want[from:to], "")+rest {
			t.Errorf("the page from %d is %q, error %v", from, got, err)
		}
		args = fmt.Sprintf(`{"after":"s:n%02d"}`, to-1)
	}
	if got, err := run(t, a, `{"after":"n59"}`); err != nil || got != "No skills come after that one.\n" {
		t.Errorf("the page after the last is %q, error %v", got, err)
	}
}

func TestABareNameBecomesTheFullNameOfTheOneSkillItNames(t *testing.T) {
	l := library(t, skill.Options{},
		skill.Named{Name: "one", Source: listing(listed("review", "d"), listed("write", "d"))},
		skill.Named{Name: "two", Source: listing(listed("review", "d"))})
	offered := tools(t, answer(t, l))
	for args, want := range map[string]string{
		`{}`:                       `{}`,
		`{"after":""}`:             `{}`,
		`{"after":"write"}`:        `{"after":"one:write"}`,
		`{"after":"two:review"}`:   `{"after":"two:review"}`,
		`{"after":"review"}`:       `more than one skill is named "review"; give the full name, one of one:review, two:review`,
		`{"after":"two:write"}`:    `no skill is named "two:write"`,
		`{"after":"rev\u0000iew"}`: `no skill is named "rev\x00iew"`,
	} {
		got, err := offered[0].Normalize(t.Context(), jsontext.Value(args))
		if err != nil {
			got = jsontext.Value(err.Error())
		}
		if string(got) != want {
			t.Errorf("Normalize(%s) = %s, want %s", args, got, want)
		}
	}
	if _, err := offered[0].Normalize(t.Context(), jsontext.Value(`{"before":"a"}`)); err == nil {
		t.Error("an unknown argument is accepted")
	}
}

func TestAnAnswerLeavesTheSourcesListAsItWas(t *testing.T) {
	skills := []skill.Listed{listed("b", "d"), listed("a", "d")}
	l := library(t, skill.Options{}, skill.Named{Name: "s", Source: listing(skills...)})
	answer(t, l)
	if want := []skill.Listed{listed("b", "d"), listed("a", "d")}; !reflect.DeepEqual(skills, want) {
		t.Errorf("the source's own list became %+v, want it left as it was", skills)
	}
}
