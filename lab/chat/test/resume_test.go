package chat_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/standards-lab/go-ai/aitest"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/memory"
	"github.com/JaimeStill/spike-go-harness/task"
	"github.com/JaimeStill/spike-go-harness/tool"

	"github.com/JaimeStill/spike-go-harness/lab/chat"
)

type failing struct {
	tool.List
	down atomic.Bool
}

func (f *failing) Tools(ctx context.Context) ([]tool.Tool, error) {
	if f.down.Load() {
		return nil, errors.New("the source is down")
	}
	return f.List.Tools(ctx)
}

func settled(t *testing.T, s *chat.Service, id string) chat.Summary {
	t.Helper()
	for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		th, err := s.Read(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if th.Session.State != chat.Running {
			return th.Session
		}
	}
	t.Fatal("the answer didn't end")
	return chat.Summary{}
}

func TestService_AResumeThatFailsKeepsWhatTheStoppedAnswersTasksLeft(t *testing.T) {
	last := make(chan string, 1)
	st := &memory.Streams{}
	s := serviceOver(t, st, 0, 0, func(req aitest.ChatRequest) aitest.Reply {
		if req.Arrival == 1 {
			const calls = `{"choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[` +
				`{"index":0,"id":"c1","type":"function","function":{"name":"begin","arguments":"{}"}},` +
				`{"index":1,"id":"c2","type":"function","function":{"name":"change","arguments":"{}"}}]}}]}`
			return aitest.RawReply{Frames: []aitest.Frame{{Data: calls}, {Data: `{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`}, {Data: "[DONE]"}}}
		}
		last <- fmt.Sprint(req.Messages)
		return aitest.ChatReply{Text: "Done."}
	})
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	begin := tool.Tool{Name: "begin", Facts: tool.Facts{ReadOnly: true}, Run: func(ctx context.Context, _ tool.Call) (tool.Result, error) {
		return tool.Text("begun"), task.Start(ctx, "news", func(context.Context) []protocol.Item {
			return []protocol.Item{protocol.Message{Role: protocol.RoleUser, Content: []protocol.ContentPart{protocol.InputText{Text: "the task's news"}}}}
		})
	}}
	change := tool.Tool{Name: "change", Run: func(context.Context, tool.Call) (tool.Result, error) { return tool.Text("changed"), nil }}
	source := &failing{List: tool.List{begin, change}}
	s.Tools = []tool.Source{source}

	sum, err := s.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Send(t.Context(), sum.ID, chat.Message{Text: "Go on"}); err != nil {
		t.Fatal(err)
	}
	if got := settled(t, s, sum.ID); got.State != chat.Waiting {
		t.Fatalf("the session is %s (%s), want it waiting", got.State, got.Failure)
	}
	stored, err := session.Sessions{Streams: st, ScratchDir: t.TempDir()}.Open(t.Context(), sum.ID)
	if err != nil {
		t.Fatal(err)
	}
	decisions := []chat.Decision{{Entry: stored.Unanswered()[0].Entry, Approve: true}}
	source.down.Store(true)
	if _, err := s.Decide(t.Context(), sum.ID, decisions); err != nil {
		t.Fatal(err)
	}
	if got := settled(t, s, sum.ID); !strings.Contains(got.Failure, "the source is down") {
		t.Fatalf("the resume's failure is %q, want the source's", got.Failure)
	}
	source.down.Store(false)
	if _, err := s.Decide(t.Context(), sum.ID, decisions); err != nil {
		t.Fatal(err)
	}
	if got := settled(t, s, sum.ID); got.State != chat.Done {
		t.Fatalf("the session is %s (%s), want it done", got.State, got.Failure)
	}
	if got := <-last; !strings.Contains(got, "the task's news") {
		t.Errorf("the model was sent %s, want what the task left", got)
	}
}
