# Durability

This page is the evidence for durability, evidence item 7: an answer stores each step before it goes
on, so when its process dies, another process continues from what was stored. It says what was
built, what each claim rests on, and what isn't shown. The packages' documentation gives the exact
contracts: [agent](../agent/agent.go), on `Run`, and [session](../session/session.go), on
`Unfinished` and `Unanswered`. [Architecture](architecture.md#agent) describes the design, and
[Sessions](sessions.md) the storage beneath it.

Every test named here runs in `mise run check`, and is in `agent/test` unless the page says
otherwise. The model is a scripted server, and no live model call was made for this page.

## Running the walk-through

Run the walk-through to kill a process inside an answer and continue the answer in another, offline
and without a key:

```sh
go run ./internal/walkthrough "$(mktemp -d)" crash safe
```

Each step is a process of its own and prints the command of the next.

1. `crash POINT` starts an answer and kills its own process at the point with SIGKILL, which
   `go run` reports as `signal: killed`.
2. `unfinished` lists the sessions whose answer began and hasn't ended, each with its open calls and
   the runs its tools recorded.
3. `continue SESSION` continues one, and says how each open call was settled.

Each tool in these steps writes its starts and finishes to `runs.log` in the session's scratch, with
the process and the run key. What ran is therefore shown by the tools' own record as well as by the
session. Once nothing is unfinished, `unfinished` prints the `crash` command of every point:

| Point | Where the process dies | What continuing shows |
|---|---|---|
| `model` | In the first model call | The question was stored, and the model is asked it again. |
| `safe` | In `upload`, which is replay-safe, after `build` finished | `upload` runs again with the same run key, and `build` doesn't. |
| `unsafe` | In `notify`, which isn't replay-safe, after `build` finished | Neither tool runs again. The model is told that `notify` was interrupted and may have run. |
| `approved` | In `send`, once it was approved | `send` isn't asked again and doesn't run again. The model is told that it may have run. |
| `waiting` | In `notify`, while `send` waits for approval | `continue` settles nothing and points to `approve`, which runs `send` and settles `notify` with it. |
| `turns` | Between a turn and the next model call | No tool runs again, and the model reads the stored output. |
| `always` | In `detonate`, which kills every process that runs it | `continue` dies twice more. The third one tells the model that the call was interrupted 3 times, and the answer finishes. |

## What is stored, and when

An answer stores three kinds of entry beside the conversation's own. The model is sent none of them
(`TestTheModelIsSentItemsAlone` in `session/test`).

| Entry | Stored |
|---|---|
| `Begin` | At the start of the answer's first append, before its first model call is sent |
| `ToolStart` | Just before a tool runs, with the call's entry, its normalized arguments, and a run key |
| `End` | At the end of the answer's last append, with how it ended |

A turn is stored in steps, each an append of its own:

1. the input, ahead of the model call. With no input, the first model call still has the `Begin`
   ahead of it, in an append of its own;
2. the complete reply and its usage, before any of its tools run;
3. for each call in turn, a `ToolStart` and then its output, or a `Stop` when its tool suspends it.
   A call that doesn't run has only its output, or only a `Stop` when it is asked.

A `ToolStart`, an output, and a `Stop` each name their calls by entry. Each `Stop` lists every call that
waits by then, in the order of the branch, so a turn's last `Stop` lists every call the turn leaves
waiting.

The host sees each step once it is stored. An `Appended` event with the stored entries follows each
append, unless the answer was cancelled. A call's `ToolCall` follows the reply's `Appended`, and its
`ToolResult` follows its output's. The model's streamed events are the exception: they come as they
arrive, and are provisional until the reply's `Appended`.

| Claim | Test |
|---|---|
| A turn's steps are stored, and its events yielded, in this order | `TestATurnIsStoredStepByStepInOrder` |
| An answer with no input stores its `Begin` before its first model call | `TestAnAnswerWithNoInputBeginsBeforeItsModelCall`, `TestAnAwaitWokenWithNoInputBeginsAtItsModelCall` |
| Every restart that reaches a model call leaves a `Begin`, so a host can count them | `TestEveryRestartWithNoInputLeavesItsBegin` |
| Each `Stop` lists every call that waits by then, in the order of the branch | `TestAStopListsEveryCallThatWaitsByThen` |
| A tool runs only once its `ToolStart` is stored, with the arguments and key it runs with | `TestAToolRunsOnlyOnceItsStartIsStored` |
| A tool whose call or `ToolStart` can't be stored doesn't run | `TestAFailedAppendEndsTheAnswerAndRunsNothingMore` |
| Of two resumes at once, only one runs an approved call | `TestOfTwoResumesAtOnceOneRunsTheCall` |
| Neither a cancel nor leaving the loop cuts off an append of a turn | `TestNoAppendOfATurnIsCutOff` |
| Once something else changes the session, the answer stores nothing more | `TestASessionChangedAtAnyStepStoresNothingMore` |
| The stored order doesn't show in what an uninterrupted answer sends the model | `TestAnUninterruptedTurnIsSentInItsOrder` |

### The appends each turn makes

| Step | Appends |
|---|---|
| The input ahead of a model call | 1, or none when there is none |
| The answer's `Begin` | 1 when the answer reaches its first model call with nothing to store, and otherwise none |
| The reply | 1 |
| Each call whose tool runs | 2 |
| Each call that is asked, refused, denied, or answered as interrupted | 1 |
| The answer's `End` | None when it shares the last turn's last append, and otherwise 1, with the outputs of the calls it closes |

A reply whose n calls all run therefore takes 1 + 2n appends after its input. A `Begin`
with an append of its own adds one to the answer, not to each turn. An answer that breaks off at the
first call it settles makes one append in all: its `Begin`, the closing outputs, and its `End`.

## How an answer ends

An answer's `End` holds one of four outcomes: finished, stopped at calls that wait, failed, or
cancelled. Leaving the loop is a cancel.

- **Every way out but a conflict stores one,** a panic in a tool included, when the answer had
  stored anything (`TestEveryWayOutOfAnAnswerStoresItsEnd`).
- **It shares the last turn's append** when that append settles how the answer ends and no background
  task is left. The append settles it when the answer finishes or stops there, when a reply calls no
  tool though a final tool is set, and when the turn is the last that `Agent.MaxCalls` allows and the
  model is owed another call. Otherwise the `End` has its own append, once the tasks have ended
  (`TestAnEndSharesTheLastAppendOnlyWhenNoTaskIsLeft`,
  `TestAFailedEndSharesTheTurnsAppendOnlyWhenNoTaskIsLeft`, `TestAnEndIsStoredOnceTheTasksHaveEnded`).
- **A cancel after the `End` doesn't change it.** The session says finished or failed, and the host
  gets its cancel error (`TestAnAnswerCutOffAfterItsEndKeepsItsOutcome`).
- **A failed or cancelled answer closes its open calls** in its `End`'s append. The output of a call
  that had started says that it may have run, and that of one that hadn't says that it didn't. Calls
  that wait go on waiting (`TestAnAnswerThatBreaksOffClosesItsCalls`).
- **So does one that breaks off at the first call it settles,** with nothing stored yet, such as when
  the policy fails there. The next answer then doesn't run those calls ahead of new input
  (`TestAnAnswerThatBreaksOffAtTheFirstCallItSettlesClosesItsCalls`).
- **A tool's success is stored even when the answer was cancelled as it ran,** and so is a
  suspension (`TestWhatAToolDidIsStoredThoughTheAnswerWasCancelled`).
- **When the `End` can't be stored,** the answer's error matches the store's, beside its own cause
  if it had one. The session stays unfinished (`TestAnEndThatCannotBeStoredJoinsTheAnswersError`).

## What an unfinished session says

A session is unfinished from an answer's `Begin` until its `End`, or until the host moves the
session to another entry. A fork of an unfinished session isn't unfinished, and neither is a session
stored with no `Begin` (`TestUnfinishedFollowsTheStream`,
`TestAForkOrAChildOfAnUnfinishedSessionIsNotUnfinished`, and `TestAStreamWithNoBegin` in
`session/test`).

Each call with no output is in one of three states, which the last entry about it decides
(`TestACallsLastEntryGivesItsState` in `session/test`):

| State | Last entry | What it means |
|---|---|---|
| Never started | The call itself | Its tool hasn't run. |
| Cut off | A `ToolStart` | Its tool may be running, or may have run in part or whole. |
| Waiting | A `Stop` that lists it | It waits for a decision. |

A session can't be moved to, or forked at, an entry that would leave a call never started or cut
off. The same test proves it.

## How the next answer continues

The host opens the session and answers it as it would any other: with `Run`, or with `Resume` when
calls wait. The answer first settles the open calls, ahead of any new input
(`TestAnUnfinishedSessionsCallsAreSettledBeforeItsInput`):

- **A call that never started** is checked against policy as a new call is, so it may be asked. If
  it is, the answer stops with no model call (`TestASettledCallThatWaitsStopsTheAnswer`).
- **A call that was cut off** [runs again](#running-a-call-again) when that is allowed. Otherwise
  its output says that it was interrupted and may have run, and the model decides what to do.
- **A call that waits** needs `Resume`, which settles the others in the same pass. `Run` ends with
  `ErrPending` and settles nothing (`TestAnUnfinishedSessionIsRefusedBeforeAnythingIsSettled`).

An approved call runs with the arguments stored for it, so what a person approved is what runs
(`TestAnApprovedCallRunsWithItsStoredArguments`).

The answer then calls the model, unless the one that died had nothing left to do: its final tool had
succeeded, or its last reply was complete and there is no new input
(`TestAnUnfinishedSessionEndsAtTheFinalToolThatHadSucceeded`,
`TestAnUnfinishedSessionWhoseReplyWasCompleteOnlyEnds`). A final tool's success still counts when a
resume first had to settle a call that waited
(`TestAResumeEndsAtAFinalToolThatSucceededAfterTheLastStopWithATaskRunning`). With a final tool set, a
complete reply that calls no tool fails the next answer, as it would have failed the one that died
(`TestAReplyWithNoCallFailsTheNextAnswerWhenATaskRanAtTheCrash`). When the branch ends with a `Begin`, the
answer that died was in a model call with no new input, and the model is called again. The first two
tests prove it.

A model may make identical calls in one reply: the same id, tool, and arguments, with no item id. The
entry that each record names tells them apart, so the calls are settled in the order the model made
them, whatever their ids:

- `TestIdenticalCallsAreSettledApartWhereverACrashCutsTheAnswer` cuts an answer off after each of its
  appends, over every pair of states and outcomes, and proves that each call still gets its own
  output. `TestIdenticalCallsAreRunAgainApartWhereverACrashCutsTheAnswer` does so with reruns.
- `TestARefusedCallBetweenIdenticalSuspendedOnesLeavesBothWaiting` proves that such a reply, over
  Responses and over Chat Completions, stops and resumes.
- `TestACutOffCallIsNotTakenForAnIdenticalOneThatWaits` proves that an approved call that was cut off
  isn't offered for approval again when an identical one still waits.

## Running a call again

A cut-off call runs again only when all of these hold
(`TestACutOffCallIsRunAgainOnlyWhenEveryConditionHolds`):

- its tool declares itself replay-safe;
- the tool's source is trusted;
- the call has reruns left, under `Agent.MaxReruns`;
- policy doesn't deny it now. An ask counts as approved.

**The limit** is per call, and zero, the default, reruns nothing. At 2, a call runs up to 3 times.
Each rerun stores its own `ToolStart` first, so a crash in it counts too. At the limit, the model is
told how many times the call was interrupted, and the answer goes on
(`TestACallThatCrashesEveryRunReachesTheLimit`).

**The run key** is for a tool that calls an outside service: sent as an idempotency key, it lets the
service recognize a repeat. A rerun has the key and the arguments of the run before it. A call that
is approved after it was suspended gets a new key, and its count starts again
(`TestAnApprovalAfterASuspensionStartsTheCountAgain`).

## Killed processes

`TestAKilledProcessIsContinuedByAnother` proves the whole path over a JSONL store. It kills a child
process with SIGKILL, or a tool in the child kills it, and another child continues the session. The
tools record every run in a file outside the session. No tool whose output was stored ran again, at
any of these points:

- in the first model call;
- in a model call that had no new input, twice in a row, with a `Begin` left by each process;
- in a replay-safe tool, and in one that isn't, after another tool's output;
- in an approved call, replay-safe or not;
- beside a suspended call;
- between turns;
- in a tool that kills every process that runs it.

## Known limits

### What the host has to do

- **A running answer looks the same as a dead one.** `Unfinished` can't tell them apart, so the host
  has to know which answers run. A second answer started by mistake takes over the first one's
  calls: it answers the running call as interrupted, or runs its tool again beside it. The first
  answer then ends with the conflict error. The tests show it with a second answer run inside the
  first one's tool (`TestAnAnswerInsideAToolSettlesItsCallAndEndsTheOuterOne`,
  `TestAnAnswerInsideAReplaySafeToolStartsItAgainUpToTheLimit`).
- **Finding unfinished sessions means opening each one,** which reads its whole stream.
- **Crashes that repeat outside a tool have no limit.** A model call, a policy, or a tool's
  `Normalize` that kills its process does so in every answer that continues the session.
  `Agent.MaxCalls` doesn't help, since it starts over with each answer. The host can count the
  `Begin`s, one for each answer that got as far as its first append.
- **Giving up on an unfinished answer takes a move.** The host moves the session back before the
  reply that holds the open calls (`TestMovingFollowsEachPathsStarts` in `session/test`). If it
  appends an `End` beside them instead, the session is no longer unfinished, and the next answer
  refuses it for the calls that have no output and don't wait, as `TestAStrandedCallEndsTheAnswer`
  shows for such calls.

### What an answer leaves behind

- **A call is finished once its output is stored.** A tool that returned just before the kill looks
  cut off. It runs again if it is replay-safe and has reruns left, and otherwise the model is told
  that it may have run.
- **A clean shutdown doesn't leave its answers unfinished.** A host that cancels its answers and
  waits for them gets their calls closed and their `End`s stored. Its next start doesn't find them
  among the unfinished sessions, and the harness doesn't rerun the calls it closed
  (`TestACancelKeepsTheStepsAlreadyStored`).
- **An answer ended by a conflict stores no `End`.** Whether the session is then unfinished depends
  on what the other writer stored.
- **An answer that ends before it settles a call closes nothing.** When it was continuing an
  unfinished session and was refused, couldn't read a source, or was cancelled by then, the session
  stays as it was. It also does when every open call waits and the answer breaks off before it stores
  anything, since there is nothing to close
  (`TestAnAnswerThatEndsWithNothingSettledOrToCloseStoresNothing`).
- **An answer cut off before its first append leaves no trace.** An `Await` with no call to settle
  stores nothing while it waits for its first task, and no answer stores anything while it reads its
  sources. Cut off there, it adds no `Begin`, so a host that counts restarts misses it.
- **A reply cut off as it streams is lost.** The model is called again, and what the lost reply used
  isn't counted.
- **A crash loses background tasks,** with any of their items not yet stored. The `background-tasks`
  task has that.

### What isn't shown

- **The appends are counted here, not timed.** The `store-measurement` task times them.
- **SIGKILL is a process's death, not a power loss.** [Sessions](sessions.md#known-limits) says what
  that leaves to the disk.
- **Some points have no killed process.** The test doesn't kill one in an `Await`, with background
  tasks running, in a final tool, or while an `End` is stored. A final tool's turn is cut off after
  each append only by a store that fails (`TestACrashInALiveTurnDoesNotLoseItsFinalTool`).
- **No real model read these outputs.** The model is scripted, so how a real one takes "may have
  run" isn't shown.
