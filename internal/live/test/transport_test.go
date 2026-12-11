package live_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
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

func TestTransport_OutputLimitOfCapabilityModels(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		sent bool
	}{
		"none":   {`{}`, true},
		"within": {`{"max_completion_tokens":1024}`, true},
		"above":  {`{"max_completion_tokens":1025}`, false},
		"null":   {`{"max_completion_tokens":null}`, false},
	} {
		for _, alias := range []live.Alias{live.Vision, live.Audio} {
			t.Run(name+" to "+string(alias), func(t *testing.T) {
				url, arrived := serve(t, nil)
				err := post(live.NewSession(t.TempDir()).Transport(http.DefaultTransport, call(alias)), url, tc.body)
				if tc.sent && (err != nil || arrived.Load() != 1) {
					t.Errorf("err = %v with %d requests arrived, want it sent", err, arrived.Load())
				}
				if !tc.sent && (!errors.Is(err, live.ErrOutputLimit) || arrived.Load() != 0) {
					t.Errorf("err = %v with %d requests arrived, want ErrOutputLimit and none", err, arrived.Load())
				}
			})
		}
	}
}

func TestTransport_RequiresItsInputs(t *testing.T) {
	for name, tc := range map[string]struct {
		base http.RoundTripper
		call live.Call
		want string
	}{
		"no base":          {nil, call(live.Frontier), "base transport"},
		"no format":        {http.DefaultTransport, live.Call{Alias: live.Frontier}, "Call.Format"},
		"no alias":         {http.DefaultTransport, call(""), "Call.Alias"},
		"an unknown alias": {http.DefaultTransport, call("Frontier"), "Call.Alias"},
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if got := fmt.Sprint(recover()); !strings.HasPrefix(got, "live: ") || !strings.Contains(got, tc.want) {
					t.Errorf("panic = %s, want one naming the %s", got, tc.want)
				}
			}()
			live.NewSession(t.TempDir()).Transport(tc.base, tc.call)
		})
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

func TestTransport_OverflowOfAnyStopsAll(t *testing.T) {
	overflowing := []live.Alias{live.Agent, live.Vision, live.Audio}
	azure, _ := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("x-gateway-overflow", "azure")
	})
	for _, first := range overflowing {
		t.Run(string(first), func(t *testing.T) {
			s := live.NewSession(t.TempDir())
			url, arrived := serve(t, nil)
			if err := post(s.Transport(http.DefaultTransport, call(first)), azure, limited); !errors.Is(err, live.ErrOverflow) || !strings.Contains(err.Error(), string(first)) {
				t.Errorf("err = %v, want ErrOverflow naming %s", err, first)
			}
			for _, later := range overflowing {
				if err := post(s.Transport(http.DefaultTransport, call(later)), url, limited); !errors.Is(err, live.ErrOverflow) {
					t.Errorf("%s after it: err = %v, want ErrOverflow", later, err)
				}
			}
			if arrived.Load() != 0 {
				t.Errorf("%d requests arrived after the overflow, want none", arrived.Load())
			}
			if err := post(s.Transport(http.DefaultTransport, call(live.Frontier)), url, limited); !errors.Is(err, live.ErrOverflow) || arrived.Load() != 0 {
				t.Errorf("frontier after it: err = %v with %d requests arrived, want ErrOverflow and none sent", err, arrived.Load())
			}
			if spent, err := s.FrontierRequests(); err != nil || spent != 0 {
				t.Errorf("FrontierRequests() = %d, %v, want the refused request uncounted", spent, err)
			}
		})
	}
}

func TestTransport_AnotherAliasesAddress(t *testing.T) {
	all := []live.Alias{live.Agent, live.Vision, live.Audio, live.Frontier}
	for _, alias := range all {
		for _, at := range all {
			t.Run(string(alias)+" at "+string(at), func(t *testing.T) {
				url, arrived := serve(t, nil)
				err := post(live.NewSession(t.TempDir()).Transport(http.DefaultTransport, call(alias)), url+"/"+string(at)+"/v1/chat/completions", limited)
				if alias == at || alias == live.Frontier {
					if err != nil || arrived.Load() != 1 {
						t.Errorf("err = %v with %d requests arrived, want it sent", err, arrived.Load())
					}
					return
				}
				if !errors.Is(err, live.ErrAddress) || !strings.Contains(err.Error(), alias.Variable()) {
					t.Errorf("err = %v, want ErrAddress naming %s", err, alias.Variable())
				}
				if arrived.Load() != 0 {
					t.Errorf("%d requests arrived, want none", arrived.Load())
				}
			})
		}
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

func inMemory(t *testing.T, handle http.HandlerFunc) http.RoundTripper {
	t.Helper()
	return httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		handle(w, r)
	})).Client().Transport
}

