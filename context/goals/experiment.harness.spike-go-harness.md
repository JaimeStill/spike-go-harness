# goal · experiment.harness.spike-go-harness

- **State:** building
- **Task:** store-measurement
- **Branch:** store-measurement

## Tasks

1. [x] design
2. [x] foundation
3. [x] requests
4. [x] sessions
5. [x] durability
6. [x] toolkit
7. [x] license
8. [x] lab-shell
9. [x] lab-sessions
10. [x] store-blob
11. [x] store-postgres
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

## Task brief · experiment.harness.spike-go-harness · store-measurement

**Problem**

The spike has three stream backends and no numbers. JSONL and PostgreSQL pass the same contract,
but nothing shows what each costs: per append, on resume, after a crash, under concurrent answers,
and as sessions grow. Evidence item 6 lists the comparison as planned. `answer` needs it to say
which backend a host should choose. The lab runs on JSONL alone, and architecture leaves open
which backends it offers.

**Behaviors**

1. **The benchmark suite.** `storetest` exports a benchmark suite over any `store.Streams`.
   `store/jsonl` and `postgres` each run it from their tests, as they run `RunStreams`.
   - Its workload is synthetic session streams in the shape `durability` stores. Each turn takes
     1 input append, 1 reply append, and 2 appends per call that runs, at n = 2 calls (6
     appends). Payload sizes come from a recorded lab session.
   - The same records are also measured as one append per turn, the layout before `durability`.
   - It measures the backends as built and reaches no model, `agent`, or `session`.
2. **The axes.** Each is a sub-benchmark reporting its own metrics:
   - **Append latency:** a turn's appends, 1 + 2n against 1, on streams already holding 10, 100,
     and 1,000 turns.
   - **Resume cost:** a full read, and a read after the last position, at 10, 100, and 1,000
     turns.
   - **Crash recovery:** listing every stream under a prefix and reading each in full, as finding
     unfinished sessions does, over 1, 100, and 1,000 sessions. JSONL also measures the first
     append after a torn last line.
   - **Concurrency:** 1, 4, 16, and 64 writers, each on its own stream: throughput and append
     latency. PostgreSQL's pool size is reported with each result.
   - **Growth:** bytes stored per session at 10, 100, and 1,000 turns: the JSONL file's size, and
     PostgreSQL's total relation size of both tables.
3. **Outside the measurement.** The check compiles, vets, and lints the benchmarks without running
   them. Without `POSTGRES_DSN`, PostgreSQL's benchmarks skip.
4. **`mise run measure`.** A by-hand task that needs Docker.
   - It starts a fresh PostgreSQL on `POSTGRES_PORT` (5447 by default), its data on a Docker
     volume, never tmpfs. The JSONL benchmarks write to a fresh directory on disk, never tmpfs.
   - It runs each backend's benchmarks with `-count=6` and pipes them through benchstat, which
     joins as a `go tool` at `golang.org/x/perf`'s pseudo-version, in a module other than the
     base. It prints each backend's summary and benchstat's comparison of the two.
   - Acceptance is unchanged.
5. **Throwaway storage.** Whether the run passes or fails, `mise run measure` removes the
   PostgreSQL service, its volume and network, the JSONL directory, and the raw benchmark output.
   It then checks that no such directory, volume, container, or network is left, and exits
   nonzero naming any that is. Storage never grows from run to run.
6. **The findings page.** `docs/store-measurement.md` is the only thing a run leaves behind. It
   holds:
   - the recorded run's date, versions, machine, and storage;
   - a compact table per axis, each cost with its cause in the code, such as JSONL's read decoding
     from the file's start, PostgreSQL's one insert per record, and its read's page of 256;
   - benchstat's comparison, with nothing raw.

   Each slow path it finds becomes a Pending edit, not a fix.
7. **The lab's `store` block.** The lab's configuration chooses its streams backend once per
   process:
   - `jsonl` by default, under the data directory as now;
   - `postgres` with a DSN, both overridable by `LAB_*` variables. Startup applies
     `postgres.Migrations()` and fails naming the problem when the DSN is missing, the database is
     unreachable, or a migration fails.
   - `chat.Service` takes the host's `store.Streams` instead of opening JSONL itself. Settings and
     scratch stay on disk for both backends.
