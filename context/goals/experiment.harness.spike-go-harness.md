# goal · experiment.harness.spike-go-harness

- **State:** building
- **Task:** artifacts
- **Branch:** artifacts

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
16. [ ] artifacts
17. [ ] compaction
18. [ ] skills
19. [ ] background-tasks
20. [ ] lab-checkpoint
21. [ ] subagents
22. [ ] mcp
23. [ ] mcp-extensions
24. [ ] sandbox-seam
25. [ ] lab-review
26. [ ] toolkit-measurement
27. [ ] compaction-measurement
28. [ ] answer

## Task brief · experiment.harness.spike-go-harness · artifacts

**Problem**

An open session loads every image and clip it stores, on every branch, so its memory grows with
them. An answer also has no way to hand over a file: what a tool makes stays in scratch, which the
person can't open and a fork doesn't get.

**Behaviors**

1. **Media in blobs.** `Session.Append` puts each image and clip in a blob and stores a reference
   beside the go-ai part, whose bytes are left out. `Open` loads no bytes. Item version 3 holds
   references; versions 1 and 2 still read inline. Keys are one per session, entry, and part. An
   append that surely stored nothing deletes its blobs.
2. **The default store.** `Sessions.Blobs` unset means the file system: `store/jsonl`'s blobs in
   `.artifacts`, beside the sessions' scratch directories. A blob storage service is set
   explicitly. With no `Blobs`, program name, or `ScratchDir`, text stores, and storing media or an
   artifact fails, naming what to set.
3. **Fork and delete.** A fork copies the blobs on its path under its own keys, inline media
   included. `Delete` removes a session's blobs before its stream, and still deletes an unreadable
   session.
4. **Loading.** A session call returns a part's bytes. `agent` loads only what each model call sends
   and keeps none of it; `media` loads what it hands over. A missing blob becomes a note, which
   `MediaWithheld` reports; any other failure fails the answer. `session` exports the one data-URL
   check.
5. **Creating artifacts.** `tool.Result.Artifacts` holds a name, a media type, and bytes for each.
   `agent` stores each with the output, and the model reads a line such as "[artifact report.md saved
   as version 2, text/markdown, 12 KB]". Any valid media type is kept as given, vendor types
   included.
6. **Versions.** Saving a name again on a branch makes its next version. The branch is the only
   record, so branches and forks each number their own. `session.Artifacts` lists them, and nothing
   in a listed version says a tool made it, so a later task can add a person's edits.
7. **Reading artifacts.** `tool.Call.Artifacts` lists and opens the branch's artifacts for any tool.
8. **The tools.** `toolkit` gains `save_artifact`, which takes a path, and optionally a name and
   media type, up to 32 MiB; and `restore_artifact`, which writes a version into scratch, the newest
   by default, replacing the file of that name. A wrong name lists what there is.
9. **The event.** `agent.ArtifactSaved` follows the output's `Appended` and precedes `ToolResult`,
   once per artifact, with entry, name, version, type, and size.
10. **web-components v0.12.0.** `sl-chat-thread` takes a same-origin URL for an image or a clip, and
    a list of artifacts on a function output, shown as plain links that send `artifact`.
11. **The lab's service.** It uses the default blob store. Routes serve a part's bytes and list the
    branch's artifacts; a summary counts them. Images and clips of known types are served inline, all
    else, HTML and SVG included, as a download, with `nosniff` and a sandboxing policy.
12. **The lab's client.** A link under the output opens the viewer dialog, with a Version select. The
    Artifacts button, on `a`, lists the branch's artifacts by name, newest first. HTML and SVG
    show as 14 to 17 say.
13. **The docs.** An "Artifacts" page; architecture's `artifact`, `session`, `tool`, `agent`,
    `toolkit`, and `lab` sections; the lab's walk-through and known limits: blobs a crash left, and
    ended tasks' items held while an answer waits.
14. **HTML renders in a sealed frame**, on Preview: it can't reach the lab's page, storage, or API,
    load anything outside the file (but see 15), open a window, submit a form, or leave for another address.
