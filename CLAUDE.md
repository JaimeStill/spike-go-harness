# spike-go-harness

A spike that designs an agent harness embedded in any Go binary, on go-ai as its model interface.
It is a `code` project run with the marathon workflow; its goals live in the standards-lab
coordinator's roadmap. Start from `context/README.md`. `STANDARDS.md` lists the judgement calls
the check can't enforce.

- **Check:** `mise run check` runs the lab client's check, the format check of `documents`' CSS, the
  Go gates in each module `go.work` lists, sqlint on `postgres`, then lint-context, lint-references,
  and lint-secrets. It vets and lints the live tests without running them.
- **Live tests:** `mise run integration` sends live model calls, and is run only by hand. It runs
  the base module's tier, or `toolkit`'s, `media`'s, `skill`'s, or `documents`' when given that
  name. `docs/requests.md`, "Running the live tests", says how.
- **Acceptance:** `mise run acceptance` runs `blob`'s tests against SeaweedFS and `postgres`'s
  against PostgreSQL, and needs Docker. It is run only by hand. `docs/sessions.md`, "Running the
  acceptance suite", says how.
- **Measurement:** `mise run measure` runs the store benchmarks on JSONL and on PostgreSQL and
  prints benchstat's comparison. It needs Docker, and is run only by hand.
- **Currency:** `mise run currency` reports every `mise.toml`, `go.mod`, lab client
  `package.json`, and compose Dockerfile `FROM` pin behind its latest.
