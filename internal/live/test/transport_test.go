package live_test

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/format"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-ai/format/messages"
	"github.com/standards-lab/go-ai/format/responses"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/internal/live"
)

func TestTransport_OutputLimit(t *testing.T) {
	chat := completions.New(completions.Options{})
	resp := responses.New(responses.Options{})
	msgs := messages.New(messages.Options{})
	for name, tc := range map[string]struct {
		format format.Format
		body   string
		sent   bool
	}{
		"completions":            {chat, `{"max_completion_tokens":1024}`, true},
		"responses":              {resp, `{"max_output_tokens":16}`, true},
		"messages":               {msgs, `{"max_tokens":1}`, true},
		"none":                   {chat, `{}`, false},
		"above":                  {chat, `{"max_completion_tokens":1025}`, false},
		"zero":                   {chat, `{"max_completion_tokens":0}`, false},
		"null":                   {chat, `{"max_completion_tokens":null}`, false},
		"a string":               {chat, `{"max_completion_tokens":"16"}`, false},
		"another format's":       {resp, `{"max_tokens":16}`, false},
		"set twice":              {chat, `{"max_completion_tokens":16,"max_completion_tokens":9000}`, false},
		"no body":                {chat, ``, false},
		"responses, above":       {resp, `{"max_output_tokens":1025}`, false},
		"messages, above":        {msgs, `{"max_tokens":1025}`, false},
		"completions, as a list": {chat, `[1024]`, false},
	} {
		for _, alias := range []live.Alias{live.Agent, live.Frontier} {
			t.Run(name+" to "+string(alias), func(t *testing.T) {
				s := live.NewSession(t.TempDir())
				url, arrived := serve(t, nil)
				c := call(alias)
				c.Format = tc.format
				err := post(s.Transport(http.DefaultTransport, c), url, tc.body)
				if tc.sent {
					if err != nil || arrived.Load() != 1 {
						t.Errorf("err = %v with %d requests arrived, want it sent", err, arrived.Load())
					}
					return
				}
				if !errors.Is(err, live.ErrOutputLimit) || arrived.Load() != 0 {
					t.Errorf("err = %v with %d requests arrived, want ErrOutputLimit and none", err, arrived.Load())
				}
				wantCounted(t, s, 0)
			})
		}
	}
}

func TestTransport_OverflowStopsAgent(t *testing.T) {
	dir := t.TempDir()
	s := live.NewSession(dir)
	url, arrived := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("x-gateway-overflow", "azure")
	})
	agents := func() http.RoundTripper { return s.Transport(http.DefaultTransport, call(live.Agent)) }
	for range 2 {
		if err := post(agents(), url, limited); !errors.Is(err, live.ErrOverflow) || !strings.Contains(err.Error(), "overflowed to Azure") {
			t.Errorf("err = %v, want ErrOverflow", err)
		}
	}
	if arrived.Load() != 1 {
		t.Errorf("%d requests arrived, want the first alone", arrived.Load())
	}
	if r := records(t, s, 1)[0]; r.Overflow != "azure" || r.Status != http.StatusOK {
		t.Errorf("record = %+v, want a 200 that overflowed to azure", r)
	}

	s = live.NewSession(dir)
	_ = post(agents(), url, limited)
	if arrived.Load() != 2 {
		t.Errorf("%d requests arrived, want a new run to send its own", arrived.Load())
	}
}

func TestTransport_AgentAtFrontierAddress(t *testing.T) {
	url, arrived := serve(t, nil)
	s := live.NewSession(t.TempDir())
	err := post(s.Transport(http.DefaultTransport, call(live.Agent)), url+"/frontier/v1/chat/completions", limited)
	if !errors.Is(err, live.ErrAddress) || !strings.Contains(err.Error(), "AI_AGENT_BASE_URL") {
		t.Errorf("err = %v, want ErrAddress naming AI_AGENT_BASE_URL", err)
	}
	if arrived.Load() != 0 {
		t.Errorf("%d requests arrived, want none", arrived.Load())
	}
}

func TestTransport_UnwritableResults(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, resultsFile), 0o755); err != nil {
		t.Fatal(err)
	}
	url, arrived := serve(t, nil)
	for _, alias := range []live.Alias{live.Agent, live.Frontier} {
		if err := post(live.NewSession(dir).Transport(http.DefaultTransport, call(alias)), url, limited); err == nil {
			t.Errorf("%s: the request was sent, want it refused", alias)
		}
	}
	if arrived.Load() != 0 {
		t.Errorf("%d requests arrived, want none", arrived.Load())
	}
}

func TestSession_ErrReportsLostRecord(t *testing.T) {
	dir := t.TempDir()
	s := live.NewSession(dir)
	url, _ := serve(t, func(http.ResponseWriter, *http.Request) {
		path := filepath.Join(dir, resultsFile)
		if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o755)); err != nil {
			t.Error(err)
		}
	})
	if err := post(s.Transport(http.DefaultTransport, call(live.Agent)), url, limited); err != nil {
		t.Fatal(err)
	}
	if s.Err() == nil {
		t.Error("Err = nil, want the record's failure")
	}
}

