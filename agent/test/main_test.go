package agent_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"testing"

	ai "github.com/standards-lab/go-ai"
	"github.com/standards-lab/go-ai/format/completions"
	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/agent"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"
)

const childEnv = "AGENT_TEST_CHILD"

func TestMain(m *testing.M) {
	if _, ok := os.LookupEnv(childEnv); !ok {
		os.Exit(m.Run())
	}
	if err := stopInChild(os.Args[1], os.Args[2], os.Args[3]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func stopInChild(url, dir, scratch string) error {
	ctx := context.Background()
	client, err := ai.New(url, &http.Client{}, completions.New(completions.Options{}), ai.Options{})
	if err != nil {
		return err
	}
	s, err := jsonl.Open(dir)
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
