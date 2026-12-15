# goal · experiment.harness.spike-go-harness

- **State:** building
- **Task:** compaction
- **Branch:** compaction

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

## Task brief · experiment.harness.spike-go-harness · compaction

**Problem**

A session's whole history is sent on every model call, so a long one outgrows its model's window and
can't go on. Nothing sums what an answer or a session used, and a handoff's tokens are recorded
nowhere.

**Behaviors**

1. **Settings.** A host gives an agent its model's window, the reserve, and how much to keep. A zero
   window leaves compaction off.
2. **The estimate.** The context is the last model call's reported input and output, plus what was
   stored since at 4 characters a token and 1,200 tokens an image. A copied response counts here. A
   handoff's or a summary's usage doesn't. After a compaction, the whole request is estimated,
   instructions and tools included, until a reply reports again.
3. **When.** Ahead of each model call, once its input is stored and before the `BeforeModel` hooks,
   an estimate past the window less the reserve compacts, so hooks see the compacted request. An
   answer with nothing left to send isn't compacted.
4. **Clearing.** One entry clears every tool output older than the newest tokens kept. The model
   reads a note in its place, with its artifact lines. Never cleared: outputs a hook added, and
   those of `describe_image` and `transcribe_audio`.
5. **Checkpoints.** Still past the limit, a checkpoint holds a summary of what precedes the newest
   tokens kept, the first entry kept, and the scratch files present. No call is parted from its
   output. A later checkpoint builds on the earlier summary. A layer with nothing to do stores
   nothing.
6. **The summary call.** The agent's own client and model write it, with no tools. The history goes
   as text, long outputs cut, reasoning left out, and media named by number. History too long for
   one request goes in parts, each building on the last.
7. **Failure.** A summary that fails after the agent's repeats, or comes back empty or cut off,
   stores nothing. The answer reports it and goes on uncompacted, and the next model call tries
   again. A cancel ends the answer.
8. **Crashes.** A checkpoint and its usage are one append, made once the summary is whole. A crash
   before it leaves the history as it was, and the next answer compacts again. After a crash,
   neither a compaction nor a handoff's usage is taken for a finished reply.
9. **The tree.** `Session.Branch` still returns every entry, and a new call returns the compacted
   context, which `agent` sends. Images and clips keep their branch numbers. A branch from before a
   compaction sees the full history, and a fork copies compactions as entries.
10. **Handoffs.** `media` doesn't hand over an image or a clip that a checkpoint has summarized.
11. **Pins.** A host pins an entry on the branch, and a trusted tool can declare its outputs pinned.
    A pinned entry is never cleared, and follows a checkpoint's summary word for word, a call and
    its output together. The model can't pin.
12. **Usage.** A hook returns each handoff request's usage, stored after its outputs under its
    model's name. Totals are split by model, include summaries, and skip a fork's copies. An
    answer's runs from its begin to its finished, failed, or cancelled end, across stops, resumes,
    and restarts, and its closing event carries it. A session's covers every branch.
13. **`BeforeCompact`.** A hook gets the layer and its entries ahead of each compaction, and may
    skip it or supply the summary, which then sends no request. Sets run in order, and an error ends
    the answer.
14. **The event.** One follows each stored compaction, with its layer and the estimates before and
    after.
15. **Too long anyway.** A request the endpoint refuses as too long fails with the endpoint's error.
16. **web-components v0.14.0.** `sl-chat-thread` takes a compaction item: a line, and the summary
    behind a disclosure.
17. **The lab.** Both aliases compact, at a window of 131,072, a reserve of 16,384, and 20,000 kept;
    each alias's window is configurable. The usage slot reads "Context 62% · 48k tokens", or
    "62% · 48k" at 390px, with both in words and the last answer's input and output in hidden text.
    It is empty before the first reply. A checkpoint shows its marker, and a cleared output reads
    "Ran · cleared". The thread still shows every item.

**Test seams**

