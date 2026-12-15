package skill

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	defaultListWait = 5 * time.Second
	maxDescription  = 1024
	pinPrefix       = "skill/"
)

// Named is a Source under the name the host gives it.
type Named struct {
	// Name is the first part of the full name of each of the source's skills, source:skill. It follows the
	// rule Agent Plugins has for a plugin's name, https://agent-plugins.org/specification, section 5.5: 1 to
	// 64 letters a to z, digits, hyphens, and periods, with a letter or a digit first and last, and no two
	// hyphens or two periods together. No two sources of a Library share one.
	Name string
	// Vendor names who the source is from, under the same rule. Empty gives none. It is no part of a skill's
	// name, so it tells no two sources apart.
	Vendor string
	// Source is the source. It is required.
	Source Source
}

// Options are a Library's settings.
type Options struct {
	// ListWait is the most time each source has to list its skills for one answer. They all list at once, so
	// it is also the most that listing adds to an answer. Zero is 5 seconds.
	ListWait time.Duration
}

// Library is the sources of a host's skills. A host makes one, whoever its answers are for. Its methods are
// safe for concurrent use.
type Library struct {
	sources  []Named
	listWait time.Duration
}

// Report is a fault that Library.Answer met and went on from. The host decides who reads it.
type Report struct {
	// Source is the Name of the source.
	Source string
	// Skill is the name of the skill's directory as the source gives it, which may be unsafe. Empty says that
	// the source itself failed, so that none of its skills is available to the answer.
	Skill string
	// Err is the fault. For a source it wraps what its List returned, or context.DeadlineExceeded when that
	// took longer than Options.ListWait.
	Err error
}

// Answer is what a host gives the agent of one answer.
type Answer struct {
	// Instructions tell the model which skills it has, for the host to add to the agent's Instructions. Each
	// is on one line of its own, with its full name and its description, cut at 1,024 characters. The sources
	// are in the Library's order, and the skills of each by name. The lines end at 20,000 characters, and the
	// Instructions then count the skills left out, which skill_list shows. They name each source that failed.
	// They are empty when there are no Tools.
	Instructions string
	// Tools are the tools the model uses skills with, for the host to list in the agent's Trusted. The one
	// there is now, skill_list, pages through every skill, as Instructions show them. There are no tools when
	// no source has a skill or failed, and none is loaded on the session's current branch.
	Tools tool.Source
	// Hooks go in the agent's Hooks. Every field is nil for now.
	Hooks hook.Hooks
	// Reports are the faults met, in the order of Instructions. A skill is skipped when its Listed has an Err,
	// its name is unsafe, it has no description, or its source lists another by the same name first. One whose
	// Meta.Name isn't its directory's name, or whose description is longer than 1,024 characters, is reported
	// and kept. Each source that failed has one.
	Reports []Report
}

// New returns the Library of sources for the host program named program. It is an error when program or a
// source's Name or Vendor breaks the rule that Named.Name gives, when two sources have one Name, when a Source
// is nil, or when an option is negative. It reads no source.
func New(program string, sources []Named, opts Options) (*Library, error) {
	if err := checkName(program); err != nil {
		return nil, fmt.Errorf("skill: the program's name: %w", err)
	}
	if opts.ListWait < 0 {
		return nil, fmt.Errorf("skill: ListWait is %v, below zero", opts.ListWait)
	}
	named := map[string]bool{}
	for i, s := range sources {
		if err := checkName(s.Name); err != nil {
			return nil, fmt.Errorf("skill: the name of source %d: %w", i, err)
		}
		if named[s.Name] {
			return nil, fmt.Errorf("skill: two sources are named %q", s.Name)
		}
		named[s.Name] = true
		if s.Vendor != "" {
			if err := checkName(s.Vendor); err != nil {
				return nil, fmt.Errorf("skill: the vendor of source %q: %w", s.Name, err)
			}
		}
		if s.Source == nil {
			return nil, fmt.Errorf("skill: source %q has no Source", s.Name)
		}
	}
	return &Library{sources: slices.Clone(sources), listWait: cmp.Or(opts.ListWait, defaultListWait)}, nil
}

