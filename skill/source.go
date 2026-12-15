package skill

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/JaimeStill/spike-go-harness/skill/frontmatter"
)

const skillFile = "SKILL.md"

// Source is where skills come from. The host vouches for what it gives. Its methods are called from more than
// one goroutine at once.
type Source interface {
	// List returns the skills there are now, in any order. Its ctx is the answer's or Library.List's, with the
	// limit of Options.ListWait, so a source can list by what the host put there, such as the user. An error says that
	// the source can't be read now, and what it returns with one is ignored. One skill's fault is its
	// Listed.Err instead.
	List(ctx context.Context) ([]Listed, error)
	// Open returns the files of the skill that List names name, with its skill file at the top. Its ctx comes
	// from the answer's too, and ends with the tool call that opened them, after which reads of the files fail.
	// The source sees to it that no link among them leads out of the skill. The model is sent the text of its
	// error, and of an error in reading a file.
	Open(ctx context.Context, name string) (fs.FS, error)
}

// Listed is one skill as a Source lists it.
type Listed struct {
	// Name is the name of the skill's directory, which the skill is known by: 1 to 64 letters a to z in either
	// case, digits, hyphens, underscores, and periods, with a letter or a digit first and no period last. One
	// with any other name is unsafe, and is skipped.
	Name string
	// Meta is its frontmatter.
	Meta Meta
	// Version says which version of the skill this is, in any form the source likes, and changes with any of
	// its files. It is the same for every user, and valid UTF-8. Empty gives none, and the version is then a
	// SHA-256 over the path and the contents of each of the skill's regular files, which reads them all. A link
	// to a file in the skill counts as a file, with the contents it leads to. Left out are a link to a
	// directory, whose files count where they are, a link that leads nowhere or out of the skill, an empty
	// directory, and every file's mode.
	Version string
	// Dir is the real path of the skill's directory, absolute and with no link in it, when it is on disk.
	// Empty says that it isn't.
	Dir string
	// Err says why the skill can't be used, such as frontmatter that can't be read. The skill is then skipped.
	Err error
}

// Meta is a skill's frontmatter, as https://agentskills.io/specification describes each field, with two marks
// that the specification doesn't have, disable-model-invocation and user-invocable. Any other field is ignored.
// FS and Dir give a skill where either mark's value is neither true nor false a Listed.Err.
type Meta struct {
	// Name is the name the skill gives itself, which should be its directory's.
	Name string
	// Description says what the skill does and when to use it. A skill without one is skipped.
	Description string
	// License names the skill's license, or the file that holds it.
	License string
	// Compatibility says what the skill needs around it, such as a program or the network.
	Compatibility string
	// AllowedTools is the tools that the skill asks to use unasked, separated by spaces, however the
	// frontmatter lists them. It grants nothing: the policy decides each call as it does any other.
	AllowedTools string
	// Metadata is what else the skill says of itself. A value in the frontmatter that isn't a single one, such
	// as a list, is left out.
	Metadata map[string]string
	// PeopleOnly says that only a person may run the skill, which disable-model-invocation: true says in the
	// frontmatter. Answer.Tools says what the model is then told. It is no secret from a tool that can read the
	// skill's files where they are, or Options.Cache.
	PeopleOnly bool
	// ModelOnly says that only the model may run the skill, which user-invocable: false says in the frontmatter.
	// Answer.Choose then refuses it. With PeopleOnly too, nobody may run the skill.
	ModelOnly bool
}

// FS returns the Source of the skills in fsys, such as an embedded tree that fs.Sub cut to the directory that
// holds them. Each directory at its top is a skill when it holds the skill file that
// https://agentskills.io/specification requires, by that exact name, and whatever else is there is ignored. It
// gives no Version and no Dir. It follows a link wherever fsys does, so a directory on disk is for Dir to open,
// not os.DirFS. Once its ctx is done it starts no read, and one that fsys is making goes on.
func FS(fsys fs.FS) Source {
	return tree{fsys: fsys}
}

// Dir returns the Source of the skills in the directory at path on disk, as FS finds them, each with its Dir.
// A link to a directory counts as one, so a skill may be elsewhere, but none of a skill's files is read through
// a link that leaves the skill's own directory. What Open returns holds the directory open until its ctx is
// done. An error in reading path names it, and that of a path that isn't there matches fs.ErrNotExist.
func Dir(path string) Source {
	return tree{fsys: os.DirFS(path), path: path}
}

type tree struct {
	fsys fs.FS
	path string
}

func (t tree) List(ctx context.Context) ([]Listed, error) {
	entries, err := fs.ReadDir(t.fsys, ".")
	if err != nil && t.path != "" {
		err = fmt.Errorf("%s: %w", t.path, err)
	}
	if err != nil {
		return nil, err
	}
	var found []Listed
	for _, e := range entries {
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		if e.Type().IsRegular() {
			continue
		}
		listed, err := t.read(ctx, e.Name())
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		listed.Name, listed.Err = e.Name(), err
		found = append(found, listed)
	}
	return found, nil
}

