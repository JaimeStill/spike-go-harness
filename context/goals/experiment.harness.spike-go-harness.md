# goal · experiment.harness.spike-go-harness

- **State:** building
- **Task:** artifact-edits
- **Branch:** artifact-edits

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
14. [x] tools
15. [x] media-routing
16. [x] artifacts
17. [x] compaction
18. [x] skills
19. [x] skill-commands
20. [x] artifact-types
21. [ ] artifact-edits
22. [ ] artifact-look
23. [ ] whiteboard-layout
24. [ ] slides-present
25. [ ] background-tasks
26. [ ] lab-checkpoint
27. [ ] subagents
28. [ ] agent-files
29. [ ] access-policy
30. [ ] mcp
31. [ ] mcp-extensions
32. [ ] plugins
33. [ ] sandbox-seam
34. [ ] skill-mentions
35. [ ] whiteboard-editor
36. [ ] lab-review
37. [ ] toolkit-measurement
38. [ ] compaction-measurement
39. [ ] answer

## Task brief · experiment.harness.spike-go-harness · artifact-edits

**Problem**

Only a tool can save an artifact's version. A person who wants one word changed has to ask the
model, and nothing says who saved what.

**Behaviors**

*Who saved a version*

1. Each version has a role, User or Assistant, kept with its output. A host sets User; what a tool
   saves is Assistant. Any other role, or a role on an output with no artifact, is refused.
2. Records from before the role open and read as Assistant. A fork keeps each version's role.

*Saving an edit, one host call*

3. It takes the stored version the edit began from, and the new bytes. It stores the next version of
   that name, role User, as a `save_artifact` call and its output, in one append.
4. The media type is settled from the earlier version's and the name, and the type's check runs. A
   refusal stores nothing and says why. A note goes to the person, not the model.
5. Unless the edit began from the newest version of its name on the current branch, it is refused,
   and the error carries that newest one. "Save as newest" is the same call, made from it. A name
   the branch lacks is refused too.
6. It is refused while a call waits or an answer is unfinished. The host keeps it from overlapping a
   running answer. Of two saves at once, one is stored.
7. The model reads that the person saved the version, that it made no call itself, and to restore
   the file before working on it. `restore_artifact`'s description agrees.

*Copying a version, a second host call*

8. It saves any version on the current branch as version 1 of a new name, role User, and tells the
   model so. Behaviors 4 and 6 hold. A name the branch has, or an invalid one, is refused.

*The lab*

9. **Labels.** The viewer and the artifacts list label every version User or Assistant. In the
   thread, the output's line of a person's save says User. Other pages with the session open show it
   at once.
10. **Edit** shows on the version that is newest when it is pressed, for UTF-8 text up to 500 kB. It
    opens the browser's plain field, the only region that scrolls.
11. **Save** is off while nothing has changed, and until the answer is done. The service holds the
    same limit. A refused save, or a failed one, keeps the text.
12. **Bytes.** Lines not changed keep their line endings, new ones take the file's most common, and
    a byte order mark stays.
13. **Drafts** stay in the page until Save or Discard, through closing the viewer and opening
    another session. A reload warns first, then loses them.
14. **A newer version** shows as soon as the page knows of it, with Save as newest, Merge, and a
    read-only list of what it changed, switched with the person's text.
15. **Merge** is three-way, by line, in the browser. It fills the field and never saves. Conflicts
    stand between labelled markers, and Save stays off while any marker remains. Undo merge restores
    the text. The next save begins from the version merged. Past 40,000 lines Merge says it can't,
    and Save as newest still works.
16. **Copy** stands in Edit's place on an older version, of any type up to 32 MiB. It opens a name
    field, filled with a suggestion, with Cancel and Create. A refusal shows beside it and keeps the
    name. The copy then shows as version 1, with Edit when its type allows.
17. **A fork** from the last message brings the edits and copies saved after it on the current
    branch. From an earlier message it is as today.

**Test seams**

- The session's exported surface, and the two host calls over a session in memory.
- The lab's routes, and its page against a fake API, in a browser.

**Slices**

Each client slice is captured at 390px and 1280px, light and dark. Only the named region scrolls,
nothing scrolls sideways, and nothing moves as a status arrives.

1. **Currency.** rolldown 1.5.1. Done when the currency command exits 0 and the check passes.
2. **The role** (1, 2). Done when tests pass for each refusal, records of each earlier version, and
   a fork.
3. **The two host calls** (3-8). Done when tests pass for each refusal, a note, a move to a branch
   that reuses the number, two saves at once, a crash after the save, and the next answer's request
   in each wire format.
