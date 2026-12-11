# goal · experiment.harness.spike-go-harness

- **State:** idle
- **Task:** none
- **Branch:** none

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
12. [x] store-measurement
13. [x] hooks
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

## Task brief · experiment.harness.spike-go-harness · hooks

**Problem**

Evidence item 13, "Hooks across the lifecycle, never past policy", is planned, and the capability
map lists `hook` as planned. `agent` has one interim interceptor, `Answer.Before`, which architecture
says `hooks` replaces. The lab uses it to hand queued messages to the next model call. A host can't
change a request, rewrite a tool call's arguments, or redact a tool's output. Architecture leaves
three questions open: the order of hooks, whether a hook may tighten an effect, and whether an
observer is anything beyond the event stream. `compaction` and `subagents` will add their own
points to the shape this task sets.

**Behaviors**

1. **The `hook` package.** A new base-module package that imports only the standard library,
   go-ai's protocol, and `session`. Its depguard fence holds it to those imports. `hook.Hooks` is a
   struct of optional function fields, and a nil field does nothing. `agent` imports `hook`, and
   `hook` doesn't import `agent`.
2. **Hooks on the agent.** `Agent.Hooks []hook.Hooks` is shared by every answer: Run, Await, and
   Resume. At each point, the hooks run in list order, and each sees the change the hook before it
   made. One answer gets different hooks by copying its `Agent`. `Answer.Before` is removed.
3. **The model-call interceptor.** This interceptor runs ahead of each model call, with the call's
   place from 1, where `Before` ran.
   - It may return items. They are stored ahead of the call, after the ended tasks' items and the
     answer's input, exactly as `Before`'s were: the wake, the waiting, the unanswered-call check,
     and "called more than once for the first call" all still hold.
   - It may edit that call's request copy, such as its model, instructions, or tools. The edit is
     sent but not stored, and it lasts for that call alone. It also holds for that call's repeats.
   - When `FinalTool` is set, its forced `tool_choice` is applied after the edits.
   - No hook rewrites a reply.
4. **The tool-call interceptors.**
   - `BeforeTool` gets the call and may rewrite the model's arguments before Normalize. Normalize,
     policy, the stored `ToolStart`, and the run all take the rewritten arguments. The reply keeps
     the model's own arguments.
   - `AfterTool` gets the call and its output once the tool has run or the call is refused, and may
     replace the output before it is stored. The stored output is what the model reads and what
     `ToolResult` carries.
   - A call resumed after a decision, or rerun or collected after a crash, runs with its stored
     arguments, and `BeforeTool` doesn't run for it again. `AfterTool` runs on every output the
     answer stores for a call, except the outputs that close a failed or cancelled answer.
5. **Never past policy.** No hook returns an effect, and no hook runs between policy's decision
   and the run. A host tightens an effect by wrapping its `policy.Policy`, such as with
   `policy.Func`. Tests show that:
   - a `BeforeTool` rewrite that a deny rule matches is denied;
   - a rewrite that an ask rule matches becomes pending;
   - no hook turns a deny or an ask into a run.
6. **Hook errors.** An error a hook returns ends the answer as `Before`'s error does now: the
   answer fails, it stores a Failed End, and the error is wrapped with its point and the model
   call's place or the tool's name. For the model-call interceptor, nothing of that call's input
   is stored. A panic in a hook is handled as a panic in a tool is.
7. **Observers are the event stream.** A new event, `AnswerStart`, comes first in every answer. It
   names how the answer began (Run, Await, or Resume) and whether it continues an unfinished
   session. Stop, end, and error stay as they are now: `AnswerEnd` with its Result, or the final
   error. `hook` has no observer type.
8. **The lab.** The lab's queued messages reach the next model call through a model-call
   interceptor on a copy of its `Agent` per answer. They behave as they do now: a message sent
   mid-answer is stored ahead of that answer's next model call. The client doesn't change.
9. **The docs.**
   - Architecture's `hook` section is rewritten around answers: its points; what each interceptor
     may change; the order of hooks, errors, and why "never past policy" holds by construction;
     its imports and fence; `compaction` and `subagents` adding their own points.
   - The section's three open questions are answered: order, tightening only through policy, and
     the observer being the event stream.
   - The `agent` section drops "`Before` is interim", and its event list gains `AnswerStart`.
   - The loop, durability, and lab pages replace each mention of `Before`.
   - A new page, "Hooks", holds the evidence with a table of each behavior and its tests. Evidence
     item 13 links to it.
   - The capability map marks `hook` as built and links its package documentation. The `agent`
     entry names hooks.
   - A Pending edit adds "and its hook points" to the summaries of `compaction` and `subagents` in
     the coordinator's roadmap.

