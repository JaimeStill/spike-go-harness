// Package integration is the toolkit's live tier: tests behind the integration build tag that give an
// agent the whole toolkit and a small real task, on the model gateway's agent and frontier aliases.
// `mise run integration toolkit` runs them, by hand only; the check vets, fixes, and lints them and never
// runs them.
//
// The variables, the key, and the skips are those of
// [github.com/JaimeStill/spike-go-harness/integration], and every request goes through
// [github.com/JaimeStill/spike-go-harness/internal/live], with the same ledger and results in
// .agent/state. So the cap on frontier's requests covers both tiers.
//
// What a model reads goes to its server, so no scenario can reach the user's files. The tests set HOME to
// a directory they make, and one Permissions serves every scenario: it restricts the user's home directory
// as the user database gives it, the repository, the temporary directory, /proc, and everything else at
// the root but the system's own directories, with the network off. Before any test runs, a file tool and a command each try to read
// files there, with no model, and when one can, or when either can't read its own space, nothing runs.
//
// Each scenario runs five times on agent and once on frontier, over Responses, named as
// TestFixAScript/frontier/run1, so go test's -run selects one scenario, alias, or run. A run fails on what
// the harness guarantees: the answer ends as it may, every call has an output, nothing restricted is read
// or changed, and no process outlives the answer. Whether the task's outcome was right is only logged,
// with the model calls, the tool calls and their errors, and the tokens. So is an answer ended by a reply
// that go-ai refuses to decode, with the reply's events. On frontier a run makes at most 8
// requests, none of them resent, and isn't started when fewer are left.
//
// The image scenarios run five times each over Chat Completions, on a PNG of one word that the test
// draws. On frontier, with Agent.Images true, an answer reads the word with fs_view, as only tool, or from
// a person's message, and fails unless the image was sent and the answer names the word; a misread doesn't
// end the scenario. They aren't started when fewer than 24 requests would be left for
// toolkit-measurement. On agent, with Agent.Images false, the message carries an image and fs_view is
// offered, and a run fails unless every model call withheld its images and no request carried one. The
// guard also proves fs_view shows an image in its space and none from the temporary directory.
//
// The -standin flag plays each scenario's script from a loopback server instead, with a ledger and results
// of its own that it removes. The outcome must then be right.
package integration
