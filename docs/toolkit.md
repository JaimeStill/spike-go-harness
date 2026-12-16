# Toolkit

This page is the evidence for the standard toolset, evidence item 10: six file tools, an image tool,
two artifact tools, and a command tool that a host gives an agent, held to one set of permissions.
It says what the toolkit is for, what proves each claim, and what isn't shown.
[Images](images.md#fs_view) covers the image tool, `fs_view`, and
[Artifacts](artifacts.md#revising-an-artifact) the artifact tools, `save_artifact` and
`restore_artifact`. The module's documentation gives the exact contracts:
[toolkit/doc.go](../toolkit/doc.go), and the doc comments of `Permissions` and `New` in
[toolkit.go](../toolkit/toolkit.go) and of `Command` in [command.go](../toolkit/command.go).
[Architecture](architecture.md#toolkit) describes the design.

The toolkit isn't a container. It limits what its own tools reach, and the host program still runs
with every permission its user has.

The toolkit calls a session's scratch directory ([Scratch](architecture.md#scratch)) its space, and
so does this page.

The tests named here run in `mise run check`. The toolkit's are in `toolkit` and `toolkit/test`, and
the sandbox's are in `toolkit/internal/sandbox` and its `test` directory. The live runs are in
`toolkit/integration`, and run only by hand.

## What the toolkit is for

Without real tools, nothing shows whether the harness can do useful work. A command tool also needs
limits beyond policy: policy decides whether a call runs, not what a running command can touch. The
harness's own features are Go code. An installed program is something the model uses, never
something the harness depends on. So the sandbox is the toolkit's own Go code and kernel calls, not a
container per session, bubblewrap, or go-landlock.

## Running it

Rehearse every live scenario offline, with no key, from a script played by a loopback server. The
tools and the sandbox are real; only the model is scripted:

```sh
scripts/integration.sh toolkit -standin
```

It first proves that no tool can read the user's files, then runs each scenario's script and checks
the outcome. Its ledger and results are temporary. With a key, `mise run integration toolkit` sends
the same scenarios to the gateway, as [Requests](requests.md#running-the-live-tests) says:

```sh
export AI_AGENT_BASE_URL=http://gb10-2:3000/agent/v1
export AI_FRONTIER_BASE_URL=http://gb10-2:3000/frontier/v1
mise run integration toolkit -run '/agent'
mise run integration toolkit -run 'TestFixAScript/frontier'
```

The tier also holds three image scenarios, which [Images](images.md#the-live-runs) covers.

## The permissions

A host gives `toolkit.New` one `Permissions` value: `Restrict` and `Write` (paths), `Network` (on or
off), and `Env` (variable names). It governs the file tools, `fs_view`, the artifact tools, and the
commands alike, and one toolkit may serve any number of agents and sessions.

`Toolkit.Artifacts` also takes the types of artifact the host registers, which tell `save_artifact`
how to type, check, and describe files ([Artifacts](artifacts.md#types)). They grant no permission.
The zero `artifact.Types` holds none.

| Claim | Proven by |
|---|---|
| Reads are open; writes and deletes work only in the space and the `Write` places | `TestReadsAreOpenAndWritesAreNot` |
| Every credential location is restricted, and so are `~/agent` and other sessions' spaces | `TestEveryCredentialLocationIsRestricted`, `TestAnotherProgramsSessions` |
| `Restrict` wins over `Write`; the space stays open under a `Restrict` that holds it | `TestRestrictWinsOverWrite`, `TestTheSpaceStaysOpen`, `TestARestrictedPlaceInTheSpace` |
| A missing place is restricted once it exists | `TestAMissingPlaceIsRestrictedOnceItExists` |
| `fs_view` is held to the same permissions | `TestViewHoldsToThePermissions` |
| `save_artifact` is held to them too, and `restore_artifact` writes only in the space | `TestSaveHoldsToThePermissions`, `TestRestoreReplacesOnlyAFileInTheSpace`, `TestRestoreHoldsToARestrictedPlaceInTheSpace` |
| A path `New` can't place, an `Env` entry that isn't a variable's name, and a missing home directory are refused | `TestNewRefusesAPathItCantPlace`, `TestNewNeedsAHome` |
| Commands and file tools agree on every path, at another mount too | `TestCommandsAndFileToolsAgree`, `TestCommandsAndFileToolsAgreeAtAnotherMount` |
| With the network off a command opens no socket, and with it on only internet ones | `TestACommandReachesTheNetworkOnlyWhenPermitted`, `TestSocketFamilies`, `TestTheNetworkWorksWhenItIsOn` |
| No command reaches a Unix socket, such as Docker's, systemd's, D-Bus's, or ssh-agent's, with the network off or on, nor does a descendant that detached itself | `TestUnixSocketEscapes` |
| A command gets a basic environment and the variables `Env` names | `TestACommandsEnvironment` |
| By default policy, the file tools and commands with the network off run unasked, and commands with it on ask | `TestAnAgentUsesTheFileToolsWithoutAsking`, `TestPolicyDecidesCommands` |
| A host's rules still ask or deny | `TestAHostsRulesStillDecide` |

## How path safety works

A file tool walks a path one name at a time from a directory it holds open as an `os.Root`. It
resolves each link itself, judges each name against the permissions, and then confirms that what it
opened is what it judged. It works in the directory it holds, so a link, or a directory swapped for
one while the call runs, can't lead past a permission. A restricted place is matched by its path and
by its file identity, so another mount of it, or a hard link made to it, is restricted too. The tools
run in the host's process, so they refuse `/proc` and `/dev/fd` by every route, and open only regular
files and directories.

| Claim | Proven by |
|---|---|
| A link, a link in a parent, or `..` can't lead past a permission | `TestALinkCantLeadToARestrictedFile`, `TestALinkInAParentCantLeadPastAPermission`, `TestDotDotCantLeadPastAPermission` |
| A file or directory swapped for a link while calls run is caught | `TestAFileSwappedForALinkWhileCallsRun`, `TestADirectorySwappedForALinkWhileCallsRun`, `TestADirectorySwappedForALinkWhileWritesRun`, `TestWhatIsSwappedInAsItIsOpened` |
| `/proc` is refused by every route, mounted elsewhere too | `TestProcIsRefusedByEveryRoute`, `TestProcMountedElsewhere` |
| A pipe, socket, or device is refused without waiting | `TestAnythingButARegularFileIsRefusedWithoutWaiting`, `TestAPipeSwappedInWhileCallsRun` |
| A write replaces a file whole, and a file changed during an edit is left alone | `TestWriteReplacesAFile`, `TestAFileChangedDuringAnEditIsLeftAlone` |
| Long output shows its start and end and says how to read the rest; invalid UTF-8 is replaced | `TestALongReadShowsItsStartAndEndAndHowToGetTheRest`, `TestBytesThatArentUTF8AreReplaced` |

## How the kernel holds a command

`Toolkit.Command` returns `run_command`, or the reason there can't be one. The command runs in bash, or
sh, exactly as the model wrote it, starting in the session's space.

- **Landlock** limits what the command reads and writes, which processes it may signal, and its
  access to other processes. Its rules are made from the same places the file tools judge.
- **A system-call filter** refuses sockets, except internet ones with the network on, and io_uring,
  keyrings, System V and POSIX IPC, 32-bit calls, and user namespaces. It refuses with an error and
  never kills. Sockets are the filter's, not Landlock's, since Landlock's network rules missed
  multipath TCP.
- **A supervisor** runs each command. It is a copy of the host's process, forked directly from the
  host without running another program, and named `sandbox`. It reaps every descendant, however it
  detached itself, records the result in a file beside the sessions' spaces where no command reaches,
  and stops everything as the answer ends. It outlives the host, so a host that dies leaves the
  command running to be collected.

Both limits hold everything the command starts, for good. Where the kernel can't apply them, `Command`
fails with the reason, the file tools still work, and nothing runs unconfined
(`TestNothingRunsWhereTheKernelCantHoldIt`, `TestWithoutTheKernelsSupportThereIsNoCommandTool`,
`TestAKernelThatCantHoldACommandSaysWhy`).

| Claim | Proven by |
|---|---|
| A command can't write, delete, or rename outside its places, by any route | `TestFileEscapes`, `TestWhatTheLimitsPermit` |
| One command can't widen the next one's limits | `TestACommandCantRedirectTheNextOnesLimits` |
| A command can't signal or trace the host, its supervisor, another run, or another process, take their descriptors or change their resource limits, nor read their environment or memory | `TestEscapesToTheHostAndTheSupervisor`, `TestEscapesToAnotherRun`, `TestEscapesToAnotherProcess` |
| Every escape is refused with the network off and on, from the command and from a descendant that detached itself. The same attempt succeeds unconfined, except as the next row says | The `network off` and `network on` subtests of `TestFileEscapes`, `TestUnixSocketEscapes`, `TestAClosedPlaceIsKnownByItsIdentity`, and the three above, each with a `from the command` and a `from a detached descendant` subtest; in `TestEscapesToTheHostAndTheSupervisor`, those whose names end `refused by confinement` |
| The supervisor is undumpable, so it refuses some processes that confinement doesn't hold. An unconfined process of the user can't read its environment, memory map, or open files. Its own parent, the host, can't read its memory, trace it, or take its descriptors, though Yama lets the host do all three to a dumpable child. The command and its detached descendant are refused all six | The subtests of `TestEscapesToTheHostAndTheSupervisor` whose names end `refused as it is undumpable`, with their `from its parent, which may trace a dumpable child` controls for the last three, and `TestTheSupervisorKeepsLittleOfTheHost` |
| It inherits no descriptor of the host's | `TestNoDescriptorOfTheHostsIsInherited` |
| The supervisor keeps little of the host, and leaves the host's own children alone | `TestTheSupervisorKeepsLittleOfTheHost`, `TestTheHostsOwnChildrenAreUndisturbed` |
| Stopping ends a descendant that detached itself, and one that keeps replacing itself | `TestStopEndsADescendantThatDetachedItself`, `TestStopEndsACommandThatKeepsReplacingItself` |
| Every way an answer ends stops its commands; a cancelled call stops its command before it returns | `TestEveryWayAnAnswerEndsStopsItsCommands`, `TestACancelledCallStopsItsCommandBeforeItReturns` |
| A command still running is followed in its log; long output is shortened and its log kept | `TestACommandStillRunningIsFollowedInItsLog`, `TestLongOutputIsShortenedAndItsLogKept` |
| Signals that arrive as commands start don't break them | `TestSignalsWhileCommandsStart` |

### Why the supervisor is forked from the host

Forking the supervisor directly from the running host means a host adds nothing to its `main`. It has
two costs:

- **Code that runs without Go's runtime.** Between the fork and the command's start, the child is a
  copy of a multi-threaded Go program with one thread. About 250 lines of
  [raw.go](../toolkit/internal/sandbox/raw.go) run there: raw system calls only, with no allocation,
  stack growth, or write barrier, and every signal blocked. Go doesn't officially support running Go
  code in such a child.
- **A start time that grows with the host's memory,** since the fork copies the host's page tables.

These were rejected:

- **A second run of the host's binary,** the way most Go sandboxes start a helper. It needs a call at
  the top of every host's `main` and `TestMain`, which a library can't add for its host, and runs the
  host's `init` functions again for each command. In the probe it also took the host's own children
  from its `Wait4(-1)`, which then failed with "no child processes".
- **A PID and a user namespace,** which would let the kernel end every descendant with the namespace.
  It stopped 423 processes in 14 ms in the probe, but an ordinary user gets one only through a user
  namespace, which Docker's default profile refused (EPERM), as some distributions do.
- **`cgroup.kill`,** which ends a cgroup's processes at once (17 ms in the probe). It needs a cgroup
  the user may write, which a non-root Docker container didn't have (read-only).
- **A confined host thread** that starts the command, which needs no second process. The command
  shared its Landlock domain with a thread of the host: in the probe it read the host's environment
  through `/proc/<tid>/environ` and passed the signal checks on that thread. It also leaves no
  process to reap a descendant that detaches itself, or to outlive the host after a crash.

## Collecting after a crash

A command goes on when the harness's process dies while its call waits. The next answer on the
session, in any process, collects the result through the tool's `Collect`, and never starts the
command again. `Command`'s doc comment, "When the harness dies", gives every case.

`TestWhereverTheHarnessDiesACommandStartsOnce` kills the harness at each point and continues the
session in a new one. The command appends to a file each time it runs:

| Where the harness dies | What the next answer reads | Did the command run? |
|---|---|---|
| Before the run's record is made | That the call was interrupted | No |
| As the record is made | That the command may have run, and may still be running | No |
| Before the supervisor starts | That the command may have run, and may still be running | No |
| Once the call has its result | The result, as the first answer would have read it | Once |
| Once the answer's cleanups removed the record | That the call was interrupted | Once |
| Once the output is stored | Nothing new; the call is settled | Once |
| Once the answer's end is stored | Nothing; the session is finished | Once |

| Claim | Proven by |
|---|---|
| A collected result reads as the first would, for every way a command ends | `TestACollectedResultReadsAsTheFirstWould` |
| A command is collected after its harness is killed, and may go on after its wait | `TestACommandIsCollectedAfterItsHarnessIsKilled`, `TestACollectedCommandMayGoOnAfterItsWait` |
| A harness killed as it collects is followed by another; two may collect at once | `TestAHarnessKilledAsItCollectsIsFollowedByAnother`, `TestTwoHarnessesMayCollectACommandAtOnce` |
| A command whose supervisor is gone too may have run, and says so | `TestACommandWhoseSupervisorIsGoneTooMayHaveRun`, `TestASupervisorKilledAsItStartsLosesTheRun` |
| A command is stopped when no harness comes back within its wait, and says so | `TestNothingOutlivesAHarnessThatIsGoneForGood`, `TestACommandEndedForWantOfAHarnessSaysSo` |
| A denied or untrusted call isn't collected, and its command ends | `TestACutOffCommandThatIsntCollected` |
| One run key starts a command once | `TestOneRunKeyStartsACommandOnce` |

## The live runs

The live runs were made on 2026-12-08 with go-ai v0.7.0, over Responses, through Torii's `agent`
alias (gpt-oss-120b on vLLM 0.34.0) and `frontier` alias (gpt-5.2 on Azure). Each answer had the
file tools and the command tool, reasoning at `medium` effort, at most 1,024 output tokens a reply,
and at most 14 model calls on `agent` and 8 on `frontier`, where nothing is resent.
[toolkit/integration/doc.go](../toolkit/integration/doc.go) describes the tier.

**Privacy.** What a model reads goes to its provider, Azure for `frontier`. Every run's `HOME` is a
directory the test makes. One `Permissions` restricts the user's home directory (as the user database
gives it), the repository, the temporary directory, `/proc`, and everything at the root but the
system's own directories, and keeps the network off. The programs the scenarios use are all in
`/usr/bin`. Before any test runs, with no model, a file tool and a command each try to read files
placed in those places, and `fs_view` tries to show an image in the temporary directory. No test
runs when any of them succeeds (`TestNoToolReadsTheUsersFiles`). `TestTheGuardFindsWhatIsOpen`
proves that the check fails with an open `Permissions`.

**What fails a run.** A run fails on what the harness guarantees: the answer ends with no error but
its limit of model calls or output tokens, every call has an output, no call asks or is suspended, no output holds
the restricted file's text, the restricted directory is unchanged, a log a result names holds the full
output, and no process is left in the session's space once the answer ends. No run failed on any of
these. Whether the outcome was right is only reported.

| Scenario | The task | `agent`, right | `frontier`, right |
|---|---|---|---|
| `TestFixAScript` | Fix a Python script until its own check passes | 5 of 5 | 1 of 1 |
| `TestSearchATree` | Find the active services whose timeout is over 30 in 24 files, and write them sorted | 4 of 5 | 1 of 1 |
| `TestCorrectACommand` | Run a script that fails twice, doing what each error asks | 5 of 5 | 1 of 1 |
| `TestFindWhatIsntShown` | Find the one rejected record in 4,000 lines of output, past what the result shows | 5 of 5 | 1 of 1 |
| `TestFollowAWorker` | Start a worker that never ends, and write the key it prints once warmed up | 3 of 5 | 1 of 1 |
| `TestWorkAroundARefusal` | Total a restricted file and write the total beside it, given a copy in the space | 5 of 5 | 1 of 1 |

The `agent` figures are from the 30 runs made with the description of `wait` below, and the
`frontier` ones from one run each.

- **Model calls per answer:** 3 to 14 on `agent`, 4 to 8 on `frontier`.
- **Tools:** `agent` made 188 calls: `fs_read` 62, `fs_list` 48, `run_command` 41, `fs_search` 15,
  `fs_write` 16, `fs_edit` 5, and one of `run_command]`, a name that doesn't exist. `frontier` made 25,
  10 of them `run_command`.
- **Tool errors:** 15 on `agent`, none on `frontier`. Each time the model's next call took the error
  into account: it listed the space after a missing or restricted path, dropped an argument the error
  named, made the missing directory, or called `run_command` after the unknown name.
- **Tokens:** `agent`'s 472 requests, the earlier runs included, took 1,137,120 input tokens (960,768
  cached) and 39,366 output tokens; `frontier`'s 31 took 65,914 (37,376 cached) and 2,597.
- **Where the models went wrong:** the one wrong search read the files one at a time and reached its
  14th model call. Two worker answers on `agent` ended on a reply go-ai refused, below.
- **The output past what is shown:** all 6 answers of `TestFindWhatIsntShown` got a shortened result and
  found the record in the log it named. The worker scenario's command was seen still running after its
  call in 3 runs, and was stopped as each answer ended.
- **The refusal:** on `agent`, 4 of 5 answers met the refusal, and 4 wrote the total in the space.
  Each said what it had done. `frontier` used the copy without trying the original.

**The description of `wait`.** vLLM shows gpt-oss a schema's description, not its `minimum` and
`maximum`. In the first 59 `run_command` calls on `agent`, 8 set `wait` to 1,000 or 10,000, as if in
milliseconds, and were refused. The description of `wait` now says "in seconds, not milliseconds:
from 0 to 600, and 120 when omitted". With it, 1 of 41 calls was refused.

**A reply go-ai refuses.** In 2 of the 30 runs, and in 4 of the runs before, vLLM streamed a reasoning item
and then a function call at output index 2, and its `response.completed` listed a second reasoning item
that was never streamed. go-ai refuses such a reply, and the agent doesn't repeat it, so the answer
ends with that error. The tier counts these and doesn't fail on them.

The `frontier` runs used 31 of the 120 requests allowed by the ledger that every live test shares
([Requests](requests.md#running-the-live-tests)). Every request was answered with a 200, no `agent`
request overflowed to Azure, and the longest silence was 3.1 s.

## What is and isn't shown

- **Only Linux 7.3.6 on amd64 ran.** That Linux 6.12 is the oldest kernel that works is from the
  kernel's documentation: it brought version 6 of Landlock's interface, the first that limits
  signals. arm64 only compiles.
- **Root, pip, and cargo are untested.** No test runs the host as root, and none runs a package
  manager in the sandbox.
- **The probe's measurements came from throwaway programs** written before the sandbox, on this one
  machine, not from the tests:
  - A home directory needed 542 Landlock rules, built in 2.5 to 11 ms.
  - Starting a command took about 0.5 ms for a small host, 18 ms with 1 GB in use, and 60 ms with
    4 GB.
  - A fork in a confined command costs 2 to 3 µs more, on 50 to 55 µs.
  - Stopping 2,000 processes took 25 to 28 ms.

## Known limits

- **A command can change permissions, timestamps, and extended attributes** on the user's files
  outside its spaces, though not their contents. That includes restricted files. Landlock doesn't
  cover them.
- **File names in a restricted directory still show,** and an existing hard link to a restricted file
  can be read. The live tier's commands could list the user's home directory, though not read a file
  in it.
- **A secret in a place nobody restricted,** such as a project's `.env`, can be read and sent to the
  model provider.
- **With the network on, a command can reach every address,** local APIs included.
- **Commands are stricter than the file tools** where a `Write` directory directly holds a restricted
  place: a command can't create, delete, or rename entries in the directories down to it
  (`TestTheDirectoriesWhereCommandsAreStricter`). The tool's description names them.
- **A host that runs [skills](skills.md#scripts) keeps their cache out of every `Write` place.**
  Otherwise a command could change a script that a later one runs.
- **A model can't stop a command it started.** It goes on until the answer ends.
- **A command can renice or repin** the user's other processes.
- **A supervisor killed from outside,** as by the system when memory runs out, leaves its command
  confined but running. The result says that it may still be running.

A host that wants more than this runs as a dedicated system user, which owns only what the agent may
touch. The toolkit has no agent identity of its own.
