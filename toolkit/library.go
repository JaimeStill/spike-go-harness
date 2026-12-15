package toolkit

import (
	"fmt"
	"net/url"
	"strings"
)

type library struct {
	host string
	path string
}

type libraries struct {
	listed []string
	places []library
}

func newLibraries(prefixes []string) (libraries, error) {
	var l libraries
	for _, prefix := range prefixes {
		u, err := url.Parse(prefix)
		if err != nil || u.String() != prefix || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(u.Host, "*") {
			return libraries{}, notALibrary(prefix)
		}
		place, ok := placeOf(u)
		if !ok || place.path != u.Path && u.Path != "" {
			return libraries{}, notALibrary(prefix)
		}
		l.listed = append(l.listed, prefix)
		l.places = append(l.places, place)
	}
	return l, nil
}

func notALibrary(prefix string) error {
	return fmt.Errorf("the Libraries entry %q isn't one such as https://cdnjs.cloudflare.com/ajax/libs/: "+
		"https and a host, then at most a path, in plain characters and with no .. or wildcard", prefix)
}

func placeOf(u *url.URL) (library, bool) {
	if u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		strings.Contains(u.Path, `\`) || strings.Contains(strings.ToLower(u.RawPath), "%2f") {
		return library{}, false
	}
	return library{host: strings.TrimSuffix(strings.ToLower(u.Host), ":443"), path: resolved(u.Path)}, true
}

func resolved(path string) string {
	var kept []string
	names := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for i, name := range names {
		dots := name == "." || name == ".."
		if !dots {
			kept = append(kept, name)
			continue
		}
		if name == ".." && len(kept) > 0 {
			kept = kept[:len(kept)-1]
		}
		if i == len(names)-1 {
			kept = append(kept, "")
		}
	}
	return "/" + strings.Join(kept, "/")
}

func (l libraries) hold(address []byte) bool {
	if len(l.places) == 0 || !startsWith(address, "https:") || len(address) > mostCompared {
		return false
	}
	u, err := url.Parse(string(address))
	if err != nil {
		return false
	}
	at, ok := placeOf(u)
	if !ok {
		return false
	}
	for _, place := range l.places {
		if at.host == place.host && (at.path == place.path || strings.HasPrefix(at.path, strings.TrimSuffix(place.path, "/")+"/")) {
			return true
		}
	}
	return false
}

func (l libraries) describe() string {
	if len(l.listed) == 0 {
		return ""
	}
	return " The one exception is a page's scripts, stylesheets, and fonts, which may come from " + strings.Join(l.listed, ", ") +
		" and load only once the person runs the page, so the page should still read well without them; its images and data still belong inside the file."
}
