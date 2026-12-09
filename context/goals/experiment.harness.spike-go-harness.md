# goal · experiment.harness.spike-go-harness

- **State:** building
- **Task:** license
- **Branch:** license

## Tasks

1. [x] design
2. [x] foundation
3. [x] requests
4. [x] sessions
5. [x] durability
6. [x] toolkit
7. [ ] license
8. [ ] lab-shell
9. [ ] lab-sessions
10. [ ] store-blob
11. [ ] store-postgres
12. [ ] store-measurement
13. [ ] hooks
14. [ ] tools
15. [ ] artifacts
16. [ ] compaction
17. [ ] skills
18. [ ] background-tasks
19. [ ] subagents
20. [ ] mcp
21. [ ] mcp-extensions
22. [ ] toolkit-measurement
23. [ ] compaction-measurement
24. [ ] answer

## Task brief · experiment.harness.spike-go-harness · license

**Problem**

The spike is public, but it has no license and no protection on `main`. Every other spike carries
go-core's Apache-2.0 `LICENSE` and a `main` ruleset. This spike's setup predates that rule, so its
code, which came from an Apache-2.0 source, can't be reused under stated terms, and its default
branch can be deleted or force-pushed.

**Behaviors**
1. The repository root holds go-core's Apache-2.0 `LICENSE`, byte for byte, and it covers both
   modules `go.work` lists. GitHub reports the repository's license as Apache-2.0 once it merges.
2. A `main` ruleset is active on the default branch and `refs/heads/main`, with the same rules as
   spike-access-model's: deleting the branch and force-pushing are blocked, changes need a pull
   request with 0 approvals (merge, squash, or rebase), and the repository admin role always
   bypasses it.
3. This task's own pull request merges under that ruleset through the configured merge command, and
   the goal record's bookkeeping commits to `main` still land.
4. The goal record's Tasks lists `license` before `lab-shell`, as the goal file's `order` does.

**Test seams**
- `diff` against go-core's `LICENSE`, and the check passing.
- The GitHub API: the ruleset's definition next to spike-access-model's, and the repository's
  reported license after the merge.

**Slices**
1. The `LICENSE` file, with the goal record's Tasks gaining `license`.
2. The `main` ruleset, created on GitHub from spike-access-model's definition and compared with it.

**Out of scope**
- License headers in source files, a `NOTICE` file, and a README.
- Rulesets on other branches, required status checks, and repository settings beyond the ruleset.

**Door**

The ruleset is two-way: it can be edited or deleted. The license is one-way: the code is public,
and copies taken under Apache-2.0 keep that grant. Nothing is released.

## Progress

slices 1/2 committed · standards — · spec — · editor —

## Decisions

- setup: built on Mikoshi's `sdk/agent` (capstone-mikoshi `5d2e275`), copied and restructured; rejected ADK-Go, eino, langchaingo, and Genkit, each its own model client.
- requests: `tools` keeps sending a tool result made only of text as one string when it adds image parts, since vLLM's Responses refuses a list; turns keep their parts.
- sessions: a fork copies its path; rejected a reference to the parent, whose deletion would then be refused, delete the fork, or break it. Both sessions name the same blob keys, so `artifacts` must not delete a blob a fork still names.
- sessions, durability: a fork marks the entries it copies, the usage and each `Begin` and `End` included; `compaction`'s totals, and whatever counts a session's answers, skip them.
- durability: left for `answer`, names the library's surface should tell apart: the state `session.Waiting`, the method `Session.Waiting`, and the event `agent.Waiting`; the function `session.Unanswered` and the method `Session.Unanswered`.
- durability: `session.Child` names its call by call id, and `tool.Call` doesn't carry the entry id, which `subagents` settles; whatever else a later task stores about a call names it by entry id.
- durability: rejected DBOS and Temporal, which bring their own database or service.
- durability: rejected storing partial replies, so `lab-shell` shows streamed events as provisional until the reply's `Appended`.
- toolkit: `toolkit-measurement` stays within the `frontier` ledger the live tiers share, at 76 of its 100 requests after `toolkit`.
- toolkit: vLLM 0.34.0's Responses stream sometimes gives a reply go-ai v0.7.0 refuses ("output 1 wasn't added"); `agent` doesn't repeat it, and the toolkit's live tier counts it without failing.
- subagents: proposed, a child starts with its parent's permissions and can only narrow them.
- lab-shell: `lab` takes the harness through `go.work`, without the tidy gate; `STANDARDS.md` records the exception.
- lab-shell: an answer outlives its request, and only Stop or a shutdown cancels it; after a crash the lab waits for Continue; the alias is chosen per answer and listed in the lab's configuration.
- lab-shell: the host works out whether a call ran, was refused, or was denied; nothing new is stored.
- lab-shell: the lab's program name is `harness-lab`. It restricts its own stored data, binds loopback, and refuses cross-origin writes.
- lab-shell: round 1's layout stands: a session list beside the thread at 1280px and in a drawer at 390px, approvals inline, and Continue in their place for an unfinished session.

