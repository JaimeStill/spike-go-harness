# Artifacts

This page is the evidence for artifacts, evidence item 18. An artifact is a named file that a tool
saves in the session, such as a report, kept apart from the model's context and from scratch. The
page says how a tool saves one, how versions are numbered, how a model revises one over several
turns, how a host reads them, what proves each claim, and what isn't shown.

The package documentation gives the exact contracts: the doc comments of `Artifact`, `Artifacts`,
and `Call` in [tool.go](../tool/tool.go), of `Artifact`, `Artifacts`, and `OpenArtifact` in
[session/artifact.go](../session/artifact.go), of `Agent.Run`, "Artifacts", in
[agent.go](../agent/agent.go), and of `Toolkit.Artifacts` in
[toolkit/artifact.go](../toolkit/artifact.go). [Architecture](architecture.md#artifact) describes
the design.

Every test named here runs in `mise run check`, with a scripted model where it needs one, and is in
`agent/test` unless the page says otherwise.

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
  a copy. `name` is the file's own unless the model gives one. `media_type` comes from the
  extension, or else from the bytes, unless the model gives one.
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

## Pages

An HTML page or an SVG is text, and a host shows it as it shows any text unless it renders it. A
host that renders one in a browser uses web-components' `sl-artifact-viewer` with `preview` set, and
sends the policy that the element asks for. web-components' [Rendering HTML and
SVG](https://github.com/standards-lab/web-components/blob/52026ce0f547/docs/components.md#rendering-html-and-svg)
gives the frame's rules: what a page can reach, when its scripts run, and what a running page can
still do.

**A page holds all it needs.** A rendered page loads nothing from outside its file, and its scripts
run only once a person asks. `save_artifact`'s description tells the model so: a page keeps its
styles, scripts, and fonts inside it, its images as `data:` URLs, and reads well before its scripts
run. When a file saved as `text/html`, `application/xhtml+xml`, or `image/svg+xml` refers to
anything outside it, the output reads a note ahead of the agent's line:

```text
Expect this outside reference not to load when the file is opened: "chart.png". Put what the file needs inside it, images and fonts as data: URLs, and save it again.
```

The note names the first five references and counts up to 100. It is a hint and not a control: it
doesn't see what a script loads as it runs. The file is saved either way, and a rerun gives the same
note.

**Libraries.** A host whose viewer lets a running page load libraries from some sites lists them in
`toolkit.Permissions.Libraries`, and gives its viewer the same list:

```go
libraries := []string{"https://cdnjs.cloudflare.com/ajax/libs/"}
kit, err := toolkit.New(toolkit.Permissions{Libraries: libraries})
```

`save_artifact` then names the sites to the model, and its note leaves out the scripts, module
imports, import map addresses, stylesheets, and `@font-face` fonts under one. It still names an
image, media, or a frame from a listed site, and everything in an SVG, which renders as an image and
runs nothing. `New` refuses an entry that isn't https with a host and at most a path. With no list,
the model is told that a page loads nothing from outside it.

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

Every session has the two tools. The thread links each artifact under the output that saved it, a
link opens a viewer with the versions and a download, and the Artifacts button lists the current
branch's, with a search. The viewer renders HTML and SVG, and runs a page's scripts once a person
asks. [Lab](lab.md#artifacts) gives its rules and tests, and [its
walk-through](lab.md#an-artifact-saved-and-revised) the steps to try by hand.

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
| It finds the name and the type | `TestTheNameAndTypeOfASavedFile` (`toolkit/test`) |
| A wrong name or version is told what there is | `TestWrongNamesAndVersions` (`toolkit/test`) |
| A restore replaces only a regular file in scratch, and leaves it whole when it fails | `TestRestoreReplacesOnlyAFileInTheSpace`, `TestARestoreThatFailsLeavesTheFile` (`toolkit/test`) |
| After a crash a save runs again and a restore doesn't | `TestAfterACrashASaveRunsAgainAndARestoreDoesNot` (`toolkit/test`) |
| A host's rules match a save by its path and a restore by its name | `TestAHostsRulesNameAnArtifact` (`toolkit/test`) |
| Neither an open session nor an answer holds a stored artifact | `TestAnOpenSessionHoldsNoArtifact` (`session/test`), `TestAnAnswerHoldsNoArtifactItStored` |
| A session's artifacts are deleted with it, and a fork's copies stay | `TestArtifactsBlobsAreStoredWithTheirEntryAndDeletedWithTheirSession` (`session/test`) |
| The model is told that a page must hold all it needs, and which libraries it may load | `TestTheModelIsToldThatAPageStandsAlone`, `TestTheModelIsToldTheListedLibraries` (`toolkit/test`) |
| A page's or an SVG's outside references are noted, each kind, and nothing that loads from inside | `TestSaveNotesEachKindOfOutsideReference`, `TestSaveNotesNothingThatLoadsFromInside` (`toolkit/test`) |
| The note leaves out what a listed library covers, and a bad entry is refused | `TestTheNoteLeavesOutListedLibraries`, `TestNewRefusesAPathItCantPlace` (`toolkit/test`) |
| The note is short and safe to read, and a hostile file is scanned in bounded time and memory | `TestTheNoteIsShort`, `TestTheNoteIsSafeToRead`, `TestAHostileFileIsScannedInBoundedTimeAndMemory` (`toolkit/test`) |
| The note comes before the version's line, and a rerun repeats it | `TestTheNoteComesBeforeTheVersionAndARerunRepeatsIt` (`toolkit/test`) |
| A missing file stops only its own opening, and is told from any other failure | `TestAMissingArtifactStopsNothingElse` (`session/test`), `TestACallTellsMissingBytesFromAnotherFailure`, `TestMissingBytesAreSaidAndTheOthersRestore` (`toolkit/test`) |

## What isn't shown

**No live model has used the two tools.** The tests call them from a script, so how well a real
model saves, restores, and revises isn't shown.

## Known limits

- **An artifact is held whole in memory as its tool saves it,** since `tool.Artifact` takes bytes
  and not a reader. Opening one streams it.
- **The branch is the only record of what was saved.** A model on another branch neither lists nor
  restores what this one saved, though a host can open an entry on any branch.
- **Names that differ only in case** are one file in scratch where the filesystem ignores case, so
  restoring one replaces the other's file.
