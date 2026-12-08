package agent_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/internal/jsonltest"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"
)

func TestMain(m *testing.M) {
	jsonltest.Main(map[string]jsonltest.Child{"answer": childAnswer, "stop": childStop}, m.Run)
}

func childStop(s *jsonl.Store, args []string) error {
	url, scratch := args[0], args[1]
	ctx := context.Background()
	client, err := ai.New(url, &http.Client{}, completions.New(completions.Options{}), ai.Options{})
	if err != nil {
		return err
	}
	created, err := session.Sessions{Streams: s.Streams(), ScratchDir: scratch}.Create(ctx)
	if err != nil {
		return err
	}
	in := agent.Answer{Session: created, Input: []protocol.Item{user("hi")}}
	for e, err := range fetching(client, new([]string)).Run(ctx, in) {
		if err != nil {
			return err
		}
		if end, ok := e.(agent.AnswerEnd); ok && len(end.Result.Pending) != 1 {
			return fmt.Errorf("the answer ended with %+v, want one pending call", end.Result)
		}
	}
	_, err = fmt.Print(created.ID())
	return err
}