15. **Scripts run only after Run scripts**, shown for a page that holds any, still sealed. Another
    version or opening starts with them off. Closing the viewer ends the page, a looping one too.
    Then scripts, styles, and fonts may also load from sites the host lists: in the lab, cdnjs.
16. **SVG shows as an image.**
17. **Preview / Source**, for HTML and SVG alone.
18. **Long lines wrap** in text artifacts, unless Code lines is Scroll.
19. **`save_artifact`** says a page must hold all it needs but listed libraries, and
    names the references that won't load.
20. **Search** filters the Artifacts list by name and media type as you type.
21. **Paging:** past 12 artifacts, 12 a page with `sl-pagination`. A search returns to page 1.

**Test seams**

- `session` over memory and JSONL, and its default under a temporary home.
- `agent.Run` and `Resume` over go-ai's scripted client; `media`'s and `toolkit`'s own tests.
- web-components' browser tests, the lab's service tests, and its browser tests.

**Slices**

1. **web-components' currency.** Done when its currency command exits 0 and its check passes.
2. **spike-go-harness's currency.** Done the same way.
3. **`session`: media in blobs** (1-3). Done when tests pass for each record version, the default
   store, forks, deletes, and failed appends, and opening a session grows the heap by under a quarter
   of its media.
4. **`agent` and `media`: loading** (4). Done when tests pass for sent, withheld, and missing media.
5. **The heap test.** `TestService_HoldsEveryStoredImageOfASessionWhileItsAnswerRuns` inverted: under
   a quarter of the 10 MiB stored. Done when it passes, the thread still reading media by data URL
   until slice 9.
6. **Artifacts in `tool`, `session`, and `agent`** (5-7, 9). Done when tests pass for versions across
   branches and forks, event order, and a resumed call.
7. **`toolkit`'s tools** (8). Done when tests pass for restricted paths, the cap, a fork, and a swept
   scratch.
8. **web-components v0.12.0** (10). Overflow captures at 390px and 1280px, light and dark: five
   artifacts with 200-character names. Done when reviewed in full and released at a checkpoint.
9. **The lab's service** (11). Done when tests pass for both routes, HTML and SVG served as
   downloads, and the count.
10. **The lab's client** (12). Overflow captures at 390px and 1280px, light and dark: a 40-character
    alias beside two two-digit counts, fifty artifacts, a 200-character name, 20 versions, long
    lines. Done when the browser tests pass.
11. **The docs** (13), with the Pending edits drafted, among them a new `artifact-types` task after
    `skills`: registered types and a person's edits, with shared live editing weighed.
12. **web-components' currency**, and 13. **spike-go-harness's**. Done as 1 and 2.
14. **web-components v0.13.0** (14-18), rendering off unless a host turns it on. Captures at both
    widths, light and dark. Done when reviewed and released, after the architect's yes.
15. **`save_artifact`'s rule and note** (19). Done when tests pass for outside references and none.
16. **The lab** (14-18, 20, 21), whose page sends `frame-src`. Captures: 13 and 50 artifacts, search
    with and without matches, the viewer's controls. Done when the tests pass.
17. **The docs**, with WebRTC's gap once scripts run as a known limit, and the pending edits.

**Out of scope**

- Registered artifact types, outside sites but listed libraries, search inside files, a person's edits to an artifact, shared live editing,
  export between formats, skills (`skills`), clearing old outputs (`compaction`), a sweep of blobs a
  crash left, go-storage in the lab.

**Door**

One-way for web-components v0.12.0 and v0.13.0, pushed tags others consume; two-way for the rest, unpublished.

**Release**

- web-components `v0.12.0`, released, and `v0.13.0`

## Progress

