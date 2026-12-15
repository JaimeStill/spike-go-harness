# goal · experiment.harness.spike-go-harness

- **State:** building
- **Task:** skill-commands
- **Branch:** skill-commands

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
19. [ ] skill-commands
20. [ ] artifact-types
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

## Task brief · experiment.harness.spike-go-harness · skill-commands

**Problem**

Only the model picks skills in the lab. A person can't run one, see which there are, or keep one
from the model, though the harness can load a skill a person chose.

**Behaviors**

*The `skill` module*

1. **People only.** A skill with `disable-model-invocation: true` is never named to the model,
   errors included. The model's load of it fails as an unknown name does, unless the session has it
   loaded.
2. **Once chosen,** such a skill is read, pinned, and reloaded when it changes, as any other is.
   The skill tools are offered even when every skill is people only.
3. **Model only.** A skill with `user-invocable: false` is listed as such, and the model sees it as
   before. Either mark with a value that isn't true or false skips the skill, reported.
4. **`Library.List`** gives each skill's full name, description, and who may run it, and the faults
   met. It needs no session, leaves the cache alone, and waits no longer for a source than an
   answer does.
5. **`$ARGUMENTS`** stays as written. When a chosen skill's text has it, the load, or the note sent
   for one already loaded, adds that it means the person's message.

*web-components v0.15.0*

6. **The picker.** Given commands, `sl-composer` opens a list when `/` is typed as the first
   character, or its button is pressed. It lies over the thread, moving nothing. With no commands,
   the composer is as before.
7. **Matching.** What follows `/` matches names first, then descriptions, ignoring case. With no
   match the list closes and the text stays.
8. **Its keys.** Arrows move, Enter or Tab picks, and Escape closes the list alone. So Enter then
   doesn't send, and Escape doesn't stop an answer. Nothing acts during input-method composition.
9. **Focus and size.** Focus stays in the field, and a screen reader hears the current row and
   count. The list is the composer's width, scrolls inside, and fits the visible height above the
   field.
10. **The chip.** A pick clears the typed `/…` and shows a removable chip beside the attached
    files. A second replaces it. The host reads and sets the choice as a list of at most one.
11. **Sending.** A chosen command can be sent with no text. `send` carries it, and the chip clears.
12. **The thread.** A message in `sl-chat-thread` takes a list of labels, shown beside its role.

*The lab's service*

13. **Listing.** A route gives what `Library.List` does, with no session open.
14. **Sending.** A message carries a list of skills, and more than one is refused. With a skill and
    no words, its stored text is `/` and the skill's full name. With neither, it is refused.
15. **One append.** The message, the load, and its output are stored together, whether the message
    starts an answer or waited for one. Several waiting messages keep their order, each with its
    own skill and pin.
16. **A skill that can't be loaded,** denied, gone, or its source down, returns its message with
    its skill, files, and reason, and stores none of it. The other messages and a running answer go
    on. With no message left, no answer starts.
17. **Returned messages last.** One returned during an answer is still there when it ends, beside
    others left unsent, each with its skill.
18. **Slow sources block nothing.** While a choice waits on its source, every session can be read,
    sent to, and stopped. Stop ends the wait and returns the message.
19. **Edits and labels.** An edit carries its own skill, loaded at its current version. The thread
    labels a message with its skill, on branches and forks too. A changed skill's reload is never
    taken for a choice.

*The lab's client*

20. **Choosing.** The composer offers every skill a person may run, also while an answer runs. The
    list is read again at each opening, the last one shown meanwhile. The waiting strip names each
    message's skill. Help lists `/`.
21. **Returning.** A returned or edited message brings its chip back, with an empty field when it
    had no words. When several return as one draft, the first's skill is the chip, and each other's
    name leads its text.
22. **Settings** lists each skill's full name, description, and "People only" or "Model only",
    then, under "Not available", each fault with its reason.

**Test seams**

- The `skill` module's exported surface, through scripted answers and a source that is slow, fails,
  and changes.
- Each element's properties and events, in a browser.
- The lab's routes and event stream, and its page against a fake API.

**Slices**

1. **The composer** (6-11). Captures at 390px and 1280px, light and dark: 100 commands, a
   64-character name and source, a 1,024-character description, and a chip beside four long file
   names. Done when tests pass, also in a viewport as short as a keyboard leaves, with nothing
   scrolling sideways.
2. **The thread's label, and the release** (12). Captures, the same widths and schemes: a
   129-character label beside the item actions. Done when web-components is reviewed in full and
   v0.15.0 is released at a checkpoint, after the architect's yes and before slice 5.
3. **The `skill` module** (1-5). Done when tests pass for each mark, every skill being people only,
   a chosen one read and changed, `$ARGUMENTS` in a first load and a note, and a listing that
   leaves the cache untouched.
