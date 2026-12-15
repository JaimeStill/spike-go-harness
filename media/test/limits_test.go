package media_test

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/hook"
	"github.com/JaimeStill/spike-go-harness/media"
	"github.com/JaimeStill/spike-go-harness/tool"
)

const local = "http://secret.example/v1"

func TestARequestThatComesToNothingIsThatCallsErrorAlone(t *testing.T) {
	replying := func(reply aitest.Reply) func(t *testing.T) *ai.Client {
		return func(t *testing.T) *ai.Client {
			return serve(t, ai.Options{}, func(_ context.Context, req aitest.ChatRequest) aitest.Reply {
				if shown(t, req) == "cat" {
					return reply
				}
				return saying("saw dog")
			}).client
		}
	}
	refusing := func(opts ai.Options) func(t *testing.T) *ai.Client {
		return func(t *testing.T) *ai.Client {
			return dial(t, local, inProcess(func(*http.Request) (*http.Response, error) {
				return nil, errors.New("secret-token refused")
			}), opts)
		}
	}
	cases := map[string]struct {
		vision func(t *testing.T) *ai.Client
		want   string
		both   bool
	}{
		"an error status": {
			vision: replying(aitest.ErrorReply{Status: 503, Message: "secret-token is not valid at http://secret.example"}),
			want:   `{"error":"the vision model's endpoint answered with status 503 Service Unavailable"}`,
		},
		"a failed connection": {
			vision: refusing(ai.Options{}), both: true,
			want: `{"error":"the connection to the vision model failed"}`,
		},
		"a token that can't be had": {
			vision: refusing(ai.Options{
				Token: func(context.Context) (string, error) { return "", errors.New("secret-token expired") },
			}), both: true,
			want: `{"error":"the request to the vision model failed"}`,
		},
		"a refusal": {
			vision: replying(aitest.ChatReply{Refusal: "I can't describe this person."}),
			want:   `{"error":"the vision model refused: I can't describe this person."}`,
		},
		"a filtered reply": {
			vision: replying(aitest.ChatReply{Text: "It is", Finish: "content_filter"}),
			want:   `{"error":"the vision model's content filter stopped its reply"}`,
		},
		"an empty reply": {vision: replying(aitest.ChatReply{}), want: `{"error":"the vision model's reply was empty"}`},
		"a blank reply":  {vision: replying(aitest.ChatReply{Text: " \n"}), want: `{"error":"the vision model's reply was empty"}`},
		"a reply cut before its text": {
			vision: replying(aitest.ChatReply{Finish: "length"}),
			want:   `{"error":"the vision model reached its output limit before it wrote any text"}`,
		},
		"a reply cut in its text": {
			vision: replying(aitest.ChatReply{Text: "A cat on a", Finish: "length"}),
			want:   "A cat on a\n[cut: the reply reached its output limit]",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			handoffs := 0
			h := harness{text: script(t, saying("Sorry.")).client, vision: media.Model{Client: c.vision(t), Name: "vision"}}
			h.opts.OnHandoff = func(now media.Handoff) { handoffs += min(now.Images, 1) }
			s := create(t)
			h.answer(t, s, user(picture("cat"), picture("dog")))
			h.answer(t, s, user(text("Again?")))
			dog := "saw dog"
			if c.both {
				dog = c.want
			}
			checkTranscript(t, s,
				"user: an image+an image", "call describe 1", "call describe 2",
				"describe 1 gave "+c.want, "describe 2 gave "+dog,
				"assistant: Sorry.", "user: Again?", "assistant: Sorry.",
			)
			if handoffs != 1 {
				t.Errorf("the images were handed over %d times, want once", handoffs)
			}
			if held := strings.Join(transcript(t, s), "\n"); strings.Contains(held, "secret") {
				t.Errorf("the session holds the endpoint's secret: %s", held)
			}
		})
	}
}