slices 16/17 committed (1 to 16), and 16's first part, search, paging, and the page's policy · standards — · spec — · editor — (slices 1 to 11 passed all three)
- slice 5, the heap test inverted, landed in slice 3, whose check could not pass without it.
- slice 8 built, standards ✓ and spec ✓ for web-components. Checkpoint, release web-components v0.12.0? Redirect: the artifact rows become plain links, the name and version alone. Asked again with the links built and reviewed: approved. Released v0.12.0, web-components#21.
- paused and resumed by the architect during slice 9.
- brief redirect 1: HTML and SVG artifacts truly render, with a safe way to control what they contain and how they render; today their source shows on one long line. It changes behavior 12 and the scope, so it returns to PLAN on this branch.
- brief redirect 2: the Artifacts dialog gains search, and perhaps pagination.
- redirect, slice 14: after Run scripts, a page may load libraries from a short list the host sets, cdnjs in the lab. Images and requests to outside sites stay blocked.
- slice 14 built in web-components, standards ✓ (the seal broke in Firefox; fixed). Spec round 1: gaps in Firefox and real Chrome, sent back.
- paused and resumed by the architect during slice 14's spec review.
- slice 14 spec rounds 2 and 3: a srcset read two ways in Firefox, fixed. Checkpoint, release web-components v0.13.0? Answer: ok. Released v0.13.0, web-components#22.

## Decisions

- setup: built on Mikoshi's `sdk/agent` (capstone-mikoshi `5d2e275`), copied and restructured; rejected ADK-Go, eino, langchaingo, and Genkit, each its own model client.
- sessions: a fork copies its path; rejected a reference to the parent, whose deletion would then be refused, delete the fork, or break it.
- sessions, durability: a fork marks the entries it copies, the usage and each `Begin` and `End` included; `compaction`'s totals, and whatever counts a session's answers, skip them.
- durability: left for `answer`, names the library's surface should tell apart: the state `session.Waiting`, the method `Session.Waiting`, and the event `agent.Waiting`; the function `session.Unanswered` and the method `Session.Unanswered`.
- durability: `session.Child` names its call by call id, and `tool.Call` doesn't carry the entry id, which `subagents` settles; whatever else a later task stores about a call names it by entry id.
- durability: rejected DBOS and Temporal, which bring their own database or service.
- subagents: proposed, a child starts with its parent's permissions and can only narrow them.
- lab-shell: one page-level stream carries every session (`docs/lab.md`). Rejected: a stream per session, and Mikoshi's stream on the POST response.
- lab-shell: for `subagents`, the Agent select sits at the session toolbar's start (`docs/architecture.md`, "lab"). Rejected: breadcrumbs, and children nested in the session list.
- lab-shell: a lower library changed mid-task is reviewed in full and released at a checkpoint before the slices that use it; the goal's `repos` gains it by a coordinator pull request before BUILD.
- lab-shell, lab-sessions: the architect's choices for the lab's client, which each later screen
  follows, are in `docs/architecture.md`, "lab". Rejected, for settings: controls in the toolbar
  behind an overflow, an indicator line under the composer, the bar's usage slot, a toggle per
  answer, and one lab-wide setting. For a call's conditions: the owner label, the summary, and the
  status line. For labels: more than two words, and a tool name cut by an ellipsis. For item
  actions: words, a hover hint, and actions shown on hover. For branches: a switcher in the thread,
  and an indented tree. For rules: a dialog of their own, and the lab scope.
- lab-sessions: the lab builds the branch list from `Sessions.Read`, and `session`'s surface
  doesn't change. Whether `session` should export branches is left to `answer`.
- store-blob: `blob` stores each blob under its key exactly as given, with no prefix or options; a
  host that wants its harness's blobs kept apart gives the harness its own bucket. Rejected: a
  prefix in an options struct.
- store-postgres: `postgres` keeps a private prefix check on `store.ValidateName`, and `jsonl`
  filters impossible prefixes without skipping I/O; whether `store` exports a prefix check is
  `answer`'s. Rejected: exporting one now, a change to the store contract.
