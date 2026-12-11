// Package hook holds what a host adds to each answer an agent runs: functions the agent calls at
// fixed points of the answer, such as ahead of each model call. A hook can add items to store and
// change what is sent, but it never rewrites a reply, and it doesn't decide a tool call's effect,
// which the policy does. To watch an answer, the host ranges over its events instead.
//
// The package imports the standard library and go-ai's protocol package alone.
//
// Its exported identifiers:
//
//   - [Hooks] is one set of hooks, each an optional function field: [Hooks.BeforeModel] runs
//     ahead of each model call.
package hook
