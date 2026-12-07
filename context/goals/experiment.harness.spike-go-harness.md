# goal · experiment.harness.spike-go-harness

- **State:** idle
- **Task:** none
- **Branch:** none

## Tasks

1. [x] design
2. [x] foundation
3. [ ] requests
4. [ ] sessions
5. [ ] durability
6. [ ] lab-shell
7. [ ] store-blob
8. [ ] store-postgres
9. [ ] store-measurement
10. [ ] hooks
11. [ ] tools
12. [ ] artifacts
13. [ ] compaction
14. [ ] skills
15. [ ] background-tasks
16. [ ] subagents
17. [ ] mcp
18. [ ] mcp-extensions
19. [ ] toolkit
20. [ ] compaction-measurement
21. [ ] answer

## Decisions

- setup: built on Mikoshi's `sdk/agent` (capstone-mikoshi `5d2e275`), copied and restructured; rejected ADK-Go, eino, langchaingo, and Genkit, each its own model client.
- foundation: the host stores each turn in its loop body until `sessions`; no interim `Store`.
- foundation: `Answer.Before` is interim; `hooks` replaces it with an interceptor.
- foundation: the host opens scratch; `sessions` moves its creation into `agent`.
- foundation: the host adds an "always" rule itself; `sessions` moves rules onto the store.
- foundation: a tool name two sources offer is an error, which `mcp` relies on; rejected a prefix per source, since rules match on tool names.
- foundation: a cancelled, failed, or abandoned answer yields no task end from its shutdown; `background-tasks` settles what is recorded.

## Pending edits

- claude-plugins · marathon (retro candidate): a spike's `repos` may take a lower-level library a task changes (manifest.md says the spike's own repository only).
- capstone-mikoshi · `sdk/agent`: fix four flaws, read in the source at `5d2e275` and not reproduced there:
  - `agent.go` `check` tests only that what `Normalize` returns starts as a JSON object. Truncated JSON, or an object that repeats a name, matches no rule on an argument's value, so it slips past a deny on that value when a whole-tool allow matches.
  - `agent.go` `output` takes a tool result that isn't valid UTF-8. go-ai can't encode it, so the next model call fails and ends the answer. `OnTurn` has the turn by then, so a store that keeps the bytes unchanged holds a session that can't be sent again. Mikoshi's app encodes turns with `encoding/json`, which replaces the invalid bytes.
  - `task.go` `start` counts a task that calls `runtime.Goexit` as running for good, so an answer that waits on it goes on only at a wake, another task's items, or a cancel.
  - `task.go` `settle` waits on a `sync.WaitGroup`, so a `Start` as the last task ends, while a stopping answer waits, can panic.
- go-storage · `scripts/currency.sh`: compare each `mise.toml` pin with `mise latest`, and fail when it returns nothing, as this spike's `scripts/currency.sh` does. The script reads `mise outdated`, which exits 0 with nothing to report when its version lookups fail, so currency can pass with the mise tools unchecked.
