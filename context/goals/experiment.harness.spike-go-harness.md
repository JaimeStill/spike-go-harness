# goal · experiment.harness.spike-go-harness

- **State:** brief ready
- **Task:** media-routing
- **Branch:** media-routing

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
15. [ ] media-routing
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

## Task brief · experiment.harness.spike-go-harness · media-routing

**Problem**

A text-only model can't use an image: `agent` (gpt-oss) reads a note in its place, and the lab
captions it "Not sent". Audio has no signal at all: a clip goes to any model as it is, and the lab
takes none. Torii serves `vision` and `audio`, which nothing here calls. The architect wants the
handoff to happen by itself, not to wait for the text model to ask. Before BUILD, the spike's Torii
key lists `vision` and `audio`, rendered on gb10-2, and web-components is back on `main` with
`libraries-l3` merged.

**Behaviors**

1. **Input stored first.** Each model call stores the ended tasks' items and `Answer.Input` before
   its hooks run, then each `BeforeModel` hook's items before the next hook runs. A hook reads the
   open session and finds all of them, media intact. A hook's error keeps what was stored before it.
   Each batch must answer its own calls.
2. **Numbered media.** The note in place of withheld media names it by kind and place on the branch:
   "image 2", "clip 1". `Agent.Audio` joins `Agent.Images`, zero meaning none, and withholds clips
   as images are. `MediaWithheld` replaces `ImagesWithheld`, counting images and clips per entry.
3. **The `media` module.** A nested module to which the host gives a vision model, an audio model,
   or both. For an open session, and what its model takes, it returns a `BeforeModel` hook and a
   tool source. It imports go-ai, docproc's `audio`, docinfer's `join`, and the base module.
4. **The handoff.** Ahead of each model call, the hook hands over every image and clip on the branch
   that the model can't take and that no `describe_image` or `transcribe_audio` call names. It
   returns the calls, then their outputs, stored in one append. This covers attachments, messages
   sent mid-answer, `fs_view`'s images, and older media after a model switch. A fork keeps the
   results it copies; an edited message is handed over again.
5. **The question.** `vision` gets the image, a request to describe it and transcribe its text, and
   the text of the person's message that holds it or last precedes it.
6. **The tools.** `describe_image` takes an image's number and a question, `transcribe_audio` a
   clip's number. Each is offered only when the model doesn't take that kind. Both are read-only and
   replay-safe. A wrong number gets an error listing what there is. Policy decides the model's
   calls. It doesn't see the handoff, which the host opts into by configuring the model, so a rule
   denying `describe_image` stops only follow-ups.
7. **Long clips.** A 16 kHz mono 16-bit WAV over 30 s is cut into windows of up to 30 s that overlap
   by 2 s, and their transcripts are joined. Any other clip goes whole, and its output says that
   only its first 30 s may be covered.
8. **Limits and failure.** An answer sends at most 4 requests at once, each up to 2 minutes, its
   retries included. A failure, a refusal, or an empty reply becomes the call's error output, the
   answer goes on, and that item isn't handed over again. Text cut short is returned and marked.
   Cancelling stores none of the handoff, so the next answer repeats it, as it does after a crash.
9. **web-components v0.11.0.** `sl-chat-thread` plays clips in messages and function outputs, with a
   caption per kind. `sl-composer` takes a size limit per media type.
10. **The lab.** A message takes up to four images and clips. The browser converts each clip to 16
    kHz mono WAV, at most 5 minutes, and refuses a file it can't decode, with the reason. The
    service checks both again. With `vision` configured, text-only sessions get `fs_view`. The
    message shows at once, and the status line says what is under way, such as "Asking vision about
    2 images". The calls then show, marked Ran. A caption, "Not sent: ‹model› cannot receive images"
    or "… audio", shows only for a kind with no capability model.
