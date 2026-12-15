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
	// BeforeModel runs ahead of each model call, with the call's place in the answer from 1 and the request the
	// call will send. It returns items to store ahead of the call, pins of some of them, and what each request
	// the hook sent to a model itself used. The agent stores them all, the items first and then the pins, in an
	// append of their own before the next set's BeforeModel runs. The items must hold an output for each
	// function call among them. The model is sent the items alone, and the usage counts in the answer's totals.
	// An Added whose items or Pins aren't allowed ends the answer, and none of it is stored. By the time it
	// runs, the items of the background tasks that ended, the answer's input on the first call, and the items
	// the sets before it returned are stored. It may read the answer's open session, which holds them as they
	// were given, but for the bytes of images and audio clips, which session.Session.Part reads, while
	// req.Input holds them as they will be sent, with what the agent cleared and summarized to save room left
	// out; the agent adds the hook's own items there after it returns. It must not append to that session, or
	// the answer ends with a conflict.
	//
	// It may also change req, such as its model, instructions, or tools: what it leaves there is sent, and the
	// next set's BeforeModel sees it, but nothing of it is stored, and it holds for that model call alone, its
	// repeats included. An error it returns ends the answer: nothing of its Added is stored, and what was
	// stored before it stays.
	BeforeModel func(ctx context.Context, call int, req *protocol.Request) (Added, error)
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
	// BeforeCompact runs ahead of each compaction of the context, as agent.Agent.Run's "Compaction"
	// describes: at most once for each Layer ahead of one model call, and once more when the clearing has a
	// last resort there. It gets what the compaction is to leave out, and choice, the zero CompactionChoice or
	// what the set before it left there. With what the last set leaves, the compaction is stored, is skipped,
	// or has the summary that the hook wrote. It isn't called when a layer has nothing to leave out, nor for
	// the parts that a long summary is written in. It runs ahead of the summary's first request, and of the
	// model call's BeforeModel.
	//
	// It may read the answer's open session, and must not append to it, or the answer ends with a conflict.
	// An error it returns ends the answer, and nothing of the compaction is stored.
	BeforeCompact func(ctx context.Context, what Compaction, choice *CompactionChoice) error
}

// Added is what one Hooks.BeforeModel adds to the answer's session. The zero value adds nothing.
type Added struct {
	// Items are the items, in the order they are stored and sent.
	Items []protocol.Item
	// Usage is what each request that the hook sent to a model itself used.
	Usage []Usage
	// Pins pin some of Items.
	Pins []Pin
}

// Pin pins one of the items it is given with, such as instructions that the model goes on by: the item is
// never cleared, and follows a summary of the older items word for word, as session.Pin describes. One of a
// function call or its output keeps both. It isn't allowed to name an item that isn't there or that is a
// protocol.Reasoning, nor to have a Version and no Key, or text that isn't valid UTF-8.
type Pin struct {
	// Item is the index of the item among those the Pin is given with, from 0.
	Item int
	// Key names what the item holds: a later pin with the same key, on the same branch of the session,
	// replaces this one, as session.Pin's Key describes. Empty makes a pin that nothing replaces.
	Key string
	// Version says which version of what Key names the item holds, as session.Pin's Version does. Empty
	// gives none.
	Version string
}

// Layer is how a compaction makes room in the context.
type Layer string

const (
	// LayerClearing clears old outputs of function calls, as a session.Clearing records.
	LayerClearing Layer = "clearing"
	// LayerCheckpoint puts a summary in place of the older items, as a session.Checkpoint records.
	LayerCheckpoint Layer = "checkpoint"
)

// Compaction is what one compaction is to leave out of the context, as Hooks.BeforeCompact gets it. It is the
// hook's own copy.
type Compaction struct {
	// Call is the place in its answer, from 1, of the model call that the compaction makes room for.
	Call int
	// Layer is how it makes room.
	Layer Layer
	// LastResort is whether it clears outputs that the model hasn't read, as the clearing does once the
	// checkpoint has had its turn.
	LastResort bool
	// Items are the items it leaves out, in the branch's order: the outputs to clear, or the items to
	// summarize, reasoning included. What is pinned isn't among them, but for an output that was cleared
	// before it was pinned.
	Items []StoredItem
	// Earlier is the text of the summary that the new one takes the place of, and so has to cover beside
	// Items. It is empty when there is none, and at the LayerClearing.
	Earlier string
	// Tokens is how many tokens the model call is estimated to hold without the compaction.
	Tokens int
	// Limit is how many it may hold without being compacted.
	Limit int
}

// StoredItem is an item of the answer's session.
type StoredItem struct {
	// Entry is the ID of the entry that holds the item, as session.Entry has it.
	Entry string
	// Item is the item as it was stored, an output that was cleared included. Its images and audio clips are
	// without their bytes, which session.Session.Part reads.
	Item protocol.Item
}

// CompactionChoice is what the sets' BeforeCompact choose for one compaction. The zero value has it go on.
type CompactionChoice struct {
	// Skip leaves the compaction out. It holds for its Layer ahead of this model call alone: the next model
	// call compacts again when its context is still past the limit, and calls the hook again. The checkpoint
	// still has its turn after a clearing that was skipped. Once either is skipped, no output that the model
	// hasn't read is cleared ahead of this call.
	Skip bool
	// Summary is the text of the summary, at the LayerCheckpoint. The answer then sends no request for one,
	// and stores it as the checkpoint, with no usage. A blank one is none, and the agent's model writes the
	// summary. It is ignored when Skip is true, and at the LayerClearing. One that isn't valid UTF-8 can't be
	// stored, and ends the answer.
	Summary string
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
