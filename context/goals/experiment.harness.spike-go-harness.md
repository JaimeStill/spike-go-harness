# goal · experiment.harness.spike-go-harness

- **State:** building
- **Task:** sessions
- **Branch:** sessions

## Tasks

1. [x] design
2. [x] foundation
3. [x] requests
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

## Task brief · sessions

**Problem**

The harness stores nothing. A host passes every item to each answer and saves turns itself, a restart
loses what a person needs to approve a waiting call, and "always" rules live only in host code.
`durability`, `lab-shell`, and the blob and PostgreSQL backends all build on a store and on sessions
that don't exist yet.

**Behaviors**

Store
1. A stream is append-only and named by a slash-separated path. An append names the position it
   expects, stores its records whole or not at all, and fails with `store.ErrConflict` when the
   stream is elsewhere, a deleted stream included.
2. A read is a lazy sequence of records after a position. Streams list by prefix, and a whole stream
   can be deleted.
3. A record carries a kind, a schema version, and a payload, and is never rewritten. The layer that
   owns a kind upgrades older versions on read; an unknown kind or a newer version is an error.
4. A blob is put, opened, and deleted by a key its caller chooses and uses once.
5. Memory and JSONL backends implement streams and blobs, and pass one importable conformance suite
   that other modules can run.
6. A JSONL append is flushed to disk before it returns. Several processes may write to one directory;
   a stale append conflicts across processes. A torn last line is skipped by a read and removed by
   the next append. No stream name or blob key escapes the directory. On Windows, opening the store
   returns an unsupported error.

Policy
7. Rules live in streams the host names; adding or revoking one appends a record. A decision reads
   several streams, nearest first: a matching deny in any wins, then the nearest stream with a
   matching rule decides by the existing order, then the default from facts. Rules kept in code
   still work.

Session
8. A session is a stream of entries forming a tree, each with an id and a parent: items, a `Response`
   (call, model, usage, duration), or a `Stop` (pending and suspended calls). Only items reach the
   model. Every item kind survives storage unchanged, encrypted reasoning included.
9. Reopening a session, in another process too, restores its current branch, its items, and its
   waiting calls with their normalized arguments and "always" rules. A reader catches up from a
   position.
10. The current branch is the last entry appended, unless a later stored move names another. Moving
    to an earlier entry and appending makes a branch; moving before the first entry starts a new
    root.
11. A fork copies the path to an entry into a new session, possibly in another store, names its
    parent and entry, and marks copied usage. It survives its parent's deletion.
12. Moving to, or forking at, an entry that would leave a call unanswered without its `Stop` is
    refused.
13. A child session starts empty, names the call that started it, and lives under its parent's stream
    path. Creating one never writes to the parent's stream.
14. Deleting a session deletes its descendants first, with each one's scratch, and never its forks.
    Repeating an interrupted delete finishes it.
15. Each session has its own scratch directory, under a root the host sets or a private one in the OS
    temporary directory that must belong to the current user. It is recreated when missing.

Agent
16. An answer takes a required session and its new input. `Run`, `Resume`, and `Await` read history
    from the session, and `Resume` works after a restart.
17. Finished tasks' items, the host's input, then `Before`'s items are stored in one append before the
    model call that reads them, so a failed call loses none of them.
18. A turn's reply items, `Response`, tool outputs, and any `Stop` are stored in that order, in one
    append after its tools. Leaving the loop doesn't cut off that append once it starts.
19. An `Appended` event with the stored entries follows every append and precedes the turn's
    `TurnEnd`.
20. A conflicting append ends the answer with an error matching `store.ErrConflict`, and the answer
    stores nothing more.
21. An answer's sequence is single-use: a second range yields an error and stores nothing.
22. The agent opens the session's scratch when an answer starts and closes it at the end.
23. A stored call whose arguments aren't a JSON object is sent with them wrapped in one, on a copy:
    the session and the policy check keep the original.

**Test seams**
- The store's stream and blob interfaces, through the conformance suite; JSONL's crash and
  multi-process cases through its public API and its files.
- `policy`'s decision, over a stored rule set.
- `session`'s public API, on both backends.
- `agent`'s event stream, with the existing stand-in model endpoint. The existing agent tests move to
  sessions and keep what they prove.

**Slices**
1. Upgrade: fnox to 1.52.0. Currency exits 0, the check passes, and the gateway token still resolves,
   without printing it or sending a model call.
2. The store, its conformance suite, and the memory backend (1-5).
3. The JSONL backend (5, 6).
4. Stored policy rules (3, 7).
5. The session tree: entries, reopening, reading, and moving (8-10, 12).
6. Forks, children, deletion, and scratch (11-15).
7. The agent on sessions: input, turns, events, conflicts, resuming, and scratch, with every caller
   and the live tier converted (16-22).
