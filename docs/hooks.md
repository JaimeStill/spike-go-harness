# Hooks

This page is the evidence for hooks, evidence item 13: functions a host adds to each answer, called
ahead of each model call and around each tool call, that never get a call past policy. It says what
hooks are for, what each may change, and what proves each claim. The package documentation gives
the exact contracts: [hook/doc.go](../hook/doc.go), the doc comment of `Hooks` in
[hook.go](../hook/hook.go), and, in [agent.go](../agent/agent.go), the doc comment of `Agent.Hooks`
and `Run`'s sections "The model-call hooks" and "The tool-call hooks".
[Architecture](architecture.md#hook) describes the design.

Every test named here runs in `mise run check` against a scripted model server, and is in
`agent/test` unless the page says otherwise.

## What hooks are for

A host changes what an answer does at set points without writing a loop of its own: it adds items
ahead of a model call, such as a person's message sent while the answer runs, changes one call's
request, rewrites a call's arguments before they are checked, or replaces a call's output before it
is stored. Mikoshi's `Loop` had one such point, its `Before` callback, which added items ahead of
each model call. It became `BeforeModel`, and the tool-call hooks are new.

## The points

`hook.Hooks` is one set of hooks: three optional function fields. `agent.Agent.Hooks` lists the
sets, and every answer of the agent calls them, whether `Run`, `Resume`, or `Await` began it
(`TestEveryAnswerCallsTheAgentsHooks`). An answer that needs other hooks runs on a copy of the
`Agent`.

- **`BeforeModel`** runs ahead of each model call, with the call's place from 1 and a copy of the
  request the call will send, its images and clips already moved or withheld ([Images](images.md)).
  Everything ahead of it is stored when it runs: the items of ended tasks, on the first call the
  answer's input, and the items of the sets before it. So it can read the open session, which holds
  them as they were given and returns each image and clip whole from `Session.Part`, though it must
  not append to it. Its own items are stored before the next set runs. A change it makes to the
  request is sent but never stored, and holds for that model call and its repeats alone.
- **`BeforeTool`** runs ahead of a new function call's tool lookup, its `Normalize`, and the
  policy's check, with the call as the model made it and its arguments, which it may rewrite. The
  stored reply keeps the model's own arguments.
- **`AfterTool`** runs before each output the answer stores for a call is stored, with the output so
  far, which it may replace, its images and the lines about its
  [artifacts](artifacts.md#what-the-model-reads) included. A replacement changes neither which
  artifacts are stored nor whether the call succeeded, which its run decides.

At each point the agent calls each set's field in list order, and each sees what the set before it
changed. An answer calls its hooks one at a time, on the goroutine that runs it.

## Never past policy

No hook gets a call past policy, by construction: no hook returns an effect, and none runs between
the policy's decision and the tool's run. A `BeforeTool` rewrite is checked as the model's own
arguments are, so a rewrite the policy denies is denied, and one it asks about waits and runs as
stored once approved. An `AfterTool` replacement changes only an output: it doesn't run a denied or
asked call. A host that tightens an effect, such as turning an allow into an ask, wraps its
`policy.Policy`, with `policy.Func` for instance, rather than adding a hook.

Policy decides the calls a model makes, not a hook's own work, which is the host's code. A
`BeforeModel` hook can do something and return it as function calls with their outputs. The model
reads them as calls already made, policy isn't asked, and no `ToolStart` is stored. The host opts
into that work by giving the agent the hook. `media`'s hook works this way: it sends a session's
images and clips to the models the host named ([Media](media.md#what-policy-decides)).

## Errors

A hook's error ends the answer as a failure, with a `Failed` end, wrapped with the hook's place in
the list and its point. A tool-call hook's error stores no output and no artifact for its call, and
the answer closes the call as it closes any open call when it fails: failed and maybe run when its
tool ran, and not run otherwise. The turn's calls carried out before it keep their outputs, and
those after it are closed as not run. A hook's panic is handled as a tool's is: the failed end is
stored, and the panic is raised again.

When a `BeforeModel` hook fails, panics, or is cancelled, none of its own items are stored, and no
later set runs. What was stored before it stays: the tasks' items, the answer's input, and the items
of the sets ahead of it. The next answer sends them without being given them again. The items stored
together must answer their own calls, so a hook that returns a function call with no output fails
the answer, even when a later hook would answer it.

## The observer is the event stream

`hook` has no observer. A host watches an answer by ranging over its events, and `agent.AnswerStart`
is the first event of every answer that begins. It names the method the answer began with, `Run`,
`Await`, or `Resume`, and whether it goes on from an unfinished session. An answer refused before it
begins, with `ErrPending`, `ErrNothingPending`, `ErrDecisions`, or a session that can't go on,
yields its error alone, with no start. An answer's start, its resume, its stop, its end, and an
error have no interceptor; the events report them.

## What proves each claim

| Claim | Proven by |
|---|---|
| Hooks run in list order, each seeing the change of the set before it | `TestHooksRunInListOrderEachSeeingTheLastOnesChange` |
| A `BeforeModel` edit is sent for its call alone and never stored | `TestAHooksEditIsSentForItsCallAloneAndNotStored` |
| A `BeforeModel` edit holds for its call's repeats | `TestAHooksEditHoldsForItsCallsRepeats` |
| A final tool's `tool_choice` is applied after the hooks | `TestTheFinalToolsChoiceIsAppliedAfterTheHooks` |
| A `BeforeModel` hook finds the input, and the items of the hooks before it, in the session as they were given | `TestAHookFindsWhatCameBeforeItInTheSession` |
| A `BeforeModel` hook that fails, panics, or is cancelled keeps what was stored before it and adds nothing | `TestAHookThatFailsKeepsWhatWasStoredBeforeIt` |
| Its error at a later model call fails the answer and names the hook | `TestAHookErrorAtALaterCallFailsTheAnswerAndNamesTheHook` |
| A hook that returns a call with no output fails the answer, and what was stored before it stays | `TestABatchThatDoesNotAnswerItsOwnCallIsRefusedAndTheBatchesBeforeItStay` |
| Policy isn't asked about the calls that `media`'s hook returns | `TestThePolicyIsNotAskedAboutTheHandoff` (`media/test`) |
| A hook's panic is raised once the failed end is stored | `TestAHookPanicIsRaisedOnceTheFailedEndIsStored` |
| `Run`, `Resume`, and `Await` each call the agent's hooks | `TestEveryAnswerCallsTheAgentsHooks` |
| `BeforeTool`'s rewrite is what `Normalize`, the policy, the stored start, and the run take, while the reply keeps the model's arguments | `TestBeforeToolRewritesWhatNormalizeThePolicyTheStartAndTheRunTake` |
| `AfterTool`'s replacement is stored, sent, and yielded | `TestAfterToolReplacesWhatIsStoredSentAndYielded` |
| `AfterTool` sees a tool's images, and may drop or replace one | `TestAfterToolDropsOrReplacesAnImage` |
| `AfterTool` sees an artifact's line, and may change it and not what is stored | `TestAfterToolSeesAnArtifactsLineAndCannotDropTheArtifact` |
| The final tool's result holds the replaced output, and its success is the run's | `TestTheFinalToolsResultHoldsTheReplacedOutput` |
| No tool-call hook takes a call past the policy: a denied rewrite is denied, and an asked one waits and runs as stored | `TestNoToolHookTakesACallPastThePolicy` |
| `AfterTool` is given every output the answer stores, refusals included | `TestAfterToolIsGivenEveryOutputTheAnswerStores` |
| `AfterTool` is given a person's denial and an interruption | `TestAfterToolIsGivenAPersonsDenialAndAnInterruption` |
| `BeforeTool` isn't called for a call rerun or collected | `TestBeforeToolIsNotCalledForACallRerunOrCollected` |
| `AfterTool` isn't given the outputs that close a failed or cancelled answer | `TestAfterToolIsNotGivenTheOutputsThatCloseAnAnswer` |
| A tool-call hook's error or panic fails the answer and closes its call | `TestAToolHookErrorFailsTheAnswer` |
| Every answer that begins starts with `AnswerStart`, naming its method and whether its session was unfinished | `TestEveryAnswerStartsWithHowItBegan` |
| An answer refused before it begins has no start | `TestAnAnswerRefusedBeforeItBeginsHasNoStart` |
| The lab's message sent mid-answer joins at the next model call, through a `BeforeModel` hook | `TestChat_AMessageSentMidAnswerJoinsAtTheNextModelCall` (`lab/internal/app/test`) |
| The lab's message waiting when the answer ends starts the next answer | `TestChat_AMessageHeldWhenTheAnswerEndsStartsTheNext` (`lab/internal/app/test`) |

## What is and isn't shown

- **Live, `BeforeModel` alone.** `media`'s live runs go through its `BeforeModel` hook
  ([Media](media.md#the-live-runs)). The claims above rest on the unit tests against a scripted
  model server, and no live run has a tool-call hook.
- **Three points only.** The points around a compaction come with `compaction`, and those of a child
  agent's start and end with `subagents`.
- **A replaced final output after a crash.** A live answer counts a call of the final tool as Final
  when its run succeeds, whatever `AfterTool` leaves. A restarted answer finds Final by the stored
  output's form, so it misses Final when an `AfterTool` hook turned a successful final output into
  text and the process died while background tasks still ran after the call. `answer` is planned to
  weigh storing the run's success.