8. **The backend label.** The page header names the backend in force, "JSONL" or "PostgreSQL", as
   read-only text after the title. It has no role, no tab stop, and nothing to click. The words
   version and `?actions=` are removed; the item actions are glyphs alone.
9. **The docs.**
   - Evidence item 6 and the sessions page link the findings page, and no longer call the
     measurement planned.
   - Architecture's `store` and `postgres` sections link it. The lab section answers its open
     question: one backend per process, chosen in configuration, and none per session.
   - The lab page says how to run the lab on PostgreSQL, records the walk-through rerun on it,
     and drops the glyphs-version step.
   - The instructions gain the `mise run measure` line.

**Test seams**

- The `storetest` benchmark suite over `jsonl` and over `postgres` (on `pgtest`), run in
  `mise run measure`.
- `mise run measure` run once by hand; afterwards `docker volume ls`, `docker ps -a`,
  `docker network ls`, and the disk show nothing of it, after a passing run and after a forced
  failure.
- The lab's configuration tests for the `store` block's defaults, overrides, and refusals, in the
  check.
- The browser tier for the header label and the actions without `?actions=`.
- Overflow captures of the header with the "PostgreSQL" label and a waiting-session count, at
  390px and 1280px, light and dark, text at 100%, with nothing scrolling sideways.

**Slices**

1. **The suite on JSONL.** The `storetest` suite and the JSONL run (behaviors 1–3). Done when a
   by-hand `-bench` run on JSONL reports every axis and the check passes.
2. **The PostgreSQL run and `mise run measure`** (behaviors 4–5). Done when one run prints both
   summaries and the comparison, and leaves nothing behind after a passing run and after a forced
   failure.
3. **The findings page** (behavior 6). It records that run's tables, and adds the slow paths it
   names as Pending edits.
4. **The lab on PostgreSQL** (behavior 7). Done when the configuration tests pass and the lab
   starts on both backends by hand.
5. **The label and the glyphs version** (behavior 8). Done when the browser tier passes and the
   overflow captures at both widths meet the lab's standards.
6. **The docs** (behavior 9), with the walk-through rerun on PostgreSQL.

**Out of scope**

- Any change to `store/jsonl`, `postgres`, `session`, or the store contract; fixes become Pending
  edits for `answer`.
- A backend chosen per session, a results view in the lab, and live timings in the lab.
- Blobs in the lab's `store` block; the lab uses streams only.
- Contention between writers on one stream, which `storetest` already proves correct.
- A PostgreSQL server crash and its WAL replay.
- Running the measurement in `mise run acceptance` or in CI.
- web-foundation and web-components: no change, and no upgrade slices.

**Door**

Two-way: nothing is released, the spike's modules are unpublished, and a run leaves no storage
behind.

## Progress

slices 6/6 committed · standards ✓ · spec ✓ (round 2: no gaps) · editor ✓
- slice 1: no recorded lab session exists on this machine; payloads come from the offline walk-through's stored session, embedded as `storetest/session.jsonl`, replaceable by a real lab recording.
- slice 2: `mise run measure` passed in 36 min (a 68-min earlier run was discarded for its labels); forced SIGTERMs and the passing run left no container, volume, network, or directory. Pool fixed at 25 open and idle; benchstat raised `x/sync` and `x/text` in `postgres`.
- slice 3: findings page committed; raw run output deleted; seven slow paths go to Pending edits at the editor pass.
- slice 4: `store` block `{backend, dsn}` with `LAB_STORE_BACKEND`/`LAB_STORE_DSN`; `chat.Service` takes `Streams`; migrations run in the streams node's Start; ran by hand on both backends, refusals exit 1.
- slice 5: glyphs version only; the header label cut the title to "ha…" at 390px.
- escalation, slice 5: where does the backend label go at narrow widths (rec: under the title)? Answer: nowhere in the header; a static read-only row in the Settings dialog, at every width, since it needn't be seen all the time.
- slice 5 rework: the Store row sits after `sl-settings` in the Settings dialog; the header is as before, title whole at 390px.
- slice 6: docs; the lab walked by hand on PostgreSQL through its API with a real answer, branch, forks, delete, and restart; nothing left behind. Next: standards review.
- spec round 1: slow paths → editor; captures exist; measure now refuses a leftover project and the lab runs PostgreSQL in its own project on 5448; the walk rerun in a real browser on PostgreSQL with real answers (1d411e0).
- escalation, spec round 1: keep the walk-through's stored session as the payload stand-in, or record a lab session and rerun the measurement? Answer: keep the stand-in; a pending edit asks `compaction-measurement` to rerun `mise run measure` on a recorded session.