**Test seams**

- `agent.Run`, `Await`, and `Resume` with `Agent.Hooks`, over the memory store and go-ai's
  scripted client: the requests sent, the session's entries, and the event sequence.
- `hook`'s package tests for composing hooks in order.
- The lab's chat service tests for messages queued mid-answer, unchanged in what they assert.

**Slices**

1. **go-web-sdk v0.21.0 → v0.22.0 in the lab.** Done when `mise run currency` exits 0 and the
   check passes.
2. **`hook` and the model-call interceptor** (behaviors 1–3, 6 for that point). `Answer.Before`
   is removed, and its tests move to the interceptor. The lab moves to the interceptor in the same
   slice (behavior 8), so every module's check passes. Done when the agent and lab tests pass.
3. **The tool-call interceptors and never past policy** (behaviors 4–6). Done when the tests for
   rewrites, output replacement, resume, rerun, and policy pass.
4. **`AnswerStart`** (behavior 7). Done when every Run, Await, and Resume test sees it first, and
   the lab ignores or uses it without a change in what it shows.
5. **The docs** (behavior 9), with the Pending edit drafted.

**Out of scope**

- Interceptors at an answer's start, stop, end, or error; a hook that continues an answer that
  would end.
- Hook points for compaction and child agents, which `compaction` and `subagents` add.
- Middleware that wraps a model call or a tool run; rewriting a reply.
- Hooks stored in the session or the store; hooks set per answer on `Answer`.
- A hook returning an effect.
- Live tests; showing hooks in the lab's client; web-foundation and web-components.

**Door**

Two-way: nothing is released, and the spike's modules are unpublished.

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
- lab-shell: a message sent mid-answer joins the running answer at its next model call (`docs/lab.md`, "Answers"). Rejected: Mikoshi's two kinds of send, and blocking sends.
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
- hooks: hooks are function fields of `hook.Hooks`, listed in `Agent.Hooks`. Rejected: middleware that wraps `next`, which could skip or repeat stored steps; hooks on `Answer`; one hook per point composed by the host.
- hooks: rejected a hook that continues an answer that would end.
- hooks: `compaction` and `subagents` add their points to `hook.Hooks` under `docs/architecture.md`'s `hook` rules. Rejected: declaring those points now with nothing to call them.

## Pending edits

- coordinator · roadmap/experiment.harness.spike-go-harness.toml, `compaction`: ai-hosting reports that Torii serves tokenize only on `embedding`, so go-ai's `Tokenize` gets 404 on `agent` and `frontier`. The plan chooses between reported usage alone and a tokenize route on `agent` from ai-hosting; a row's tokenizer wouldn't count for gpt-5.2.
- go-ai · add a typed error for a token source's failure, or a way to tell that a stream had started. Without one, `agent/repeat.go` matches the error text `ai: generate stream: token: `.
- capstone-mikoshi · `internal/app/infrastructure.go`: replace the model client's `http.Client.Timeout` (2 minutes in `config.json`), which cuts off a reply still streaming, with go-ai's `StreamIdleTimeout`.
- capstone-mikoshi · `sdk/agent`: fix four flaws, read in the source at `5d2e275` and not reproduced there:
  - `agent.go` `check` tests only that what `Normalize` returns starts as a JSON object. Truncated JSON, or an object that repeats a name, matches no rule on an argument's value, so it slips past a deny on that value when a whole-tool allow matches.
  - `agent.go` `output` takes a tool result that isn't valid UTF-8, which go-ai can't encode, so the next model call fails and ends the answer. `OnTurn` already has the turn, so a store that keeps the bytes unchanged holds a session that can't be sent again. Mikoshi's app encodes turns with `encoding/json`, which replaces the invalid bytes.
  - `task.go` `start` counts a task that calls `runtime.Goexit` as running for good, so an answer that waits on it goes on only at a wake, another task's items, or a cancel.
  - `task.go` `settle` waits on a `sync.WaitGroup`, so a `Start` as the last task ends, while a stopping answer waits, can panic.
- go-storage · `scripts/currency.sh`: compare each `mise.toml` pin with `mise latest`, failing when it returns nothing, as this spike's script does. It reads `mise outdated`, which exits 0 when its lookups fail, leaving the mise tools unchecked.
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
  - `hooks`: replace its summary's ruled-out lifecycle interceptors with what it built:
    model-call and tool-call interceptors in `hook`, and `AnswerStart` on the event stream, never
    past policy.
  - `compaction` and `subagents`: add "and its hook points" to each summary.
  - `answer`: weigh the store's slow paths (`docs/store-measurement.md`, "The slow paths"), and
    storing a final tool's run success (`docs/hooks.md`, "What is and isn't shown").
