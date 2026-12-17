# goal · experiment.harness.spike-go-harness

- **State:** brief ready
- **Task:** artifact-look
- **Branch:** artifact-look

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
21. [x] artifact-edits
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

## Task brief · experiment.harness.spike-go-harness · artifact-look

**Problem**

Decks and whiteboards have one light look, written as CSS and HTML inside Go strings. In a dark lab
they are white, they ignore the reader's palette and fonts, and a host can change nothing. The later
slide and whiteboard tasks need a look to build on.

**Behaviors**

*The layer*

1. `documents` owns one CSS layer for decks and boards, in CSS files, with its markup in HTML
   templates. Go embeds and fills them, and holds no color, font, or size of the look but what board
   geometry needs.
2. The layer reads web-foundation's names for the 16 colors and the fonts. A value set after it wins,
   in this order: its defaults, the Go host's palette, the reader's theme.
3. The page still has no script, loads nothing, and keeps its policy. What a deck or a board refuses
   or notes doesn't change.

*The palette*

4. A Go host gives the slide and whiteboard types a palette of 16 named colors, each a light and a
   dark "#rrggbb". An unset color takes the default, web-foundation's GitHub palette. A malformed
   color, or one with only its light or its dark, is an error naming it when the type is made.
5. A page opened on its own follows the system's light or dark.
6. CSS mixes each hue's fill, line, ink, and divider from its one value. Go computes no color.
7. As drawn, in every palette web-foundation registers, light and dark, text has a contrast of at
   least 4.5 on what is behind it, links, code, and muted text included, and edges and the borders
   of colored nodes at least 3. Dividers are decoration.

*Slides*

8. Slides keep today's arrangement and text sizes. Text is in the text color, rules are gray, and
   links are blue, mixed as an ink.

*Whiteboards*

9. Positions and sizes are the file's own. Colors "1" to "6" are red, orange, yellow, green, cyan,
   and purple. A "#rrggbb" keeps its hue, its lightness held to a range so that behavior 7 holds.
10. A colored node has its hue's fill and line, headings in its ink, a divider in its hue, and other
    text in the text color. A group has a faint fill that shows what is under it, and its label in
    its ink. An edge has its hue's line.
11. Text, padding, and labels are in px, so the browser's font size setting never makes a text
    outgrow its node.

*The lab*

12. The client adds the reader's palette, light or dark, and fonts for text, headings, and code to
    each page the service makes. It resolves the system setting itself. It never adds them to an HTML
    page or an SVG that a model wrote.
13. When the theme changes while a page is open, from another tab or the system, the page is drawn
    again in it, from the top, with Preview or Source as it was. Nothing is read again from the
    service. A change that alters none of the added values redraws nothing.

**Test seams**

- The two types' constructors, `Check`, and `Show`.
- The lab's page in a browser, against its fake API. Its decks and boards are sample pages that
  `Show` made, committed. A Go test fails when one differs from what `Show` makes now, and names the
  command that rewrites them.

**Slices**

Captures are at 390px and 1280px, light and dark, judged by the interface lines of the project's
standards: only the frame's page scrolls, wide tables, code, and long node texts inside their own
box, and nothing scrolls the lab's page or dialog sideways.

1. **Currency.** node 26.15.1 in the lab's client. Done when the currency command exits 0 and the
   check passes.
2. **The layer** (1, 3). Styles and markup move out of Go with the look unchanged, and the check's
   formatter covers the new CSS files. Done when the existing tests pass with their expected markup
   and colors unedited, the hostile-input tests included.
3. **The palette and the mixes** (2, 4-6, 8-11). Done when Go tests pass for no palette, a full one, a
   single color, half a color, and a malformed color, for each preset and a hex color on a node, a
   group, and an edge, and for an unknown color, which is drawn as none. The limit on a small board's
   page size may rise for the larger stylesheet.
