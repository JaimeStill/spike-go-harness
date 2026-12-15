// Package hook holds what a host adds to each answer an agent runs: functions the agent calls at fixed
// points of the answer, ahead of each model call, around each tool call, and ahead of each compaction of
// the context. A hook can add items and usage to store, change what is sent, rewrite a tool call's
// arguments before the policy checks them, replace a tool call's output before it is stored, and skip a
// compaction or write its summary, but it never rewrites a reply, and it doesn't decide a tool call's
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
//   - [Usage] is what a request that a hook sent to a model itself used, which [Hooks.BeforeModel]
//     returns.
//   - [Compaction] is what a compaction is to leave out, each item a [StoredItem], and [CompactionChoice] what
//     [Hooks.BeforeCompact] chooses for it.
//   - [Layer] is how a compaction makes room: [LayerClearing] or [LayerCheckpoint].
package hook
