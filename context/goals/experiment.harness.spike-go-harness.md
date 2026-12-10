# goal · experiment.harness.spike-go-harness

- **State:** brief ready
- **Task:** lab-sessions
- **Branch:** lab-sessions

## Tasks

1. [x] design
2. [x] foundation
3. [x] requests
4. [x] sessions
5. [x] durability
6. [x] toolkit
7. [x] license
8. [x] lab-shell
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

## Task brief · experiment.harness.spike-go-harness · lab-sessions

**Problem**

The lab shows only a session's current branch: a person can't branch, fork, or delete a session,
or see the "always" rules they grant. `session` and `policy` already do all of it; the lab has no
controls. `sl-chat-thread` sends no events, so a control on a message needs web-components first.

**Behaviors**

1. `sl-chat-thread` takes actions per item: a map from an item's id to its actions, each
   `{ name, label, accessibleName, icon?, disabled? }`. The actions sit at the end of a message's
   header row and are always visible. An action with an icon is a glyph button with no hint. One
   without is a quiet text button. A press emits `action` with the item's id and the action's name,
   and a disabled action emits nothing. The element is finished at 390px, light and dark, and its
   specimen page shows both forms.
2. web-components v0.9.0 is released with the item actions before the lab takes them.
3. Each stored message offers Fork ("Fork from this message"). A person's message also offers Edit
   ("Edit this message"), which is disabled unless the session's answer is done. A streaming reply
   offers neither. No key reaches an item.
4. Edit fills the composer with the message's text under an "Editing a message" strip with Cancel.
   Cancel and Escape give the composer back the text it held before. Send moves the session to the
   entry before the message and sends the text from there. The service refuses an edit with a 409
   unless the answer is done, and with a 400 on anything but a person's message.
5. Fork copies the path up to the message into a new session, in any state. The new session gets
   copies of the source's settings and its session rules, and it opens. The session list marks a
   fork's row "Fork" before its state.
6. The Branches button, the `git-branch-16` glyph on the key `b`, sits before the Session settings
   button. With one branch, the button is disabled, so `b` does nothing and Help leaves it out.
   From two branches on, the branch count sits over the button's corner. The button opens one
   modal dialog at every width, with a flat list of branches, the most recent activity first. Each
   row shows its diverging message on one line, cut with an ellipsis and given in full in the
   row's title, then "<n> messages · <time>". The current branch's row is tinted and marked
   `aria-current`. Choosing a row moves the session to that branch's last entry and closes the
   dialog. Rows are disabled unless the answer is done.
7. A branch's diverging message is the last person message on its path whose parent has more than
   one child, or, if there is none, its first person message. Its count is the path's user and
   assistant messages; its time, its last entry's.
8. Delete sits beside New session. It is disabled while the open session's answer runs, and the
   service refuses it with a 409 then. A dialog asks `Delete "<title>"? Its forks stay.` with
   Cancel, which has focus, then a red Delete. Deleting removes the session, its children and
   scratch, its rules stream, settings, and the service's memory of it. Deleting the open
   session leaves the empty New session view.
9. The Session settings dialog gains a Rules section after the settings. It lists the session's own
   rules in the order they were added. A rule reads as its tool, then its values joined by commas,
   or "every call" when it covers the whole tool. Each rule has Revoke ("Revoke <tool> rule"),
   which stays enabled while the answer runs or waits. An empty section reads "No rules." The list
   belongs to the lab, and there is no form to add a rule.
10. Two versions are built, for the architect to compare in the running lab:
    - **Words** (the default): item actions are text buttons, and so are "New session" and
      "Delete".
    - **Glyphs** (`?actions=glyphs`): Edit is `pencil-16` and Fork is `repo-forked-16`, New session
      is `plus-16`, and Delete is `trash-16`. None has a hint, and each is named by its accessible
      name ("New session", "Delete session").

    The query parameter needs no storage or library change. The session brief asks which version
    stays.
11. The API adds:
    - `GET /api/sessions/{id}/branches`
    - `POST /api/sessions/{id}/move` `{entry}`, accepting only a branch's last entry
    - `POST /api/sessions/{id}/edits` `{entry, text}`
    - `POST /api/sessions/{id}/forks` `{entry}`, answering 201 with the fork's summary
    - `DELETE /api/sessions/{id}`, answering 204
    - `GET /api/sessions/{id}/rules` and `DELETE /api/sessions/{id}/rules/{rule}`
12. A session's summary gains its origin, its branch count, and its current branch's last entry. A
    move or an edit publishes `lab.session.updated`, and when the open session's last entry
    changes, the client reloads its thread. A new event, `lab.session.deleted`, carries a deleted
    session's id, and every page drops that session's row.
13. The lab builds the branch list from the entries of every branch that `Sessions.Read` returns,
    so `session`'s surface doesn't change.
14. The lab's docs describe branches, forks, deletion, rules, both versions, and the shortcut rule.

**Test seams**
- web-components' browser tier on `sl-chat-thread` and its specimen page.
- The lab's HTTP API, through Go tests with a stand-in model.
- The client's browser tier against a fixture API, both versions.
- The screenshot review at 1280px and 390px, light and dark, both versions, with overflowing
  fixtures.
- A live walk on `agent`.

