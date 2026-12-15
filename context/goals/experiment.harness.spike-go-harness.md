# goal · experiment.harness.spike-go-harness

- **State:** building
- **Task:** skills
- **Branch:** skills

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

## Task brief · experiment.harness.spike-go-harness · skills

**Problem**

The harness has no skills. A host can't give its agent instructions that load when needed, from its
own binary, a directory, or a network, with the scripts that come with them.

**Behaviors**

1. **Format.** A skill is an immediate child directory holding a `SKILL.md`, its frontmatter read by
   `go.yaml.in/yaml/v4`. One with no description, unreadable frontmatter, or an unsafe directory name
   is skipped and reported. A name unlike its directory, or a long description, is reported and
   loads, known by its directory. `allowed-tools` grants nothing.
2. **Sources.** A source lists its skills and opens one, each with the answer's context, so a host
   can list by user. There are adapters for an `fs.FS` and a directory.
3. **Names.** A skill is `source:skill`. The host names each source, under Agent Plugins' rule for
   names, which allows periods. An optional vendor shows only in configuration and the cache path.
   Two sources with one name fail construction. A bare name only one skill has becomes its full name
   before the policy.
4. **Catalog.** Each answer lists the sources again, at once and within a time limit, and gives the
   host instructions with each skill's name and description. Past 20,000 characters they count the
   rest, which `skill_list` shows. A source that fails is reported, and the model reads that it is
   unavailable. With no skills, nothing loaded, and no failed source, there are no instructions or
   tools.
5. **Loading.** `skill_load` takes a name. It returns the body without frontmatter, up to 20,000
   characters cut at a line, then the lines left, their headings with line numbers, and the call that
   reads on. It adds `compatibility`, the skill's directory, and a capped file list. No skill is
   refused for its size.
6. **Reading.** `skill_read` pages through any file of a loaded skill and never leaves its directory.
   It reads a copied skill at the loaded version, and a skill on disk as it is now.
7. **Policy.** The skill's full name is each call's key. `skill_load` declares confined and
   replay-safe, the other two read-only and replay-safe. Scripts run under the policy like any
   command.
8. **Pins.** A load is pinned with its skill and version. A later pin of that skill replaces it at the
   next compaction, on that branch alone. Loading an unchanged version returns a short note, unpinned.
   Pins stored before this task keep their meaning.
9. **The cache.** A skill not on disk is copied whole on its first load, never on listing, to
   `<vendor>/<source>/<skill>/<SHA-256>`, under the user's cache directory or where the host says. A
   copy is written under a temporary name, then renamed, with files starting `#!` executable. Each
   load checks it, and a damaged one is moved aside and fetched again. Only the user can write to the
   root. Copies unused for 30 days go. Skills on disk run in place.
10. **Versions.** A source may give each skill a version, the same for every user, that changes with
    any of its files. With one, a process that has read that version doesn't read it again. Without
    one, loading the skill, or checking a loaded one, reads it through.
11. **No copy.** When a copy can't be made, the skill still loads and reads from its source, and the
    model is told its scripts can't run.
12. **Reload.** On an answer's first model call, when a person's message has come since the last reply,
    each loaded skill that changed is loaded again after that message, saying it replaces the earlier
    one. An answer going on after a stop or a crash keeps its version. A skill the policy now denies
    isn't reloaded.
13. **A source that is down.** Loaded skills keep their text and copies. A new load tries the source
    again, then reports it unavailable. A skill that a working source no longer lists can't be loaded
    or read again, though its loaded text stays.
14. **A person's choice.** The host names a skill with a message. The message as typed, the load's
    call, and its output are stored in one append. An ask from the policy is skipped. A deny, an
    unknown name, or a source that is down is an error to the host, with nothing stored.
15. **The lab.** It ships one skill, `harness-lab:artifact-page`, on writing a page its viewer can
    show, with a shell script that lists the outside files a page loads. Its configuration names
    further directories and the cache. Loads show as any call does.

**Test seams**

- `agent.Run` and `Resume` over go-ai's scripted client and the memory and JSONL stores.
- The `skill` module's exported surface, with a test source that is slow, fails, and changes.
- The lab's service tests.

**Slices**

1. **Currency:** fnox 1.53.0, vite 8.4.4, seaweedfs 4.58. Done when the currency command exits 0, the
   check passes, and the acceptance suite passes by hand.
2. **Pins that replace** (8). Done when tests pass for a replaced pin across two checkpoints, a branch
   from between the two pins, a fork, an unpinned result, an untrusted tool, and a session stored
   before.
3. **Sources and the catalog** (1-4). Done when a scripted answer is sent the catalog, with tests for
   each fault, a slow and a failed source, and two users' listings.
4. **Loading and reading** (5-7, 11). Done when a scripted model loads a 113,000-character skill and
   reads past the cut, with tests for a path and a link that leave the skill.
