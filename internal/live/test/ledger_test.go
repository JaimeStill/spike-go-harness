package live_test

import (
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/internal/live"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/memory"
)

func TestCap_ConcurrentRequests(t *testing.T) {
	dir := t.TempDir()
	url, arrived := serve(t, nil)
	errs := make([]error, live.MaxFrontierRequests+20)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() {
			errs[i] = post(live.NewSession(dir).Transport(http.DefaultTransport, call(live.Frontier)), url, limited)
		})
	}
	wg.Wait()

	refused := 0
	for _, err := range errs {
		switch {
		case errors.Is(err, live.ErrCap):
			refused++
		case err != nil:
			t.Error(err)
		}
	}
	if refused != 20 || arrived.Load() != live.MaxFrontierRequests {
		t.Errorf("%d requests arrived and %d were refused, want %d and 20", arrived.Load(), refused, live.MaxFrontierRequests)
	}
	wantCounted(t, live.NewSession(dir), live.MaxFrontierRequests)
}

func TestCap_SeparateProcesses(t *testing.T) {
	dir := t.TempDir()
	url, arrived := serve(t, nil)
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			cmd := exec.Command(os.Args[0])
			cmd.Env = append(os.Environ(), childDir+"="+dir, childURL+"="+url)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("%v: %s", err, out)
			}
		})
	}
	wg.Wait()

	if arrived.Load() != live.MaxFrontierRequests {
		t.Errorf("%d of 5 processes' %d requests arrived, want %d", arrived.Load(), 5*childSent, live.MaxFrontierRequests)
	}
	wantCounted(t, live.NewSession(dir), live.MaxFrontierRequests)
}

func TestLedger_CountsBeforeSending(t *testing.T) {
	s := live.NewSession(t.TempDir())
	url, _ := serve(t, func(http.ResponseWriter, *http.Request) { wantCounted(t, s, 1) })
	if err := post(s.Transport(http.DefaultTransport, call(live.Frontier)), url, limited); err != nil {
		t.Fatal(err)
	}
}

func TestLedger_CountsRequestWithNoReply(t *testing.T) {
	s := live.NewSession(t.TempDir())
	url, _ := serve(t, func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	if err := post(s.Transport(http.DefaultTransport, call(live.Frontier)), url, limited); err == nil {
		t.Fatal("the request succeeded, want its connection dropped")
	}
	wantCounted(t, s, 1)
	if r := records(t, s, 1)[0]; r.Status != 0 || r.Tokens != nil {
		t.Errorf("record = %+v, want no status and no tokens", r)
	}
}

func TestLedger_AgentIsNotCounted(t *testing.T) {
	dir := t.TempDir()
	spend(t, dir, live.MaxFrontierRequests)
	s := live.NewSession(dir)
	url, arrived := serve(t, nil)
	if err := post(s.Transport(http.DefaultTransport, call(live.Agent)), url, limited); err != nil {
		t.Fatal(err)
	}
	if arrived.Load() != 1 {
		t.Errorf("%d requests arrived, want 1", arrived.Load())
	}
	wantCounted(t, s, live.MaxFrontierRequests)
}

func TestLedger_FailsClosed(t *testing.T) {
	const entry = `{"time":"2026-12-07T00:00:00Z","format":"responses","scenario":"s","run":1}`
	for name, spoil := range map[string]func(t *testing.T, dir string){
		"not JSON":   func(t *testing.T, dir string) { write(t, dir, ledgerFile, "spent 3\n") },
		"cut short":  func(t *testing.T, dir string) { write(t, dir, ledgerFile, entry+"\n"+entry) },
		"blank line": func(t *testing.T, dir string) { write(t, dir, ledgerFile, entry+"\n\n") },
		"no time":    func(t *testing.T, dir string) { write(t, dir, ledgerFile, "{}\n") },
		"unknown member": func(t *testing.T, dir string) {
			write(t, dir, ledgerFile, strings.Replace(entry, "{", `{"count":3,`, 1)+"\n")
		},
		"not a file": func(t *testing.T, dir string) {
			if err := os.Mkdir(filepath.Join(dir, ledgerFile), 0o755); err != nil {
				t.Fatal(err)
			}
		},
		"fewer than the results": func(t *testing.T, dir string) {
			write(t, dir, resultsFile, `{"alias":"frontier"}`+"\n"+`{"alias":"frontier"}`+"\n")
			spend(t, dir, 1)
		},
		"results not JSON": func(t *testing.T, dir string) { write(t, dir, resultsFile, "results\n") },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			spoil(t, dir)
			url, arrived := serve(t, nil)
			err := post(live.NewSession(dir).Transport(http.DefaultTransport, call(live.Frontier)), url, limited)
			if !errors.Is(err, live.ErrLedger) {
				t.Errorf("err = %v, want ErrLedger", err)
			}
			if arrived.Load() != 0 {
				t.Errorf("%d requests arrived, want none", arrived.Load())
			}
		})
	}
}

func ask(t *testing.T, s *live.Session, url string, retries, repeats int) error {
	t.Helper()
	c := call(live.Frontier)
	client, err := ai.New(url, &http.Client{Transport: s.Transport(http.DefaultTransport, c)}, c.Format,
		ai.Options{Retry: ai.RetryPolicy{MaxAttempts: 1 + retries}})
	if err != nil {
		t.Fatal(err)
	}
	a := agent.Agent{Client: client, Model: "m", MaxOutputTokens: 64, MaxCalls: 1, MaxRepeats: repeats}
	hi := protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: "hi"}}}
	asked, err := session.Sessions{Streams: &memory.Streams{}, ScratchDir: t.TempDir()}.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, err := range a.Run(t.Context(), agent.Answer{Session: asked, Input: []protocol.Item{hi}}) {
		if err != nil {
			return err
		}
	}
	return nil
}

func replies(t *testing.T, handlers ...http.HandlerFunc) (string, func() int64) {
	t.Helper()
	var mu sync.Mutex
	next := 0
	url, arrived := serve(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		handle := handlers[min(next, len(handlers)-1)]
		next++
		mu.Unlock()
		handle(w, r)
	})
	return url, arrived.Load
}

func unavailable(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusServiceUnavailable)
}

func broken(w http.ResponseWriter, _ *http.Request) {
	text, _, _ := strings.Cut(answer, "\n\n")
	_, _ = io.WriteString(w, text+"\n\n")
}

func whole(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, answer) }

func TestLedger_CountsRetriesAndRepeats(t *testing.T) {
	for name, tc := range map[string]struct {
		retries, repeats int
		first            http.HandlerFunc
	}{
		"retry":  {retries: 1, first: unavailable},
		"repeat": {repeats: 1, first: broken},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			s := live.NewSession(dir)
			url, arrived := replies(t, tc.first, whole)
			if err := ask(t, s, url, tc.retries, tc.repeats); err != nil {
				t.Fatal(err)
			}
			if arrived() != 2 {
				t.Errorf("%d requests arrived, want 2", arrived())
			}
			wantCounted(t, s, 2)
			records(t, s, 2)
		})
		t.Run(name+" at the cap", func(t *testing.T) {
			dir := t.TempDir()
			spend(t, dir, live.MaxFrontierRequests-1)
			url, arrived := replies(t, tc.first, whole)
			if err := ask(t, live.NewSession(dir), url, tc.retries, tc.repeats); !errors.Is(err, live.ErrCap) {
				t.Errorf("err = %v, want ErrCap", err)
			}
			if arrived() != 1 {
				t.Errorf("%d requests arrived, want 1", arrived())
			}
		})
	}
}