4. **The contrast proof** (7, 9, 11). The sample pages and their Go test, then a browser test that
   takes the palettes from the registry, so a new one is covered. It measures every text and line of
   the samples, each preset, and hex colors across the hues from black to white. A second test
   doubles the browser's font size and finds board text unchanged. Done when both pass. If no mix
   meets a threshold in some palette, escalate. Captures, in GitHub and Everforest: a deck with a
   slide of 30 bullets, a table of 12 columns, a 200-character line of code, and an unbroken
   200-character word; and a board of 200 nodes with every color, groups inside groups, a
   200-character group label, and a text longer than its node.
5. **The reader's theme** (12, 13). Done when browser tests pass for each palette and type profile,
   forced and system light and dark, a change from another tab and from the system under both Preview
   and Source, a change that alters nothing, a page the service can't make, and a model's HTML page
   and SVG left byte for byte alone. Captures, in Zen and Catppuccin, in the open viewer: slice 4's
   deck and board, and a 200-character name over them.
6. **The docs.** The artifacts, lab, and architecture pages: the layer, giving a palette, the theme
   in the lab, and steps to walk by hand. Known limits: Zen draws orange and yellow alike; a dark lab
   may flash white as a page opens; a redraw returns to the top; a model's own page stays light; and
   Firefox and Safari are untried, unless someone tried them. Done when the check passes and the
   Pending edits are drafted.

**Out of scope**

- A slide's canvas, named layouts, limits, guidelines, and phone form, and the centering of a title
  or divider slide: `slide-layouts`.
- More color on slides, decided once real ones have been seen.
- Sizing or placing nodes, and the line that tells a model how to make a board: `whiteboard-layout`.
- Navigation, presenting, and export: `slides-present`.
- web-foundation's own default palette, its Zen values, and any release of a web library.
- The reader's space profile, and fonts given by a Go host.

**Door**

Two-way. Pages are made at each opening and never stored, so saved decks and boards are unaffected.
The types' constructors change, and nothing outside this repository calls them.

## Progress

slices 6/6 committed · standards done · spec done · editor done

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
- artifact-types: the live tests cap a reply at 1,024 output tokens (`internal/live`), which would cut
  off a board of about 7 nodes or more written in one call. A live run on larger boards raises the cap
  first.
- artifact-edits: left open: whether `save_artifact` guards a person's edit. In one live session of
  five the model restored the file and still undid the edit, which a guard wouldn't stop. Telling it
  to keep the person's change is untried (`docs/architecture.md`, "artifact", "Open questions").
- access-policy: which person saved a version can be stored beside `session.Item.SavedBy`, which has
  the role alone.
- whiteboard-layout: the positions a person set are read from the versions whose `SavedBy` is the user.
- whiteboard-layout: comes before `lab-checkpoint`. Rejected: layout beside `whiteboard-editor`,
  since weak boards would make `lab-checkpoint` an unfair trial.
- slide-layouts, whiteboard-editor: web-foundation's tokens are the authority for slides, boards,
  and the editor. New tokens come back to the architect only if contrast fails in a theme.
- slide-layouts: takes the layout rules of slides, so `slides-present` still adds only navigation,
  presenting, and export.
- slide-layouts: styles stay in `documents`' CSS files and markup in its HTML templates. Go says
  what a file holds, never its sizes or colors. Rejected: web-foundation publishing the layer, which
  Go could only copy, and Go picking a slide's text size.
- slides-present: the lab's client adds the reader's theme to a page. Rejected: `sl-artifact-viewer`
  adding it, which needs a release, and the service drawing by a palette named in the URL, which
  needs a Go copy of each palette.
- slide-layouts: rejected an ink that mixes its hue with the text color, not with black or white:
  its contrast fell to 2.73 in Everforest light.
- whiteboard-layout, whiteboard-editor: a board draws its groups beneath its other nodes, whatever
  the file's order, which departs from JSON Canvas.
- whiteboard-layout, whiteboard-editor: a "#rrggbb" color's lightness is held to 0.55 to 0.68 in
  light and 0.72 to 0.85 in dark. The contrast of lines is proved to three nested groups, so a
  layout nests no deeper.
- whiteboard-layout: board text is in the reader's type profile. The two profiles differ only in
  headings, so Go sizes those for the monospaced font, the wider. Rejected: a font carried in the
  page, whose policy would have to loosen.
