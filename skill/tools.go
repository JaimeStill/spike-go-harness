package skill

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/JaimeStill/spike-go-harness/internal/filetext"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/skill/frontmatter"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	loadToolName = "skill_load"
	readToolName = "skill_read"
	nameKey      = "name"
	maxFiles     = 4_000
)

var loadFacts = tool.Facts{Confined: true, ReplaySafe: true}

func decode(toolName string, raw jsontext.Value, into any) error {
	if err := json.Unmarshal(raw, into, json.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("the arguments of %s are wrong: %w", toolName, err)
	}
	return nil
}

type loadArguments struct {
	Name string `json:"name"`
}

func (a *answering) loadTool() tool.Tool {
	return tool.Tool{
		Name: loadToolName,
		Description: "Loads a skill: returns its instructions, and where they are long, how to read on. " +
			"Load a skill before you start on work it is for.",
		Parameters: jsontext.Value(`{"type":"object","properties":{"name":{"type":"string",` +
			`"description":"The skill's full name, source:skill."}},"required":["name"],"additionalProperties":false}`),
		Key:   nameKey,
		Facts: loadFacts,
		Normalize: func(ctx context.Context, raw jsontext.Value) (jsontext.Value, error) {
			var args loadArguments
			err := decode(loadToolName, raw, &args)
			if err != nil {
				return nil, err
			}
			if args.Name, err = a.fullName(ctx, args.Name); err != nil {
				return nil, err
			}
			return json.Marshal(args)
		},
		Run: func(ctx context.Context, call tool.Call) (tool.Result, error) {
			var args loadArguments
			if err := decode(loadToolName, call.Arguments, &args); err != nil {
				return tool.Result{}, err
			}
			k, err := a.resolve(ctx, args.Name)
			if err != nil {
				return tool.Result{}, err
			}
			l, err := a.load(ctx, k)
			if err != nil {
				return tool.Result{}, fmt.Errorf("can't load %s: %w", k.full(), err)
			}
			return l.result(k), nil
		},
	}
}

type loading struct {
	text    string
	version string
	held    bool
}

func (l loading) result(k known) tool.Result {
	result := tool.Text(l.text)
	if !l.held {
		result.Pin = &tool.Pin{Key: pinPrefix + k.full(), Version: l.version}
	}
	return result
}

func (a *answering) load(ctx context.Context, k known) (loading, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if k.version != "" && a.holds(k, k.version) {
		dir, err := a.library.whereHeld(ctx, k)
		return unchanged(k, k.version, dir), err
	}
	o, err := a.library.open(ctx, k)
	if err != nil {
		return loading{}, err
	}
	if a.holds(k, o.version) {
		return unchanged(k, o.version, o.dir), nil
	}
	text, err := a.library.instructions(ctx, k, o)
	return loading{text: text, version: o.version}, err
}

func (l *Library) instructions(ctx context.Context, k known, o opened) (string, error) {
	body, err := l.text(ctx, o, func(ctx context.Context, files fs.FS) (string, error) { return loadedText(ctx, files, k) })
	if err != nil {
		return "", err
	}
	return filetext.Join(body, k.needs(), whereabouts(o.dir), otherFiles(o.names)), nil
}

func unchanged(k known, version, dir string) loading {
	text := filetext.Join(fmt.Sprintf("%s is loaded already and hasn't changed: go by its text earlier in this conversation. "+
		"%s reads its files.", k.full(), readToolName), whereabouts(dir))
	return loading{text: text, version: version, held: true}
}

