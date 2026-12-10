# goal · experiment.harness.spike-go-harness

- **State:** building
- **Task:** lab-shell
- **Branch:** lab-shell

## Tasks

1. [x] design
2. [x] foundation
3. [x] requests
4. [x] sessions
5. [x] durability
6. [x] toolkit
7. [x] license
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

## Task brief · experiment.harness.spike-go-harness · lab-shell

**Problem**

The harness has nowhere a person can drive it. Each later task shows its feature in the lab, so
its shell comes first. Mikoshi built its approval element and a call's outcome inside the app;
the web stack moves an element into web-components once a second application, the lab, needs it.
The design review found that the lab's settings had no plan to scale (a network marker using the
owner label), code blocks scroll sideways at 390px, and the placeholder hides its keys.

**Behaviors**

1. `sl-chat-thread` shows an optional outcome label ("Ran", "Denied", "Refused") on a call's
   output line; an output without one shows as before.
2. web-components gains `sl-call-decisions`, generalized from Mikoshi's:
   - Each call shows its tool, an optional owner, an optional summary, and its formatted arguments.
   - The choices are Allow once, Always allow (only with an "always" label), and Deny with a note.
   - Send is offered only when every call has a choice. The element holds no choices: it emits
     `choose` and `decide`. It is finished at 390px, light and dark, with a specimen page.
3. web-components v0.6.0 is released with both additions and its pins at their latest.
4. `harness-lab` is a Go service in the nested `lab` module, written by
   `webappgen new service-app` and folded into the spike's check and currency, its pins at their
   latest. It binds loopback, refuses cross-origin writes, restricts its stored data, and serves
   its client from the binary.
5. The check builds and checks the client, browser tier included, before the Go gates; currency
   reports the client's pins.
6. The page lists sessions newest first: each row shows its first message on one line, its state,
   and its last activity. New session starts one. The list sits beside the thread at 1280px and
   is a modal drawer at 390px. The Sessions button, on `t`, counts the sessions waiting on a
   person.
7. The thread shows items in `sl-chat-thread`, verbose, calls and outputs folded:
   - Streamed text is Streaming until `Appended`.
   - A discarded repeat is removed, and a cancelled reply shows Incomplete.
   - The view follows only while the reader is at the end, or after they send.
8. One server-sent event stream of CloudEvents carries every session, read by `sseSequence`. A
   reload resumes from its cursor with no gap. After a restart the cursor is refused, and the page
   rereads.
9. An answer outlives its request; only Stop, Escape with no dialog open, or shutdown cancels it.
   A session a crash cut off shows Continue, with the composer disabled until it continues.
10. Enter sends, Shift+Enter adds a newline, and nothing acts during input-method composition. A
    message sent mid-answer waits in a strip, then joins at the next model call. A failure or
    refused send shows above the composer, and the text goes back into the field.
11. Model and network are session settings, stored by the lab with the session and changed
    between answers: an answer takes them as they stand when it starts, and they are locked while
    it runs or waits. Network is off in each new session; settings survive reloads and Continue.
12. Each answer gets the full toolkit, with the network as set, in scratch under the program name.
    A lab rule asks before every `run_command`.
13. Waiting calls show in `sl-call-decisions` at the thread's end, a command's `description` as
    the summary. Always allow stores the policy's rule. Each decided output carries ran, refused,
    or denied.
14. One reserved status line shows the state and an empty usage slot, announced through one polite
    live region; no toasts.
15. Nothing scrolls sideways at 390px, and the page never scrolls; code blocks follow 19.
16. The architecture page's lab section names `new service-app`, the configured aliases, and the
    Agent select's place; the standards gain Mikoshi's design lines.
17. `sl-call-decisions` gains optional `conditions` per call: short labels shown as chips after the
    tool, apart from the owner. The lab's "Network on" moves there; `owner` is for whose call. A
    tool name breaks only between its parts.
18. Every session setting is declared once in a lab registry: its control, session default,
    status-line text, and card condition. All of them live in one "Session settings" dialog,
    opened by a menu-glyph button with its key `m`. Read-only indicators before it show the values
    in force: the model's alias, and the network's glyph with Off or On, On in the warning color.
    The architecture page gains a "Session settings" section stating the strategy.
19. A reader preference, Code lines (wrap or scroll), defaults to wrap. web-foundation stores it,
    `sl-settings` shows it, and `sl-chat-thread`'s code blocks honor it. With wrap, nothing scrolls
    sideways at any width.
20. The placeholder reads "↵ to send · ⇧↵ for a newline", the field's description "Enter to send,
    Shift+Enter for a newline". `sl-composer` gains a minimum-rows property and a description; the
    lab sets the minimum where the placeholder wraps, so the field's height holds from empty to
    typing.
