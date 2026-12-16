# Sessions

This page is the evidence for the harness's storage: the `store` package, its memory and JSONL
backends, the `blob` module's backend on go-storage, the `postgres` module's backend in PostgreSQL,
stored policy rules, sessions, and answers that store what they add. It says what was built, what
each claim rests on, and what isn't shown. The packages' documentation gives the APIs and their
exact contracts ([store](../store/streams.go), [store/jsonl](../store/jsonl/store.go),
[blob](../blob/blob.go), [postgres](../postgres/doc.go), [policy](../policy/stored.go),
[session](../session/sessions.go), [agent](../agent/agent.go)), and
[Architecture](architecture.md#session) describes the design. [Durability](durability.md) covers
what an answer leaves when its process dies, and how the next one continues.
[Artifacts](artifacts.md) covers the files that tools and people save in a session.

Every test named here runs in `mise run check`, except the blob and PostgreSQL backends' runs
against SeaweedFS and PostgreSQL, which `mise run acceptance` runs. Where one needs a model, it uses
a scripted server, and no live model call was made for this page. The rest of evidence item 6, the
measurement of JSONL and PostgreSQL against each other, is
[Store measurement](store-measurement.md).

## Running the walk-through

Run the walk-through to watch these claims hold, offline and without a key:

```sh
go run ./internal/walkthrough "$(mktemp -d)" start
```

Each step is a process of its own and prints the command of the next. The model is a script inside
the process. The directory given holds the JSONL sessions, the policy rules, and the scratch
directories.

| Step | What it shows |
|---|---|
| `start` | The answer stops at a call that no rule allows. |
| `show` | A new process finds the same entries and the waiting call, with the rule "always" would add. |
| `approve` | The answer resumes there. `always` stores the rule first, and `once` doesn't. |
| `ask` | The same request runs unasked after `always`, and stops again after `once`. |
| `branch` | The session moves to an earlier entry. `*` marks the current branch, and the rest stays stored. |
| `ask` | The model names the questions it was sent: only the new branch's. |
| `fork` | A new session holds a copy of the branch, and its scratch is empty. |
| `list` | The store holds both sessions and the rule, and each session has its scratch. |
| `delete`, `list`, `show` | The first session and its scratch are gone, and the fork is whole. |

Each answer prints the entries it stores. They start with `begin` and finish with `end`, and
a `tool start` comes before the output of each call that runs. Branching to the entry of the first
`call` is refused, since that branch would hold the call with neither its output nor its stop.

The same program kills a process inside an answer and continues the session in another
([Durability](durability.md#running-the-walk-through)).

## The store

A stream is append-only, and an append names the position it expects. An append stores its records
whole or not at all, and fails with `store.ErrConflict` when the stream is at another position. A
read is a lazy sequence after a position. A blob is put once, under a key its caller chooses.

`storetest` proves this contract, with one subtest for each behavior: 23 for streams and 10 for
blobs. Both backends pass it (`TestStreams` and `TestBlobs` in each one's `test`). The suite is
itself tested: `TestRunStreamsCatches` and `TestRunBlobsCatches` break the memory backend and prove
that the suite fails.

### The JSONL layout

The directory holds `streams`, `blobs`, and `tmp`. The stream `sessions/1` is the file
`streams/sessions.d/1.jsonl`, and each append is one line:

```json
{"records":[{"kind":"session/item","version":3,"payload":{}}],"position":2}
```

`position` is the stream's position after the append. Since each append is one line, a whole line is
a whole append. `TestLayout` checks the files' paths and contents, and `TestNamesKeptApart` proves
that names chosen to collide are stored apart. No stream name or blob key leads out of the directory
(`TestValidateName` in `store/test`), and neither does a symbolic link inside it
(`TestSymlinkDoesNotEscape`).

### Crashes and failed writes

| Claim | Test in `store/jsonl` |
|---|---|
| An append, a put, and a delete flush to disk before they return | `TestAppendFlushes`, `TestPutFlushes`, `TestDeleteFlushes` |
| No read yields an append before it is flushed | `TestReadWaitsForFlush` |
| A torn last line is skipped by a read and removed by the next append | `TestTornTail` |
| A process killed during an append leaves whole appends, every acknowledged one among them | `TestKilledDuringAppend` |
| A write or a flush that fails is taken back out | `TestWriteFailsPartway`, `TestAppendFlushFails` |
| A put cut short leaves no blob, and the next open removes its leftovers | `TestKilledDuringPut` |
| A damaged whole line is an error, never skipped | `TestCorrupt` |

### Several processes

Each append holds a lock on the stream's file, so several processes may write to one directory.

- A stale append conflicts across processes (`TestConflictAcrossProcesses`).
- Four processes of four writers each, all appending to one stream, lose no record and store none
  twice (`TestWritersAcrossProcesses`).
- When several processes create and delete streams at once, none removes a directory that another
  needs (`TestDirectoriesComeAndGoAcrossProcesses`).
- A store call that waits for a lock returns when its context ends (`TestLockedByAnother`).

## The blob backend

The `blob` module keeps blobs in object storage through any go-storage client, under each key as
its caller gives it ([Architecture](architecture.md#blob)). It passes `storetest`'s 10 blob subtests
over go-storage's Fake, bare and in a started `storage.Store` (`TestBlobsOverFake`,
`TestBlobsOverStore` in `blob/test`), in `mise run check`. The same tests prove that a refused key
or a done context reaches no client, and that the errors of an outage and of an unstarted
`storage.Store` pass through, still matchable.

`TestBlobsOverSeaweedFS` runs the suite over go-storage's `s3` provider against SeaweedFS's S3
gateway in `mise run acceptance`, and skips unless `SEAWEEDFS_ENDPOINT` is set
([Running the acceptance suite](#running-the-acceptance-suite)). On 2026-12-10, with SeaweedFS 4.57
and go-storage's `s3` provider v0.4.0, `mise run acceptance` passed in about 17 seconds.
`TestBlobsOverSeaweedFS` passed all 10 subtests in 0.65 seconds, and nothing was left running
afterwards. A failure forced in the suite printed SeaweedFS's log and exited 1.

## The PostgreSQL backend

The `postgres` module keeps streams in two PostgreSQL tables, through the sqlate session a host
wraps over its pool, and ships the migration set that creates them
([Architecture](architecture.md#postgres)). Its tests in `postgres/test` run over sqlate's scripted
driver in `mise run check`, and prove these claims:

- A refused name, record, or prefix, or a done context, sends no query.
- An append claims its expected position in one transaction, and a unique violation during an
  append matches `store.ErrConflict`.
- Every other error passes through, still matchable; a failed connection matches
  `sqlate.ErrConnectionFailed`.
- `Read` and `List` close each page's rows before the loop body runs.

Three tests run against PostgreSQL in `mise run acceptance`, and skip unless `POSTGRES_DSN` is set
([Running the acceptance suite](#running-the-acceptance-suite)):

- `TestStreamsOverPostgreSQL` runs `storetest.RunStreams` over a fresh database migrated by sqlate's
  `pgtest`.
- `TestMigrationsUpAndDown` applies the set, checks its version and tables, rolls it back to none,
  and applies it again.
- `TestStreamsOverGoDatabase` runs the same suite over a pool built through go-database's `postgres`
  provider and wrapped with `sqlate.Wrap`, after applying the set with `migrate`, as a host would.

On 2026-12-10, with PostgreSQL 19.0 (`postgres:19.0-alpine`) and SeaweedFS 4.57
(`chrislusf/seaweedfs:4.57`), `mise run acceptance` exited 0. `TestStreamsOverPostgreSQL` passed
all 23 subtests in 1.53 seconds, `TestMigrationsUpAndDown` passed in 0.06 seconds, and
`TestStreamsOverGoDatabase` passed the same 23 subtests in 1.47 seconds. Both services were stopped
and removed afterwards.

## Running the acceptance suite

`mise run acceptance` runs the blob and PostgreSQL backends' acceptance tests against real
services. It needs Docker, and is run by hand on a developer's machine:

```sh
mise run acceptance
```

It starts a fresh SeaweedFS and a fresh PostgreSQL with Docker Compose, their data on tmpfs, on
`127.0.0.1` at `SEAWEEDFS_PORT` (8342 by default) and `POSTGRES_PORT` (5447 by default), and waits
on both healthchecks. It then runs `blob`'s tests with `SEAWEEDFS_ENDPOINT` set and `postgres`'s
with `POSTGRES_DSN` set, prints both services' logs if either fails, and stops both services
whatever the result.

## Stored rules

`policy.StoredRules` keeps rules in streams, one for each scope, with two record kinds:
`policy/rule` and `policy/revocation`. A deny in any scope wins, and otherwise the nearest scope
with a matching rule decides (`TestStoredRulesDecideAcrossScopes`). When a scope holds a record that
can't be read, the decision fails, whatever else matches
(`TestStoredRulesUnreadableRecordIsAnErrorWhateverElseMatches`).

The rule from an "always" approval still applies once the store is reopened
(`TestAnAlwaysApprovalOutlivesARestart` in `agent/test`), and in a new process, as the walk-through
shows. A host can still keep its rules in code, as `policy.Rules`.

## Session storage

### Record kinds

A session is the stream `sessions/<id>`. It has twelve record kinds. `session/item` is at version 6,
`session/stop` and `session/pin` at version 2, and the others at version 1.

| Kind | Holds |
|---|---|
| `session/header` | Where the session came from; the stream's first record |
| `session/item` | One item, the only data the model is sent, with a reference to the bytes of each image and clip, and whether it was given as an answer's input; an output also has the entry of the call it answers, the name, type, and size of each artifact it came with, the role that saved them, and whether compaction never clears it |
| `session/response` | One model call's model, usage, and duration |
| `session/usage` | What another request used, such as a summary's or a handoff's, and its model |
| `session/stop` | Calls that wait, asked or suspended, each with its entry |
| `session/begin` | That an answer began |
| `session/tool_start` | That a call's tool is about to run, with its arguments and run key |
| `session/end` | That an answer ended, and how |
| `session/clearing` | The outputs that the model is sent a note in place of |
| `session/checkpoint` | A summary, the first entry kept after it, the newest scratch files, and the estimates before and after |
| `session/pin` | The entry of an item that [compaction](compaction.md#pins) leaves as it is, and a key and a version when a later pin may take its place |
| `session/move` | The entry the current branch now ends at |

Items are stored in Open Responses' shape (`TestItemsAreStoredInOpenResponsesShape`). Every field of
every item type survives storage, encrypted reasoning included (`TestEveryFieldSurvivesStorage`),
and `TestEveryGoAITypeIsTested` fails when go-ai adds a type that no test covers. A record of an
unknown kind or version, or with an unknown JSON member, makes the session unreadable, and is never
skipped (`TestAnUnreadableSession`).

### Images, clips, and artifacts

The bytes of images, audio clips, and [artifacts](artifacts.md) are store blobs, apart from the
entries. An append leaves each image and clip in its item without its bytes, beside its media type
and size. So `Open` and `Read` load no bytes, and an open session holds none
(`TestImagesAndClipsAreKeptApartFromTheirEntries`, `TestAnOpenSessionHoldsNoMedia`,
`TestAnOpenSessionHoldsNoArtifact`). An image given by an `http(s)` URL has no bytes to keep apart.

`Session.Part` returns an image or a clip whole, and `Session.OpenArtifact` opens an artifact.
`Sessions.Part` and `Sessions.OpenArtifact` do the same for an entry that `Sessions.Read` yielded,
with no session open.

**Where they are.** `Sessions.Blobs` names the blob store. When it is unset, `session` keeps the
blobs in files, in a `store/jsonl` store at `.artifacts` beside the sessions' scratch directories,
so `~/agent/<program>/.artifacts` by default. The directory is made when bytes are first stored,
under the rules a scratch directory is (`TestTheDefaultBlobsAreBesideTheScratch`,
`TestADefaultBlobDirectoryThatIsALink`, `TestADefaultBlobDirectoryOfAnotherUser`). This holds
whatever store the streams are in, so a host with PostgreSQL streams keeps its blobs on disk until
it sets `Blobs`, such as to the [`blob` module's](#the-blob-backend). With `Blobs`, `Program`, and
`ScratchDir` all unset, a session still stores text, and an append with bytes is refused with an
error that names the three (`TestMediaWithNowhereToGo`, `TestArtifactsWithNowhereToGo`).

**Keys.** Each blob belongs to one session, entry, and place, so no two sessions share one
(`TestABlobIsNamedBySessionEntryAndPart`):

```text
sessions/<session>/<entry>/part-<n>
sessions/<session>/<entry>/artifact-<n>
```

A child's id is hashed in the key, which keeps the deepest child's within the limit on a key's
length (`TestTheDeepestChildStoresMedia`).

**Order.** An append stores its blobs first and then its records, so no stored entry refers to bytes
that were never put. What can be refused is refused before any blob is put
(`TestWhatCanBeRefusedIsBeforeAnyBlob`). An append that surely stored nothing, such as one that
conflicts, deletes its blobs again. One that may have been stored keeps them
(`TestAFailedAppendKeepsItsBlobsOnlyWhenItMayBeStored`).

**Missing bytes.** Reading bytes the store lacks fails with an error matching
`session.ErrMissingBytes`, and no other failure does. The entry stays readable, and so does the
session. [Images](images.md#how-an-image-reaches-the-model) says what a model reads in place of one.

### Naming a call

An output, a stop, and a tool start name their call by its entry, so calls with the same id, or
alike in everything, are told apart in any order (`TestIdenticalCallsAreToldApartInAnyOrder`). A
record that names an entry wrongly is refused when it is appended, and makes the session unreadable
when it is already stored (`TestAStopAndAnOutputNameAnOpenCall`, `TestOnlyAnOpenCallIsStarted`).

- **A host may leave an output's call unnamed.** The output is then matched by its call id, which
  can't tell calls that share an id apart.
- **A stop may list a call that already waits,** which goes on waiting
  (`TestAStopThatNamesNoEntryDecidesWhichCallsWait` stores what waits again).
- **A host can't leave a stop's calls unnamed.** An append returns a call's entry id, so a host
  stores a call and the stop that lists it in two appends.

### Older versions

A build reads the versions up to its own, and refuses a session that holds a newer record
(`TestAnUnreadableSession`). Every new item is stored at the newest version, so a build that reads
items only to version 5 can't open a session once this one has added an item to it.

Before version 6, an output doesn't say who saved its artifacts, so they are read as the assistant's
(`TestArtifactsOfEarlierVersionsAreReadAsTheAssistants`).

Before version 5, an item doesn't say whether it was an answer's input, so it is read as one that
wasn't (`TestAMessageOfAnEarlierVersionIsReadAsNoAnswersInput`). A pin at version 1 has no key, and
no later pin replaces it (`TestASessionStoredBeforePinsHadKeysReadsAsItDid`).

Before version 4, an output doesn't say whether compaction never clears it, so it may be cleared
(`TestAnOutputOfAnEarlierVersionIsReadAsOneThatMayBeCleared`).

Before version 3, an item holds its images and clips inline, and is read as it is
(`TestInlineMediaOfEarlierVersionsIsRead`), so an open session holds those in memory. A fork copies
their bytes into blobs.

At version 1, items and stops name no entry. Such a session opens and goes on as before, and its
records aren't rewritten (`TestAnOlderSessionIsReadAndGoesOn`). Its outputs and stops are matched to
their calls by the rule they were stored under, which `session.Stop` describes, so the same calls
wait in the same order (`TestAStopThatNamesNoEntryDecidesWhichCallsWait`). `Waiting` returns those
calls with their entries, so what it returns can be appended. A fork copies these items and stops at
version 1. An item whose images or clips move to blobs is copied at version 6 instead, marked as
older, so its output is still matched by the older rule
(`TestAnOlderOutputKeepsItsRuleOnceAForkKeepsItsImageApart`).

A branch may hold older records and then newer ones. The older ones decide which calls are open and
which of them wait, and the newer ones go on from there by the current rule, an output that names no
call included (`TestNewerRecordsGoOnFromWhatAnOlderTurnLeft`).

### The tree

Every record but the header and the moves is an entry, with an id and a parent. The current branch
ends at the last entry appended, unless a later move names another.

- Moving back and appending makes a branch, and moving before the first entry starts a new root
  (`TestMoveMakesBranches`).
- A move that would leave a call with no output, and not waiting, is refused
  (`TestMoveWouldLeaveACallUnanswered`).
- Another process finds the same items and waiting calls, and a reader catches up from a position
  (`TestReopenInAnotherProcess`, `TestReadCatchesUpFromAnyPosition`).
- Once anything else appends to the session's stream, a `Session` opened before that stores nothing
  more (`TestAStaleSession`).

### Forks and children

A fork copies the path to an entry into a new session, in one append (`TestAForkIsOneAppend`). It
may be in another store (`TestForkCopiesThePathIntoAnotherStore`). Copied entries are marked, so
usage summed over sessions counts each request once (`TestUsageIsCountedOnceAcrossForks`). The
fork has its own copies of the path's blobs, so deleting either session leaves the other's
(`TestAForkIntoAnotherStoreHasBlobsOfItsOwn`). Bytes missing from the source are missing from the
fork too (`TestAForkCopiesWhatCannotBeKeptApart`).

A child starts empty, names the call that started it, and is stored at `sessions/<parent>/<child>`.
Starting one writes nothing to its parent's stream (`TestAChildLivesUnderItsParent`,
`TestAStaleSessionStartsChildrenAndADeletedOneDoesNot`).

### Deletion and scratch

Deleting a session deletes its descendants first, each one's scratch and then its blobs before its
stream, and never its forks (`TestDeleteTakesDescendantsAndNothingElse`,
`TestDeleteRemovesBlobsBeforeTheirStream`). After a failure partway, deleting again finishes it
(`TestAnInterruptedDeleteCanBeFinished`). An unreadable session can be deleted too, with the blobs
that its readable records name (`TestDeleteRemovesTheBlobsOfAnUnreadableSession`,
`TestDeleteTakesACorruptStream`). When the store fails to read the stream, nothing more is deleted,
since the blobs couldn't be found afterwards (`TestDeleteKeepsAStreamTheStoreFailsToRead`).

Each session has a scratch directory of its own (`TestEachSessionHasItsOwnScratch`), made again when
it is missing (`TestScratchIsMadeAgainWhenMissing`). It can also be opened only if it exists, which
makes nothing (`TestExistingScratchMakesNothing`). Deleting follows no link out of scratch
(`TestDeleteFollowsNoLinkOutOfScratch`).

By default scratch is `~/agent/<program>/<session>`
(`TestTheDefaultScratchIsUnderTheHomeDirectory`). An `~/agent` that others can read is used as it is
(`TestAnAgentDirectoryOthersCanRead`). The default is refused when another user owns part of it,
could read it, or could replace it (`TestADefaultScratchOfAnotherUser`,
`TestADefaultScratchAnotherUserCouldReach`). With no home directory, opening scratch fails, and so
does deleting the session, so no scratch is left behind unseen (`TestNoHomeDirectory`). With neither
a program's name nor a location set, only opening fails (`TestASessionWithNoScratchLocation`).

## What an answer stores, and when

An answer stores each step before it goes on: the input ahead of a model call, the complete reply
before any of its tools run, and then each call's start and output. An `agent.Appended` event with
the stored entries follows each append, unless the answer was cancelled.
[Durability](durability.md#what-is-stored-and-when) gives the steps in full, the appends they take,
and how an answer's end is stored.

- The items of ended background tasks and the host's input, with the pins the host gave it, are
  stored in one append, then each [compaction](compaction.md), and then each `BeforeModel` hook's
  items, pins, and usage, each in an append of its own. Each item of the host's input is marked as
  input, a [chosen skill's](skills.md#a-persons-choice) load among them, and a hook's or a task's
  isn't. A model call that fails loses none of them, and running again sends them once
  (`TestInputIsStoredAheadOfTheHooksItemsAndAFailedCallLosesNone`).
- A stopped answer resumes in another process (`TestResumeInAnotherProcess`). A resume over a
  session that has since moved on runs no tool (`TestAStaleResumeRunsNothing`).

### Arguments that aren't an object

A model can call a tool with arguments that aren't a JSON object, such as an array or a truncated
object. The call is refused and stays in the session, so every later request holds it. The agent
sends such arguments inside an object, such as `{"invalid_arguments":["x"]}`. Only the request
changes, never the stored call, and the check that refuses the call reads the arguments as stored.
The session holds a model's arguments as it sent them when they are valid JSON, and as a JSON string
of their text when they aren't, so a truncated `{"q":` is stored as `"{\"q\":"`.

`TestArgumentsThatAreNotAnObjectAreSentInOne` proves this on the wire over Chat Completions,
Responses, and Messages. It covers calls from the model, the session's history, and the host. An
object is sent unchanged, and the same arguments are always sent as the same bytes, so a wrapped
call doesn't change a prompt's prefix between requests. No live endpoint was asked whether it
refuses arguments that aren't an object.

## Known limits

- **Power loss isn't tested.** The tests kill processes and prove that each flush is made. They
  don't cut the power, so what a disk keeps then rests on its honoring the flush.
- **A JSONL catch-up parses the file from its start.** `Sessions.Read` yields only the records after
  a position, but the backend parses every line before them, unless nothing is new.
- **Children nest at most twelve deep,** the depth at which a stream's name reaches its limit
  (`TestChildrenNestAsDeepAsNamesAllow`).
- **Nothing finds a blob no entry names.** A process that dies between an append's blobs and its
  records leaves them, and so does an append whose outcome is unknown and that wasn't stored.
  Deleting the session doesn't remove them, and nothing sweeps for them.
- **Moving `Sessions.Blobs`, `Program`, or `ScratchDir` leaves the bytes behind.** They are looked
  for only where the settings say, so those stored under others are missing.
- **There is no default scratch off Unix,** where the default directory's owner can't be checked.
  The host sets `Sessions.ScratchDir`.
- **The JSONL backend needs `flock`,** so it doesn't open on Windows. Neither do the default blobs,
  and the host sets `Sessions.Blobs`.
- **A cancelled call can leave a goroutine waiting on a JSONL file's lock.** The call returns when
  its context ends, but the goroutine waits until the process holding the lock lets go, and then
  closes the file. Many cancelled calls against one stuck process pile up.
- **Every policy decision reads every scope.** Nothing is cached, and the cost isn't measured.
- **Input the endpoint refuses stays on the branch,** since it is stored ahead of the call. Every
  later answer sends it again until the host moves back before it with `Session.Move`.
- **The PostgreSQL backend needs a UTF-8 database.** It stores payloads as `json`, since the store's
  contract keeps every character of a string and `jsonb` refuses U+0000
  ([Architecture](architecture.md#postgres)).