## Decisions

- setup: built on Mikoshi's `sdk/agent` (capstone-mikoshi `5d2e275`), copied and restructured; rejected ADK-Go, eino, langchaingo, and Genkit, each its own model client.
- requests: `tools` keeps sending a tool result made only of text as one string when it adds image parts, since vLLM's Responses refuses a list; turns keep their parts.
- sessions: a fork copies its path; rejected a reference to the parent, whose deletion would then be refused, delete the fork, or break it. Both sessions name the same blob keys, so `artifacts` must not delete a blob a fork still names.
- sessions, durability: a fork marks the entries it copies, the usage and each `Begin` and `End` included; `compaction`'s totals, and whatever counts a session's answers, skip them.
- durability: left for `answer`, names the library's surface should tell apart: the state `session.Waiting`, the method `Session.Waiting`, and the event `agent.Waiting`; the function `session.Unanswered` and the method `Session.Unanswered`.
- durability: `session.Child` names its call by call id, and `tool.Call` doesn't carry the entry id, which `subagents` settles; whatever else a later task stores about a call names it by entry id.
- durability: rejected DBOS and Temporal, which bring their own database or service.
- durability: rejected storing partial replies; the lab shows streamed text as provisional until its reply is stored.
- toolkit: `toolkit-measurement` stays within the `frontier` ledger the live tiers share, at 76 of its 100 requests after `toolkit`.
- toolkit: vLLM 0.34.0's Responses stream sometimes gives a reply go-ai v0.7.0 refuses ("output 1 wasn't added"); `agent` doesn't repeat it, and the toolkit's live tier counts it without failing.
- subagents: proposed, a child starts with its parent's permissions and can only narrow them.
- lab-shell: a call's outcome is worked out from the session's branch alone, and nothing new is stored: Ran when a `ToolStart` precedes its output, Denied for `agent.Resume`'s denial output, Refused for any other output with no `ToolStart`, except the outputs that close a cancelled or failed answer, which carry none. A call the toolkit's permissions refuse has started, so it shows Ran with its error.
- lab-shell: one page-level stream carries every session (`docs/lab.md`). Rejected: a stream per session, and Mikoshi's stream on the POST response.
- lab-shell: a message sent mid-answer joins the running answer through `Answer.Before`. Rejected: Mikoshi's two kinds of send, and blocking sends.
- lab-shell: `sl-call-decisions` and the outcome label live in web-components (v0.6.0); a queued state in `sl-chat-thread` waits. Rejected: copies local to the lab.
- lab-shell: for `subagents`, the Agent select sits at the session toolbar's start (`docs/architecture.md`, "lab"). Rejected: breadcrumbs, and children nested in the session list.
- lab-shell: a call's conditions (what changes what it can do) are chips of their own on the card, apart from its owner, which names whose call it is. Rejected: the network marker on the owner label, a mention in the summary, and the status line alone.
- lab-shell: model and network belong to the session, stored by the lab beside its record and changed only between answers; an answer takes them as they stand when it starts, and nothing records them per answer. Rejected: a toggle per answer, one lab-wide setting, settings reset on each load, and a record of each answer's settings (a second lifecycle for no gain).
- lab-shell: every session setting comes from one client registry, and shows as a row in one "Session settings" dialog behind a menu-glyph button on `m`, a read-only indicator before that button, and a card chip where it applies. Rejected: controls in the toolbar with an overflow disclosure, a summary inside the button, an indicator line under the composer, and the bar's usage slot.
- lab-shell: the Sessions button opens on `t`, as Mikoshi's navigator does, and keeps the harness's word "Sessions". Rejected: Threads, Conversations, Chats, and Contexts.
- lab-shell: long lines in code blocks follow a reader preference, Code lines, defaulting to wrap; web-foundation stores it as `codeLines`, and an opt-in `.code-lines` utility lets a page's own `pre` follow it. Rejected: always wrap, a toggle on each block, and a preference for every long line (`data-lines`, too generic).
- lab-shell: a label is one or two words, its values carrying the detail ("Code lines": wrap, scroll). Rejected: a descriptive label ("Long lines in code blocks" took three lines at 390px).
- lab-shell: a tool name wraps only between its parts, after `_`, `.` or `-`, never mid-part unless one part outgrows the line. Rejected: truncating it with an ellipsis, since a person approves a call by its tool.
- lab-shell: the placeholder pairs glyphs with verbs ("↵ to send · ⇧↵ for a newline"), the keys in words as the field's description, and the field holds at the rows the placeholder wraps to. Rejected: a hint row that's always shown, and words alone (three rows at 390px).
- lab-shell: a lower library changed mid-task is reviewed in full and released at a checkpoint before the slices that use it; the goal's `repos` gains it by a coordinator pull request before BUILD.
- lab-sessions: a branch starts only with Edit on a person's message, through the composer under an
  "Editing a message" strip, and only once the answer is done. Rejected: "Rewind here" on any item,
  and an editor inside the thread.