func loadedText(ctx context.Context, files fs.FS, k known) (string, error) {
	f, header, err := openBody(files)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	p, err := readPage(f.lines, place{header + 1, 1}, 0)
	if err != nil {
		return "", fault(skillFile, err)
	}
	if p.text == "" {
		return fmt.Sprintf("Loaded the skill %s. Its %s has no text after its frontmatter.", k.full(), skillFile), nil
	}
	shown := p.framed(fmt.Sprintf("Loaded the skill %s: its %s", k.full(), skillFile))
	if !p.cut() {
		return shown, nil
	}
	left, err := rest(ctx, files, p.last.line)
	if err != nil {
		return "", err
	}
	return filetext.Join(shown, fmt.Sprintf("The text goes on. Lines left after line %d: %d.", p.last.line, left.line-p.last.line),
		p.readOn(readArguments{Name: k.full()}), left.contents()), nil
}

func openBody(files fs.FS) (textFile, int, error) {
	f, err := openText(files, skillFile)
	if err != nil {
		return textFile{}, 0, err
	}
	header, err := frontmatter.Read(f.lines, &struct{}{})
	if err != nil {
		_ = f.Close()
		return textFile{}, 0, fault(skillFile, err)
	}
	return f, header, nil
}

func rest(ctx context.Context, files fs.FS, after int) (*outline, error) {
	f, header, err := openBody(files)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	o := &outline{after: after, line: header, headings: capped{most: maxHeadings}}
	if _, _, err := filetext.Copy(ctx, o, f.lines, -1); err != nil {
		return nil, fault(skillFile, err)
	}
	o.end()
	return o, nil
}

func (o *outline) contents() string {
	if o.headings.size == 0 {
		return ""
	}
	return "The headings left, as the skill words them:\n" + o.headings.String()
}

func (k known) needs() string {
	if k.compatibility == "" {
		return ""
	}
	return "What it needs, as the skill words it: " + k.compatibility
}

func whereabouts(dir string) string {
	if dir == "" {
		return "The skill isn't in a directory on disk, so its scripts can't be run. " + readToolName + " reads its files."
	}
	return "The skill's directory: " + filetext.Label(dir) + "\nA relative path in its text starts there, and its scripts run from there, in place."
}

func otherFiles(names []string) string {
	names = slices.DeleteFunc(slices.Clone(names), func(name string) bool { return name == skillFile })
	if len(names) == 0 {
		return ""
	}
	slices.SortStableFunc(names, func(a, b string) int { return hidden(a) - hidden(b) })
	listed := capped{most: maxFiles}
	for _, name := range names {
		listed.add(filetext.Label(name))
	}
	return "Its other files, which " + readToolName + " reads by path:\n" + listed.String()
}

func hidden(name string) int {
	if strings.HasPrefix(name, ".") || strings.Contains(name, "/.") {
		return 1
	}
	return 0
}

type readArguments struct {
	Name   string `json:"name"`
	Path   string `json:"path,omitzero"`
	Offset int    `json:"offset,omitzero"`
	Column int    `json:"column,omitzero"`
	Limit  int    `json:"limit,omitzero"`
}

func decodeRead(raw jsontext.Value) (readArguments, error) {
	var args readArguments
	if err := decode(readToolName, raw, &args); err != nil {
		return args, err
	}
	for name, value := range map[string]int{"offset": args.Offset, "column": args.Column, "limit": args.Limit} {
		if value < 0 {
			return args, fmt.Errorf("the arguments of %s are wrong: %s is less than 1", readToolName, name)
		}
	}
	if args.Path == "" {
		return args, nil
	}
	cleaned := path.Clean(args.Path)
	if !fs.ValidPath(cleaned) {
		return args, fmt.Errorf("the arguments of %s are wrong: path %q isn't in the skill's directory; give one relative to it", readToolName, args.Path)
	}
	args.Path = cleaned
	return args, nil
}

