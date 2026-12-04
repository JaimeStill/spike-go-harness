# goal · experiment.harness.spike-go-harness

- **State:** idle
- **Task:** none
- **Branch:** none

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

## Decisions

- setup: built on Mikoshi's `sdk/agent` (capstone-mikoshi `5d2e275`), copied and restructured; rejected ADK-Go, eino, langchaingo, and Genkit, each its own model client.
- setup: sessions are the harness's, an append-only entry tree behind a store interface of append and read only; go-ai stays stateless.
- setup: a package per layer in a base module on the standard library and go-ai alone; `blob`, `postgres`, `mcp`, `toolkit`, and `lab` are nested modules.
- setup: MCP on modelcontextprotocol/go-sdk in the `mcp` module, with an extension seam that polyfills Tasks; MCP Apps, sampling, and roots left out.
- setup: no comparison with application harnesses here; that is the `harness-conformance` backlog goal.
- setup: each package's API is designed with the architect in its task's plan rounds, from `docs/architecture.md`.

## Pending edits
