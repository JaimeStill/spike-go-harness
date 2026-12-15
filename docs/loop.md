# The loop

Mikoshi's `sdk/agent`, one package at capstone-mikoshi `5d2e275`, is restructured here into the
packages `tool`, `policy`, `task`, `session`, and `agent`. Each of its 36 tests has a counterpart,
and `mise run check` runs them all. This page maps its exported identifiers to their new homes, and
lists the behavior that differs. [Architecture](architecture.md) describes the layers themselves,
[Sessions](sessions.md) describes how a session is stored, and [Durability](durability.md) how an
answer is continued after its process dies.

## What the loop became

- **Configuration and input are apart.** Mikoshi's `Loop` holds the client, the tools, and the
  policy beside one answer's wake channel and callbacks. `agent.Agent` holds what answers share,
  and `agent.Answer` holds one answer's inputs.
- **Events replace callbacks.** `Run`, `Resume`, and `Await` each return one sequence of typed
  events, which the host ranges over. In Mikoshi they return a result and report progress through
  seven callbacks. Six became events, and `Before` became a hook, `hook.Hooks.BeforeModel`.
- **An answer stores its own turns.** Mikoshi's `Loop` takes every item of the session and leaves
  storing each turn to its app. `agent.Answer` takes a session and the new input, and the answer
  reads the session's history and stores what it adds.
- **Imports point one way.** Beyond the standard library and go-ai, `store`, `tool`, `task`, and
  `hook` import no package. `policy` imports only `store` and `tool`, `session` only `store`,
  `store/jsonl`, and `policy`, `compact` only `session`, and `agent` only the other seven. Depguard
  rules in `.golangci.yml` fail the check on any other import.

## Where each identifier went

A struct's fields carry over unless the table says otherwise. Mikoshi's loop logic is in
`agent/cycle.go`, and its task bookkeeping is in `task/group.go`.

### To `tool`

| Mikoshi `sdk/agent` | Here | Change |
|---|---|---|
| `Tool` | `tool.Tool` | Gains `Facts`. |
| `Tool.Run` | `tool.Tool.Run` | Takes a `tool.Call` and returns a `tool.Result` of content parts, text and images, and [artifacts](artifacts.md) to save, in place of raw arguments and a string. |
| `Tool.Default` | removed | A tool declares facts, and policy owns every effect: `policy.Default` derives one from the facts. |
| `CallID` | removed | `tool.Call.ID` holds the call's id, so nothing reads it from a context. |
| `ErrSuspend` | `tool.ErrSuspend` | None. |

### To `policy`

| Mikoshi `sdk/agent` | Here | Change |
|---|---|---|
| `Effect`, `Allow`, `Deny`, `Ask`, `Effect.Valid` | the same names in `policy` | None. |
| `Call`, `Call.Value` | `policy.Call`, `policy.Call.Value` | `Facts` and `Hints` replace the field `Default`. |
| `Policy`, `Policy.Decide` | `policy.Policy`, `policy.Policy.Decide` | None. |
| `PolicyFunc`, `PolicyFunc.Decide` | `policy.Func`, `policy.Func.Decide` | Renamed. |
| `Rule`, `Rule.Matches` | `policy.Rule`, `policy.Rule.Matches` | None. |
| `Rules`, `Rules.Decide` | `policy.Rules`, `policy.Rules.Decide` | A call no rule matches takes `policy.Default`. |

### To `task`

| Mikoshi `sdk/agent` | Here | Change |
|---|---|---|
| `Start` | `task.Start` | Takes the task's id from its caller. Mikoshi uses the id of the call that started the task. |
| `ErrTaskLimit` | `task.ErrLimit` | Renamed. |

### To `session`

| Mikoshi `sdk/agent` | Here | Change |
|---|---|---|
| `Pending` | `session.Pending` | Gains `Entry`, the id of the call's entry, and `Always`, the rule an "always" approval adds. |
| `Unanswered` | `session.Unanswered` | None. For a stored session, `session.Session.Unanswered` also reads the stops and tool starts, and says how far each call got. |
| `Store`, `Store.Items`, `Store.Append` | `session.Session`, `Items`, `Append` | Mikoshi's loop never calls its `Store`; only its app implements it. A session stores entries, not turns, and the agent appends them. |
| `Turn.Items` | removed | `agent.Appended` carries the entries an answer stores, and `session.Session.Items` returns the session's items. |