- hooks: hooks are function fields of `hook.Hooks`, listed in `Agent.Hooks`. Rejected: middleware that wraps `next`, which could skip or repeat stored steps; hooks on `Answer`; one hook per point composed by the host.
- hooks: rejected a hook that continues an answer that would end.
- hooks: `compaction` and `subagents` add their points to `hook.Hooks` under `docs/architecture.md`'s `hook` rules. Rejected: declaring those points now with nothing to call them.
- tools: a tool's image is go-ai's `protocol.InputImage`, given as a data URL (`docs/images.md`). Rejected: a harness part type, and `http(s)` URLs.
- tools: `Agent.Images` declares a model takes images, zero meaning none; without it the request copy notes each image and the answer yields `MediaWithheld` (`ImagesWithheld` before `media-routing`), the session keeping the images. Rejected: a go-ai format option, the endpoint's refusal, failing the answer, and a note alone.
- tools: `fs_view` comes from `Toolkit.View`, and shrinks with the standard library and its own area-average filter. Rejected: `fs_read` returning images, and `golang.org/x/image`, which can't encode WebP.
- tools, media-routing: the `frontier` ledger that the live tiers share has a cap of 120 requests and stands at 95; 24 of the 25 left are kept for `toolkit-measurement`.
- media-routing: an image or clip the model can't take is handed to a capability model by a hook, with no call from the text model, and stored as a tool call and its output. Rejected: waiting for the model to call the tool, replacing the image with text in the request alone, and a new entry kind.
- media-routing: `agent` stores each hook's items before the next hook runs, so a hook's error keeps the input. Each append must answer its own calls, and when the last hook adds nothing, an empty append ahead of the model call checks that no other writer changed the session. Rejected: one append after every hook, which hides the person's message until `vision` replies and loses it when a later hook fails.
- media-routing: policy doesn't check the handoff, which the host opts into by configuring the capability model. Rejected: sending hook-made calls through the policy.
- media-routing: `media` is a nested module, since it needs docproc and docinfer. Rejected: the base module, `toolkit`, and the lab.
- media-routing: the browser converts attached audio to 16 kHz mono WAV. Rejected: ffmpeg in the service. Recording and audio files on disk are left out.
- media-routing: the capability models' tokens are in no `Response`'s usage, so `compaction` decides whether its totals count them.
- media-routing: `session.Media` is the one numbering of a branch's images and clips, each kind from 1, which `agent`'s notes, `media`'s calls, and the lab all use.
- media-routing: a `describe_image` or `transcribe_audio` call names an image or clip only when it comes after it on the branch, so a model's guess at "image 3" doesn't stop image 3's handoff. The branch is the only record of a handoff.
- media-routing: a clip in a function call's output, which only a host or a hook can put there, is sent as it is: `session.Media` counts it, and it isn't withheld, reported, or handed over. `transcribe_audio` can still read it.
- media-routing: past 4,000 characters, vision's question keeps the person's first and last 2,000, since `vision` serves 8,192 tokens a request. The stored call holds the question as sent, so the text repeats for each image. Rejected: keeping the first 4,000 alone.
- media-routing: an answer sends at most 4 capability requests at once, each with 2 minutes from when it gets a place, its retries included, and sends no output limit. A failure, a refusal, or an empty reply is its call's error output, and the item isn't handed over again. The host isn't told the cause; a transport wrapper on the client can log it.
- media-routing: a long clip's failed window keeps the other windows' text, with the gap marked; the call is an error only when every window fails or all are empty.
- media-routing: the lab marks a handoff's call Ran by what is stored, no model call's usage between the call and its output. An older record's outputs stay unmarked. Rejected: telling it by its `handoff_` id.
- media-routing: `agent` and `frontier` each accept the other's stored reasoning after a switch, but token counts suggest neither uses it, and the two pairings in which go-ai sends none weren't run (`docs/media.md`, "A session that changes models"). Nothing may rely on reasoning carrying across a switch.
- media-routing: web-components' `maxFileSizes` limits the file a person picks, not the WAV the browser makes from it, and an entry that isn't a positive number sets no limit, not even `maxFileSize`. The lab sets 200 MB for `audio/*` and checks a clip's length after decoding.
- media-routing: `media/go.mod` and `go.work` declare Go 1.27.4, which docproc and docinfer need; the base module and the other nested modules stay at 1.27.
- artifacts: for media in blobs, rejected a go-ai part that carries a reference, keys by content, inline media when no blob store is set, a size threshold, and a lazily loaded `session` over inline media.
- artifacts: `answer` weighs the name `store/jsonl`, whose file blobs are `Sessions.Blobs`' default for a host that wants only those.
- artifacts: an artifact's type is its media type alone, and nothing in a listed version says what made it, so that `artifact-types` (Pending edits) can add registered types and a person's edits.
- artifacts: the lab's thread shows an artifact as a plain link, its name and version. Rejected: a boxed row with the type and size, for its height.
- artifacts: `restore_artifact` isn't replay-safe, since a rerun could overwrite the file the model edited since.
- artifacts: a file's URL serves an entry on any branch of its session, never another session's. The browser caches files privately, so one can outlive its deleted session there.
- artifacts: ended tasks' items stay in memory while an answer waits (`Result.Ended`, the lab's `s.stopped[id]`). Rejected: `agent` storing them before it stops, which changes the order durability relies on.
- artifacts: the lab's viewer renders a page only under its 500 kB text limit, since a longer one can hold the page while it renders; over it, a page offers the download alone.
- artifacts: a move of the session's branch restarts the open viewer, which ends a running page, as choosing another version does.
- artifacts: `#app-config` requires `libraries`, and a config without it fails; the service gives the client and `save_artifact` the one `libraries` list in `lab/internal/app/infrastructure.go`.
- artifacts: the page's policy adds `img-src 'self' data: blob:`, `object-src 'none'`, and `frame-ancestors 'none'` to the brief's `frame-src 'none'`. It limits no script, style, font, or connection, which a page's frame inherits.
- artifacts: `TestAHostileFileIsScannedInBoundedTimeAndMemory` keeps its time bound as a guard against quadratic scanning.
- media-routing: the live tiers stop every alias's requests, `frontier`'s included, at the first reply from Azure on `agent`, `vision`, or `audio`. Requests to `vision` and `audio` alone may send no output limit.
- lab-checkpoint, lab-review: the architect reviews the lab's function and design by hand, once after `background-tasks` and once, whole, before the measurements.

