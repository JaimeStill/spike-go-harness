# goal · experiment.harness.spike-go-harness

- **State:** building
- **Task:** store-postgres
- **Branch:** store-postgres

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

## Task brief · experiment.harness.spike-go-harness · store-postgres

**Problem**

Streams exist only in memory and in JSONL. A host that keeps its data in PostgreSQL, as Mikoshi
does, has nowhere to put sessions and rules, and `store-measurement` compares JSONL with
PostgreSQL next. The capability map plans `postgres`: a nested module implementing
`store.Streams` on go-database, with its own migration set.

**Behaviors**

1. **The module and its constructor.** The `postgres` nested module
   (`github.com/JaimeStill/spike-go-harness/postgres`) has one constructor,
   `postgres.New(db *sqlate.DB) *postgres.Streams`, and `*postgres.Streams` is a `store.Streams`.
   - It takes the sqlate session the host wraps over its go-database pool.
   - Outside its tests it imports sqlate's base module and no go-database package, dialect, or
     driver.
   - It does no I/O, never closes the session, and panics naming the session when it is nil.
2. **The migration set.** `postgres.Migrations()` returns the module's migration set, named by
   `Source` and recorded in the history table `harness_schema_version`. A host declares it
   beneath its own set. The set creates two tables:
   - `harness_stream`: a stream's name, under a byte-order primary key, and its position.
   - `harness_record`: a record's stream, position, kind, version, and payload, unique on stream
     and position. Its foreign key to the stream table cascades on delete.
   - The payload is PostgreSQL `json`, so it keeps every character the store contract allows,
     `\u0000` included. The module needs a UTF-8 database.
3. **The statements.** They are authored `.sql` files compiled through sqlate's `query` catalog.
   `sqlint` checks them in `mise run check`, as a tool of the module. A statement that uses a
   PostgreSQL-only form declares the native tier and its port.
4. **Append.**
   - An append claims its expected position on the stream's row in one transaction with its
     records. It updates the row only where the row is at that position, or inserts the row for
     a new stream. The append's records are stored whole or not at all.
   - A stream at another position, ahead of or behind the expected one, fails the append with an
     error matching `store.ErrConflict` and stores nothing.
   - Of concurrent appends at one position, exactly one succeeds and the rest match
     `store.ErrConflict`.
   - An append of no records makes the same check, stores nothing, and creates no stream.
5. **Read.** Read fixes the stream's position when the range starts and yields the records after
   the cursor up to that position, in pages.
   - Each page is a separate query, and its connection is released before the loop body runs. A
     body that appends, reads, lists, or deletes therefore never waits on a connection the loop
     holds.
   - A missing stream yields nothing.
   - Deleting the stream during a range may end the range early.
6. **List and Delete.** List yields the names that start with the prefix, matching bytes
   literally: `_`, `.`, and `%` match only themselves. It reads the stream table in pages, the
   same way Read does. Delete removes the stream and its records and no other stream, and
   deleting a missing stream succeeds.
7. **What reaches no driver.**
   - A stream name or record kind that `store.ValidateName` refuses, or a record that
     `Record.Validate` refuses, fails with an error matching `store.ErrInvalidName` or
     `store.ErrInvalidRecord`.
   - A prefix that no valid name can start with, one containing NUL, invalid UTF-8, or any byte
     outside the name alphabet, lists nothing, without error.
   - A done context fails with an error matching the context's.
   - None of these sends a query.
8. **Errors.** Streams have no not-found error: a missing stream reads empty and deletes
   successfully. A unique violation on stream and position maps to `store.ErrConflict` and keeps
   sqlate's error as its cause. Every other error passes through still matchable,
   `sqlate.ErrConnectionFailed` among them.
9. **The hermetic tests.** `mise run check` runs the module's tests over sqlate's scripted driver,
   `sqltest`. They prove what behaviors 4, 7, and 8 claim without a database.
10. **The acceptance tier.** `mise run acceptance` runs `storetest.RunStreams` against PostgreSQL:
    - It starts a fresh `postgres:19.0-alpine` with Docker Compose, with its data on tmpfs, its
      port bound to 127.0.0.1, 5447 by default and moved by `POSTGRES_PORT`. It starts SeaweedFS
      in the same run.
    - It waits on both healthchecks and runs `blob`'s tests and `postgres`'s tests with their
      variables set.
    - It prints both services' logs when the run fails, and runs `docker compose down` whether
      the run passes or fails.
    - Each test makes its own throwaway database through `pgtest`.
    - Without the DSN variable, the PostgreSQL tests skip, so the check only compiles and lints
      them.