func TestARequestHasTwoMinutesWithItsRetries(t *testing.T) {
	cases := map[string]struct {
		opts     ai.Options
		answer   func(attempt int) (*http.Response, error)
		attempts int
	}{
		"one that hangs": {answer: func(int) (*http.Response, error) { return nil, nil }, attempts: 1},
		"a retry that hangs": {
			opts: ai.Options{Retry: ai.RetryPolicy{MaxAttempts: 10, MaxDelay: time.Second}},
			answer: func(attempt int) (*http.Response, error) {
				if attempt == 1 {
					time.Sleep(90 * time.Second)
					return respond(http.StatusServiceUnavailable, "application/json", `{}`), nil
				}
				return nil, nil
			},
			attempts: 2,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				attempts := 0
				vision := inProcess(func(req *http.Request) (*http.Response, error) {
					attempts++
					if resp, err := c.answer(attempts); resp != nil || err != nil {
						return resp, err
					}
					<-req.Context().Done()
					return nil, req.Context().Err()
				})
				textual := inProcess(func(*http.Request) (*http.Response, error) { return streamed("Sorry."), nil })
				h := harness{
					text:   dial(t, local, textual, ai.Options{}),
					vision: media.Model{Client: dial(t, local, vision, c.opts), Name: "vision"},
				}
				s, start := create(t), time.Now()
				h.answer(t, s, user(picture("cat")))
				if took := time.Since(start); took != 2*time.Minute || attempts != c.attempts {
					t.Errorf("the answer took %v and %d attempts, want 2m and %d", took, attempts, c.attempts)
				}
				h.answer(t, s, user(text("Again?")))
				checkTranscript(t, s,
					"user: an image", "call describe 1",
					`describe 1 gave {"error":"the vision model didn't answer within 2 minutes"}`,
					"assistant: Sorry.", "user: Again?", "assistant: Sorry.",
				)
				if attempts != c.attempts {
					t.Errorf("the next answer sent %d more requests, want none", attempts-c.attempts)
				}
			})
		})
	}
}

type holding struct {
	mu       sync.Mutex
	inFlight int
	begun    int
	release  chan struct{}
}

func (h *holding) RoundTrip(req *http.Request) (*http.Response, error) {
	return inProcess(func(req *http.Request) (*http.Response, error) {
		h.mu.Lock()
		h.begun++
		h.inFlight++
		h.mu.Unlock()
		defer func() {
			h.mu.Lock()
			h.inFlight--
			h.mu.Unlock()
		}()
		select {
		case <-h.release:
			return completion("seen"), nil
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	})(req)
}

func (h *holding) counts() (inFlight, begun int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.inFlight, h.begun
}

func TestAnAnswerSendsAtMostFourRequestsAtOnce(t *testing.T) {
	cases := map[string]struct {
		images, calls int
	}{
		"six images handed over":                 {images: 6},
		"three handed over and three follow-ups": {images: 3, calls: 3},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				held := &holding{release: make(chan struct{})}
				images := make([]protocol.ContentPart, c.images)
				for i := range images {
					images[i] = picture("cat")
				}
				s := create(t, user(images...))
				hooks, source := media.Models{Vision: media.Model{Client: dial(t, local, held, ai.Options{}), Name: "vision"}}.Answer(s, media.Options{})
				tools, err := source.Tools(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				var wg sync.WaitGroup
				var added hook.Added
				wg.Go(func() {
					var err error
					if added, err = hooks.BeforeModel(t.Context(), 1, &protocol.Request{}); err != nil {
						t.Error(err)
					}
				})
				for range c.calls {
					wg.Go(func() {
						if _, err := tools[0].Run(t.Context(), tool.Call{Arguments: []byte(`{"image":1,"question":"What?"}`)}); err != nil {
							t.Error(err)
						}
					})
				}
				for ended := range 3 {
					synctest.Wait()
					if inFlight, begun := held.counts(); inFlight != 4 || begun != 4+ended {
						t.Errorf("with %d ended, %d requests are in flight of %d begun, want 4 of %d", ended, inFlight, begun, 4+ended)
					}
					held.release <- struct{}{}
				}
				close(held.release)
				wg.Wait()
				if _, begun := held.counts(); begun != 6 || len(added.Items) != 2*c.images {
					t.Errorf("%d requests gave %d items, want 6 and %d", begun, len(added.Items), 2*c.images)
				}
			})
		})
	}
}

