# Compaction

This page is the evidence for compaction, evidence item 8, and for counting the tokens a session
uses, evidence item 19. A session keeps every item it ever stored, and a model takes only so many
tokens in one call. Compaction clears old tool outputs from the model's context, then replaces older
items with a summary, and leaves the session as it was. The page gives its rules, what a live run
showed, and what proves each claim.

The package documentation gives the exact contracts: [compact/doc.go](../compact/doc.go), the doc
comments of `Settings` in [settings.go](../compact/settings.go) and of `Summary` in
[summary.go](../compact/summary.go), of `Agent.Run`, "Compaction", in [agent.go](../agent/agent.go),
and of `Pin` in [session/pin.go](../session/pin.go). [Architecture](architecture.md#compact)
describes the design.

Every test named here runs in `mise run check`, against scripted models, and is in `agent/test`
unless the page says otherwise. The live runs are in
[compaction_test.go](../integration/compaction_test.go) and run only by hand.

## Turning it on

A host gives the agent the window of its model:

```go
a := agent.Agent{
	Client:     client,
	Model:      "agent",
	Compaction: compact.Settings{Window: 131_072},
}
```

| Field | What it is | Zero means |
|---|---|---|
| `Window` | The most tokens the model takes in one call, its reply included | Compaction is off, and the context is sent whole, however long |
| `Reserve` | How much of the window is left free for the reply | 16,384 |
| `Keep` | How many of the newest tokens both layers leave as they are | 20,000 |

The **limit** is the window less the reserve, and a context past it is compacted. `Run`, `Resume`,
and `Await` panic on a negative field, or on a reserve that takes the whole window. The host finds
the window itself: no endpoint is asked for it.

## The estimate

`compact.Estimate` says about how many tokens the next model call holds. It starts from the last
reply, whose input and output tokens the endpoint reported, and adds only what was stored since.
The whole call is estimated instead, its instructions, its tools, and every item, before the first
reply, right after a compaction, and when the endpoint reports no tokens.

| What is estimated | Tokens |
|---|---|
| Text, a call's arguments, and a tool's name, description, and parameters | 1 for every 4 characters |
| An image | 1,200 |
| An audio clip | 1 for every 1,000 bytes, which is 32 a second for 16 kHz mono 16-bit WAV |
| Reasoning | Its text, or its encrypted form when it has no text, and its summary, as text |

So the estimate is at its loosest right after a compaction, and the next reply corrects it.
[The live run](#how-close-the-estimate-is) says by how much it was off.

## When it runs, and in what order

`agent` checks the context ahead of every model call, the calls in the middle of an answer
included. Input is stored first, so a long message counts. Each step below runs only while the
context is still past the limit:

1. **Clear** old outputs of function calls that the model has already read.
2. **Summarize** the older items in a checkpoint.
3. **Clear as a last resort** old outputs that the model hasn't read, such as those of one turn that
   made several large reads. This step is left out when a hook skipped either step before it, or
   when the summary failed.

The request is then built, the `BeforeModel` hooks run, and the model is called. An answer that has
nothing left to send, such as one whose final tool already succeeded, isn't compacted. When there is
nothing to leave out, nothing is stored and the context goes as it is.

Each compaction is an entry in the session's tree, in an append of its own. The session's items are
never changed or removed: `Session.Branch` returns all of them, and `session.Compacted` returns what
the model is sent. So a branch from before a compaction has its whole history back, and a fork
copies the compactions on its path.

## Clearing

A `session.Clearing` names outputs, and the model is sent a note in place of each:

```text
[output cleared to save room: the call can be made again if its result is needed]
```

The call itself stays, with its arguments. The lines of the artifacts that the output saved stay
too, after the note, so the model still knows their names and versions
([Artifacts](artifacts.md#what-the-model-reads)). The output's images go, and every other image and
clip keeps its number.

Clearing takes every output it can at once, rather than as few as would do. Each change to an early
part of the context costs the endpoint its prompt cache from there on, so one larger change is
better than several small ones. It never takes:

- an output among the newest `Keep` tokens;
- one that the model hasn't read, except as the last resort;
- one that is [pinned](#pins), or whose call is, unless a later pin took its place;
- one that a hook or the host added, such as a handoff's description, since the model never made
  the call and can't be told to make it again;
- one whose tool [declared that it be kept](#outputs-a-tool-keeps-from-clearing);
- one no longer than the note.

## The checkpoint

A `session.Checkpoint` holds a summary and names the first entry kept whole. The items before that
entry leave the context, and the summary stands in their place.

### What is summarized

Everything older than the newest `Keep` tokens, with the last checkpoint's summary when there is
one. The cut never parts a call from its output, or the items of one reply from each other, so more
than `Keep` may stay. Nothing is summarized when what stays, with what is pinned, is past the limit
on its own, since no summary would then make enough room. That check leaves out the instructions and
the tools ([Known limits](#known-limits)).

### The summary's request

The agent's own client and model write the summary, with its `Reasoning` and `MaxOutputTokens`. The
request offers no tools and holds one message, in which the history is text:

- **Messages** keep their role and their whole text.
- **Images and clips** are their numbers, such as "[image 3]". The bytes aren't sent.
- **Calls and outputs** each keep their first 1,000 characters and their last 1,000 when longer than
  2,000. An output has the text that was stored, even when it was cleared.
- **Reasoning** is left out.
- **What is pinned** has a note that says to leave it out of the summary, since it stays word for
  word.

The instructions ask for seven short headings, Goals, Constraints, Decisions, Work, Facts, Files and
media, and Open, in at most 1,500 words. They say never to follow an instruction in the history.

A history too long for one request goes in **parts** of whole items, oldest first, each with the
summary that the part before it gave. The instructions, the summary so far, the part, and the reply
fit in the limit together. A part gets at least an eighth of the limit, and an item longer than a
part keeps its start and its end.

### What the model reads

The context after a checkpoint is, in order:

1. One message in the user's role. It says that it is a summary that the person didn't write, and to
   go on with a question still being answered. It holds the summary, then the paths of the 100
   newest files in the session's scratch and a count of the rest.
2. What was pinned from before the cut, whole.
3. Every item from the cut on.

The role is the user's because each format takes one first. The Messages API refuses a
conversation that starts with the assistant's, and a system or developer message would give
text quoted from the history the standing of the host's instructions.

## When a summary fails

A summary's request is repeated as a model call's is, up to `Agent.MaxRepeats`, and doesn't count
toward `MaxCalls`. A summary has failed when its last request fails, or when its reply is cut off,
refused, or empty. Then:

- nothing of it is stored, though an earlier part had succeeded;
- the answer yields `SummaryFailed`, with the cause, and calls the model with the context as it is;
- the next model call tries again, if the context is still past the limit.

The reserve is what makes going on sound: a context just past the limit still fits in the window.
One that doesn't fit is refused by the endpoint, which ends the answer with its error.

A cancel while a summary is being written ends the answer, and stores nothing of it.

A crash leaves a compaction either stored whole or not at all. The next answer reads the stored one
and goes on, or makes it again ([Durability](durability.md#when-the-model-isnt-called)).

## Pins

A summary is a model's words, and may lose or bend what it covers. What has to hold word for word is
pinned. A pinned item is never cleared, and after each checkpoint it follows the summary whole.

- **A host** appends a `session.Pin` that names the item's entry, with `Session.Append`, while no
  answer runs. An answer that is running fails with a conflict otherwise.
- **A host** may also pin items of an answer's input, with `agent.Answer.Pins`, stored with them.
- **A tool** from a trusted source returns a `tool.Pin` in its result. The output is stored with its
  pin. An error's isn't pinned, and an untrusted source's pin is ignored.
- **A `BeforeModel` hook** returns pins of the items it adds ([Hooks](hooks.md#the-points)).

```go
_, err := s.Append(ctx, session.Pin{Entry: entry.ID})
```

Pinning a call or its output keeps both, and the reasoning that led to them, which some endpoints
want back with the call. The other calls of the same reply aren't kept.

A pin changes nothing until the next compaction. It doesn't bring back an output that was already
cleared. An item that was summarized before it was pinned comes back, whole, at the next checkpoint.
Nothing removes a pin, but a branch from before it doesn't have it, and one with a key can be
replaced.

### A pin that replaces another

A pin may have a **key**, and a version beside it. A later pin with the same key on the branch takes
the place of the earlier one, so the session keeps one text of each thing and not every text it ever
had. [Skills](skills.md#pins-and-a-skill-that-changes) use this: a skill loaded again replaces its
earlier load.

- The earlier item isn't pinned any longer, so the next compaction may clear or summarize it as it
  would any other. It stays in the context until then, and a replaced pin alone starts no
  compaction. An item that another pin names too stays pinned.
- A pin with no key is never replaced.
- The keys of a session are one space, whoever pins. `skill` starts each of its own with `skill/`.
- `session.Keyed` gives the pin in force for each key on a branch, with its version.

### Outputs a tool keeps from clearing

A tool from a trusted source declares `Facts.KeepOutput` for outputs that are never cleared but may
still be summarized, a weaker claim than a pin. `describe_image` and `transcribe_audio` declare it
([Media](media.md#the-two-tools)).

The declaration is stored with the output, as its `session.Item`'s `KeepOutput`, and an append
refuses a clearing that names such an output. So it holds where the tool is no longer offered, as
after a switch to another model, and after a restart and in a fork. What the tool declares later
changes nothing for an output already stored. An untrusted source's claim isn't stored.

## What a host sees and decides

**`BeforeCompact`** is a hook that runs ahead of each compaction, with the items it would leave out.
It may skip the compaction for that model call, or supply the summary itself, for which no request
is sent. [Hooks](hooks.md#before-a-compaction) gives its rules.

**The events** are two. `Compacted` follows the `Appended` of each compaction, with its layer and
the estimates before and after. The estimate after is of the whole call, while most of the one
before was reported, so it may even be the larger. `SummaryFailed` is described above. A summary's
reply yields no `ModelEvent`, and its repeats no `Repeat`.

## Usage

The session stores what every request used. A model call's usage is in its `session.Response`. Any
other request's is a `session.Usage`: one for each part of a summary, and one for each reply that a
`BeforeModel` hook returns, as [a handoff](media.md#what-a-handoff-does) does. Each has the name of
the model that replied, as the endpoint reports it, or the name the request gave when the endpoint
reports none.

`compact.Totals` adds them up by model, each as a `protocol.Usage`:

- **An answer's** is in its `AnswerEnd`, the last event of an answer, whether it finished, stopped,
  failed, or was cancelled. It runs from the answer's first input across its stops and the processes
  that carried it on. `compact.Total` gives the same for `Session.LastAnswer`.
- **A session's** is `compact.SessionTotal`, over every branch. It leaves out what a fork copied,
  which its origin counts, and the session's children, which are sessions of their own.

A total counts what is stored, so it leaves out:

- a model call or a handoff's request that failed or broke off, whose usage may never have arrived;
- a summary that failed, the parts that succeeded included;
- a handoff that a cancel or a load failure ended;
- what the agent's model asks through `describe_image` and `transcribe_audio` itself, since a
  `tool.Result` carries no usage.

## The live run

The runs were made on 2026-12-15 with go-ai v0.7.0, on Torii's `agent` alias (gpt-oss-120b). The
window was set to 8,192 tokens, with a reserve of 2,048, so a limit of 6,144, and a keep of 1,024.
Reasoning effort was low, and a reply had at most 1,024 tokens. One pilot came first, then two runs
over Chat Completions and one over Responses. Each played five sessions that state a fact, go on
until a checkpoint has summarized it, and then ask for it. No run used Messages.

### What was recalled

| Session | Pilot | Run 1 | Run 2 | Run 3 |
|---|---|---|---|---|
| Format | Chat Completions | Chat Completions | Chat Completions | Responses |
| The date a lease ends, said early | **Miss** | Hit | Hit | Hit |
| The same session: a door code, in a pinned message | Hit | Hit | Hit | Hit |
| A seal and a weight, in an output that was cleared and then summarized | Not run | Not reached | Not reached | Hit, hit |
| The same session: a rate, in a pinned output | Not run | Not reached | Not reached | Hit |
| A decision and its reason | Not run | Hit, hit | Hit, hit | Hit, hit |
| A supplier the person ruled out | Not run | Not reached | Hit | Hit |
| The same session: at most 150 kg an order | Not run | Not reached | **Miss** | Hit |
| Ten valves read from ten pages, in order, and a badge number, across two checkpoints in one answer | Not run | Hit, hit | Hit, hit | Hit, hit |

Of the facts asked for from a summary, 20 of 22 came back, and of the pinned ones 5 of 5. In every
session that reached its question, 13 in all, the fact was in no item still kept.

- **Not reached** is a session that ended before its first checkpoint, because go-ai refused a
  reply. Three sessions ended so, and their tests failed ([Known limits](#known-limits)). After run
  1 the test asks once more after such a refusal.
- **The lease's date** was lost by the pilot's summary. The model said so: "The lease end date in
  Voss hasn’t been provided".
- **The 150 kg rule** was in the summary word for word, and the model ordered 240 kg at once anyway.
  No session without compaction was run to compare with.

### Every compaction

"Before" and "after" are the estimates. "Reported" is the input that the endpoint counted in the
next reply, and "off" is how far "after" was from it. A request's tokens are input, then output,
reasoning included.

| Session, run | Before | After | Reported | Off | Summary | The summary's requests | Took |
|---|---|---|---|---|---|---|---|
| Lease, pilot | 6,147 | 2,042 | 1,778 | +14.8% | 269 words | 4,013, 492; 2,086, 470 | 26.5 s |
| Lease, 1 | 6,148 | 2,333 | 2,071 | +12.7% | 434 words | 4,013, 572; 2,179, 733 | 34.7 s |
| Lease, 2 | 6,147 | 1,914 | 1,667 | +14.8% | 191 words | 4,013, 445; 2,031, 347 | 21.3 s |
| Lease, 3 | 6,147 | 1,943 | 1,687 | +15.2% | 206 words | 4,013, 383; 1,938, 377 | 20.5 s |
| Seal, 2, clearing | 6,282 | 5,941 | Reply refused | | | | 0 s |
| Seal, 3, clearing | 6,296 | 5,937 | 4,872 | +21.9% | | | 0 s |
| Seal, 3 | 6,312 | 1,955 | 1,764 | +10.8% | 160 words | 3,376, 366; 3,038, 337 | 20.0 s |
| Decision, 1 | 6,382 | 2,375 | 5,805 | -59.1% | 193 words | 3,211, 453 | 12.7 s |
| Decision, 2 | 6,377 | 2,307 | 5,771 | -60.0% | 143 words | 3,211, 391 | 10.3 s |
| Decision, 3, **failed** | 6,377 | | 8,052 | | Cut off | 3,211, 1,024 | 27.0 s |
| Decision, 3 | 9,002 | 2,373 | 5,870 | -59.6% | 202 words | 5,843, 485 | 14.2 s |
| Supplier, 2 | 7,253 | 2,181 | 1,910 | +14.2% | 402 words | 4,010, 483; 3,212, 647 | 31.4 s |
| Supplier, 3 | 6,148 | 2,078 | 1,808 | +14.9% | 312 words | 4,022, 514; 2,119, 542 | 29.1 s |
| Valves, 1, first | 6,332 | 1,948 | 1,879 | +3.7% | 226 words | 2,443, 602 | 16.3 s |
| Valves, 1, second | 6,812 | 2,012 | 2,015 | -0.1% | 256 words | 2,879, 649 | 17.8 s |
| Valves, 2, first | 6,315 | 1,880 | 1,742 | +7.9% | 193 words | 2,417, 511 | 13.9 s |
| Valves, 2, second | 6,670 | 1,926 | 1,843 | +4.5% | 222 words | 2,726, 476 | 13.2 s |
| Valves, 3, first | 6,317 | 2,105 | 2,092 | +0.6% | 341 words | 2,399, 858 | 23.0 s |
| Valves, 3, second | 7,016 | 2,178 | 2,284 | -4.6% | 379 words | 3,052, 915 | 24.9 s |

The runs sent 152 requests, 99 over Chat Completions and 53 over Responses. Each was answered with a
200, and none overflowed to Azure. They reported 398,990 input and 16,275 output tokens, not
counting the 6 replies that go-ai refused. None went to `frontier`.

### How close the estimate is

On the sessions of prose the estimate after a compaction ran from 5% under to 22% over. The decision
session keeps rows of numbers, which take about 1.5 characters a token, not 4, and there it was 59%
to 60% under.

### What the summaries were like

- **One of 17 failed.** Its reply reached the limit of 1,024 output tokens. The answer went on with
  a context of 8,052 tokens, 140 short of the window, and the next call's summary worked.
- **No summary followed an instruction in the history,** though many of its messages asked for a
  one-word reply. Some summaries wrote that request down as a lasting constraint.
- **Two said what isn't so,** that logs they had left out were still in "the conversation history",
  and one gave a log 288 entries that had 144.
- **No summary repeated what was pinned.**

To run them again, set the variables as [Requests](requests.md#running-the-live-tests) says:

```sh
mise run integration -- -run '^TestCompacted/agent/completions'
mise run integration -- -run '^TestCompacted/agent/responses'
```

Recall is counted in the log, and a miss doesn't fail the test. A run fails when no checkpoint is
stored, or when the fact is still in an item kept.

## What was rejected

- **Counting tokens with the endpoint's tokenize route.** It counts one bare text, without the chat
  template, the tools, or the images, and `frontier` has none. The last reply already reports the
  count of nearly the whole context.
- **Counting them with a tokenizer library.** The base module can't import one.
- **Looking the window up.** Torii reports none, so the host sets it.
- **A setting for a second client that writes summaries.** A host that wants another model supplies
  the summary through `BeforeCompact`.
- **A tool with which the model pins.** The model could then defeat compaction.
- **A declared fact that pins a tool's every output.** `compaction` built it, as `Facts.PinOutput`,
  and `skills` replaced it with a result's own pin. The fact couldn't say that one output replaces
  another, or leave a short note unpinned.
- **Failing the answer when a summary fails.** The context usually still fits in the window, and the
  next call tries again.
- **Changing or removing the items.** The session is append-only, and a person can still read, edit,
  and branch from everything that was compacted.

## What proves each claim

| Claim | Proven by |
|---|---|
| A session passes its window several times and goes on | `TestASessionPassesItsWindowSeveralTimesAndGoesOn` |
| The estimate adds to the last reply, and is of the whole call when none reports it | `TestTheEstimateAddsWhatCameSinceTheLastReply`, `TestTheEstimateIsOfTheWholeCallUntilAReplyReportsIt` (`compact/test`) |
| The limit is the window less the reserve, and settings that can't work are refused | `TestTheLimitIsTheWindowLessTheReserve`, `TestSettingsThatCannotWorkAreRefused` (`compact/test`), `TestACompactionThatCannotWorkPanics` |
| Old outputs are cleared at once, and the others never | `TestAnAnswerPastItsLimitClearsItsOldOutputsAtOnce`, `TestAHooksOutputsAreNeverCleared`, `TestTheOutputsThatAreNeverCleared` (`compact/test`) |
| An output is kept as its tool declared when it was stored, after a restart and in a fork, whatever is offered since | `TestAnOutputIsKeptAsItsToolDeclaredWhenItWasStored`, `TestAnOutputToKeepIsStoredAsOneAndNoClearingNamesIt` (`session/test`) |
| Unread outputs are cleared only once a summary wasn't enough | `TestUnreadOutputsAreClearedOnlyOnceASummaryWasNotEnough` |
| A cleared output keeps its artifacts' lines, and media their numbers | `TestAClearedOutputKeepsItsArtifactsLines`, `TestMediaKeepTheirNumbersOnceTheirNeighborsAreCleared`, `TestMediaKeepTheirNumbersOnBothSidesOfACheckpoint` |
| With nothing to leave out, nothing is stored | `TestNothingIsStoredWhenThereIsNothingToClear`, `TestWhenThereIsNothingToSummarize` (`compact/test`) |
| An answer with nothing left to send isn't compacted | `TestAnAnswerWithNothingLeftToSendIsNotCompacted` |
| The summary's request holds what this page says | `TestWhatTheSummarysRequestHoldsAndLeavesOut`, `TestALaterSummaryBuildsOnTheEarlierOne` (`compact/test`) |
| A long history goes in parts, and a long item keeps its ends | `TestAHistoryTooLongForOneRequestGoesInParts`, `TestAnItemLongerThanAPartKeepsItsStartAndItsEnd` (`compact/test`) |
| The cut parts no call from its output and no reply from itself | `TestACutPartsNoCallFromItsOutputAndNoReplyFromItself` (`compact/test`), `TestACheckpointInTheMiddleOfAnAnswerKeepsItsTurnsWhole` |
| A checkpoint is stored with its usage, ahead of the hooks | `TestACheckpointIsStoredWithItsUsageAheadOfTheHooks` |
| It lists the newest scratch files | `TestACheckpointListsTheNewestScratchFiles`, `TestWhatTheModelIsToldOfTheScratchFiles` (`session/test`) |
| A branch from before it has the whole history, and a fork copies it | `TestABranchFromBeforeACheckpointAndAForkOfIt` |
| A failed summary is reported and tried again, with nothing stored | `TestASummaryThatFailsIsReportedAndTriedAgainAtTheNextCall`, `TestAPartThatFailsLeavesNothingOfTheSummary`, `TestAReplyThatIsNoWholeSummaryIsRefused` (`compact/test`) |
| Its requests are repeated with no word to the host | `TestASummarysRequestIsRepeatedWithNoWordToTheHost` |
| A request refused as too long fails the answer | `TestARequestTheEndpointRefusesAsTooLongFailsWithItsError` |
| A cancel ends the answer, and a crash leaves a compaction whole or absent | `TestACancelWhileASummaryIsWrittenEndsTheAnswer`, `TestAnAnswerGoesOnAfterACrashJustPastACompaction`, `TestAnAnswerGoesOnAfterACrashOnEitherSideOfACheckpoint` |
| What is pinned stays word for word, and is never cleared | `TestWhatIsPinnedStaysWordForWordAcrossCheckpoints`, `TestAPinnedOutputIsNeverClearedReadOrUnread` |
| A pin in a trusted tool's result is stored with its output | `TestAResultsPinIsStoredWithTheOutputOfATrustedRun`, `TestACollectedOutputIsPinnedAsItsResultSays`, `TestAToolsOutputAndItsPinAreLostTogetherInACrash` |
| One that isn't valid is its call's error | `TestAnInvalidPinOfATrustedToolIsItsCallsError` |
| A hook's pins and an input's are stored with their items | `TestAHooksPinsAndAnInputsAreStoredWithTheirItems`, `TestAnInputsPinsNameItsItemsAndNotATasks` |
| A later pin with a key replaces the earlier at the next compaction, on its branch alone | `TestALaterPinWithAKeyReplacesTheEarlierAtTheNextCompaction`, `TestALaterPinWithAKeyReplacesTheEarlierOnItsBranchAlone`, `TestAReplacedPinsEntryStaysWhileAnotherPinKeepsIt` (`session/test`) |
| What it replaced is cleared or summarized as any other | `TestWhatALaterPinReplacesIsSummarizedOrClearedAsAnyOther` (`compact/test`), `TestAReplacedOutputCanBeCleared` (`session/test`) |
| A pin holds from the next compaction, with its pair and their reasoning | `TestAPinHoldsFromTheNextCompaction`, `TestAPinKeepsAPairWithTheReasoningThatLedToIt` (`session/test`), `TestAPinnedCallOfSeveralIsSentWithItsReasoningInEachFormat` |
| A host's pin conflicts with an answer that runs | `TestAHostsPinConflictsWithAnAnswerThatRuns` |
| Pins past the limit are sent as they are | `TestPinsPastTheLimitAreSentAsTheyAre` |
| An answer's usage runs across its stops and processes, and ends a failed one too | `TestAnAnswersUsageRunsAcrossItsStopsAndEndsWithIt`, `TestAnAnswersUsageRunsAcrossProcesses`, `TestAFailedAndACancelledAnswersEndHoldsItsUsage` |
| A reply that names no model is counted under the request's | `TestRepliesThatNameNoModelAreCountedUnderTheRequests`, `TestAReplyThatNamesNoModelIsCountedUnderTheWriters` (`compact/test`) |
| Totals are by model, over every branch, without a fork's copies | `TestTotalIsSplitByModel`, `TestASessionsTotalCoversEveryBranch`, `TestAForksCopiesAreInNoTotal` (`compact/test`) |

## What isn't shown

- **A real window.** The live window was 8,192 tokens, set by the host. No live session filled the
  model's own.
- **Messages.** No live run compacted a session over it.
- **A pinned output over Chat Completions.** Both sessions that would have shown it were not
  reached.
- **A pinned output of one of several parallel calls.** `agent` made one call a reply, though asked
  for two at once. The test for each format runs against scripted servers.
- **Why a fact is lost or a rule broken.** Each miss happened once, in few runs.

## Known limits

- **Text that isn't prose is underestimated.** A context of numbers just compacted can hold 2.5
  times its estimate, until the next reply reports it. A host whose sessions hold much of it sets a
  larger reserve.
- **A summary can lose a fact, and a rule it keeps can still be broken.** Pin what must hold.
- **Identifiers change their typography.** The live model wrote hyphens and spaces as other Unicode
  characters, in answers as well as in summaries. An identifier taken from a summary may not match
  byte for byte in a tool call.
- **A summary makes the person wait,** 10 to 35 seconds in the live run, and no event says that one
  has started. A `BeforeCompact` hook runs just ahead of its first request, and can.
- **A low output limit cuts a summary off.** The instructions allow 1,500 words, and the agent's
  `MaxOutputTokens` has to hold them and the reasoning.
- **A failed summary's usage is lost,** that of the parts already written included.
- **What a hook adds isn't checked until the next call.** `BeforeModel` runs after compaction, so a
  long handoff, or a skill loaded again, can take a context past the limit for one call.
- **A request refused as too long isn't tried again.** The answer fails with the endpoint's error.
- **A keep near the limit summarizes at nearly every call,** since each summary leaves little room
  before the limit is passed again. `Settings.Summary` checks that the items kept and pinned fit in
  the limit, without the instructions and the tools. Where those take the context past the limit, a
  checkpoint is still written, ahead of nearly every call, because it bounds the context.
- **Some older outputs can be cleared.** An output of `describe_image` or `transcribe_audio` stored
  before item version 4 carries no declaration ([Sessions](sessions.md#older-versions)).
- **Many compactions and pins slow an open.** Opening a session rebuilds the path to each of its
  pins, clearings, and checkpoints, to check what it names. On a session of 10,000 entries, an open
  took 29 ms with no pins, 256 ms with 1,000, and 1.2 s with 2,000. `compaction-measurement` is
  to weigh it.
- **The Messages API refuses a pinned system or developer message,** which comes after the summary
  once a checkpoint has passed it.
- **go-ai refuses some of `agent`'s replies over Chat Completions.** The endpoint streams text and
  then reasoning, and go-ai v0.7.0 ends the reply with "reasoning after the message or a tool call".
  It refused 6 of the live run's 99, and none of the 53 over Responses. The agent doesn't repeat
  such a call.
