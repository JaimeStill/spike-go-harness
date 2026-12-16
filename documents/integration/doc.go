// Package integration is documents' live tier: tests behind the integration build tag that ask an agent for
// a slide deck and for a whiteboard, and then for one change to each, on the model gateway's agent alias
// alone. `mise run integration documents` runs them, by hand only; the check vets, fixes, and lints them and
// never runs them.
//
// The key and the skips are those of [github.com/JaimeStill/spike-go-harness/integration], with
// AI_AGENT_BASE_URL alone, and every request goes through
// [github.com/JaimeStill/spike-go-harness/internal/live], with the same results in .agent/state. No
// variable of another alias is read, and a base URL that names another alias is refused.
//
// Each scenario plays five sessions over Responses, each with other facts, named as
// TestADeckIsMadeAndRevised/session1, so go test's -run selects one. The -pilot flag plays a sixth instead,
// session 0, which debugs the test and isn't counted. A session's two messages, its facts, and its change are
// in scenarios_test.go, and the judge is in judge_test.go. The agent has the toolkit's file tools and its two
// artifact tools, with the types of a page, a drawing, a deck, and a whiteboard. Each session ends in one
// verdict:
//
//   - hit: each answer saved one version of one name, of the type asked for; the second passes its check,
//     and its page shows every fact and the change, which the first version's doesn't. A save that was
//     refused and then made right counts.
//   - miss: anything else, or an answer cut off at its most model calls or output tokens.
//   - no result: go-ai refused its replies twice.
//
// None of them fails the test. What fails it is a fault of the harness: an answer that ends in any other
// error, or a call without its output.
//
// A run keeps a directory of its own in .agent/state/documents-live, named by when it began. It holds
// sessions.jsonl, a line for each session with its calls, refusals, notes, versions, tokens, and verdict, and
// each version's file with the page that shows it.
//
// What a model reads goes to its server, so no scenario can reach the user's files. The tests set HOME to a
// temporary directory, and the tools are restricted to the session's own space. Before any test runs, fs_read
// must read a file of that space and none outside it.
//
// The -standin flag answers from a scripted loopback server instead, whatever the variables hold, with
// results of its own that it removes. Every session must then be a hit, and the judge must tell one from each
// kind of miss.
package integration