21. Each library change is released, as Release lists, before the lab takes it.

**Test seams**
- The libraries' browser tiers, on the elements, preferences, and specimens.
- The lab's HTTP API, through Go tests with a stand-in model.
- The client's browser tier with a fixture API, including the session settings' dialog, its
  indicators, and the keys `m` and `t`.
- The screenshot review at 1280px and 390px, light and dark, with overflowing fixtures.
- A live walk on `agent`, by hand.

**Slices**
1–3. web-components pins; the outcome label; `sl-call-decisions` and v0.6.0 (checkpoint 1).
4–8. The lab service; sessions and stream; composer and settings; approvals; review and docs.
9. web-foundation: the Code lines preference, its docs, and release prep (checkpoint 2a).
10. web-components: `conditions`, minimum rows, the Code lines row in `sl-settings` and code
    blocks honoring it, tool names broken between parts, and the foundation peer range
    (checkpoint 2b).
    - **Checkpoints 2a–2c:** the standards review, the spec review, and the editor on the
      library, then a checkpoint brief with captures, whose confirmation authorizes the merge and
      release.
11. The lab on the new releases: the settings registry, conditions on the card, the placeholder
    and minimum rows, and Code lines in Settings.
11b. Session settings: stored per session, `PUT /api/sessions/{id}/settings`, and the
    glyph placeholder with its description (web-components v0.8.0, checkpoint 2c).
11c. Every session setting in one dialog behind one button on `m`; the Sessions button on `t`.
11d. The menu-glyph button and the read-only indicators before it.
12. Screenshots again, the architecture page's "Session settings", `docs/lab.md`, and the walk.

**Out of scope**
- `lab-sessions`' branching, forking, deleting, and rule management; `subagents`' navigation.
- A queued state in `sl-chat-thread`, and Mikoshi adopting the shared element.
- Store backends beyond JSONL, usage figures, and `frontier` in the live walk.

**Door**

The lab is two-way. Each release is one-way: a pushed tag reaches outside consumers.

**Release**

All released: web-components `v0.6.0` at checkpoint 1, web-foundation `v0.6.0` at 2a, and
web-components `v0.7.0` at 2b and `v0.8.0` at 2c, these two with the foundation peer at `^0.6.0`.
Each is an annotated tag on a pack commit whose one parent is main's merge commit, with the
release workflow dispatched by hand. The final SHIP tags nothing.

## Progress

