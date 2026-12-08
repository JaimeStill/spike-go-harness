# goal · experiment.harness.spike-go-harness

- **State:** building
- **Task:** durability
- **Branch:** durability

## Tasks

1. [x] design
2. [x] foundation
3. [x] requests
4. [x] sessions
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

## Task brief · durability

**Problem**

A turn is stored only after its tools have run. A crash in a tool loses the reply, its usage, and
finished outputs, and the next answer may repeat what the tools did. A crash while an approved call
runs leaves it looking undecided, so approving it again runs it again. A host can't tell which
sessions a crash cut off.

**Behaviors**

What is stored
1. An answer's first append starts with a `Begin` entry. An answer that stores nothing has neither
   `Begin` nor `End`.
2. A reply's items and its `Response` are stored before any of its tools run. `ToolCall` is yielded
   after that append.
3. A `ToolStart` entry is stored just before each tool run. It identifies the call by entry id, and
   holds the normalized arguments and a run key. If that append fails, the tool doesn't run, so of
   two simultaneous `Resume`s only one runs an approved call.
4. Each tool output has its own append, and its `ToolResult` is yielded after it. A suspension is
   stored at once as a `Stop`; the turn's last `Stop` still lists every waiting call.
5. An `Appended` follows each append, unless the answer was cancelled. A turn still has one
   `TurnEnd`, after its last append. Streamed model events are yielded as they arrive, provisional
   until the reply's `Appended`.

How an answer ends
6. An answer stores an `End` before its closing event: finished, stopped, failed, or cancelled. It
   shares the last turn's append when that append settles how the answer ends and no background task
   is running or has items to deliver.
7. A cancelled or failed answer, a caught panic included, closes its calls that have no output and
   don't wait, in the same append as its `End` and with no `ToolResult`. A started call's output
   says it was cancelled, or failed, and may have run; an unstarted call's says it didn't run.
   Neither holds a panic's value or an error's text. Waiting calls keep waiting. A panic is then
   raised again with its original value.
8. A tool's successful result is stored even when the answer was cancelled as the tool ran.
9. When the `End` can't be stored, a successful answer ends with the store's error, and a failed or
   cancelled one with an error matching both causes. After a conflict, nothing more is stored.

What a session says
10. `Session.Unfinished` is true when the last `Begin`, `End`, or move in the stream is a `Begin`
    that no fork copied. It can't tell a running answer from a dead one.
11. A call's last entry on its branch gives its state: the call alone, never started; a `ToolStart`,
    cut off; a `Stop` listing it, waiting; an output, answered. An output after a `ToolStart`
    answers the started call, even when two calls share an id.
12. Moving to, or forking at, a path with a cut-off or never-started call is refused. Sessions
    stored before this task still open, and aren't unfinished.

Continuing an unfinished answer
13. `Run` and `Await` first settle the calls that have no output, in order and ahead of new input.
    While a call waits, they end with `ErrPending` and settle nothing.
14. `Resume` takes decisions for the waiting calls alone, and settles the others in the same pass.
    With none waiting, it ends with `ErrNothingPending`.
15. A never-started call is checked as new, and may be asked. A cut-off call gets an error output
    saying it was interrupted and may have run, unless it reruns (19).
16. Settled calls are reported as `Resume`'s are: no `ToolCall`, then a `TurnEnd` whose `Call` is 0.
    If one is asked or suspended, the answer stops with no model call, and its input isn't stored.
17. If the final tool had succeeded since the turn's last `Stop`, the answer ends with `Final` once
    no call is open. If the last reply was complete, it ends with a nil `Response`. Neither calls
    the model, unless nothing needed settling and there is new input, `Before`'s included.
18. In a session that isn't unfinished, a call with no output that doesn't wait is refused, as
    today.

Running a call again
19. A cut-off call reruns when its tool is replay-safe, its source is trusted, policy doesn't deny
    it, and it has rerun fewer than `Agent.MaxReruns` times since its last `Stop`. Zero reruns
    nothing. At the limit, the output says how many times the call was interrupted, and the answer
    goes on.
20. A rerun uses its `ToolStart`'s arguments. An approved call uses those its `Stop` stored, or,
    when suspended, its `ToolStart`'s. `Normalize` runs again only when none are stored. Policy is
    checked again on them: a deny wins, and an ask counts as approved.
21. `tool.Call.RunKey` is the same on every crash rerun, and new after a new approval.

Proof
22. A process killed at each of these points is continued by another, with no finished tool run
    again: in the first model call; in a tool, replay-safe or not, after another's output; in an
    approved call; beside a suspended call; between turns; and in a tool that kills every process
    that runs it.

