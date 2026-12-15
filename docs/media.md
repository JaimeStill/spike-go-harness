# Media

This page is the evidence for handing media to a capability model, part of evidence item 15. A
capability model is one that takes what the agent's own model can't: a vision model for images, or
an audio model for clips. The `media` module has it describe each image and transcribe each clip
ahead of the agent's model call, and stores the result as a tool call and its output, which every
model reads. The page says what a handoff does, what limits it, what policy decides, what proves
each claim, and what isn't shown.

The package documentation gives the exact contracts: [media/doc.go](../media/doc.go) and, in
[media.go](../media/media.go), the doc comments of `Models.Answer` and `Options`.
[Architecture](architecture.md#media) describes the design. [Images](images.md) covers what happens
to media that no one hands over.

Every test named here runs in `mise run check`, against scripted model servers, and is in
`media/test` unless the page says otherwise. The live runs are in `media/integration` and run only
by hand.

## What a handoff does

A host names a vision model, an audio model, or both in `media.Models`. `Models.Answer` then returns
the parts of one answer: a `BeforeModel` hook ([Hooks](hooks.md)) and a tool source, which the host
adds to the answer's agent. A kind of media is handed over only when its model is set and the
agent's own model doesn't take that kind. With neither kind to hand over, the hook does nothing and
the source is empty.

The hook runs ahead of each model call and reads the session's current branch. It loads only the
bytes it hands over ([Sessions](sessions.md#images-clips-and-artifacts)). It finds:

- every image that no later `describe_image` call names, in a message or in a tool's output;
- every clip in a message that no later `transcribe_audio` call names.

It sends each to its capability model and returns a call for each, then their outputs, both in the
branch's order, with the usage of each reply: one for an image, and one for each window of a long
clip. `agent` stores them in one append, so [the session's totals](compaction.md#usage) count what
the capability models used, each under its own name. The model call that follows sends them as it
sends any tool call. The agent's model reads a note where each image or clip was, such as "[image 2
not sent: this model cannot receive images]", and then the call for image 2 with its description.

The session decides what was handed over, so the rule holds wherever the session goes:

- **Once.** A later model call, a later answer, and a fork find the stored call, and don't hand the
  same image or clip over again. This holds for a call whose output is an error too.
- **At the next model call.** A message sent while the answer runs is handed over ahead of the next
  model call, and so is an image that a tool such as `fs_view` returned.
- **After a switch.** When the session moves to a model that takes no images or no clips, the older
  ones on the branch are handed over ahead of its first call. An image in a tool's output is one of
  them even when [compaction cleared](compaction.md#clearing) the output.
- **Not once summarized.** An image or a clip that a [checkpoint](compaction.md#the-checkpoint) has
  summarized isn't handed over, unless a pin in force keeps it. The agent's model can still ask
  about it by its number, which the checkpoint doesn't change.
- **Again after an edit.** An edit starts a new branch from before the message, so its images and
  clips are handed over again there.

A call names an image or a clip by its number, its place among its kind on the branch, which
`session.Media` counts. The notes count the same way. A call names only what came before it, so a
model that guesses at "image 3" before there is one doesn't stop image 3 from being handed over.

### What the capability model is asked

For an image, the request holds this question, then the image:

> Describe this image in detail for someone who can't see it, and transcribe all of its text
> exactly.

When the person wrote text, the question goes on with "Give the most detail on what this message
from the person asks about:" and that text. It is the text of the message that holds the image, or
of the last one before it when a tool returned the image. Text of more than 4,000 characters keeps
its first 2,000 and its last 2,000, with "[the middle of the message is cut]" on a line between
them. A person's question usually sits at the start or the end. The limit keeps the request within
the 8,192 tokens that `vision` serves. The stored call holds the whole question, so the session
shows what vision was asked.

For a clip, the request holds go-ai's transcription instruction (`ai.TranscriptionInstruction`),
then the clip. The text of the message isn't sent.

## The two tools

The source gives the agent's model a tool for each kind handed over, so it can go back to an image
or a clip it can't receive:

- **`describe_image`** takes `image` and `question`, and puts the model's own question about that
  image to vision.
- **`transcribe_audio`** takes `clip`, and has audio transcribe it again, for when the first try
  failed or left a part out. The model may name a clip in a tool's output here, though the hook
  hands over only those in messages.

Both declare that they are read-only and replay-safe, and that compaction never clears their outputs
(`Facts.KeepOutput`), though it may summarize them. `agent` stores that declaration with each output
([Compaction](compaction.md#outputs-a-tool-keeps-from-clearing)), so it holds after the session
moves to a model that is offered neither tool. The exception is an output from
[an older version](sessions.md#older-versions), which has no declaration and may be cleared. A
handoff's own outputs are never cleared, since a hook added them.

Arguments of the wrong shape are refused before policy sees the call, so a person is never asked
about a malformed one. A number with nothing behind it gives the model an error that says what there
is, such as "there is no image 3: the conversation has images 1 to 2".

## Long clips

A clip of speech longer than 30 seconds is cut, since the module asks its audio model to take no
more than that at once. go-ai's live tests keep their own clip short for the same reason: Gemma 4
E4B loops on clips longer than about 30 seconds (go-ai v0.7.0 `integration/testdata/README.md`).

- **What is cut.** A WAV of 16 kHz mono 16-bit PCM. docproc's `audio` package cuts it into windows
  of at most 30 seconds, each ending in a silence where there is one, and each after the first
  starting 2 seconds before the last one's end.
- **What is sent.** Each window is a request of its own, a whole WAV. docinfer's `join` package
  joins the transcripts and gives the words that two windows share once.
- **A window that fails** leaves the others' text. A line in its place gives the time that no window
  covers and the reason: "[0:30 to 0:56 not transcribed: the audio model didn't answer within 2
  minutes]".
- **A window cut short** at the model's output limit keeps its text, with a line after it: "[cut:
  the reply for 0:28 to 0:58 reached its output limit]".
- **A silent window,** one whose reply is empty, adds nothing.

Any other clip is sent whole, such as an MP3, a WAV of another shape, or a file that can't be read
as a WAV. Its transcript ends with "[only the first 30 seconds of the clip may be covered]", since a
model may drop what follows and not say so.

## Limits and failures

One answer sends at most 4 requests at once, to both models together: its handoffs, the windows of
long clips, and the two tools' calls. Each request has 2 minutes, which start when it gets one of
the 4 places and include its client's own retries. No output limit is sent, and no request is
streamed.

Whatever goes wrong with one request becomes the output of its call, as `{"error": "..."}`. The
answer goes on, and the handoff's other calls keep their results. The agent's model reads one of
these, with "audio" in place of "vision" for a clip:

| What happened | What the output says |
|---|---|
| The endpoint answered with an error status | "the vision model's endpoint answered with status 503 Service Unavailable" |
| The connection failed | "the connection to the vision model failed" |
| The request failed in any other way | "the request to the vision model failed" |
| The 2 minutes ran out | "the vision model didn't answer within 2 minutes" |
| The model refused | "the vision model refused: " and the model's own words |
| A content filter stopped the reply | "the vision model's content filter stopped its reply" |
| The reply ended early for another reason | "the vision model's reply broke off" |
| The reply held no text | "the vision model's reply was empty" |
| The output limit came before any text | "the vision model reached its output limit before it wrote any text" |
| Every window of a long clip failed | "no part of the clip was transcribed: " and each reason once |
| The session's store lacks the image's or the clip's bytes, so no request is sent | "the file of image 2 is missing" |

A reply cut short at its output limit isn't an error. Its text is kept, and ends with "[cut: the
reply reached its output limit]".

The output never quotes the endpoint or the client's error, which may hold a URL or a key. The host
isn't told the cause either. One that wants it logged wraps the transport of the capability model's
client.

Three things end the answer itself:

- **A cancel** stores nothing of the handoff, its usage included, even when some of its requests had
  ended. The next answer hands over the same media. A deadline on the answer's own context counts as
  a cancel.
- **An image or a clip that can't be loaded** for another reason than missing bytes, such as a store
  that is down. The handoff stores nothing, and the next answer repeats it. In a call of one of the
  two tools, it is that call's error alone.
- **A panic in a client** is raised as the answer's own, as a tool's is.

## What policy decides

Policy isn't asked about a handoff. The calls a `BeforeModel` hook returns are already carried out,
with their outputs, so nothing is left to decide, and no `ToolStart` is stored for them. The host
gives its permission when it names the models: setting `Vision` lets the module send it every image
of a session whose model takes none, and setting `Audio` every clip. A host that wants a person to
approve each one leaves the model unset and gives the agent a tool of its own.

Policy does decide every call the agent's model makes to the two tools. Both declare that they are
read-only, so `policy.Default` allows them from a trusted source, and a host's rule can ask or deny.

[Hooks](hooks.md#never-past-policy) says why this doesn't break the rule that no hook gets a call
past policy.

## In the lab

The lab takes images and clips with a message, and names its capability models in its configuration.
While a handoff runs, the status line says what it asks, such as "Asking vision about 2 images,
audio 1 clip". The calls then show in the thread. [Lab](lab.md#images-and-clips) gives its rules and
tests, and [its walk-through](lab.md#media-on-a-model-that-takes-none) the steps to try by hand.

## What proves each claim

| Claim | Proven by |
|---|---|
| An image is handed over ahead of the model call, and once | `TestAttachedImagesAreHandedOverAheadOfTheModelCallAndOnce` |
| So is a clip | `TestAClipIsHandedOverAheadOfTheModelCallAndOnce` |
| Images and clips together are one handoff, in the branch's order | `TestImagesAndClipsAreOneHandoffInTheBranchsOrder` |
| The agent's model is sent the calls, then their outputs, over Chat Completions | `TestTheTextModelIsSentTheCallsThenTheirToolMessages` |
| A message sent mid-answer is handed over at the next model call | `TestAMessageSentMidAnswerIsHandedOver` |
| An image in a tool's output is handed over, with the last message's text | `TestAnImageInAToolsOutputIsHandedOverWithTheLastMessage` |
| A clip in a tool's output isn't | `TestAClipInAFunctionCallsOutputIsNotHandedOver` |
| Older media is handed over after a switch to a model that takes none | `TestOlderImagesAreHandedOverAfterASwitchToAModelThatTakesNone`, `TestClipsAreHandedOverAfterASwitchToAModelThatTakesNone` |
| So is an image in a tool's output that was cleared | `TestAnImageInAClearedOutputIsHandedOverAfterASwitchToAModelThatTakesNone` |
| A fork keeps the results, and an edited message is handed over again | `TestAForkKeepsTheResultsAndAnEditedMessageIsHandedOverAgain` |
| Only a later call of the right tool names an image or a clip | `TestACallMadeBeforeAnImageDoesNotNameIt`, `TestOnlyALaterCallOfItsOwnToolNamesAClip` |
| The notes and the calls number each kind by its place on the branch | `TestMediaNumbersEachKindInTheBranchsOrder` (`session/test`), `TestWithheldMediaIsNumberedByItsPlaceOnTheBranch` (`agent/test`) |
| Vision's question holds the person's text, its start and end kept past 4,000 characters | `TestTheQuestionHoldsThePersonsText` |
| Policy isn't asked about a handoff | `TestThePolicyIsNotAskedAboutTheHandoff` |
| The host is told what a handoff asks about, and that it is over | `TestTheHostIsToldWhatAHandoffAsksAboutAndThatItIsOver` |
| A session and whole models are required | `TestAnswerRequiresASessionAndWholeModels` |
| Each tool is offered only when its model is set and needed | `TestEachToolIsOfferedWhenItsModelIsNeededAndConfigured` |
| `describe_image` puts the model's own question about that image | `TestAFollowUpAsksVisionTheModelsQuestionAboutThatImage` |
| `transcribe_audio` transcribes that clip again | `TestAFollowUpTranscribesThatClipAgain` |
| A wrong call is told what is wrong, and a person isn't asked about a malformed one | `TestAWrongCallIsToldWhatIsWrong`, `TestAWrongClipCallIsToldWhatIsWrong`, `TestAPersonIsNotAskedToDecideAMalformedCall` |
| Both tools are read-only and replay-safe, and keep their outputs from clearing | `TestWhatTheToolsDeclare` |
| Their outputs aren't cleared after a switch to a model that takes the media, or in a fork | `TestTheToolsOutputsAreNeverClearedAfterASwitchToAModelThatIsNotOfferedThem` |
| Each reply's usage is stored after the outputs, a long clip's windows each with their own | `TestEachReplysUsageIsStoredAfterTheHandoffsOutputs`, `TestALongClipsWindowsEachGiveTheirUsage` |
| A reply that names no model is counted under the name the host gave | `TestAReplyThatNamesNoModelIsCountedUnderTheModelsName` |
| The usage of a tool's call isn't stored | `TestAFollowUpsUsageIsNotStored` |
| What a checkpoint summarized isn't handed over, but can be asked about, and pinned media is | `TestWhatACheckpointHasSummarizedIsNotHandedOverButCanBeAskedAbout`, `TestPinnedMediaIsHandedOverPastACheckpointUnderItsNumber` |
| A long clip is cut into windows, and their transcripts are joined | `TestALongClipIsCutIntoWindowsWhoseTranscriptsAreJoined` |
| Only speech over 30 seconds is cut, and any other clip says what may not be covered | `TestOnlySpeechOver30SecondsIsCutAndAnyOtherClipMayNotBeCovered`, `TestAHeaderTruncatedAnywhereIsSentWhole` |
| A long clip keeps what was transcribed, and a gap's times hold all of it | `TestALongClipKeepsWhatWasTranscribed`, `TestAGapIsGivenInWholeSecondsThatHoldIt` |
| A request that comes to nothing is that call's error alone | `TestARequestThatComesToNothingIsThatCallsErrorAlone`, `TestAClipSentWholeThatComesToNothingIsItsCallsError` |
| An image or a clip whose bytes are missing is its call's error, with no request, and isn't handed over again | `TestAMissingImageOrClipIsItsCallsErrorAndIsNotHandedOverAgain`, `TestAFollowUpOnMissingMediaIsToldWhatTheHandoffSays` |
| One that can't be loaded for another reason fails the answer, and is handed over later | `TestMediaThatCannotBeReadFailsTheHookAndIsHandedOverLater` |
| The host is told of no handoff that has only missing bytes | `TestOnlyMissingMediaTellsTheHostOfNoHandoff` |
| The agent loads nothing that is handed over | `TestTheAgentLoadsNoneOfWhatIsHandedOver` |
| At most 4 requests are sent at once, whatever they are for | `TestAnAnswerSendsAtMostFourRequestsAtOnce`, `TestImagesWindowsAndFollowUpsShareFourRequestsAtOnce` |
| Each request has 2 minutes, its retries included | `TestARequestHasTwoMinutesWithItsRetries`, `TestEachWindowHasTwoMinutesOfItsOwn` |
| A cancel stores nothing of the handoff, and the next answer repeats it | `TestCancellingStoresNoneOfTheHandoffAndTheNextAnswerRepeatsIt`, `TestCancellingPartwayThroughALongClipStoresNothingAndTheNextAnswerRepeatsIt`, `TestADeadlineOfTheAnswersOwnIsACancel` |
| A cancel during a tool's call is that call's error | `TestCancellingAFollowUpIsItsError`, `TestCancellingALongFollowUpIsItsError` |
| A client's panic is the answer's | `TestAPanicOfTheClientsIsTheAnswers`, `TestAPanicOfAWindowsRequestIsTheAnswers` |

## The live runs

The live runs were made on 2026-12-11 with go-ai v0.7.0, over Chat Completions. The agent's model
was Torii's `agent` alias (gpt-oss-120b), which takes neither images nor clips, and the capability
models were its `vision` and `audio` aliases. Each scenario ran five times.

| Scenario | What the agent was asked | Result |
|---|---|---|
| `TestAWordInAnImage` | The one word in the message's image, a PNG the test drew | 5 of 5 right |
| `TestAWordInAFile` | The one word in `word.png`, viewed with `fs_view` | 5 of 5 right |
| `TestTheRightOfTwoImages` | The word in the first or the second of two images | 5 of 5 right |
| `TestAShortClip` | The access code said in a 6-second clip | 5 of 5 right |
| `TestALongClip` | Who walks the floor, and what he arranges, in a 75-second clip | 5 of 5 right |

The tokens are the lowest and the highest of the five runs, input then output. The agent's are
summed over the answer's model calls, and the capability model's are for one request:

| Scenario | The handoff's wait | The agent's tokens | Capability model's tokens | Model calls |
|---|---|---|---|---|
| `TestAWordInAnImage` | 3.1 to 7.5 s | 366 to 500, 18 to 68 | 1,127 to 1,155, 38 to 177 | 1 |
| `TestAWordInAFile` | 3.7 to 9.3 s | 892 to 1,083, 58 to 79 | 1,142 to 1,170, 64 to 238 | 2 |
| `TestTheRightOfTwoImages` | 4.2 to 7.4 s | 589 to 822, 64 to 83 | 1,139 to 1,167, 59 to 190 | 1 |
| `TestAShortClip` | 0.56 to 0.57 s | 257, 60 to 83 | 231, 11 | 1 |
| `TestALongClip` | 4.5 to 5.3 s | 466 to 481, 110 to 125 | 691 to 825, 72 to 95 | 1 |

- **What every run held.** Each image and clip was handed over once, no request to `agent` carried
  either, every call had one output, and the answer ended in a reply. No handoff failed, and the
  model asked no follow-up.
- **What "right" means.** The answer named the word or the code. The long clip is judged by its
  transcript instead, which is right when at most a tenth of its words are wrong.
- **The long clip** went as three windows. Of its 201 words, 3, 7, 5, 7, and 4 were wrong, or 1.5%
  to 3.5%. The audio model misheard the name Hurstwood in places, and the agent's answer still gave
  it in 4 of the 5 runs.
- **Two pilots came first** and aren't in the tables, one run of `TestAWordInAnImage` and one of
  `TestAShortClip`. Both were right. Vision's handoff took 10.0 s, longer than in any run after it,
  and audio's 1.7 s.
- **Requests:** 74 in all, the pilots' included: 32 to `agent`, 21 to `vision`, and 21 to `audio`.
  Each was answered with a 200, and none overflowed to Azure. The tier sends nothing to `frontier`.

To run them again, set the variables as [Requests](requests.md#running-the-live-tests) says:

```sh
mise run integration media -run '^TestAWordInAnImage$'
mise run integration media -run '^TestALongClip$'
```

`scripts/integration.sh media -standin` rehearses every scenario offline.

## A session that changes models

A capability model reads what another model wrote, and so does the next model of a session that
changes its alias. A live check in the base module, `TestSwitchedReasoning` in
[switch_test.go](../integration/switch_test.go), asks whether an endpoint accepts another model's
stored reasoning. It asks one alias a question of arithmetic and the other alias a second question
that builds on it, on the same session. It ran on 2026-12-11, twice in each direction:

| From, to | Format | The reasoning sent | Result |
|---|---|---|---|
| `agent`, `frontier` | Chat Completions | As text | 2 of 2 accepted, and answered right |
| `frontier`, `agent` | Responses | Encrypted | 2 of 2 accepted, and answered right |

**Accepted isn't used.** The second model's input count was too small to hold the first one's
reasoning. `frontier` reported 85 and 81 input tokens after `agent` had written 165 and 119 tokens
of reasoning. `agent` reported 147 and 148, and the first question alone takes it 97 over Chat
Completions, which leaves about 50 for `frontier`'s answer and the second question, and no room for
65 or 72 tokens of reasoning. We infer that each ignored the other's reasoning. The check shows only
that a switch doesn't break the session.

**One run failed, on the check itself.** The first run from `frontier` to `agent` was accepted and
answered right, but the check wanted back every encrypted form that `frontier` had streamed. Azure
streams several for one reasoning item, and the session keeps one, which was sent. The check was
corrected, and the second run passed. The first wasn't run again.

The other two pairings weren't run, because go-ai has no reasoning to send in them. `frontier`
returns none over Chat Completions, and go-ai drops `agent`'s over Responses. The check's 4 requests
to `frontier` took its ledger from 91 to 95 ([Requests](requests.md#running-the-live-tests)).

## What is and isn't shown

- **Easy media only.** The live images held one word in large, plain type, and the clips were read
  aloud in English, the long one under a low, generated noise. The runs show that the handoff works
  end to end, not how well an agent answers about a photo, a chart, or a meeting through a
  description.
- **The long clip repeats itself.** It is one passage three times, so its windows held words the
  model had met before.
- **No live follow-up.** The agent's model never called either tool in a live run. Scripted models
  call them in the tests.
- **No live failure.** Every failure above was met against a scripted server.
- **Chat Completions only.** No test or live run hands media over with the agent's model on
  Responses or Messages.
- **No live MP3.** The live clips were both WAVs.

## Known limits

- **A failed image or clip isn't handed over again.** The agent's model can ask for it with the
  tool, and an edit starts over on a new branch.
- **The person's text is repeated.** The stored question holds it, so a message with four images
  adds it to the branch four times more, up to 4,000 characters each.
- **Some of the capability models' tokens aren't in the session,** those of the two tools' calls
  among them. [Compaction](compaction.md#usage) lists what a total leaves out.
- **A handoff can take longer than 2 minutes,** since a request that waits for one of the 4 places
  hasn't started its own.
- **A clip in a tool's output reaches the agent's model as it is.** `agent` withholds only the clips
  in messages, and refuses a tool result that holds one. Only an item that a host or a hook adds can
  hold such a clip.