### To `agent`

| Mikoshi `sdk/agent` | Here | Change |
|---|---|---|
| `Loop` | `agent.Agent` and `agent.Answer` | Split as [above](#what-the-loop-became). `agent.Agent` gains `Reasoning`, `MaxOutputTokens`, `ParallelToolCalls`, `Images`, `Audio`, `FinalTool`, `Compaction`, `MaxRepeats`, and `MaxReruns`. |
| `Loop.Client`, `Model`, `Instructions`, `Policy`, `MaxCalls`, `MaxTasks` | the same fields of `agent.Agent` | A nil `Policy` is `policy.Default`. |
| `Loop.Tools` | `agent.Agent.Trusted` and `Untrusted` | Tools come from sources, which the host trusts or doesn't. |
| `Loop.Wake` | `agent.Answer.Wake` | None. |
| `Loop.Before` | `hook.Hooks.BeforeModel`, in `agent.Agent.Hooks` | One field of a set of hooks. Every answer of the agent calls the sets in list order, and stores each one's items, pins, and usage before it calls the next. It also gets the model call's place and its request, which it may change for that call alone. [Hooks](hooks.md) covers it and the other hooks. |
| `Loop.OnEvent` | `agent.ModelEvent` | An event. |
| `Loop.OnToolCall` | `agent.ToolCall` | An event. |
| `Loop.OnToolResult` | `agent.ToolResult` | An event. |
| `Loop.OnWait` | `agent.Waiting` | An event. |
| `Loop.OnTaskEnd` | `agent.TaskEnd` | An event. |
| `Loop.OnTurn` | `agent.TurnEnd` | An event. The host ends the answer by leaving its loop, not by returning an error. |
| `Loop.Run`, `Loop.Resume`, `Loop.Await` | `agent.Agent.Run`, `Resume`, `Await` | Each takes an `agent.Answer`, with a session, in place of the items, and returns a sequence of events. |
| `Result` | `agent.Result` | Arrives in the last event, `agent.AnswerEnd`, beside the answer's outcome and usage. It is empty for an answer that failed or was cancelled, whose error follows. Gains `Final`, the final tool's call that ended the answer. |
| `Turn`, `Decision` | the same names in `agent` | `Turn.Input` also holds `agent.Answer.Input`, on the first call. `Turn.Suspended` and `Decision` name calls by entry. |
| `ErrMaxCalls`, `ErrPending`, `ErrNothingPending`, `ErrDecisions` | the same names in `agent` | The sequence yields them as its last pair. |

The events `agent.AnswerStart`, `agent.MediaWithheld`, `agent.Repeat`, `agent.ArtifactSaved`,
`agent.Compacted`, `agent.SummaryFailed`, and `agent.Appended`, the errors
`agent.ErrMaxOutputTokens` and `agent.ErrForcingRefused`, and the tool-call and compaction hooks
have no counterpart in Mikoshi. [Sessions](sessions.md#what-an-answer-stores-and-when) covers
`agent.Appended`, [Durability](durability.md#running-a-call-again) covers `MaxReruns`,
[Hooks](hooks.md) covers `agent.AnswerStart` and the hooks, [Images](images.md) covers `Images`,
`Audio`, and `agent.MediaWithheld`, [Artifacts](artifacts.md) covers `agent.ArtifactSaved`,
[Compaction](compaction.md) covers `Compaction` and its two events, and [Requests](requests.md)
covers the rest and the other fields `agent.Agent` gains.

## Behavior that differs

These differences are deliberate. What Mikoshi's loop lacks is covered elsewhere: the request
controls and failure handling in [Requests](requests.md), and continuing after a crash in
[Durability](durability.md).

### Policy and calls

- **The default asks.** A call no rule matches is asked, unless its tool comes from a trusted source
  and declares it read-only or confined ([policy](architecture.md#policy)). Mikoshi allows it unless
  the tool's `Default` says otherwise.
- **An unknown effect is always an error.** `policy.Rules` checks every rule's effect. Mikoshi
  returns a matching deny without checking the rules after it.
- **Arguments must be a whole, valid JSON object.** This holds for what a tool's `Normalize`
  returns too. Mikoshi checks only that the arguments start as an object, so a truncated object or
  one that repeats a name can come out of `Normalize`, match no rule on an argument's value, and
  reach the tool.
- **Arguments that aren't an object are sent in one.** Mikoshi and the agent both store arguments
  that aren't valid JSON as a JSON string. Mikoshi sends them as stored, and the agent sends any
  arguments that aren't a JSON object as `{"invalid_arguments": ...}`
  ([Sessions](sessions.md#arguments-that-arent-an-object)).
- **Text that isn't valid UTF-8 becomes an error output,** and the answer goes on. Mikoshi adds a
  tool's text to the session as it is, and go-ai then fails to encode the next model call.
- **Each pending call takes its own decision.** A decision names its call by entry, so pending calls
  that share an id are decided separately, with the decisions in any order
  (`TestResumeDecidesCallsThatShareAnIDByTheirEntries`). Mikoshi takes one decision per id and
  applies it to every call with that id.
- **An approved call runs with its stored arguments.** Mikoshi's `Resume` runs the tool's
  `Normalize` again, so the call can run with other arguments than the person saw.
- **A turn that breaks off is kept.** The session holds the reply and every output stored by then,
  and a failed or cancelled answer closes the calls left open
  ([Durability](durability.md#how-an-answer-ends)). Mikoshi reports a turn only once all its tools
  have run, so one that breaks off earlier is reported to no one.

### Background tasks

- **A task that calls `runtime.Goexit` has ended,** with no items. Mikoshi counts it as running for
  the rest of the answer.
- **A start while a stopping answer waits for its tasks is safe.** `task.Group` waits on its own
  count of running tasks. Mikoshi waits on a `sync.WaitGroup`, which can panic when a task starts as
  the last one ends.
- **A shutdown yields no task ends.** A cancelled, failed, or abandoned answer yields no event for
  the tasks its shutdown ends. Mikoshi calls `OnTaskEnd` for them.

### Events in place of callbacks

- **The host's code runs on the host's goroutine.** The loop body handles every event, one at a
  time. Mikoshi calls `OnTaskEnd` on the task's own goroutine.
- **A loop body can't wait for a later event.** It would deadlock, because the next event comes only
  once the body returns. A Mikoshi callback can block until another is called.
- **A loop body can't start a background task.** It has no context that `task.Start` accepts.
  Mikoshi passes such a context to `OnWait` and `OnTurn`.

## How the tests carried over

Of Mikoshi's 36 tests, 27 keep their names in `agent/test`. This table gives the counterparts of the
other nine:

| Mikoshi test | Counterpart |
|---|---|
| `TestRulesDecide` | `policy/test`: `TestRulesDecide`, `TestRulesWithAnUnknownEffectErr` |
| `TestRunToolDefaults` | `agent/test`: `TestRunDefaultsFromFacts`, for the default that replaces `Tool.Default` |
| `TestCallIDOutsideARun` | `agent/test`: `TestRunToolCarriesTheCallAndItsResultParts`, for the `tool.Call.ID` that replaces `CallID` |
| `TestRunRequiresFields` | `agent/test`: `TestRunResumeAndAwaitRequireFields` |
| `TestAwaitReturnsWithoutAModelCallWhenItsTasksEndWithNoItems` | `agent/test`: `TestAwaitEndsWithoutAModelCallWhenItsTasksEndWithNoItems` |
| `TestAwaitTakesAWakeAndAStartFailure` | `agent/test`: `TestAwaitTakesAWake`, `TestAwaitEndsWithAnErrorBeforeItWaits` |
| `TestUnansweredTakesACallIDReusedAfterItsAnswerAsPending` | `session/test`: `TestUnansweredTakesACallIDReusedAfterItsAnswerAsOpen` |
| `TestStartOutsideALoopErrs` | `task/test`: `TestStartOutsideAnAnswerErrs` |
| `TestCancellingTheRunCancelsEveryTaskThatEndsAsItCancels` | `task/test`: `TestCancellingTheAnswerCancelsEveryTaskThatEndsAsItCancels` |

The last of these, and `TestCancellingTheAwaitOutrunsAWakeAndReadyItems`, block in `OnWait` until
`OnTaskEnd` is called, which a loop body can't do. Both races are therefore tested against
`task.Group`, the second as `TestCancellingTheWaitOutrunsAWakeAndReadyItems` in `task/test`. In
`agent/test`, the second keeps its name, and `TestCancellingTheRunCancelsEveryTask` covers the
first's cancellation, without waiting for a task's end event.
