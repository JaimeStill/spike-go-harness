//go:build integration

package integration_test

import (
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/JaimeStill/spike-go-harness/internal/live"
)

var (
	standIn = flag.Bool("standin", false, "answer both aliases from a scripted loopback server, with a temporary ledger")

	requests *live.Session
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

func run(m *testing.M) (int, error) {
	dir := filepath.Join("..", ".agent", "state")
	if *standIn {
		temp, err := os.MkdirTemp("", "standin")
		if err != nil {
			return 1, err
		}
		defer func() { _ = os.RemoveAll(temp) }()
		srv := httptest.NewServer(http.HandlerFunc(serveStandIn))
		defer srv.Close()
		for name, value := range map[string]string{
			live.Agent.Variable():    srv.URL + "/agent/v1",
			live.Frontier.Variable(): srv.URL + "/frontier/v1",
			live.TokenVariable:       standInToken,
		} {
			if err := os.Setenv(name, value); err != nil {
				return 1, err
			}
		}
		dir = temp
	}
	requests = live.NewSession(dir)
	code := m.Run()
	return code, requests.Err()
}
