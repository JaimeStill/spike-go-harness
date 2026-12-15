package skill

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/policy"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	defaultListWait  = 5 * time.Second
	defaultFetchWait = time.Minute
	maxDescription   = 1024
	maxCompatibility = 500
	pinPrefix        = "skill/"
)

// Named is a Source under the name the host gives it.
type Named struct {
	// Name is the first part of the full name of each of the source's skills, source:skill. It follows the
	// rule Agent Plugins has for a plugin's name, https://agent-plugins.org/specification, section 5.5: 1 to
	// 64 letters a to z, digits, hyphens, and periods, with a letter or a digit first and last, and no two
	// hyphens or two periods together. No two sources of a Library share one.
	Name string
	// Vendor names who the source is from, under the same rule. Empty gives none. It is no part of a skill's
	// name, so it tells no two sources apart. It names a directory of Options.Cache.
	Vendor string
	// Source is the source. It is required.
	Source Source
}

// Options are a Library's settings.
type Options struct {
	// Cache is the directory that holds the copies of skills that aren't on disk, as Answer.Tools describes. It
	// is absolute, and for these copies alone. It is made when the first one is, with those above it that are
	// missing. Empty is skills in a directory named for the program, in what os.UserCacheDir returns.
	//
	// The directory must belong to the current user and be writable by no one else, or no copy is made or used,
	// since a copy's scripts run as that user. The host sees to it that no one else can replace the directories
	// above it. On a system without Unix's owners and modes neither is checked: there the host must name a
	// directory that only the user can write to, and with none named no copy is made.
	//
	// The tools that run scripts must be able to read it and not write it, which is how the toolkit module's
	// default permissions leave it. So a host never puts it, or a directory above it, in a Write place of those
	// permissions, nor in a session's space: a command could then change the scripts that a later one runs. A
	// command can also read every skill there, so a host never shares one between users who may not see the same
	// skills, and gives each a directory of their own.
	Cache string
	// FetchWait is the most time for each step of getting a skill that isn't on disk: reading it through for its
	// files and its version, copying it, and reading a file of one that has no copy. It is also the most time
	// for reading a loaded skill through, on disk or not, to see whether it changed, as Answer.Hooks describes.
	// Zero is 1 minute.
	FetchWait time.Duration
	// Report, when it isn't nil, is called with each fault met once Answer.Reports is made: one that keeps a
	// skill from being copied, and one that keeps Answer.Hooks from telling whether a loaded skill changed, or
	// from loading it again. The ctx is the tool call's, the hook's, or Answer.Choose's. It is called during
	// that call, perhaps by several at once.
	Report func(ctx context.Context, r Report)
	// ListWait is the most time each source has to list its skills for one answer, or for one Library.List. They
	// all list at once, so it is also the most that listing adds to an answer. A source that failed has as long
	// again at each call that tries it once more, as Answer.Tools describes. Zero is 5 seconds.
	ListWait time.Duration
}

// Library is the sources of a host's skills. A host makes one, whoever its answers are for. Its methods are
// safe for concurrent use.
type Library struct {
	sources   []Named
	listWait  time.Duration
	fetchWait time.Duration
	report    func(context.Context, Report)
	cache     *cache
	digests   sync.Map
}

// Report is a fault that Library.Answer, its tools, its hook, or Library.List met and went on from. The host
// decides who reads it.
type Report struct {
	// Source is the Name of the source.
	Source string
	// Skill is the name of the skill's directory as the source gives it, which may be unsafe. Empty says that
	// the source itself failed, so that none of its skills is available.
	Skill string
	// Err is the fault. For a source it wraps what its List returned, or context.DeadlineExceeded when that
	// took longer than Options.ListWait. One that Options.Report gets is why the skill has no copy, or why it
	// wasn't loaded again.
	Err error
}