## Pending edits

- coordinator · roadmap/experiment.harness.spike-go-harness.toml, `requests` and `compaction-measurement`: drop "once that alias exists" and "once it exists", since `frontier` exists.
- coordinator · roadmap/experiment.harness.spike-go-harness.toml, `compaction`: the ai-hosting session reports that Torii serves tokenize only on `embedding`, so go-ai's `Tokenize` gets 404 on `agent` and `frontier`. Its plan chooses between reported usage alone and asking ai-hosting for a tokenize route on `agent`; a row's tokenizer wouldn't count for gpt-5.2.
- coordinator · roadmap/experiment.harness.spike-go-harness.toml, `store-measurement`: measure a turn with tool calls as `durability` stores it; n calls that all run take 1 + 2n appends after the input, against 1 before. An answer adds one when it reaches its first model call with nothing to store, for its `Begin`, and one when its `End` can't share the last turn's last append (`docs/durability.md`, "The appends each turn makes").
- go-ai · add a typed error for a token source's failure, or a way to tell that a stream had started. Without one, `agent/repeat.go` matches the error text `ai: generate stream: token: `.
- capstone-mikoshi · `internal/app/infrastructure.go`: replace the model client's `http.Client.Timeout` (2 minutes in `config.json`), which cuts off a reply still streaming, with go-ai's `StreamIdleTimeout`.
- capstone-mikoshi · `sdk/agent`: fix four flaws, read in the source at `5d2e275` and not reproduced there:
  - `agent.go` `check` tests only that what `Normalize` returns starts as a JSON object. Truncated JSON, or an object that repeats a name, matches no rule on an argument's value, so it slips past a deny on that value when a whole-tool allow matches.
  - `agent.go` `output` takes a tool result that isn't valid UTF-8. go-ai can't encode it, so the next model call fails and ends the answer. `OnTurn` has the turn by then, so a store that keeps the bytes unchanged holds a session that can't be sent again. Mikoshi's app encodes turns with `encoding/json`, which replaces the invalid bytes.
  - `task.go` `start` counts a task that calls `runtime.Goexit` as running for good, so an answer that waits on it goes on only at a wake, another task's items, or a cancel.
  - `task.go` `settle` waits on a `sync.WaitGroup`, so a `Start` as the last task ends, while a stopping answer waits, can panic.
- go-storage · `scripts/currency.sh`: compare each `mise.toml` pin with `mise latest`, and fail when it returns nothing, as this spike's `scripts/currency.sh` does. The script reads `mise outdated`, which exits 0 with nothing to report when its version lookups fail, so currency can pass with the mise tools unchecked.
- go-ai · `format/responses`: accept a stream whose `response.completed` lists an output item that was never streamed. On `agent` (vLLM 0.34.0), 6 toolkit live runs streamed a reasoning item and then a function call at output index 2, and `response.completed` listed a second reasoning item never streamed; go-ai v0.7.0 refused each reply ("output 1 wasn't added"), and `agent`'s repeat rules don't cover it (`docs/toolkit.md`, "The live runs").
- coordinator · roadmap/experiment.harness.spike-go-harness.toml, `toolkit-measurement`: add that the `frontier` ledger stands at 76 of 100 after `toolkit`'s live runs.
- coordinator · roadmap/experiment.harness.spike-go-harness.toml, `lab-shell`: add that the lab shows the person approving a `run_command` call the call's `description` argument, which the model writes for them.
- coordinator · roadmap/experiment.harness.spike-go-harness.toml: add task `sandbox-seam`, ordered at the next plan: export the command sandbox as a `toolkit.Sandbox` interface the host chooses at `toolkit.New`, move the Linux implementation into a package of its own, and make its escape tests a `sandboxtest` suite every implementation passes; design the interface with a second platform, such as macOS's Seatbelt, in view.
- claude-plugins · marathon (retro candidate): a spike's `repos` may take a lower-level library a task changes (manifest.md says the spike's own repository only).
