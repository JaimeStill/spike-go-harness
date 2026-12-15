package toolkit

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"html"
	"maps"
	"mime"
	"slices"
	"strconv"
	"strings"
)

const (
	mostReferences = 100
	mostNamed      = 5
	mostShown      = 120
	mostCompared   = 1 << 10
	mostUnescaped  = 64 << 10
	mostTagName    = 32
	blanks         = " \t\r\n\f"
)

var (
	attributesRead = []string{"src", "srcset", "href", "xlink:href", "data", "poster", "style", "rel", "type", "srcdoc", "shadowrootmode", "as"}
	textElements   = []string{"iframe", "noembed", "noframes", "plaintext", "textarea", "title", "xmp"}
	schemesInside  = []string{"data:", "blob:", "about:", "javascript:"}
	loadedPrefixes = []string{"/", "./", "../", "http://", "https://"}
)

func outsideNote(kind string, data []byte, allowed libraries) string {
	kind, _, _ = mime.ParseMediaType(kind)
	p := page{rest: data, given: map[string][]byte{}, found: references{seen: map[string]bool{}, allowed: allowed}}
	switch kind {
	case "text/html":
	case "application/xhtml+xml":
		p.xml = true
	case "image/svg+xml":
		p.xml = true
		p.found.allowed = libraries{}
	default:
		return ""
	}
	p.scan()
	return p.found.note()
}

type references struct {
	seen    map[string]bool
	named   []string
	allowed libraries
}

func (r *references) full() bool { return len(r.seen) == mostReferences }

func (r *references) addLibrary(address []byte) {
	if !r.allowed.hold(trimmed(address)) {
		r.add(address)
	}
}

func trimmed(address []byte) []byte {
	return bytes.TrimFunc(address, func(c rune) bool { return c <= ' ' })
}

func (r *references) add(address []byte) {
	address = trimmed(address)
	address = address[:min(len(address), mostCompared)]
	if slices.ContainsFunc(schemesInside, func(scheme string) bool { return startsWith(address, scheme) }) {
		return
	}
	address, _, _ = bytes.Cut(address, []byte("#"))
	if len(address) == 0 || r.full() || r.seen[string(address)] {
		return
	}
	r.seen[string(address)] = true
	if len(r.named) == mostNamed {
		return
	}
	shown := string(address)
	if len(address) > mostShown {
		shown = string(wholeEnd(address[:mostShown])) + "…"
	}
	r.named = append(r.named, strconv.Quote(shown))
}

func (r *references) addLoaded(address []byte) {
	if slices.ContainsFunc(loadedPrefixes, func(prefix string) bool { return bytes.HasPrefix(address, []byte(prefix)) }) {
		r.addLibrary(address)
	}
}

func (r *references) note() string {
	if len(r.named) == 0 {
		return ""
	}
	these, more := "these outside references", ""
	if len(r.seen) == 1 {
		these = "this outside reference"
	}
	switch left := len(r.seen) - len(r.named); {
	case r.full():
		more = fmt.Sprintf(", and at least %d more", left)
	case left > 0:
		more = fmt.Sprintf(", and %d more", left)
	}
	return fmt.Sprintf("Expect %s not to load when the file is opened: %s%s. "+
		"Put what the file needs inside it, images and fonts as data: URLs, and save it again.", these, strings.Join(r.named, ", "), more)
}

type page struct {
	rest      []byte
	xml       bool
	svg       int
	templates int
	given     map[string][]byte
	found     references
}

func (p *page) scan() {
	for !p.found.full() {
		_, p.rest, _ = bytes.Cut(p.rest, []byte("<"))
		switch {
		case len(p.rest) == 0:
			return
		case startsWith(p.rest, "!--"):
			p.rest = pastComment(p.rest[len("!--"):])
		case p.foreign() && startsWith(p.rest, "![CDATA["):
			p.rest = past(p.rest, "]]>")
		case letter(p.rest[0]) || p.xml && p.rest[0] == '?':
			p.open()
		case len(p.rest) > 1 && p.rest[0] == '/' && letter(p.rest[1]):
			p.close()
		case strings.IndexByte("!?/", p.rest[0]) >= 0:
			p.rest = past(p.rest, ">")
		}
	}
}

func (p *page) foreign() bool { return p.xml || p.svg > 0 }

func (p *page) open() {
	name := p.tagName()
	slashed, whole := p.attributes()
	if !whole {
		p.rest = nil
		return
	}
	inert, foreign := p.templates > 0, p.foreign()
	kind := strings.TrimSpace(p.words("type"))
	if !inert {
		p.loads(name, kind, foreign)
	}
	_, shadow := p.given["shadowrootmode"]
	switch {
	case slashed && (foreign || name == "svg"):
	case name == "svg":
		p.svg++
	case name == "template" && (inert || !shadow):
		p.templates++
	case name == "style" || name == "script":
		if text := p.text(name); !inert {
			p.inline(name, kind, text)
		}
	case slices.Contains(textElements, name):
		p.text(name)
	}
}

