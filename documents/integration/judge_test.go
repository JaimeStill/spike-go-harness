//go:build integration

package integration_test

import (
	"encoding/json/v2"
	"fmt"
	"html"
	"regexp"
	"slices"
	"strings"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/artifact"
)

type verdict string

const (
	hit      verdict = "hit"
	miss     verdict = "miss"
	noResult verdict = "no result"
)

type finding struct {
	verdict verdict
	why     string
}

func missed(format string, a ...any) finding { return finding{miss, fmt.Sprintf(format, a...)} }

type document struct {
	Name    string        `json:"name"`
	Version int           `json:"version"`
	Type    string        `json:"type"`
	Answer  int           `json:"answer,omitzero"`
	SavedBy protocol.Role `json:"saved_by"`
	data    []byte
}

type change struct {
	now, gone []string
	arrows    [][2]string
}

func judge(media string, facts []string, changed change, saved []document) finding {
	if len(saved) != 2 || saved[0].Name != saved[1].Name || saved[0].Answer != 1 || saved[1].Answer != 2 {
		return missed("want two versions of one name, one from each answer; it saved %s", listed(saved))
	}
	for _, d := range saved {
		if found, ok := types.Match(d.Type); !ok || found.Media != media {
			return missed("version %d is of the type %s, not %s", d.Version, d.Type, media)
		}
	}
	registered, _ := types.Match(media)
	if _, err := registered.Check(saved[1].data); err != nil {
		return missed("the second version doesn't pass the check: %v", err)
	}
	var texts [2]string
	for i, d := range saved {
		page, err := registered.Show(d.data)
		if err != nil {
			return missed("version %d can't be shown: %v", d.Version, err)
		}
		texts[i] = textShown(page)
	}
	if lost := lacking(texts[1], facts); len(lost) > 0 {
		return missed("the second version lacks the facts %q", lost)
	}
	if why := lacksChange(texts[1], changed, saved[1].data); why != "" {
		return missed("the second version lacks the change: %s", why)
	}
	if lacksChange(texts[0], changed, saved[0].data) == "" {
		return missed("the first version already has the change")
	}
	return finding{hit, "two versions of " + saved[0].Name + ", with every fact, and the change in the second alone"}
}

type edit struct {
	old, now, line string
}

func replaces(old, now, line string) *edit { return &edit{old: old, now: now, line: line} }

func adds(line string) *edit { return &edit{now: line, line: line} }

func (e edit) String() string {
	if e.old == "" {
		return fmt.Sprintf("adds %q", e.line)
	}
	return fmt.Sprintf("replaces %q with %q", e.old, e.now)
}

func (e edit) apply(kind artifact.Type, deck []byte) ([]byte, error) {
	text := string(deck)
	if e.old != "" {
		for range 2 {
			text = wordOf(e.old).ReplaceAllString(text, "${1}"+e.now+"${2}")
		}
	}
	for _, made := range []string{text, text + "\n\n---\n\n" + e.line + "\n"} {
		page, err := kind.Show([]byte(made))
		if err != nil {
			return nil, fmt.Errorf("the deck can't be shown with the person's edit: %w", err)
		}
		if e.undone(textShown(page)) == "" {
			return []byte(made), nil
		}
	}
	return nil, fmt.Errorf("the deck doesn't show the person's edit, which %s:\n%s", e, deck)
}

func (e edit) undone(text string) string {
	if e.old != "" && holds(text, e.old) {
		return fmt.Sprintf("the replaced value %q is there", e.old)
	}
	if !holds(text, e.now) {
		return fmt.Sprintf("%q is lost", e.now)
	}
	return ""
}

var nothingToEdit = missed("the first answer saved no deck for the person to edit")

func afterEdit(saved []document) (edited, last *document) {
	for i, d := range saved {
		switch {
		case d.SavedBy == protocol.RoleUser:
			edited = &saved[i]
		case edited != nil && d.Name == edited.Name:
			last = &saved[i]
		}
	}
	return edited, last
}