var pluginName = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,62}[a-z0-9])?$`)

func checkName(name string) error {
	if !pluginName.MatchString(name) || strings.Contains(name, "--") || strings.Contains(name, "..") {
		return fmt.Errorf("%q isn't 1 to 64 letters a to z, digits, hyphens, and periods, with a letter or a "+
			"digit first and last, and no two hyphens or periods together", name)
	}
	return nil
}

// Answer lists every source again, all at once, and returns what the answer about to run on s needs, under
// the policy p that its agent has. A host calls it ahead of each agent.Agent.Run, Resume, and Await, with that
// answer's ctx, which the sources get. A source that fails, or that takes longer than Options.ListWait, is in
// the Reports and stops none of the others; a List that goes on after its ctx is done is left to end by
// itself, and what it returns is dropped. The one error is that ctx is done.
func (l *Library) Answer(ctx context.Context, s *session.Session, _ policy.Policy) (*Answer, error) {
	listings := l.list(ctx)
	if ctx.Err() != nil {
		return nil, fmt.Errorf("skill: list the sources: %w", context.Cause(ctx))
	}
	var c catalog
	answer := &Answer{Tools: tool.List{}}
	for i, found := range listings {
		source := l.sources[i].Name
		if found.err != nil {
			c.down = append(c.down, source)
			answer.Reports = append(answer.Reports, Report{Source: source, Err: found.err})
			continue
		}
		answer.Reports = append(answer.Reports, c.add(source, found.skills)...)
	}
	if len(c.skills) == 0 && len(c.down) == 0 && !loaded(s) {
		return answer, nil
	}
	answer.Instructions = c.instructions()
	answer.Tools = tool.List{c.listTool()}
	return answer, nil
}

func loaded(s *session.Session) bool {
	for key := range session.Keyed(s.Branch()) {
		if strings.HasPrefix(key, pinPrefix) {
			return true
		}
	}
	return false
}

type listing struct {
	skills []Listed
	err    error
}

func (l *Library) list(ctx context.Context) []listing {
	ctx, cancel := context.WithTimeout(ctx, l.listWait)
	defer cancel()
	arriving := make([]chan listing, len(l.sources))
	for i, s := range l.sources {
		arriving[i] = make(chan listing, 1)
		go func() {
			skills, err := s.Source.List(ctx)
			arriving[i] <- listing{skills, l.fault(ctx, err)}
		}()
	}
	listings := make([]listing, len(l.sources))
	for i, arrives := range arriving {
		select {
		case listings[i] = <-arrives:
		case <-ctx.Done():
			select {
			case listings[i] = <-arrives:
			default:
				listings[i].err = l.fault(ctx, ctx.Err())
			}
		}
	}
	return listings
}

func (l *Library) fault(ctx context.Context, err error) error {
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return fmt.Errorf("the source took longer than %v to list its skills: %w", l.listWait, ctx.Err())
	}
	return fmt.Errorf("list the source's skills: %w", err)
}

func (c *catalog) add(source string, skills []Listed) []Report {
	var reports []Report
	skills = slices.Clone(skills)
	slices.SortStableFunc(skills, func(a, b Listed) int { return strings.Compare(a.Name, b.Name) })
	kept := ""
	for _, s := range skills {
		report := func(err error) { reports = append(reports, Report{Source: source, Skill: s.Name, Err: err}) }
		description := oneLine(s.Meta.Description)
		if err := unusable(s, description); err != nil {
			report(err)
			continue
		}
		if s.Name == kept {
			report(errors.New("the source lists another skill by this name"))
			continue
		}
		kept = s.Name
		if s.Meta.Name != s.Name {
			report(fmt.Errorf("the skill names itself %q, unlike its directory, %q, which it is known by", s.Meta.Name, s.Name))
		}
		if n := utf8.RuneCountInString(s.Meta.Description); n > maxDescription {
			report(fmt.Errorf("the description has %d characters, more than %d", n, maxDescription))
		}
		c.skills = append(c.skills, known{source: source, name: s.Name, description: cut(description, maxDescription)})
	}
	return reports
}

func unusable(s Listed, description string) error {
	if s.Err != nil {
		return s.Err
	}
	if err := checkSkillName(s.Name); err != nil {
		return err
	}
	if description == "" {
		return errors.New("the skill has no description")
	}
	return nil
}