func TestCancellingStoresNoneOfTheHandoffAndTheNextAnswerRepeatsIt(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	catSeen, cancelled := make(chan struct{}), false
	vision := serve(t, ai.Options{}, func(reqCtx context.Context, req aitest.ChatRequest) aitest.Reply {
		if ctx.Err() != nil {
			return saying("saw " + shown(t, req))
		}
		if shown(t, req) == "cat" {
			close(catSeen)
			return saying("saw cat")
		}
		<-catSeen
		cancel()
		<-reqCtx.Done()
		return saying("too late")
	})
	textual := script(t, saying("Two animals."))
	var told []media.Handoff
	h, s := over(textual, vision), create(t)
	h.opts.OnHandoff = func(now media.Handoff) { told = append(told, now) }
	for _, err := range h.run(ctx, s, user(picture("cat"), picture("dog"))) {
		if err != nil {
			cancelled = errors.Is(err, context.Canceled)
		}
	}
	if !cancelled || len(textual.requests()) != 0 {
		t.Errorf("the answer ended cancelled %t after %d model calls, want cancelled before the first", cancelled, len(textual.requests()))
	}
	checkTranscript(t, s, "user: an image+an image")
	if want := []media.Handoff{{Images: 2}, {}}; !reflect.DeepEqual(told, want) {
		t.Errorf("the host was told %+v, want %+v", told, want)
	}
	h.answer(t, s)
	checkTranscript(t, s,
		"user: an image+an image", "call describe 1", "call describe 2",
		"describe 1 gave saw cat", "describe 2 gave saw dog", "assistant: Two animals.",
	)
}

func TestADeadlineOfTheAnswersOwnIsACancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		held := &holding{release: make(chan struct{})}
		s := create(t, user(picture("cat")))
		hooks, _ := media.Models{Vision: media.Model{Client: dial(t, local, held, ai.Options{}), Name: "vision"}}.Answer(s, media.Options{})
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		added, err := hooks.BeforeModel(ctx, 1, &protocol.Request{})
		if added.Items != nil || !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("the hook returned %d items and %v, want none and the answer's deadline", len(added.Items), err)
		}
	})
}

func TestAPanicOfTheClientsIsTheAnswers(t *testing.T) {
	client := dial(t, local, http.DefaultTransport, ai.Options{Token: func(context.Context) (string, error) { panic("no token") }})
	h := harness{text: script(t, saying("Done.")).client, vision: media.Model{Client: client, Name: "vision"}}
	var told []media.Handoff
	h.opts.OnHandoff = func(now media.Handoff) { told = append(told, now) }
	defer func() {
		if got := recover(); got != "no token" || !slices.Equal(told, []media.Handoff{{Images: 1}, {}}) {
			t.Errorf("the answer panicked with %v after telling %+v, want the client's panic, the handoff over", got, told)
		}
	}()
	h.answer(t, create(t), user(picture("cat")))
}

func TestCancellingAFollowUpIsItsError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		held := &holding{release: make(chan struct{})}
		s := create(t, user(picture("cat")))
		_, source := media.Models{Vision: media.Model{Client: dial(t, local, held, ai.Options{}), Name: "vision"}}.Answer(s, media.Options{})
		tools, err := source.Tools(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		var wg sync.WaitGroup
		for range 5 {
			wg.Go(func() {
				if _, err := tools[0].Run(ctx, tool.Call{Arguments: []byte(`{"image":1,"question":"What?"}`)}); !errors.Is(err, context.Canceled) {
					t.Errorf("a cancelled follow-up returned %v, want the cancel", err)
				}
			})
		}
		synctest.Wait()
		cancel()
		wg.Wait()
		if _, begun := held.counts(); begun != 4 {
			t.Errorf("%d requests were sent, want the 4 begun before the cancel", begun)
		}
	})
}
