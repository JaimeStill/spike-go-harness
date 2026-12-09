package toolkittest

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Patience bounds every wait for what a test started.
const Patience = 20 * time.Second

// UntilGo is a command's start that waits, at most 20 seconds, for a file named go in its directory.
const UntilGo = "i=0; while [ ! -e go ] && [ $i -lt 2000 ]; do i=$((i+1)); sleep 0.01; done; "

// LogNamed matches the path of a command's log, relative to its space.
var LogNamed = regexp.MustCompile(`\.commands/[a-z2-7]+\.log`)

// Eventually polls done until it holds, and ends the test when it doesn't within Patience.
func Eventually(t testing.TB, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(Patience); !done(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s: not within %v", what, Patience)
		}
	}
}

var startingHome = os.Getenv("HOME")

// OwnHome returns HOME when a test of this process has set it to a temporary directory, and otherwise
// returns what Home makes.
func OwnHome(t *testing.T) string {
	t.Helper()
	if home := os.Getenv("HOME"); home != startingHome && strings.HasPrefix(home, os.TempDir()) {
		return home
	}
	return Home(t)
}

// Home makes a temporary directory that only the user can open, sets HOME to it for the test, and
// returns it.
func Home(t *testing.T) string {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(home, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	return home
}

// Put writes content to path, making its directory, and returns path.
func Put(t testing.TB, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Holds checks that path holds want.
func Holds(t testing.TB, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s holds %q, want %q", path, got, want)
	}
}

// Gone checks that nothing is at path.
func Gone(t testing.TB, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("%s: %v, want it gone", path, err)
	}
}

// Only checks that the directory at path holds the names in want, in order, and nothing else.
func Only(t testing.TB, path string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(path)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("%s holds %q, want %q", path, got, want)
	}
}

// Process waits for the file at path to hold a pid and a newline, and returns that process, which must
// be running.
func Process(t testing.TB, path string) *os.Process {
	t.Helper()
	pid := 0
	Eventually(t, filepath.Base(path)+" is written", func() bool {
		raw, _ := os.ReadFile(path)
		line, whole := strings.CutSuffix(string(raw), "\n")
		pid, _ = strconv.Atoi(line)
		return whole && pid > 1
	})
	p, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Release() })
	if !Alive(p) {
		t.Fatalf("the process in %s isn't running", filepath.Base(path))
	}
	return p
}

// Alive says whether p runs.
func Alive(p *os.Process) bool { return p.Signal(syscall.Signal(0)) == nil }

// Records is the directory beside space where the toolkit records the commands of every session.
func Records(space *os.Root) string { return filepath.Join(filepath.Dir(space.Name()), ".runs") }

// OwnRecords is the directory in Records that holds the records of space's commands.
func OwnRecords(space *os.Root) string {
	return filepath.Join(Records(space), filepath.Base(space.Name()))
}