**Test seams**
- `session`'s public API, on the memory and JSONL backends.
- `agent`'s event stream and the session it leaves, with the stand-in model endpoint.
- For 22, a child process killed by the test, over a JSONL store.

**Slices**
1. The session's new entries, call states, and `Unfinished` (10-12). Nothing writes them yet.
2. Answers store `Begin` and `End`, with turns still in one append (1, 6, 9, 17's complete reply).
3. Settling and closing, in the pass `Resume` already has: starts, separate outputs, stored
   arguments, and every cut-off call answered as interrupted (3-5, 7, and 8 for that pass; 13-16,
   17's final tool, 18, 20).
4. `Run`'s own turns stored step by step (2-5, 7, 8). Slice 3 already settles what a crash leaves.
5. Reruns: the limit, trust, and the run key on `tool.Call` (19-21).
6. The killed-process tests, and an offline walk-through a person runs: crash at a chosen point,
   list the unfinished sessions, and continue one (22).
7. The evidence page for durability, linked from the evidence list, with its known limits and the
   appends each turn makes; the architecture's settled sections and open questions.

Each slice updates the package documentation of what it changes.

**Out of scope**
- Timing the extra appends (`store-measurement`).
- Limiting crashes that repeat outside a tool, and knowing which answers still run: the host's.
- Background tasks' lost work and undelivered items (`background-tasks`).
- Storing partial replies, running a reply's tools in parallel, and a lease on a session.
- Live model calls, and any change to go-ai or the store's contract.

**Door**

Two-way. Only the spike's repository changes, and nothing is released. Sessions written after this
task can't be read by earlier builds, which refuse the new entry kinds.

**API**

- `session.Begin`; `session.End` with `Outcome` (`Finished`, `Stopped`, `Failed`, `Cancelled`);
  `session.ToolStart` with `Entry`, `Arguments`, `RunKey`.
- `Session.Unfinished() bool`; `Session.Unanswered() []session.OpenCall`.
- `Agent.MaxReruns`, at 2 up to 3 runs; `tool.Call.RunKey`.
- A cut-off call that policy now denies gets the "interrupted and may have run" output.

## Progress

slices 7/7 committed, and a gap closed after them (`615979d`: `Begin` ahead of every first model call) · standards ✓ (`92a6d01`) · spec round 2: 1 gap · editor ✓
- redirect, during the spec review: fix the session left stuck by identical calls now, rather than record it as a known limit.
- escalation, on that fix: do only a `Stop`'s calls name entry ids, or tool outputs too? Both: `session.Pending.Entry`, `session.Suspended{Entry, Call}`, and `session.Item.Answers`.
- spec round 1's gaps are closed (`6cd0b33`, `f136cf1`), and round 2's (`7fc008a`: version 1 records follow `main`'s matching rule). Next: the spec review confirms the last, and the editor.

## Decisions

- setup: built on Mikoshi's `sdk/agent` (capstone-mikoshi `5d2e275`), copied and restructured; rejected ADK-Go, eino, langchaingo, and Genkit, each its own model client.
- requests: `tools` keeps sending a tool result made only of text as one string when it adds image parts, since vLLM's Responses refuses a list; turns keep their parts.
- sessions: a fork copies its path; rejected a reference to the parent, whose deletion would then be refused, delete the fork, or break it. Both sessions name the same blob keys, so `artifacts` must not delete a blob a fork still names.
- sessions, durability: a fork marks the entries it copies, the usage and each `Begin` and `End` included; `compaction`'s totals, and whatever counts a session's answers, skip them.
- sessions: left for `lab-shell`, API friction the walk-through showed: no method returns the current branch's last entry, so a host copies the whole branch; `agent.ToolResult` doesn't say whether the call ran, was refused, or was denied; `Session.Scratch` creates the directory even for a host that only looks.
- durability: what a later task stores about a call names it by entry id, as outputs, stops, and tool starts do, since a model may repeat a call id. `session.Child` still names its call by call id, and `tool.Call` doesn't carry the entry id, for `subagents` to settle.
- durability: left for `lab-shell`, more API friction: `Turn.Suspended` and `Result.Suspended` hold calls without their entry ids, so a host that must tell identical ones apart asks `Session.Waiting`; `agent.Decision` names its call by call id, so calls that share one are decided by order.
- durability: left for `answer`, names the library's surface should tell apart: the state `session.Waiting`, the method `Session.Waiting`, and the event `agent.Waiting`; the function `session.Unanswered` and the method `Session.Unanswered`.
- durability: rejected DBOS and Temporal, which bring their own database or service.
- durability: rejected storing partial replies, so `lab-shell` shows streamed events as provisional until the reply's `Appended`.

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
- claude-plugins · marathon (retro candidate): a spike's `repos` may take a lower-level library a task changes (manifest.md says the spike's own repository only).
