# goal · experiment.harness.spike-go-harness

- **State:** building
- **Task:** design
- **Branch:** design

## Tasks

1. [ ] design
2. [ ] foundation
3. [ ] requests
4. [ ] sessions
5. [ ] durability
6. [ ] lab-shell
7. [ ] session-blob
8. [ ] session-postgres
9. [ ] session-measurement
10. [ ] hooks
11. [ ] tools
12. [ ] artifacts
13. [ ] compaction
14. [ ] skills
15. [ ] background-tasks
16. [ ] subagents
17. [ ] mcp
18. [ ] mcp-extensions
19. [ ] toolkit
20. [ ] compaction-measurement
21. [ ] answer

## Task brief · design

**Problem**

Each layer's task designs its package's API with the architect, starting from
`docs/architecture.md`, which doesn't exist yet. Without it, each later task would re-decide what a
layer owns, stores, and meets. Seven plan rounds settled the design; this task writes it down: `docs/architecture.md`, a section per layer, and
`docs/harness-kinds.md`, which places the embedded harness among harness kinds. No code.

**Behaviors**

1. `docs/architecture.md` opens with the constraints that bind every layer:
   - The base module imports only the standard library and go-ai. `blob`, `postgres`, `mcp`,
     `toolkit`, and `lab` are nested modules above it.
   - The task that builds a layer sets its imports and depguard fence, and updates the layer's
     section.
   - Hooks never get past policy.
   - When a task needs a change in a lower-level library, it makes the change itself: the library
     joins the task's repositories, and the task releases it.
   - Process isolation belongs to the environment (the container), not to the harness.