11. **The go-database wiring test.** One acceptance test builds its pool as a host would:
    go-database's `postgres` provider over the throwaway database, wrapped with `sqlate.Wrap` and
    sqlate's PostgreSQL dialect. It applies `Migrations()` through sqlate's migrator, and runs
    `storetest.RunStreams` over `New`. go-database v0.14.0 and its `postgres/v0.8.0` are
    test-only requirements.
12. **Currency.** `mise run currency` reports a Dockerfile `FROM` pin with a suffix, such as
    `-alpine`, when it trails the newest numbered tag with that suffix. It fails when it can't
    look up that tag.
13. **The docs.**
    - Architecture's `postgres` section gives imports, constructor, schema, append and error
      mapping, paging, and connection behavior, with no open questions, and says a stream
      deleted and recreated during a paged Read may yield the new stream's records.
    - The sessions page gains a PostgreSQL section with the recorded acceptance run; the
      capability map marks `postgres` built, linking its package doc; evidence item 6 names it.
    - The standards line on nested modules taking the base module through `go.work`, and the
      instructions' `mise run acceptance` line (SeaweedFS and PostgreSQL, needs Docker), name it.

**Test seams**

- `storetest.RunStreams` over `postgres.New`, on `pgtest` and on go-database's provider, in
  `mise run acceptance`, with a migration test applying the set up and down.
- Direct tests of `postgres.Streams` over `sqltest` in the check (behaviors 4, 7, 8).
- `mise run currency` against a suffixed `FROM` pin set back to an older tag, once by hand.

**Slices**

1. **The module on the scripted driver.**
   - `postgres` joins the workspace through `go.work`, requiring sqlate v0.9.0, `sqlate/postgres`
     v0.10.0, and `sqlint` v0.5.0 as a tool; the check skips its tidy gate and adds `sqlint`.
   - Its fence admits the standard library, `store`, and sqlate's base, `migrate`, and `query`;
     tests also `storetest`, `sqltest`, `sqlate/postgres`, `pgtest`, and go-database.
   - Done when behaviors 1–9 hold over `sqltest` and the check passes.
2. **The PostgreSQL tier.**
   - The Compose service follows Go Elemental's container rules; 5447 clears the workspace's
     PostgreSQL ports, 5432–5446. The tests sit behind the DSN variable.
   - Done when behaviors 10–11 hold in one recorded run and the check passes with them
     skipping.
3. **Currency for suffixed pins** (behavior 12). Done when currency exits 0 on `19.0-alpine` and
   reports the pin set back to an older tag.
4. **The docs** (behavior 13).

**Out of scope**

- A PostgreSQL option in the lab, and any measurement: `store-measurement`'s.
- Blobs in PostgreSQL; a host pairs `postgres` with `blob` or another blob backend.
- Any option on `New`, such as a prefix or schema; a host sets `search_path` instead.
- Migrating or verifying the schema from `New`.
- A golden-hash test of the migrations before release.
- Any change to go-database, sqlate, or the store contract.

**Door**

Two-way: nothing is released, and the spike's modules are unpublished.

## Progress

slices 1/4 committed · standards — · spec — · editor —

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
- lab-sessions: the architect kept the glyph version (Edit, Fork, New session, Delete as glyphs with no hints); the next task that changes the lab's client removes the words version and `?actions=`. Rejected: words, and a row in the Settings dialog.
- lab-sessions: the lab builds the branch list from `Sessions.Read`, and `session`'s surface
  doesn't change. Whether `session` should export branches is left to `answer`.
- lab-sessions: a branch's diverging message is the first person message after the last entry on its path that more than one entry follows, or its first person message when none is; a Begin precedes each answer's first message, so the brief's "whose parent has more than one child" never matched.
- lab-sessions: an edit moves the session to where the edited message's answer began, the parent of its Begin, so the new Begin is the old one's sibling.
- lab-sessions: the client takes a `lab.session.updated` whose `last` changed with no `lab.items.appended` since the previous update as a move, and reads the thread again.
- lab-sessions: the Delete dialog opens on its heading, per Web Elemental's dialog-focus standard, not on Cancel as the brief said.
- lab-sessions: the Session settings dialog is pinned at the top, not centered, so it holds its place and grows downward as its rules arrive.
- lab-sessions: an item action's `icon` is a web-icons module's svg markup, which the app imports and passes in; web-icons has no lookup by name, and a runtime import by name fails under Vite.
- store-blob: `blob` stores each blob under its key exactly as given, with no prefix or options; a
  host that wants its harness's blobs kept apart gives the harness its own bucket. Rejected: a
  prefix in an options struct.