func (a *answering) readTool() tool.Tool {
	return tool.Tool{
		Name: readToolName,
		Description: "Reads a text file of a loaded skill, a page at a time: the rest of its instructions, or another of its files. " +
			"A page that stops early ends with the call that reads on.",
		Parameters: jsontext.Value(`{"type":"object","properties":{` +
			`"name":{"type":"string","description":"The full name of a skill you have loaded, source:skill."},` +
			`"path":{"type":"string","description":"The file, relative to the skill's directory. Omit for its instructions, ` + skillFile + `."},` +
			`"offset":{"type":"integer","minimum":1,"description":"The first line to read, counted from 1. Omit to start at the top."},` +
			`"column":{"type":"integer","minimum":1,"description":"The character of that line to start at, counted from 1, to read on in a line too long for one page."},` +
			`"limit":{"type":"integer","minimum":1,"description":"The most lines to read. Omit for as many as fit in a page."}},` +
			`"required":["name"],"additionalProperties":false}`),
		Key:   nameKey,
		Facts: tool.Facts{ReadOnly: true, ReplaySafe: true},
		Normalize: func(ctx context.Context, raw jsontext.Value) (jsontext.Value, error) {
			args, err := decodeRead(raw)
			if err != nil {
				return nil, err
			}
			if args.Name, err = a.fullName(ctx, args.Name); err != nil {
				return nil, err
			}
			return json.Marshal(args)
		},
		Run: func(ctx context.Context, call tool.Call) (tool.Result, error) {
			args, err := decodeRead(call.Arguments)
			if err != nil {
				return tool.Result{}, err
			}
			pin, ok := a.pin(args.Name)
			if !ok {
				return tool.Result{}, fmt.Errorf("the skill %q isn't loaded, so its files can't be read; load it with %s first", args.Name, loadToolName)
			}
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			o, held := a.heldWhileDown(ctx, args.Name, pin.Version)
			if !held {
				k, err := a.resolve(ctx, args.Name)
				if err != nil {
					return tool.Result{}, err
				}
				if o, err = a.library.openAt(ctx, k, pin.Version); err != nil {
					return tool.Result{}, fmt.Errorf("can't read a file of %s: %w", k.full(), err)
				}
			}
			text, err := a.library.text(ctx, o, func(ctx context.Context, files fs.FS) (string, error) { return readFile(ctx, files, args) })
			if err != nil {
				return tool.Result{}, fmt.Errorf("can't read a file of %s: %w", args.Name, err)
			}
			return tool.Text(text), nil
		},
	}
}

func (a *answering) heldWhileDown(ctx context.Context, full, version string) (opened, bool) {
	k, ok := a.library.named(full)
	if !ok || !slices.Contains(a.now().down, k.source) {
		return opened{}, false
	}
	o, err := a.library.kept(ctx, k, version)
	return o, err == nil
}

func readFile(ctx context.Context, files fs.FS, args readArguments) (string, error) {
	name := args.Path
	if name == "" {
		name = skillFile
	}
	f, err := openText(files, name)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	from := place{max(args.Offset, 1), max(args.Column, 1)}
	empty, err := filetext.Start(ctx, f.lines, from.line)
	if err != nil {
		return "", fault(name, err)
	}
	what := fmt.Sprintf("%s of the skill %s", filetext.Label(name), args.Name)
	if empty {
		return what + " is empty.", nil
	}
	p, err := readPage(f.lines, from, args.Limit)
	if err != nil {
		return "", fault(name, err)
	}
	if !p.cut() {
		return filetext.Join(p.framed(what), "The file ends there."), nil
	}
	return filetext.Join(p.framed(what), "The file goes on.", p.readOn(args)), nil
}

func (p page) readOn(args readArguments) string {
	args.Offset, args.Column = p.next.line, 0
	if p.next.column > 1 {
		args.Column = p.next.column
	}
	call, _ := json.Marshal(args)
	return fmt.Sprintf("To read on, call %s with %s", readToolName, call)
}

func (a *answering) pin(full string) (session.Pin, bool) {
	pin, ok := session.Keyed(a.session.Branch())[pinPrefix+full]
	return pin, ok
}

func (a *answering) holds(k known, version string) bool {
	pin, ok := a.pin(k.full())
	return ok && pin.Version == version
}