func flush(t *testing.T, w http.ResponseWriter) {
	t.Helper()
	if err := http.NewResponseController(w).Flush(); err != nil {
		t.Error(err)
	}
}

func TestRecord_Waits(t *testing.T) {
	const headers, first, gap = 60 * time.Millisecond, 90 * time.Millisecond, 180 * time.Millisecond
	for name, tc := range map[string]struct{ first, gap, want time.Duration }{
		"between bytes":    {first, gap, gap},
		"before the first": {gap, first, gap},
	} {
		t.Run(name, func(t *testing.T) {
			s := live.NewSession(t.TempDir())
			url, _ := serve(t, func(w http.ResponseWriter, _ *http.Request) {
				time.Sleep(headers)
				flush(t, w)
				time.Sleep(tc.first)
				_, _ = io.WriteString(w, answer[:40])
				flush(t, w)
				time.Sleep(tc.gap)
				_, _ = io.WriteString(w, answer[40:])
			})
			if err := post(s.Transport(http.DefaultTransport, call(live.Agent)), url, limited); err != nil {
				t.Fatal(err)
			}
			r := records(t, s, 1)[0]
			sum := (headers + tc.first + tc.gap).Milliseconds()
			if r.HeadersMS < headers.Milliseconds() || r.SilenceMS < tc.want.Milliseconds() || r.TotalMS < sum {
				t.Errorf("record = %+v, want waits of at least %s, %s, and %dms", r, headers, tc.want, sum)
			}
			if r.SilenceMS >= r.TotalMS-r.HeadersMS {
				t.Errorf("silence %dms is the whole body's time, want its longest wait alone", r.SilenceMS)
			}
			if r.Status != http.StatusOK || r.Alias != live.Agent || r.Format != "chat/completions" || r.Scenario != "scenario" || r.Run != 1 || r.Time.IsZero() {
				t.Errorf("record = %+v, want what its call says", r)
			}
			if want := (live.Tokens{Input: 40, Cached: 16, Output: 9, Reasoning: 5}); r.Tokens == nil || *r.Tokens != want {
				t.Errorf("tokens = %+v, want %+v", r.Tokens, want)
			}
		})
	}
}

func TestRecord_LeavesOutReadersTime(t *testing.T) {
	const handling = 400 * time.Millisecond
	s := live.NewSession(t.TempDir())
	url, _ := serve(t, whole)
	client := http.Client{Transport: s.Transport(http.DefaultTransport, call(live.Agent))}
	resp, err := client.Post(url, "application/json", strings.NewReader(limited))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(resp.Body, make([]byte, 10)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(handling)
	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		t.Fatal(err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
	r := records(t, s, 1)[0]
	if r.SilenceMS >= handling.Milliseconds() || r.TotalMS < handling.Milliseconds() {
		t.Errorf("record = %+v, want the reader's %s in its total and not its silence", r, handling)
	}
}

func TestRecord_SilenceCutShort(t *testing.T) {
	const idle = 100 * time.Millisecond
	s := live.NewSession(t.TempDir())
	url, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		broken(w, r)
		flush(t, w)
		<-r.Context().Done()
	})
	c := call(live.Agent)
	client, err := ai.New(url, &http.Client{Transport: s.Transport(http.DefaultTransport, c)}, c.Format, ai.Options{StreamIdleTimeout: idle})
	if err != nil {
		t.Fatal(err)
	}
	req := &protocol.Request{Model: "m", MaxOutputTokens: 16, Input: []protocol.Item{
		protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: "hi"}}},
	}}
	for _, e := range client.GenerateStream(t.Context(), req) {
		err = e
	}
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("err = %v, want the idle timeout's", err)
	}
	if r := records(t, s, 1)[0]; r.SilenceMS < idle.Milliseconds() || r.Tokens != nil {
		t.Errorf("record = %+v, want a silence of at least %s and no tokens", r, idle)
	}
}

func TestFiles_HoldNoSecretOrText(t *testing.T) {
	const token, prompt = "s3cret-token", "the prompt's text"
	dir := t.TempDir()
	s := live.NewSession(dir)
	url, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("Authorization = %q, want the token sent", r.Header.Get("Authorization"))
		}
		whole(w, r)
	})
	for _, alias := range []live.Alias{live.Agent, live.Frontier} {
		req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(`{"max_completion_tokens":16,"messages":"`+prompt+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := s.Transport(http.DefaultTransport, call(alias)).RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}
	records(t, s, 2)
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Errorf("the session wrote %d files, want its ledger and its results", len(files))
	}
	for _, f := range files {
		text, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, private := range []string{token, "Bearer", "Authorization", prompt, "the reply's text", url} {
			if strings.Contains(string(text), private) {
				t.Errorf("%s holds %q", f.Name(), private)
			}
		}
	}
}
