package jsonltest

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"

	"github.com/JaimeStill/spike-go-harness/store/jsonl"
)

const childEnv = "JSONLTEST_CHILD"

// Open opens dir, and closes it when the test ends. It skips the test on a system that the backend
// doesn't support.
func Open(t *testing.T, dir string) *jsonl.Store {
	t.Helper()
	s, err := jsonl.Open(dir)
	if errors.Is(err, errors.ErrUnsupported) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// Child is what another process does with the store it opened and the arguments it was given.
type Child func(s *jsonl.Store, args []string) error

// Main is the body of a TestMain. In a process that Command started it runs the named one of children,
// and an error goes to standard error and exits 1. In any other it exits with what tests returns.
func Main(children map[string]Child, tests func() int) {
	name, ok := os.LookupEnv(childEnv)
	if !ok {
		os.Exit(tests())
	}
	s, err := jsonl.Open(os.Args[1])
	if err == nil {
		err = children[name](s, os.Args[2:])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// Command returns the command that runs child, over a store on dir, in another process of the test's
// binary, whose TestMain calls Main. The process is killed when the test ends.
func Command(t *testing.T, child, dir string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], append([]string{dir}, args...)...)
	cmd.Env = append(os.Environ(), childEnv+"="+child, "GORACE=atexit_sleep_ms=0")
	cmd.Stderr = os.Stderr
	return cmd
}

// Output runs the process that Command describes, and returns its standard output. The test ends when
// the process fails.
func Output(t *testing.T, child, dir string, args ...string) string {
	t.Helper()
	out, err := Command(t, child, dir, args...).Output()
	if err != nil {
		t.Fatalf("child %s: %v", child, err)
	}
	return string(out)
}
