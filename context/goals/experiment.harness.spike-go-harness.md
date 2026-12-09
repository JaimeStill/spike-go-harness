# goal · experiment.harness.spike-go-harness

- **State:** brief ready
- **Task:** toolkit
- **Branch:** toolkit

## Tasks

1. [x] design
2. [x] foundation
3. [x] requests
4. [x] sessions
5. [x] durability
6. [ ] toolkit
7. [ ] lab-shell
8. [ ] lab-sessions
9. [ ] store-blob
10. [ ] store-postgres
11. [ ] store-measurement
12. [ ] hooks
13. [ ] tools
14. [ ] artifacts
15. [ ] compaction
16. [ ] skills
17. [ ] background-tasks
18. [ ] subagents
19. [ ] mcp
20. [ ] mcp-extensions
21. [ ] toolkit-measurement
22. [ ] compaction-measurement
23. [ ] answer

## Task brief · experiment.harness.spike-go-harness · toolkit

**Problem**

The harness has no real tools, so nothing shows whether it can do useful work. A command tool also needs
limits: policy decides whether a call runs, but nothing limits what a running command can touch. The
harness's own features must be Go code; external programs are something the model uses, never something
the harness depends on.

**Behaviors**

1. A host gives the toolkit one `Permissions` value, which governs its file tools and its commands alike:
   `Restrict` and `Write` (paths), `Network` (on or off), and `Env` (variable names).
2. Reads are open except in restricted places. These are known credential locations, other sessions'
   spaces, and whatever the host adds, such as its own stored data. `Restrict` wins over `Write`.
3. Writes and deletes work only in the session's own space and the host's `Write` places.
4. Six file tools, written in Go, need no installed program: read, list, search, write, edit, and delete.
   A relative path means the session's space. A symlink can't lead them past a permission, even one
   changed while a call runs.
5. A command tool runs a command through the machine's shell, exactly as the model wrote it, starting in
   the session's space. It takes the command, a short description, and how long to wait. A command still
   running after the wait returns its log's path.
6. The kernel holds a command, and everything it starts, to the same permissions. It can't read the
   environment of the program that started it, signal it, or reach Docker, systemd, D-Bus, or ssh-agent
   sockets, with the network off or on. With the network off it opens no sockets.
7. A command gets only a basic environment and the variables `Env` names. `~` still means the user's home.
   Temporary files and caches go to the session's space.
8. Where the kernel can't enforce the permissions, or there is no shell, creating the command tool fails
   with the reason. The file tools still work. There is no unconfined fallback.
9. By default policy, file tools run without asking, and so do commands with the network off. Commands
   with the network on ask. A host's rules can still ask or deny. The tool fact `ScratchOnly` becomes
   `Confined`: writes only where the host permits.
10. Long output is shortened to its start and end, with the full log kept in a file. Bytes that aren't
    valid UTF-8 are replaced, so a result never fails for its encoding.
11. Cancelling an answer, or its normal end, stops every command it started and all their descendants.
12. If the harness is killed while a command runs, the resumed answer collects that command's result and
    never starts it twice. If the run was lost, the model is told it may have run.
13. `agent` names calls by entry: `Decision`, both `Suspended` lists, `ToolCall`, and `ToolResult`. Two
    pending calls that share a call id can be decided separately.
14. A session returns its current branch's last entry without copying the branch, and can open its space
    only if it already exists.
15. A session's space is `~/agent/<program>/<session>` by default, made on first use and closed to other
    users. The host gives the program name, or sets another location. With neither, or with no home
    directory and no location set, opening a space fails with the fix. Deleting a session deletes its
    space.

**Test seams**
- The toolkit as a tool source given to an agent with a scripted model.
- The sandbox directly, with a test per escape: writes, deletes, and renames outside; links; another
  session's space; restricted reads; sockets; and the starter's environment and signals.
- The public APIs of `agent` and `session`, for 13 to 15.

**Slices**
1. Go 1.27.5; currency exits 0.
2. `agent` names calls by entry; tests, walk-through, and docs follow.
3. The session's last entry, opening its space only if it exists, and the `~/agent` default.
4. `Permissions` and the six file tools, with the `Confined` fact.
5. The sandbox: file limits, restricted reads, and sockets, with the network off and on, and its refusal.
   It first proves that every descendant can be stopped, even one that starts its own process session.
6. The command tool: run, wait, log, output, environment, and stopping.
7. Collecting a result after a crash, proven by killing the harness mid-command.
8. Live runs of small real tasks on `agent`, and a few on `frontier`, through the integration tier; then
   the toolkit's evidence page, the architecture page, and the harness-kinds page.

**Out of scope**
- The web lab, and measuring the command tool alone against the full toolkit.
- Images, commands that outlive an answer, and child agents' permissions.
- Any agent identity, which `experiment.auth` would own.
- Memory, CPU, and disk limits, and sandboxes for macOS and Windows.

**Known limits, to document**
- A command can change permissions, timestamps, and extended attributes on the user's files outside its
  spaces, though not their contents.
- File names in a restricted directory still show, and an existing hard link to a restricted file can be
  read.
- A secret in a place nobody restricted, such as a project's `.env`, can be read and sent to the model
  provider.
- With the network on, a command can reach every address, local APIs included.

**Door**

Two-way. Nothing is released, and stored sessions keep their format. `agent`'s API change and the new default
location break only this repository's own callers.

## Progress

slices 8/8 committed · standards ✓ · spec ✓ · editor ✓
- slice 1 landed on main ahead of the task, in frontier-models' `post-quantum-rekey` (`d7c01d7`); currency exits 0.
- escalation, slice 5: fork the supervisor directly from the running host, or start the host's binary again? Fork it directly.
- escalation, slice 5: where a `Write` directory directly holds a restricted place, may commands be stricter than the file tools, unable to create, delete, or rename entries directly in it? Yes, documented, and told to the model.
- escalation, spec review: the supervisor's memory, tracing, and descriptor controls were also refused by Yama; run them from the supervisor's parent, or say both refuse? Run them from the parent.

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
- claude-plugins · marathon (retro candidate): a spike's `repos` may take a lower-level library a task changes (manifest.md says the spike's own repository only).