11. **The live tier.** It stops at the first reply from Azure on `agent`, `vision`, or `audio`. Five
    runs each: a word in an attached image, a word in a file opened with `fs_view`, the right one of
    two images, a short clip, and a clip over 30 s, its wait recorded. A session that switches
    between `agent` and `frontier` goes on with the other's saved reasoning, twice each way, in at
    most 4 `frontier` requests (95 of 120). A failure there is recorded and gets its own task.
12. **The docs.** A "Media" page holds the evidence. Architecture gains `media` in the package map,
    and its `hook` section says that policy doesn't check a hook's own work. The lab's walk-through,
    "Images", "Hooks", and the capability map follow.

**Test seams**

- `agent.Run`, `Await`, and `Resume` over the memory store and go-ai's scripted client.
- `media`'s hook and tools, over a session and scripted capability models.
- web-components' browser tests, the lab's service tests, and its browser tests.
- The live tier, run by hand.

**Slices**

1. **web-components v0.11.0** (9). Overflow captures at 390px and 1280px, light and dark: a clip in
   a message and in an output, a message with both kinds and two wrapped captions, ten attachments
   with 200-character names. Done when reviewed in full and released at a checkpoint, before slice
   6.
2. **`agent`** (1, 2). Done when tests pass for the order of appends, a failing hook keeping the
   input, numbering across messages, outputs, and forks, and clips withheld and sent.
3. **`media` for images** (3–6, 8). Done when tests pass for each case in 4, one handoff per image,
   parallel requests, failure, cancelling, a wrong number, and the calls' encoding in Chat
   Completions.
4. **`media` for audio** (4, 6–8). Done when tests pass for a short clip, a long one joined, and a
   failed window.
5. **The lab's service** (10). Done when tests pass for clips, limits, the aliases, the message
   stored ahead of the handoff, and the Ran label.
6. **The lab's client** (10). Overflow captures at 390px and 1280px, light and dark: four long-named
   attachments of both kinds, captions with a 40-character alias, a long transcript, and the status
   line during a handoff. Done when the browser tests pass.
7. **The live tier** (11). Done when the runs are recorded.
8. **The docs** (12), with the Pending edits drafted.

**Out of scope**

- Recording; audio files on disk and audio in tool results; questions about a clip beyond its
  transcript; ffmpeg; counting the capability models' usage (`compaction`); media in blobs
  (`artifacts`); go-ai changes.

**Door**

One-way for web-components v0.11.0, a pushed tag others consume; two-way for the rest, unpublished.

**Release**

- web-components `v0.11.0`

## Progress

slices 8/8 committed (1 to 8, the live runs recorded and the `frontier` ledger at 95; web-components v0.11.0 reviewed, merged, tagged, and released) · standards ✓ (web-components ✓) · spec ✓ (web-components ✓; two rounds, then slice 9 added by the architect and reviewed) · editor ✓ (web-components ✓)
- checkpoint, slice 1: release web-components v0.11.0? Proceed.
- redirect, after the first spec review: bound the lab's memory for media as a priority. Done as slice 9.
- escalation, after the second spec review: an open session still loads all its stored media; ship with the docs corrected and leave it to `artifacts`? Yes.
- redirect, at the brief: walk the lab against the live models through Torii, with screenshots. Done: 10 steps, 27 requests, no overflow; two client fixes.

## Decisions

- setup: built on Mikoshi's `sdk/agent` (capstone-mikoshi `5d2e275`), copied and restructured; rejected ADK-Go, eino, langchaingo, and Genkit, each its own model client.
- sessions: a fork copies its path; rejected a reference to the parent, whose deletion would then be refused, delete the fork, or break it. Both sessions name the same blob keys, so `artifacts` must not delete a blob a fork still names.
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
- store-measurement: the lab's `store` block covers streams only. `artifacts` pairs the lab's blobs
  separately, since `postgres` holds no blobs.
