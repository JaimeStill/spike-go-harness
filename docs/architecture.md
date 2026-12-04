# Architecture

The harness is an agent harness embedded in any Go binary, on go-ai as its model interface. Its
host program configures it, and its environment constrains it: the harness reaches the tools, MCP
servers, and skills that the program and its container let it reach. It is a library the host
opens over its own storage, not an application of its own.

This page is the starting point for each layer's design. The task that builds a layer designs its
API with the architect in its plan rounds, from the layer's section here, and updates the section
when it settles what the section leaves open.

## The frame

### Constraints

These bind every layer.

- The base module imports only the standard library and go-ai. `blob`, `postgres`, `mcp`,
  `toolkit`, and `lab` are nested modules above it.
- The task that builds a layer sets its imports and depguard fence, and updates the layer's
  section.
- Hooks never get past policy.
- When a task needs a change in a lower-level library, it makes the change itself: the library
  joins the task's repositories, and the task releases it. The harness takes published versions
  only, never a `replace`.
- Process isolation belongs to the environment (the container), not to the harness.

### Package map

The base module:

- [`store`](#store): append-only named streams and immutable blobs, the one storage every layer
  plugs into.
- `tool`: what a tool declares, its sources, its content-part results, and the call it receives.
- `policy`: allow, deny, and ask, with rules kept in a store stream.
- `task`: background tasks that last one answer.
- `agent`: the turn cycle, the event stream, request controls, failure handling, durability,
  usage, scratch, and child agents.
- `session`: the item-level entry tree, its branches and forks, rebuilt into the model's context.
- `compact`: token accounting and layered compaction recorded in the tree.
- `hook`: lifecycle points, observers and interceptors, never past policy.
- `skill`: the Agent Skills format, its catalog, and the load tool.
- `artifact`: references carried as content parts, the artifact event, storage in store blobs.

The nested modules:

- `blob`: store blobs on go-storage.
- `postgres`: store streams on go-database.
- `mcp`: the MCP client and its extension seam, on modelcontextprotocol/go-sdk.
- `toolkit`: the standard tools.
- `lab`: the web client that exercises every feature.

There is no `subagent` package: `agent` is recursive, and a child agent is an agent.

A package per layer is a deliberate choice. go-elemental's topology principle splits a package
"by growth or by dependency weight, never by topic alone"
(architecture `standards/go-elemental/principles/topology-and-naming.md`). Here each layer is
designed and fenced by its own task, so each gets its own package and its own import fence.

### Section template

Every layer section follows this template, in this order:

1. **Responsibility:** what the layer owns.
2. **Imports:** "set by `<task>`" until the task that builds the layer sets them.
3. **Concepts and interfaces:** what the layer holds and meets, in prose. No section gives
   exported Go signatures; the layer's task designs those.
4. **Mikoshi origin:** what the layer takes from Mikoshi's `sdk/agent` (capstone-mikoshi
   `5d2e275`) or its app, and what it replaces.
5. **Evidence and task:** the evidence item in [the README](../context/README.md) and the task
   that builds the layer.
6. **Open questions:** what the layer's task settles.

### Scratch

Each session has a scratch directory: a temporary directory created by `agent` under a root the
host sets, the OS temporary directory by default. It is separate from the host's files and opened
through Go's `os.Root`, so no path escapes it.

- **Writes:** a write confined to scratch needs no approval. A tool declares the fact "confined to
  scratch", and policy's default allows a call that has it.
- **Lifetime:** scratch is disposable. It is removed when its session is deleted or by the host's
  idle sweep, never at compaction or at the end of an answer. Resuming a session recreates its
  scratch if it is missing.
- **Durable results:** a result that must outlive scratch becomes an artifact.

The model is Claude Code's per-session scratchpad.

Open question: whether a child agent shares its parent's scratch.

## store

### Responsibility

`store` is the one storage feature every layer plugs into: append-only named streams for records,
and immutable blobs.

### Imports

Set by `sessions`. `foundation` builds no store seam.

### Concepts and interfaces

**Streams.** A stream is append-only and named by a slash-separated path, such as
`sessions/<id>` or `rules/<scope>`.

- An append names the position it expects, and fails with a conflict error when the stream is
  elsewhere. The position is the same value as the read cursor.
- A read starts after a cursor.
- Streams can be listed by prefix.
- A whole stream can be deleted. Records in a stream are never deleted or rewritten.

**Blobs.** A blob is immutable: it is put, read, and deleted by key.

**Records.** Each record carries a kind and a schema version. The layer that owns a record kind
upgrades older versions on read; stored data is never rewritten. A backend's physical layout is
generic (stream, position, kind, version, payload), and changes only through that backend
module's own migration set.

**Backends.**

- memory and JSONL implement streams and blobs; JSONL keeps blobs in a filesystem beside it.
- `postgres` implements streams, with its own migration set. go-database's rule applies: a library
  that ships its own migration set owns it, and the consumer declares it beneath its own
  (go-database `bc057e3` `README.md`).
- `blob` implements blobs on go-storage. go-storage has no append and no conditional write, so it
  can't host streams.

A host may pair backends, such as `postgres` streams with `blob` blobs.

**Conformance.** One conformance suite covers every backend, including reading old record
versions and the append conflict.

**Retention.** Retention policy is the host's; the harness ships none. It gives delete.

**Who stores what.**

- `session`: each session is a stream of its entries.
- `policy`: rules are streams; a rule is added or revoked by appending a record.
- `agent`: paused children and held results are session records.
- `artifact`: artifacts are blobs.

### Mikoshi origin

Mikoshi's `sdk/agent` `Store`, whose `Items` reads a session's items and whose `Append` adds a
whole turn (capstone-mikoshi `5d2e275` `sdk/agent/agent.go:161-167`), is replaced. Mikoshi's app
keeps one writer per session with a lease and a row lock (`domain/chat/doc.go:17-23`, `50-60`);
the expected position on an append covers that, and a host may still add a lease.

### Evidence and task

Evidence item 6 (sessions). Built by `sessions`; its backends by `session-blob` and
`session-postgres`, measured in `session-measurement`. Renaming those three to `store-blob`,
`store-postgres`, and `store-measurement` is pending in the coordinator's roadmap.

### Open questions

- JSONL with a torn last line. spike-harness-driver found that a torn last line in its file store
  blocks the session's resume (spike-harness-driver `8310e71` `docs/findings.md`).
- JSONL with more than one process writing.
- Whether a read is bounded by a page size.
