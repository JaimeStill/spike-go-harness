// Package integration is the live tier: tests behind the integration build tag that drive agent's
// exported API against the model gateway's agent and frontier aliases. `mise run integration` runs
// them, by hand only; the check vets, fixes, and lints them and never runs them.
//
// AI_AGENT_BASE_URL and AI_FRONTIER_BASE_URL each name an alias's base URL, ending in /v1, with no
// default, and AI_GATEWAY_TOKEN holds the gateway's key, which the mise task is granted. An alias
// whose variable is unset skips, naming it, and so does every alias with no key.
//
// Each request control's scenario runs five times on each alias and format it covers, named as
// TestForcedAnswer/frontier/responses/run1, so go test's -run selects one scenario, alias, format, or
// run. The long prompt runs once. A scenario fails on what must hold in every run, such as what was
// sent, and logs how many runs the model did the rest in, such as making two calls in one reply. A
// failed run on frontier ends its scenario there, since each request spends credit.
//
// The reasoning check, TestSwitchedReasoning, needs both aliases. A session answers on one alias and goes
// on with the other, which is sent the reasoning the first returned: agent then frontier over Chat
// Completions, where agent's reasoning goes back as text, and frontier then agent over Responses, where
// frontier's goes back encrypted. Each way runs twice and stops at its first failure, which is a finding.
// Nothing in it is sent again, and it sends frontier at most 4 requests ever, as the results file counts
// them.
//
// The compaction scenarios, TestCompacted and what each is about, run once on agent in each format. Each
// gives its agent a window of 8,192 tokens, fills one session until a checkpoint is stored, and then needs
// something said before it. A run fails when no checkpoint is stored, or when what it needs is still in an
// item kept after the summary. Whether the model recalled it is only counted. The log holds each summary, how
// long it took or why it failed, and each model call's estimate beside the input tokens reported. A question
// whose reply go-ai refuses to decode is asked once more, with the reply logged.
//
// Every request goes through [github.com/JaimeStill/spike-go-harness/internal/live], which caps
// frontier's requests across every run, stops a run's requests to both aliases once agent overflows to
// Azure, and measures each reply's silence. Its ledger and results are in .agent/state. TestSummary
// reads the results and says whether each alias's idle timeout stays or rises.
//
// The -standin flag answers both aliases from a scripted loopback server instead, whatever the
// variables hold, with a ledger and results of its own that it removes.
package integration