func TestRecord_Waits(t *testing.T) {
	const headers, short, long = 2 * time.Second, 3 * time.Second, 7 * time.Second
	for name, tc := range map[string]struct{ first, gap time.Duration }{
		"between bytes":    {short, long},
		"before the first": {long, short},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			synctest.Test(t, func(t *testing.T) {
				s := live.NewSession(dir)
				base := inMemory(t, func(w http.ResponseWriter, _ *http.Request) {
					time.Sleep(headers)
					flush(t, w)
					time.Sleep(tc.first)
					_, _ = io.WriteString(w, answer[:40])
					flush(t, w)
					time.Sleep(tc.gap)
					_, _ = io.WriteString(w, answer[40:])
				})
				sent := time.Now()
				if err := post(s.Transport(base, call(live.Agent)), modelURL, limited); err != nil {
					t.Fatal(err)
				}
				got := records(t, s, 1)[0]
				if want := (live.Tokens{Input: 40, Cached: 16, Output: 9, Reasoning: 5}); got.Tokens == nil || *got.Tokens != want {
					t.Errorf("tokens = %+v, want %+v", got.Tokens, want)
				}
				if !got.Time.Equal(sent) {
					t.Errorf("time = %s, want when it was sent, %s", got.Time, sent)
				}
				got.Time, got.Tokens = time.Time{}, nil
				want := live.Record{
					Alias: live.Agent, Format: "chat/completions", Scenario: "scenario", Run: 1, Status: http.StatusOK,
					HeadersMS: headers.Milliseconds(), SilenceMS: long.Milliseconds(), TotalMS: (headers + short + long).Milliseconds(),
				}
				if got != want {
					t.Errorf("record = %+v, want %+v", got, want)
				}
			})
		})
	}
}

func TestRecord_TokensOfAWholeReply(t *testing.T) {
	s := live.NewSession(t.TempDir())
	url, _ := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = io.WriteString(w, `{"id":"c","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"the reply's text"},"finish_reason":"stop"}],`+
			`"usage":{"prompt_tokens":40,"completion_tokens":9,"total_tokens":49}}`)
	})
	if err := post(s.Transport(http.DefaultTransport, call(live.Vision)), url, `{}`); err != nil {
		t.Fatal(err)
	}
	if got := records(t, s, 1)[0]; got.Alias != live.Vision || got.Tokens == nil || *got.Tokens != (live.Tokens{Input: 40, Output: 9}) {
		t.Errorf("record = %+v with tokens %+v, want vision's 40 and 9", got, got.Tokens)
	}
}

func TestRecord_LeavesOutReadersTime(t *testing.T) {
	const handling = time.Minute
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		s := live.NewSession(dir)
		client := http.Client{Transport: s.Transport(inMemory(t, whole), call(live.Agent))}
		resp, err := client.Post(modelURL, "application/json", strings.NewReader(limited))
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
		if r := records(t, s, 1)[0]; r.SilenceMS != 0 || r.TotalMS != handling.Milliseconds() {
			t.Errorf("record = %+v, want the reader's %s in its total and no silence", r, handling)
		}
	})
}

func TestRecord_SilenceCutShort(t *testing.T) {
	const idle = time.Minute
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		s := live.NewSession(dir)
		base := inMemory(t, func(w http.ResponseWriter, r *http.Request) {
			broken(w, r)
			flush(t, w)
			<-r.Context().Done()
		})
		c := call(live.Agent)
		client, err := ai.New(modelURL, &http.Client{Transport: s.Transport(base, c)}, c.Format, ai.Options{StreamIdleTimeout: idle})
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
		if r := records(t, s, 1)[0]; r.SilenceMS != idle.Milliseconds() || r.Tokens != nil {
			t.Errorf("record = %+v, want a silence of %s and no tokens", r, idle)
		}
	})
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
