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

The harness has nowhere a person can drive it. Go tests and a printed walk-through prove every
layer so far, but nothing shows a streamed answer, asks a person to approve a call, or
continues a session a crash cut off. Each later task shows its feature in the lab, so its shell
comes first. Mikoshi, the closest prior art, built its approval element and a decided
call's outcome inside the app. The web stack moves an application's element into web-components
once a second application needs it: the lab.

**Behaviors**

1. web-components' `sl-chat-thread` shows an optional outcome label, such as "Ran", "Denied", or
   "Refused", on a function call's output line. An output without one shows as it does now.
2. web-components gains `sl-call-decisions`, generalized from Mikoshi's. For each call waiting on
   a decision it shows:
   - the tool, an optional owner label, an optional summary, and the arguments, formatted;
   - Allow once, Always allow, and Deny with an optional note. Always allow shows only when the
     host gives an "always" label.

   It counts the calls that have a choice and offers Send only when every call has one. It holds
   no choices: it emits `choose` and `decide`. It is finished
   at 390px, light and dark, in every profile, with a specimen page.
3. web-components v0.6.0 is released with both additions and its pins at their latest, before
   the lab takes it.
4. `harness-lab` is a Go service in the spike's nested `lab` module, written by
   `webappgen new service-app`.
   - Its service scaffolding folds into the spike's own check and currency, and its pins are at
     their latest.
   - It binds loopback, refuses cross-origin writes, restricts its own stored data, and serves
     its client from the binary.
5. The spike's check builds and checks the client, its browser tier included, before the Go
   gates. Currency reports the client's pins too.
6. The page lists the person's sessions, newest first. Each row shows the first message cut to
   one line, the session's state (running, waiting, unfinished, or done), and its last activity.
   New session starts a session. At 1280px the list sits beside the thread; at 390px it is a
   modal drawer. The Sessions header button counts the sessions waiting on a person.
7. The thread shows the session's items in `sl-chat-thread`, verbose, with calls and outputs
   folded.
   - Streamed text shows as Streaming until the reply's `Appended`.
   - A discarded repeat is removed, and a cancelled reply shows as Incomplete.
   - The thread follows new content only while the reader is at its end, or right after they
     send.
8. Every session's events reach the page on one server-sent event stream of CloudEvents, read
   through web-app-sdk's `sseSequence`. A reload mid-answer resumes from its cursor with no gap,
   the streamed text so far included. After a server restart the cursor is refused, and the page
   rereads the sessions and reconnects.
9. An answer outlives its request; only Stop, Escape while no dialog is open, or a shutdown
   cancels it. A session a crash cut off shows Continue in place of approvals, and the composer
   stays disabled until it continues.
10. The composer follows the app's keys:
    - Enter sends, Shift+Enter adds a newline, and a key pressed during input-method composition
      does nothing. The placeholder names the keys.
    - A message sent while an answer runs waits in a strip above the composer, then joins the
      answer at its next model call.
    - A failed answer or a refused send shows its problem above the composer, and the text goes
      back into the field.
11. A Model select and a network toggle sit at the end of the session toolbar.
    - The Model select lists the aliases in the lab's configuration.
    - The network toggle is off on each load and in each new session.
    - Neither can be changed while an answer runs, and each applies only to the next answer.
    - The status line names the model answering, and marks an answer that has the network on.
12. Each answer gets the full toolkit, with the network on or off as the toggle says, in scratch
    under the program name. A lab rule asks before every `run_command`.
13. Calls waiting on a person show in `sl-call-decisions` at the end of the thread.
    - A command shows its `description` argument as the summary, with the command below it, and
      a network marker when the answer has the network.
    - Always allow stores the policy's rule.
    - Once decided, each call's output line carries the outcome the host works out: ran, refused,
      or denied.
14. One status line, its height reserved, shows the answer's state at its start and an empty
    usage slot at its end. Each state change is announced through one polite live region, and
    there are no toasts.
15. Nothing scrolls sideways at 390px, and the page itself never scrolls: the list and the
    thread each scroll in their own region.
16. The lab section of the architecture page names `new service-app` and the alias list in the
    lab's configuration, and places the Agent select for sub-agents at the toolbar's start. The
    spike's standards gain Mikoshi's design lines.

**Test seams**
- web-components' browser tier, on the two elements and their specimens.
- The lab's HTTP API, through Go tests whose answers come from a stand-in model.
- The client's browser tier, behind the shell `NewClient` renders, with a fixture API.
- The screenshot review at 1280px and 390px, light and dark, with overflowing fixtures: forty
  sessions, a first message over 200 characters, a long command and description, a 300-line
  output, and several waiting calls.
- A live demo walk on `agent`, run by hand against a running lab.