4. **A live run on `agent`,** by hand, here because a miss changes the tools. One pilot, uncounted,
   then five sessions, each on facts of its own. The model makes a slide deck from given facts. The
   host saves a person's change. A message then asks for another change and never mentions the
   person's. A hit: the model saves a later version of the same name and type, which passes its
   check and still holds the person's change. No later version is a miss. Whether it also holds the
   change asked for is recorded apart. The rule, fixed now: no fault of the harness, and at least 4
   hits of 5. Falling short escalates, proposing a guard on `save_artifact`. Done when the results
   are recorded, misses included.
5. **The lab's service** (6, 9, 11, 16, 17). Done when tests pass for a save during an answer, a
   message sent during a save, a file at and over each limit, a panicking check, and a fork after a
   failed answer.
6. **Labels, Edit, and Save** (9-13). Captures: 5,000 lines, an unbroken line of 10,000 characters,
   a 200-character name, and the waiting status. Done when tests pass for CRLF, mixed endings, a
   byte order mark, a file that isn't UTF-8, and a draft after closing and after another session.
7. **Refusal, changes, and Merge** (14, 15). Captures: 1,000 changed lines, 40 conflicts, and a long
   refusal. Done when tests pass for a clean merge, a conflict, an undo, a second newer version
   after a merge, a file that already holds marker-like lines, and the line limit.
8. **Copy** (16). Captures: a 200-character name and a long refusal. Done when tests pass for a
   taken name, an image, Cancel, and editing the copy.
9. **The docs.** The artifacts, sessions, lab, and architecture pages, with known limits and steps
   to walk by hand. Done when the check passes and the Pending edits are drafted.

**Out of scope**

- Several people editing one artifact live, and which person saved: the role only.
- Editing an older version in place, renaming, and deleting.
- A preview of unsaved text, drafts stored in the service, and any editor but the plain field.
- The guard on `save_artifact`, unless the live run escalates.

**Door**

Two-way, but for stored sessions: an earlier build can't open one written from here on.

## Progress

slices 9/9 committed · standards ✓ · spec ✓ · editor —
- settled in planning: a copy runs the type's check, keeps its media type, and takes parameters only
  from a suffix of the same base type; its suggested name is `tides-v1.md`.
- settled in planning: a draft after a branch move can't be saved over another file; its text stays.
- slice 4: the approved live run had 5 hits of 5, but the old file had the artifact's name in only one
  session. A second scenario forces that, by the same rule: 4 of 5. Evidence:
  `.agent/state/artifact-edits-live.md`, untracked.
- spec review: driven on the real lab with the live `agent`. Three gaps, all for long files of repeated
  lines, closed by comparing in pieces; a fourth, endings after a moved block, closed too.
- the save routes, for slices 6 to 8: `.agent/state/artifact-edits-routes.md`, untracked.
- the plan rounds and their evidence: `.agent/state/artifact-edits-plan.md`, untracked.

## Decisions

- setup: built on Mikoshi's `sdk/agent` (capstone-mikoshi `5d2e275`), copied and restructured; rejected ADK-Go, eino, langchaingo, and Genkit, each its own model client.
- sessions: a fork copies its path; rejected a reference to the parent, whose deletion would then be refused, delete the fork, or break it.
- durability: left for `answer`, names the library's surface should tell apart: the state `session.Waiting`, the method `Session.Waiting`, and the event `agent.Waiting`; the function `session.Unanswered` and the method `Session.Unanswered`.
- durability: `session.Child` names its call by call id, and `tool.Call` doesn't carry the entry id, which `subagents` settles; whatever else a later task stores about a call names it by entry id.
- durability: rejected DBOS and Temporal, which bring their own database or service.
- lab-shell: rejected, for the lab's one event stream: a stream per session, and Mikoshi's stream on the POST response.
- lab-shell: rejected, for the Agent select that `subagents` adds: breadcrumbs, and children nested in the session list.
- lab-shell: a lower library changed mid-task is reviewed in full and released at a checkpoint before the slices that use it; the goal's `repos` gains it by a coordinator pull request before BUILD.
- lab-shell, lab-sessions: the architect's choices for the lab's client, which each later screen
  follows, are in `docs/architecture.md`, "lab". Rejected, for settings: controls in the toolbar
  behind an overflow, an indicator line under the composer, the bar's usage slot, a toggle per
  answer, and one lab-wide setting. For a call's conditions: the owner label, the summary, and the
  status line. For labels: more than two words, and a tool name cut by an ellipsis. For item
  actions: words, a hover hint, and actions shown on hover. For branches: a switcher in the thread,
  and an indented tree. For rules: a dialog of their own, and the lab scope.
- lab-sessions: whether `session` should export branches, which the lab builds from `Sessions.Read`, is left to `answer`.
- store-blob: rejected a key prefix in an options struct; a host that wants its harness's blobs kept apart gives the harness its own bucket.
- store-postgres: `postgres` keeps a private prefix check on `store.ValidateName`, and `jsonl`
  filters impossible prefixes without skipping I/O; whether `store` exports a prefix check is
  `answer`'s. Rejected: exporting one now, a change to the store contract.
