// Package hook holds what a host adds to each answer an agent runs: functions the agent calls at fixed
// points of the answer, ahead of each model call, around each tool call, and ahead of each compaction of
// the context. A hook can add items, their pins, and usage to store, change what is sent, rewrite a tool
// call's arguments before the policy checks them, replace a tool call's output before it is stored, and skip
// a compaction or write its summary, but it never rewrites a reply, and it doesn't decide a tool call's
// effect, which the policy does. To watch an answer, the host ranges over its events instead.
//
// The package imports the standard library and go-ai's protocol package alone.
//
// Its exported identifiers:
//
//   - [Hooks] is one set of hooks, each an optional function field: [Hooks.BeforeModel] runs
//     ahead of each model call, [Hooks.BeforeTool] ahead of a tool call's check,
//     [Hooks.AfterTool] ahead of the store of a tool call's output, and [Hooks.BeforeCompact] ahead of
//     each compaction.
//   - [Added] is what [Hooks.BeforeModel] returns: items to store, each [Pin] of one of them, and the
//     [Usage] of each request that the hook sent to a model itself.
//   - [Compaction] is what a compaction is to leave out, each item a [StoredItem], and [CompactionChoice] what
//     [Hooks.BeforeCompact] chooses for it.
//   - [Layer] is how a compaction makes room: [LayerClearing] or [LayerCheckpoint].
package hook
