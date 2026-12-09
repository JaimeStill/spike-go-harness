package toolkit

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
)

const (
	temporaryName = ".tmp"
	cacheName     = ".cache"
	basicPath     = "/usr/local/bin:/usr/bin:/bin"
)

var variable = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func checkEnv(names []string) error {
	for _, name := range names {
		if !variable.MatchString(name) {
			return fmt.Errorf("%q in Permissions.Env isn't a variable's name, which has only letters, digits, and underscores, and doesn't start with a digit", name)
		}
	}
	return nil
}

func (t *Toolkit) environment(shell, space string) []string {
	cache := filepath.Join(space, cacheName)
	set := map[string]string{
		"HOME": t.places.home, "SHELL": shell, "TERM": "dumb",
		"PATH": cmp.Or(os.Getenv("PATH"), basicPath), "LANG": cmp.Or(os.Getenv("LANG"), "C.UTF-8"),
		"TMPDIR": filepath.Join(space, temporaryName), "XDG_CACHE_HOME": cache, "npm_config_cache": filepath.Join(cache, "npm"),
	}
	if u, err := user.Current(); err == nil {
		set["USER"], set["LOGNAME"] = u.Username, u.Username
	}
	for _, name := range append([]string{"LC_ALL", "LC_CTYPE", "TZ"}, t.env...) {
		if value, ok := os.LookupEnv(name); ok {
			set[name] = value
		}
	}
	var all []string
	for _, name := range slices.Sorted(maps.Keys(set)) {
		all = append(all, name+"="+set[name])
	}
	return all
}
