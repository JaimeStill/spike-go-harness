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
14. [x] tools
15. [x] media-routing
16. [x] artifacts
17. [x] compaction
18. [x] skills
19. [x] skill-commands
20. [x] artifact-types
21. [ ] background-tasks
22. [ ] lab-checkpoint
23. [ ] subagents
24. [ ] agent-files
25. [ ] access-policy
26. [ ] mcp
27. [ ] mcp-extensions
28. [ ] plugins
29. [ ] sandbox-seam
30. [ ] lab-review
31. [ ] toolkit-measurement
32. [ ] compaction-measurement
33. [ ] answer

## Task brief · experiment.harness.spike-go-harness · artifact-types

**Problem**

An artifact's type is only a label. A host can't add a kind of file, such as a slide deck, with its
own rules for writing, checking, and showing it.

**Behaviors**

*Types*

1. **A type** has a media type and, each optional, a name suffix, one line for the model, a check,
   and a way to show the file as an HTML page. A host gives one list to the model's tools and to
   whatever shows files.
2. **A bad list is refused** as it is built, naming the entry: an invalid media type or suffix, a
   model's line that isn't one line, or a media type or suffix given twice.
3. **HTML, XHTML, and SVG** are types, with the outside-reference note they have today. The sites a
   page may load libraries from belong to the HTML type.

*Saving*

4. **Finding the type.** A media type the model gives wins. With none, the longest registered suffix
   of the artifact's name decides, then of the file's, ignoring case, then today's rules.
5. **Parameters.** A media type matches a registered one when it has all its parameters. Others,
   such as `charset`, change nothing. One that lacks them takes them from a matching suffix, so
   `talk.slides.md` given as `text/markdown` is a deck.
6. **The check** runs on each save by `save_artifact`. A refusal saves nothing and tells the model
   what to fix. A note is read ahead of the version's line. A check that panics saves nothing and
   ends the answer, as any tool's panic does.
7. **The model** reads each type's line with the media type argument. `save_artifact`'s own
   description stays under 1,024 characters.
8. **No registered type:** the file saves and shows as today. Another tool's artifact is stored
   unchecked.
9. **Earlier files** keep the type they were saved with, and aren't checked again. Files of a type
   no longer registered show by media type: a deck as Markdown, a whiteboard as JSON.

*Slides,* `text/markdown; variant=slides`, `.slides.md`

10. **A deck** is Markdown split at `---`, its slides shown one under another, each growing to hold
    its content. Settings at the file's head, as Marp writes them, aren't shown.
11. **Its check** refuses a deck with no content, over 500 kB, or not UTF-8. It notes images that
    won't load.

*Whiteboards,* `application/vnd.jsoncanvas+json`, `.canvas`

12. **A whiteboard** is JSON Canvas 1.0, drawn at its own size and scrolling inside the frame: text
    as Markdown, labelled groups, links, a file's path alone, colors, and curved edges with arrows
    and labels.
13. **Its check** refuses broken JSON, missing or wrong fields, an unknown kind of node, repeated
    ids, an edge to a missing node, over 500 kB, over 2,000 nodes and edges, and positions or sizes
    past a million. It notes a group's background image and an unknown color, which aren't drawn.
    Fields it doesn't know are allowed. Edges may form a cycle or join a node to itself.

*Untrusted content*

14. **In both,** raw HTML shows as text, only http, https, and mailto links work, and only `data:`
    images show. The page has no script and loads nothing.
15. **A hostile file** within the limits is checked and drawn in bounded time and memory.

*web-components v0.16.0*

16. **A host's page.** `sl-artifact-viewer` takes a page made from the file. Preview shows it,
    sealed as HTML is, and Source shows the file's exact text. Given a message instead, Preview
    shows that. With neither, nothing changes.

*The lab*

17. **Both types** are registered.
18. **Showing.** A deck or a whiteboard opens on Preview from its link, from the list, and for a
    version on another branch. Download gives the file itself.
19. **The page's route** makes the page at each opening and stores none, so a better drawing reaches
    old files. The page is sent sandboxed, as a download, as HTML is today.
20. **When a page can't be made,** since showing fails or panics, or it passes 500 kB, Preview says
    why and Source still works. The service goes on.

**Test seams**

