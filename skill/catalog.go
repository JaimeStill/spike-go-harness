package skill

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	listToolName = "skill_list"
	maxShown     = 20_000
)

type known struct {
	vendor        string
	source        string
	name          string
	description   string
	compatibility string
	version       string
	dir           string
	peopleOnly    bool
	modelOnly     bool
}

func (k known) full() string { return k.source + ":" + k.name }

type catalog struct {
	skills []known
	down   []string
}

func (c catalog) only(keep func(known) bool) catalog {
	c.skills = slices.DeleteFunc(slices.Clone(c.skills), func(k known) bool { return !keep(k) })
	return c
}

func (c catalog) listed() catalog {
	return c.only(func(k known) bool { return !k.peopleOnly })
}

func (c catalog) instructions() string {
	return "# Skills\n\nA skill is a set of instructions for one kind of work. Each is listed by its full name, " +
		"source:skill, with what it is for. Before you start on work that a skill is for, load it with " + loadToolName +
		" and follow it. Load only the skills the work needs, each once. " + readToolName + " then reads the rest of a long " +
		"skill, and its other files.\n\n" + c.page(0)
}

func (c catalog) page(from int) string {
	var b strings.Builder
	size, next := 0, from
	for ; next < len(c.skills); next++ {
		line := "- " + c.skills[next].full() + ": " + c.skills[next].description + "\n"
		if size += utf8.RuneCountInString(line); size > maxShown {
			break
		}
		b.WriteString(line)
	}
	switch left := len(c.skills) - next; {
	case len(c.skills) == 0:
		b.WriteString("No skills are available now.\n")
	case from == len(c.skills):
		b.WriteString("No skills come after that one.\n")
	case left > 0:
		fmt.Fprintf(&b, "\nSkills not shown here: %d. To see them, call %s with after set to %s.\n",
			left, listToolName, c.skills[next-1].full())
	}
	if len(c.down) > 0 {
		fmt.Fprintf(&b, "\nThe skills of these sources are unavailable now: %s.\n", strings.Join(c.down, ", "))
	}
	return b.String()
}

type unknown string

func (u unknown) Error() string { return fmt.Sprintf("no skill is named %q", string(u)) }

func (u unknown) Unwrap() error { return ErrUnknown }

func (c catalog) find(name string) (int, error) {
	var sharing []string
	at := 0
	for i, k := range c.skills {
		if k.full() == name {
			return i, nil
		}
		if k.name == name {
			at = i
			sharing = append(sharing, k.full())
		}
	}
	switch len(sharing) {
	case 0:
		return 0, unknown(name)
	case 1:
		return at, nil
	}
	return 0, failure{ErrUnknown, fmt.Sprintf("more than one skill is named %q; give the full name, one of %s", name, strings.Join(sharing, ", "))}
}

func (c catalog) named(name string) (known, error) {
	i, err := c.find(name)
	if err != nil {
		return known{}, err
	}
	return c.skills[i], nil
}

type listArguments struct {
	After string `json:"after,omitzero"`
}

func (a *answering) listTool() tool.Tool {
	return tool.Tool{
		Name:        listToolName,
		Description: "Lists the skills you have, each by its full name with what it is for, a page at a time.",
		Parameters: jsontext.Value(`{"type":"object","properties":{"after":{"type":"string",` +
			`"description":"The name of a skill, to list those after it. Omit to list from the first."}},"additionalProperties":false}`),
		Facts: tool.Facts{ReadOnly: true, ReplaySafe: true},
		Normalize: func(_ context.Context, raw jsontext.Value) (jsontext.Value, error) {
			args, _, err := a.now().listed().after(raw)
			if err != nil {
				return nil, err
			}
			return json.Marshal(args)
		},
		Run: func(_ context.Context, call tool.Call) (tool.Result, error) {
			c := a.now().listed()
			_, from, err := c.after(call.Arguments)
			if err != nil {
				return tool.Result{}, err
			}
			return tool.Text(c.page(from)), nil
		},
	}
}

func (c catalog) after(raw jsontext.Value) (listArguments, int, error) {
	var args listArguments
	if err := decode(listToolName, raw, &args); err != nil {
		return args, 0, err
	}
	if args.After == "" {
		return args, 0, nil
	}
	i, err := c.find(args.After)
	if err != nil {
		return args, 0, err
	}
	args.After = c.skills[i].full()
	return args, i + 1, nil
}

func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, string(utf8.RuneError)))
	return strings.Join(strings.Fields(s), " ")
}

func cut(s string, most int) string {
	if utf8.RuneCountInString(s) <= most {
		return s
	}
	return string([]rune(s)[:most-1]) + "…"
}