slices 1–11d committed · checkpoints 1 and 2a–2c accepted and released · standards ✓ · spec ✓ no gaps · live walk ✓ · editor ✓ · the architect: cyan accent, selection by tint (f3130d8), the queued strip as Mikoshi's (f6294b1) · validate: check ✓ · awaiting acceptance
- plan, rounds 2–3: the web-components work runs in this task, released at a checkpoint before the lab's slices; this `start` session added web-components to the goal's `repos` in coordinator #277 before BUILD.
- decided, slice 2: a label too long for the room beside the call id takes its own row at 390px, cut with an ellipsis; the lab's short labels add no row.
- checkpoint 1 (web-components v0.6.0, slices 1–3): standards ✓ (9cd0ebd, 65fbc7c), spec ✓, editor ✓ (e84f7e3); accepted; #14 merged (06ecd1f); CI failed once on a width test tight to local fonts, fixed in the test (f82101c); v0.6.0 released (pack 7e70c29).
- decided, slice 4: env prefix `LAB_`; only loopback IP literals bind; `datadir` restricts the data directory to 0700; cross-origin writes refused by `http.CrossOriginProtection`; root golangci-lint 2.16.0 and toolkit's x/sys v0.51.0 bumped so currency exits 0.
- decided, slice 5: the five `lab.*` events; cursors `<epoch>.<n>` over a 4096-event ring, a read's cursor before any streaming reply's first delta; New session creates on first send; the open session in `?session=`; failure text in memory only; EventStream's per-write deadline stands in for clearing the write timeout.
- decided, slices 6–7: a send mid-answer is handed to `Answer.Before`, and held messages start the next answer or return as `unsent`; Escape registered with the foundation's keys; outcome from the branch alone; Always stored in the session's scope; the session space `~/agent/harness-lab/<session>`. A hung test run (a mutation filter matching no test) was stopped with the architect's approval. The slices' settings choices were replaced in rounds 4–6.
- slices 1–8 reviews: standards ✓ (3b7e3ed, 3f6e676, 8320f2c, bd1b588); spec 4 gaps, the walk's frontier and Ctrl-C steps fixed (6ba8880), sideways scroll in code blocks to the architect; editor ✓ (e0a8b6b).
- redirect, design review: settings need a plan to scale, the network marker off the owner label; the toolbar's start stays reserved; code blocks wrap or scroll, by a preference?; the placeholder must name both keys. PLAN reopened.
- plan, round 4: conditions chips, a settings registry, a wrap preference defaulting to wrap, a spelled-out placeholder; this `start` session added web-foundation to the goal's `repos` in coordinator #280 before BUILD resumed.
- slice 9 (web-foundation a098bc6, e8cc6fc); checkpoint 2a (v0.6.0): standards ✓ (abcfef9, 0dfb17b), spec ✓, editor ✓ (7c89ee7); the architect: `data-lines` too generic, so it became `codeLines` with an opt-in `.code-lines` utility (203a8f7), standards ✓ (520866a); accepted; #24 merged (64dced3); v0.6.0 released.
- slice 10 (web-components a5dd795, 51c7595, f5891a4); checkpoint 2b (v0.7.0): standards ✓ (c85d972, d12d08e), spec ✓, editor ✓ (a369ebc); the architect: tool names break only after `_` `.` `-`, the row label "Code lines" (2cc785f, 0128512); accepted; #15 merged (eaccfb0); v0.7.0 released.
- slice 11 (9b2102e, 5b1dc23); standards ✓ (0bb877f, 2128fc1).
- plan, round 5: settings per session, the glyph placeholder; checkpoint 2c (web-components v0.8.0, the composer's `description`, 754a90a); slice 11b (7b089c2); slice 11c (156ab66, 4e84879): every setting in the dialog on `m`, Sessions on `t`.
- plan, round 6: slice 11d (b78d044), the menu-glyph button and toolbar indicators; currency (4ea3d56: claude-plugins 0.27.0, chrome-headless-shell 160); checkpoint 2c accepted at the architect's word; #16 merged (879cabf); v0.8.0 released; the lab on it (8e2a90e).
- task reviews: standards ✓ (5865a16, 093a52f, fe1c712); spec ✓ no gaps; live walk on `agent` ✓ (13 steps, about 25 requests), its findings in `docs/lab.md`'s walk and known limits.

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
- lab-shell: the accent is the palette's cyan, as in Mikoshi, and selection is the accent's tint behind the whole row. Rejected: the foundation's magenta, and a border on one side.
- lab-shell: long lines in code blocks follow a reader preference, Code lines, defaulting to wrap; web-foundation stores it as `codeLines`, and an opt-in `.code-lines` utility lets a page's own `pre` follow it. Rejected: always wrap, a toggle on each block, and a preference for every long line (`data-lines`, too generic).
- lab-shell: a label is one or two words, its values carrying the detail ("Code lines": wrap, scroll). Rejected: a descriptive label ("Long lines in code blocks" took three lines at 390px).
- lab-shell: a tool name wraps only between its parts, after `_`, `.` or `-`, never mid-part unless one part outgrows the line. Rejected: truncating it with an ellipsis, since a person approves a call by its tool.
- lab-shell: the placeholder pairs glyphs with verbs ("↵ to send · ⇧↵ for a newline"), the keys in words as the field's description, and the field holds at the rows the placeholder wraps to. Rejected: a hint row that's always shown, and words alone (three rows at 390px).
- lab-shell: a lower library changed mid-task is reviewed in full and released at a checkpoint before the slices that use it; the goal's `repos` gains it by a coordinator pull request before BUILD.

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
- claude-plugins · marathon (retro candidate): a spike's `repos` may take a lower-level library a task changes (manifest.md says the spike's own repository only). BUILD has no step for releasing a lower library at a checkpoint partway through a task, which `lab-shell` did four times (web-components v0.6.0, v0.7.0, v0.8.0; web-foundation v0.6.0). `releasing.md` step 3 tags the merge commit, where Web Elemental packages tag a pack commit. No route lets a session add to a goal's `repos` mid-task: `lab-shell`'s `start` session did it by coordinator pull request before BUILD (#277) and again when a redesign reopened PLAN (#280).
- capstone-mikoshi · web client: adopt web-components v0.6.0's `sl-call-decisions` and the outcome label in place of its local `call-decisions` and the decision UI in `pending-calls`; map its sub-agent call ids to the owner label and `start_subagent`'s target to the always label.
- coordinator · roadmap/capstone-graduation.toml, `mikoshi-web-graduation`: `sl-call-decisions` moved to web-components v0.6.0 in spike-go-harness's `lab-shell`; Mikoshi's adoption is its own edit.
- web-components (backlog): a queued-message state in `sl-chat-thread`, which Mikoshi and the lab both build outside the thread.
- web-components (backlog): move `sl-composer`'s Send under the field at narrow widths; raised in `lab-shell`'s design review and deferred.
- web-foundation · `examples/theme.html`: relabel the preference "Long lines in code blocks" to "Code lines", as `sl-settings` names it, at web-foundation's next change.
