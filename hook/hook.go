package hook

import (
	"context"

	"github.com/standards-lab/go-ai/protocol"
)

// Hooks is one set of hooks. Every field is optional, and a nil one does nothing. An agent holds a
// list of them, and at each point calls the field of each set in list order, so each sees what the
// set before it changed.
type Hooks struct {
	// BeforeModel runs ahead of each model call, with the call's place in the answer from 1 and the
	// request the call will send. It returns items to store ahead of the call, after the items of
	// the background tasks that ended and, on the first call, the answer's input; the items of
	// every set's BeforeModel are stored in list order. It may also change req, such as its model,
	// instructions, or tools: what it leaves there is sent, and the next set's BeforeModel sees
	// it, but nothing of it is stored, and it holds for that model call alone, its repeats
	// included. req.Input holds what the call sends ahead of the hook's own items, the items an
	// earlier set returned included; the agent adds the hook's items after it returns. An error it
	// returns ends the answer, and nothing of that call's input is stored.
	BeforeModel func(ctx context.Context, call int, req *protocol.Request) ([]protocol.Item, error)
}
