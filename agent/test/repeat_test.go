package agent_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/format"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-ai/format/messages"
	"github.com/standards-lab/go-ai/format/responses"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const (
	timeoutName = "http.Client.Timeout"
	timeoutHint = "StreamIdleTimeout"
)

func ended(r aitest.RawReply, frames int) aitest.RawReply {
	r.Frames = r.Frames[:frames:frames]
	return r
}

func dropped(r aitest.RawReply, frames int) aitest.RawReply {
	r = ended(r, frames)
	r.Header = http.Header{"Content-Length": {"1000000"}}
	return r
}

func silent(r aitest.RawReply, frames int) aitest.RawReply {
	r.Hold, r.HoldAfter = new(aitest.Gate), frames
	return r
}

func with(f format.Format, opts ai.Options) connect {
	return func(url string, hc *http.Client) (*ai.Client, error) {
		return ai.New(url, hc, f, opts)
	}
}

func inMemoryModel(t *testing.T, replies ...aitest.RawReply) (*http.Transport, func() []aitest.Request) {
	t.Helper()
	var mu sync.Mutex
	var reqs []aitest.Request
	s := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		mu.Lock()
		reqs = append(reqs, aitest.Request{Path: r.URL.Path, Body: body})
		reply := replies[min(len(reqs), len(replies))-1]
		mu.Unlock()
		if reply.Frames != nil {
			frames := reply.Frames
			if reply.Hold != nil {
				frames = frames[:reply.HoldAfter]
			}
			for _, f := range frames {
				_, _ = fmt.Fprintf(w, "data: %s\n\n", f.Data)
			}
			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Error(err)
			}
		}
		if reply.Frames == nil || reply.Hold != nil {
			<-r.Context().Done()
		}
	}))
	return s.Client().Transport.(*http.Transport), func() []aitest.Request {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(reqs)
	}
}

func sameRequest(t *testing.T, a, b []byte) {
	t.Helper()
	if !bytes.Equal(a, b) {
		t.Errorf("the repeat sent %s, want the same request, %s", b, a)
	}
}

type streamed struct {
	format format.Format
	reply  aitest.RawReply
}

func streamedFormats() map[string]streamed {
	return map[string]streamed{
		"completions": {completions.New(completions.Options{}), chatFrames("stop", chatText)},
		"responses":   {responses.New(responses.Options{}), responsesFrames("completed", "null", responsesText)},
		"messages":    {messages.New(messages.Options{}), messagesFrames("end_turn", messagesText)},
	}
}

var breakPoints = map[string]int{"before its first event": 0, "part way": 1}

func checkSentAgain(t *testing.T, client *ai.Client, reqs func() []aitest.Request, frames int) (agent.Repeat, agent.Turn) {
	t.Helper()
	befores := 0
	in := hi(t)
	before := func(context.Context, int) ([]protocol.Item, error) {
		befores++
		return []protocol.Item{user("queued")}, nil
	}
	r := answered(t, agent.Agent{
		Hooks:  beforeModel(before),
		Client: client, Model: "agent", MaxCalls: 1, MaxRepeats: 1, MaxOutputTokens: 64,
	}.Run(t.Context(), in))
	want := []string{"start run", "appended 2", "repeat 1", "model 1", "appended 3", "turn 1", "answer"}
	if frames > 0 {
		want = slices.Insert(want, 2, "model 1")
	}
	if got := kinds(r); !slices.Equal(got, want) {
		t.Fatalf("events = %q, want %q", got, want)
	}
	if len(reqs()) != 2 || befores != 1 {
		t.Fatalf("requests %d, hook calls %d, want 2 and 1", len(reqs()), befores)
	}
	sameRequest(t, reqs()[0].Body, reqs()[1].Body)
	turn := r.turns[0]
	want = []string{"hi", "queued", "Done."}
	if got := texts(in.Session.Items()); !slices.Equal(got, want) {
		t.Errorf("the session holds %q, want %q and nothing of the broken reply", got, want)
	}
	if len(turn.Input) != 1 || len(turn.Output) != 1 || r.result.Response.OutputText() != "Done." {
		t.Errorf("turn = %+v, want the item the hook added once and the completed reply alone", turn)
	}
	return r.repeats[0], turn
}

