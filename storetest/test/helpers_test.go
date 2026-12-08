package storetest_test

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
)

const brokenEnv = "STORETEST_BROKEN"

type broken[B any] struct {
	name    string
	backend func() B
	failing string
	stalls  bool
}

func catches[B any](t *testing.T, all []broken[B], run func(*testing.T, func(*testing.T) B)) {
	t.Helper()
	if name, ok := os.LookupEnv(brokenEnv); ok {
		for _, b := range all {
			if b.name == name {
				run(t, func(*testing.T) B { return b.backend() })
				return
			}
		}
		t.Fatalf("no broken backend named %q", name)
	}
	parent := t.Name()
	for _, b := range all {
		t.Run(b.name, func(t *testing.T) {
			t.Parallel()
			args := []string{"-test.v", "-test.run=^" + parent + "$/^" + b.failing + "$"}
			if b.stalls {
				args = append(args, "-test.timeout=4s")
			}
			cmd := exec.CommandContext(t.Context(), os.Args[0], args...)
			cmd.Env = append(os.Environ(), brokenEnv+"="+b.name, "GORACE=atexit_sleep_ms=0")
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if err != nil && !errors.As(err, &exit) {
				t.Fatalf("running the suite in a child process: %v", err)
			}
			if err == nil || !strings.Contains(string(out), "--- FAIL: "+parent+"/"+b.failing+" ") {
				t.Errorf("%s didn't fail over a backend that %s:\n%s", b.failing, b.name, out)
			}
			if b.stalls && !strings.Contains(string(out), "still blocked after") && !strings.Contains(string(out), "context deadline exceeded") {
				t.Errorf("%s didn't report the stall of a backend that %s:\n%s", b.failing, b.name, out)
			}
		})
	}
}
