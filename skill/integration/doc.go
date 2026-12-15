// Package integration is skill's live tier: tests behind the integration build tag that give an agent
// skills, the toolkit, and a person's messages, on the model gateway's agent alias alone.
// `mise run integration skill` runs them, by hand only; the check vets, fixes, and lints them and never
// runs them.
//
// The key and the skips are those of [github.com/JaimeStill/spike-go-harness/integration], with
// AI_AGENT_BASE_URL alone, and every request goes through
// [github.com/JaimeStill/spike-go-harness/internal/live], with the same results in .agent/state. No
// variable of another alias is read, and a base URL that names another alias is refused.
//
// Each scenario plays five sessions over Responses, each with other data, named as
// TestChoosesAmongSkills/session1, so go test's -run selects one. The -pilot flag plays a sixth instead,
// session 0, which debugs the test and isn't counted. A session's prompts and its check are in
// scenarios_test.go, or in choices_test.go for the skills that a person chooses, fixed before it runs. Each
// ends in one verdict:
//
//   - hit: the model did what the check asks and said what it asks.
//   - miss: it didn't, or the answer was cut off at its most model calls or output tokens. The log says
//     what it did instead.
//   - confounded: it said what the check asks, though that was also somewhere other than the skill.
//   - no result: go-ai refused its replies twice.
//
// None of them fails the test. What fails it is a fault of the harness: an answer that ends in any other
// error, a call without its output, a fault that the library reports, a script's copy that isn't in the
// cache as embedded, a long skill that isn't cut, an edit that isn't loaded again, a checkpoint that
// isn't stored or that loses the skill, or a person's choice that isn't stored or pinned as it should be.
//
// What a model reads goes to its server, so no scenario can reach the user's files. The tests set HOME and
// TMPDIR to directories they make in /var/tmp, since the cache has to be where the tools can read. One
// Permissions restricts the user's home directory, the repository, the temporary directories, and
// everything else at the root but the system's own directories, with the network off. Before any test runs,
// a file tool and a command must each read the tests' own directory and none of those.
//
// The -standin flag answers from a scripted loopback server instead, whatever the variables hold, with
// results of its own that it removes. Every session must then be a hit.
package integration