**Slices**
1. web-components' pins at their latest.
2. The outcome label on a call's output.
3. `sl-call-decisions`, its specimen, and the 0.6.0 changelog.
   - **Checkpoint:** the standards review, the spec review against behaviors 1–3, and the editor
     run on web-components, then a checkpoint brief with captures.
   - The architect's confirmation authorizes publishing, CI, the merge, and v0.6.0 by
     web-components' own release process, all before slice 4.
4. The lab service, written and folded in, with its pins at their latest, web-components at
   v0.6.0, and the check running the client.
5. Sessions, the event stream, and the thread, with reload and Continue.
6. The composer, the queued strip, Stop, the Model select, and the network toggle.
7. The toolkit, the ask rule, approvals, and outcomes.
8. The screenshot review, the live walk, the architecture page, and the standards.

**Out of scope**
- Branching, forking, deleting, and listing or revoking "always" rules: `lab-sessions`.
- Sub-agent navigation beyond recording where it goes: `subagents`.
- A queued state inside `sl-chat-thread`, and Mikoshi adopting the shared element.
- Store backends beyond JSONL, usage figures, and `frontier` in the live walk.

**Door**

The lab is two-way. The web-components release is one-way: a pushed tag reaches outside consumers.

**Release**

web-components `v0.6.0`, at the checkpoint after slice 3. It is an annotated tag on a pack commit
whose one parent is main's merge commit, after which the release workflow is dispatched by hand
with the tag. The final SHIP counts it as released and tags nothing.

## Progress