- hooks: rejected, for `hook.Hooks`' function fields: middleware that wraps `next`, which could skip or repeat stored steps; hooks on `Answer`; one hook per point composed by the host.
- hooks: rejected a hook that continues an answer that would end.
- tools: rejected, for a tool's image: a harness part type, and `http(s)` URLs.
- tools: rejected, for a model that takes no images: a go-ai format option, the endpoint's refusal, failing the answer, and a note alone.
- tools: rejected, for `fs_view`: `fs_read` returning images, and `golang.org/x/image`, which can't encode WebP.
- media-routing: rejected, for handing media to a capability model: waiting for the model to call the tool, replacing the image with text in the request alone, and a new entry kind.
- media-routing: rejected one append after every hook, which hides the person's message until `vision` replies and loses it when a later hook fails.
- media-routing: nothing may rely on stored reasoning carrying across a switch of models (`docs/media.md`, "A session that changes models").
- media-routing: rejected converting audio with ffmpeg in the service; left out recording in the page, and audio files on disk.
- artifacts: for media in blobs, rejected a go-ai part that carries a reference, keys by content, inline media when no blob store is set, a size threshold, and a lazily loaded `session` over inline media.
- artifacts: `answer` weighs the name `store/jsonl`, whose file blobs are `Sessions.Blobs`' default for a host that wants only those.
- artifacts: the lab's thread shows an artifact as a plain link, its name and version. Rejected: a boxed row with the type and size, for its height.
- artifacts: ended tasks' items stay in memory while an answer waits (`Result.Ended`, the lab's `s.stopped[id]`). Rejected: `agent` storing them before it stops, which changes the order durability relies on.
- artifacts: `TestAHostileFileIsScannedInBoundedTimeAndMemory` keeps its time bound as a guard against quadratic scanning.
- skills: Agent2Agent gets no task or goal.
- skill-commands: `sl-composer`'s picker takes a plain list of commands, so `mcp`'s prompts can join it. Rejected: a separate element, which can't keep focus in the field, and a picker in the lab alone.
- skill-commands: the lab publishes a session's summary only under that session's lock (`lockUpdates`, `lab/chat/service.go`), so no stale update follows a newer one or a deletion. New publishers take it too. Rejected: one lock for every session, which a slow tool source would hold.
- artifact-types: an edit a person saves goes through `Types.MediaType`, `Types.Match`, and the type's
  `Check`, as `save_artifact`'s does.
- artifact-types: the live tests cap a reply at 1,024 output tokens (`internal/live`), which would cut
  off a board of about 7 nodes or more written in one call. A live run on larger boards raises the cap
  first.
- artifact-edits: an edit is stored as a `save_artifact` call and output the host writes, its role
  User a stored field (`session.Item.SavedBy`, item record version 6; absent means Assistant).
  Rejected: a file on a person's message, a new entry kind, a mark in the call's id, and
  `artifact.Edited`.
- artifact-edits: a save is taken only once the answer is done; the page keeps the text until then.
- artifact-edits: only the newest version on the branch can be edited; an older one is copied. A save
  is refused when a newer version came since, with "Save as newest" and Merge.
- artifact-edits: a note tells the model to restore the file, and `restore_artifact`'s description
  is reworded to agree. Rejected: writing into scratch, the changed text in the note.
- artifact-edits: text types, in the browser's plain field, up to 500 kB, keeping line endings.
  Rejected: CodeMirror.
- artifact-edits: Merge is three-way, by line, in the browser, with node-diff3. It fills the field
  and never saves; Save stays off while its own labelled markers remain; Undo merge restores the
  text. Rejected: a merge in Go, and jsdiff, which removed its own.
- artifact-edits: a read-only list shows what the newer version changed, switched with the person's
  text. Rejected: a side-by-side merge editor.
- artifact-edits: `artifact.SaveEdit` takes the stored version edited, checks, refuses a stale save,
  and stores in one call; a second call copies a version to a new name. These lift the rejected "host
  call that creates one" for a person's edit and copy alone.
- artifact-edits: a fork from the last message brings along the edits and copies saved after it.
- artifact-edits: its live run on `agent` passes when the person's change survives in at least 4 of 5
  sessions; a miss escalates, with a guard on `save_artifact` as the proposal.
- artifact-look, whiteboard-layout: two tasks before `slides-present` and `lab-checkpoint`, the look
  first, since node sizes depend on its fonts and spacing. Rejected: layout beside
  `whiteboard-editor`, since weak boards would make `lab-checkpoint` an unfair trial.
- artifact-look: web-foundation's tokens are the authority for slides, boards, and the editor. A hue's
  fill, ink, and divider are mixed from its one value, so every theme works. New tokens come back to
  the architect only if contrast fails in a theme.