- lab-sessions: branches are reached in a Branches dialog on `b`, whose button sits before Session
  settings. The dialog is a flat list, the most recent activity first, and each row shows the
  diverging message. Choosing a row moves to that branch's last entry. Rejected: a switcher in the
  thread, and an indented tree.
- lab-sessions: "always" rules are listed and revoked in a Rules section of Session settings,
  covering only the session's own scope, in a list that belongs to the lab. Rejected: a dialog of
  their own, the lab scope, generalizing Mikoshi's `sl-tool-rules`, and a form to add rules.
- lab-sessions: `sl-chat-thread` takes generic per-item actions and emits `action` (v0.9.0). The
  actions are always visible, shown disabled rather than hidden, and named "Edit this message" and
  "Fork from this message". Rejected: a slot per item, properties specific to branching, and
  actions shown on hover.
- lab-sessions: a keyboard shortcut applies only to what the current view reaches. Items take a
  click or tap only.
- lab-sessions: the architect chose glyphs alone, with no hint, for Edit, Fork, New session, and Delete. Rejected: words, and a row in the Settings dialog.
- lab-sessions: the lab builds the branch list from `Sessions.Read`, and `session`'s surface
  doesn't change. Whether `session` should export branches is left to `answer`.
- lab-sessions: an item action's `icon` is a web-icons module's svg markup, which the app imports and passes in; web-icons has no lookup by name, and a runtime import by name fails under Vite.
- store-blob: `blob` stores each blob under its key exactly as given, with no prefix or options; a
  host that wants its harness's blobs kept apart gives the harness its own bucket. Rejected: a
  prefix in an options struct.
- store-postgres: `postgres.New` takes the host's `*sqlate.DB` and imports no go-database package
  or driver; go-database's provider appears only in a test that wires the pool as a host would.
  Rejected: `*database.DB`, which needs the dialect and through it pgx.
- store-postgres: the migration set is fixed-named, with a `harness_` prefix and the history table
  `harness_schema_version`, and the host declares it beneath its own set. Rejected: a prefix or
  schema option, and migrating from `New`.
- store-postgres: Read and List page, releasing their connection before each loop body, and Read
  fixes the stream's end when the range starts. Rejected: one open query held for the whole loop.
- store-postgres: payloads are PostgreSQL `json`, and the module needs a UTF-8 database. Rejected:
  `jsonb`, which refuses `\u0000`.
- store-postgres: any unique violation during an append maps to `store.ErrConflict`, keeping
  sqlate's error, not only one on stream and position as the brief said: two first appends to one
  stream that race fail on the stream table's key.
- store-postgres: `postgres` keeps a private prefix check on `store.ValidateName`, and `jsonl`
  filters impossible prefixes without skipping I/O; whether `store` exports a prefix check is
  `answer`'s. Rejected: exporting one now, a change to the store contract.
