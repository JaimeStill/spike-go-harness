// Package hook holds what a host adds to each answer an agent runs: functions the agent calls at
// fixed points of the answer, ahead of each model call and around each tool call. A hook can add
// items and usage to store, change what is sent, rewrite a tool call's arguments before the policy checks
// them, and replace a tool call's output before it is stored, but it never rewrites a reply, and it
// doesn't decide a tool call's effect, which the policy does. To watch an answer, the host ranges
// over its events instead.
//
// The package imports the standard library and go-ai's protocol package alone.
//
// Its exported identifiers:
//
//   - [Hooks] is one set of hooks, each an optional function field: [Hooks.BeforeModel] runs
//     ahead of each model call, [Hooks.BeforeTool] ahead of a tool call's check, and
//     [Hooks.AfterTool] ahead of the store of a tool call's output.
//   - [Usage] is what a request that a hook sent to a model itself used, which [Hooks.BeforeModel]
//     returns.
package hook
