//go:build integration

package integration_test

import (
	"encoding/json/v2"
	"fmt"
	"html"
	"regexp"
	"slices"
	"strings"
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
	Name    string `json:"name"`
	Version int    `json:"version"`
	Type    string `json:"type"`
	Answer  int    `json:"answer"`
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

func listed(saved []document) string {
	if len(saved) == 0 {
		return "nothing"
	}
	var each []string
	for _, d := range saved {
		each = append(each, fmt.Sprintf("%s version %d in answer %d", d.Name, d.Version, d.Answer))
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
	whole := regexp.MustCompile(`(^|[^\pL\pN])` + regexp.QuoteMeta(plain(want)) + `($|[^\pL\pN])`)
	return whole.MatchString(plain(text))
}

func textShown(page []byte) string {
	return html.UnescapeString(hidden.ReplaceAllString(string(page), " "))
}
