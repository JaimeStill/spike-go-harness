# spike-go-harness

A spike that designs an agent harness embedded in any Go binary, on go-ai as its model interface.
It is a `code` project run with the marathon workflow; its goals live in the standards-lab
coordinator's roadmap. Start from `context/README.md`. `STANDARDS.md` lists the judgement calls
the check can't enforce.

- **Check:** `mise run check` runs lint-context and lint-references; `foundation` adds the Go
  gates per `go.work` module, and `lab-shell` the lab client's tiers.
- **Currency:** `mise run currency` reports every `mise.toml` pin behind its latest; `foundation`
  extends it to the `go.mod` pins.