func (p *page) close() {
	p.rest = p.rest[1:]
	switch name := p.tagName(); {
	case name == "svg" && p.svg > 0:
		p.svg--
	case name == "template" && p.templates > 0:
		p.templates--
	}
	p.rest = past(p.rest, ">")
}

func (p *page) tagName() string {
	end := bytes.IndexAny(p.rest, blanks+"/>")
	if end < 0 {
		end = len(p.rest)
	}
	name := p.rest[:end]
	p.rest = p.rest[end:]
	return strings.ToLower(string(name[:min(len(name), mostTagName)]))
}

func (p *page) attributes() (slashed, whole bool) {
	clear(p.given)
	for {
		at := bytes.TrimLeft(p.rest, blanks+"/")
		skipped := p.rest[:len(p.rest)-len(at)]
		if len(at) == 0 {
			return false, false
		}
		if at[0] == '>' {
			p.rest = at[1:]
			return bytes.HasSuffix(skipped, []byte("/")), true
		}
		end := bytes.IndexAny(at[1:], blanks+"/>=") + 1
		if end == 0 {
			return false, false
		}
		name := at[:end]
		p.rest = bytes.TrimLeft(at[end:], blanks)
		if !startsWith(p.rest, "=") {
			p.give(name, nil)
			continue
		}
		p.rest = bytes.TrimLeft(p.rest[1:], blanks)
		value, ok := p.value()
		if !ok {
			return false, false
		}
		p.give(name, value)
	}
}

func (p *page) value() ([]byte, bool) {
	if len(p.rest) == 0 {
		return nil, false
	}
	if quote := p.rest[0]; quote == '"' || quote == '\'' {
		value, rest, ok := bytes.Cut(p.rest[1:], []byte{quote})
		p.rest = rest
		return value, ok
	}
	end := bytes.IndexAny(p.rest, blanks+">")
	if end < 0 {
		return nil, false
	}
	value := p.rest[:end]
	p.rest = p.rest[end:]
	return value, true
}

func (p *page) give(name, value []byte) {
	for _, read := range attributesRead {
		if len(name) != len(read) || !startsWith(name, read) {
			continue
		}
		if _, given := p.given[read]; !given {
			p.given[read] = unescaped(value)
		}
		return
	}
}

func (p *page) words(name string) string {
	value := p.given[name]
	return strings.ToLower(string(value[:min(len(value), mostCompared)]))
}

func (p *page) text(name string) []byte {
	for at := 0; ; at += len("</") {
		next := bytes.Index(p.rest[at:], []byte("</"))
		if next < 0 {
			text := p.rest
			p.rest = nil
			return text
		}
		at += next
		end := p.rest[at+len("</"):]
		if startsWith(end, name) && len(end) > len(name) && strings.IndexByte(blanks+"/>", end[len(name)]) >= 0 {
			text := p.rest[:at]
			p.rest = p.rest[at:]
			return text
		}
	}
}

func (p *page) loads(name, kind string, foreign bool) {
	href := p.given["href"]
	if _, given := p.given["href"]; !given {
		href = p.given["xlink:href"]
	}
	switch name {
	case "audio", "embed", "frame", "track":
		p.found.add(p.given["src"])
	case "img", "source":
		p.found.add(p.given["src"])
		p.found.addSet(p.given["srcset"])
	case "video":
		p.found.add(p.given["src"])
		p.found.add(p.given["poster"])
	case "object":
		p.found.add(p.given["data"])
	case "iframe":
		if _, given := p.given["srcdoc"]; !given {
			p.found.add(p.given["src"])
		}
	case "input":
		if kind == "image" {
			p.found.add(p.given["src"])
		}
	case "link":
		p.link(strings.Fields(p.words("rel")), strings.TrimSpace(p.words("as")))
	case "?xml-stylesheet":
		p.found.addLibrary(p.given["href"])
	case "script":
		if !runs(kind) {
			break
		}
		p.found.addLibrary(p.given["src"])
		if foreign {
			p.found.addLibrary(href)
		}
	case "image", "use", "feimage":
		if foreign {
			p.found.add(href)
		}
	}
	p.found.addStyles(p.given["style"])
}

func (p *page) inline(name, kind string, text []byte) {
	switch {
	case name == "style" && (kind == "" || kind == "text/css"):
		if p.xml {
			text = unescaped(text)
		}
		p.found.addStyles(text)
	case name == "script" && kind == "module":
		p.found.addImports(text)
	case name == "script" && kind == "importmap":
		p.found.addImportMap(text)
	}
}

func (p *page) link(relations []string, as string) {
	library := as == "script" || as == "style" || as == "font"
	switch {
	case slices.Contains(relations, "stylesheet"), slices.Contains(relations, "modulepreload"),
		slices.Contains(relations, "preload") && library:
		p.found.addLibrary(p.given["href"])
	case slices.Contains(relations, "preload"):
		p.found.add(p.given["href"])
	}
}

func runs(kind string) bool {
	return kind == "" || kind == "module" || strings.HasSuffix(kind, "javascript") || strings.HasSuffix(kind, "ecmascript")
}