5. **The cache** (9, 10). Done when the command tool runs an embedded skill's script from its copy,
   with tests for a damaged copy, two processes copying at once, a crash partway, and expiry.
6. **Reload and sources that are down** (12, 13). Done when tests pass for an edit between answers, an
   approval, a crash after a finished reply, a deny, and a source that fails and returns.
7. **A person's choice** (14). Done when tests pass for an ask, a deny, an unchanged skill, and a
   message queued during an answer.
8. **The lab** (15). Done when its service tests load the built-in skill and run its script under the
   lab's own permissions, with the cache in a test directory.
9. **A live run on `agent`**, by hand, five sessions each: choosing the right skill unprompted,
   running the embedded script, reading past the cut, following an edit, and keeping to a skill after
   a checkpoint. Done when results are recorded, misses included. None go to `frontier`.
10. **The docs.** A "Skills" page with its evidence, known limits, and guidance on concise skills that
    link further files; the architecture's open questions closed; and the capability map. Done when
    the check passes and the Pending edits are drafted.

**Out of scope**

- The lab's picker and trigger character (`skill-commands`).
- A real networked source, and approval for MCP skills (`mcp-extensions`).
- Searching skills, `$ARGUMENTS`, and unloading a skill.
- Trusting a project before its skills load (`agent-files`).

**Door**

Two-way: nothing is published.

## Progress

slices 10/10 committed · standards done · spec done, no gaps · editor —

- slice 2: the surface gains `session.Pin.Ahead`, a pin's place after its item in one append.
- slice 5: the surface gains `skill.Options.Report`, which tells the host why a copy failed mid-answer.
- slice 6: the surface gains `session.Item.Input`, which marks a person's input apart from what tasks
  and hooks add.

The approved surface:

`skill` is a nested module with two packages.

```go
// skill/frontmatter, shared later with agent-files
func Read(r *bufio.Reader, into any) (lines int, err error) // decodes the header, leaves r at the body

// skill
type Source interface {
    List(ctx context.Context) ([]Listed, error)            // the answer's context, so a host can list by user
    Open(ctx context.Context, name string) (fs.FS, error)  // one skill's files; reads stop with ctx
}
type Listed struct { Name string; Meta Meta; Version, Dir string; Err error } // Dir: its real path, if on disk
type Meta struct { Name, Description, License, Compatibility, AllowedTools string; Metadata map[string]string }
func FS(fsys fs.FS) Source                                 // an embedded tree, a database's rows
func Dir(path string) Source                               // a directory, run in place
type Named struct { Name, Vendor string; Source Source }
type Options struct { Cache string; ListWait, FetchWait time.Duration }
func New(program string, sources []Named, opts Options) (*Library, error) // one per host
func (l *Library) Answer(ctx context.Context, s *session.Session, p policy.Policy) (*Answer, error)
type Answer struct { Instructions string; Tools tool.Source; Hooks hook.Hooks; Reports []Report }
func (a *Answer) Choose(ctx context.Context, name string, m protocol.Message) (hook.Added, error)
type Report struct { Source, Skill string; Err error }     // a skipped skill, a fault, a source that is down
var ErrUnknown, ErrDenied, ErrUnavailable error            // what Choose's error matches

// existing packages
tool:    type Pin struct { Key, Version string }; Result.Pin *Pin   // replaces Facts.PinOutput
session: Pin gains Key, Version                                     // a later pin with the Key replaces it
         func Keyed(branch []Entry) map[string]Pin                  // the pin in force for each key
hook:    type Added struct { Items []protocol.Item; Usage []Usage; Pins []Pin }
         type Pin struct { Item int; Key, Version string }
         BeforeModel returns (Added, error)                         // media and the lab follow
agent:   Answer.Pins []hook.Pin                                     // pins among Answer.Input
```

The line-paging code moves from `toolkit` to the base module's `internal/`, and is not exported. The
host must list `Answer.Tools` under `Agent.Trusted`, or loads aren't pinned.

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
- skills: replaces the `compaction` entry. A load is pinned through `tool.Result.Pin`, whose key and
  version let a later pin replace it. Rejected: `Facts.PinOutput`, which pins every successful output,
  the "already loaded" note included.
- skills: names are `source:skill`, the source named by the host. The conventions are the program's
  name, `project`, `user`, or the configured name. Rejected: the nearer source winning a shared name,
  and the vendor in the name.
- skills: frontmatter is read by `go.yaml.in/yaml/v4`, in a package `agent-files` shares. Rejected: a
  parser of our own, and one the host passes in.
- skills: copied skills run from a cache keyed by content, and disk skills in place. Rejected: copies
  in scratch, and scripts from disk skills alone.
- skills: long skills are cut and paged. Rejected: refusing by size.
- skills: the policy's deny binds a person's chosen skill and a reload, and an ask doesn't. Rejected:
  not asking the policy.