4. **The lab's service** (13-19). Done when tests pass for a choice that starts an answer, four
   waiting messages with skills of which one fails, the only one failing, a blocked source with
   another session in use, Stop during it, an edit, and a fork.
5. **The lab's client** (20-22). Captures, the same widths and schemes: 100 skills in the picker,
   four waiting messages with skills, and 100 skills and 30 faults in Settings. Done when the
   browser tests pass, the composer's field still keeps its height, and nothing scrolls sideways.
6. **A live run on `agent`,** by hand, five sessions a scenario after one uncounted pilot: a
   people-only skill sent with no words is followed; one with `$ARGUMENTS`, chosen twice, uses each
   message's words; two waiting messages each have their skill followed. The rule, fixed now: no
   fault of the harness, and at least 4 hits of 5 in each. Done when the results are recorded,
   misses included. None go to `frontier`.
7. **The docs.** The skills, lab, and architecture pages, with steps to walk by hand, one on a real
   phone's keyboard, and the open questions closed but for the one below. Done when the check
   passes and the Pending edits are drafted.

**Out of scope**

- Several skills from one message, named anywhere in it. Recorded as an open question in the
  architecture page's "skill" section and as a pending edit to the coordinator's roadmap.
- Putting words into a skill's text, `argument-hint`, and a host's own setting for who may run a
  skill.
- MCP prompts (`mcp`), lists narrowed by user (`access-policy`), and trusting a project's skills
  (`agent-files`).

**Door**

One-way for the web-components v0.15.0 release, a pushed tag others consume; two-way for the rest.

**Release**

- web-components `v0.15.0`

## Progress

slices 7/7 committed (live: 12 of 15, rule not met, scenario 3 at 3 of 5; the control without skills 4 of 5, inconclusive) · web-components v0.15.0 released (PR #24), its reviews done · the spike: standards done · spec round 1, 2 gaps closed, round 2 running · editor —
- escalation, slice 2: release web-components v0.15.0 now? ok
- escalation, slice 2: may the command button narrow the field when an app sets `commands` late, with no property to reserve its space? ok; the lab loads its skills before it shows the composer
- escalation, slice 2: reword web-components' app-keys standard to "no component binds a page shortcut, only the keys its own control needs"? ok

## Decisions

- setup: built on Mikoshi's `sdk/agent` (capstone-mikoshi `5d2e275`), copied and restructured; rejected ADK-Go, eino, langchaingo, and Genkit, each its own model client.
- sessions: a fork copies its path; rejected a reference to the parent, whose deletion would then be refused, delete the fork, or break it.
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
- hooks: `subagents` adds its points to `hook.Hooks` under `docs/architecture.md`'s `hook` rules. Rejected: declaring them now with nothing to call them.
- tools: a tool's image is go-ai's `protocol.InputImage`, given as a data URL (`docs/images.md`). Rejected: a harness part type, and `http(s)` URLs.
- tools: `Agent.Images` declares a model takes images, zero meaning none; without it the request copy notes each image and the answer yields `MediaWithheld` (`ImagesWithheld` before `media-routing`), the session keeping the images. Rejected: a go-ai format option, the endpoint's refusal, failing the answer, and a note alone.
- tools: `fs_view` comes from `Toolkit.View`, and shrinks with the standard library and its own area-average filter. Rejected: `fs_read` returning images, and `golang.org/x/image`, which can't encode WebP.
- media-routing: an image or clip the model can't take is handed to a capability model by a hook, with no call from the text model, and stored as a tool call and its output. Rejected: waiting for the model to call the tool, replacing the image with text in the request alone, and a new entry kind.
- media-routing: `agent` stores each hook's items before the next hook runs, so a hook's error keeps the input. Each append must answer its own calls, and when the last hook adds nothing, an empty append ahead of the model call checks that no other writer changed the session. Rejected: one append after every hook, which hides the person's message until `vision` replies and loses it when a later hook fails.
- media-routing: `media` is a nested module, since it needs docproc and docinfer. Rejected: the base module, `toolkit`, and the lab.
- media-routing: the browser converts attached audio to 16 kHz mono WAV. Rejected: ffmpeg in the service. Recording and audio files on disk are left out.
- media-routing: `agent` and `frontier` each accept the other's stored reasoning after a switch, but token counts suggest neither uses it, and the two pairings in which go-ai sends none weren't run (`docs/media.md`, "A session that changes models"). Nothing may rely on reasoning carrying across a switch.
- media-routing: web-components' `maxFileSizes` limits the file a person picks, not the WAV the browser makes from it, and an entry that isn't a positive number sets no limit, not even `maxFileSize`. The lab sets 200 MB for `audio/*` and checks a clip's length after decoding.
- artifacts: for media in blobs, rejected a go-ai part that carries a reference, keys by content, inline media when no blob store is set, a size threshold, and a lazily loaded `session` over inline media.
- artifacts: `answer` weighs the name `store/jsonl`, whose file blobs are `Sessions.Blobs`' default for a host that wants only those.
- artifacts: the lab's thread shows an artifact as a plain link, its name and version. Rejected: a boxed row with the type and size, for its height.
- artifacts: ended tasks' items stay in memory while an answer waits (`Result.Ended`, the lab's `s.stopped[id]`). Rejected: `agent` storing them before it stops, which changes the order durability relies on.
- artifacts: `TestAHostileFileIsScannedInBoundedTimeAndMemory` keeps its time bound as a guard against quadratic scanning.
- lab-checkpoint, lab-review: the architect reviews the lab's function and design by hand, once after `background-tasks` and once, whole, before the measurements.
- skills: three names joined the approved surface during the build. `session.Pin.Ahead` is there because
  `Append` makes an entry's id, so a pin stored in its item's append can't name it. `skill.Options.Report`
  is there because a copy or a reload can fail after `Answer.Reports` is made. `session.Item.Input` is
  there because what a task or a hook adds may have the user role, so a later task tells a person's
  message by `Input` and not by its role.