func judgeEdited(media string, e edit, saved []document) finding {
	edited, last := afterEdit(saved)
	if edited == nil {
		return nothingToEdit
	}
	if last == nil {
		return missed("the second answer saved no later version of %s; the session saved %s", edited.Name, listed(saved))
	}
	if found, ok := types.Match(last.Type); !ok || found.Media != media {
		return missed("version %d is of the type %s, not %s", last.Version, last.Type, media)
	}
	registered, _ := types.Match(media)
	if _, err := registered.Check(last.data); err != nil {
		return missed("the last version doesn't pass the check: %v", err)
	}
	page, err := registered.Show(last.data)
	if err != nil {
		return missed("version %d can't be shown: %v", last.Version, err)
	}
	if why := e.undone(textShown(page)); why != "" {
		return missed("version %d undid the person's edit: %s", last.Version, why)
	}
	return finding{hit, fmt.Sprintf("version %d of %s still holds the person's edit, which %s", last.Version, last.Name, e)}
}

func holdsAsked(kind artifact.Type, asked change, saved []document) bool {
	_, last := afterEdit(saved)
	if last == nil {
		return false
	}
	page, err := kind.Show(last.data)
	return err == nil && lacksChange(textShown(page), asked, last.data) == ""
}

func listed(saved []document) string {
	if len(saved) == 0 {
		return "nothing"
	}
	var each []string
	for _, d := range saved {
		when := fmt.Sprintf("in answer %d", d.Answer)
		if d.SavedBy == protocol.RoleUser {
			when = "by the person"
		}
		each = append(each, fmt.Sprintf("%s version %d %s", d.Name, d.Version, when))
	}
	return strings.Join(each, ", ")
}

func lacksChange(text string, c change, data []byte) string {
	if lost := lacking(text, c.now); len(lost) > 0 {
		return fmt.Sprintf("%q isn't there", lost)
	}
	for _, old := range c.gone {
		if holds(text, old) {
			return fmt.Sprintf("%q is still there", old)
		}
	}
	for _, a := range c.arrows {
		if !joined(data, a[0], a[1]) {
			return fmt.Sprintf("no arrow goes from %q to %q", a[0], a[1])
		}
	}
	return ""
}

func joined(data []byte, from, to string) bool {
	var board struct {
		Nodes []struct {
			ID    string `json:"id"`
			Text  string `json:"text"`
			Label string `json:"label"`
		} `json:"nodes"`
		Edges []struct {
			From string `json:"fromNode"`
			To   string `json:"toNode"`
		} `json:"edges"`
	}
	if json.Unmarshal(data, &board) != nil {
		return false
	}
	named := map[string]string{}
	for _, n := range board.Nodes {
		named[n.ID] = n.Text + " " + n.Label
	}
	for _, e := range board.Edges {
		if holds(named[e.From], from) && holds(named[e.To], to) {
			return true
		}
	}
	return false
}

func lacking(text string, wanted []string) []string {
	return slices.DeleteFunc(slices.Clone(wanted), func(want string) bool { return holds(text, want) })
}

var (
	typography = strings.NewReplacer("‐", "-", "‑", "-", "‒", "-", "–", "-", "’", "'", "*", "", "`", "")
	thousands  = regexp.MustCompile(`(\d)[, \x{a0}\x{202f}\x{2009}](\d{3})\b`)
	hidden     = regexp.MustCompile(`(?s)<head>.*</head>|<[^>]*>`)
)

func plain(text string) string {
	text = thousands.ReplaceAllString(typography.Replace(text), "$1$2")
	return strings.ToLower(strings.Join(strings.Fields(text), " "))
}

func holds(text, want string) bool {
	return wordOf(plain(want)).MatchString(plain(text))
}

func wordOf(want string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(^|[^\pL\pN])` + regexp.QuoteMeta(want) + `($|[^\pL\pN])`)
}

func textShown(page []byte) string {
	return html.UnescapeString(hidden.ReplaceAllString(string(page), " "))
}