- artifact-look: it also takes the layout rules of slides, so `slides-present` adds only navigation,
  presenting, and export.
- whiteboard-layout: the model says what is on a board and roughly where, and Go works out the
  geometry, leaving positions a person set. Rejected: a note from `canvas`'s check on overlaps,
  strays, and small nodes. Four of five live boards were weakly laid out (`docs/artifacts.md`, "How
  the boards look").
- whiteboard-layout: its guide is a lab skill on artifact design, for decks, whiteboards, and pages,
  with diagrams as one part. Rejected for now: a workspace standard, which can take what proves useful.
- lab-checkpoint: fixes these known faults:
  - A message sent just as an answer stops or fails can clear unsent ones the page hasn't read.
  - With two pages open, a returned message goes into both composers.
  - `treeMu` (`lab/chat/branches.go`) is held over a store read, so a slow store holds every session.
  - A flake in `lab/client/test/browser/chat.test.ts`, "the composer's field keeps its height", where
    50.109375 against 50.09375, or 50.140625 against 50.125, fails about 1 run in 12.
  - `documents` refuses nesting "more than 20 deep", where quotes alone may go to nearly 40.
- lab-checkpoint: a provisional item must keep its id, or its playing clip stops. `save_artifact`'s
  own description, 417 characters, is within Azure's 1,024.
- whiteboard-editor: starts from our own element in web-components, in the plain field's place;
  tldraw's license forbids production use, and Excalidraw brings React and its own format.

## Pending edits

- go-ai · add a typed error for a token source's failure, or a way to tell that a stream started; `agent/repeat.go` matches the text `ai: generate stream: token: `.
- capstone-mikoshi · `internal/app/infrastructure.go`: replace the model client's 2-minute `http.Client.Timeout`, which cuts off streams, with go-ai's `StreamIdleTimeout`.
- capstone-mikoshi · `sdk/agent`: fix four flaws, read at `5d2e275`, not reproduced:
  - `agent.go` `check` accepts truncated JSON or a repeated name, which matches no rule on an
    argument's value, so a whole-tool allow beats a deny on it.
  - `agent.go` `output` takes a result that isn't UTF-8, which go-ai can't encode, so the next call
    ends the answer.
  - `task.go` `start` counts a task that calls `runtime.Goexit` as running for good.
  - `task.go` `settle` waits on a `sync.WaitGroup`, so a `Start` as the last task ends can panic.
- go-storage · `scripts/currency.sh`: compare each `mise.toml` pin with `mise latest`, as here, failing when that returns nothing.
- go-ai v0.7.0 · accept two streams that it refuses:
  - `format/responses`: one whose `response.completed` lists an output item never streamed, as vLLM
    0.34.0 sent in 6 live runs (`docs/toolkit.md`).
  - `format/completions`: one whose reasoning comes after its text or a tool call, as in 6 of `agent`'s
    99 (`docs/compaction.md`).
- claude-plugins · marathon (retro candidate): let a spike's `repos` take, also mid-task, a lower-level
  library a task changes (#277, #280), and add a BUILD step that releases it then, as eight tasks did.
  `releasing.md` step 3 tags the merge commit, where Web Elemental packages tag a pack commit.
- capstone-mikoshi · web client: adopt web-components v0.6.0's `sl-call-decisions` and outcome label for its `call-decisions` and the decision UI in `pending-calls`; map sub-agent call ids to the owner label and `start_subagent`'s target to the always label.
- web-foundation · `examples/theme.html`: relabel "Long lines in code blocks" to "Code lines", as in `sl-settings`.
- go-storage · `storagetest` never tests a key that prefixes another (`a`, `a/b`), as `storetest` does.
  Its acceptance tasks' `docker compose down <service>` leaves the network behind.
- web-components, backlog:
  - `sl-chat-thread`: a queued-message state, which Mikoshi and the lab each build.
  - `input_image`: an optional width and height, so an image by URL reserves its height.
  - From `docs/lab.md`, "Known limits": `sl-artifact-viewer` offers a slot or a part for a host's
    controls, and it and `sl-pagination` keep the focus.
  - `sl-composer`: put Send under the field at narrow widths; add a `focus()` that reaches the field;
    and keep the caret and the open command list when `value` is set as a person types. Try that list with
    a phone's keyboard, a screen reader, an input method, and browsers other than Chrome.
  - Perhaps a borderless text button for item actions, in web-foundation first.
- ai-hosting · `docs/gateway.md`, "Frontier": note that the fallback to the agent row fails a request
  that carries images, since gpt-oss takes none, or that is longer than the row's 131,072 tokens.
  gpt-5.2's own window isn't recorded there. Read, not observed.
- coordinator · roadmap: a backlog goal for several people editing one artifact live, weighed after
  `access-policy` and IAM. It needs a merged document beside the session, and identities.
