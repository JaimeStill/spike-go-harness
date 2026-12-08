package live_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/standards-lab/go-ai/format/completions"

	"github.com/JaimeStill/spike-go-harness/internal/live"
)

const (
	ledgerFile  = "live-frontier-ledger.jsonl"
	resultsFile = "live-results.jsonl"

	modelURL = "http://model.test/v1"

	limited = `{"max_completion_tokens":1024}`

	childDir  = "LIVE_TEST_DIR"
	childURL  = "LIVE_TEST_URL"
	childSent = 30
)

func TestMain(m *testing.M) {
	dir := os.Getenv(childDir)
	if dir == "" {
		os.Exit(m.Run())
	}
	rt := live.NewSession(dir).Transport(http.DefaultTransport, call(live.Frontier))
	for range childSent {
		_ = post(rt, os.Getenv(childURL), limited)
	}
}

func call(alias live.Alias) live.Call {
	return live.Call{Alias: alias, Format: completions.New(completions.Options{}), Scenario: "scenario", Run: 1}
}

func post(rt http.RoundTripper, url, body string) error {
	resp, err := (&http.Client{Transport: rt}).Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		return err
	}
	_, err = io.Copy(io.Discard, resp.Body)
	if cerr := resp.Body.Close(); err == nil {
		err = cerr
	}
	return err
}

func serve(t *testing.T, handle http.HandlerFunc) (string, *atomic.Int64) {
	t.Helper()
	var arrived atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		arrived.Add(1)
		if handle != nil {
			handle(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL, &arrived
}

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func spend(t *testing.T, dir string, n int) {
	t.Helper()
	write(t, dir, ledgerFile, strings.Repeat(`{"time":"2026-12-07T00:00:00Z","format":"responses","scenario":"s","run":1}`+"\n", n))
}

func wantCounted(t *testing.T, s *live.Session, want int) {
	t.Helper()
	got, err := s.FrontierRequests()
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("the ledger counts %d requests, want %d", got, want)
	}
}

func records(t *testing.T, s *live.Session, want int) []live.Record {
	t.Helper()
	got, err := s.Records()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != want {
		t.Fatalf("the results hold %d records, want %d: %+v", len(got), want, got)
	}
	return got
}

func frames(data ...string) string {
	var b strings.Builder
	for _, d := range data {
		fmt.Fprintf(&b, "data: %s\n\n", d)
	}
	return b.String()
}

var answer = frames(
	`{"id":"c","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"the reply's text"},"finish_reason":null}]}`,
	`{"id":"c","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
	`{"id":"c","model":"m","choices":[],"usage":{"prompt_tokens":40,"completion_tokens":9,"total_tokens":49,"prompt_tokens_details":{"cached_tokens":16},"completion_tokens_details":{"reasoning_tokens":5}}}`,
	`[DONE]`,
)
