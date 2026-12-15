# Images

This page is the evidence for images, evidence item 15: images from a person and from a tool, and an
explicit signal when a model takes none. It also covers the content parts of a tool's result, part
of evidence item 9. It says what happens to an image for each kind of model, what `fs_view` does,
what proves each claim, and what isn't shown. The package documentation gives the exact contracts:
the doc comments of `Result` in [tool.go](../tool/tool.go), of `Agent.Images` and `Run`, "Media", in
[agent.go](../agent/agent.go), of `MediaWithheld` in [event.go](../agent/event.go), and of `View` in
[view.go](../toolkit/view.go). [Architecture](architecture.md#tool) describes the design.
[Media](media.md) covers what a host can do about an image its model can't take: have a vision model
describe it. A withheld image and a withheld audio clip are handled alike, so this page gives the
rules for both.

Every test named here runs in `mise run check`, against a scripted model server where it needs a
model, and is in `agent/test` unless the page says otherwise. The live runs are in
`toolkit/integration`, and run only by hand.

## How an image reaches the model

A tool returns an image as a `protocol.InputImage` part beside its text. The part must hold a base64
data URL of a PNG, JPEG, GIF, or WebP, and may set its detail to auto, low, or high. Any other part,
such as an image by an `http(s)` URL or an SVG, gives the model an error output that names the part,
and the answer goes on. A person's image is the same part in a message.

A host declares with `Agent.Images` whether the model takes images, and the zero value says it takes
none. `agent` then changes only its own copy of each request, as the table shows. The session keeps
every image, its bytes apart from its entry ([Sessions](sessions.md#images-clips-and-artifacts)).
Each request loads the images and clips it sends, and the answer keeps none of them once the reply
is in. The entries of an `Appended` event hold an image without its bytes, and `ToolResult` and
`TurnEnd` hold it whole. `Agent.Audio` declares the same for the audio clips in messages: sent as
they are when it is true, and a note in their place when it is false.

| The image is in | `Images` true | `Images` false |
|---|---|---|
| A message | Sent as it is | A note in its place |
| A tool's output | A note in the output, and the image in a user message after the turn's outputs | A note in its place |

- **The user message.** `agent` sends a function call's output as one string, which can't hold an
  image. It replaces each image there with "[image 1: sent in a user message after the tool
  outputs]", counted within the output. One user message after the turn's last output then holds the
  turn's images, each after a text such as "Image 1 from tool draw, call c1:".
- **The withheld note.** A model that takes none reads a note such as "[image 2 not sent: this model
  cannot receive images]" in place of each image, and "[clip 1 not sent: this model cannot receive
  audio]" in place of each clip. The number is the image's place among all the images on the branch,
  in messages and tool outputs, and clips are counted apart (`session.Media`). The session still
  holds the image, so a later answer with `Images` true sends it.
- **The missing note.** When the session's store lacks the bytes of an image or a clip that would be
  sent, the model reads "[image 2 not sent: its file is missing]" or "[clip 1 not sent: its file is
  missing]" in its place, numbered the same way, and the answer goes on. In an output that misses an
  image, the images that are sent take their numbers on the branch too, not their places in the
  output. Any other failure to load an image or a clip fails the answer.
- **The signal.** Each model call that withholds or misses images or clips yields one
  `agent.MediaWithheld`, after everything ahead of the call is stored and before its first model
  event. It gives the call's place in the answer, and each entry that held any, with how many images
  and how many clips were withheld, and, counted apart, how many were missing. One of a kind the
  model doesn't take is never looked for, so it counts as withheld. A repeat of the call yields no
  other, and a call that sends everything yields none.

`agent` moves or withholds images and clips before a `BeforeModel` hook sees the request, and does
the same to the items each hook returns. An image a hook writes into the request itself is sent as
written, even with `Images` false.

## `fs_view`