func TestABrokenStreamIsSentAgain(t *testing.T) {
	breaks := map[string]func(aitest.RawReply, int) aitest.RawReply{"dropped": dropped, "ended": ended}
	for wire, f := range streamedFormats() {
		for name, broken := range breaks {
			for at, frames := range breakPoints {
				t.Run(wire+" "+name+" "+at, func(t *testing.T) {
					client, reqs := serveOver(t, with(f.format, ai.Options{}), broken(f.reply, frames), f.reply)
					repeat, _ := checkSentAgain(t, client, reqs, frames)
					if !errors.Is(repeat.Cause, io.ErrUnexpectedEOF) || errors.Is(repeat.Cause, os.ErrDeadlineExceeded) {
						t.Errorf("cause = %v, want the break's, not a silence's", repeat.Cause)
					}
				})
			}
		}
	}
}

func TestASilentStreamIsSentAgain(t *testing.T) {
	const idle = time.Minute
	for wire, f := range streamedFormats() {
		for at, frames := range breakPoints {
			t.Run(wire+" "+at, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					rt, reqs := inMemoryModel(t, silent(f.reply, frames), f.reply)
					client, err := ai.New("http://model.test/v1", &http.Client{Transport: rt}, f.format, ai.Options{StreamIdleTimeout: idle})
					if err != nil {
						t.Fatal(err)
					}
					repeat, turn := checkSentAgain(t, client, reqs, frames)
					if !errors.Is(repeat.Cause, io.ErrUnexpectedEOF) || !errors.Is(repeat.Cause, os.ErrDeadlineExceeded) {
						t.Errorf("cause = %v, want the silence's", repeat.Cause)
					}
					if turn.Took != idle {
						t.Errorf("took %v, want the silent reply's %v counted", turn.Took, idle)
					}
				})
			})
		}
	}
}

func TestMaxRepeatsLimitsEachModelCall(t *testing.T) {
	for limit, requests := range map[int]int{0: 1, 1: 2, 2: 3} {
		client, reqs := serve(t, dropped(textReply(t, "Par"), 2))
		r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, MaxRepeats: limit}.Run(t.Context(), hi(t)))
		if !errors.Is(r.err, io.ErrUnexpectedEOF) || errors.Is(r.err, agent.ErrMaxCalls) {
			t.Errorf("limit %d: error = %v, want the last break's", limit, r.err)
		}
		if len(reqs()) != requests || len(r.repeats) != limit || len(r.turns) != 0 {
			t.Errorf("limit %d: requests %d, repeats %d, turns %d, want %d, %d, and none",
				limit, len(reqs()), len(r.repeats), len(r.turns), requests, limit)
		}
		if got := kinds(r); !slices.Equal(got[len(got)-3:], []string{"model 1", "appended 1", "answer failed"}) {
			t.Errorf("limit %d: events = %q, want the last broken reply's own, the End's Appended, and the answer's end last", limit, got)
		}
	}
}

func TestTheNextModelCallHasItsOwnRepeats(t *testing.T) {
	calls, done := toolReply(t, call{"c1", "lookup", `{}`}), textReply(t, "done")
	client, reqs := serve(t, dropped(calls, 2), calls, dropped(done, 2), done)
	var looked []string
	r := answered(t, agent.Agent{
		Client: client, Model: "agent", MaxCalls: 2, MaxRepeats: 1, Trusted: sources(lookup(&looked)),
	}.Run(t.Context(), hi(t)))
	want := []string{
		"start run", "appended 1", "model 1", "repeat 1", "model 1", "appended 2", "call c1", "appended 1", "result c1", "turn 1",
		"model 2", "repeat 2", "model 2", "appended 3", "turn 2", "answer",
	}
	if got := kinds(r); !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}
	if len(looked) != 1 || len(reqs()) != 4 {
		t.Fatalf("tool runs %d, requests %d, want 1 and 4", len(looked), len(reqs()))
	}
	if n := len(reqs()[3].Messages); n != 3 {
		t.Errorf("the last request has %d messages, want the user's, the call, and its output", n)
	}
	if u := r.turns[1].Usage; u.InputTokens != 10 || u.OutputTokens != 5 {
		t.Errorf("usage = %+v, want the completed reply's alone", u)
	}
}