**Slices**
1. web-components: item actions in `sl-chat-thread`, as words and as glyphs, the specimen page, and
   v0.9.0 prepared for release.
   - **Checkpoint 1:** standards, spec, and editor on the library, then a checkpoint brief with
     captures; the architect's confirmation authorizes merge and release.
   - **Overflow:** at 390px and 1280px, light and dark: a message with a long unbroken first line,
     whose header holds the role, Streaming, and two actions in each form; and 200 items with
     actions.
2. The lab on v0.9.0: branches, moves, and edits in the service and API.
3. Fork, with the settings and rules copied. Delete, and `lab.session.deleted`.
4. The rules list and Revoke in the service and API.
5. The client: item actions, Edit through the composer's strip, Fork, and `?actions=glyphs`.
6. The client: the Branches button on `b`, and its dialog.
   - **Overflow:** 30 branches with 200-character diverging messages; at 390px, a two-digit count
     beside a 40-character alias, the toolbar one row.
7. The client: the top of the Sessions pane, Delete's dialog, the Fork mark, and the empty view
   after a delete, in both versions.
   - **Overflow:** 40 sessions with forks and long titles, and a title past 200 characters in
     Delete's dialog.
8. The client: the Rules section in Session settings.
   - **Overflow:** 30 rules with long values in the dialog, at both widths.
9. Screenshots of both versions, the docs, and the live walk.

**Out of scope**
- Adding rules, and the lab-wide scope.
- A branch switcher in the thread, and keys for items or for Delete.
- `subagents`' Agent select.

**Door**

The lab is two-way. The release is one-way: a pushed tag reaches outside consumers.

**Release**

web-components `v0.9.0`, at checkpoint 1: an annotated tag on a pack commit whose one parent is
main's merge commit, with the release workflow dispatched by hand. The final SHIP tags nothing.

## Progress

slices 8/9 committed; slice 9 (captures, docs, live walk) runs as the editor pass and validation · checkpoint 1 confirmed; web-components v0.9.0 released (#17, pack commit 768e583) · standards — · spec — · editor —
- decided, slice 1: an action's `icon` is a web-icons module's svg markup, which the app imports and passes in; web-icons has no lookup by name, and a runtime import by name fails under Vite.
- decided, slice 2: behavior 7's diverging message is the first person message after the path's last entry that more than one entry follows (a Begin precedes each answer's first message, so "whose parent has more than one child" never matched); with no fork, the first person message.
- decided, slice 2: an edit moves to where the edited message's answer began, the parent of its Begin, so the new Begin is the old one's sibling.
- decided, slice 3: `lab/chat` exports `ErrNotForkable`, `Fork`, and `Origin` for the fork route and the Summary's origin, following slice 2's `ErrNotBranch`, `Move`, and `Edit`; a fork whose settings or rules fail to copy is deleted again.
- decided, slice 4: a revoke first checks the rule is in force in the session's own scope (404 otherwise), since `policy`'s `Revoke` succeeds quietly on an ended rule; two simultaneous revokes may both answer 204. The lab's Always only adds keyed rules today, every lab tool having a permission key.
- decided, slice 5: the client sees a move as an update whose `last` changed with no `lab.items.appended` since the last update, and rereads the thread; Escape cancels an edit before it stops an answer, its Help label "Stop the answer or cancel the edit"; a sent edit, a session switch, New session, and Fork also end an edit and give back the earlier draft.
- decided, slice 6: the Branches button keeps the name "Branches" with the count in `aria-description`, so Help reads "B | Branches"; with the rows disabled, the dialog opens on its heading; choosing a row ends an edit in progress.
- decided, slice 7: the Delete dialog opens on its heading, per the web-elemental dialog-focus standard, not on Cancel as the brief said; its header gets the Close glyph every lab dialog has (added in slice 8); confirming closes the drawer at 390px; Delete stays enabled while a session waits, as round 1 settled.
- decided, slice 8: Revoke is the word "Revoke" in both versions; a rule's words wrap between themselves, a path wider than the line breaking inside; focus after a revoke moves to the next row, or the heading.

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
- lab-sessions: a words version and a glyph version are built to compare, switched by
  `?actions=glyphs`, and the session brief keeps one. Rejected: a row in the Settings dialog.
- lab-sessions: the lab builds the branch list from `Sessions.Read`, and `session`'s surface
  doesn't change. Whether `session` should export branches is left to `answer`.
- lab-sessions: a branch's diverging message is the first person message after the last entry on its path that more than one entry follows, or its first person message when none is; a Begin precedes each answer's first message, so the brief's "whose parent has more than one child" never matched.
- lab-sessions: an edit moves the session to where the edited message's answer began, the parent of its Begin, so the new Begin is the old one's sibling.
- lab-sessions: the client takes a `lab.session.updated` whose `last` changed with no `lab.items.appended` since the previous update as a move, and reads the thread again.
- lab-sessions: the Delete dialog opens on its heading, per Web Elemental's dialog-focus standard, not on Cancel as the brief said.
- lab-sessions: the Session settings dialog is pinned at the top, not centered, so it holds its place and grows downward as its rules arrive.
- lab-sessions: an item action's `icon` is a web-icons module's svg markup, which the app imports and passes in; web-icons has no lookup by name, and a runtime import by name fails under Vite.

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