- The types' exported surface, and the toolkit's tools through scripted answers.
- The viewer's properties, in a browser.
- The lab's routes, and its page against a fake API.

**Slices**

1. **web-components' currency.** Done when its currency command exits 0 and its check passes.
2. **spike-go-harness's currency.** Done the same way.
3. **The viewer, and the release** (16). Captures at 390px and 1280px, light and dark: a page of a
   hundred sections, a source with long unbroken lines, and a long message. Done when web-components
   is reviewed in full and v0.16.0 is released at a checkpoint, after the architect's yes and before
   slice 7.
4. **Types, and saving by them** (1-9). Done when tests pass for each way a type is found, each bad
   list, a refusal, a note, and a panic, with today's HTML and SVG notes unchanged.
5. **Slides** (10, 11, 14, 15). Done when tests pass for each rule and a hostile deck.
6. **Whiteboards** (12-15). Begins by trying a drawn board in the viewer's frame. Done when tests
   pass for each rule, a cycle, and a hostile board.
7. **The lab** (17-20). Captures, the same widths and schemes: 60 slides with a wide table, long
   code, and an unbroken word; a board of 500 nodes; and a page that can't be made. Done when tests
   pass for a failing, a panicking, and an oversized page, and only a board, inside its frame,
   scrolls sideways.
8. **A live run on `agent`,** by hand, five sessions a scenario after one uncounted pilot: a deck,
   and a whiteboard, each written from given facts, saved, then revised once. A hit has two versions
   of one name and the right type, with the facts and the change in the second. A save refused and
   then fixed counts. The rule, fixed now: no fault of the harness, and at least 4 hits of 5 in
   each. Done when the results are recorded, misses included. None go to `frontier`.
9. **The docs.** The artifacts, lab, and architecture pages, with how a host adds a type and steps
   to walk by hand. Done when the check passes and the Pending edits are drafted.

**Out of scope**

- A person's edits, merging them, the host's call that saves one, and forks that carry one:
  `artifact-edits`.
- Shared live editing, its cost recorded. A drawing editor: `whiteboard-editor`.
- Zoom, edges that steer around nodes, slide themes, and export.

**Door**

One-way for the web-components v0.16.0 release, a pushed tag others consume; two-way for the rest.

**Release**

- web-components `v0.16.0`

## Progress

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
  `Check`, as `save_artifact`'s does. `MediaType` returns "" when neither a given type nor a
  registered suffix decides. What `save_artifact` then uses, the list of extensions and the look at
  the first bytes, is private to `toolkit`, so `artifact-edits` needs a fallback of its own or moves
  that code to `artifact`.
- artifact-types: the live tests cap a reply at 1,024 output tokens (`internal/live`), which would cut
  off a board of about 7 nodes or more written in one call. A live run on larger boards raises the cap
  first.
- artifact-edits: an edit is stored as a `save_artifact` call and output the host writes, marked as a
  person's. Rejected: a file on a person's message, a new entry kind.
- artifact-edits: a save is taken only once the answer is done; the page keeps the text until then.
- artifact-edits: a save is refused when a newer version exists, with "Save as newest" and Merge.
- artifact-edits: a note tells the model to restore the file, and `restore_artifact`'s description
  is reworded to agree. Rejected: writing into scratch, the changed text in the note.
- artifact-edits: text types, in the browser's plain field, up to 500 kB, keeping line endings.
  Rejected: CodeMirror.
- artifact-edits: Merge is three-way, by line, in the browser, with node-diff3. It fills the field
  and never saves; Save stays off while its own labelled markers remain; Undo merge restores the
  text. Rejected: a merge in Go, and jsdiff, which removed its own.
- artifact-edits: a read-only list shows what the newer version changed, switched with the person's
  text. Rejected: a side-by-side merge editor.
- artifact-edits: `artifact.SaveEdit` checks, refuses a stale save, and stores in one call;
  `artifact.Edited` tells a person's versions. This lifts the rejected "host call that creates one"
  for a person's edit alone.
- artifact-edits: a fork from the last message brings along the edits saved after it.
- artifact-edits: its live run on `agent` passes when the person's change survives in at least 4 of 5
  sessions; a miss escalates, with a guard on `save_artifact` as the proposal.