- store-postgres: the lab client follows chrome-headless-shell back to Stable, 159.0.8154.59,
  after Chrome for Testing pulled 160.0.8195.19 on 2026-12-10. Rejected: holding at 160, which
  currency reports however the hold is written.
- store-measurement: the store is measured with `testing.B` benchmarks in a `storetest` suite,
  run with `-count=6` and compared through benchstat, a `go tool` at `golang.org/x/perf`'s
  pseudo-version. Rejected: a custom measurement program.
- store-measurement: a measurement's storage is thrown away. `mise run measure` removes its Docker
  volume, network, container, JSONL directory, and raw output whether the run passes or fails, then
  checks that none is left. Only the findings page persists, as compact tables per axis.
- store-measurement: the lab chooses one streams backend per process in its `store` block (`jsonl`
  by default, or `postgres` with a DSN, migrated at startup), shown only as a read-only Store row
  in Settings. Rejected: a backend per session, a results view, and a header label, which cut the
  title to "ha…" at 390px.
- store-measurement: the lab's `store` block covers streams only. `artifacts` pairs the lab's blobs
  separately, since `postgres` holds no blobs.
- store-measurement: the measured PostgreSQL keeps its data on a Docker volume and JSONL on disk,
  never tmpfs. The acceptance tier's PostgreSQL stays on tmpfs.

## Pending edits

- coordinator · roadmap/experiment.harness.spike-go-harness.toml, `compaction`: ai-hosting reports that Torii serves tokenize only on `embedding`, so go-ai's `Tokenize` gets 404 on `agent` and `frontier`. The plan chooses between reported usage alone and a tokenize route on `agent` from ai-hosting; a row's tokenizer wouldn't count for gpt-5.2.
- go-ai · add a typed error for a token source's failure, or a way to tell that a stream had started. Without one, `agent/repeat.go` matches the error text `ai: generate stream: token: `.
- capstone-mikoshi · `internal/app/infrastructure.go`: replace the model client's `http.Client.Timeout` (2 minutes in `config.json`), which cuts off a reply still streaming, with go-ai's `StreamIdleTimeout`.
- capstone-mikoshi · `sdk/agent`: fix four flaws, read in the source at `5d2e275` and not reproduced there:
  - `agent.go` `check` tests only that what `Normalize` returns starts as a JSON object. Truncated JSON, or an object that repeats a name, matches no rule on an argument's value, so it slips past a deny on that value when a whole-tool allow matches.
  - `agent.go` `output` takes a tool result that isn't valid UTF-8, which go-ai can't encode, so the next model call fails and ends the answer. `OnTurn` already has the turn, so a store that keeps the bytes unchanged holds a session that can't be sent again. Mikoshi's app encodes turns with `encoding/json`, which replaces the invalid bytes.
  - `task.go` `start` counts a task that calls `runtime.Goexit` as running for good, so an answer that waits on it goes on only at a wake, another task's items, or a cancel.
  - `task.go` `settle` waits on a `sync.WaitGroup`, so a `Start` as the last task ends, while a stopping answer waits, can panic.
