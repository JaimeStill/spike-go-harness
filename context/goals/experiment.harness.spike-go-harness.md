# goal · experiment.harness.spike-go-harness

- **State:** brief ready
- **Task:** foundation
- **Branch:** foundation

## Tasks

1. [x] design
2. [ ] foundation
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

## Task brief · experiment.harness.spike-go-harness · foundation

**Problem**

The spike has an approved architecture and no code. Every later layer builds on the loop, so Mikoshi's
`sdk/agent` (capstone-mikoshi `5d2e275`) must first be restructured into `tool`, `policy`, `task`,
and `agent`, with imports that only point one way and its behavior still proven by its tests.

**Behaviors**

Gates
1. The check builds, vets, lints, and tests (with the race detector) every module `go.work` lists,
   beside the two context lints. Currency also reports `go.mod` pins that trail, and fails when a
   tool it runs fails, where today it passes.
2. Import fences fail the check: `tool` and `task` import only the standard library and go-ai;
   `policy` adds `tool`; `agent` adds all three.

`tool`
3. A tool declares facts (read-only, destructive, replay-safe, confined to scratch), never an
   effect. Its `Run` takes a call (id, arguments, scratch) and returns a result of content parts.
   An empty result is sent as empty text; a part go-ai can't send in a tool output becomes an error
   output, and the answer goes on.
4. Tools reach an agent through a `Source`, whose read can fail. A `List` of tools is a source.

`policy`
5. Rules decide in Mikoshi's order: deny wins, then the most specific rules, then ask over allow.
6. With no matching rule, a call is allowed when its trusted facts say read-only or confined to
   scratch, and asked otherwise. Hints from an untrusted source allow nothing. A tool claiming both
   read-only and destructive asks.
7. "Always" gives an allow rule on the permission key's value, or on the whole tool when it has no
   key, and gives none when the call omits the key.

`task`
8. `task.Start` starts background work from an answer's context under an id the caller gives. It
   refuses a start beyond the limit, and a context that belongs to no answer. A task can't start
   another task from its own context.

`agent`
9. `Agent` holds what is reused; `Answer` holds one answer's items, wake, `Before`, and scratch.
   `Run`, `Resume`, and `Await` each return one sequence of typed events and errors. The last event
   of an answer that doesn't fail carries its `Result`.
10. Events reach the host one at a time, on its own goroutine. The turn cycle doesn't go on until
    the host's loop body has handled the cycle's event, so a turn saved in the body is saved before
    the next model call.
11. A background task's end reaches the host at once, even while a model call or tool is blocked,
    and before the turn whose input holds that task's items.
12. Breaking out of the loop cancels the answer and its tasks. Breaking out, cancelling the context,
    and failing all return only once every task has ended, and none yields a task end from the
    shutdown. A panic in a tool's `Run` is raised again on the host's goroutine.
13. Sources are read once, when an answer starts. A failed read, or one tool name offered twice,
    ends the answer with an error before the first model call.
14. Sources are given as `Trusted` or `Untrusted`: policy sees the first's claims as facts and the
    second's as hints. With no scratch given, "confined to scratch" allows nothing.
15. An asked call stops the answer once its turn is yielded. Each pending call carries the rule
    "always" would add; the host adds it to its own rules before it resumes.
16. Everything else Mikoshi's loop does carries over: normalized arguments, error outputs, quoted
    invalid arguments, suspended calls, the bound on model calls, waits and wakes, delivery of ended
    tasks' items together and ahead of `Before`'s, and resuming with a decision per pending call.

Documentation
17. The architecture page gives the four layers' imports and settled answers, and corrects what the
    source contradicts. A page for evidence item 3 maps each Mikoshi identifier to its new home or
    its removal, and is linked from the context README.

**Test seams**
- Each package's exported API, from external test packages. `agent` runs against go-ai's test
  server, as Mikoshi's tests do.
- Each of Mikoshi's 36 tests has a counterpart. Those on removed surface test its replacement: the
  default from facts for `Default`, and the call's id for `CallID`.

**Slices**
1. The module, the gates, and `tool` (1-4).
2. `policy`: rules, the default from facts, and "always" (5-7).
3. `task`: start, the limit, and the group `agent` drives (8).
4. `agent`'s `Run`: the event stream, sources, trust, and the turn cycle (9, 10, 13, 14, and 12 and
   16 without tasks or asks).
5. Asks, suspended calls, and `Resume` (15, and its part of 16).
6. Background tasks in an answer, waits, wakes, and `Await` (11, and the rest of 12 and 16).

The fences (2) arrive with each package. The documentation (17) is the editor's pass.

**Out of scope**

The store and sessions, agent-created scratch, request controls, retry, hooks beyond the interim
`Before`, image parts, child agents, records that outlive an answer, the lab, CI, and any change to
go-ai.

**Door**

Two-way. The change stays in the spike's repository, nothing is released, and later tasks may revise
the API.

**Settled API**

- **agent**: `Agent{Client, Model, Instructions, Policy, Trusted, Untrusted, MaxCalls, MaxTasks}`;
  `Answer{Items, Wake, Before, Scratch *os.Root}`;
  `Run(ctx, Answer)`, `Resume(ctx, Answer, []Decision)`, `Await(ctx, Answer, start)`, each returning
  `iter.Seq2[Event, error]`; events `ModelEvent, ToolCall, ToolResult, Waiting, TaskEnd, TurnEnd,
  AnswerEnd` behind a closed interface; `Turn, Result, Decision, Unanswered`;
  `Pending{Call, Arguments, Value, Always *policy.Rule}`; Mikoshi's remaining errors.
- **tool**: `Tool{Name, Description, Parameters, Key, Facts, Normalize, Run}`;
  `Facts{ReadOnly, Destructive, ReplaySafe, ScratchOnly}`; `Call{ID, Arguments, Scratch}`;
  `Result{Parts}`; `Text`; `Source{Tools(ctx) ([]Tool, error)}`; `List`; `ErrSuspend`.
- **policy**: `Effect` (allow, deny, ask); `Call{Tool, Key, Arguments, Facts, Hints}`; `Policy`,
  `Func`, `Rule`, `Rules`, `Default`, `Always`.
- **task**: `Start(ctx, id, work)`, `ErrLimit`, `Options{Limit, OnEnd}`, `NewGroup`,
  `Group{State, Take, Wait, Settle, Stop}`.

## Progress

slices 6/6 committed · standards done · spec done (1 gap, closed) · editor done

For the slice briefs:

- Module `github.com/JaimeStill/spike-go-harness`; go-ai v0.7.0; no `replace`.
- Follow `~/architecture/go-storage` `scripts/check/go.sh` and `scripts/currency.sh`, with modules read
  from `go.work` as `~/experiments/spike-harness-driver/scripts/check.sh` does. Build with
  `go build -o /dev/null ./...`.
- Depguard: one strict rule per package, entries anchored with `$`. Tests may import their own
  package; `agent`'s tests also import go-ai's `aitest` and `format/completions`.
- Mikoshi's two tests that wait on `OnTaskEnd` inside `OnWait` (`task_test.go:331`, `362`) would
  deadlock on one stream: run them against `Group`, with plain cancellation tests in `agent`.
- `Run`'s doc comment says that a loop body which blocks on a later event deadlocks.
- Architecture page corrections: Mikoshi's loop never used `Store`; turn step 1 omits `Before`'s items;
  `OnWait` could start tasks; pending calls and usage are `Turn` fields; "always" when the call omits
  its key; who creates scratch and stores turns until `sessions`.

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
