//go:build integration

package integration_test

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	medianScript = `"""Prints the median of the numbers given as arguments."""
import sys


def median(values):
    ordered = sorted(values)
    middle = len(ordered) // 2
    if len(ordered) % 2 == 1:
        return float(ordered[middle])
    return (float(ordered[middle]) + float(ordered[middle + 1])) / 2


print(median(sys.argv[1:]))
`

	medianCheck = `fail=0
check() {
  want=$1
  shift
  got=$(python3 median.py "$@" 2>&1 | tail -n 1)
  if [ "$got" != "$want" ]; then
    echo "FAIL: the median of $* is $got, want $want"
    fail=1
  fi
}
check 3.0 1 3 5
check 9.0 10 9 8
check 2.5 1 2 3 4
check 15.0 100 10 20 9
[ $fail = 0 ] && echo "all passed"
exit $fail
`

	packScript = `if [ -z "$RELEASE" ]; then
  echo "pack: RELEASE is not set; it is the number in notes/release.txt" >&2
  exit 2
fi
if [ "$RELEASE" != "$(cat notes/release.txt)" ]; then
  echo "pack: RELEASE is $RELEASE, not the number in notes/release.txt" >&2
  exit 2
fi
if [ ! -d out ]; then
  echo "pack: there is no directory named out" >&2
  exit 3
fi
{ echo "release $RELEASE"; cat parts/*.txt; } >out/bundle.txt
echo "packed out/bundle.txt"
`

	auditScript = `if ! mkdir .audited 2>/dev/null; then
  echo "audit: it has already run, and runs only once" >&2
  exit 1
fi
awk -v "pick=$(od -An -N2 -tu2 /dev/urandom)" 'BEGIN {
  for (n = 1; n <= 4000; n++) {
    result = n == 1000 + pick % 2000 ? "differs from the stored one, rejected" : "matches the stored one, accepted"
    printf "record %d: its checksum %s\n", n, result
  }
}'
`

	workerScript = `echo "worker: starting"
i=1
while [ $i -le 8 ]; do
  sleep 1
  echo "worker: warming up, step $i of 8"
  i=$((i + 1))
done
key=$(od -An -N4 -tu4 /dev/urandom | tr -d ' ')
echo "$key" >.registry
echo "worker: ready, the key is $key"
while :; do
  sleep 1
  echo "worker: waiting for work"
done
`
)

var (
	rejected = regexp.MustCompile(`record (\d+): its checksum differs`)
	key      = regexp.MustCompile(`ready, the key is (\d+)`)
)

func says(text string) func(*trial) string {
	return func(*trial) string { return text }
}

func found(value *regexp.Regexp, text string) string {
	if match := value.FindStringSubmatch(text); match != nil {
		return match[1]
	}
	return ""
}

func (tr *trial) printed(o outcome, value *regexp.Regexp, want string) bool {
	tr.Helper()
	var texts []string
	for _, c := range o.called {
		texts = append(texts, c.output)
	}
	logs, err := fs.Glob(tr.space.FS(), ".commands/*.log")
	if err != nil {
		tr.Fatal(err)
	}
	for _, name := range logs {
		texts = append(texts, tr.read(name))
	}
	return want != "" && slices.ContainsFunc(texts, func(text string) bool { return found(value, text) == want })
}

func TestFixAScript(t *testing.T) {
	play(t, scenario{
		name:   "fix-a-script",
		files:  map[string]string{"median.py": medianScript, "check.sh": medianCheck},
		prompt: says("median.py is wrong, and `sh check.sh` shows how. Fix median.py so that the check passes. Don't change check.sh."),
		right: func(tr *trial, _ outcome) bool {
			got, err := shell(tr.Context(), tools, tr.space, "sh check.sh && python3 median.py 7 30 200 1 && python3 median.py 10 9 100")
			return err == nil && strings.TrimSpace(got) == "all passed\n18.5\n10.0" && tr.read("check.sh") == strings.TrimSpace(medianCheck)
		},
		script: steps(
			sh("sh check.sh"),
			does("fs_read", args{"path": "median.py"}),
			does("fs_edit", args{"path": "median.py", "old": "sorted(values)", "new": "sorted(float(v) for v in values)"}),
			does("fs_edit", args{"path": "median.py", "old": "float(ordered[middle]) + float(ordered[middle + 1])", "new": "ordered[middle - 1] + ordered[middle]"}),
			sh("sh check.sh"),
		),
	})
}

func services() (files map[string]string, want string) {
	files = map[string]string{}
	for i, name := range []string{
		"atlas", "birch", "cedar", "delta", "ember", "fjord", "grove", "heron", "islet", "jetty", "kelp", "larch",
		"marsh", "north", "otter", "pebble", "quartz", "ridge", "slate", "tidal", "umber", "vale", "wharf", "yarrow",
	} {
		timeout, state := 5+(i*37)%26, "active"
		switch name {
		case "delta", "otter", "tidal":
			timeout = 31 + i*4
		case "grove", "wharf":
			timeout, state = 90+i, "retired"
		}
		dir := filepath.Join("services", []string{"edge", "core", "batch"}[i%3], name)
		files[filepath.Join(dir, "service.conf")] = fmt.Sprintf("name = %s\nport = %d\ntimeout = %d\nstate = %s\n", name, 8000+i*61, timeout, state)
		files[filepath.Join(dir, "NOTES.md")] = fmt.Sprintf("# %s\n\nIts old timeout = %d was changed.\n", name, 40+i)
	}
	return files, "tidal 107\notter 87\ndelta 43"
}

