# goal · experiment.harness.spike-go-harness

- **State:** building
- **Task:** tools
- **Branch:** tools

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

## Task brief · experiment.harness.spike-go-harness · tools

**Problem**

Evidence item 15, images in and out with an explicit signal when a model takes none, is planned, as
are image parts in `tool`. `agent` turns a tool result's non-text part into an error output; the lab
drops image parts and its client renders none. Architecture leaves open how an image reaches a model
that takes none, and says wrongly that `tools` must change go-ai: go-ai v0.7.0 encodes images in user
messages on every format, while Torii's routes refuse images inside a tool output (vLLM's Responses)
or don't document them (Chat Completions). `agent` (gpt-oss) takes no images; `frontier` (gpt-5.2)
does. No toolkit tool shows a model an image.

**Behaviors**

1. **Image parts.** A `tool.Result` may hold `protocol.InputImage` parts beside its text, each a
   base64 data URL of PNG, JPEG, GIF, or WebP. Any other image part, such as an `http(s)` URL, gives
   the model an error output naming the part. The session stores the parts as they are, images
   inline; `AfterTool` sees them and may replace or drop them.
2. **Images in a user message.** On the request copy only: each output keeps its text, sent as one
   string as now, plus a note naming each image it held; the turn's images follow all its outputs in
   one user message, each introduced by its tool's name and call id. go-ai doesn't change.
3. **`Agent.Images`** declares that the model takes images; the zero value means it takes none.
4. **The withheld signal.** When `Images` is false, the request copy carries "[image not sent: this
   model cannot receive images]" in place of each image on the branch, a person's images in
   `Answer.Input` included. The session keeps the images, so a model with `Images` set gets them.
   Before that call's model events the answer yields `ImagesWithheld`: the call's place, and each
   entry with its count withheld. A call that withholds nothing yields none.
5. **`fs_view`.** `Toolkit.View()` returns `fs_view`; `Files()` stays six tools. It takes `path`
   under the file tools' `Permissions` and path rules, keyed on `path`, read-only, replay-safe. It
   types the file by its bytes, accepting PNG, JPEG, GIF, and WebP and refusing SVG and the rest with
   the reason. A file up to 5 MiB goes unchanged. A larger PNG or JPEG is shrunk with the standard
   library by an area-average filter keeping the aspect ratio, re-encoded in its own format (JPEG at
   quality 95), halving the pixel bound until it fits; a larger WebP or GIF is refused. The result is
   one text line (name, type, original and sent size, dimensions) and the image. The toolkit's fence
   admits go-ai's `protocol`, and nothing else new.
6. **web-components v0.10.0.** `sl-chat-thread` renders `input_image` data URLs of the four types in
   messages and function outputs, skipping other parts, at most the thread's width and 24rem tall,
   aspect kept, with an optional caption. `sl-composer` takes image attachments by a button and by
   paste, as a wrapping strip of removable named chips above the field, long names ellipsized; `send`
   carries the files with the text. Nothing scrolls sideways at 390px or 1280px.
7. **The lab.** Images pass through to the thread, in messages and outputs. A message takes text and
   up to four images of the four types, each at most 5 MiB, as data URLs under a raised body limit;
   the composer refuses others with the reason. Configuration sets `Images` per alias (`frontier` on,
   `agent` off), and only a session whose model has it on gets `fs_view`. When the session's current
   model has it off, each image's caption reads "Not sent: ‹model› cannot receive images".
8. **The live tier.** The `frontier` ledger's cap rises to 120. On `frontier` over Chat
   Completions, 5 runs view a PNG of a rendered word with `fs_view` and name the word, and 5 name the
   word in a person's image, about 15 requests. On `agent`, 5 runs show `ImagesWithheld` and a request
   with no image part.
