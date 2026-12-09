//go:build linux && (amd64 || arm64)

package sandbox

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type mount struct {
	device string
	root   string
	at     string
}

var unescape = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)

func readMounts() ([]mount, error) {
	listed, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil, fmt.Errorf("reading the mounts: %w", err)
	}
	var all []mount
	for line := range strings.Lines(string(listed)) {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			return nil, fmt.Errorf("reading the mounts: a line has no mount point: %q", line)
		}
		all = append(all, mount{device: fields[2], root: unescape.Replace(fields[3]), at: unescape.Replace(fields[4])})
	}
	return all, nil
}

func everywhere(path string, mounts []mount) []string {
	var own mount
	for _, m := range mounts {
		if within(m.at, path) && len(m.at) >= len(own.at) {
			own = m
		}
	}
	paths := []string{path}
	if own.at == "" {
		return paths
	}
	inside := filepath.Join(own.root, strings.TrimPrefix(path, own.at))
	for _, m := range mounts {
		if m.device == own.device && within(m.root, inside) {
			paths = append(paths, filepath.Join(m.at, strings.TrimPrefix(inside, m.root)))
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}

func within(dir, path string) bool {
	rest, ok := strings.CutPrefix(path, dir)
	return ok && (rest == "" || rest[0] == '/' || dir == "/")
}