2. Every layer section follows one template, in this order: responsibility; imports ("set by
   <task>" until that task sets them); concepts and interfaces; Mikoshi origin; evidence item and
   task; open questions. No section gives exported signatures.
3. `store` is the one storage feature every layer plugs into.
   - **Streams:** append-only and named with slash-separated paths. An append names the position
     it expects and fails on a conflict. A read starts after a cursor. Streams can be listed by
     prefix, and a whole stream can be deleted.
   - **Blobs:** immutable; put, read, and deleted by key.
   - **Records:** each carries a kind and a schema version. The layer that owns a record upgrades
     older versions on read, and stored data is never rewritten.
   - **Backends:**
     - memory and JSONL: both streams and blobs
     - `postgres`: streams, with its own migration set
     - `blob`: blobs
   - One conformance suite covers every backend.
4. `tool`:
   - What a tool declares: read-only, destructive, replay-safe, and confined to scratch. Facts from
     an untrusted source are hints only.
   - Each result is made of content parts.
   - Tool sources.
   - Each call carries its id and the session's scratch directory.
5. `policy`:
   - Mikoshi's decision order: deny, then the more specific rule, then ask over allow.
   - A call no rule matches defaults from the tool's facts: allowed when read-only or confined to
     scratch, asked otherwise.
   - Rules live in a store stream; a rule is added or revoked by appending a record.
   - An "always" approval writes an allow rule on the tool's permission key and the call's value of
     it, or on the whole tool.
6. `task`:
   - A background task lasts one answer.
   - Its items are delivered at the next model call.
   - Tasks run under a limit, and the caller can wake the loop.
   - Whatever must outlive the answer is recorded in the session.
7. `agent`:
   - The turn cycle, and one typed event stream as the host's only view of an answer. Interception
     belongs to `hook`.
   - Request-control defaults, and the per-call forcing rule, skipped when the model refuses
     forcing.
   - Bounded retry, and a parse error answered with a corrected request, never a blind resend.
   - Durability: commit before emit, resume after a crash, replay safety, and a restart limit.
   - Usage per answer and per session.
   - Scratch: the agent creates it under a root the host sets, and recreates it on resume.
   - Agents run recursively. A child agent has a definition and is started, relayed to, and
     stopped, under a running limit. A paused child's approvals surface through its parent.
8. `session`:
   - Item-level entries, each with an id and a parent; a turn's entries are appended atomically.
   - A branch is an entry with an earlier parent. A fork is a new session that names a parent
     session and an entry. A child is a fork that starts empty and names the call that started it.
   - Paused children and held results are kept as records.
   - The model's context is rebuilt by walking up from the current leaf.
   - Deleting a session deletes its children and their scratch directories with it.
9. `compact`:
   - Token accounting from reported usage and `Tokenize`.
   - Layered compaction recorded in the tree: entries that clear old tool outputs, then summary
     checkpoints that name the first entry kept and list the scratch files.
   - Pinned entries.
   - Compaction never removes scratch.
10. `hook`, `skill`, and `artifact`:
    - `hook`: lifecycle points, observers and interceptors, and request adjustment, never past
      policy.
    - `skill`: the Agent Skills format read from an `fs.FS`, its catalog, and the load tool.
    - `artifact`: references carried as content parts, the artifact event, and storage in store
      blobs. A durable result from scratch becomes an artifact.
11. The nested modules:
    - `mcp`: built on go-sdk. Annotations map to declared facts, as hints. The extension seam, with
      Tasks polyfilled. MCP Apps, sampling, and roots are left out.
    - `toolkit`: the standard tools, including the tools that use scratch, and a command tool that
      runs in scratch with a host-set environment allowlist and still asks.
    - `blob` and `postgres`: store backends.
    - `lab`.
12. Scratch reads the same everywhere it appears:
    - a temporary directory for each session, separate from host files, opened through `os.Root`
    - disposable
    - removed when its session is deleted or by the host's idle sweep, never at compaction or at
      the end of an answer

    Whether a child agent shares its parent's scratch is an open question.
13. Every section ends with the open questions its task settles. They include:
    - JSONL with a torn last line, or with more than one process writing
    - artifact garbage collection
    - `Tokenize` where vLLM's route is missing
    - the order of hooks
    - precedence among skill sources
    - how far MCP annotations can be trusted
14. `docs/harness-kinds.md` sets the embedded harness and Pi Durable against Pi, Hermes, Codex, and
    Claude Code on who owns the process, storage, configuration, tools, and UI.
    - It measures nothing; measured comparison is `harness-conformance`'s.
    - Each claim cites a published source and the date it was read, and a claim with no source is
      marked unverified.
15. The README's evidence items 1 and 2 link to the two docs. Its capability map adds `store`,
    drops `subagent`, moves the artifact store into `store`, and lists `blob` and `postgres` as
    store backends.
16. The repository's check passes, including the relative links in `docs/`.

**Test seams**
- The spike's two docs and its README, read against behaviors 1–15.
- The repository's check, for behavior 16.

**Slices**
1. The frame and `store`: the constraints, the template, the `store` section, and the scratch rules
   (behaviors 1–3 and 12).
2. The `foundation` layers: `tool`, `policy`, `task`, and `agent` (behaviors 4–7).
3. `session` and `compact` (behaviors 8 and 9).
4. `hook`, `skill`, `artifact`, and the nested modules, with each section's open questions checked
   (behaviors 10, 11, and 13).
5. `docs/harness-kinds.md`, from cited published sources (behavior 14).
6. The README's evidence links and capability map (behaviors 15 and 16).

**Out of scope**

Code, signatures, depguard configuration; measured comparison (`harness-conformance`); the
library's name and surface (`answer`); other repositories' changes (Pending edits).

**Door**

Two-way. The task writes docs only and releases nothing.

## Progress

slices 0/6 committed · standards — · spec — · editor —

## Decisions

- setup: built on Mikoshi's `sdk/agent` (capstone-mikoshi `5d2e275`), copied and restructured; rejected ADK-Go, eino, langchaingo, and Genkit, each its own model client.
- setup: sessions are the harness's, streams in the one `store`; go-ai stays stateless.
- setup: a package per layer in a base module on the standard library and go-ai alone; `blob`, `postgres`, `mcp`, `toolkit`, and `lab` are nested modules, `blob` and `postgres` store backends.
- setup: MCP on modelcontextprotocol/go-sdk in the `mcp` module, with an extension seam that polyfills Tasks; MCP Apps, sampling, and roots left out.
- setup: no measured comparison with application harnesses here; that is the `harness-conformance` backlog goal.
- setup: each package's API is designed with the architect in its task's plan rounds, from `docs/architecture.md`.
- design: each layer's imports and depguard fence are set by the task that builds it, which updates its section of `docs/architecture.md`.
- design: a lower-level library change a task needs joins that task's repos with a Release line, for any library finding during the goal.
- design: no `subagent` package; `agent` is recursive: child sessions, definition, start, relay, stop, a limit, nested approvals.
- design: tools declare facts (read-only, destructive, replay-safe, confined to scratch); policy owns every effect; untrusted facts are hints.
- design: a tool result is content parts.
- design: one typed event stream is the host's view of an answer; interception is `hook`'s.
- design: durability, request-control defaults, and the per-call forcing rule live in `agent`.
- design: a background task never outlives its answer; what must outlive it is a session record.
- design: policy keeps Mikoshi's order; the no-rule default allows read-only and scratch-confined calls, asks otherwise.
- design: rules are a store stream, revoked by an appended record; "always" writes an allow rule on the permission key and value.
- design: one `store`: append-only named streams (expected position, cursor read, list by prefix, delete) and immutable blobs; `foundation` builds no store seam; `sessions` builds it.
- design: records carry kind and schema version, upgraded on read by their layer; stored data is never rewritten.
- design: session entries are item-level with id and parent, a turn appended atomically; compaction is entries in the tree.
- design: a child agent's session is its own session naming its parent session and call; fork and branch differ.
- design: artifacts live in store blobs; `artifact` keeps references and the event.
- design: retention policy is the host's; the harness ships none.
- design: scratch is a per-session temp directory under a host-set root through `os.Root`, writes there need no approval, removed only with its session or by the host's idle sweep.
- design: process isolation is the environment's; the command tool runs in scratch with a host-set environment allowlist and still asks.

## Pending edits

- coordinator · roadmap/experiment.harness.spike-go-harness.toml: `subagents` summary → child agents in `agent` (definitions, start, relay, stop, a running limit, a paused child's approvals through its parent).
- coordinator · same file: `sessions` summary → the `store` (streams and blobs, versioned records, conformance suite, memory and JSONL backends), sessions and policy rules on it.
- coordinator · same file: rename `session-blob`, `session-postgres`, `session-measurement` to `store-blob` (blobs on go-storage), `store-postgres` (streams on go-database, own migration set), `store-measurement` (JSONL and PostgreSQL streams compared); `order` and this record's Tasks change together.
- coordinator · same file, goal summary, and docs/ai-strategy.md:296-297: "one store of append-only streams and blobs" for the entry tree over four stores; "recursive child agents" for sub-agents.
- retro · marathon: a spike's `repos` may take a lower-level library a task changes (manifest.md says the spike's own repository only).
