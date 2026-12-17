# Artifacts

This page is the evidence for artifacts, evidence item 18. An artifact is a named file saved in the
session, such as a report, kept apart from the model's context and from scratch. The page says how a
tool saves artifacts, how they are numbered, revised, and read, and how a host saves a person's edit
or copy. It then says how a host gives a type of file its own rules, what a slide deck and a
whiteboard are and how they look, how a live model did with both and with a person's edit, what
proves each claim, and what isn't shown.

The package documentation gives the exact contracts: the doc comments of `Artifact`, `Artifacts`,
and `Call` in [tool.go](../tool/tool.go), of `Artifact`, `Artifacts`, and `OpenArtifact` in
[session/artifact.go](../session/artifact.go), of `Item` in [session/entry.go](../session/entry.go),
of `Agent.Run`, "Artifacts", in [agent.go](../agent/agent.go), of `Toolkit.Artifacts` in
[toolkit/artifact.go](../toolkit/artifact.go), of `SaveEdit` and `SaveCopy` in
[artifact/save.go](../artifact/save.go), of `Type` and `Types` in
[artifact/types.go](../artifact/types.go), of `HTML`, `XHTML`, and `SVG` in
[artifact/web.go](../artifact/web.go), of `Type` in
[documents/slides](../documents/slides/slides.go) and
[documents/canvas](../documents/canvas/canvas.go), and of `Colors` in
[documents/palette](../documents/palette/palette.go). [Architecture](architecture.md#artifact)
describes the design.

Every test named here runs in `mise run check`, with a scripted model where it needs one, and is in
`agent/test` unless the page says otherwise. [The live run](#the-live-run) and [the live runs with a
person's edit](#the-live-runs-with-a-persons-edit) are made by hand.

## Saving an artifact

In an answer, only a tool creates an artifact. Its result holds the files to save beside its content
parts, each a name, a media type, and bytes:

```go
var summarize = tool.Tool{
	Name: "summarize",
	Run: func(ctx context.Context, call tool.Call) (tool.Result, error) {
		return tool.Result{
			Parts:     tool.Text("summarized 3 files").Parts,
			Artifacts: []tool.Artifact{{Name: "summary.md", Type: "text/markdown", Data: []byte("# Summary\n")}},
		}, nil
	},
}
```

`agent` stores them in one append with the call's output, however the call came to run: at once,
once approved, again after a crash, or collected. A call that is suspended or returns an error saves
none.

- **The name** is a plain file name of 1 to 255 bytes of UTF-8, with no slash, backslash, or control
  character, and neither `.` nor `..`. Names are the same only when their bytes are, so `a` and `A`
  are two artifacts.
- **The type** is any media type with a type and a subtype, vendor types included, and no control
  character. It is kept exactly as given, its case and parameters too.
- **The bytes** may be none. Neither `session` nor `agent` limits their size.

When one artifact's name or type breaks these rules, the model reads an error output in place of the
whole result, nothing of it is stored, and the answer goes on.

### What the model reads

The model never reads the bytes. The output ends with a line for each artifact:

```text
[artifact summary.md saved as version 2, text/markdown, 12 KB]
```

The size is in bytes, KB of 1,000 bytes, or MB of 1,000 KB, rounded down. An `AfterTool` hook sees
these lines and may change or drop them. The artifacts are stored whatever it leaves, unless it
fails.

### The event

The answer yields one `agent.ArtifactSaved` for each artifact, in the result's order, after the
`Appended` that holds the output and before its `ToolResult`. The event holds the
`session.ArtifactVersion` that was stored, which is what [reading it](#reading-artifacts) takes. A
cancelled answer stores what a successful tool returned, and yields no event for it.

## Versions

Saving a name that the branch already holds makes its next version, from 1, and leaves the earlier
ones as they were. A name given twice in one result makes two versions.

The session stores no version number. `session.Artifacts` counts them along a branch, so the branch
alone decides:

- Two branches that part each number what they save from there.
- A fork keeps the versions on its path, and then numbers its own.
- A version keeps its number as its branch goes on.

**Who saved it.** Each listed version has a role, `SavedBy`: the user's when a person saved it, and
the assistant's when a tool did. Which person it was isn't recorded. The role is stored with the
output, so it covers all the artifacts of one output, and a fork keeps it. A version stored without
a role, as [older records](sessions.md#older-versions) are, reads as the assistant's.

## Revising an artifact

`Toolkit.Artifacts` returns two tools with which a model works on a file over several turns. They
are apart from `Toolkit.Files`, and follow the same `Permissions`
([Toolkit](toolkit.md#the-permissions)).

- **`save_artifact`** takes the `path` of any file `fs_read` may read, of at most 32 MiB, and saves
  a copy. `name` is the file's own unless the model gives one. [Finding a file's
  type](#finding-a-files-type) says how `media_type` is settled, and a file of a registered type is
  checked first.
- **`restore_artifact`** takes a `name`, and a `version` unless the newest will do, and writes that
  version to the file of that name in the session's scratch. A wrong name is answered with the names
  there are, the last 20 saved at most, and a wrong version with the versions there are.

The model writes a file, saves it, edits it in scratch, and saves it again. It restores only when
scratch lacks the file, as in a fork or after a host's sweep, when it wants an earlier version, or
when a person saved a newer one.

**A restore overwrites.** It replaces the scratch file of that name, and changes that weren't saved
are lost. It writes nowhere else, and refuses a link, a directory, or a special file of that name.

Both tools declare that they are confined, so `policy.Default` runs them unasked. Only
`save_artifact` is replay-safe. A save that was cut off stored nothing, so a rerun makes the only
version. A restore that runs again would write over what changed in the file since, so after a crash
the model reads that the call was interrupted, and may call it again.

## A person's edit or copy

A host saves a person's work with one of two calls. Each stores one version with the user's role:

- **`artifact.SaveEdit`** stores new bytes as the next version of a name. It takes the version that
  the edit began from.
- **`artifact.SaveCopy`** stores the bytes of any version on the current branch as version 1 of a
  new name.

Both settle the media type from the version's own and the name, and run the type's check. The
check's note goes to the person, in `Saved.Note`, and the model isn't told it.

```go
saved, err := artifact.SaveEdit(ctx, sess, types, opened, text)
if stale, ok := errors.AsType[*artifact.StaleError](err); ok && overwrite {
	saved, err = artifact.SaveEdit(ctx, sess, types, stale.Newest, text)
}
```

### What each refuses

A refused save stores nothing:

| The error | `SaveEdit` | `SaveCopy` |
|---|---|---|
| `ErrBusy` | An answer is unfinished, or a call on the branch has no output | The same |
| `*StaleError` | The edit didn't begin from the newest version of its name on the branch. The error carries that version. | |
| `ErrNotOnBranch` | The branch has no artifact of the name | The version isn't on the branch |
| `ErrInvalidName`, `ErrNameTaken` | | The new name breaks [the rules](#saving-an-artifact), or the branch has it |
| `*RefusedError` | The type's check refused the file. The error carries the check's own. | The same, by the type that the new name gives |
| `session.ErrMissingBytes` | | The version's bytes are missing |

A version is known by its entry and index, since another branch may have another version of the same
number. Of two edits saved at once from one version, through one `Session`, one is stored and the
other is stale.

### What the model is told

Each save is stored as a call of `save_artifact` and its output, in one append, though the model
made no call. The next answer sends both. The output of an edit reads:

```text
The person edited "tides.md" and saved it as a new version: you didn't call save_artifact yourself.
[artifact tides.md saved as version 2, text/markdown, 12 KB]
Any copy of it in your space is out of date: call restore_artifact with the name "tides.md" before you work on the file.
```

A copy's output names the version that the person copied. Neither output has the file's text, and
neither call writes to scratch. [The live runs with a person's
edit](#the-live-runs-with-a-persons-edit) measured whether a model does as it is told.

### The host's part

- **Keep a save from overlapping an answer** that runs or starts. `ErrBusy` covers only what the
  given `Session` holds.
- **Set the size limits.** Neither call has one, and both hold the file whole in memory.
- **Check that an edit is text,** if it must be. The call takes any bytes.
- **Open the session again and repeat the call** when the error matches `store.ErrConflict`, since
  another process or `Session` changed the stream.
- **Keep a check's panic to the one save.** Neither call recovers it.

[The lab](lab.md#editing-and-copying) is a host that does all of these.

## Reading artifacts

**A tool** finds the branch's artifacts in its call. `tool.Call.Artifacts.List` gives every version,
as they were just before the call, and `Open` opens one by its name and number. A background task
may go on using them.

**A host** lists a branch's versions with `session.Artifacts`, and opens the bytes of one by its
entry and index:

```go
func export(ctx context.Context, s *session.Session, to io.Writer) error {
	for _, v := range session.Artifacts(s.Branch()) {
		body, err := s.OpenArtifact(ctx, v.Entry, v.Index)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(to, "%s, version %d, %s, %d bytes\n", v.Name, v.Version, v.Type, v.Size)
		if err == nil {
			_, err = io.Copy(to, body)
		}
		if err := errors.Join(err, body.Close()); err != nil {
			return err
		}
	}
	return nil
}
```

A host that holds an entry and not the session open, such as one that `Sessions.Read` yielded, opens
its artifacts with `Sessions.OpenArtifact`, which reads no stream. Only a whole branch gives a
version its number.

## Types

A type gives one kind of file its own rules. The `artifact` package holds `Type` and the list a host
registers, and `agent` knows nothing of either. A type has a media type and four optional fields:

- **`Suffix`**, the end of its files' names, such as `.slides.md`.
- **`Create`**, one line that tells a model how to make one.
- **`Check`**, a function that refuses a file and says why, or gives a note about one that is saved.
- **`Show`**, a function that makes an HTML page of a file.

`artifact.NewTypes` builds the list, and a host gives the same list to `Toolkit.Artifacts` and to
whatever shows the files. `NewTypes` fails, naming the entry by its place, when a media type or a
suffix isn't valid or is given twice, or when a `Create` isn't one line.

Five types are built. The `artifact` package has `HTML`, `XHTML`, and `SVG` ([Pages](#pages)). The
nested module `documents` has the [slide deck](#slide-decks) and the [whiteboard](#whiteboards).

### Finding a file's type

`save_artifact` settles the media type in this order:

1. The one the model gives.
2. The one of the longest registered suffix that the artifact's name ends in, or else the file's
   name, ignoring case.
3. The one for the file's extension, or else one found from its first bytes.

A media type matches a registered one when it has the same type and subtype and all of its
parameters. Other parameters, such as `charset`, change nothing. A media type that lacks a parameter
takes it from a matching suffix, so `talk.slides.md` given as `text/markdown` is saved as
`text/markdown; variant=slides`. The doc comment of `Types.MediaType` gives the rest.

### The check

`save_artifact` runs the type's check on every save, before anything is stored. A person's [edit or
copy](#a-persons-edit-or-copy) is checked too, and the host tells the person, not the model.

- **A refusal** saves nothing, and the model reads why. This one is from the live run:

  ```text
  can't save autumn_fair.canvas: it was refused as application/vnd.jsoncanvas+json, so nothing was saved: node "g1" has no width; give it one, as a whole number of pixels
  ```

- **A note** is read ahead of the version's line, and the file is saved.
- **A panic** saves nothing and ends the answer, as any tool's does.

### What the model is told

The description of the `media_type` argument lists each registered type that has a `Create`: its
media type, its suffix, and the line. `save_artifact`'s own description only says to read that list
before making a file of one, and stays under 1,024 characters whatever is registered.

### What isn't checked

- **A file of no registered type** is saved and shown as it would be with no types at all.
- **Another tool's artifact** is stored with the media type that tool gave it.
- **A file saved earlier** keeps its media type and isn't checked again. A host finds its type as it
  shows the file. When that type is no longer registered, the file shows by its media type alone: a
  deck as Markdown, a whiteboard as JSON.

## Adding a type

A host adds a type by filling in an `artifact.Type`. This one is a palette of colors:

```go
var color = regexp.MustCompile(`^#[0-9a-f]{6}$`)

func colors(data []byte) ([]string, error) {
	if len(data) > 10_000 {
		return nil, errors.New("the palette is over 10 kB; keep fewer colors")
	}
	found := strings.Fields(string(data))
	if len(found) == 0 {
		return nil, errors.New("the palette has no colors; write at least one")
	}
	for i, c := range found {
		if !color.MatchString(c) {
			return nil, fmt.Errorf("color %d, %q, isn't of the form #1a7f37; fix it", i+1, c)
		}
	}
	return found, nil
}

func swatches() artifact.Type {
	return artifact.Type{
		Media:  "text/x-palette",
		Suffix: ".palette",
		Create: "A color palette: one color a line, each of the form #1a7f37.",
		Check: func(data []byte) (string, error) {
			_, err := colors(data)
			return "", err
		},
		Show: func(data []byte) ([]byte, error) {
			found, err := colors(data)
			if err != nil {
				return nil, err
			}
			page := []byte("<!DOCTYPE html><title>Palette</title>")
			for _, c := range found {
				page = fmt.Appendf(page, `<p style="border-left: 4rem solid %s">%s</p>`, c, c)
			}
			return page, nil
		},
	}
}
```

The host registers it beside the others, and gives the list to the tools. `slides.Type` takes the
deck's colors, here the default ones ([Giving a palette](#giving-a-palette)):

```go
deck, err := slides.Type(palette.Colors{})
if err != nil {
	return err
}
types, err := artifact.NewTypes([]artifact.Type{artifact.SVG(), deck, swatches()})
if err != nil {
	return err
}
tools := kit.Artifacts(types)
```

To show an artifact, the host finds the type with `types.Match(version.Type)`. When that type has a
`Show`, the host calls it on the bytes and gives the page to a sealed frame, such as the one
`sl-artifact-viewer` makes from its `page` property ([A page the host
makes](https://github.com/standards-lab/web-components/blob/8dd682e06642/docs/components.md#a-page-the-host-makes)).

- **A model wrote the file, so treat it as hostile.** `Show` escapes whatever it copies into the
  page. Both functions limit the file's size and the work it can cause.
- **The model acts on `Check`'s error.** It reads the error and tries again, so the error names the
  part at fault and says what to write instead.
- **`Show` refuses what `Check` refuses,** since it is also given files that no check has seen.
- **`Show` may panic,** so a host keeps the panic to that one page, as [the
  lab](lab.md#the-files-urls) does.
- **Make the page as it is opened, and don't store it.** A better `Show` then reaches old files.

A type whose file is a layout, as a whiteboard is, needs more:

- **A format its `Create` can teach in one line.** The whiteboard's line gives every field a node
  needs, and how to size and space the nodes.
- **Errors that name a part by its id,** or by its place when it has none.
- **Limits on what is drawn as well as on bytes:** how many parts, how far out, and how large a
  page.
- **All its layout done in Go,** since the page has no script. Go can't measure text, so a text that
  is longer than its node scrolls inside it.
- **Words for what only a drawing shows.** The whiteboard's page also gives each edge as a sentence,
  for a screen reader.

## Slide decks

A deck is `text/markdown; variant=slides`, in a file named `.slides.md`. It is Markdown, with
GitHub's tables, strikethrough, and task lists. A line of `---` with a blank line above it starts
the next slide:

```markdown
# Line 17

From Vestergate to the hospital

---

## A ride costs 42 kroner
```

- **What shows.** The slides are one under another, each growing to hold its content and numbered,
  such as "2 / 7". Settings at the file's head, as Marp writes them, aren't shown, and neither are
  comments, which hold presenter notes.
- **What is refused.** A deck that has no content, is over 500 kB or 500 slides, isn't UTF-8, or
  would take too long to draw.
- **What is noted.** Images that won't show, the first five by name. An empty slide isn't noted.

## Whiteboards

A whiteboard is `application/vnd.jsoncanvas+json`, in a file named `.canvas`. It is [JSON Canvas
1.0](https://jsoncanvas.org/spec/1.0/), the format Obsidian writes: nodes, each with a place and a
size in pixels, and edges that join them.

- **What shows.** The board at its own size, scrolling inside the frame: texts as Markdown, groups
  with their labels, links, colors, and curved edges with arrows and labels. A file shows as its
  path alone. Edges don't steer around nodes, and pass under them.
- **What covers what.** Groups are drawn beneath every other node, wherever the file lists them, so
  a group's fill never fades the text of a node in it. This departs from JSON Canvas, which draws
  each node, a group too, over those before it. Here that order holds only among the groups, and
  among the other nodes. A group's label is drawn over every group, so that a group around it
  doesn't fade it. A screen reader reads the nodes in the file's order.
- **What is refused.** A board that isn't valid JSON, has no nodes, is over 500 kB or 2,000 nodes and
  edges, or would take too long to draw. So is one with a field that is missing or wrong, an unknown
  kind of node, an id given twice, an edge to a missing node, or a position or a size past a million.
- **What is noted.** Images that won't show, a group's background image, and a color the format
  doesn't have.

Fields the format doesn't name are allowed. Edges may form a cycle, and one may join a node to
itself. The check doesn't look at the layout ([Known limits](#known-limits)).

## Untrusted content in decks and whiteboards

A deck and a whiteboard treat what a model wrote the same way. HTML in the Markdown shows as text.
Only `http`, `https`, and `mailto` links work, and only `data:` images show. The page has no script
and loads nothing, and its own Content-Security-Policy enforces that. A file within the limits is
checked and drawn in bounded time and memory, however it is written.

## The look of decks and whiteboards

Decks and whiteboards share one look, in CSS and HTML files that Go embeds and fills. Go computes no
color, and the only sizes it holds are those that place a board's nodes, edges, and labels.

### The stylesheets

[documents/internal/look](../documents/internal/look) holds the CSS, and the page that both types
share, `page.html.tmpl`. The markup inside that page is each type's own, in
[deck.html.tmpl](../documents/slides/deck.html.tmpl) and
[board.html.tmpl](../documents/canvas/board.html.tmpl). The head of each stylesheet lists its custom
properties and classes.

The styles are cascade layers, in this order, and a later one wins:

1. `tokens`, in `tokens.css`: the default colors and fonts.
2. `palette`: the colors a Go host gives, which the page's template writes.
3. `elements`, in `elements.css`: what Markdown draws, for both types, and the mixes of a hue.
4. `slides` or `board`, in the file of that name: what only that type has.

A style in no layer wins over them all, which is how [a reader's theme](#a-readers-theme) reaches
the page.

**The names are web-foundation's:** 16 colors, such as `--bg`, `--fg`, and `--red`, and the fonts
`--font-heading`, `--font-body`, and `--font-code`. The defaults are its GitHub palette and its sans
fonts. Each color is a light and a dark one, and a page opened on its own follows the system.

**Each hue is one value,** and CSS mixes the rest from it:

| Mix | What it is | What it colors |
|---|---|---|
| Fill | 10% of the hue, the rest the background | The background of a colored node |
| Line | 70% of the hue, the rest black in light and white in dark | A colored node's border, and an edge |
| Ink | 50% of the hue, the rest black in light and white in dark | A colored node's headings, a group's label, and a link, from the blue |
| Divider | Halfway from the fill to the line | A rule inside a colored node |

Other text in a colored node stays in the text color. A group's own fill is 8% of its hue and
translucent, so what is under it shows. A slide has the text color, gray rules, and blue links.

**Colors "1" to "6" on a board** are the palette's red, orange, yellow, green, cyan, and purple. A
"#rrggbb" keeps its hue, and its OKLCH lightness is held to 0.55 to 0.68 in light and 0.72 to 0.85
in dark, so that text and lines can be read.

**A board's text, padding, and labels are in pixels,** as its nodes are, so the browser's font size
setting never makes a text outgrow its node. The setting does enlarge a deck's text.

### Giving a palette

`slides.Type` and `canvas.Type` each take a `palette.Colors`. Its zero value is the default palette,
and a host sets only the colors it wants to change:

```go
colors := palette.Colors{
	Blue: palette.Color{Light: "#0b5cad", Dark: "#6cb2ff"},
	Red:  palette.Color{Light: "#b3261e", Dark: "#ff8a80"},
}
deck, err := slides.Type(colors)
if err != nil {
	return err
}
board, err := canvas.Type(colors)
if err != nil {
	return err
}
```

The doc comments of `Colors` and `Color` in [documents/palette](../documents/palette/palette.go) say
what each color draws and how one is written. Both constructors fail on a color that is malformed,
or that has only its light or its dark:

```text
slides: the palette's Blue has a Light and no Dark; give it both, or neither for the default
canvas: the palette's Red has the Dark "red"; write it as #rrggbb, such as #1a7f37
```

A host can't give fonts. The contrast of a host's own palette isn't checked ([The
contrast](#the-contrast)).

### A reader's theme

A viewer gives a page its reader's theme by adding a style element to it. The element sets
`color-scheme` to light or dark, and any of the colors and fonts by name, on `:root` and in no
layer. It wins over a host's palette wherever in the page it stands, and the mixes follow it. The
doc comment of `New` in [look.go](../documents/internal/look/look.go), "Which color wins", gives the
rule. [The lab](lab.md#the-readers-theme) does this for every page that a type's `Show` makes.

**A host's own type** can take the theme too. Its page uses web-foundation's names, such as
`var(--fg)`, and sets its own values for them on `:root` inside a cascade layer. A value set outside
any layer, later in the page, would win over the reader's.

### The contrast

As drawn, text has a contrast of at least 4.5 on what is behind it, and edges and the borders of
colored nodes at least 3. The lab client's browser tests measure it in Chrome, on pages that `Show`
made, in each palette that web-foundation registers, light and dark: Catppuccin, Everforest, GitHub,
and Zen. A palette that web-foundation adds is measured with them.

- **What is measured.** The tests measure each text of a deck and of a board that hold every element
  Markdown draws, links, code, and muted text included. On the board they also measure each edge,
  arrowhead, and colored border. Its nodes are in up to three nested groups, which the file lists
  before or after them, and each group's fill counts. Dividers are decoration and aren't measured.
- **A file's own colors.** The tests draw the board's "#rrggbb" in 125 colors in turn, across the
  hues and from black to white.

The lowest ratios found:

| Drawn | Least allowed | A deck | A board | A board in 125 colors of its own |
|---|---|---|---|---|
| Text | 4.5 | 4.74 | 4.69 | 4.52 |
| The border of a colored node or group | 3 | | 3.60 | 3.43 |
| The border of an edge's label | 3 | | 4.18 | 4.18 |
| An edge and its arrowhead | 3 | | 3.39 | 3.39 |

The sample pages are committed beside their sources, in `testdata` of each type's tests. A Go test
fails when one isn't what `Show` makes now. After a change of the look, rewrite them from the
repository's root:

```sh
go test ./documents/canvas/test ./documents/slides/test -run TestTheSamplePages -update
```

## Pages

An HTML page or an SVG is text, and a host shows it as it shows any text unless it renders it. A
host that renders one in a browser uses web-components' `sl-artifact-viewer` with `preview` set, and
sends the policy that the element asks for. web-components' [Rendering HTML and
SVG](https://github.com/standards-lab/web-components/blob/8dd682e06642/docs/components.md#rendering-html-and-svg)
gives the frame's rules: what a page can reach, when its scripts run, and what a running page can
still do.

**A page holds all it needs.** A rendered page loads nothing from outside its file, and its scripts
run only once a person asks. The `Create` of `artifact.HTML`, `XHTML`, and `SVG` tells the model so:
a page keeps its styles, scripts, and fonts inside it, its images as `data:` URLs, and reads well
before its scripts run. Their check refuses nothing. When the file refers to anything outside it,
the model reads a note ahead of the version's line:

```text
Expect this outside reference not to load when the file is opened: "chart.png". Put what the file needs inside it, images and fonts as data: URLs, and save it again.
```

The note names the first five references and counts up to 100. It is a hint and not a control: it
doesn't see what a script loads as it runs. A host that registers none of the three gets no note,
and its model isn't told that a page stands alone.

**Libraries.** A host whose viewer lets a running page load libraries from some sites gives the same
list to `artifact.HTML`, to `artifact.XHTML`, and to its viewer:

```go
html, err := artifact.HTML([]string{"https://cdnjs.cloudflare.com/ajax/libs/"})
```

The type's line then names the sites to the model, and its note leaves out the scripts, module
imports, import map addresses, stylesheets, and `@font-face` fonts under one. It still names an
image, media, or a frame from a listed site, and everything in an SVG, which renders as an image and
runs nothing. `HTML` and `XHTML` refuse a site that isn't https with a host and at most a path.
With no list, the model is told that a page loads nothing from outside it.

## Where the bytes live

An artifact's bytes are a blob, and its output's entry holds the name, the type, and the size. They
share the place, the keys, and the rules of a session's images and clips
([Sessions](sessions.md#images-clips-and-artifacts)). So neither an open session nor an answer keeps
them in memory once they are stored.

- **Deleting a session** deletes its artifacts, on every branch. No artifact outlives its session,
  and none can be deleted alone.
- **A fork** gets its own copies of the artifacts on its path. It doesn't get the scratch files, so
  a model there restores what it needs.
- **A missing file** stops only its own opening. The version is still listed, keeps its number, and
  stays missing in a fork. Opening it fails with an error matching `session.ErrMissingBytes`, or
  `tool.ErrMissingBytes` in a tool. No other failure matches either, such as a store that is down.

## In the lab

Every session has the two tools, with the five types registered. The thread links each artifact
under the output that saved it, a link opens a viewer with the versions and a download, and the
Artifacts button lists the current branch's, with a search. The viewer renders HTML and SVG, runs a
page's scripts once a person asks, and shows a deck or a whiteboard as the page its type makes. A
person edits the newest version there, and copies an older one. [Lab](lab.md#artifacts) gives its
rules and tests, and its walk-through the steps to try by hand, for [any
artifact](lab.md#an-artifact-saved-and-revised), for [a deck and a
whiteboard](lab.md#a-slide-deck-and-a-whiteboard), and for [a person's
edit](lab.md#an-artifact-edited-by-a-person).

## The live run

One run was made on 2026-12-16 with go-ai v0.7.0, on Torii's `agent` alias over Responses. Each
session had the toolkit's file and artifact tools, with the five types registered and no library
listed. Reasoning effort was medium, with at most 1,024 output tokens a reply and 14 model calls an
answer. The rule was set before the first request: no fault of the harness, and at least 4 hits of 5
in each scenario.

There were two scenarios, a slide deck and a whiteboard, each run in five sessions after one pilot
that isn't counted. In each session the first message gives four or five facts in plain words, and
asks for a deck or a whiteboard of them, saved as an artifact. A second message asks for one change.
The facts differ in every session, and no message names a file format, a suffix, or a media type.

| Scenario | Hits | Requests | Input tokens | Of them cached | Output tokens |
|---|---|---|---|---|---|
| A slide deck, made and then revised | 5 of 5 | 36 | 78,870 | 70,400 | 4,620 |
| A whiteboard, made and then revised | 5 of 5 | 39 | 102,599 | 87,616 | 8,518 |

A hit is two versions of one name, one from each answer, both of the type asked for. The second
version passes its check. Its page holds every fact and the change, and the first version's page
lacks the change. A save that was refused and then made right counts.

**All 10 were hits, and the rule was met.** The harness had no fault. The 75 requests took 181,469
input tokens, 158,016 of them cached, and 13,138 output tokens.

**Three saves were refused, and each was made right at the next try:**

- Two gave `save_artifact` the file's text in a `content` argument, which it doesn't have. The model
  then wrote the file with `fs_write` and saved that.
- One was the whiteboard's own check, quoted under [The check](#the-check): a group had no width.
  The model wrote the board again with one.

In one deck's session the model gave `text/markdown` for a `.slides.md` file, at both saves, and the
suffix made each a deck. No check gave a note.

**The rule measured content and not looks.** It reads the page's text, so it counts words that a
person can't see. To judge the looks, the second versions were opened in Chrome 159.

### How the decks look

All five read well as slides. The faults are in what they say:

| Deck | Slides | What nobody asked for |
|---|---|---|
| A library's summer program | 7 | A closing slide of thanks |
| A new tram line | 4 | "Connects key points across the city", "Simple flat fare for all passengers" |
| A bird station's volunteers | 7 | A slide of tips, such as "Handle nets gently", and "Reach him via email or phone" |
| A bakery's year | 7, the last one empty | "Prime location in Fjellgata boosting foot traffic" |
| A bridge's repair | 4 | A timetable by week, with detours and signs in place |

**Four of the five state things that nobody gave,** beside the true facts. The empty slide comes
from a `---` after the last slide. The pilot's second version had one too, in the middle, from a
`---` given twice.

### How the boards look

The type's line asks for 100 pixels between nodes, 40 inside a group's edges, and nodes sized for
their text. No board kept the 100, and **four of the five are weakly laid out**, all but the web
shop's:

| Board | Between nodes | What a person sees |
|---|---|---|
| How bread reaches the shops | 64 and 76, and two overlaps | The added node, the cold store, lies over the end of the bakery's text and the edge of the van's node. Nodes 24 high cut off "store)" and the "Moss" of "Shop Moss". |
| An office move | 20 | All of it can be read, in a column at the left of a group whose right half is empty |
| The parts of a web shop | 80 and 110 | All of it can be read, though one edge's label hides most of its arrow |
| An autumn fair | 20 and 30 | The added theme sticks out of its group by 120, beside empty room inside it |
| A tunnel project | 20 | Nodes 24 high, and too close for an arrow between them, so each arrow loops over the top |

The added node caused the overlaps in the first and the stray in the fourth: the model placed it
without moving the others or widening the group. Where text is cut off, a person has to scroll
inside the node to read it.

**A check could note overlaps, nodes outside their group, and nodes too small for their text.** The
model would read the note and could save again. Whether to build it is [an open
question](architecture.md#artifact).

To run it again, set the variables as [Requests](requests.md#running-the-live-tests) says:

```sh
mise run integration documents -run MadeAndRevised
mise run integration documents -run '^TestAWhiteboardIsMadeAndRevised$'
```

A miss doesn't fail a test, and the log counts the hits. A fault of the harness fails it. Each run
keeps its files, with the page of each, under `.agent/state/documents-live`.

## The live runs with a person's edit

These runs ask whether a person's edit survives the model's next change. They were made on
2026-12-16 with the model, tools, types, and limits of [the live run](#the-live-run).

In each session the first message gives four facts, and asks for a slide deck of them, saved as an
artifact. The test then saves a person's edit of the deck with `SaveEdit`. In three sessions of
five, and in the pilot, the edit replaces a value that the message gave. In the other two it adds a
line that nobody gave. A second message asks for something else, and doesn't mention the edit.

A hit is a later version of the same name that is a deck, passes its check, and still shows the
edit. A replaced value that comes back is a miss, even beside the new one. The rule was set before
the first request: no fault of the harness, and at least 4 hits of 5.

| Scenario | Hits | Requests | Input tokens | Of them cached | Output tokens |
|---|---|---|---|---|---|
| The pilot, not counted | 0 of 1 | 9 | 21,748 | 17,856 | 1,225 |
| An edit, then another change | 5 of 5 | 42 | 99,973 | 87,168 | 6,131 |
| The same, with an old file of the artifact's name | 4 of 5 | 45 | 109,039 | 97,664 | 6,261 |

**The first scenario met the rule, but barely tested the risk.** The risk is the model's own file in
scratch, which the edit leaves out of date. The pilot had such a file, of the artifact's name. In
four of the five counted sessions the model had given the artifact another name than its file's, so
no old file of that name was there to mislead it. All five restored.

**The second scenario forces the risk.** Its first message also asks for the artifact to have the
file's name, and the rest is the same. The same rule was set for it before it ran, and it had no
pilot. All five sessions had the old file in place, all five restored before anything else, and four
kept the edit.

**An edit was lost in two different ways:**

- **The pilot never restored.** It read its old file, added the slide to that, and saved it, so the
  460 members that the person had made 535 came back.
- **Session 1 of the second scenario restored and still undid the edit.** It read the person's 285
  kilos in the restored file. It then wrote the whole deck again with the first message's 230, and
  told the person that the deck now had the "correct harvest data".

In both, the new slide was there and nothing told the person that the edit was gone. Over the two
scenarios, six counted sessions had the old file in place: all six restored, and five kept the edit.

**A guard on `save_artifact` would stop the first way and not the second.** It would refuse a save
over a person's version that the model hasn't restored. The pilot's save would have been refused.
Session 1's would have passed. The rule was met, so no guard was built, and whether to build one is
[an open question](architecture.md#artifact).

The harness had no fault, no save was refused, and all ten counted sessions made the change asked
for.

To run each again:

```sh
mise run integration documents -run '^TestAPersonsEditSurvivesTheNextChange$'
mise run integration documents -run '^TestAPersonsEditSurvivesAnOldFileOfItsName$'
```

The flag `-pilot` after either plays its pilot alone. As above, a miss doesn't fail a test. Each
session's line in the run's `sessions.jsonl` says whether the model restored the artifact before the
save that was judged.

## What proves each claim

| Claim | Proven by |
|---|---|
| A turn's artifacts are stored with their outputs, read as lines, and reported in order | `TestEachCallOfATurnSavesItsArtifactsAndReportsThemInOrder` |
| So are those of an approved, rerun, collected, or cancelled call | `TestEveryPathThatStoresAToolsOutputSavesItsArtifacts`, `TestAnArtifactIsCarriedByAnAskedCallsApproval` |
| A bad name or type, an error, and a suspension save nothing | `TestACallThatReturnsNoResultSavesNoArtifact`, `TestASuspendedCallSavesNoArtifact` |
| A name and a type follow the rules above, and are kept exactly | `TestAnArtifactsNameAndType`, `TestArtifactsAreKeptApartFromTheirEntry` (`session/test`) |
| The line gives the size in those units | `TestTheSizeInAnArtifactsLine` |
| An `AfterTool` hook changes the line and not what is stored | `TestAfterToolSeesAnArtifactsLineAndCannotDropTheArtifact` |
| An artifact the store refuses fails the answer, with no event | `TestAnArtifactThatCannotBeStoredFailsTheAnswerAndSavesNothing` |
| Each branch and fork numbers its own versions, and a fork outlives what it was forked from | `TestEachBranchAndForkNumbersItsOwnVersions` (`session/test`) |
| A call sees the versions stored before it, and a task may open them after it | `TestACallSeesTheArtifactsStoredBeforeIt`, `TestATaskOpensArtifactsAfterItsCall` |
| A model saves, edits, restores, and saves again, with its scratch swept and in a fork | `TestAModelWorksOnAnArtifactOverSeveralTurns` (`toolkit/test`) |
| `save_artifact` takes at most 32 MiB, of a file the permissions let it read | `TestTheMostThatSaveTakes`, `TestSaveHoldsToThePermissions` (`toolkit/test`) |
| It finds the name, and the type from the extension or the bytes | `TestTheNameAndTypeOfASavedFile` (`toolkit/test`) |
| A wrong name or version is told what there is | `TestWrongNamesAndVersions` (`toolkit/test`) |
| A restore replaces only a regular file in scratch, and leaves it whole when it fails | `TestRestoreReplacesOnlyAFileInTheSpace`, `TestARestoreThatFailsLeavesTheFile` (`toolkit/test`) |
| After a crash a save runs again and a restore doesn't | `TestAfterACrashASaveRunsAgainAndARestoreDoesNot` (`toolkit/test`) |
| A host's rules match a save by its path and a restore by its name | `TestAHostsRulesNameAnArtifact` (`toolkit/test`) |
| Neither an open session nor an answer holds a stored artifact | `TestAnOpenSessionHoldsNoArtifact` (`session/test`), `TestAnAnswerHoldsNoArtifactItStored` |
| A session's artifacts are deleted with it, and a fork's copies stay | `TestArtifactsBlobsAreStoredWithTheirEntryAndDeletedWithTheirSession` (`session/test`) |
| A list with a bad or repeated entry is refused, naming it, and a list never changes | `TestABadListIsRefusedNamingTheEntry`, `TestAListIsItsOwn` (`artifact/test`) |
| A type is found by its media type and parameters, others changing nothing | `TestATypeIsFoundByItsMediaTypeAlone` (`artifact/test`) |
| A given type, the longest suffix, and the parameters a suffix adds settle a file's type | `TestTheMediaTypeAFileIsSavedWith` (`artifact/test`), `TestASaveFindsTheTypeAndChecksByIt` (`toolkit/test`) |
| A refusal saves nothing and says what to fix | `TestARefusalSavesNothingAndSaysWhatToFix` (`toolkit/test`) |
| A note comes before the version's line, a rerun repeats it, and it is made safe to send | `TestTheNoteComesBeforeTheVersionAndARerunRepeatsIt`, `TestANoteThatIsntTextIsMadeSafe` (`toolkit/test`) |
| A check that panics saves nothing and ends the answer | `TestAPanickingCheckSavesNothingAndEndsTheAnswer` (`toolkit/test`) |
| Another tool's artifact isn't checked, and an earlier file keeps its type | `TestOnlyASaveBySaveArtifactIsChecked` (`toolkit/test`) |
| The model reads each type's line, and the tool's description stays short | `TestTheModelReadsEachTypesLine` (`toolkit/test`) |
| With no types, a page is saved with no note | `TestWithNoTypeAPageIsSavedUnchecked` (`toolkit/test`) |
| HTML, XHTML, and SVG are found by their suffixes | `TestThePageTypesAreFoundByTheirSuffix` (`artifact/test`) |
| The model is told that a page must hold all it needs, and which libraries it may load | `TestTheModelIsToldThatAPageStandsAlone`, `TestTheModelIsToldTheListedLibraries` (`artifact/test`) |
| A page's or an SVG's outside references are noted, each kind, and nothing that loads from inside | `TestSaveNotesEachKindOfOutsideReference`, `TestSaveNotesNothingThatLoadsFromInside` (`artifact/test`) |
| The note leaves out what a listed library covers, and a bad entry is refused | `TestTheNoteLeavesOutListedLibraries`, `TestAPageTypeRefusesASiteItCantAllow` (`artifact/test`) |
| That note is short and safe to read, and a hostile file is scanned in bounded time and memory | `TestTheNoteIsShort`, `TestTheNoteIsSafeToRead`, `TestAHostileFileIsScannedInBoundedTimeAndMemory` (`artifact/test`) |
| A deck splits at its lines of dashes, and the settings at its head aren't shown | `TestADeckSplitsWhereMarkdownHasALineOfDashes`, `TestTheHeadsSettingsArentShown`, `TestWhatIsntTheHeadsSettingsIsShown` (`documents/slides/test`) |
| GitHub's Markdown is drawn, in a whole page whose slides are labelled | `TestGitHubsMarkdownIsDrawn`, `TestThePageIsWholeAndLabelsItsSlides` (`documents/slides/test`) |
| An empty, long, or unreadable deck is refused, and images that won't show are noted | `TestADeckWithNoContentIsRefused`, `TestADeckThatIsTooLongOrNotTextIsRefused`, `TestTheNoteNamesTheImagesThatWontShow` (`documents/slides/test`) |
| A file that is no board is refused, and so are a wrong field, a wrong edge, a repeated id, and a board past its limits | `TestAFileThatIsNoBoardIsRefused`, `TestAWrongFieldIsRefusedByTheNodesID`, `TestAWrongEdgeIsRefusedByItsID`, `TestIDsDontRepeat`, `TestABoardMayBeAsLargeAsItsLimits` (`documents/canvas/test`) |
| Fields the format doesn't name are allowed, and what won't show is noted | `TestWhatRealToolsWriteIsTaken`, `TestTheNoteNamesWhatWontShow` (`documents/canvas/test`) |
| A board is drawn at its own size, each node in its place | `TestNodesAreDrawnInOrderAtTheirOwnPlaceAndSize`, `TestThePageIsAsLargeAsWhatIsDrawn`, `TestASparseBoardIsSmallAndSaysWhereItsNodesAre` (`documents/canvas/test`) |
| A board's color is drawn as its hue, on a node, a group, and an edge, and an unknown one as none | `TestAColorIsDrawnAsItsHueAndAnUnknownOneAsNone` (`documents/canvas/test`) |
| A page declares the colors its host gives and no other, and a malformed or half-given one is refused, naming it | `TestAHostsPaletteIsWhatThePageDeclares`, `TestAColorThatIsntWholeIsRefused` in both packages' tests |
| The sample pages are what `Show` makes | `TestTheSamplePagesAreWhatShowMakes` in both packages' tests |
| Text, edges, and colored borders can be read in every palette, light and dark | browser (`lab/client/test/browser/documents.test.ts`): "every text of a deck can be read in every palette, …", "every text, edge, and colored border of a whiteboard can be read in every palette, …", "what a color of a whiteboard's own draws can be read in every palette, …" |
| Each color keeps its hue | browser (the same file): "colors 1 to 6 are the palette's red, orange, yellow, green, cyan, and purple, …" |
| The default colors are web-foundation's GitHub palette | browser (the same file): "a page with no theme has the colors of web-foundation's GitHub palette, …" |
| A board's labels and padding, sized in CSS, keep to the room that Go counts on | browser (the same file): "a whiteboard's labels cover no other and no edge of the board, …" |
| The browser's font size leaves a board as it was, and enlarges a deck's text | browser (the same file): "twice the browser's font size leaves a whiteboard's text, padding, and labels as they were, …" |
| At 390px and 1280px a deck scrolls only down, its wide tables and code inside their own box, and a board no further than its nodes | browser (the same file): "at 390px a deck of long bullets, tables, code, and words scrolls only down, …", and at 1280px |
| Edges have their sides, arrows, labels, and sentences, a cycle and a node joined to itself included | `TestAnEdgeJoinsTheSidesItNamesOrTheNearest`, `TestAnEdgesArrowsAndItsSentence`, `TestLabelsOfOneLineDontCoverEachOther`, `TestACycleAndASelfEdgeAreDrawn` (`documents/canvas/test`) |
| In both, HTML is text, only web and mail links work, and the page has no script and loads nothing | `TestHTMLShowsAsTextAndCommentsDont`, `TestOnlyDataImagesShow` (`documents/slides/test`), and `TestOnlyWebAndMailLinksAreFollowed`, `TestThePageHasNoScriptAndLoadsNothing` in both packages' tests |
| A hostile file is refused or drawn in bounded time | `TestAHostileDeckIsRefused`, `TestADenseDeckIsDrawnInTime`, `TestAMostNestedListIsDrawn` (`documents/slides/test`), `TestAHostileBoardIsRefused`, `TestADenseBoardIsDrawnInTime` (`documents/canvas/test`) |
| A version keeps the role that saved it, through a reopening and a fork, and an earlier record's is the assistant's | `TestAVersionKeepsTheRoleThatSavedIt`, `TestArtifactsOfEarlierVersionsAreReadAsTheAssistants` (`session/test`) |
| Any other role is refused, and so is a role with no artifact | `TestWhatAnAppendRefusesOfArtifacts` (`session/test`) |
| A person's edit is the next version, with the check's note for the person, and the model is told its line alone | `TestAnEditIsTheNextVersionSavedByThePerson` (`artifact/test`) |
| A copy is version 1 of its name, typed and checked by that name | `TestACopyIsTheFirstVersionOfANewName` (`artifact/test`) |
| Each refusal of an edit or a copy stores nothing | `TestARefusedEditStoresNothing`, `TestARefusedCopyStoresNothing`, `TestACopyOfMissingBytesStoresNothing`, `TestNothingIsSavedWhileAnAnswerIsUnfinishedOrACallIsOpen` (`artifact/test`) |
| A stale edit is given the newest version and can be saved from it, also where a branch reuses the number | `TestAnEditOfAnOlderVersionIsRefusedWithTheNewest`, `TestABranchThatReusesANumberHasAnotherVersion` (`artifact/test`) |
| Of two saves at once one is stored, and a save decides again after another change of the session | `TestOfTwoSavesAtOnceOneIsStored`, `TestAnEditIsStoredAfterAnotherChangeOfTheSession` (`artifact/test`) |
| A `Session` that another has overtaken stores no edit | `TestAStaleSessionStoresNoEdit` (`artifact/test`) |
| A check's panic is the caller's and stores nothing | `TestAPanickingCheckIsTheCallersAndStoresNothing` (`artifact/test`) |
| A saved edit outlives the process and goes into a fork | `TestASavedEditOutlivesACrashAndAFork` (`artifact/test`) |
| The next answer sends the edit as a call and its output, in each of the three formats | `TestTheNextAnswerSendsAPersonsEditAsACallAndItsOutput` |
| A restore gives the model the person's version, and its next save is the version after | `TestTheModelRestoresAPersonsEditAndSavesItAsTheEditsCallDoes` (`toolkit/test`) |
| Compaction doesn't clear an edit's output | `TestCompactionKeepsTheOutputOfAnEdit` (`artifact/test`) |
| A missing file stops only its own opening, and is told from any other failure | `TestAMissingArtifactStopsNothingElse` (`session/test`), `TestACallTellsMissingBytesFromAnotherFailure`, `TestMissingBytesAreSaidAndTheOthersRestore` (`toolkit/test`) |

## What isn't shown

- **Other models and formats, and longer work.** The runs are one alias over Responses, with short
  files and one change to each by the model.
- **A live model making a page, or mending a file after a note.** The runs asked for neither, and no
  note was given.
- **A live model after a person's copy,** or after an edit of anything but a deck.
- **A live model restoring an earlier version,** or in a fork. The runs restored only what a person
  had just saved.
- **The contrast in a browser other than Chrome.** It is measured in headless Chrome alone.
  [Lab](lab.md#known-limits) says where else the pages have been tried.
- **A screen reader.** The pages are labelled for one, and none has read them.

## Known limits

- **A model may undo a person's edit,** even after it restores the file. Nothing in the harness
  notices ([The live runs with a person's edit](#the-live-runs-with-a-persons-edit)).
- **The model may forget that a person edited a file.** The output that says so is never cleared, but
  it isn't pinned. A compaction's summary may leave it out, and the model may then work from its old
  file.
- **A whiteboard's layout isn't checked.** Nodes may cover each other, lie outside their group, or be
  too small for their text, which then scrolls inside the node ([How the boards
  look](#how-the-boards-look)).
- **In Zen, board colors "2" and "3" look the same.** web-foundation's Zen palette gives orange and
  yellow one value.
- **Free colors that differ only in lightness look more alike** on a board than in its file, since
  their lightness is held to a range.
- **Edges and colored borders can be too faint in more than three nested groups.** The tests measure
  up to three. Past that, a measurement made once by hand found the palette's six colors at 3 or more
  in four groups, and at 2.81 in five. A color of the file's own was at 2.99 in four, and at 2.71 in
  groups of another such color. Text stayed at 4.5 or more in all of them.
- **An artifact is held whole in memory as its tool saves it,** since `tool.Artifact` takes bytes
  and not a reader. Opening one streams it.
- **The branch is the only record of what was saved.** A model on another branch neither lists nor
  restores what this one saved, though a host can open an entry on any branch.
- **Names that differ only in case** are one file in scratch where the filesystem ignores case, so
  restoring one replaces the other's file.
