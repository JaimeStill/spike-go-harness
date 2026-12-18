# spike-go-harness

## Question

What architecture gives an agent harness that embeds in any Go binary, on go-ai as its model
interface, configured by its host program and constrained by its environment: the tools, MCP
servers, and skills the program and its container let it reach?

Like Pi Durable, it is a library a host opens over its own storage, not an application harness such
as Pi, Hermes, Codex, or Claude Code. It starts from Mikoshi's `sdk/agent` (capstone-mikoshi
`5d2e275`) and is built a package per layer, each exercised in a web lab against Torii's `agent` and
`frontier` aliases.

## The decision it changes

The harness library beside go-ai, `go-harness` or `go-agent`: its name and its surface. go-ai
stays the stateless model client. The goal it serves is `experiment.harness`'s intake in the
standards-lab roadmap, and the strategy behind it is `docs/ai-strategy.md` in
[standards-lab/org](https://github.com/standards-lab/org). Its sub-goal is
`experiment.harness.spike-go-harness`.

A working spike is evidence: `experiment.harness`'s intake decides what the workspace takes
from it.

## The evidence

Each item's result has a page under `docs/`, linked here.

1. The architecture: a section per layer of the package map, designed with the architect
   ([architecture](../docs/architecture.md)).
2. The embedded harness against application harnesses, Pi Durable beside it
   ([harness kinds](../docs/harness-kinds.md)).
3. The loop: Mikoshi's `sdk/agent` restructured into the layers, its tests green
   ([the loop](../docs/loop.md)).
4. Request controls: forcing the call, reasoning sent back, max output tokens, parallel calls
   ([requests](../docs/requests.md#request-controls)).
5. Failure handling: bounded retry, and a parse-error 500 answered with a corrected request,
   never a blind resend ([requests](../docs/requests.md#failure-handling)).
6. Sessions: an append-only entry tree on the `store`'s streams, through memory, JSONL, and
   PostgreSQL backends, and a blob backend on go-storage ([sessions](../docs/sessions.md)), and the
   two stream backends measured against each other
   ([store measurement](../docs/store-measurement.md)).
7. Durability: commit before emit, resume after a crash, replay safety, a rerun limit
   ([durability](../docs/durability.md)).
8. Compaction: layered, measured in long sessions, refined until it shows no degradation
   ([compaction](../docs/compaction.md)).
9. Tools: definition, sources given to an agent at construction, and content-part results
   ([images](../docs/images.md)).
10. The standard toolset: file tools and a command tool under one set of permissions, the command
    held by the kernel ([toolkit](../docs/toolkit.md)).
11. Skills ([skills](../docs/skills.md)).
12. MCP: tools, resources, prompts, elicitation, Skills over MCP, and an extension seam that
    polyfills Tasks.
13. Hooks across the lifecycle, never past policy ([hooks](../docs/hooks.md)).
14. Policy and approvals.
15. Images in and out, an explicit signal when a model takes none ([images](../docs/images.md)),
    and media handed to a model that takes it ([media](../docs/media.md)).
16. Sub-agents.
17. Background tasks.
18. Artifacts: files saved in a session, by types a host registers, and a person's edits
    ([artifacts](../docs/artifacts.md)).
19. Usage per answer and per session ([compaction](../docs/compaction.md#usage)).
20. The lab's web client ([lab](../docs/lab.md)).
21. The library recommendation.

## The answer

## Capability map

- **store** (built): append-only named streams and immutable blobs, versioned records, its
  conformance suite, memory and JSONL backends ([store/doc.go](../store/doc.go))
- **tool** (built): tool definition, declared facts, sources, text and image results, artifacts, a
  result's pin, the call's id and run key, scratch, collecting a cut-off run's result
  ([tool/doc.go](../tool/doc.go))
- **policy** (built): allow, deny, and ask, from the host's rules, in code or in store streams, and a
  tool's declared facts; the rule an "always" approval adds ([policy/doc.go](../policy/doc.go))
- **session** (built): the entry tree on the store, branching, forking, child sessions, unfinished
  answers and their open calls, the numbering of images, clips, and artifact versions, their bytes in
  blobs, who saved each version, usage, compaction, keyed pins, deletion, scratch and blobs under
  `~/agent` by default ([session/doc.go](../session/doc.go)). Paused children and held
  results are planned.
- **skill** (built): Agent Skills from the host's sources, a nested module: the catalog, who may run
  each skill, a person's choice of one, the load and read tools, reloads, and the script cache
  ([skill/doc.go](../skill/doc.go))
- **compact** (built): the token estimate, what to clear or summarize, and usage totals
  ([compact/doc.go](../compact/doc.go))
- **hook** (built): interceptors that add items and change the request before each model call, skip or
  supply a compaction, and rewrite a call's arguments before policy's check and its output before it
  is stored ([hook/doc.go](../hook/doc.go)). The points around a child agent are planned.
- **task** (built): background tasks that last one answer, and cleanups that run as it ends
  ([task/doc.go](../task/doc.go)). Records that outlive the answer are planned.
- **agent** (built): the turn cycle, the event stream, storing each step in a session, resuming,
  continuing after a crash, collecting a cut-off call's result, limited reruns of replay-safe calls,
  waiting on background tasks, request controls, `Images` and `Audio` with the `MediaWithheld`
  signal, storing a tool's artifacts and pins, the final tool, failure handling, compaction, usage,
  and hooks ([agent/doc.go](../agent/doc.go)). Recursive child agents are planned.
- **artifact** (built): the types of artifact a host registers, each with a check and a way to show
  it, those of web pages and SVG, and saving a person's edit or copy
  ([artifact/doc.go](../artifact/doc.go))
- **blob** (built): the store's blob backend over any go-storage client, a nested module
  ([blob/doc.go](../blob/doc.go))
- **postgres** (built): the store's stream backend in PostgreSQL, over the host's pool, a nested
  module ([postgres/doc.go](../postgres/doc.go))
- **mcp** (planned): the MCP client and its extensions on modelcontextprotocol/go-sdk, a nested
  module
- **toolkit** (built): the standard tools, a nested module: six file tools, `fs_view`,
  two artifact tools that save by a host's types, and a sandboxed command tool whose result is
  collected after a crash ([toolkit/doc.go](../toolkit/doc.go))
- **media** (built): images and audio clips an agent's model can't take, handed to a model that can,
  a nested module ([media/doc.go](../media/doc.go))
- **documents** (built): the slide deck and whiteboard artifact types, with one look and a host's
  palette, a nested module ([slides/doc.go](../documents/slides/doc.go),
  [canvas/doc.go](../documents/canvas/doc.go), [palette/doc.go](../documents/palette/doc.go))
- **lab** (built): a chat service and web client on go-web-sdk and Web Elemental, a nested module:
  images, audio, an artifact viewer and editor, with decks and whiteboards in the reader's theme,
  session controls, context and usage, skills a person chooses, and JSONL or PostgreSQL sessions
  ([lab/chat/doc.go](../lab/chat/doc.go))

## Prior art

`references.toml` lists the repositories this spike reads. Mikoshi's `sdk/agent`, `domain/chat`,
and `web/` are the starting point; spike-harness-driver's findings and spike-model-hosting's
harness-fit failures are design input.
