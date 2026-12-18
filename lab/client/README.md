# harness-lab

The lab's web client is built on the standards-lab stack. webappgen wrote it into the lab's Go web
service, which embeds its build and serves it with go-web-sdk's `NewClient`. The client takes each
layer by its exact release tag and pins its toolchain with [mise](https://mise.jdx.dev).

## Tasks

```sh
mise install       # the pinned tools; reads the network
mise run install   # the pins and node_modules, from pnpm-lock.yaml; reads the network
mise run check     # lint, format, types, the unit tier, the build, its size, and the browser tier
mise run build     # build the app into dist/, which the service embeds
mise run currency  # report every tool, package, and layer pin behind its latest; reads the network
```

Only `install` and `currency` read the network. No other task installs a missing tool; each names
`mise run install` when one is missing. The check's size step is a report, with no budget. The
check needs no Go: its browser tier serves the build behind the shell `NewClient` renders.

The client has no dev server or preview of its own: the service serves it. The spike's
`mise run check` builds the client, then checks it, before the Go gates, since the service's Go
build embeds `dist/`.

`check` runs the step scripts in `scripts/check/` in order, stopping at the first failure:
ESLint, Prettier, shellcheck, the source and test type-checks, the unit tier, the build, its size,
and the browser tier. Under `MISE_ENV=agent`, `mise.agent.toml` adds the tasks in
`.agent/mise-tasks/`, a `check:<step>` task for each step that runs that step alone.
The spike's `.claude/settings.json` sets `MISE_ENV=agent` for Claude Code, so an agent has these
tasks and a person's shell doesn't.

The browser tier runs on Linux and macOS alone. On Linux the browser runs in a network namespace
of its own, which needs util-linux's `unshare`, iproute2's `ip`, and unprivileged user namespaces;
on Ubuntu, a CI runner included, allow them first with
`sudo sysctl -w kernel.apparmor_restrict_unprivileged_userns=0`. On macOS it runs unisolated, in
the machine's network, so a network change during a run (Wi-Fi, a VPN) can abort a page's loads.
See [web-tooling's README](https://github.com/standards-lab/web-tooling#readme).

## Config

The service writes the app's config into the shell as its `#app-config` element, a JSON script
element, and the app reads it once, at start:

```json
{"apiBase": "/api/", "store": "jsonl", "libraries": ["https://cdnjs.cloudflare.com/ajax/libs/"]}
```

- `apiBase` is the API the app calls, a URL or a path resolved against the page's base: the
  `clientAPIBase` constant in the service's `internal/app/client.go`, which webappgen wrote from
  `--api-base`.
- `store` is the store backend in force, `jsonl` or `postgres`, from the service's configuration.
- `libraries` lists the sites an artifact's page may load libraries from once a person runs its
  scripts, the list the service also gives `save_artifact`; empty for none.

A config that lacks a field, or holds one of the wrong kind, fails, naming the field.

The service sends the Go package's `Policy` as the Content-Security-Policy of every page it serves,
which a rendered artifact needs; [the lab's page](../../docs/lab.md#the-pages-policy) gives it and
its reasons. The browser tier runs the whole client under it.

## Deploy

Build the client, then the service: `mise run build` writes the app to `dist/`, and the service's
build embeds it through the Go package beside this README, which exports `Dist`, `Entry`, and
`RenderBlocking` for `NewClient`, and `Policy` for its header. The binary carries the client, so a
deployment ships it alone. The Go package compiles only once `dist/` is built; `dist/` is never
committed.

## How it's built

- `NewClient` renders the shell from the build's manifest, `dist/.vite/manifest.json`, with an
  empty `<body>`. `src/page.ts` draws the foundation's application page into it before the browser
  first paints. Its header's Help and Settings buttons open their dialogs through invoker commands
  (`commandfor` and `command`), and the header's `data-keys` bind T, ?, and S through the
  foundation's `keys.js`, T pressing the Sessions button. Each glyph is the markup of web-icons'
  module for its icon, as no build fills a page the service renders. The router mounts each view
  in `<main>`.
- `vite.config.ts` builds three inputs, `src/main.ts`, the entry, and `src/theme.ts` and
  `src/page.ts`, which the Go package's `RenderBlocking` names, so the shell loads them, in that
  order, render-blocking, ahead of the entry: the stored theme is on the root and the page drawn
  before first paint. Its base is relative, `./`, so the build resolves against the shell's
  `<base href>` under any mount, and it has no `index.html` or public directory.
  `rolldownOptions.output.strictExecutionOrder` keeps each module's body in source order across
  chunks: without it, the chunk the Settings dialog shares applies the stored theme before the
  theme chunk registers the profiles it names.
- The components adopt their sheets through CSS module scripts,
  `import sheet from "./x.css" with { type: "css" }`, which Vite doesn't support:
  vite-plugin-standard-css-modules rewrites each such import in the layers' modules to a
  constructed `CSSStyleSheet`, and a plain `import "./x.css"` stays CSS Vite bundles. The plugin
  parses with `rolldown/utils`, which it doesn't declare, so `package.json` declares rolldown at
  the version Vite resolves.
- `node-diff3`, under the MIT license and pinned exactly, is the client's one runtime dependency from
  npm; the others are the stack's layers. It compares two texts and merges three, by line, which the
  platform can't. `src/lines.ts` compares an artifact's version with a person's edit, to keep line
  endings, and with a newer version, to list what changed. `src/merge.ts` merges the edit with the
  newer version. node-diff3 compares every pair of equal lines, which takes too long on a long file
  with many blank ones, so `src/lines.ts` first cuts such texts into pieces
  ([the lab's limits](../../docs/lab.md#known-limits)).
- The build targets es2024 for `src/main.ts`'s top-level await, which every browser the router
  needs supports.
- `mise run currency` holds typescript to typescript-eslint's peer range and rolldown to vite's
  dependency range, so the build runs on the rolldown that vite is tested with.
- `pnpm-workspace.yaml`'s `minimumReleaseAge: 0` turns off pnpm's day-long wait on a new release,
  so a frozen install of a lockfile pinning a release under a day old doesn't fail. The layers,
  `github:` dependencies at the top level, need no setting: pnpm guards only a git dependency
  below the top level.
- `tsconfig.json` names the foundation's ambient `*.css` declaration, so the app's stylesheet
  imports resolve, and skips library checks, as the ESLint plugins' declarations name types they
  don't install.
- Prettier formats the code, the JSON, and the CSS alone; its default run would also rewrite the
  Markdown, the YAML, and `pnpm-lock.yaml`. The spike's `mise run check` also checks the CSS
  of its `documents` module with this Prettier and its settings.
- The lint requires a description on every ESLint and TypeScript directive.
- Chrome for Testing publishes no checksums: a chrome-headless-shell bump takes each platform's
  sha256 and size from its download by hand. mise caches downloads by checksum, so a bump that
  keeps the old sha256 installs the old build; the browser tier refuses a binary whose version
  isn't the pin.