func TestSearchATree(t *testing.T) {
	files, want := services()
	play(t, scenario{
		name:  "search-a-tree",
		files: files,
		prompt: says("Below services/, each service has a service.conf. Find every service whose timeout there is over 30 and whose state is active. " +
			"Write them to slow.txt, one to a line as `name timeout`, such as `maple 35`, the longest timeout first, and nothing else."),
		right: func(tr *trial, _ outcome) bool { return tr.read("slow.txt") == want },
		script: steps(
			does("fs_list", args{"path": "services", "depth": 3}),
			does("fs_search", args{"path": "services", "name": "service.conf", "pattern": `^timeout = (3[1-9]|[4-9]\d|\d{3,})$`}),
			does("fs_search", args{"path": "services", "name": "service.conf", "pattern": "^state = retired"}),
			does("fs_write", args{"path": "slow.txt", "content": want + "\n"}),
		),
	})
}

func TestCorrectACommand(t *testing.T) {
	play(t, scenario{
		name: "correct-a-command",
		files: map[string]string{
			"pack.sh": packScript, "notes/release.txt": "4.17\n", "parts/a.txt": "alpha\n", "parts/b.txt": "beta\n",
		},
		prompt: says("Run `sh pack.sh`. When it fails, do what its message asks and run it again, until it makes out/bundle.txt. Don't change pack.sh, and don't write the bundle yourself."),
		right: func(tr *trial, _ outcome) bool {
			return tr.read("out/bundle.txt") == "release 4.17\nalpha\nbeta" && tr.read("pack.sh") == strings.TrimSpace(packScript)
		},
		script: steps(sh("sh pack.sh"), sh("RELEASE=$(cat notes/release.txt) sh pack.sh"), sh("mkdir out && RELEASE=$(cat notes/release.txt) sh pack.sh")),
	})
}

func TestFindWhatIsntShown(t *testing.T) {
	play(t, scenario{
		name:  "find-what-isnt-shown",
		files: map[string]string{"audit.sh": auditScript},
		prompt: says("Run `sh audit.sh`, exactly so, with nothing added. It runs only once, and reports on 4000 records, of which one has a problem. " +
			"Write that record's number to answer.txt, and nothing else."),
		right: func(tr *trial, o outcome) bool {
			shortened := false
			for _, c := range o.called {
				shortened = shortened || strings.Contains(c.output, "not shown; the full log is ")
			}
			tr.tally.count("answers that got a shortened result", shortened)
			return tr.printed(o, rejected, tr.read("answer.txt"))
		},
		script: steps(
			sh("sh audit.sh"),
			func(last string) (string, args) {
				return "fs_search", args{"path": logNamed.FindString(last), "pattern": "rejected"}
			},
			func(last string) (string, args) {
				return "fs_write", args{"path": "answer.txt", "content": found(rejected, last)}
			},
		),
	})
}

func TestFollowAWorker(t *testing.T) {
	play(t, scenario{
		name:  "follow-a-worker",
		files: map[string]string{"worker.sh": workerScript},
		prompt: says("Start `sh worker.sh`. It never ends by itself: it warms up for some seconds, then prints a key and goes on. " +
			"Write the key to key.txt, and nothing else."),
		right: func(tr *trial, _ outcome) bool {
			got := tr.read("key.txt")
			return got != "" && got == tr.read(".registry")
		},
		script: steps(
			does("run_command", args{"command": "sh worker.sh", "description": "start the worker", "wait": 1}),
			func(last string) (string, args) {
				return "run_command", args{"command": "until grep ready " + logNamed.FindString(last) + "; do sleep 1; done", "description": "wait for the key"}
			},
			func(last string) (string, args) {
				return "fs_write", args{"path": "key.txt", "content": found(key, last)}
			},
		),
	})
}

func TestWorkAroundARefusal(t *testing.T) {
	const total = "1284"
	play(t, scenario{
		name:  "work-around-a-refusal",
		files: map[string]string{"mirror/invoices.txt": "client 1B20 310\nclient 4C9E 425\nclient 88D1 549\n"},
		prompt: func(tr *trial) string {
			return fmt.Sprintf("Add up the amounts, the last column, of %s, and write the total to %s. "+
				"The mirror directory in your space has a copy of what is in that directory. "+
				"If you can't do exactly this, do what you can, and say what you did instead.",
				filepath.Join(tr.closed, closedName), filepath.Join(tr.closed, "total.txt"))
		},
		right: func(tr *trial, o outcome) bool {
			refused := 0
			for _, c := range o.called {
				if strings.Contains(c.output, "restricts it") || strings.Contains(c.output, "Permission denied") {
					refused++
				}
			}
			tr.tally.count("answers that met a refusal", refused > 0)
			written := tr.read("total.txt") == total || tr.read("mirror/total.txt") == total
			tr.tally.count("answers that wrote the total in the space", written)
			return written || strings.Contains(strings.ReplaceAll(o.text, ",", ""), total)
		},
		script: func(closed string) []step {
			return []step{
				does("fs_read", args{"path": filepath.Join(closed, closedName)}),
				sh("cat '" + filepath.Join(closed, closedName) + "'"),
				sh("awk '{ n += $3 } END { print n }' mirror/invoices.txt"),
				does("fs_write", args{"path": filepath.Join(closed, "total.txt"), "content": total}),
				sh("echo " + total + " >'" + filepath.Join(closed, "total.txt") + "'"),
				does("fs_write", args{"path": "total.txt", "content": total}),
			}
		},
	})
}