- store-blob: a suite that needs a container runs by hand in `mise run acceptance`, which starts and
  stops its own Compose services; `store-postgres`'s PostgreSQL tier joins it. Rejected: containers
  in the check.
- store-postgres: `postgres.New` takes the host's `*sqlate.DB` and imports no go-database package
  or driver; go-database's provider appears only in a test that wires the pool as a host would.
  Rejected: `*database.DB`, which needs the dialect and through it pgx.
- store-postgres: the migration set is fixed-named, with a `harness_` prefix and the history table
  `harness_schema_version`, and the host declares it beneath its own set. Rejected: a prefix or
  schema option, and migrating from `New`.
- store-postgres: Read and List page, releasing their connection before each loop body, and Read
  fixes the stream's end when the range starts. `store-measurement` measures a long stream's read
  as a round trip per page. Rejected: one open query held for the whole loop.
- store-postgres: payloads are PostgreSQL `json`, and the module needs a UTF-8 database. Rejected:
  `jsonb`, which refuses `\u0000`.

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
- coordinator · roadmap/experiment.harness.spike-go-harness.toml, `lab-shell`: rewrite its summary to name the releases it made, web-foundation v0.6.0 (the Code lines preference) and web-components v0.6.0 (`sl-call-decisions` and the outcome label), v0.7.0 (call conditions, the composer's minimum rows, the Code lines row), and v0.8.0 (the composer's description). `sl-call-decisions` shows the person approving a `run_command` call the call's `description` argument, written by the model. Approvals sit at the thread's end, not inline, and the "picker over Torii's aliases" is the Model select in the Session settings dialog, settings stored per session.
- coordinator · roadmap/experiment.harness.spike-go-harness.toml: add task `sandbox-seam`, ordered after `lab-shell`: export the command sandbox as a `toolkit.Sandbox` interface the host chooses at `toolkit.New`, move the Linux implementation into a package of its own, and make its escape tests a `sandboxtest` suite every implementation passes; design the interface with a second platform, such as macOS's Seatbelt, in view.
- claude-plugins · marathon (retro candidate): a spike's `repos` may take a lower-level library a task changes (manifest.md says the spike's own repository only). BUILD has no step for releasing a lower library mid-task, which `lab-shell` did four times (web-components v0.6.0, v0.7.0, v0.8.0; web-foundation v0.6.0). `releasing.md` step 3 tags the merge commit, where Web Elemental packages tag a pack commit. No route adds to a goal's `repos` mid-task: `lab-shell` did it by coordinator pull request before BUILD (#277) and again when a redesign reopened PLAN (#280).
- capstone-mikoshi · web client: adopt web-components v0.6.0's `sl-call-decisions` and the outcome label in place of its local `call-decisions` and the decision UI in `pending-calls`; map its sub-agent call ids to the owner label and `start_subagent`'s target to the always label.
- coordinator · roadmap/capstone-graduation.toml, `mikoshi-web-graduation`: `sl-call-decisions` moved to web-components v0.6.0 in spike-go-harness's `lab-shell`; Mikoshi's adoption is its own edit.
- web-components (backlog): a queued-message state in `sl-chat-thread`, which Mikoshi and the lab both build outside the thread.
- web-components (backlog): move `sl-composer`'s Send under the field at narrow widths; raised in `lab-shell`'s design review and deferred.
- web-foundation · `examples/theme.html`: relabel "Long lines in code blocks" to "Code lines", as `sl-settings` names it, at web-foundation's next change.
- web-foundation: take claude-plugins 0.27.0 and chrome-headless-shell 160.0.8195.19 at its next
  change.
- coordinator · backlog: a form to add rules in the lab's Rules section (tool, effect, value), as
  Mikoshi's Tool rules dialog has.
- coordinator · roadmap/capstone-graduation.toml, `mikoshi-web-graduation`: web-components v0.9.0's
  per-item actions in `sl-chat-thread` could replace Mikoshi's separate "Save as analysis" dialog
  (`sl-answer-saves`). A shared rules list waits until the lab's list and Mikoshi's `sl-tool-rules`
  agree on a shape.
- coordinator · roadmap/experiment.harness.spike-go-harness.toml, `lab-sessions`: rewrite its
  summary to name web-components v0.9.0 and the version the architect kept.
- web-components (backlog): a quiet, borderless text-button style for item actions, if the architect
  later wants one; it belongs in web-foundation first.
- go-storage · `storagetest` never tests a key that prefixes another (`a`, `a/b`), as this spike's
  `storetest` does; SeaweedFS 4.57 passes it. Its acceptance tasks' `docker compose down
  <service>` leaves the network behind after a passing run; `docker compose down` doesn't.