func (t tree) read(ctx context.Context, name string) (Listed, error) {
	info, err := fs.Stat(t.fsys, name)
	if err != nil {
		return Listed{}, err
	}
	if !info.IsDir() {
		return Listed{}, fs.ErrNotExist
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	files, err := t.files(ctx, name)
	if err != nil {
		return Listed{}, err
	}
	meta, err := readMeta(files)
	if err != nil || t.path == "" {
		return Listed{Meta: meta}, err
	}
	dir, err := filepath.EvalSymlinks(filepath.Join(t.path, name))
	if err != nil {
		return Listed{}, err
	}
	dir, err = filepath.Abs(dir)
	return Listed{Meta: meta, Dir: dir}, err
}

func (t tree) Open(ctx context.Context, name string) (fs.FS, error) {
	if err := checkSkillName(name); err != nil {
		return nil, err
	}
	info, err := fs.Stat(t.fsys, name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, &fs.PathError{Op: "open", Path: name, Err: errors.New("not a directory")}
	}
	return t.files(ctx, name)
}

func (t tree) files(ctx context.Context, name string) (fs.FS, error) {
	if t.path == "" {
		files, err := fs.Sub(t.fsys, name)
		return bounded{ctx, files}, err
	}
	root, err := os.OpenRoot(filepath.Join(t.path, name))
	if err != nil {
		return nil, err
	}
	context.AfterFunc(ctx, func() { _ = root.Close() })
	return bounded{ctx, root.FS()}, nil
}

type bounded struct {
	ctx   context.Context
	files fs.FS
}

func (b bounded) Open(name string) (fs.File, error) {
	if b.ctx.Err() != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: context.Cause(b.ctx)}
	}
	f, err := b.files.Open(name)
	if err != nil {
		return nil, err
	}
	return boundedFile{f, b.ctx, name}, nil
}

func (b bounded) Stat(name string) (fs.FileInfo, error) {
	if b.ctx.Err() != nil {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: context.Cause(b.ctx)}
	}
	return fs.Stat(b.files, name)
}

type boundedFile struct {
	fs.File
	ctx  context.Context
	name string
}

func (f boundedFile) Read(p []byte) (int, error) {
	if f.ctx.Err() != nil {
		return 0, &fs.PathError{Op: "read", Path: f.name, Err: context.Cause(f.ctx)}
	}
	return f.File.Read(p)
}

func (f boundedFile) ReadDir(n int) ([]fs.DirEntry, error) {
	if f.ctx.Err() != nil {
		return nil, &fs.PathError{Op: "readdir", Path: f.name, Err: context.Cause(f.ctx)}
	}
	dir, ok := f.File.(fs.ReadDirFile)
	if !ok {
		return nil, &fs.PathError{Op: "readdir", Path: f.name, Err: errors.New("not a directory")}
	}
	return dir.ReadDir(n)
}

var safeName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]{0,62}[A-Za-z0-9_-])?$`)

func checkSkillName(name string) error {
	if !safeName.MatchString(name) {
		return fmt.Errorf("the directory name %q is unsafe: want 1 to 64 letters a to z, digits, hyphens, "+
			"underscores, and periods, with a letter or a digit first and no period last", name)
	}
	return nil
}

func readMeta(files fs.FS) (Meta, error) {
	info, err := fs.Stat(files, skillFile)
	if err != nil {
		return Meta{}, err
	}
	if !info.Mode().IsRegular() {
		return Meta{}, fmt.Errorf("%s isn't a regular file", skillFile)
	}
	f, err := files.Open(skillFile)
	if err != nil {
		return Meta{}, err
	}
	defer func() { _ = f.Close() }()
	var head struct {
		Name          string
		Description   string
		License       string
		Compatibility string
		AllowedTools  words `yaml:"allowed-tools"`
		Metadata      texts
		NoModel       yaml.Node `yaml:"disable-model-invocation"`
		People        yaml.Node `yaml:"user-invocable"`
	}
	if _, err := frontmatter.Read(bufio.NewReader(f), &head); err != nil {
		return Meta{}, fmt.Errorf("%s: %w", skillFile, err)
	}
	noModel, err := mark(head.NoModel, false)
	if err != nil {
		return Meta{}, fmt.Errorf("%s: disable-model-invocation %w", skillFile, err)
	}
	people, err := mark(head.People, true)
	if err != nil {
		return Meta{}, fmt.Errorf("%s: user-invocable %w", skillFile, err)
	}
	return Meta{
		Name: head.Name, Description: head.Description, License: head.License,
		Compatibility: head.Compatibility, AllowedTools: string(head.AllowedTools), Metadata: head.Metadata,
		PeopleOnly: noModel, ModelOnly: !people,
	}, nil
}

func mark(n yaml.Node, absent bool) (bool, error) {
	if n.Kind == yaml.AliasNode {
		n = *n.Alias
	}
	value := strings.ToLower(n.Value)
	switch {
	case n.IsZero():
		return absent, nil
	case n.Kind == yaml.ScalarNode && n.ShortTag() == "!!bool" && (value == "true" || value == "false"):
		return value == "true", nil
	}
	return false, errors.New("is neither true nor false")
}

type words string

func (w *words) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.SequenceNode {
		return n.Decode((*string)(w))
	}
	var each []string
	err := n.Decode(&each)
	*w = words(strings.Join(each, " "))
	return err
}

type texts map[string]string

func (t *texts) UnmarshalYAML(n *yaml.Node) error {
	var each map[string]yaml.Node
	if err := n.Decode(&each); err != nil {
		return err
	}
	for key, value := range each {
		if value.Kind == yaml.AliasNode {
			value = *value.Alias
		}
		if value.Kind != yaml.ScalarNode {
			continue
		}
		var text string
		if err := value.Decode(&text); err != nil {
			return err
		}
		if *t == nil {
			*t = texts{}
		}
		(*t)[key] = text
	}
	return nil
}
