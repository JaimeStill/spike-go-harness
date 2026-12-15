package hook

import (
	"context"

	"github.com/standards-lab/go-ai/protocol"
)

// Hooks is one set of hooks. Every field is optional, and a nil one does nothing. An agent holds a
// list of them, and at each point calls the field of each set in list order, so each sees what the
// set before it changed. An answer calls its hooks one at a time, never two at once. No hook
// decides a tool call's effect, and none runs between the policy's decision and the tool's run: a
// host that tightens an effect wraps its policy.Policy, such as with policy.Func.
type Hooks struct {
	// BeforeModel runs ahead of each model call, with the call's place in the answer from 1 and the request
	// the call will send. It returns items to store ahead of the call, and what each request the hook sent
	// to a model itself used. The agent stores both, the items first, in an append of their own before the
	// next set's BeforeModel runs. The items must hold an output for each function call among them. The
	// model is sent the items alone, and the usage counts in the answer's totals. By the time it runs, the
	// items of the background tasks that ended, the answer's input on the first call, and the items the
	// sets before it returned are stored. It may read the answer's open session, which holds them as they
	// were given, but for the bytes of images and audio clips, which session.Session.Part reads, while
	// req.Input holds them as they will be sent, with what the agent cleared and summarized to save room
	// left out; the agent adds the hook's own items there after it returns. It must not append to that
	// session, or the answer ends with a conflict.
	//
	// It may also change req, such as its model, instructions, or tools: what it leaves there is sent,
	// and the next set's BeforeModel sees it, but nothing of it is stored, and it holds for that model
	// call alone, its repeats included. An error it returns ends the answer: none of the hook's items
	// and usage is stored, and what was stored before it stays.
	BeforeModel func(ctx context.Context, call int, req *protocol.Request) ([]protocol.Item, []Usage, error)
	// BeforeTool runs once for each function call a reply makes, ahead of its tool's Normalize and
	// the policy's check, with the call as the model made it and args, the arguments the call goes
	// on with: the model's own, or what the set before it left there. It may rewrite args. The
	// tool's Normalize, the policy, the stored session.ToolStart, and the run all take what the last
	// set leaves, while the stored reply keeps the model's own arguments. A call that runs with the
	// arguments its session stored, as one approved after a decision, run again, or collected after
	// a crash does, is not given to it again. An error it returns ends the answer, and the call
	// doesn't run.
	BeforeTool func(ctx context.Context, call protocol.FunctionCall, args *string) error
	// AfterTool runs on each output the answer stores for a function call, before it is stored: the
	// output of a tool's run or collect, or of a call refused, denied, or found interrupted. It gets
	// the call as the model made it and out, the output so far, which it may replace: what the last
	// set leaves there, its CallID aside, is stored, sent to the model, and carried by the
	// ToolResult event, and its call's success is still the run's. When the tool's result holds
	// artifacts, out already has the line the model reads about each, a text part each after the
	// result's own, and they are stored with the output whatever the hook leaves of those lines. It
	// doesn't run on the outputs that close an answer that fails or is cancelled. An error it returns
	// ends the answer, and neither out nor the artifacts are stored.
	AfterTool func(ctx context.Context, call protocol.FunctionCall, out *protocol.FunctionCallOutput) error
}

// Usage is what one request that a hook sent to a model used. A hook returns one for each reply it got,
// whether or not the reply was of use to it, and none for a request that got no reply, whose usage is
// unknown.
type Usage struct {
	// Model is the model that replied, as the endpoint reports it, or the name the request gave when it
	// reports none.
	Model string
	// Tokens counts the tokens of the request, as the endpoint reports them.
	Tokens protocol.Usage
}
