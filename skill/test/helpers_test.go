package skill_test

import (
	"context"
	"encoding/json/jsontext"
	"io/fs"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/skill"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/tool"
)

type source struct {
	list  func(ctx context.Context) ([]skill.Listed, error)
	files fs.FS
}

func (s source) List(ctx context.Context) ([]skill.Listed, error) { return s.list(ctx) }

func (s source) Open(_ context.Context, name string) (fs.FS, error) { return fs.Sub(s.files, name) }

func listing(skills ...skill.Listed) source {
	return source{list: func(context.Context) ([]skill.Listed, error) { return skills, nil }}
}

func listed(name, description string) skill.Listed {
	return skill.Listed{Name: name, Meta: skill.Meta{Name: name, Description: description}}
}

func tree(files map[string]string) fstest.MapFS {
	m := fstest.MapFS{}
	for name, text := range files {
		m[name] = &fstest.MapFile{Data: []byte(text)}
	}
	return m
}

func library(t *testing.T, opts skill.Options, sources ...skill.Named) *skill.Library {
	t.Helper()
	if opts.Cache == "" {
		opts.Cache = filepath.Join(t.TempDir(), "cache")
	}
	l, err := skill.New("harness", sources, opts)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func newSession(t *testing.T) *session.Session {
	t.Helper()
	s, err := session.Sessions{Streams: &memory.Streams{}, ScratchDir: t.TempDir()}.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func answer(t *testing.T, l *skill.Library) *skill.Answer {
	t.Helper()
	return answerOn(t, t.Context(), l, newSession(t))
}

func answerOn(t *testing.T, ctx context.Context, l *skill.Library, s *session.Session) *skill.Answer {
	t.Helper()
	a, err := l.Answer(ctx, s, nil)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func tools(t *testing.T, a *skill.Answer) []tool.Tool {
	t.Helper()
	offered, err := a.Tools.Tools(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return offered
}

func use(t *testing.T, a *skill.Answer, name, args string) (tool.Result, error) {
	t.Helper()
	offered := tools(t, a)
	i := slices.IndexFunc(offered, func(o tool.Tool) bool { return o.Name == name })
	if i < 0 {
		t.Fatalf("there is no tool %s", name)
	}
	normal, err := offered[i].Normalize(t.Context(), jsontext.Value(args))
	if err != nil {
		return tool.Result{}, err
	}
	return offered[i].Run(t.Context(), tool.Call{Arguments: normal})
}

type fault struct {
	source, skill, err string
}

func checkReports(t *testing.T, got []skill.Report, want ...fault) {
	t.Helper()
	var faults []fault
	for _, r := range got {
		faults = append(faults, fault{r.Source, r.Skill, r.Err.Error()})
	}
	if !reflect.DeepEqual(faults, want) {
		t.Errorf("the reports are\n%+v, want\n%+v", faults, want)
	}
}