## Pending edits

- go-ai · add a typed error for a token source's failure, or a way to tell that a stream had started; `agent/repeat.go` matches the error text `ai: generate stream: token: `.
- capstone-mikoshi · `internal/app/infrastructure.go`: replace the model client's `http.Client.Timeout` (2 minutes in `config.json`), which cuts off a streaming reply, with go-ai's `StreamIdleTimeout`.
- capstone-mikoshi · `sdk/agent`: fix four flaws, read at `5d2e275` and not reproduced:
  - `agent.go` `check` tests only that `Normalize`'s result starts as a JSON object. Truncated JSON, or a repeated name, matches no rule on an argument's value, so a whole-tool allow lets it past a deny on that value.
  - `agent.go` `output` takes a tool result that isn't valid UTF-8, which go-ai can't encode, so the next model call ends the answer. A store that keeps the bytes, as Mikoshi's app doesn't, holds a session that can't be sent again.
  - `task.go` `start` counts a task that calls `runtime.Goexit` as running for good, so an answer may wait on it until a cancel, a wake, or another task's items.
  - `task.go` `settle` waits on a `sync.WaitGroup`, so a `Start` as the last task ends, while a stopping answer waits, can panic.
- go-storage · `scripts/currency.sh`: compare each `mise.toml` pin with `mise latest`, as this spike's script does, and fail when it returns nothing. `mise outdated` exits 0 when its lookups fail.
- go-ai · `format/responses`: accept a stream whose `response.completed` lists an output item never streamed, as vLLM 0.34.0 sent in 6 toolkit live runs and go-ai v0.7.0 refuses (`docs/toolkit.md`, "The live runs").
- claude-plugins · marathon (retro candidate): let a spike's `repos` take a lower-level library a task changes; manifest.md allows only its own repository. Add a BUILD step that releases such a library mid-task, as `lab-shell` did four times and four later tasks once each; a redirect at the checkpoint, as in `artifacts`, rebuilds and reviews the library again. Add a route that adds to `repos` mid-task, as it did by pull requests #277 and #280. `releasing.md` step 3 tags the merge commit, where Web Elemental packages tag a pack commit.
- capstone-mikoshi · web client: adopt web-components v0.6.0's `sl-call-decisions` and the outcome label in place of its `call-decisions` and the decision UI in `pending-calls`; map sub-agent call ids to the owner label, and `start_subagent`'s target to the always label.
- web-foundation · `examples/theme.html`: relabel "Long lines in code blocks" to "Code lines", as `sl-settings` names it.
- coordinator · backlog: a form to add rules (tool, effect, value) in the lab's Rules section, like
  Mikoshi's Tool rules dialog.