func TestAForcedModelCallIsRepeatedForced(t *testing.T) {
	calls := toolReply(t, call{"c1", "submit", `{}`})
	client, reqs := serve(t, dropped(calls, 2), calls)
	var submitted []string
	r := answered(t, agent.Agent{
		Client: client, Model: "agent", MaxCalls: 1, MaxRepeats: 1, FinalTool: "submit", Trusted: sources(submit(&submitted)),
	}.Run(t.Context(), hi(t)))
	checkRequired(t, reqs(), 2)
	checkFinal(t, r.result, "c1", "submitted")
	if len(submitted) != 1 || len(r.repeats) != 1 {
		t.Errorf("final tool runs %d, repeats %d, want one of each", len(submitted), len(r.repeats))
	}
}

func TestNoOtherFailureIsSentAgain(t *testing.T) {
	undecodable := textReply(t, "never")
	undecodable.Frames = []aitest.Frame{undecodable.Frames[0], {Data: `{"id":"chatcmpl-1","choices":[`}}
	failed := textReply(t, "never")
	failed.Frames = []aitest.Frame{failed.Frames[0], {Data: `{"error":{"message":"out of memory","code":"server_error"}}`}}
	similar := textReply(t, "never")
	similar.Frames = []aitest.Frame{similar.Frames[0], {Data: `{"error":{"code":500,"message":"The model produced output that is empty","type":"server_error"}}`}}
	cases := map[string]struct {
		reply aitest.RawReply
		text  string
	}{
		"a 500 like a parse error": {aitest.RawReply{Status: http.StatusInternalServerError,
			Body: []byte(`{"error":{"code":500,"message":"The model produced output that is empty","type":"server_error"}}`)}, "output that is empty"},
		"a parse error's text in another status": {unparsed(http.StatusBadRequest, "peg-native"), parseStem},
		"a failed response like a parse error":   {similar, "output that is empty"},
		"an error status":                        {aitest.RawReply{Status: http.StatusInternalServerError, Body: []byte(`{"error":{"message":"down"}}`)}, "down"},
		"a failed response":                      {failed, "response failed"},
		"an incomplete response":                 {reply(t, "length", "Par"), "response incomplete"},
		"an undecodable event":                   {undecodable, "decode chunk"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client, reqs := serve(t, c.reply)
			r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, MaxRepeats: 2}.Run(t.Context(), hi(t)))
			if r.err == nil || !strings.Contains(r.err.Error(), c.text) || len(r.repeats) != 0 || len(reqs()) != 1 {
				t.Errorf("error %v after %d repeats and %d requests, want %q after none and one", r.err, len(r.repeats), len(reqs()), c.text)
			}
		})
	}
	t.Run("a connection closed within the reply's headers", func(t *testing.T) {
		var requests atomic.Int32
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests.Add(1)
			conn, _, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\n")
			_ = conn.Close()
		}))
		t.Cleanup(s.Close)
		r := collect(t, agent.Agent{Client: dial(t, s.URL, nil), Model: "agent", MaxCalls: 1, MaxRepeats: 2}.Run(t.Context(), hi(t)))
		if _, ok := errors.AsType[*url.Error](r.err); !ok || !errors.Is(r.err, io.ErrUnexpectedEOF) {
			t.Errorf("error = %v, want the request's, matching io.ErrUnexpectedEOF", r.err)
		}
		if len(r.events) != 4 || !slices.Equal(kinds(r), []string{"start run", "appended 1", "answer failed"}) || requests.Load() != 1 {
			t.Errorf("events %q and %d requests, want the start, the Appendeds of the Begin and the End, and the answer's end alone, and one", kinds(r), requests.Load())
		}
	})
	t.Run("a token source's failure", func(t *testing.T) {
		tokens := 0
		client, reqs := serveOver(t, with(completions.New(completions.Options{}), ai.Options{
			Token: func(context.Context) (string, error) {
				tokens++
				return "", io.ErrUnexpectedEOF
			},
		}), textReply(t, "never"))
		r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, MaxRepeats: 2}.Run(t.Context(), hi(t)))
		if !errors.Is(r.err, io.ErrUnexpectedEOF) || len(r.events) != 4 || !slices.Equal(kinds(r), []string{"start run", "appended 1", "answer failed"}) || tokens != 1 || len(reqs()) != 0 {
			t.Errorf("error %v, events %q, %d tokens, %d requests, want the source's after one token, and the start, the Appendeds of the Begin and the End, and the answer's end alone", r.err, kinds(r), tokens, len(reqs()))
		}
	})
}