- skills: Agent2Agent gets no task or goal.
- skill-commands: a skill's own file says who may run it, by `disable-model-invocation` and `user-invocable`. Rejected: a key under `metadata`, and a list in the host's configuration.
- skill-commands: one skill per message for now, carried as lists. The architect wants several from one message, named anywhere in it, later.
- skill-commands: the picker is part of `sl-composer`, given a plain list of commands, which `mcp`'s prompts can join. Rejected: a separate element, which can't keep focus in the field, and the lab alone.

## Pending edits

- go-ai · add a typed error for a token source's failure, or a way to tell that a stream started; `agent/repeat.go` matches the text `ai: generate stream: token: `.
- capstone-mikoshi · `internal/app/infrastructure.go`: replace the model client's 2-minute `http.Client.Timeout`, which cuts off a streaming reply, with go-ai's `StreamIdleTimeout`.
- capstone-mikoshi · `sdk/agent`: fix four flaws, read at `5d2e275`, not reproduced:
  - `agent.go` `check` accepts truncated JSON or a repeated name, which matches no rule on an
    argument's value, so a whole-tool allow beats a deny on it.
  - `agent.go` `output` takes a result that isn't valid UTF-8, which go-ai can't encode, so the next
    model call ends the answer.
  - `task.go` `start` counts a task that calls `runtime.Goexit` as running for good.
  - `task.go` `settle` waits on a `sync.WaitGroup`, so a `Start` as the last task ends can panic.
- go-storage · `scripts/currency.sh`: compare each `mise.toml` pin with `mise latest`, as here, and fail when it returns nothing.
- go-ai · `format/responses`: accept a stream whose `response.completed` lists an output item never streamed, which v0.7.0 refuses and vLLM 0.34.0 sent in 6 live runs (`docs/toolkit.md`, "The live runs").
- go-ai · `format/completions`: accept a reply whose reasoning comes after its text or a tool call. v0.7.0 refuses it ("reasoning after the message or a tool call"): 6 of `agent`'s 99, none of 53 over Responses (`docs/compaction.md`).
- claude-plugins · marathon (retro candidate): let a spike's `repos` take a lower-level library a
  task changes, and add to them mid-task (#277, #280). Add a BUILD step that releases such a library
  mid-task, as six tasks did. `releasing.md` step 3 tags the merge commit, where Web Elemental packages
  tag a pack commit.
- capstone-mikoshi · web client: adopt web-components v0.6.0's `sl-call-decisions` and the outcome label for its `call-decisions` and the decision UI in `pending-calls`; map sub-agent call ids to the owner label and `start_subagent`'s target to the always label.
- web-foundation · `examples/theme.html`: relabel "Long lines in code blocks" to "Code lines", as in `sl-settings`.
- go-storage · `storagetest` never tests a key that prefixes another (`a`, `a/b`), as `storetest`
  here does. Its acceptance tasks' `docker compose down <service>` leaves the network behind.
- web-components, backlog:
  - A queued-message state in `sl-chat-thread`, which Mikoshi and the lab each build;
    `sl-composer`'s Send under the field at narrow widths; and perhaps a borderless text button
    for item actions, in web-foundation first.
  - An `input_image` part takes an optional width and height, so an image by URL reserves
    its height before it loads.
  - From `docs/lab.md`, "Known limits": `sl-artifact-viewer` offers a slot or a part for a host's
    controls, and it and `sl-pagination` keep the focus.
- ai-hosting · `docs/gateway.md`, "Frontier": note that the fallback to the agent row fails a request
  that carries images, since gpt-oss takes none, and one longer than the row's 131,072 tokens.
  gpt-5.2's own window isn't recorded there. Read, not observed.
