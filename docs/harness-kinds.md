# Harness kinds

This page places the spike's harness among harness kinds, on who owns five things: the process,
storage (sessions), configuration, tools (with MCP and skills), and the UI. It measures nothing.
Measured comparison belongs to the `harness-conformance` backlog goal in the standards-lab
coordinator's roadmap, which compares behavior through spike-harness-driver's `conform`.

Each claim cites a source from the [Sources](#sources) list by its tag, such as [P1]. Every source
was read on 2026-12-04, except where its entry gives another date. A claim no source supports is
marked "unverified".

## Two kinds

An **application harness** is a program in its own right. It runs as its own process
[P1][H2][C5][A1], keeps its sessions in its own files [P3][H3][C1][A2], reads its own
configuration [P4][H3][C1][A6], finds its own tools, MCP servers, and skills
[P5][P6][H5][H6][C3][C4][A4][A6], and draws its own UI [P1][H1][C5][A6]. A host can often drive
it, through an SDK or a protocol [P2][H4][C2][A1], but the harness keeps those five things. Pi,
Hermes, Codex, and Claude Code are application harnesses, each detailed under
[Who owns what](#who-owns-what).

An **embedded harness** is a library. The host program opens it over storage the host owns,
configures it, and gives it the tools it may reach; the host's environment constrains the rest.
This spike's harness is one: a Go library a host program embeds, on go-ai as its model interface
[S1]. Pi Durable is the published harness of the same kind: a library a host opens over a storage
backend [D1][D2].

The distinction shapes the decision this spike changes: a harness library beside go-ai, which
stays the stateless model client [S1]. An application harness would put a second program, with
its own files and configuration, beside every Go binary that wants an agent. An embedded harness
puts sessions in the host's storage and leaves the host's own isolation to its container [S2]. Its
standard toolset confines only the commands it runs, as [Tools and sandboxes](#tools-and-sandboxes)
says [S3].

## Summary table

Each cell summarizes the cited detail under [Who owns what](#who-owns-what). "Own" means the
harness's own process or files.

| Harness | Process | Sessions | Configuration | Tools, MCP, skills | UI |
|---|---|---|---|---|---|
| Embedded (this spike) | Host; commands confined | Host's store | Host | Host, environment, and toolkit | Host |
| Pi Durable | Host | Host's backend | Host | Host's registry | Host |
| Pi | Own; host via SDK | Own files | Own files | Own files, extensions | Own |
| Hermes | Own; host via library | Own database | Own files | Own registry and files | Own |
| Codex | Own; host via SDK | Own files | Own files | Own files | Own |
| Claude Code | Own; SDK runs it | Own files | Own files | Own files | Own |

## Who owns what

### The process

- **Embedded harness:** the host program's. The harness is a library inside it, and process
  isolation belongs to the environment, the container, not to the harness [S1][S2]. The toolkit's
  command tool is the exception: each command runs in a process the kernel confines, under a
  supervisor forked from the host, which outlives it [S3].
- **Pi Durable:** the host's. Extensions are "installed in a registry your process owns", and "a
  host whose process can be evicted, such as a Cloudflare Durable Object, wakes it itself" [D2].
  On Cloudflare, the Agents SDK's Lifecycle keeps the agent running in a Durable Object [D1]. On
  Vercel, the host's function runs the turn, and a queue hands an interrupted turn to a new
  function [D3]. One process writes a storage at a time; there is no cross-process locking [D2].
- **Pi:** Pi's own process in interactive, print, JSON, and RPC modes. The TypeScript SDK embeds
  Pi in a Node.js or Bun process instead [P1][P2]. Extensions run inside the Pi process [P1].
- **Hermes:** one `AIAgent` class serves the CLI, the gateway, ACP, batch, and an API server; the
  gateway is a long-running process of its own [H2]. A host can import `AIAgent` as a Python
  library, one instance per thread or task [H4]. Commands run through terminal backends: local,
  Docker, SSH, Daytona, Modal, and Vercel Sandbox [H1].
- **Codex:** the CLI, the IDE extension, the macOS app, and the web app run on one harness. Local
  clients launch its App Server as a long-running child process; on the web, a worker launches it
  in a container [C5]. The Python SDK controls a local App Server over JSON-RPC and ships a pinned
  Codex CLI runtime [C2].
- **Claude Code:** its own CLI process. The Agent SDK is "a library that runs the Claude Code
  binary", in a process the host operates [A1]. Other languages run the CLI as a subprocess [A1].

### Storage (sessions)

- **Embedded harness:** the host's. Sessions are streams in the one `store`, append-only and named
  by path. Memory, JSONL, and PostgreSQL backends hold the streams, and a blob backend holds only
  blobs. Every backend passes one conformance suite, and retention policy is the host's [S2].
- **Pi Durable:** the host's. `Harness.open()` opens a session over a storage backend: memory,
  IndexedDB, SQLite, JSONL, a Durable Object's SQLite, or a custom backend that implements
  `commit` [D2]. On Cloudflare, Pi keeps its transcripts, inbox, and tasks in its own tables in
  the object's SQLite database [D1]. On Vercel, a Workflow "World" holds the log: Vercel's, local
  files, or Postgres, MongoDB, Redis, or Turso [D3].
- **Pi:** Pi's. Sessions are JSONL files under `~/.pi/agent/sessions/`, one directory per working
  directory, each a tree of entries with ids and parents [P3][P1]. Through the SDK, a host
  supplies a persistent or in-memory `SessionManager`, and restores external history by
  constructing the session with a manager that holds those entries [P2].
- **Hermes:** Hermes'. A SQLite database, `state.db`, stores sessions, messages, and gateway
  routing, under `~/.hermes/` [H3]. As a library, conversation history persists across calls only
  when the caller passes the previous messages back [H4]. Whether the library also writes
  `state.db` is unverified.
- **Codex:** Codex's. Local state lives under `CODEX_HOME`, `~/.codex` by default, and session
  transcripts under it, for example `history.jsonl`; `persistence = "none"` turns local history
  off [C1]. The App Server logs persisted threads as JSONL files on disk [C6].
- **Claude Code:** Claude Code's. Sessions are JSONL files under
  `~/.claude/projects/<encoded-cwd>/` [A2]. A host's `SessionStore` adapter mirrors them to its
  own backend, but the subprocess always writes to local disk first: "the store is a mirror of the
  local transcript rather than a replacement for it" [A3]. In TypeScript, `persistSession: false`
  keeps a session in memory only [A2].

### Configuration

- **Embedded harness:** the host program's [S1].
- **Pi Durable:** the host's. Run policy shared by every conversation is passed as `settings`,
  "read at every use and never stored"; each conversation stores what it runs with in its
  `pi.agent` document [D2]. On Cloudflare, `PiHarness` takes a harness factory and defaults for
  the model, thinking level, and turn limit [D1].
- **Pi:** Pi's files: the agent directory, `~/.pi/agent` by default, and a project's `.pi`
  directory once the project is trusted [P4]. Through the SDK, a host supplies a
  `SettingsManager` with merged settings or an in-memory configuration [P2].
- **Hermes:** Hermes' files: `config.yaml` for settings and `.env` for secrets, under
  `~/.hermes/`, scoped to a profile through `HERMES_HOME` [H3]. As a library, the model defaults
  to the value in the Hermes configuration [H4].
- **Codex:** Codex's files: `config.toml` under `CODEX_HOME`, which also sets approval and sandbox
  levels [C1], and a project's `.codex/config.toml` when the project is trusted [C3]. Through the
  SDK, a host passes structured `config` or raw TOML overrides, which don't change Codex's files
  [C2].
- **Claude Code:** Claude Code's files: user, shared project, and project-local settings files,
  managed settings above them, and `~/.claude.json` [A6]. The Agent SDK reads the same files
  unless the host passes `settingSources: []`, and still reads managed settings and
  `~/.claude.json`; the docs warn against relying on the defaults for multi-tenant isolation [A4].

### Tools, MCP, and skills

- **Embedded harness:** the host's and the environment's: the harness reaches the tools, MCP
  servers, and skills the program and its container let it reach [S1]. Tools declare facts, and
  facts from an untrusted source are hints only; skills are read from an `fs.FS` [S2]. The `toolkit`
  module gives six file tools and a command tool, under one set of permissions the host sets [S3].
- **Pi Durable:** the host's. Tools, prompt sections, hooks, wraps, and tasks come in extensions
  installed in the host's registry; the package provides `read`, `write`, `edit`, and `bash`; and
  an `env` the host supplies builds the execution environment for each tool call [D2]. How it
  takes MCP servers or skills is unverified: its README doesn't describe either [D2].
- **Pi:** extensions register tools inside Pi [P1]. MCP servers come from `~/.pi/agent/mcp.json`
  and a trusted project's `.pi/mcp.json` [P5]. Skills come from the agent directory and from
  `.agents/skills` [P4][P6]. Through the SDK, a host chooses the tool set, and a custom
  `ResourceLoader` lets it own resource storage and discovery completely; SDK sessions load MCP
  only when the host adds the extension [P2].
- **Hermes:** a central registry holds 70+ tools across about 28 toolsets [H2]. MCP servers come
  from `config.yaml` under `mcp_servers` and join the normal tool registry [H5]. Skills live in
  `~/.hermes/skills/`, the agent creates, updates, and deletes its own, and they follow the
  agentskills.io standard [H6]. As a library, a host enables or disables toolsets [H4].
- **Codex:** MCP servers come from `config.toml`, shared by the desktop app, the CLI, and the IDE
  extension [C3]. Skills come from `.agents/skills` and `~/.agents/skills`, and guidance from
  `AGENTS.md` files [C4]. Its built-in tools are unverified here.
- **Claude Code:** built-in tools, and a host's custom tools through an in-process SDK MCP server
  [A5][A1]. MCP server configurations live in `~/.claude.json` [A6]. Skills must be files under
  `.claude/skills/`; the SDK has no programmatic API for registering them [A4]. Its bundled skills
  stay, and it caches a tool's schema by name [L1].

### The UI

- **Embedded harness:** the host's. One typed event stream is the host's only view of an answer
  [S2]. The spike's lab is a web client in a nested module that exercises the harness [S1].
- **Pi Durable:** the host's. "Everything a UI needs is committed state", and the package bundles
  no UI [D2]. `PiHarness` "does not choose how clients reach a session" [D1].
- **Pi:** Pi's terminal UI in interactive mode, built on its own component library [P1][P7]. Print,
  JSON, and RPC modes serve other clients [P1].
- **Hermes:** the CLI, a desktop app, and a gateway to 20+ messaging platforms [H1]; ACP exposes
  it to VS Code, Zed, and JetBrains [H2].
- **Codex:** the CLI, the IDE extension, the macOS app, and the web app [C5]. The App Server is the
  interface for a host's own client, covering authentication, conversation history, approvals,
  and streamed events [C6].
- **Claude Code:** the terminal, the VS Code and JetBrains extensions, and the desktop app [A6].
  Through the Agent SDK, the host draws its own [A1].

## Tools and sandboxes

With its toolkit, the embedded harness has built-in tools and a sandbox of its own, which an
application harness also has. What differs is who sets the limits.

- **Embedded harness:** the host, in code. One `Permissions` value restricts reads, permits writes, and
  turns the network on or off, for the file tools and the commands alike. The kernel holds each
  command, and everything it starts, to those permissions. There is no unconfined fallback: where the
  kernel can't hold a command, there is no command tool. The host program stays unconfined [S3].
- **Pi Durable:** the host too. The package provides `read`, `write`, `edit`, and `bash`, and an `env`
  the host supplies builds each tool call's execution environment [D2]. Whether it confines a command
  itself is unverified.
- **Pi:** its guidance is that safety comes from limiting what the process can reach, a container
  being usually the strongest option [P8].
- **Hermes:** commands run through a terminal backend the user configures: local, Docker, SSH, Daytona,
  Modal, or Vercel Sandbox [H1].
- **Codex:** its own configuration sets approval and sandbox levels, and its advice is to disable
  sandboxing only "if your environment already isolates processes" [C1].
- **Claude Code:** tool annotations are "metadata, not enforcement" [A5]. How it confines a command is
  unverified here.

The embedded harness keeps the shape of Codex's advice: the host's container isolates the host, and the
toolkit's sandbox holds what a model runs inside it [C1][S3].

## What the embedded harness takes from each

This section names a parallel only where a source supports it.

- **Pi Durable:** the shape itself, a harness opened over a storage backend the host picks
  [D2], which the spike's `store` follows [S2]. The spike doesn't adopt its single-writer rule for
  a storage [D2]: several processes may write to one JSONL store [S2]. Its replay policy stores a
  call's intent before the tool runs, and after a crash reruns only a tool declared
  `replay: "safe"`, up to a limit. For any other, the model gets an error result saying that the
  tool "was interrupted and may have partially run" [D4]. The spike follows the same policy [S2].
- **Pi:** the session as a tree of entries with ids and parents, branched in place, with the model's
  context rebuilt from the active branch, and compaction as an entry that leaves the originals in
  the tree [P1]. The spike's `session` and `compact` take the same shape [S2]. Pi's guidance that
  safety comes from limiting what the process can reach, a container being usually the strongest
  option [P8], matches isolation belonging to the environment [S2].
- **Claude Code:** a conformance suite that every session-store adapter runs [A3], as every
  `store` backend runs one [S2]; and tool annotations as "metadata, not enforcement" [A5], as
  untrusted facts are hints [S2].
- **Codex:** its advice to disable sandboxing only "if your environment already isolates
  processes" [C1] places isolation in the environment, as the spike does for the host [S2], while
  its own sandbox, set in its configuration, holds what it runs, as the toolkit's does [C1][S3].
- **Hermes:** skills in the agentskills.io format [H6], the Agent Skills format the spike's `skill`
  reads [S2].

## Sources

**This spike**

- [S1] This repository, [`context/README.md`](../context/README.md): the question and the
  decision it changes.
- [S2] This repository, [`docs/architecture.md`](architecture.md): the constraints and the
  design of each layer.
- [S3] This repository, [`docs/toolkit.md`](toolkit.md): the toolkit's permissions, its sandbox,
  and what proves them.

**Pi Durable**

- [D1] Cloudflare, "Pi" (Agents SDK harnesses):
  <https://developers.cloudflare.com/agents/harnesses/pi/>
- [D2] earendil-works/pi, `packages/durable/README.md`:
  <https://raw.githubusercontent.com/earendil-works/pi/main/packages/durable/README.md>
- [D3] Vercel, "Making every harness durable", 2026-10-19:
  <https://vercel.com/blog/making-every-harness-durable>
- [D4] earendil-works/pi at `b09d0d9`, read on 2026-12-08: `packages/durable/README.md:339` for the
  policy, and `packages/durable/src/harness/tool.ts:262` for the error's text:
  <https://github.com/earendil-works/pi/tree/b09d0d907fba537d313224935dfdb220e2750ca4/packages/durable>

**Pi** (the Pi 1.3.0 release's documentation, its `docs/` directory)

- [P1] `docs/how-pi-works.md`
- [P2] `docs/sdk.md`
- [P3] `docs/session-format.md`
- [P4] `docs/configuration.md`
- [P5] `docs/mcp.md`
- [P6] `docs/skills.md`
- [P7] `docs/tui.md`
- [P8] `docs/security.md`

**Hermes Agent** (Nous Research)

- [H1] Overview: <https://hermes-agent.nousresearch.com/docs/index.html>
- [H2] Architecture: <https://hermes-agent.nousresearch.com/docs/developer-guide/architecture>
- [H3] Configuration: <https://hermes-agent.nousresearch.com/docs/user-guide/configuration>
- [H4] Using Hermes as a Python library:
  <https://hermes-agent.nousresearch.com/docs/guides/python-library>
- [H5] MCP: <https://hermes-agent.nousresearch.com/docs/user-guide/features/mcp>
- [H6] Skills: <https://hermes-agent.nousresearch.com/docs/user-guide/features/skills>

**Codex** (OpenAI; developers.openai.com/codex pages redirect to learn.chatgpt.com)

- [C1] Advanced configuration: <https://learn.chatgpt.com/docs/config-file/config-advanced.md>
- [C2] Codex SDK: <https://learn.chatgpt.com/docs/codex-sdk.md>
- [C3] MCP: <https://learn.chatgpt.com/docs/extend/mcp>
- [C4] Customization: <https://learn.chatgpt.com/docs/customization/overview>
- [C5] "Unlocking the Codex harness", 2026-02-04:
  <https://openai.com/index/unlocking-the-codex-harness>
- [C6] App Server: <https://learn.chatgpt.com/docs/app-server.md>

**Claude Code** (Anthropic; the Agent SDK is Claude Code's embeddable form)

- [A1] Agent SDK overview: <https://code.claude.com/docs/en/agent-sdk/overview>
- [A2] Work with sessions: <https://code.claude.com/docs/en/agent-sdk/sessions.md>
- [A3] Persist sessions to external storage:
  <https://code.claude.com/docs/en/agent-sdk/session-storage>
- [A4] Use Claude Code features in the SDK:
  <https://code.claude.com/docs/en/agent-sdk/claude-code-features.md>
- [A5] Give Claude custom tools: <https://code.claude.com/docs/en/agent-sdk/custom-tools.md>
- [A6] Settings files and precedence: <https://code.claude.com/docs/en/settings>

**Earlier spike**

- [L1] spike-harness-driver `8310e71`, `docs/findings.md`, "Harness comparison".