type lagging struct {
	http.RoundTripper
	lag time.Duration
}

func (l lagging) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := l.RoundTripper.RoundTrip(req)
	if err != nil {
		time.Sleep(l.lag)
		return nil, err
	}
	resp.Body = laggingBody{resp.Body, l.lag}
	return resp, nil
}

type laggingBody struct {
	io.ReadCloser
	lag time.Duration
}

func (b laggingBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil {
		time.Sleep(b.lag)
	}
	return n, err
}

func TestATimeoutIsNotRepeated(t *testing.T) {
	const url = "http://model.test/v1"
	midReply, noHeaders := silent(textReply(t, "Par"), 2), aitest.RawReply{}
	cases := map[string]struct {
		reply         aitest.RawReply
		total, header time.Duration
		caller, token time.Duration
		lag           time.Duration
		text          string
		named         bool
	}{
		"the client's, part way":                 {reply: midReply, total: time.Second, text: "Par", named: true},
		"the client's, before the headers":       {reply: noHeaders, total: time.Second, named: true},
		"the transport's, for the headers":       {reply: noHeaders, header: time.Second},
		"the caller's, part way":                 {reply: midReply, caller: time.Second, total: time.Minute, text: "Par"},
		"the caller's, before the headers":       {reply: noHeaders, caller: time.Second, total: time.Minute},
		"the caller's, the client's passing too": {reply: noHeaders, caller: time.Second, total: 2 * time.Second, lag: 2 * time.Second},
		"the token source's own client's":        {reply: noHeaders, token: time.Second},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rt, reqs := inMemoryModel(t, c.reply)
				rt.ResponseHeaderTimeout = c.header
				late := lagging{rt, max(c.lag, time.Nanosecond)}
				opts := ai.Options{}
				if c.token > 0 {
					opts.Token = func(context.Context) (string, error) {
						resp, err := (&http.Client{Timeout: c.token, Transport: late}).Post(url+"/token", "application/json", nil)
						if err != nil {
							return "", err
						}
						return "never", resp.Body.Close()
					}
				}
				client, err := ai.New(url, &http.Client{Timeout: c.total, Transport: late}, completions.New(completions.Options{}), opts)
				if err != nil {
					t.Fatal(err)
				}
				ctx := t.Context()
				if c.caller > 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, c.caller)
					defer cancel()
				}
				r := collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, MaxRepeats: 2}.Run(ctx, hi(t)))
				if !errors.Is(r.err, context.DeadlineExceeded) {
					t.Fatalf("error = %v, want the timeout's", r.err)
				}
				for _, part := range []string{timeoutName, timeoutHint} {
					if got := strings.Contains(r.err.Error(), part); got != c.named {
						t.Errorf("error %q names %s: %v, want %v", r.err, part, got, c.named)
					}
				}
				if len(r.repeats) != 0 || len(reqs()) != 1 || r.deltas != c.text {
					t.Errorf("repeats %d, requests %d, text %q, want none, 1, and %q", len(r.repeats), len(reqs()), r.deltas, c.text)
				}
			})
		})
	}
}

