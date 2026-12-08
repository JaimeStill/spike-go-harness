package session_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/standards-lab/go-ai/protocol"

	"github.com/JaimeStill/spike-go-harness/internal/jsonltest"
	"github.com/JaimeStill/spike-go-harness/session"
	"github.com/JaimeStill/spike-go-harness/store"
	"github.com/JaimeStill/spike-go-harness/store/jsonl"
)

var children = map[string]jsonltest.Child{
	"write":  childWrite,
	"answer": childAnswer,
}

var (
	asked     = call("c1", `{"target":"a  é"}`)
	suspended = call("c2", ` [1, 2] `)
)

func childWrite(s *jsonl.Store, _ []string) error {
	ctx := context.Background()
	opened, err := session.Sessions{Streams: s.Streams()}.Create(ctx)
	if err != nil {
		return err
	}
	first, err := opened.Append(ctx, text("one"), text("two"))
	if err != nil {
		return err
	}
	if err := opened.Move(ctx, first[0].ID); err != nil {
		return err
	}
	if _, err := opened.Append(ctx, item(asked), item(suspended), session.Stop{
		Pending: []session.Pending{pending(asked)}, Suspended: []protocol.FunctionCall{suspended},
	}); err != nil {
		return err
	}
	_, err = fmt.Print(opened.ID())
	return err
}

func childAnswer(s *jsonl.Store, args []string) error {
	opened, err := session.Sessions{Streams: s.Streams()}.Open(context.Background(), args[0])
	if err != nil {
		return err
	}
	want := session.Stop{Pending: []session.Pending{pending(asked)}, Suspended: []protocol.FunctionCall{suspended}}
	if got := opened.Waiting(); !reflect.DeepEqual(got, want) {
		return fmt.Errorf("waiting = %+v, want %+v", got, want)
	}
	_, err = opened.Append(context.Background(), output(asked.CallID))
	return err
}

func TestReopenInAnotherProcess(t *testing.T) {
	dir := t.TempDir()
	s := onDisk(t, dir)
	id := jsonltest.Output(t, "write", dir)
	here := open(t, s, id)
	equal(t, "items", here.Items(), []protocol.Item{text("one").Item, asked, suspended})
	equal(t, "waiting", here.Waiting(), session.Stop{
		Pending: []session.Pending{pending(asked)}, Suspended: []protocol.FunctionCall{suspended},
	})
	seen := readAfter(t, s, id, 0)

	jsonltest.Output(t, "answer", dir, id)
	if _, err := here.Append(t.Context(), text("late")); !errors.Is(err, store.ErrConflict) {
		t.Errorf("an append after another process's = %v, want ErrConflict", err)
	}
	caughtUp := readAfter(t, s, id, seen[len(seen)-1].Position)
	if len(caughtUp) != 1 || !reflect.DeepEqual(caughtUp[0].Data, output(asked.CallID)) {
		t.Errorf("caught up on %+v, want the other process's output", caughtUp)
	}
	equal(t, "waiting after the answer", open(t, s, id).Waiting(), session.Stop{Suspended: []protocol.FunctionCall{suspended}})
}