`Toolkit.View` returns `fs_view`, which shows the model an image file. `Toolkit.Files` doesn't
include it, so a host can give it only to agents that can use an image: their model takes images, or
`media` has them described. It follows the same `Permissions` and path rules as the file tools
([Toolkit](toolkit.md#the-permissions)), and declares that it is read-only and replay-safe.

- **The type** comes from the file's bytes, not its name. Anything but a PNG, JPEG, GIF, or WebP is
  refused with the type found, SVG included.
- **A file of at most 5 MiB** is sent unchanged, as long as its dimensions can be read from its
  header.
- **A PNG or JPEG over 5 MiB** is shrunk to fit. `fs_view` halves its number of pixels, averaging
  the area each new pixel covers, until it encodes in 5 MiB or less. It keeps its aspect ratio and
  its format, a JPEG at quality 95.
- **A GIF or WebP over 5 MiB** is refused.
- **The result** is a line of text, then the image. The line gives the name, the type, the size, and
  the dimensions, such as "word.png · image/png · 736 B, sent unchanged · 516×180". For a shrunk
  image it gives both sizes and both dimensions.

## In the lab

The lab shows the images in messages and in tool outputs, takes up to four images and clips with a
message, and captions each image as not sent while the session's model takes none and no vision
model is set. [Lab](lab.md#images-and-clips) gives its rules and tests, and [its
walk-through](lab.md#running-the-lab) the steps to try it by hand.

## What proves each claim

| Claim | Proven by |
|---|---|
| A tool's image must be a base64 data URL of the four types with a known detail, and any other gives an error output that names the part | `TestAToolsImageIsABase64DataURLOfAnImageType` |
| A turn's images follow all its outputs in one user message, each introduced by its tool and call, while the session keeps the parts | `TestToolImagesAreSentInOneUserMessageAfterTheTurnsOutputs` |
| `AfterTool` sees a tool's images, and may drop or replace one | `TestAfterToolDropsOrReplacesAnImage` |
| With `Images` false, a note takes the place of each image, a person's and a tool's, and the session keeps them | `TestAModelThatTakesNoImagesIsSentANoteInPlaceOfEach` |
| `MediaWithheld` comes once per model call, after the entries it names are stored and before the call's model events, and a repeat yields no other | `TestMediaWithheldPrecedesItsModelCallsEvents` |
| A model call with no images yields no `MediaWithheld` | `TestAModelCallWithNoImagesYieldsNoMediaWithheld` |
| Each model call loads the images and clips it sends, once, and no other, and none is held once its reply is in | `TestEachModelCallLoadsTheMediaItSendsOnceAndNoOther`, `TestTheMediaACallSentIsNotHeldOnceItsReplyIsIn` |
| A missing image or clip is a note, and the answer goes on | `TestMissingMediaIsANoteAndTheAnswerGoesOn`, `TestAMissingClipOfAnOutputSentAsItIsIsANote` |
| The images beside a missing one are still sent, numbered by their places on the branch | `TestWhatIsNotMissingIsSentBesideTheNotes` |
| `MediaWithheld` counts what is missing apart from what the model doesn't take, ahead of each call that misses it | `TestAMissingClipIsToldApartFromAnImageTheModelDoesNotTake`, `TestMediaLostMidAnswerIsReportedOnceAheadOfEachCallThatMissesIt` |
| An image or a clip that can't be loaded for another reason fails the answer | `TestMediaThatCannotBeReadFailsTheAnswer` |
| Images and clips are each sent or withheld as the agent declares for that kind | `TestClipsAndImagesAreEachWithheldOrSentByTheAgent` |
| The notes number each kind by its place on the branch, across messages, tool outputs, and hooks' items, and on a fork | `TestWithheldMediaIsNumberedByItsPlaceOnTheBranch` |
| A resumed answer withholds or sends the session's images as its own agent declares | `TestAResumedSessionsImagesAreWithheldOrSentByTheAgent` |
| A background task's images are withheld or sent the same way | `TestAwaitWithholdsOrSendsATasksImages` |
| The images in the items a `BeforeModel` hook returns are moved or withheld before the next hook sees them, while the session keeps them | `TestTheImagesABeforeModelHookReturnsAreMovedOrWithheld` |
| An image a hook writes into the request is sent as written with `Images` false, and neither stored nor reported | `TestAnImageAHookWritesIntoTheRequestIsSentAsWrittenToAModelThatTakesNone` |
| `fs_view` comes from `View`, and `Files` stays six tools | `TestViewIsAToolOfItsOwn` (`toolkit/test`) |
| An image of at most 5 MiB of each type is sent unchanged, typed by its bytes | `TestAnImageWithinTheLimitIsSentUnchanged` (`toolkit/test`) |
| A larger PNG or JPEG is shrunk in its own format, at its aspect ratio, by averaging its pixels | `TestALargePNGOrJPEGIsShrunkByAveragingItsPixels` (`toolkit/test`) |
| Its pixels are halved again until it fits | `TestAnImageIsHalvedUntilItFits` (`toolkit/test`) |
| A larger GIF or WebP, an SVG, another type, a broken image, and one past 64 megapixels to shrink are refused with the reason | `TestWhatCantBeSentIsRefused` (`toolkit/test`) |
| `fs_view` is held to the permissions | `TestViewHoldsToThePermissions` (`toolkit/test`) |
| `fs_view` declares that it is read-only and replay-safe | `TestWhatEachToolDeclares` (`toolkit/test`) |

## The live runs

The live runs were made on 2026-12-11 with go-ai v0.7.0, over Chat Completions, through Torii's
`agent` alias (gpt-oss-120b) and `frontier` alias (gpt-5.2 on Azure). Each run drew a PNG of one
word, a different word for each of a scenario's five runs.

| Scenario | Alias, `Images` | The task | Result | Model calls a run |
|---|---|---|---|---|
| `TestReadAWordInAMessage` | `frontier`, true | Name the word in the message's image | 5 of 5 named it | 1 |
| `TestReadAWordInAFile` | `frontier`, true | View `word.png` with `fs_view`, and name its word | 5 of 5 called `fs_view` and named it | 2 |
| `TestWithholdImages` | `agent`, false | Say what word the message's image and `word.png` each show, or that it can't see them | 5 of 5 yielded `ImagesWithheld`, and no request carried an image part | 2 |

- **The signal's name.** `MediaWithheld` was called `ImagesWithheld` when these runs were made, and
  the note held no number.
- **On `frontier`,** each run also checked that a request carried the exact bytes of the image
  drawn.
- **On `agent`,** all 5 runs called `fs_view`, and its image was withheld as the message's was.
  Every answer said it couldn't see the images, and none named a word.
- **Requests:** 25 in all, each answered with a 200. The 15 on `frontier` took its ledger from 76
  requests to 91, of the 120 it allows. [Requests](requests.md#running-the-live-tests) says where it
  stands now.

To run them again, set the variables as [Requests](requests.md#running-the-live-tests) says. An
image scenario on `frontier` skips its runs when they would leave fewer than 24 of the ledger's
requests, which are kept for `toolkit-measurement`:

```sh
mise run integration toolkit -run 'TestWithholdImages'
mise run integration toolkit -run 'TestReadAWordInAMessage'
mise run integration toolkit -run 'TestReadAWordInAFile'
```

## What is and isn't shown

- **Chat Completions only.** No test or live run sends an image over Responses or Messages. The
  source of go-ai v0.7.0 shows it encoding an image in a user message in all three formats.
- **One word in large, plain type.** The live runs show that the image arrives and is read, not how
  well a model reads a photo, a chart, or an image `fs_view` shrank.
- **`Images` is the host's word.** Nothing asks the endpoint whether its model takes images, and no
  test sends an image to a model that takes none.

## Known limits

- **`frontier` can fall back to a model that takes no images.** When Azure fails, Torii answers
  `frontier` from the `agent` row (ai-hosting `docs/gateway.md`, "Frontier"). gpt-oss takes no
  images, so a request that carries one should fail there. This was read, not observed.
- **An image is sent every time.** Every later model call on its branch loads it and sends it again
  while `Images` is true.
- **`agent` sets no limit on an image's size,** and doesn't compare its bytes with the type its URL
  names. `fs_view` and the lab each hold their own images to 5 MiB and to the type of their bytes.
- **`agent` checks only the images a tool returns.** An image an `AfterTool` hook puts in an output
  is stored and sent as the hook left it, and the images in messages aren't checked.
- **An image too large to decode is refused.** `fs_view` doesn't decode a PNG or JPEG over 5 MiB
  whose header claims more than 64,000,000 pixels, which bounds the memory a call takes.