8. Arguments that aren't an object (23), then the evidence page for sessions, the architecture page's
   settled sections and open questions, and an offline walk-through a person can run: answer, stop on
   an approval, restart, resume, branch, fork, and delete.

Each slice that adds a package sets its import fence and package documentation. The base module
still imports only the standard library and go-ai.

**Out of scope**
- Storing a reply before its tools run, replay after a crash, and the restart limit (`durability`).
  Until then, a crash or cancel while tools run loses that turn, and the next answer may repeat a
  tool's effects.
- The blob and PostgreSQL backends, and measuring backends against each other.
- Held results and paused children (`background-tasks`, `subagents`), and whether a child shares its
  parent's scratch (`subagents`).
- Compaction entries, usage totals, artifacts, and image parts.
- Retention and idle sweeps, which are the host's, and preventing a second writer beyond the conflict.
- Live model calls, and any change to go-ai.

**Door**

Two-way. Only the spike's repository changes, nothing is released, and no stored data exists yet.

## Progress

slices 8/8 committed · standards done · spec done · editor —
- the API shape the plan rounds settled is in `.agent/state/sessions-api.md`, not committed

## Decisions

- setup: built on Mikoshi's `sdk/agent` (capstone-mikoshi `5d2e275`), copied and restructured; rejected ADK-Go, eino, langchaingo, and Genkit, each its own model client.
- foundation: a tool name two sources offer is an error, which `mcp` relies on; rejected a prefix per source, since rules match on tool names.
- requests: `tools` keeps sending a tool result made only of text as one string when it adds image parts, since vLLM's Responses refuses a list; turns keep their parts.
- requests: left for `sessions`, outside the brief: a stored call whose arguments aren't a JSON object goes out in Messages with an `input` that isn't an object, which a strict endpoint may refuse on every later call. The proposed fix wraps them in an object on a copy of the input as the request is built, never in `quoteArguments`, whose result the policy check reads.
- sessions: a waiting call always has a `Stop` entry after it, so once `durability` splits a turn's append, an unanswered call with no `Stop` was cut off by a crash.
- sessions: a fork copies its path; rejected a reference to the parent, whose deletion would then be refused, delete the fork, or break it. Both sessions name the same blob keys, so `artifacts` must not delete a blob a fork still names.
- sessions: usage copied into a fork is marked, and `compaction`'s totals skip it.
- sessions: a child session lives under its parent's stream path; rejected a record in the parent's stream, which would conflict with the running answer.

## Pending edits

- coordinator · roadmap/experiment.harness.spike-go-harness.toml, `requests` and `compaction-measurement`: drop "once that alias exists" and "once it exists", since `frontier` exists.
- coordinator · roadmap/experiment.harness.spike-go-harness.toml, `compaction`: the ai-hosting session reports that Torii serves tokenize only on `embedding`, so go-ai's `Tokenize` gets 404 on `agent` and `frontier`. Its plan chooses between reported usage alone and asking ai-hosting for a tokenize route on `agent`; a row's tokenizer wouldn't count for gpt-5.2.
- go-ai · add a typed error for a token source's failure, or a way to tell that a stream had started. Without one, `agent/repeat.go` matches the error text `ai: generate stream: token: `.
- capstone-mikoshi · `internal/app/infrastructure.go`: replace the model client's `http.Client.Timeout` (2 minutes in `config.json`), which cuts off a reply still streaming, with go-ai's `StreamIdleTimeout`.
- capstone-mikoshi · `sdk/agent`: fix four flaws, read in the source at `5d2e275` and not reproduced there:
  - `agent.go` `check` tests only that what `Normalize` returns starts as a JSON object. Truncated JSON, or an object that repeats a name, matches no rule on an argument's value, so it slips past a deny on that value when a whole-tool allow matches.
  - `agent.go` `output` takes a tool result that isn't valid UTF-8. go-ai can't encode it, so the next model call fails and ends the answer. `OnTurn` has the turn by then, so a store that keeps the bytes unchanged holds a session that can't be sent again. Mikoshi's app encodes turns with `encoding/json`, which replaces the invalid bytes.
  - `task.go` `start` counts a task that calls `runtime.Goexit` as running for good, so an answer that waits on it goes on only at a wake, another task's items, or a cancel.
  - `task.go` `settle` waits on a `sync.WaitGroup`, so a `Start` as the last task ends, while a stopping answer waits, can panic.
- go-storage · `scripts/currency.sh`: compare each `mise.toml` pin with `mise latest`, and fail when it returns nothing, as this spike's `scripts/currency.sh` does. The script reads `mise outdated`, which exits 0 with nothing to report when its version lookups fail, so currency can pass with the mise tools unchecked.
- claude-plugins · marathon (retro candidate): a spike's `repos` may take a lower-level library a task changes (manifest.md says the spike's own repository only).