- coordinator · roadmap/capstone-graduation.toml, `mikoshi-web-graduation`: `sl-call-decisions` is
  in web-components v0.6.0, and Mikoshi's adoption is its own edit. `sl-chat-thread`'s per-item
  actions (v0.9.0) could replace its "Save as analysis" dialog (`sl-answer-saves`). A shared rules
  list waits until the lab's and Mikoshi's `sl-tool-rules` agree on a shape.
- go-storage · `storagetest` never tests a key that prefixes another (`a`, `a/b`), as this spike's
  `storetest` does. Its acceptance tasks' `docker compose down <service>` leaves the network behind.
- web-components:
  - Backlog: a queued-message state in `sl-chat-thread`, which Mikoshi and the lab each build;
    `sl-composer`'s Send under the field at narrow widths; and, if the architect wants one, a quiet,
    borderless text-button style for item actions, in web-foundation first.
  - Backlog: an `input_image` part takes an optional width and height, so an image by URL reserves
    its height before it loads.
  - Backlog: `sl-artifact-viewer` offers a slot or a part, so a host's controls can share its row of
    Preview, Source, and Run scripts; the lab's take a row of their own (`docs/lab.md`, "Known
    limits").
  - Backlog: `sl-pagination` keeps the focus when Next or Previous becomes disabled, and
    `sl-artifact-viewer` keeps it when it renders again while Stop scripts has it. Both leave it on
    the page's body today.
- ai-hosting · `docs/gateway.md`, "Frontier": note that the fallback to the agent row fails a request
  that carries images, since gpt-oss takes none. Read in this spike, not observed.
- coordinator · roadmap/experiment.harness.spike-go-harness.toml, `artifact-types`: add it to `order`
  after `skills`, and its table after `[tasks.skills]`:

  ```toml
  [tasks.artifact-types]
  name = "Artifact types and a person's edits"
  summary = '''
  Artifact types a host registers, each with its rules for creating, checking, and showing one, so
  that slides, whiteboards, and the like can be added. A person's own edits save as versions; no
  listed version says what made it. Shared live editing is weighed, not promised. The architect's
  reference: https://claude.com/features/artifacts.
  '''
  repos = ["spike-go-harness", "web-components"]
  ```
- coordinator · roadmap/experiment.harness.spike-go-harness.toml, the other tasks:
  - `artifacts`: the summary becomes "Files that tools save in a session as named versions, shown in
    the lab, which renders HTML and SVG, and all media's bytes in store blobs, so an open session
    holds none. Released web-components v0.12.0 and v0.13.0."
  - `compaction`: its summary's "an inline image" becomes "an image".
  - `compaction`: a handoff stores no `Response`, so the capability models' tokens are missing from
    a session's totals. Clearing a handoff's call while its image or clip stays on the branch makes
    `media`'s hook hand it over a second time.
  - `subagents`, `answer`: a handoff's call ids start `handoff_`, it stores no `ToolStart`, and its
    outputs' `session.Item.Answers` is empty.
  - `lab-checkpoint`: begin from `docs/lab.md`, "Known limits", which holds the messages a refused
    request clears and the artifact steps no live model has run. The lab's problem messages begin
    with a package name, `chat: …`, which a person reads. Help doesn't say that Escape ends a
    clip's conversion. A playing clip stops when its item's id changes, so
    a provisional item must keep its id once stored.
    A failed read of the unsent messages leaves its problem alert up after a retry succeeds.
    The status line shows "Answering on agent" for about 50 ms before a handoff's status, since
    the service publishes `running` before the update that carries `handoff`. At 390px a call's id,
    such as `handoff_…`, breaks inside itself in `sl-chat-thread`.
