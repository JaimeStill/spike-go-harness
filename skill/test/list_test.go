package skill_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/JaimeStill/spike-go-harness/skill"
)

func TestAListingGivesEverySkillAndEachFault(t *testing.T) {
	c := changingSkills("z", "a")
	c.mark("m", modelOnly, "")
	c.mark("p", peopleOnly, "")
	c.files["long/SKILL.md"] = &fstest.MapFile{Data: []byte(header("long", strings.Repeat("é", 1025)))}
	c.files["bad/SKILL.md"] = &fstest.MapFile{Data: []byte("no header")}
	down := changingSkills()
	down.down = true
	l := library(t, skill.Options{}, skill.Named{Name: "s", Source: c}, skill.Named{Name: "down", Source: down},
		skill.Named{Name: "db", Source: listing(listed("a", " Two\nlines. "))})
	got, reports, err := l.List(t.Context())
	want := []skill.Summary{
		{Name: "s:a", Description: "d"}, {Name: "s:long", Description: strings.Repeat("é", 1023) + "…"},
		{Name: "s:m", Description: "d", ModelOnly: true}, {Name: "s:p", Description: "d", PeopleOnly: true},
		{Name: "s:z", Description: "d"}, {Name: "db:a", Description: "Two lines."},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("the list is\n%+v, error %v, want\n%+v", got, err, want)
	}
	if len(reports) != 3 || reports[0].Skill != "bad" || reports[1].Skill != "long" || reports[2].Source != "down" || reports[2].Skill != "" {
		t.Errorf("the reports are %v, want the bad skill, the long description, and the source", reports)
	}
	if a := answer(t, l); !reflect.DeepEqual(fmt.Sprint(a.Reports), fmt.Sprint(reports)) {
		t.Errorf("an answer's reports are %v, want the listing's, %v", a.Reports, reports)
	}
	if len(c.opened) != 0 {
		t.Errorf("the listing opened %q", c.opened)
	}
}

func everythingIn(t *testing.T, dir string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(dir, func(at string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := e.Info()
		found[at] = fmt.Sprint(info.Mode(), info.Size(), info.ModTime())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestAListingLeavesTheCacheAsItWas(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "cache")
	from := skill.Named{Name: "s", Source: skill.FS(tree(withScript()))}
	newLibrary := func() *skill.Library { return library(t, skill.Options{Cache: cache}, from) }
	list := func() {
		if got, _, err := newLibrary().List(t.Context()); err != nil || len(got) != 1 {
			t.Fatalf("the list is %+v, error %v", got, err)
		}
	}
	list()
	if _, err := os.Lstat(cache); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the listing made the cache: %v", err)
	}
	dir := directoryIn(answering(t, newLibrary(), newSession(t), nil, []step{load("s:a")})[0])
	old := time.Now().Add(-40 * day)
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatal(err)
	}
	before := everythingIn(t, cache)
	list()
	if after := everythingIn(t, cache); !reflect.DeepEqual(after, before) {
		t.Errorf("the listing left the cache as\n%v, want\n%v", after, before)
	}
	answer(t, newLibrary())
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("an answer left the copy that the listing had to leave: %v", err)
	}
}

func TestAListingWaitsNoLongerThanAnAnswerDoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		l := library(t, skill.Options{ListWait: 3 * time.Second},
			skill.Named{Name: "stuck", Source: source{list: func(context.Context) ([]skill.Listed, error) {
				<-release
				return nil, nil
			}}},
			skill.Named{Name: "works", Source: listing(listed("a", "d"))})
		start := time.Now()
		got, reports, err := l.List(t.Context())
		if took := time.Since(start); took != 3*time.Second {
			t.Errorf("the listing took %v, want 3s", took)
		}
		if err != nil || len(got) != 1 || got[0].Name != "works:a" {
			t.Errorf("the list is %+v, error %v, want the other source's skill", got, err)
		}
		checkReports(t, reports, fault{"stuck", "", "the source took longer than 3s to list its skills: context deadline exceeded"})
		close(release)
		synctest.Wait()
	})
}

func TestACancelledListingIsTheOneError(t *testing.T) {
	gone := errors.New("the person left")
	ctx, leave := context.WithCancelCause(t.Context())
	leave(gone)
	l := library(t, skill.Options{}, skill.Named{Name: "s", Source: listing(listed("a", "d"))})
	if got, reports, err := l.List(ctx); got != nil || reports != nil || !errors.Is(err, gone) {
		t.Errorf("List = %+v, %v, error %v, want the cause of the cancel alone", got, reports, err)
	}
}

func TestListingsRunBesideAnswers(t *testing.T) {
	l := library(t, skill.Options{}, skill.Named{Name: "s", Source: skill.FS(tree(withScript()))})
	var wg sync.WaitGroup
	for range 8 {
		s := newSession(t)
		wg.Go(func() {
			if got, _, err := l.List(t.Context()); err != nil || len(got) != 1 {
				t.Errorf("the list is %+v, error %v", got, err)
			}
		})
		wg.Go(func() {
			a, err := l.Answer(t.Context(), s, nil)
			if err != nil {
				t.Error(err)
				return
			}
			if _, err := a.Choose(t.Context(), "s:a", userSays("go")); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}
