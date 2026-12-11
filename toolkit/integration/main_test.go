//go:build integration

package integration_test

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/JaimeStill/spike-go-harness/internal/live"
	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit"
)

var (
	standIn = flag.Bool("standin", false, "play each scenario's script from a loopback server, with a temporary ledger")

	requests *live.Session
	machine  user
	tools    tool.List
	viewer   tool.Tool
)

func TestMain(m *testing.M) {
	flag.Parse()
	code, err := run(m)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	}
	os.Exit(code)
}

func run(m *testing.M) (code int, err error) {
	temp, err := os.MkdirTemp("", "toolkit-live-")
	if err != nil {
		return 1, err
	}
	defer func() { _ = os.RemoveAll(temp) }()
	if machine, err = findUser(); err != nil {
		return 1, err
	}
	home := filepath.Join(temp, "home")
	if err := os.Mkdir(home, 0o700); err != nil {
		return 1, err
	}
	for name, value := range map[string]string{"HOME": home, "PATH": "/usr/bin:/bin"} {
		if err := os.Setenv(name, value); err != nil {
			return 1, err
		}
	}
	closed, err := machine.closed()
	if err != nil {
		return 1, err
	}
	if tools, err = offer(closed); err != nil {
		return 1, err
	}
	kit, err := toolkit.New(closed)
	if err != nil {
		return 1, err
	}
	viewer = kit.View()
	if err := errors.Join(machine.guard(tools), guardView(viewer)); err != nil {
		return 1, fmt.Errorf("no test was run, since a model could read the user's files or use no tool: %w", err)
	}
	dir := machine.state()
	if *standIn {
		dir = filepath.Join(temp, "state")
	}
	requests = live.NewSession(dir)
	code = m.Run()
	return code, requests.Err()
}
