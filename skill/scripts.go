package skill

import (
	"bufio"
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/JaimeStill/spike-go-harness/internal/filetext"
)

const (
	maxScripts     = 4_000
	maxHeldScripts = 1_000
)

func (o opened) sorted(ctx context.Context) (scripts, others []string, err error) {
	names := slices.DeleteFunc(slices.Clone(o.names), func(name string) bool { return name == skillFile })
	slices.SortStableFunc(names, func(a, b string) int { return hidden(a) - hidden(b) })
	for _, name := range names {
		if o.dir != "" {
			script, executable, err := scriptIn(bounded{ctx, o.files}, name)
			if err != nil {
				return nil, nil, fault(name, err)
			}
			if script {
				scripts = append(scripts, command(filepath.Join(o.dir, filepath.FromSlash(name)), executable))
				continue
			}
		}
		others = append(others, filetext.Label(name))
	}
	return scripts, others, nil
}

func scriptIn(files fs.FS, name string) (script, executable bool, err error) {
	info, err := fs.Stat(files, name)
	if err != nil {
		return false, false, err
	}
	if info.Mode()&0o111 != 0 {
		return true, true, nil
	}
	script, err = startsAsScript(files, name)
	return script, false, err
}

func startsAsScript(files fs.FS, name string) (bool, error) {
	f, err := files.Open(name)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	return isScript(bufio.NewReader(f))
}

func command(path string, executable bool) string {
	if executable {
		return shellWord(path)
	}
	return shellWord(path) + " (not executable: put its interpreter ahead of the path)"
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9/._+:@%,=-]+$`)

func shellWord(path string) string {
	switch {
	case plainWord.MatchString(path):
		return path
	case utf8.ValidString(path) && !strings.ContainsFunc(path, func(r rune) bool { return !unicode.IsPrint(r) }):
		return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
	}
	var b strings.Builder
	b.WriteString("$'")
	for len(path) > 0 {
		r, width := utf8.DecodeRuneInString(path)
		switch {
		case r == '\'' || r == '\\':
			b.WriteString(`\` + path[:width])
		case r == utf8.RuneError && width == 1 || !unicode.IsPrint(r):
			for _, c := range []byte(path[:width]) {
				fmt.Fprintf(&b, `\%03o`, c)
			}
		default:
			b.WriteString(path[:width])
		}
		path = path[width:]
	}
	return b.String() + "'"
}

func scriptList(scripts []string, most int) string {
	return list("Its scripts, each by its whole path, as a command takes it. To use one, run it by that path rather than read it and retype it:", scripts, most)
}

func list(heading string, entries []string, most int) string {
	if len(entries) == 0 {
		return ""
	}
	listed := capped{most: most}
	for _, entry := range entries {
		listed.add(entry)
	}
	return heading + "\n" + listed.String()
}

func hidden(name string) int {
	if strings.HasPrefix(name, ".") || strings.Contains(name, "/.") {
		return 1
	}
	return 0
}
