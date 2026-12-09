//go:build integration

package integration_test

import (
	"strings"
	"testing"

	"github.com/JaimeStill/spike-go-harness/lab/integration"
)

func TestConfig_InvalidValueExitsNonzero(t *testing.T) {
	r := integration.Run(t, integration.Options{Env: []string{"LAB_SHUTDOWN_TIMEOUT=soon"}})
	if r.Code == 0 {
		t.Errorf("exit = 0, want nonzero")
	}
	if !strings.HasPrefix(r.Stderr, "config load failed: ") {
		t.Errorf("stderr = %q, want a \"config load failed\" report", r.Stderr)
	}
	if r.Stdout != "" {
		t.Errorf("stdout = %q, want nothing: no app was built", r.Stdout)
	}
}