- go-storage · `scripts/currency.sh`: compare each `mise.toml` pin with `mise latest`, failing when it returns nothing, as this spike's script does. The script reads `mise outdated`, which exits 0 with nothing to report when its lookups fail, so currency can pass with the mise tools unchecked.
- go-ai · `format/responses`: accept a stream whose `response.completed` lists an output item never streamed, as vLLM 0.34.0 on `agent` sent in 6 toolkit live runs. go-ai v0.7.0 refused each reply ("output 1 wasn't added"), and `agent`'s repeat rules don't cover it (`docs/toolkit.md`, "The live runs").
- coordinator · roadmap/experiment.harness.spike-go-harness.toml, `lab-shell`: rewrite its summary to name its releases: web-foundation v0.6.0 (the Code lines preference) and web-components v0.6.0 (`sl-call-decisions`, the outcome label), v0.7.0 (call conditions, the composer's minimum rows, the Code lines row), and v0.8.0 (the composer's description). `sl-call-decisions` shows a `run_command` call's model-written `description` to the person approving it. Approvals sit at the thread's end, not inline, and the "picker over Torii's aliases" is the Session settings dialog's Model select, stored per session.
- coordinator · roadmap/experiment.harness.spike-go-harness.toml: add task `sandbox-seam`, ordered after `lab-shell`: export the command sandbox as a `toolkit.Sandbox` interface the host chooses at `toolkit.New`, move the Linux implementation into its own package, and make its escape tests a `sandboxtest` suite every implementation passes; design the interface with a second platform, such as macOS's Seatbelt, in view.
- claude-plugins · marathon (retro candidate): a spike's `repos` may take a lower-level library a task changes (manifest.md says the spike's own repository only). BUILD has no step for releasing a lower library mid-task, which `lab-shell` did four times. `releasing.md` step 3 tags the merge commit, where Web Elemental packages tag a pack commit. No route adds to a goal's `repos` mid-task: `lab-shell` used a coordinator pull request before BUILD (#277), and another when a redesign reopened PLAN (#280).
- capstone-mikoshi · web client: adopt web-components v0.6.0's `sl-call-decisions` and the outcome label in place of its local `call-decisions` and the decision UI in `pending-calls`; map its sub-agent call ids to the owner label and `start_subagent`'s target to the always label.
- coordinator · roadmap/capstone-graduation.toml, `mikoshi-web-graduation`: `sl-call-decisions` moved to web-components v0.6.0 in spike-go-harness's `lab-shell`; Mikoshi's adoption is its own edit.
- web-components (backlog): a queued-message state in `sl-chat-thread`, which Mikoshi and the lab both build outside the thread.
- web-components (backlog): move `sl-composer`'s Send under the field at narrow widths; raised in `lab-shell`'s design review and deferred.
- web-foundation · `examples/theme.html`: relabel "Long lines in code blocks" to "Code lines", as `sl-settings` names it, at web-foundation's next change.
- web-foundation: take claude-plugins 0.27.0 at its next change.
- coordinator · backlog: a form to add rules in the lab's Rules section (tool, effect, value), as
  Mikoshi's Tool rules dialog has.
- coordinator · roadmap/capstone-graduation.toml, `mikoshi-web-graduation`: web-components v0.9.0's
  per-item actions in `sl-chat-thread` could replace Mikoshi's separate "Save as analysis" dialog
  (`sl-answer-saves`). A shared rules list waits until the lab's list and Mikoshi's `sl-tool-rules`
  agree on a shape.
- web-components (backlog): a quiet, borderless text-button style for item actions, if the architect
  later wants one; it belongs in web-foundation first.
- go-storage · `storagetest` never tests a key that prefixes another (`a`, `a/b`), as this spike's
  `storetest` does; SeaweedFS 4.57 passes it. Its acceptance tasks' `docker compose down
  <service>` leaves the network behind after a passing run; `docker compose down` doesn't.
- web-components: follow chrome-headless-shell back to Stable, 159.0.8154.59, at its next change;
  it pins 160.0.8195.19, which Chrome for Testing pulled from Stable on 2026-12-10.
- coordinator · roadmap/experiment.harness.spike-go-harness.toml:
  - `requests` and `compaction-measurement`: drop "once that alias exists" and "once it exists",
    since `frontier` exists.
  - `toolkit-measurement`: add that the `frontier` ledger stands at 76 of 100 after `toolkit`'s
    live runs.
  - `lab-sessions`: rewrite its summary to name web-components v0.9.0 and the version the
    architect kept.
  - `store-measurement`: rewrite its summary to name what it built: `mise run measure`, with
    benchstat and throwaway storage; `docs/store-measurement.md`; and the lab's `store` block,
    shown read-only in Settings.
  - `compaction-measurement`: rerun `mise run measure` on a recorded lab session, replacing
    `store-measurement`'s stand-in, `storetest/session.jsonl`.
  - `answer`: weigh the store's slow paths (`docs/store-measurement.md`, "The slow paths"). JSONL's
    read decodes from byte 0; PostgreSQL inserts each record alone, queries the position before a
    tail read, and repeats the stream's name in every row; recovery reads every stream in full;
    and a turn's appends cost 4 to 5 × one append.
