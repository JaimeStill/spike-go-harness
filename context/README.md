# spike-go-harness

## Question

What architecture gives an agent harness that embeds in any Go binary, on go-ai as its model
interface, configured by its host program and constrained by its environment: the tools, MCP
servers, and skills the program and its container let it reach?

It is the kind of harness Pi Durable is, a library a host opens over its own storage, not an
application harness such as Pi, Hermes, Codex, or Claude Code. It starts from Mikoshi's
`sdk/agent` (capstone-mikoshi `5d2e275`) and is built a package per layer, each exercised in a web
lab against Torii's `agent` and `frontier` aliases.

## The decision it changes

The harness library beside go-ai, `go-harness` or `go-agent`: its name and its surface. go-ai
stays the stateless model client. The goal it serves is `experiment.harness`'s intake in the
standards-lab roadmap, and the strategy behind it is `docs/ai-strategy.md` in
[standards-lab/org](https://github.com/standards-lab/org). Its sub-goal is
`experiment.harness.spike-go-harness`, whose tasks the coordinator's roadmap lists.

A working spike is evidence, not a decision. experiment.harness's intake reads the answer and
decides what the workspace takes from it.

## The evidence

Each item's result gets its own page under `docs/`, linked here when it lands.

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
   PostgreSQL backends, and a blob backend on go-storage ([sessions](../docs/sessions.md) for the
   memory and JSONL backends, [the blob backend](../docs/sessions.md#the-blob-backend) with its
   acceptance run against SeaweedFS, and
   [the PostgreSQL backend](../docs/sessions.md#the-postgresql-backend) with its acceptance run
   against PostgreSQL), and the two stream backends measured against each other
   ([store measurement](../docs/store-measurement.md)).
7. Durability: commit before emit, resume after a crash, replay safety, a rerun limit
   ([durability](../docs/durability.md)).
8. Compaction: layered, measured in long sessions, refined until it shows no degradation.
9. Tools: definition, sources given to an agent at construction, and content-part results
   ([images](../docs/images.md)).
10. The standard toolset: file tools and a command tool under one set of permissions, the command
    held by the kernel ([toolkit](../docs/toolkit.md)).
11. Skills.
12. MCP: tools, resources, prompts, elicitation, Skills over MCP, and an extension seam that
    polyfills Tasks.
13. Hooks across the lifecycle, never past policy ([hooks](../docs/hooks.md)).
14. Policy and approvals.
15. Images in and out, an explicit signal when a model takes none ([images](../docs/images.md)),
    and media handed to a model that takes it ([media](../docs/media.md)).
16. Sub-agents.
17. Background tasks.
18. Artifacts: files that tools save in a session ([artifacts](../docs/artifacts.md)).
19. Usage per answer and per session.
20. The lab: a web client that exercises every feature ([lab](../docs/lab.md)).
21. The library recommendation.

## The answer

## Capability map

- **store** (built): append-only named streams and immutable blobs, versioned records, its
  conformance suite, memory and JSONL backends ([store/doc.go](../store/doc.go))
- **tool** (built): tool definition, declared facts (`Confined` among them), sources given to an
  agent at construction, text and image results, artifacts, the call's id and run key, scratch,
  collecting a cut-off run's result ([tool/doc.go](../tool/doc.go))
- **policy** (built): allow, deny, and ask, from the host's rules, in code or in store streams, and a
  tool's declared facts; the rule an "always" approval adds ([policy/doc.go](../policy/doc.go))
- **session** (built): the entry tree on the store, branching, forking, child sessions, unfinished
  answers, how far each open call got, the current branch's last entry, the numbering of its images
  and clips, artifact versions, the bytes of all three in blobs, deletion, scratch and blobs under
  `~/agent` by default ([session/doc.go](../session/doc.go)). Compaction entries, paused children,
  and held results are planned.
- **skill** (planned): the skill format, its catalog and source, the load tool
- **compact** (planned): token accounting and compaction strategies
- **hook** (built): the model-call and tool-call interceptors: items and request changes ahead of
  each model call, a call's arguments rewritten before the policy's check, and its output replaced
  before it is stored, never past policy ([hook/doc.go](../hook/doc.go)). The points around a
  compaction and a child agent are planned.
- **task** (built): background tasks that last one answer, and cleanups that run as it ends
  ([task/doc.go](../task/doc.go)). Records that outlive the answer are planned.
- **agent** (built): the turn cycle, the event stream, storing each step in a session, resuming,
  continuing after a crash, collecting a cut-off call's result, limited reruns of replay-safe calls,
  calls named by entry, waiting on background tasks, request controls, `Images` and `Audio` with the
  `MediaWithheld` signal, storing a tool's artifacts, the final tool, failure handling, each turn's
  usage, the hooks it calls, and each answer's `AnswerStart` ([agent/doc.go](../agent/doc.go)).
  Usage totals and recursive child agents are planned.
- **blob** (built): the store's blob backend over any go-storage client, a nested module
  ([blob/doc.go](../blob/doc.go))
- **postgres** (built): the store's stream backend in PostgreSQL, through a sqlate session over the
  host's pool, a nested module ([postgres/doc.go](../postgres/doc.go))
- **mcp** (planned): the MCP client and its extensions on modelcontextprotocol/go-sdk, a nested
  module
- **toolkit** (built): the standard tools, a nested module: six file tools, the image tool
  `fs_view`, `save_artifact` and `restore_artifact`, a command tool, the sandbox that holds each
  command, and collecting a command's result after a crash ([toolkit/doc.go](../toolkit/doc.go))
- **media** (built): images and audio clips an agent's model can't take, handed to a model that can,
  a nested module ([media/doc.go](../media/doc.go))
- **lab** (built): the web lab on go-web-sdk and Web Elemental, a nested module: the chat service,
  its routes and event stream, and its web client, with images, audio clips, an artifact viewer, and
  session controls (branches, edits, forks, deletion, and rules), and a `store` block in its
  configuration that keeps the sessions in JSONL or PostgreSQL
  ([lab/chat/doc.go](../lab/chat/doc.go))

## Prior art

`references.toml` lists the repositories this spike reads. Mikoshi's `sdk/agent`, `domain/chat`,
and `web/` are the starting point; spike-harness-driver's findings and spike-model-hosting's
harness-fit failures are design input.