- artifact-design: a new task right after `artifact-edits`, since `slides-present` and
  `whiteboard-editor` build on it; its planning may split look from geometry. It starts from
  `~/tau/diagrams` (skills, tokens, palette) and capstone-data-intelligence's
  `context/presentations.md` and `presentation/assets/`.
- artifact-design, look: web-foundation's tokens are the authority for slides, boards, and the
  editor. `documents` keeps a neutral default, a host may give its own palette, and a hue is a
  stroke, fill, ink, and divider in light and dark, as in `~/tau/diagrams`.
- artifact-design, geometry: the model says what is on a board and roughly where; Go sizes nodes to
  their text, fits groups, and spaces ranks, leaving positions a person set. This replaces a note
  from `canvas`'s check on overlaps, strays, and small nodes. Four of five live boards were weakly
  laid out (`docs/artifacts.md`, "How the boards look"). It needs a live run of its own.
- artifact-design, principles: one diagram guide, read as a skill, for boards, figures in decks, and
  diagrams in HTML.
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
- coordinator · `roadmap/experiment.harness.spike-go-harness.toml`:
  - Create `skill-mentions`, "Several skills from one message", just before `lab-review` in `order`,
    with `repos` the spike and web-components, and `context` `docs/architecture.md` and
    `docs/skills.md`: "Several skills from one message, named anywhere in it. Changes
    `Answer.Choose`, which takes one name, so it comes before `answer`. Compares, on `agent`, two
    waiting messages joined in one model call, with and without skills, against one message a call,
    over enough sessions to say why the earlier is left out. Begins from `docs/architecture.md`,
    "skill", "Open questions", and `docs/skills.md`, "The third run"."
  - `lab-checkpoint`: walk steps 51 to 70, step 64 on a phone, and fix:
    - A message sent just as an answer stops or fails can clear unsent ones the page hasn't read.
    - With two pages open, a returned message goes into both composers.
    - `treeMu` (`lab/chat/branches.go`) is held over a store read, so a slow store holds every session.
    - The known flake in `chat.test.ts` also fails at 50.140625 against 50.125.
    - `documents` refuses nesting "more than 20 deep", where quotes alone may go to nearly 40.
  - `lab-checkpoint`: `save_artifact`'s description, 417 characters, is within Azure's 1,024. Its
    `media_type` argument's, with five types, is over it; find out whether Azure limits that.
  - `mcp`: a slow tool source delays its own session in the lab; settle it with the first networked
    sources.
  - `skill-commands`, the summary: "A person runs a skill from the lab's composer, by `/` or a button,
    also while an answer runs. A skill's file keeps it for people or for the model, `Library.List`
    lists skills outside an answer, and the lab's Settings shows them. Released web-components v0.15.0
    (the picker in `sl-composer`, labels in `sl-chat-thread`)."
  - `order`: `artifact-edits` right after `artifact-types`; before `lab-review`, `skill-mentions` and
    then `whiteboard-editor`. `artifact-edits` must land through a `plan` pull request before the next
    `start`, or `background-tasks` is planned next.
  - `artifact-types`, "Artifact types", summary: types a host registers, each with a line for the
    model, a check, and a page, in the package `artifact`: HTML and SVG, Markdown slides, and JSON
    Canvas whiteboards, shown in the lab. Released web-components v0.16.0.
  - `artifact-edits`, "A person's edits to artifacts", repos spike-go-harness, context
    `docs/architecture.md` and `docs/artifacts.md`: a person's edit saved as the next version through
    one host call that checks it and tells the model; a stale save refused, with a three-way merge and
    a list of what changed; forks keep edits; a live run on `agent`. Begins from these Decisions.
  - `slides-present`, "Slides presented and exported", right after `artifact-design`, repos
    spike-go-harness and web-components, context `docs/artifacts.md`: a deck one slide at a time, with
    navigation and no script; a Present button; a PDF by a print layout. Tries the keys in the
    sealed frame first; weighs PowerPoint. Releases web-components.
  - `whiteboard-editor`, "A drawing editor for whiteboards", repos spike-go-harness and web-components,
    context `docs/artifacts.md`: an element that takes and gives JSON Canvas text, by mouse, touch, and
    keyboard. Weighs first whether whiteboards were used at `lab-checkpoint`; first to drop.
