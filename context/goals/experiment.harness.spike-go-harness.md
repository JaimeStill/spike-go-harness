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

slices 7/7 committed (1 web-components 4d3690a, 2 spike 501019d, 3 spike 3596c1d, 4 web-components df2ecc9 66590cb, 6 spike 5add035: frontier 10/10, agent withheld 5/5, ledger 91/120, 5 spike ac1ea7a, 7 spike 029eea1) · web-components reviewed: standards 4924502, spec gaps closed 722b3c7 5da6350, editor a47360c · web-components v0.10.0 merged (#18, 8cab2b8), tagged, and released · spike standards c2c0beb 8e1afbd c0293ed ae5490b, spec: 2 test gaps closing · editor running
- escalation, web-components v0.10.0 checkpoint: design accepted, release now? yes
- escalation, size refusal reads "5.2 MB" for a 5 MiB limit: keep? yes
- escalation, send a message with images and no text? no, not in this release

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
- tools: a tool's image is go-ai's `protocol.InputImage`, a data URL stored inline (`docs/images.md`). Rejected: a harness part type, and `http(s)` URLs. `artifacts` decides whether inline images move to blobs, and with that what the lab's event stream holds: it keeps its last 4,096 events with their images, and publishes an unsent message's images again with each update of its session.
- tools: `agent` and the lab each parse an image's data URL, and share no exported check; `artifacts` or `media-routing` may be the third user that warrants one.
- tools: `Agent.Images` declares a model takes images, zero meaning none; without it the request copy notes each image and the answer yields `ImagesWithheld`, the session keeping the images. Rejected: a go-ai format option, the endpoint's refusal, failing the answer, and a note alone.
- tools: `fs_view` comes from `Toolkit.View`, and shrinks with the standard library and its own area-average filter. Rejected: `fs_read` returning images, and `golang.org/x/image`, which can't encode WebP.
- tools: the `frontier` ledger that the live tiers share has a cap of 120 requests and stands at 91; the image tests keep 24 of the rest for `toolkit-measurement`.
- tools: routing images to a vision model and audio to a transcriber is its own task, `media-routing` (Pending edits).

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
- coordinator · roadmap/experiment.harness.spike-go-harness.toml:
  - `lab-shell`: name its releases: web-foundation v0.6.0 (the Code lines preference) and
    web-components v0.6.0 (`sl-call-decisions`, the outcome label), v0.7.0 (call conditions, the
    composer's minimum rows, the Code lines row), and v0.8.0 (the composer's description). Approvals
    sit at the thread's end, not inline, and show a command's model-written `description`. The
    "picker over Torii's aliases" is Session settings' Model select.
  - `sandbox-seam`: add the task after `lab-shell`. It exports the command sandbox as a
    `toolkit.Sandbox` interface the host chooses at `toolkit.New`, designed for a second platform,
    such as macOS's Seatbelt, too; moves the Linux implementation into its own package; and makes
    its escape tests a `sandboxtest` suite every implementation passes.
  - `requests`, `compaction-measurement`: drop "once that alias exists" and "once it exists".
  - `toolkit-measurement`: add that the `frontier` ledger stands at 91 of 120 after `tools`' live
    runs, with 24 kept for this task.
  - `lab-sessions`: name web-components v0.9.0 and the version the architect kept.
  - `store-measurement`, `hooks`, and `tools`: rewrite each summary to what the task built:
    - `store-measurement`: `mise run measure`, with benchstat and throwaway storage;
      `docs/store-measurement.md`; and the lab's `store` block, shown read-only in Settings.
    - `hooks`: model-call and tool-call interceptors in `hook`, and `AnswerStart` on the event
      stream, never past policy.
    - `tools`: image parts in tool results, sent in a user message after the turn's outputs, go-ai
      unchanged; `Agent.Images` and the `ImagesWithheld` event for a model that takes none;
      `fs_view`, from `Toolkit.View`; web-components v0.10.0 (images and captions in
      `sl-chat-thread`, attachments in `sl-composer`); and images in the lab, set per model alias.
  - `compaction-measurement`: rerun `mise run measure` on a recorded lab session, in place of the
    stand-in `storetest/session.jsonl`.
  - `media-routing`: add the task after `tools`. An image that a text-only model can't take goes to a
    vision model that describes it, and audio to a transcriber; the lab's composer takes audio
    attachments. Its prerequisite is `vision` and `audio` on the spike's Torii key, an ai-hosting
    change.
  - `compaction` and `subagents`: add "and its hook points" to each summary.
  - `compaction`: add counting image tokens, since an inline image is sent again on every model
    call. ai-hosting reports that Torii serves tokenize only on `embedding`, so go-ai's `Tokenize`
    gets 404 on `agent` and `frontier`. The plan chooses between reported usage alone and a tokenize
    route on `agent`; a row's tokenizer wouldn't count for gpt-5.2.
  - `answer`: weigh the store's slow paths (`docs/store-measurement.md`, "The slow paths"), and
    storing a final tool's run success (`docs/hooks.md`, "What is and isn't shown").
- ai-hosting · `compose/torii/keys.toml`: for `media-routing`, add `vision` and `audio` to the
  `spike-go-harness` entry's aliases, now `agent` and `frontier`.
- ai-hosting · `docs/gateway.md`, "Frontier": note that the fallback to the agent row fails a request
  that carries images, since gpt-oss takes none. Read in this spike, not observed.