slices 8/8 committed · checkpoint (web-components v0.6.0): standards ✓ (9cd0ebd, 65fbc7c), spec ✓ no gaps, editor ✓ (e84f7e3), accepted; #14 merged (06ecd1f), v0.6.0 released · standards ✓ (3b7e3ed, 3f6e676, 8320f2c, bd1b588) · spec: 4 gaps; the walk's frontier step and its Ctrl-C step fixed (6ba8880); sideways scroll in thread code blocks with the architect; the live walk waits for the workstations · editor running
- plan, round 2: the web-components work runs in this task, with a checkpoint release of v0.6.0 before the lab's slices; no separate task.
- plan, round 3: this `start` session added web-components to the goal's `repos` in coordinator pull request #277, before BUILD; the checkpoint runs the reviews and the editor on web-components, then a checkpoint brief, before its release.
- decided, slice 2: a label too long for the room beside the call id takes its own row at 390px, cut with an ellipsis; the lab's short labels (ran, refused, denied) add no row at any width.
- checkpoint: the architect accepted the checkpoint brief, authorizing web-components' publish, merge, and v0.6.0.
- checkpoint: CI failed once on a width test tight to local fonts; fixed in the test (f82101c), not the CSS. v0.6.0 is released (pack commit 7e70c29, release workflow green); the final SHIP tags nothing.
- decided, slice 4: env prefix `LAB_`; only loopback IP literals bind (`localhost` refused); `datadir` restricts the top data directory to 0700; no root serve or dev task; cross-origin writes refused by the standard library's `http.CrossOriginProtection`; root golangci-lint 2.16.0 and toolkit's x/sys v0.51.0 bumped so currency exits 0.
- decided, slice 5: events `lab.session.updated`, `lab.reply.streamed|discarded|incomplete`, `lab.items.appended`; cursors `<epoch>.<n>` over a 4096-event ring, a read's cursor before any streaming reply's first delta; New session creates on first send; the open session in `?session=`; failure text kept in memory only; EventStream's per-write deadline stands in for clearing the server's write timeout; slice 4's lint-references failure fixed (2b65668).
- decided, slice 6: a send mid-answer is held and handed to `Answer.Before`; held messages start the next answer when it ends normally, else return to the composer as `unsent` (in memory); Stop and Escape cancel, Escape registered with the foundation's keys; Continue runs on the first alias, network off; the toggle resets on every session opened; placeholder `↵ sends · ⇧↵ newline` at 390px; Model select 14ch. A hung test run was the mutation loop's filter matching no test, which left its browser open; stopped with the architect's approval.
- decided, slice 7: outcome from the branch alone (Ran: a ToolStart; Denied: agent.Resume's denial output; Refused: any other output with no ToolStart); a call the toolkit's permissions refuse ran, so it shows Ran with its error; Always stored in the session's scope; the network marker rides the card's `owner` label; after a restart a waiting session resumes on the first alias, network off; the other-sessions announcement is an out-of-sight span in the one status region; the session space is `~/agent/harness-lab/<session>`, the app tests set HOME to a temp dir.

## Decisions

- setup: built on Mikoshi's `sdk/agent` (capstone-mikoshi `5d2e275`), copied and restructured; rejected ADK-Go, eino, langchaingo, and Genkit, each its own model client.
- requests: `tools` keeps sending a tool result made only of text as one string when it adds image parts, since vLLM's Responses refuses a list; turns keep their parts.
- sessions: a fork copies its path; rejected a reference to the parent, whose deletion would then be refused, delete the fork, or break it. Both sessions name the same blob keys, so `artifacts` must not delete a blob a fork still names.
- sessions, durability: a fork marks the entries it copies, the usage and each `Begin` and `End` included; `compaction`'s totals, and whatever counts a session's answers, skip them.
- durability: left for `answer`, names the library's surface should tell apart: the state `session.Waiting`, the method `Session.Waiting`, and the event `agent.Waiting`; the function `session.Unanswered` and the method `Session.Unanswered`.
- durability: `session.Child` names its call by call id, and `tool.Call` doesn't carry the entry id, which `subagents` settles; whatever else a later task stores about a call names it by entry id.
- durability: rejected DBOS and Temporal, which bring their own database or service.
- durability: rejected storing partial replies, so `lab-shell` shows streamed events as provisional until the reply's `Appended`.
- toolkit: `toolkit-measurement` stays within the `frontier` ledger the live tiers share, at 76 of its 100 requests after `toolkit`.
- toolkit: vLLM 0.34.0's Responses stream sometimes gives a reply go-ai v0.7.0 refuses ("output 1 wasn't added"); `agent` doesn't repeat it, and the toolkit's live tier counts it without failing.
- subagents: proposed, a child starts with its parent's permissions and can only narrow them.
- lab-shell: `lab` takes the harness through `go.work`, without the tidy gate; `STANDARDS.md` records the exception.
- lab-shell: an answer outlives its request, and only Stop or a shutdown cancels it; after a crash the lab waits for Continue; the alias is chosen per answer and listed in the lab's configuration.
- lab-shell: the host works out whether a call ran, was refused, or was denied; nothing new is stored.
- lab-shell: the lab's program name is `harness-lab`. It restricts its own stored data, binds loopback, and refuses cross-origin writes.
- lab-shell: round 1's layout stands: a session list beside the thread at 1280px and in a drawer at 390px, approvals inline, and Continue in their place for an unfinished session.
- lab-shell: the lab's service scaffolding folds into the spike's check and currency; the client keeps its own pins.
- lab-shell: one page-level stream of CloudEvents for every session, resumed by cursor from an in-process buffer; after a restart the cursor is refused and the page rereads. Rejected: a stream per session, and Mikoshi's stream on the POST response.
- lab-shell: a message sent mid-answer joins at the next model call through `Answer.Before`. Rejected: Mikoshi's two kinds of send, and blocking sends.
- lab-shell: the network is a toggle per answer, beside Model at the toolbar's end; nothing records which answers had it. Rejected: a choice per session, and one lab-wide setting.
- lab-shell: the lab asks before every `run_command`, and shows its `description`.
- lab-shell: `sl-call-decisions` and the outcome label moved to web-components v0.6.0. Rejected: copies local to the lab, and a queued state in `sl-chat-thread` for now.
- lab-shell: sub-agent navigation is Mikoshi's Agent select at the toolbar's start, with children indented by depth, built by `subagents`. Rejected: breadcrumbs, and children nested in the session list.
- lab-shell: the live walk runs on `agent` only.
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
- coordinator · roadmap/experiment.harness.spike-go-harness.toml, `lab-shell`: add that the lab shows the person approving a `run_command` call the call's `description` argument, which the model writes for them.
- coordinator · roadmap/experiment.harness.spike-go-harness.toml: add task `sandbox-seam`, ordered after `lab-shell`: export the command sandbox as a `toolkit.Sandbox` interface the host chooses at `toolkit.New`, move the Linux implementation into a package of its own, and make its escape tests a `sandboxtest` suite every implementation passes; design the interface with a second platform, such as macOS's Seatbelt, in view.
- claude-plugins · marathon (retro candidate): a spike's `repos` may take a lower-level library a task changes (manifest.md says the spike's own repository only); also BUILD has no step for a checkpoint release of a lower layer partway through a task; `releasing.md` step 3 tags the merge commit, where Web Elemental packages tag a pack commit; and no route lets a `start` session add to a goal's `repos` before BUILD (`lab-shell` did it in coordinator #277).
- capstone-mikoshi · web client: adopt web-components v0.6.0's `sl-call-decisions` and the outcome label in place of its local `call-decisions` and the decision UI in `pending-calls`; map its sub-agent call ids to the owner label and `start_subagent`'s target to the always label.
- coordinator · roadmap/capstone-graduation.toml, `mikoshi-web-graduation`: `sl-call-decisions` moved to web-components v0.6.0 in spike-go-harness's `lab-shell`; Mikoshi's adoption is its own edit.
- web-components (backlog): a queued-message state in `sl-chat-thread`, which Mikoshi and the lab both build outside the thread.