- `agent.Run` and `Resume` over go-ai's scripted client and the memory and JSONL stores.
- `compact`, `session`, and `media` through their exported surfaces.
- web-components' browser tests, the lab's service tests, and its browser tests.

**Slices**

1. **web-components' currency:** marked 18.4.2. Done when its currency command exits 0 and its check
   passes.
2. **Usage** (12). Done when tests pass for a stopped and resumed answer, a restart, branches, a
   fork, and a crash just after a handoff's usage.
3. **Clearing** (1-4, 9, 14). Done when a scripted session past its limit sends notes for its old
   outputs, with tests for the estimate before and after, numbering, branches, and forks.
4. **Checkpoints** (5-8, 10, 15). Done when a scripted session passes its window several times and
   goes on, with tests for an oversized history, a failed summary, and a crash on each side of the
   append.
5. **Pins and `BeforeCompact`** (11, 13). Done when tests pass for a pinned message and a pinned
   output across two checkpoints, an untrusted tool's claim, a skip, a supplied summary, and an
   error.
6. **A live run on `agent`**, by hand, with a small window: five sessions that each pass a
   checkpoint and then recall a fact from before it. Done when the results are recorded, misses
   included. None go to `frontier`.
7. **web-components v0.14.0** (16). Captures at 390px and 1280px, light and dark: a summary of 300
   lines, an unbroken 200-character word, and three markers in one thread. Done when reviewed in
   full and released at a checkpoint.
8. **The lab** (17). Captures at 390px and 1280px, light and dark: the longest status text and a
   40-character alias beside "100% · 999.9M", a 300-line summary, and 30 cleared outputs. Done when
   the service and browser tests pass, with nothing scrolling sideways and the status bar one line
   tall.
9. **The docs.** A "Compaction" page with its evidence and known limits, the architecture's open
   questions closed, the hooks, media, and lab pages, and the capability map. Done when the check
   passes and the Pending edits are drafted.

**Out of scope**

- A tokenize route, or a window looked up from the endpoint.
- Retrying a request refused as too long, and tuning the amounts (`compaction-measurement`).
- Clearing images in messages, or reasoning.
- A pin tool for the model, removing a pin, and pinning or compacting by hand in the lab.
- A separate model for summaries.
- The tokens of `describe_image` and `transcribe_audio` calls the model makes itself.

**Door**

One-way for web-components v0.14.0, a pushed tag others consume; two-way for the rest, unpublished.

**Release**

- web-components `v0.14.0`

## Progress

slices 0/9 committed · standards — · spec — · editor —

Defaults the slices build on:

- `agent` numbers media from the full branch, not the sent items (`agent/media.go`, `sendable`).
- a handoff's usage record must be distinguishable from a `Response` (`agent/unfinished.go` reads a
  trailing one as a finished reply).
- outputs a hook added are recognized from what is stored; the two `media` tools declare theirs.
- `BeforeModel` items come after the estimate and fall to the reserve (known limit).
- after an alias switch the estimate starts from the last model call, whichever alias made it.
- pins plus kept tokens past the limit: nothing more compacts, the request is sent.
- summary: the agent's reasoning setting and output limit, outside `MaxCalls`.
- a pin takes effect from the next compaction; a hook's skip holds for that layer and call.
- scratch list: 100 newest names and a count.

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
- compaction: token counts come from reported usage, with an estimate for what was stored since. Rejected: a tokenize route on `agent`, which counts one bare text, without the template, tools, or images, and nothing for `frontier`; and a tokenizer library, which the base module can't import.
- compaction: a model's window is the host's setting. Rejected: looking it up, since Torii reports none.
- compaction: the agent's own model writes summaries. Rejected: a second client setting; a host that wants another model supplies the summary through `BeforeCompact`.
- compaction: the model can't pin, and only a trusted tool's declaration does. Rejected: a pin tool, which would let the model defeat compaction.
- compaction: `describe_image` and `transcribe_audio` calls the model makes itself stay out of the totals; counting them needs usage on `tool.Result`.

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