func TestEndingTheAnswerAtARepeatSendsNothingMore(t *testing.T) {
	for _, leave := range []bool{false, true} {
		for at, requests := range map[string]int{"the event": 1, "the repeat": 2} {
			name := "cancelled at " + at
			if leave {
				name = "left at " + at
			}
			t.Run(name, func(t *testing.T) {
				broken := dropped(textReply(t, "Par"), 2)
				client, reqs := serve(t, broken, silent(textReply(t, "never"), 2), textReply(t, "never"))
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var answer context.Context
				in := hi(t)
				before := func(ctx context.Context, _ int) ([]protocol.Item, error) {
					answer = ctx
					return nil, nil
				}
				var r record
				for e, err := range (agent.Agent{Hooks: beforeModel(before), Client: client, Model: "agent", MaxCalls: 2, MaxRepeats: 2}).Run(ctx, in) {
					if ctx.Err() != nil && e != nil && kind(e) != "answer cancelled" {
						t.Errorf("event %s follows the cancel", kind(e))
					}
					r.add(t, e, err)
					_, event := e.(agent.Repeat)
					if len(r.repeats) == 0 || event != (at == "the event") {
						continue
					}
					if leave {
						break
					}
					cancel()
				}
				if leave != (r.err == nil) || !leave && !errors.Is(r.err, context.Canceled) {
					t.Errorf("error = %v, want context.Canceled unless the loop was left", r.err)
				}
				if !errors.Is(answer.Err(), context.Canceled) || len(r.repeats) != 1 || len(reqs()) != requests {
					t.Errorf("the answer's ctx %v, repeats %d, requests %d, want it cancelled, 1, and %d",
						answer.Err(), len(r.repeats), len(reqs()), requests)
				}
			})
		}
	}
}

func TestCancellingWhileARepeatWaitsEndsTheAnswer(t *testing.T) {
	held := silent(textReply(t, "never"), 0)
	client, reqs := serve(t, dropped(textReply(t, "Par"), 2), held)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan record, 1)
	go func() {
		done <- collect(t, agent.Agent{Client: client, Model: "agent", MaxCalls: 1, MaxRepeats: 2}.Run(ctx, hi(t)))
	}()
	held.Hold.Await(t, 1)
	cancel()
	r := <-done
	if !errors.Is(r.err, context.Canceled) || len(r.repeats) != 1 || len(reqs()) != 2 {
		t.Errorf("error %v after %d repeats and %d requests, want context.Canceled after 1 and 2", r.err, len(r.repeats), len(reqs()))
	}
}

func TestABreakBesideACancelIsNotRepeated(t *testing.T) {
	url, reqs := endpoint(t, dropped(textReply(t, "Par"), 2))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := collect(t, agent.Agent{Client: dial(t, url, cancel), Model: "agent", MaxCalls: 1, MaxRepeats: 2}.Run(ctx, hi(t)))
	if !errors.Is(r.err, context.Canceled) || !errors.Is(r.err, io.ErrUnexpectedEOF) || len(r.repeats) != 0 || len(reqs()) != 1 {
		t.Errorf("error %v after %d repeats and %d requests, want the break's and context.Canceled after none and one", r.err, len(r.repeats), len(reqs()))
	}
}

func TestTasksRunAcrossARepeat(t *testing.T) {
	waits := silent(textReply(t, "waiting"), 1)
	client, reqs := serve(t,
		toolReply(t, call{"c1", "spawn", `{}`}), dropped(textReply(t, "Par"), 2), waits, textReply(t, "done"))
	release, cancelled := gates("c1"), make(chan string, 1)
	r := answered(t, handling(agent.Agent{
		Client: client, Model: "agent", MaxCalls: 3, MaxRepeats: 1, Trusted: []tool.Source{tool.List{spawn(release, cancelled)}},
	}.Run(t.Context(), hi(t)), func(e agent.Event) {
		switch e.(type) {
		case agent.Repeat:
			close(release["c1"])
		case agent.TaskEnd:
			waits.Hold.Open()
		}
	}))
	if len(cancelled) != 0 || len(r.ends) != 1 || len(reqs()) != 4 {
		t.Fatalf("tasks cancelled %d, ended %d, requests %d, want 0, 1, and 4", len(cancelled), len(r.ends), len(reqs()))
	}
	sameRequest(t, reqs()[1].Body, reqs()[2].Body)
	if got := lastText(reqs()[3]); got != "result of c1" || len(r.turns[1].Input) != 0 {
		t.Errorf("the next call ends with %q, the repeated one added %d items, want the task's result and none", got, len(r.turns[1].Input))
	}
}
