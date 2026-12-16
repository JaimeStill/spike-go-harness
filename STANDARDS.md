# Standards

This file lists, one line each, the judgement calls the standards-reviewer applies that
`mise run check` can't enforce. It never restates what the check enforces.

These pages in the architecture repository apply:

- `principles/comments.md`
- `principles/minimal-footprint.md`
- `principles/rolling-currency.md`
- `principles/validation-first.md`
- `principles/tool-call-reliability.md`
- `standards/go-elemental/principles/dependencies.md`: no provider in a base; the base module
  imports the standard library and go-ai alone.
- `standards/go-elemental/principles/topology-and-naming.md`
- `standards/go-elemental/principles/construction-and-execution.md`
- `standards/go-elemental/principles/lifecycle-and-context.md`
- `standards/go-elemental/principles/tests-and-docs.md`
- `standards/go-elemental/principles/release-and-ci.md`
- `standards/go-elemental/principles/dsl-driven-services.md`: the `postgres` module's SQL.
- `standards/go-elemental/principles/database-extensions.md`: the PostgreSQL image.
- `standards/web-elemental/README.md`: the lab's client.

## Dependencies and references

- The repositories in `references.toml` are read-only: the spike reads them and never writes to
  them. The exception is a lower-level library a task names, which joins that task's repositories
  for the task to change and release.
- Dependencies are published versions, never a `replace` directive.
- While the base module is unpublished, the `toolkit`, `lab`, `blob`, `postgres`, `media`,
  `skill`, and `documents` modules take it through `go.work` and don't require it, so the check
  skips their tidy gates.
- The spike serves the `standards-lab` coordinator and never edits it.
- Each package's API is designed with the architect in its task's plan rounds, from
  `docs/architecture.md`.

## The lab's client

- Each view is a `.fixed-rows` column: its regions share equally the height its fixed rows leave.
- A view or dialog is finished at 390px and 1280px, text at 100%, light and dark, with nothing
  scrolling sideways.
- Layout comes from web-foundation's classes and tokens alone.
- A visual change's session brief carries its captures at both widths.
- The accent hook, `--color-accent`, is the palette's cyan, as in Mikoshi: what is current,
  active, or in progress.
- Selection is marked by the accent's tint behind the whole row, never by a border on one side.
