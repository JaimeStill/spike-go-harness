package toolkit

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

const maxLinks = 40

var credentials = []string{
	"~/.ssh",
	"~/.gnupg",
	"~/.pki",

	"~/.aws",
	"~/.azure",
	"~/.boto",
	"~/.config/doctl",
	"~/.config/gcloud",
	"~/.config/hcloud",
	"~/.config/rclone",
	"~/.fly",
	"~/.oci",
	"~/.s3cfg",

	"~/.config/containers/auth.json",
	"~/.config/helm/registry",
	"~/.docker/config.json",
	"~/.kube",
	"~/.terraform.d/credentials.tfrc.json",
	"~/.terraformrc",
	"~/.vault-token",

	"~/.authinfo",
	"~/.authinfo.gpg",
	"~/.config/gh",
	"~/.config/git/credentials",
	"~/.config/glab-cli",
	"~/.config/hub",
	"~/.git-credentials",
	"~/.netrc",

	"~/.cargo/credentials",
	"~/.cargo/credentials.toml",
	"~/.composer/auth.json",
	"~/.config/composer/auth.json",
	"~/.gem/credentials",
	"~/.gradle/gradle.properties",
	"~/.m2/settings-security.xml",
	"~/.m2/settings.xml",
	"~/.npmrc",
	"~/.pypirc",
	"~/.yarnrc.yml",

	"~/.my.cnf",
	"~/.mylogin.cnf",
	"~/.pgpass",

	"~/.age",
	"~/.config/1Password",
	"~/.config/Bitwarden",
	"~/.config/Bitwarden CLI",
	"~/.config/age",
	"~/.config/fnox",
	"~/.config/gopass",
	"~/.config/op",
	"~/.config/sops",
	"~/.local/share/gopass",
	"~/.local/share/keyrings",
	"~/.local/share/kwalletd",
	"~/.password-store",

	"~/.config/BraveSoftware",
	"~/.config/chromium",
	"~/.config/google-chrome",
	"~/.config/microsoft-edge",
	"~/.config/mozilla",
	"~/.config/opera",
	"~/.config/vivaldi",
	"~/.librewolf",
	"~/.mozilla",
	"~/.thunderbird",
	"~/.var/app",
	"~/.zen",

	"~/.claude.json",
	"~/.claude/.credentials.json",
	"~/.claude/history.jsonl",
	"~/.codex/auth.json",
	"~/.codex/history.jsonl",
	"~/.config/github-copilot",
	"~/.gemini/oauth_creds.json",
	"~/.local/share/opencode/auth.json",

	"~/.bash_history",
	"~/.local/share/atuin",
	"~/.local/share/fish/fish_history",
	"~/.mysql_history",
	"~/.node_repl_history",
	"~/.psql_history",
	"~/.python_history",
	"~/.sqlite_history",
	"~/.zhistory",
	"~/.zsh_history",

	"/etc/gshadow",
	"/etc/shadow",
	"/run/secrets",
	"/run/user",
}

// Credentials returns the known credential locations that every Toolkit restricts, as Permissions spells
// a path. They are those of a Linux developer's machine: keys, cloud and registry logins, password
// stores, browser profiles, coding agents' logins, shell and database histories, and the system's own
// secrets. A program told to keep its credentials elsewhere, as GNUPGHOME or XDG_CONFIG_HOME does, needs
// that place in Permissions.Restrict.
func Credentials() []string {
	return slices.Clone(credentials)
}

type place struct {
	given string
	real  string
	kept  fs.FileInfo
	why   string
}

type places struct {
	home       string
	restricted []place
	process    []place
	write      []place
}

type spot struct {
	path string
	info fs.FileInfo
	why  string
}