func (r *references) addSet(set []byte) {
	for !r.full() {
		set = bytes.TrimLeft(set, blanks+",")
		if len(set) == 0 {
			return
		}
		end := bytes.IndexAny(set, blanks)
		if end < 0 {
			end = len(set)
		}
		address := set[:end]
		set = set[end:]
		trimmed := bytes.TrimRight(address, ",")
		r.add(trimmed)
		if len(trimmed) == len(address) {
			set = past(set, ",")
		}
	}
}

func (r *references) addStyles(text []byte) {
	addSource := r.add
	for len(text) > 0 && !r.full() {
		switch c := text[0]; {
		case startsWith(text, "/*"):
			text = past(text[2:], "*/")
		case c == '"' || c == '\'':
			_, text = quoted(text)
		case c == '\\':
			text = text[min(2, len(text)):]
		case c == '@' || wordByte(c):
			end := 1
			for end < len(text) && wordByte(text[end]) {
				end++
			}
			word := text[:end]
			text = text[end:]
			switch {
			case matches(word, "url") && startsWith(text, "("):
				var address []byte
				address, text = styleURL(text[1:])
				addSource(address)
			case matches(word, "@import"):
				var address []byte
				address, text = importedStyle(pastSpace(text, blanks, ""))
				r.addLibrary(address)
			case matches(word, "@font-face"):
				addSource = r.addLibrary
			case matches(word, "@namespace"):
				text = past(text, ";")
			}
		default:
			if c == '}' {
				addSource = r.add
			}
			text = text[1:]
		}
	}
}

func importedStyle(text []byte) (address, rest []byte) {
	switch {
	case startsWith(text, `"`) || startsWith(text, "'"):
		return quoted(text)
	case startsWith(text, "url("):
		return styleURL(text[len("url("):])
	}
	return nil, text
}

func styleURL(text []byte) (address, rest []byte) {
	text = bytes.TrimLeft(text, blanks)
	if startsWith(text, `"`) || startsWith(text, "'") {
		return quoted(text)
	}
	end := 0
	for end < len(text) && text[end] != ')' {
		if text[end] == '\\' {
			end++
		}
		end++
	}
	end = min(end, len(text))
	address = bytes.Trim(text[:end], blanks)
	if bytes.ContainsAny(address, blanks+`"'(`) {
		address = nil
	}
	return address, text[end:]
}

func (r *references) addImports(text []byte) {
	for !r.full() {
		rest, found := bytes.CutPrefix(pastSpace(text, blanks+";", "//"), []byte("import"))
		if !found {
			return
		}
		at := bytes.IndexAny(rest, "\"'`=;(")
		if at < 0 || rest[at] != '"' && rest[at] != '\'' {
			return
		}
		if clause := bytes.Trim(rest[:at], blanks); len(clause) > 0 && !bytes.HasSuffix(clause, []byte("from")) {
			return
		}
		var address []byte
		address, text = quoted(rest[at:])
		r.addLoaded(address)
	}
}

func (r *references) addImportMap(text []byte) {
	var listed struct {
		Imports map[string]string `json:"imports"`
	}
	if len(text) > mostUnescaped || json.Unmarshal(text, &listed) != nil {
		return
	}
	for _, name := range slices.Sorted(maps.Keys(listed.Imports)) {
		r.addLoaded([]byte(listed.Imports[name]))
	}
}

func unescaped(text []byte) []byte {
	if bytes.IndexByte(text, '&') < 0 {
		return text
	}
	return []byte(html.UnescapeString(string(text[:min(len(text), mostUnescaped)])))
}

func quoted(text []byte) (value, rest []byte) {
	for i := 1; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '\n':
			return nil, text[i:]
		case text[0]:
			return text[1:i], text[i+1:]
		}
	}
	return nil, nil
}

func pastSpace(text []byte, space, lineComment string) []byte {
	for {
		text = bytes.TrimLeft(text, space)
		switch {
		case startsWith(text, "/*"):
			text = past(text[2:], "*/")
		case lineComment != "" && startsWith(text, lineComment):
			text = past(text, "\n")
		default:
			return text
		}
	}
}

func pastComment(text []byte) []byte {
	if startsWith(text, ">") || startsWith(text, "->") {
		return past(text, ">")
	}
	for {
		at := bytes.Index(text, []byte("--"))
		if at < 0 {
			return nil
		}
		end := text[at+2:]
		if startsWith(end, ">") || startsWith(end, "!>") {
			return past(end, ">")
		}
		text = text[at+1:]
	}
}

func past(text []byte, end string) []byte {
	_, rest, _ := bytes.Cut(text, []byte(end))
	return rest
}

func matches(text []byte, word string) bool { return len(text) == len(word) && startsWith(text, word) }

func startsWith(text []byte, prefix string) bool {
	return len(text) >= len(prefix) && strings.EqualFold(string(text[:len(prefix)]), prefix)
}

func letter(c byte) bool { return 'a' <= c|0x20 && c|0x20 <= 'z' }

func wordByte(c byte) bool {
	return letter(c) || '0' <= c && c <= '9' || c == '-' || c == '_' || c >= 0x80
}
