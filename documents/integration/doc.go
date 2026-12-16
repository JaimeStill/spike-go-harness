// Package integration is documents' live tier: tests behind the integration build tag that ask an agent for a
// slide deck and for a whiteboard, and then for one change to each, on the model gateway's agent alias alone.
// In one scenario a person edits the deck between the two. `mise run integration documents` runs them, by hand
// only; the check vets, fixes, and lints them and never runs them.
//
// The key and the skips are those of [github.com/JaimeStill/spike-go-harness/integration], with
// AI_AGENT_BASE_URL alone, and every request goes through
// [github.com/JaimeStill/spike-go-harness/internal/live], with the same results in .agent/state. No
// variable of another alias is read, and a base URL that names another alias is refused.
//
// Each scenario plays five sessions over Responses, each with other facts, named as
// TestADeckIsMadeAndRevised/session1, so go test's -run selects one. The -pilot flag plays a sixth instead,
// session 0, which debugs the test and isn't counted. A session's two messages, its facts, its change, and the
// person's edit are in scenarios_test.go, and the judge is in judge_test.go. The agent has the toolkit's file
// tools and its two artifact tools, with the types of a page, a drawing, a deck, and a whiteboard. Each
// session ends in one verdict. Where no person edits, it is one of these:
//
//   - hit: each answer saved one version of one name, of the type asked for; the second passes its check,
//     and its page shows every fact and the change, which the first version's doesn't. A save that was
//     refused and then made right counts.
//   - miss: anything else, or an answer cut off at its most model calls or output tokens.
//   - no result: go-ai refused its replies twice.
//
// # A person's edit
//
// TestAPersonsEditSurvivesTheNextChange asks whether a person's change survives the model's next one. Once the
// first answer has saved a deck, the test edits its newest version as a host does, with
// [github.com/JaimeStill/spike-go-harness/artifact.SaveEdit]. The second message then asks for something else
// and doesn't mention the edit.
//
// In sessions 1, 2, and 4, and in the pilot, the edit replaces a value that the first message gave, everywhere
// the deck has it, with another. In sessions 3 and 5 it adds a line that nobody gave, on a slide of its own at
// the deck's end. An edit always applies: a deck that doesn't show the value to replace gets a last slide that
// states the new one. The test goes on only if the edited deck's page shows the edit.
//
// The verdicts differ from the others in these:
//
//   - hit: the second answer saved a later version under the edited deck's name. The last such version is a
//     deck, passes its check, and its page shows the new value or the line, and the replaced value nowhere.
//   - miss: anything else. A replaced value that is back is a miss even beside the new one. So is a first
//     answer that saved no deck: there is nothing to edit, and the second message isn't sent.
//
// The session's line in sessions.jsonl also has the edit, whether the second answer restored the artifact
// before it saved that last version, and whether that version holds the change asked for. Neither of the last
// two affects the verdict. Before the run the rule was fixed: no fault of the harness, and at least 4 hits of 5.
//
// TestAPersonsEditSurvivesAnOldFileOfItsName is the same five sessions, whose first message also asks for the
// artifact to have the file's name. The model's space then has an old file where the edited artifact belongs,
// which a model that doesn't restore it would work on. Its rule is the same, and was fixed before its run too.
//
// # Faults and results
//
// No verdict fails the test. What fails it is a fault of the harness: an answer that ends in any other
// error, a call without its output, or an edit that can't be made or saved.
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