// Answer is what a host gives the agent of one answer. Library.Answer makes it.
type Answer struct {
	// Instructions tell the model which skills it has, and when and how to load one, for the host to add to the
	// agent's Instructions. Each skill is on one line of its own, with its full name and its description, cut at 1,024
	// characters. The sources are in the Library's order, and the skills of each by name. The lines end at
	// 20,000 characters, and the Instructions then count the skills left out, which skill_list shows. They name
	// each source that failed. A skill whose Meta.PeopleOnly is set is neither named nor counted. They are empty
	// when there are no Tools.
	Instructions string
	// Tools are the tools the model uses skills with. The host lists them in the agent's Trusted: from its
	// Untrusted no load is pinned, so none of a skill's files can be read, and the policy isn't told what the
	// tools declare. They go with this Answer's session alone, and there are none when no source has a skill or
	// failed, and none is loaded on the session's current branch. Skills that are all for people only still bring
	// the tools, since the model reads the one a person chooses.
	//
	// skill_list pages through every skill, as Instructions show them.
	//
	// A skill whose Meta.PeopleOnly is set is loaded and read as any other while a pin of it is in force on the
	// branch, which Answer.Choose gives it, or a load from before it had the mark. Otherwise each tool answers for
	// its name as it does for one that no skill has. It doesn't make a bare name ambiguous that a skill in the
	// Instructions has: the name is then that skill's.
	//
	// skill_load returns a skill's text after its frontmatter, up to 20,000 characters cut at a line, then how
	// many lines are left, their headings, and the skill_read call that reads on. After those it gives the
	// skill's compatibility, its directory or that it has none to run scripts in, its scripts, and its other
	// files. What is the file's and what is the tool's is told apart by two marker lines that the file's text
	// doesn't hold. The output is pinned with the key "skill/" and the skill's full name, and its version. While
	// that pin is in force on the branch, loading the same version again returns a short note with no pin, which
	// lists the scripts again.
	//
	// A script is a file that has an execute bit or starts with #!, so in a copy it is one that starts with #!.
	// Each is listed by its absolute path, on one line, as a shell takes it: quoted where the path needs it, and
	// as $'...', which bash reads and some shells don't, where it has a character that can't be printed. One with
	// no execute bit is marked as needing its interpreter. The model is told to run a script by that path rather
	// than read it and retype it. The list ends at 4,000 characters, or 1,000 in the note, and then counts the
	// scripts left out. Where a skill has no directory its scripts are among its other files.
	//
	// skill_read returns a page of a text file of a skill whose pin is in force, by line, with the line numbers
	// of the file itself, as skill_load's are. It goes on within a line too long for one page, by the column to
	// start at. It reads a skill on disk as it is now, and any other at the version that was loaded: from its
	// copy, or else from its source while that still has the version. After that the model is told to load the
	// skill again.
	//
	// A skill whose Listed has a Dir runs there. Any other is copied whole when it is first loaded, into
	// Options.Cache, under its source's Vendor, or _ with none, its source's Name, its own name, and the SHA-256
	// that Listed.Version describes. Each file that starts with #! can be executed. Every call that uses a copy
	// checks it against that SHA-256, and replaces one that has changed. Loading a version that this process has
	// copied doesn't read the source again. With no copy the skill still loads, and is read from its source: the
	// model is told that its scripts can't be run, and Options.Report why.
	//
	// The "name" of both is their permission key, and a policy sees the skill's full name there, source:skill,
	// whatever the model wrote. A name of a source that failed has the source list its skills again, within
	// Options.ListWait, and the skills it then gives join the answer's, but a loaded skill that has a copy is
	// read from it without asking. A skill that its source doesn't list can be neither loaded nor read, even one
	// loaded before.
	Tools tool.Source
	// Hooks go in the agent's Hooks, for this Answer's session alone, and every field is nil when there are no
	// Tools. Its BeforeModel loads each loaded skill that changed again, ahead of the answer's first model call
	// and no other, and only when a person's message came since the last reply: the branch holds, after its last
	// session.Response, a message of the user role whose session.Item has Input, as each of agent.Answer.Input
	// does. The message may be from an answer that failed or whose process died before the model replied. An
	// answer that goes on after a stop, an approval, or a crash with no new message keeps the skills it has, as
	// one that a background task wakes does. The items of tasks and of other hooks, a handoff's, and a
	// session.Checkpoint's summary are no person's message, whatever their role. Neither is one that a hook adds
	// for the host, such as a message sent as an answer ran, and the next answer's input brings the change. What
	// the host itself gives as a user message of agent.Answer.Input counts, whoever wrote it.
	//
	// The skills checked are those whose pins are in force on the branch and that their sources list in this
	// Answer. A skill of a source that failed, and one that its source no longer lists, keeps its text as it is,
	// and is judged again by the next Answer that finds it listed. A Listed.Version that differs from the pin's
	// says that a skill changed, and one that equals it that it didn't, with nothing read. A skill with no
	// Listed.Version is read through once, within Options.FetchWait. One whose pin in force is of the version that
	// Choose found isn't checked. They are all checked at once. The time is the most that any one takes: that
	// check, and for a changed skill the steps of a load. A fault or a wait that runs out leaves the loaded text
	// in force, and Options.Report is told. Whether a skill's copy is still there isn't checked, since the next
	// call that needs the copy makes it again.
	//
	// The policy is asked about each skill_load before its skill is read, unless its version says that the skill
	// didn't change. One that it denies isn't loaded again, and one that it asks about is, with no one asked. The
	// policy's error ends the answer.
	//
	// The changed skills are stored in one append, in the order of Library.List: a call of skill_load for each,
	// with an id that starts with "reload_", then their outputs, each what skill_load returns after a line that
	// says it replaces the skill's earlier text. Each has skill_load's pin, which takes the place of the earlier
	// one. No session.ToolStart is stored.
	//
	// The agent compacts the context ahead of this hook, so a compaction of the same model call still keeps the
	// earlier text, and the model is sent both until a later compaction, which clears or summarizes the earlier
	// one. What the reload adds counts toward the context's limit only from the next model call. The hook adds no
	// media, so it may go before or after the media module's among the agent's Hooks.
	Hooks hook.Hooks
	// Reports are the faults met, in the order of Library.List. A skill is skipped when its Listed has an Err,
	// its name is unsafe, it has no description, or its source lists another by the same name first. One whose
	// Meta.Name isn't its directory's name, or whose description is longer than 1,024 characters, is reported
	// and kept. Each source that failed has one.
	Reports []Report

	answering *answering
}