- slide-layouts: a title or divider slide is recognized by its content and centered, with no mark in
  the file.
- slide-layouts: pre-defined layouts on a fixed canvas, whose size and type sizes set each one's
  limits, with guidelines the model uses to fit content to them.
- slide-layouts: color on slides waits until real ones have been seen.
- slide-layouts: open, for its plan rounds: how a slide gets its layout, which layouts come first, what
  happens past a limit, the form at 390px, and when color is decided. Measured at 1280 by 720, with
  text at 32px and columns at 24px: 8 items of 60 characters fit, or 4 of 120, or two columns of 5
  items of 80. Shrunk to 390px, 32px text is 9px. Most live slides hold 1 to 3 short points.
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
- lab-checkpoint: steps 71 to 78 of `docs/lab.md`, on a person's edits, and 79 to 84, on the
  reader's theme, join its walk. An agent walked them in headless Chrome, 79 to 84 with a scripted
  model; no person has, and they haven't been tried on a phone.
- lab-checkpoint: a provisional item must keep its id, or its playing clip stops. `save_artifact`'s
  own description, 417 characters, is within Azure's 1,024.
- whiteboard-editor: starts from our own element in web-components, in the plain field's place;
  tldraw's license forbids production use, and Excalidraw brings React and its own format.
- whiteboard-editor: saves through `artifact.SaveEdit`, as the plain field does.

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
  - `sl-artifact-viewer`: let a host set the frame's background and color scheme, or take them from
    the page. The frame is always light, so a dark page may flash white as it opens or is drawn
    again, and can show a white line 1px high at its foot at 390px.
  - `sl-composer`: put Send under the field at narrow widths; add a `focus()` that reaches the field;
    and keep the caret and the open command list when `value` is set as a person types. Try that list with
    a phone's keyboard, a screen reader, an input method, and browsers other than Chrome.
  - Perhaps a borderless text button for item actions, in web-foundation first.
- ai-hosting · `docs/gateway.md`, "Frontier": note that the fallback to the agent row fails a request
  that carries images, since gpt-oss takes none, or that is longer than the row's 131,072 tokens.
  gpt-5.2's own window isn't recorded there. Read, not observed.
- coordinator · roadmap: a backlog goal for several people editing one artifact live, weighed after
  `access-policy` and IAM. It needs a merged document beside the session, and identities.
- coordinator · the goal's file, `lab-checkpoint`'s summary: "Walks steps 51 to 70" becomes "Walks
  steps 51 to 84".
- coordinator · the goal's file, `artifact-look`'s summary, as built: "One look for slides and
  whiteboards, in CSS layers and HTML templates, under web-foundation's names. A Go host may give a
  palette of 16 colors. The lab adds its reader's palette, light or dark, and fonts, and draws an
  open page again when they change. In Chrome, in every palette web-foundation registers, text has a
  contrast of at least 4.5, and lines at least 3."
- coordinator · the goal's file, `artifact-edits`' summary, as built: "A person's edit of an artifact
  saved as its next version, and a copy of an older version under a new name, each through one host
  call that checks it and tells the model, and each version labelled User or Assistant. A stale save
  is refused, with a list of what changed and a three-way merge in the lab. A fork from the last
  message keeps the saves after it. On `agent`, edits survived the model's next change in 5 live
  sessions of 5, and in 4 of 5 with an old file in the way."
- coordinator · the goal's file, through a `plan` session: add `slide-layouts` to `order` after
  `artifact-look`: "Slides on a fixed canvas, with pre-defined layouts, the limits of each, and
  guidelines the model uses to fit content to them. Title and divider slides are recognized by their
  content. A live run on `agent` judges the decks." `repos`: spike-go-harness.
- web-foundation · make GitHub the default color profile in place of Zen, in a minor release, then
  upgrade its users: web-components, web-icons, capstone-mikoshi, and this lab. It breaks a page
  that relies on the default or on the smaller entry (`page.css`, `register.js`). v0.3.0 moved the
  default from GitHub to Zen, with no reason recorded. The same `plan` session places the task.