- skills: a host with skills per user gives each user a cache, or restricts it, since commands can
  read a shared one.
- skills: for `skill-commands`, a person's message and its load are one append, through
  `Answer.Choose`.
- skills: Agent2Agent gets no task or goal.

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
- coordinator · backlog: a form to add rules (tool, effect, value) in the lab, like Mikoshi's Tool
  rules dialog.
- coordinator · roadmap/capstone-graduation.toml, `mikoshi-web-graduation`: `sl-call-decisions` is
  in web-components v0.6.0. `sl-chat-thread`'s per-item actions (v0.9.0) could replace its "Save as
  analysis" dialog (`sl-answer-saves`). A shared rules list waits until
  both `sl-tool-rules` agree on a shape.
- go-storage · `storagetest` never tests a key that prefixes another (`a`, `a/b`), as `storetest`
  here does. Its acceptance tasks' `docker compose down <service>` leaves the network behind.
- web-components, backlog:
  - A queued-message state in `sl-chat-thread`, which Mikoshi and the lab each build;
    `sl-composer`'s Send under the field at narrow widths; and perhaps a borderless text button
    for item actions, in web-foundation first.
  - An `input_image` part takes an optional width and height, so an image by URL reserves
    its height before it loads.
  - `sl-artifact-viewer` offers a slot or a part, so a host's controls can share its row
    (`docs/lab.md`, "Known limits").
  - `sl-pagination` keeps the focus when Next or Previous becomes disabled, and
    `sl-artifact-viewer` keeps it when it renders again while Stop scripts has it.
- ai-hosting · `docs/gateway.md`, "Frontier": note that the fallback to the agent row fails a request
  that carries images, since gpt-oss takes none, and one longer than the row's 131,072 tokens.
  gpt-5.2's own window isn't recorded there. Read, not observed.
- coordinator · roadmap/experiment.harness.spike-go-harness.toml, new task `artifact-types`,
  "Artifact types and a person's edits": types a host registers, each with its rules for creating,
  checking, and showing one, such as slides and whiteboards. A person's own edits save as versions; no
  listed version says what made it. Weighs shared live editing. Reference:
  https://claude.com/features/artifacts. Repos: this one and web-components.
- coordinator · the same file:
  - `artifacts`' summary becomes "Files that tools save in a session as named versions, shown in the
    lab, and all media's bytes in store blobs. Released web-components v0.12.0 and v0.13.0."
  - `compaction`'s summary becomes "Token counts, old tool outputs cleared, then summary checkpoints,
    pinned entries, usage by model, and the `BeforeCompact` hook. Released web-components v0.14.0."
  - `compaction-measurement`, from `docs/compaction.md`: tune the reserve and keep; weigh a retry of a
    real "too long" refusal; measure rows of numbers, what a summary loses, and image tokens on
    `frontier`; show live a pinned output over Chat Completions and one of several parallel calls.
  - `answer`: weigh exporting from `session` two rules that other packages repeat: which items are
    part of a reply (`compact`), and which outputs are cleared (`lab/chat`).
  - `subagents`, `answer`: a handoff's call ids start `handoff_`, it stores no `ToolStart`, and its
    outputs' `session.Item.Answers` is empty.
  - `lab-checkpoint`: begin from `docs/lab.md`, "Known limits". Walk "A context that outgrows its
    window" on the live `agent`. Fix a flake in `lab/client/test/browser/chat.test.ts`, "the composer's
    field keeps its height": a strict comparison of 50.109375 with 50.09375 fails about 1 run in 12. A
    provisional item must keep its id, or its playing clip stops.
- coordinator · the same file, approved in `skills`' rounds. `order`: `skills`, `skill-commands`,
  `artifact-types`, `background-tasks`, `lab-checkpoint`, `subagents`, `agent-files`, `access-policy`,
  `mcp`, `mcp-extensions`, `plugins`, then as now. New tasks:
  - `skill-commands`: a person runs a skill from the lab's composer, by a picker, on `skills`' call;
    skills for people only. Repos: this one and web-components, which releases.
  - `agent-files`: Markdown agent profiles into `subagents`' definitions, and `AGENTS.md`; trusting a
    project first. No standard defines a profile file.
  - `access-policy`: one access check, such as SpiceDB's, over all an agent reaches for its user:
    tools and their resources, skills, child agents, and MCP. Asked when offering and at each use, it
    only narrows rules. Rules and file permissions per user, and who approved.
  - `plugins`: Agent Plugins 1.0.0 loaded (manifest, `skills/`, `mcp.json`), and how we host our own.
    It skips a skill that breaks the format, where `skills` reports and loads it; its links may leave
    the skill.
  - `subagents`, `mcp`, `mcp-extensions`: begin from `docs/architecture.md`'s open questions, which
    hold what `skills`' rounds found.