- hooks: hooks are function fields of `hook.Hooks`, listed in `Agent.Hooks`. Rejected: middleware that wraps `next`, which could skip or repeat stored steps; hooks on `Answer`; one hook per point composed by the host.
- hooks: rejected a hook that continues an answer that would end.
- hooks: `compaction` and `subagents` add their points to `hook.Hooks` under `docs/architecture.md`'s `hook` rules. Rejected: declaring those points now with nothing to call them.
- tools: a tool's image is go-ai's `protocol.InputImage`, a data URL stored inline (`docs/images.md`). Rejected: a harness part type, and `http(s)` URLs. `artifacts` decides whether inline images move to blobs.
- tools: `agent` and the lab each parse an image's data URL, and share no exported check; `media` parses none, so `artifacts` may be the third user that warrants one.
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
- media-routing: the lab bounds part of its memory for media. The event stream keeps at most 4,096 events and 64 MiB of them, always its newest; a session's summary counts its waiting and unsent media and carries none, which `GET /api/sessions/{id}/unsent` gives whole; a session holds at most four waiting messages and refuses a fifth with a 409; the Branches list's cache keeps no media.
- media-routing: the architect left an open session loading all its stored media, every branch's, when asked to widen this task; bounding that memory belongs to `artifacts`. Rejected: a lazily loaded `session` now, and a lab-only cap on a session's stored media.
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
- claude-plugins · marathon (retro candidate): let a spike's `repos` take a lower-level library a task changes; manifest.md allows only its own repository. Add a BUILD step that releases such a library mid-task, as `lab-shell` did four times, and a route that adds to `repos` mid-task, as it did by pull requests #277 and #280. `releasing.md` step 3 tags the merge commit, where Web Elemental packages tag a pack commit.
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
  - At its next change, follow chrome-headless-shell back to Stable, 159.0.8154.59, from
    160.0.8195.19, pulled on 2026-12-10.
- ai-hosting · `docs/gateway.md`, "Frontier": note that the fallback to the agent row fails a request
  that carries images, since gpt-oss takes none. Read in this spike, not observed.
- coordinator · roadmap/experiment.harness.spike-go-harness.toml:
  - `toolkit-measurement`: the `frontier` ledger stands at 95 of its 120 requests after
    `media-routing`, and 24 of the 25 left are kept for this task.
  - `artifacts`: the task bounds the memory a session's stored media takes. Images and clips are
    stored inline, and a lab message with four 5-minute clips is about 51 MB. An open session loads
    every entry it has stored, every branch's media included: while an answer with no images runs,
    `TestService_HoldsEveryStoredImageOfASessionWhileItsAnswerRuns` (`lab/chat/test`) saw the heap
    grow by 10 MiB for 10 MiB of stored data URLs, and the spec reviewer measured 42 MiB for
    42 MiB. The lab's `s.stopped[id]` also keeps the items of a waiting session's ended tasks.
  - `compaction`: a handoff stores no `Response`, so the capability models' tokens are missing from
    a session's totals. Clearing a handoff's call while its image or clip stays on the branch makes
    `media`'s hook hand it over a second time.
  - `subagents`, `answer`: a handoff's call ids start `handoff_`, it stores no `ToolStart`, and its
    outputs' `session.Item.Answers` is empty.
  - `lab-checkpoint`: a message sent to an idle session is lost when its answer fails before storing
    it, such as when the scratch can't be opened. Help doesn't say that Escape ends a clip's
    conversion. A Content Security Policy, which the lab has none of, must allow `media-src data:`.
    A playing clip stops when its item's id changes, so a provisional item must keep its id once
    stored. `feed.publish` encodes an event's document, up to about 51 MB, while it holds its lock.
    A failed read of the unsent messages leaves its problem alert up after a retry succeeds.
  The status line shows "Answering on agent" for about 50 ms before a handoff's status, since
  the service publishes `running` before the update that carries `handoff`. At 390px a call's
  id, such as `handoff_…`, breaks inside itself in `sl-chat-thread`.