func newPlaces(permissions Permissions) (places, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return places{}, fmt.Errorf("finding the home directory, whose credentials are restricted: %w", err)
	}
	if !filepath.IsAbs(home) {
		return places{}, fmt.Errorf("the home directory %q isn't an absolute path", home)
	}
	p := places{home: filepath.Clean(home)}
	for _, path := range permissions.Write {
		w, err := p.locate("Write", path, "")
		if err != nil {
			return places{}, err
		}
		info, err := os.Stat(w.real)
		if err != nil {
			return places{}, fmt.Errorf("a directory in Permissions.Write can't be used: %w; make the directory first", err)
		}
		if !info.IsDir() {
			return places{}, fmt.Errorf("the path %q in Permissions.Write isn't a directory", path)
		}
		p.write = append(p.write, w)
	}
	for _, path := range permissions.Restrict {
		if err := p.restrict(path, "the host restricts it"); err != nil {
			return places{}, err
		}
	}
	for _, path := range credentials {
		if err := p.restrict(path, "it may hold credentials"); err != nil {
			return places{}, err
		}
	}
	if err := p.restrict("~/agent", otherSpaces); err != nil {
		return places{}, err
	}
	for _, path := range []string{"/proc", "/dev/fd"} {
		p.process = append(p.process, place{given: filepath.FromSlash(path), real: filepath.FromSlash(path), why: processFiles})
	}
	return p, nil
}

const (
	otherSpaces  = "it holds other sessions' files, and only your own space in it is open"
	processFiles = "it exposes running programs, with their environment and open files"
)

func (p *places) restrict(path, why string) error {
	r, err := p.locate("Restrict", path, why)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(p.write, func(w place) bool { return within(w.real, r.real) }) {
		r.kept, _ = os.Lstat(r.real)
	}
	p.restricted = append(p.restricted, r)
	return nil
}

func (p *places) locate(field, path, why string) (place, error) {
	given := expand(filepath.FromSlash(path), p.home)
	if strings.ContainsRune(given, 0) {
		return place{}, fmt.Errorf("the path %q in Permissions.%s has a zero byte", path, field)
	}
	if runtime.GOOS == "windows" && strings.HasPrefix(path, "/") {
		given = filepath.VolumeName(p.home) + given
	}
	if !filepath.IsAbs(given) {
		return place{}, fmt.Errorf("the path %q in Permissions.%s is neither absolute nor in ~/", path, field)
	}
	given = filepath.Clean(given)
	return place{given: given, real: resolve(given, maxLinks), why: why}, nil
}

func (p *places) spots() []spot {
	var all []spot
	for _, r := range slices.Concat(p.restricted, p.process) {
		paths := []string{r.given, r.real, resolve(r.given, maxLinks)}
		slices.Sort(paths)
		for _, path := range slices.Compact(paths) {
			all = append(all, spot{path: path, info: identity(path), why: r.why})
		}
		if r.kept != nil {
			all = append(all, spot{path: r.real, info: r.kept, why: r.why})
		}
	}
	return all
}

func identity(path string) fs.FileInfo {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&fs.ModeSymlink != 0 {
		return nil
	}
	return info
}

func (s spot) is(path string, info fs.FileInfo) bool {
	if samePath(s.path, path) {
		return true
	}
	return s.info != nil && info != nil && os.SameFile(s.info, info)
}

func samePath(a, b string) bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func within(dir, path string) bool {
	rest, ok := strings.CutPrefix(path, dir)
	return ok && (rest == "" || os.IsPathSeparator(rest[0]) || os.IsPathSeparator(dir[len(dir)-1]))
}

func expand(path, home string) string {
	rest, ok := strings.CutPrefix(path, "~")
	if ok && (rest == "" || os.IsPathSeparator(rest[0])) {
		return home + rest
	}
	return path
}

func resolve(path string, links int) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	parent := filepath.Dir(path)
	if parent == path || links == 0 {
		return path
	}
	dir := resolve(parent, links)
	joined := filepath.Join(dir, filepath.Base(path))
	target, err := os.Readlink(joined)
	if err != nil {
		return joined
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(dir, target)
	}
	return resolve(target, links-1)
}