9. **The docs.** Architecture's `tool` section states the parts, their check, and where they're
   sent, replacing "`tools` makes and releases a go-ai change" and answering its open question;
   `agent` adds `Images`, the note, and `ImagesWithheld`; `toolkit` adds `fs_view` and its imports;
   `lab` adds images, attachments, and the caption. A new page, "Images", holds the evidence, a table
   of behaviors and tests, and the live results; items 15 and 9 link to it. The capability map marks
   image parts built. Pending edits: `media-routing` after `tools` in the roadmap (images to a vision
   model, audio to a transcriber; prerequisite: `vision` and `audio` on the spike's Torii key, an
   ai-hosting change); a note for ai-hosting that `frontier`'s fallback to the agent row fails a
   request with images; `tools`' summary rewritten to what it built; `compaction`'s summary gains
   image tokens.

**Test seams**

- `agent.Run`, `Await`, and `Resume` over the memory store and go-ai's scripted client, images
  decoded by `aitest`: the requests, the entries, and the events.
- The toolkit's tool tests, with fixtures of the four types within and over 5 MiB.
- web-components' browser tests for `sl-chat-thread` and `sl-composer`.
- The lab's chat service tests and browser tests against its API fixture.
- The live tier, run by hand.

**Slices**

1. **web-components' currency:** pnpm 12.29.0, @types/node 26.6.12, eslint-plugin-import-x 4.19.1.
   Done when currency exits 0 and the check passes.
2. **`agent`'s image parts** (1–4). Done when tests pass for the part check, the user message with
   one-string outputs, parallel calls, `AfterTool` dropping an image, `Images` off for tool and
   `Answer.Input` images, `ImagesWithheld`'s order and fields, and resume after a stop.
3. **`fs_view`** (5), with the fence. Done when tests pass for each type within the limit, shrinking
   PNG and JPEG, refusing WebP and GIF over it, refusing SVG and others, and `Permissions` refusals.
4. **web-components v0.10.0** (6). Overflow captures at 390px and 1280px: a 4000×300 and a 300×4000
   image, a captioned image in a function output, ten attachments with 200-character names. Reviewed
   in full and released at a checkpoint before slice 5.
5. **The lab** (7). Overflow captures at 390px and 1280px, light and dark: images in a message and an
   output, captions with a 40-character alias, four long-named attachments. Done when the service and
   browser tests pass.
6. **The live tier** (8). Done when the runs are recorded, the ledger about 91 of 120.
7. **The docs** (9), with the Pending edits drafted.

**Out of scope**

- Images a model generates; routing to a vision model or transcriber, audio, and the key change
  (`media-routing`); images in blobs and artifact references (`artifacts`); `http(s)` image URLs,
  shrinking WebP or GIF, detail settings; go-ai changes and images inside `function_call_output`;
  image tokens (`compaction`).

**Door**

One-way for web-components v0.10.0, a pushed tag others consume; two-way for the rest, unpublished.

**Release**

- web-components `v0.10.0`

## Progress

slices 0/7 committed · standards — · spec — · editor —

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
- tools: a tool's image is go-ai's `protocol.InputImage`, a data URL of PNG, JPEG, GIF, or WebP, stored inline; `artifacts` decides whether inline images move to blobs. Rejected: a harness part type, and `http(s)` URLs.
- tools: images are sent in a user message after the turn's outputs, on the request copy; go-ai is unchanged. Rejected: images inside `function_call_output`, which vLLM's Responses refuses.
- tools: `Agent.Images` declares a model takes images, zero meaning none; without it the request copy notes each image and the answer yields `ImagesWithheld`, the session keeping the images. Rejected: a go-ai format option, the endpoint's refusal, failing the answer, and a note alone.
- tools: `fs_view` comes from `Toolkit.View()`, and shrinks a PNG or JPEG over 5 MiB with its own area-average filter. Rejected: `fs_read` returning images, and `golang.org/x/image`, which can't encode WebP.
- tools: the `frontier` ledger's cap is 120.
- tools: routing images to a vision model and audio to a transcriber is its own task, `media-routing`, after `tools`; adding `vision` and `audio` to the spike's Torii key comes first.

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
