# Artifacts

This page is the evidence for artifacts, evidence item 18. An artifact is a named file that a tool
saves in the session, such as a report, kept apart from the model's context and from scratch. The
page says how a tool saves one, how versions are numbered, how a model revises one over several
turns, how a host reads them, how a host gives a type of file its own rules, what a slide deck and a
whiteboard are, how a live model did with both, what proves each claim, and what isn't shown.

The package documentation gives the exact contracts: the doc comments of `Artifact`, `Artifacts`,
and `Call` in [tool.go](../tool/tool.go), of `Artifact`, `Artifacts`, and `OpenArtifact` in
[session/artifact.go](../session/artifact.go), of `Agent.Run`, "Artifacts", in
[agent.go](../agent/agent.go), of `Toolkit.Artifacts` in
[toolkit/artifact.go](../toolkit/artifact.go), of `Type` and `Types` in
[artifact/types.go](../artifact/types.go), of `HTML`, `XHTML`, and `SVG` in
[artifact/web.go](../artifact/web.go), and of `Type` in
[documents/slides](../documents/slides/slides.go) and
[documents/canvas](../documents/canvas/canvas.go). [Architecture](architecture.md#artifact)
describes the design.

Every test named here runs in `mise run check`, with a scripted model where it needs one, and is in
`agent/test` unless the page says otherwise. [The live run](#the-live-run) is made by hand.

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
scratch lacks the file, as in a fork or after a host's sweep, or when it wants an earlier version.

**A restore overwrites.** It replaces the scratch file of that name, and changes that weren't saved
are lost. It writes nowhere else, and refuses a link, a directory, or a special file of that name.

Both tools declare that they are confined, so `policy.Default` runs them unasked. Only
`save_artifact` is replay-safe. A save that was cut off stored nothing, so a rerun makes the only
version. A restore that runs again would write over what changed in the file since, so after a crash
the model reads that the call was interrupted, and may call it again.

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

A type gives one kind of file its own rules: how its files are named, what a model is told before it
writes one, what is checked as one is saved, and how one is shown. The package `artifact` holds
`Type` and the list a host registers, and `agent` knows nothing of either. A type has a media type
and, each optional:

- **`Suffix`**, the end of its files' names, such as `.slides.md`.
- **`Create`**, one line that tells a model how to make one.
- **`Check`**, which refuses a file with the reason, or gives a note about one that is saved.
- **`Show`**, which makes an HTML page of a file.

`artifact.NewTypes` builds the list, and a host gives the same list to `Toolkit.Artifacts` and to
whatever shows the files. It refuses a list, naming the entry by its place, for a media type or a
suffix that isn't one, a `Create` that isn't one line, and a media type or a suffix given twice.

Five types are built. `artifact` has `HTML`, `XHTML`, and `SVG` ([Pages](#pages)). The nested module
`documents` has the [slide deck](#slide-decks) and the [whiteboard](#whiteboards), apart from the
base module because it reads Markdown with goldmark.

### Finding a file's type

`save_artifact` settles the media type in this order:

1. The one the model gives.
2. With none, that of the longest registered suffix that the artifact's name ends in, then the
   file's name, ignoring case.
3. With none again, the one for the file's extension, then one from its first bytes.

A media type is of a registered type when it has the same type and subtype and all of that type's
parameters. Others, such as `charset`, change nothing. One that lacks a parameter takes it from a
matching suffix, so `talk.slides.md` given as `text/markdown` is saved as
`text/markdown; variant=slides`. The doc comment of `Types.MediaType` gives the rest.

### The check

`save_artifact` runs the type's check on every save, before anything is stored:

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
- **Another tool's artifact** is stored with the type that tool gave it, and no check runs, whatever
  is registered.
- **A file saved earlier** keeps its media type, and is neither typed nor checked again. A host
  matches a type to it as it shows it, so one whose type is no longer registered shows by its media
  type alone: a deck as Markdown, a whiteboard as JSON.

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

func palette() artifact.Type {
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

The host registers it beside the others, and gives the list to the tools:

```go
types, err := artifact.NewTypes([]artifact.Type{artifact.SVG(), slides.Type(), palette()})
if err != nil {
	return err
}
tools := kit.Artifacts(types)
```

To show an artifact, it finds the type with `types.Match(version.Type)`. When that type has a
`Show`, it calls it on the bytes and gives the page to a sealed frame, such as the one
`sl-artifact-viewer` makes from its `page` property ([A page the host
makes](https://github.com/standards-lab/web-components/blob/8dd682e06642/docs/components.md#a-page-the-host-makes)).

- **A model wrote the file, so treat it as hostile.** `Show` escapes whatever it copies into the
  page. Both functions bound the file's size and the work one can cause.
- **An error is an instruction.** The model reads it and tries again, so it names the part at fault
  and says what to write instead.
- **`Show` refuses what `Check` refuses,** since it also meets files that no check has seen.
- **`Show` may panic,** so a host keeps the panic to that one page, as [the
  lab](lab.md#the-files-urls) does.
- **Make the page as it is opened, and don't store it.** A better `Show` then reaches old files.

A type whose file is a layout and not a text, as a whiteboard is, needs more:

- **A format its `Create` can teach in one line.** The whiteboard's gives every field a node needs,
  and how to size and space the nodes.
- **Errors that name a part by its id,** or by its place when it has none.
- **Limits on what is drawn as well as on bytes:** how many parts, how far out, and how large a
  page.
- **All its layout done in Go.** The page has no script, and Go can't measure text, so a text longer
  than its node scrolls inside it.
- **Words for what only a drawing shows.** Each edge of a whiteboard is also a sentence for a screen
  reader.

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
- **What is refused.** A deck with no content, over 500 kB, over 500 slides, or that isn't UTF-8,
  and one that would take too long to draw.
- **What is noted.** Images that won't show, the first five by name.

An empty slide is allowed, and isn't noted.

## Whiteboards

A whiteboard is `application/vnd.jsoncanvas+json`, in a file named `.canvas`. It is [JSON Canvas
1.0](https://jsoncanvas.org/spec/1.0/), the format Obsidian writes: nodes, each with a place and a
size in pixels, and edges that join them.

- **What shows.** The board at its own size, scrolling inside the frame: texts as Markdown, groups
  with their labels, links, colors, and curved edges with arrows and labels. A file shows as its
  path alone. Edges don't steer around nodes, and pass under them.
- **What is refused.** Broken JSON, a field that is missing or wrong, an unknown kind of node, an id
  given twice, an edge to a missing node, over 500 kB, over 2,000 nodes and edges, and a position or
  a size past a million. So is a board that would take too long to draw.
- **What is noted.** Images that won't show, a group's background image, and a color the format
  doesn't have.

Fields the format doesn't name are allowed. Edges may form a cycle, and one may join a node to
itself.

**Layout isn't checked.** Nodes may cover each other, lie outside their group, or be too small for
their text, and [the live run](#how-the-boards-look) has examples of each.

### Untrusted content

The same holds for decks and whiteboards. HTML in the Markdown shows as text. Only `http`, `https`,
and `mailto` links work, and only `data:` images show. The page has no script, loads nothing, and
carries a policy of its own that says so. A file within the limits is checked and drawn in bounded
time and memory, however it is written.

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
the output reads a note ahead of the agent's line:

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
runs nothing. `HTML` and `XHTML` refuse an entry that isn't https with a host and at most a path.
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

Every session has the two tools, with all five types registered. The thread links each artifact
under the output that saved it, a link opens a viewer with the versions and a download, and the
Artifacts button lists the current branch's, with a search. The viewer renders HTML and SVG, runs a
page's scripts once a person asks, and shows a deck or a whiteboard as the page its type makes.
[Lab](lab.md#artifacts) gives its rules and tests, and its walk-through the steps to try by hand,
for [any artifact](lab.md#an-artifact-saved-and-revised) and for [a deck and a
whiteboard](lab.md#a-slide-deck-and-a-whiteboard).

## The live run

One run was made on 2026-12-16 with go-ai v0.7.0, on Torii's `agent` alias over Responses. Each
session had the toolkit's file and artifact tools, with the five types registered and no library
listed. Reasoning effort was medium, with at most 1,024 output tokens a reply and 14 model calls an
answer. The rule was set before the first request: no fault of the harness, and at least 4 hits of 5
in each scenario.

Each session asks for a slide deck or a whiteboard in plain words, with four or five facts, and for
it to be saved as an artifact. A second message then asks for one change. No message names a file
format, a suffix, or a media type. Two scenarios were each run in five sessions on other facts,
after one pilot of each that isn't counted:

| Scenario | Hits | Requests | Input tokens | Of them cached | Output tokens |
|---|---|---|---|---|---|
| A slide deck, made and then revised | 5 of 5 | 36 | 78,870 | 70,400 | 4,620 |
| A whiteboard, made and then revised | 5 of 5 | 39 | 102,599 | 87,616 | 8,518 |

A hit is two versions of one name, one from each answer, both of the type asked for. The second
passes its check, and its page holds every fact and the change, which the first version's page
doesn't. A save that was refused and then made right counts.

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
person can't see. The second versions were opened in Chrome 159 afterwards.

### How the decks look

All five read well as slides. The faults are in what they say:

| Deck | Slides | What nobody asked for |
|---|---|---|
| A library's summer program | 7 | A closing slide of thanks |
| A new tram line | 4 | "Connects key points across the city", "Simple flat fare for all passengers" |
| A bird station's volunteers | 7 | A slide of tips, such as "Handle nets gently", and "Reach him via email or phone" |
| A bakery's year | 7, the last one empty | "Prime location in Fjellgata boosting foot traffic" |
| A bridge's repair | 4 | A timetable by week, with detours and signs in place |

**Four of the five state things that nobody gave,** as facts and beside the true ones. The empty
slide comes from a `---` after the last slide. The pilot's second version had one too, in the
middle, from a `---` given twice.

### How the boards look

The type's line asks for 100 pixels between nodes, 40 inside a group's edges, and nodes sized for
their text. No board kept the 100, and **four of the five are weak to look at:**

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

**A next step to weigh is a check that notes overlaps, nodes outside their group, and nodes too
small for their text.** The model would read the note and could save again. It isn't built.

To run it again, set the variables as [Requests](requests.md#running-the-live-tests) says:

```sh
mise run integration documents -run MadeAndRevised
mise run integration documents -run '^TestAWhiteboardIsMadeAndRevised$'
```

A miss doesn't fail a test, and the log counts the hits. A fault of the harness fails it. Each run
keeps its files, with the page of each, under `.agent/state/documents-live`.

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
| A board is drawn at its own size, each node in its place, with its colors readable | `TestNodesAreDrawnInOrderAtTheirOwnPlaceAndSize`, `TestThePageIsAsLargeAsWhatIsDrawn`, `TestColorsAreDrawnSoThatTextAndLinesCanBeRead`, `TestASparseBoardIsSmallAndSaysWhereItsNodesAre` (`documents/canvas/test`) |
| Edges have their sides, arrows, labels, and sentences, a cycle and a node joined to itself included | `TestAnEdgeJoinsTheSidesItNamesOrTheNearest`, `TestAnEdgesArrowsAndItsSentence`, `TestLabelsOfOneLineDontCoverEachOther`, `TestACycleAndASelfEdgeAreDrawn` (`documents/canvas/test`) |
| In both, HTML is text, only web and mail links work, and the page has no script and loads nothing | `TestHTMLShowsAsTextAndCommentsDont`, `TestOnlyDataImagesShow` (`documents/slides/test`), and `TestOnlyWebAndMailLinksAreFollowed`, `TestThePageHasNoScriptAndLoadsNothing` in both packages' tests |
| A hostile file is refused or drawn in bounded time | `TestAHostileDeckIsRefused`, `TestADenseDeckIsDrawnInTime`, `TestAMostNestedListIsDrawn` (`documents/slides/test`), `TestAHostileBoardIsRefused`, `TestADenseBoardIsDrawnInTime` (`documents/canvas/test`) |
| A missing file stops only its own opening, and is told from any other failure | `TestAMissingArtifactStopsNothingElse` (`session/test`), `TestACallTellsMissingBytesFromAnotherFailure`, `TestMissingBytesAreSaidAndTheOthersRestore` (`toolkit/test`) |

## What isn't shown

- **A live model restoring an artifact.** In the live run the file was always still in scratch, so
  no session called `restore_artifact`.
- **Other models and formats, and longer work.** The run is one alias over Responses, with short
  files and one change to each.
- **A live model making a page, or mending a file after a note.** The run asked for neither, and no
  note was given.
- **A browser other than Chrome.** The pages of decks and whiteboards have been tried in no other.
- **A screen reader.** The pages are labelled for one, and none has read them.

## Known limits

- **A whiteboard's layout isn't checked** ([How the boards look](#how-the-boards-look)).
- **A node too small for its text can't be read whole by eye.** The text scrolls inside the node.
- **A deck's empty slide isn't noted.**
- **An artifact is held whole in memory as its tool saves it,** since `tool.Artifact` takes bytes
  and not a reader. Opening one streams it.
- **The branch is the only record of what was saved.** A model on another branch neither lists nor
  restores what this one saved, though a host can open an entry on any branch.
- **Names that differ only in case** are one file in scratch where the filesystem ignores case, so
  restoring one replaces the other's file.