// New returns the Library of sources for the host program named program. It is an error when program or a
// source's Name or Vendor breaks the rule that Named.Name gives, when two sources have one Name, when a Source
// is nil, when a time is negative, or when Options.Cache isn't absolute. It reads no source and no directory.
func New(program string, sources []Named, opts Options) (*Library, error) {
	if err := checkName(program); err != nil {
		return nil, fmt.Errorf("skill: the program's name: %w", err)
	}
	if opts.ListWait < 0 {
		return nil, fmt.Errorf("skill: ListWait is %v, below zero", opts.ListWait)
	}
	if opts.FetchWait < 0 {
		return nil, fmt.Errorf("skill: FetchWait is %v, below zero", opts.FetchWait)
	}
	copies, err := newCache(program, opts.Cache)
	if err != nil {
		return nil, err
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
	return &Library{
		sources: slices.Clone(sources), listWait: cmp.Or(opts.ListWait, defaultListWait),
		fetchWait: cmp.Or(opts.FetchWait, defaultFetchWait), report: opts.Report, cache: copies,
	}, nil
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
//
// It marks the copies of the skills loaded on the branch of s as used, and at most once a day removes those
// that no answer has used for 30 days.
func (l *Library) Answer(ctx context.Context, s *session.Session, p policy.Policy) (*Answer, error) {
	l.refresh(s)
	l.cache.sweep(ctx)
	listings := l.list(ctx, l.sources)
	if ctx.Err() != nil {
		return nil, fmt.Errorf("skill: list the sources: %w", context.Cause(ctx))
	}
	c, reports := l.catalog(listings)
	a := &answering{library: l, session: s, policy: p, listings: listings, catalog: c, choices: map[string]string{}}
	if len(c.skills) == 0 && len(c.down) == 0 && !loaded(s) {
		return &Answer{Tools: tool.List{}, Reports: reports, answering: a}, nil
	}
	return &Answer{
		Instructions: c.listed().instructions(),
		Tools:        tool.List{a.listTool(), a.loadTool(), a.readTool()},
		Hooks:        hook.Hooks{BeforeModel: a.reload},
		Reports:      reports,
		answering:    a,
	}, nil
}

// Summary is one skill as Library.List gives it.
type Summary struct {
	// Name is the skill's full name, source:skill.
	Name string
	// Description is the skill's description on one line, cut at 1,024 characters, as Answer.Instructions has it.
	Description string
	// PeopleOnly and ModelOnly are those of the skill's Meta.
	PeopleOnly, ModelOnly bool
}

// List lists every source again, as Answer does and with the same wait, and returns every skill, whoever may run
// it, the sources in the Library's order and the skills of each by name, and the faults that Answer.Reports would
// have. It is for a host to show people. It takes no session and asks no policy, so a skill that the policy would
// deny is listed. It opens no skill, and neither reads nor changes Options.Cache. The one error is that ctx is
// done.
func (l *Library) List(ctx context.Context) ([]Summary, []Report, error) {
	listings := l.list(ctx, l.sources)
	if ctx.Err() != nil {
		return nil, nil, fmt.Errorf("skill: list the sources: %w", context.Cause(ctx))
	}
	c, reports := l.catalog(listings)
	var skills []Summary
	for _, k := range c.skills {
		skills = append(skills, Summary{Name: k.full(), Description: k.description, PeopleOnly: k.peopleOnly, ModelOnly: k.modelOnly})
	}
	return skills, reports, nil
}

func (l *Library) catalog(listings []listing) (catalog, []Report) {
	var c catalog
	var reports []Report
	for i, found := range listings {
		source := l.sources[i].Name
		if found.err != nil {
			c.down = append(c.down, source)
			reports = append(reports, Report{Source: source, Err: found.err})
			continue
		}
		reports = append(reports, c.add(l.sources[i], found.skills)...)
	}
	return c, reports
}

func (l *Library) source(name string) Source {
	return l.sources[slices.IndexFunc(l.sources, func(s Named) bool { return s.Name == name })].Source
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

func (l *Library) list(ctx context.Context, sources []Named) []listing {
	ctx, cancel := context.WithTimeout(ctx, l.listWait)
	defer cancel()
	arriving := make([]chan listing, len(sources))
	for i, s := range sources {
		arriving[i] = make(chan listing, 1)
		go func() {
			skills, err := s.Source.List(ctx)
			arriving[i] <- listing{skills, l.fault(ctx, err)}
		}()
	}
	listings := make([]listing, len(sources))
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

func (c *catalog) add(from Named, skills []Listed) []Report {
	var reports []Report
	skills = slices.Clone(skills)
	slices.SortStableFunc(skills, func(a, b Listed) int { return strings.Compare(a.Name, b.Name) })
	kept := ""
	for _, s := range skills {
		report := func(err error) { reports = append(reports, Report{Source: from.Name, Skill: s.Name, Err: err}) }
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
		c.skills = append(c.skills, known{
			vendor: from.Vendor, source: from.Name, name: s.Name, description: cut(description, maxDescription),
			compatibility: cut(oneLine(s.Meta.Compatibility), maxCompatibility), version: s.Version, dir: s.Dir,
			peopleOnly: s.Meta.PeopleOnly, modelOnly: s.Meta.ModelOnly,
		})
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
	if !utf8.ValidString(s.Version) {
		return fmt.Errorf("the skill's version, %q, isn't valid UTF-8", s.Version)
	}
	return nil
}
