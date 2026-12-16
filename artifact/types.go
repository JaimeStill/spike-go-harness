package artifact

import (
	"errors"
	"fmt"
	"maps"
	"mime"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Type is one type of artifact. Only Media is required. Its functions may be called concurrently, and neither
// changes or keeps the bytes it is given.
type Type struct {
	// Media is the media type, such as "text/markdown; variant=slides", with no wildcard. Its parameters, if
	// any, tell the type from others of the same media type, as Types.Match describes.
	Media string
	// Suffix is how the names of the type's files end, such as ".html", in any case. It is a dot and at
	// least one more character, with no slash, backslash, or control character.
	Suffix string
	// Create is one line that tells a model how to make a file of the type.
	Create string
	// Check checks the bytes of a file that is to be saved. An error refuses the file, and says what to fix. A
	// note is advice about a file that is saved all the same.
	Check func(data []byte) (note string, err error)
	// Show returns the bytes of a file as an HTML page that shows it. Without one, a host shows the file by its
	// media type alone.
	Show func(data []byte) (page []byte, err error)
}

// Types is the list of types a host registers, which NewTypes builds. The zero value holds none. It never
// changes, so it may be copied and used concurrently.
type Types struct {
	entries []entry
}

type entry struct {
	declared Type
	kind     string
	params   map[string]string
	suffix   string
}

// NewTypes returns the list of types, which later changes to the slice don't reach. It fails, naming the entry
// by its place from 1, when a Media, a Suffix, or a Create isn't as Type describes it, and when two entries
// have one media type or one suffix, ignoring case. Each Media is kept in its standard form, with the type in
// lower case and the parameters sorted by name.
func NewTypes(types []Type) (Types, error) {
	var l Types
	for i, t := range types {
		e, err := newEntry(t)
		if err == nil {
			err = l.conflict(e)
		}
		if err != nil {
			return Types{}, fmt.Errorf("artifact: type %d, %q: %w", i+1, t.Media, err)
		}
		l.entries = append(l.entries, e)
	}
	return l, nil
}

func newEntry(t Type) (entry, error) {
	kind, params, err := mime.ParseMediaType(t.Media)
	media := mime.FormatMediaType(kind, params)
	if err != nil || media == "" || !utf8.ValidString(t.Media) || !strings.Contains(kind, "/") || strings.Contains(kind, "*") {
		return entry{}, errors.New("the Media isn't a media type, such as text/markdown")
	}
	if t.Suffix != "" && (len(t.Suffix) < 2 || t.Suffix[0] != '.' || strings.ContainsAny(t.Suffix, `/\`) || !plain(t.Suffix)) {
		return entry{}, fmt.Errorf("the Suffix %q isn't the end of a file's name, such as .slides.md: "+
			"a dot and at least one more character, with no slash, backslash, or control character", t.Suffix)
	}
	if t.Create != "" && (strings.TrimSpace(t.Create) == "" || !plain(t.Create)) {
		return entry{}, fmt.Errorf("the Create %q isn't one line of text, with no line break or other control character", t.Create)
	}
	t.Media = media
	return entry{declared: t, kind: kind, params: params, suffix: strings.ToLower(t.Suffix)}, nil
}

func plain(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, func(c rune) bool {
		return unicode.In(c, unicode.Cc, unicode.Zl, unicode.Zp)
	})
}

func (l Types) conflict(e entry) error {
	for i, other := range l.entries {
		if e.kind == other.kind && maps.EqualFunc(e.params, other.params, strings.EqualFold) {
			return fmt.Errorf("type %d has the same media type", i+1)
		}
		if e.suffix != "" && e.suffix == other.suffix {
			return fmt.Errorf("type %d has the same Suffix, %q", i+1, other.declared.Suffix)
		}
	}
	return nil
}

// All returns every type, in the order they were registered, as the caller's own.
func (l Types) All() []Type {
	all := make([]Type, len(l.entries))
	for i, e := range l.entries {
		all[i] = e.declared
	}
	return all
}

// Match returns the type of a media type, such as a saved artifact's, and whether there is one. A media type is
// of a registered one when it has the same type and subtype and every parameter the registered one has, values
// compared ignoring case. Its other parameters, such as charset, change nothing. Of several that match, the one
// with the most parameters wins, and then the one registered first.
func (l Types) Match(media string) (Type, bool) {
	kind, params, err := mime.ParseMediaType(media)
	if err != nil {
		return Type{}, false
	}
	e := l.match(kind, params)
	if e == nil {
		return Type{}, false
	}
	return e.declared, true
}

func (l Types) match(kind string, params map[string]string) *entry {
	var best *entry
	for i := range l.entries {
		e := &l.entries[i]
		if e.kind == kind && e.within(params) && (best == nil || len(e.params) > len(best.params)) {
			best = e
		}
	}
	return best
}

func (e *entry) within(params map[string]string) bool {
	for key, value := range e.params {
		if given, ok := params[key]; !ok || !strings.EqualFold(given, value) {
			return false
		}
	}
	return true
}

// MediaType returns the media type to save a file with, from the one that was given for it, or "" for none, and
// the names it goes by, the one that counts most first. Match then finds its type.
//
//   - With none given, it is that of the longest registered suffix that the first name has, or else the next
//     name, ignoring case. It is "" when no name has one, and the caller then decides.
//   - A given one stands, except that it takes the parameters it lacks from a suffix registered for the same type
//     and subtype, so text/markdown given for a slide deck's name is text/markdown; variant=slides. It takes none when
//     it has another value for one of them, or when it already matches a type with as many.
//   - A given one that then matches a type with parameters is returned in its standard form, as NewTypes keeps
//     one, with any others it had, such as charset. Every other one is returned exactly as given, one that isn't
//     a media type included.
func (l Types) MediaType(given string, names ...string) string {
	if given == "" {
		for _, name := range names {
			if e := l.ending(name); e != nil {
				return e.declared.Media
			}
		}
		return ""
	}
	kind, params, err := mime.ParseMediaType(given)
	if err != nil {
		return given
	}
	found := l.match(kind, params)
	for _, name := range names {
		e := l.ending(name)
		if e == nil || e.kind != kind {
			continue
		}
		if full := e.complete(params); e.agrees(params) && (found == nil || len(l.match(kind, full).params) > len(found.params)) {
			params, found = full, l.match(kind, full)
		}
		break
	}
	if found == nil || len(found.params) == 0 {
		return given
	}
	if media := mime.FormatMediaType(kind, found.complete(params)); media != "" {
		return media
	}
	return given
}

func (l Types) ending(name string) *entry {
	name = strings.ToLower(name)
	var longest *entry
	for i := range l.entries {
		e := &l.entries[i]
		if e.suffix != "" && strings.HasSuffix(name, e.suffix) && (longest == nil || len(e.suffix) > len(longest.suffix)) {
			longest = e
		}
	}
	return longest
}

func (e *entry) agrees(params map[string]string) bool {
	for key, value := range e.params {
		if given, ok := params[key]; ok && !strings.EqualFold(given, value) {
			return false
		}
	}
	return true
}

func (e *entry) complete(params map[string]string) map[string]string {
	full := map[string]string{}
	maps.Copy(full, params)
	maps.Copy(full, e.params)
	return full
}
