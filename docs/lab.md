# Lab

This page is the evidence for the lab, evidence item 20: a web client that exercises the harness's
features, which `lab-shell` built as its shell. It says what the lab is, what proves each claim, and
what isn't shown. The module's documentation gives the exact contracts:
[lab/chat/doc.go](../lab/chat/doc.go), the doc comment of `Routes` in
[routes.go](../lab/chat/routes.go) and of `Service` in [service.go](../lab/chat/service.go), and
the client's [README](../lab/client/README.md). [Architecture](architecture.md#lab) describes the
design.

The Go tests named here are in `lab/internal/app/test` unless the page says otherwise, and the
browser cases in `lab/client/test/browser`. All of them run in `mise run check`. The Go tests'
model is a stand-in server, and the browser cases' API is a fixture of the lab's
(`test/browser/support/api.ts`). No test here makes a live model call; the walk under "Running the
lab" does, by hand.

## What the lab is

`harness-lab` is a Go web service, written by `webappgen new service-app` and built on go-web-sdk.
It embeds its web client, which is built on Web Elemental. It binds loopback only. It stores its
sessions in the harness's JSONL store under its data directory, which it restricts to the user it
runs as, and each session's settings beside them, in `settings/<session>.json`. It puts each
session's scratch at `~/agent/harness-lab/<session>`.

The page is one chat view, under a header whose Sessions, Help, and Settings buttons each show
their key, `t`, `?`, and `s`:

- the session list, newest first, docked beside the thread at 48rem and wider, and a modal drawer
  below that, which `t` opens as the Sessions button does, or, docked, focuses the open session's
  row;
- the toolbar's read-only indicators of the session's model and network, then at its end the
  Session settings button, a menu glyph and `m`, which opens their dialog;
- the thread;
- a one-line status line;
- the alert and the strip of queued messages;
- the composer.

## Running the lab

The lab sends live model calls, so a person runs it by hand. It needs the base URL of each alias it
offers, and `AI_GATEWAY_TOKEN`, which `fnox.toml` holds encrypted. mise grants the token only to
the `lab` task, as it does to `integration` ([Requests](requests.md#running-the-live-tests)). The
task builds the client, then runs `lab/cmd/harness-lab` from `lab/`, where it reads `config.json`:

```sh
export AI_AGENT_BASE_URL=http://gb10-2:3000/agent/v1
mise run lab
```

The Model select in the Session settings dialog lists only the aliases whose base URL is set. The
walk sets `agent` alone, and leaves `frontier`'s requests to `toolkit-measurement`.

The `LAB_*` variables override `lab/config.json`:

- `LAB_SERVER_PORT`, 8080 by default;
- `LAB_SERVER_HOST`, `127.0.0.1` by default, which must be a loopback IP address;
- `LAB_DATA_DIR`, `data` by default, so `lab/data/`;
- `LAB_LOG_LEVEL` and `LAB_LOG_FORMAT`;
- `LAB_SHUTDOWN_TIMEOUT`.

Open <http://127.0.0.1:8080/>, then walk through each behavior:

1. **A reply streams.** Send "Say hello in five words." The status line says "Answering on agent".
   The reply shows as Streaming, then its committed text replaces it, and the session heads the
   list, titled by the message.
2. **A reload in the middle of a reply.** Ask for a long reply, and reload the page while it
   streams. The reply's text so far shows, and it goes on streaming.
3. **A message joins the running answer.** Ask for a long reply, and send a second message while it
   streams. The message waits in the strip above the composer, then leaves it and shows in the
   thread once it joins.
4. **Stop and Escape.** Ask for a long reply, then press Stop. The reply ends Incomplete. Start
   another and press Escape outside the field, with the same result.
5. **The Model select.** Before the Session settings button, the toolbar's indicators read "agent"
   and the cloud-offline glyph with Off. Press `m`: the dialog opens on the Model select, which
   lists `agent`, the one alias set, and shows the session's model. Press Escape, and focus is back
   on the button. Send, and the status line says "Answering on agent".
6. **The ask rule and approvals.** Ask for a command, such as "Run `ls` in your space." The answer
   stops at the call, the status line says "Waiting on 1 approval", and the card at the thread's end
   shows the call's description over its command. Choose Allow once and Send decisions. The command
   runs, and its output's line says Ran.
7. **Deny and Always.** Ask for two commands. Deny one with a note, and choose Always allow for the
   other. The model reads the note, the outputs say Denied and Ran, and a later call that the
   Always rule matches runs without asking. `agent` may make one call per turn, so the two calls
   can come one card at a time.
8. **The network setting.** Between answers, press `m`, turn Network On, and press Escape: the
   network's indicator reads On beside the cloud glyph, in the warning color. Ask for
   `curl -sI https://example.com`. While the answer runs and waits, `m` still opens the dialog, on
   its heading, its controls disabled. The card shows a "Network on" chip after the call's tool,
   and the command reaches the network. Reload: the indicator still reads On for that session, and
   New session starts off. Turn it Off with `m`, and the same command fails to resolve.
9. **The file tools.** Ask the model to write a file in its space and read it back. Neither call
   asks.
10. **A session waiting elsewhere.** Leave a session waiting on a call, and open another. The
    Sessions button counts the waiting session.
11. **An answer outlives the page.** Close the tab while an answer runs, and open the lab again. The
    answer has gone on, and its session shows what it stored.
12. **A crash.** Kill the lab with `kill -9` while an answer streams. The status line says
    Reconnecting. Start the lab again: the page reads the sessions again, and the session shows
    Continue, with the composer disabled. Press it, and the answer continues on the session's
    settings. Ctrl-C is a clean shutdown instead: it cancels the answer and stores its end, so the
    session reads Done and has nothing to continue.
13. **The narrow page and the dark scheme.** At 390px the list is a drawer that the Sessions button
    opens, and `t` opens it too; Escape closes it, focus back on the button. The toolbar stays one
    row, its indicators before the Session settings button's menu glyph and key, and nothing
    scrolls sideways. In Settings, switch to dark.

## The routes and the stream

`chat.Routes` serves the API under `/api/`: the model aliases, the sessions, a session's thread, its
settings (`PUT /api/sessions/{id}/settings`, `{model, network}`), a message (`{text}`), Continue,
Stop, the decisions, a session's branches (`GET /api/sessions/{id}/branches`), a move to a branch's
last entry (`POST /api/sessions/{id}/move`, `{entry}`), an edit of a person's message
(`POST /api/sessions/{id}/edits`, `{entry, text}`), a fork from a person's or the model's message
(`POST /api/sessions/{id}/forks`, `{entry}`, 201 with the new session's summary, which carries its
`origin`, `{session, entry}`, with the source's settings and session rules copied), a deletion
(`DELETE /api/sessions/{id}`, 204, refused with a 409 while the answer runs), the rules in force
in the session's own scope (`GET /api/sessions/{id}/rules`, `{rules}`, each
`{id, tool, effect, values, text}`, in the order they were added, never the lab's), a rule's
revocation (`DELETE /api/sessions/{id}/rules/{rule}`, 204 in any state, 404 for a rule not in force
there), and `GET /events`. That one stream carries every session's events, each a
CloudEvents JSON document whose SSE id is its cursor:

- `lab.session.updated`, a session's summary, which a move or an edit publishes too, with the
  current branch's new last entry, a fork publishes for its new session, and a rule's revocation
  publishes too;
- `lab.reply.streamed`, text a reply streamed, provisional until it is committed;
- `lab.reply.discarded`, a reply whose streamed text is dropped;
- `lab.reply.incomplete`, a reply that cancelling cut off;
- `lab.items.appended`, the items an answer stored, and the reply they commit;
- `lab.session.deleted`, a deleted session, its data `{id}`.

A cursor holds the process's epoch and the event's position in the stream. Each read returns a
cursor placed before the first text of any reply still streaming, so a client that reads and then
follows the stream from that cursor shows the reply's text so far with no gap.

| Claim | Proven by |
|---|---|
| A message's answer streams, then commits | `TestChat_AnswersAMessageThroughTheStream`; browser: "a streamed reply shows as Streaming, then its committed items replace it" |
| A repeated reply is discarded, and a cancelled one ends incomplete | `TestChat_DiscardsARepeatedReply`, `TestChat_StopCancelsTheAnswerAndItsReplyEndsIncomplete`; browser: "a discarded repeat is removed, and a cancelled reply shows as Incomplete" |
| A reader resumes from its cursor with no gap | `TestChat_ReconnectResumesFromItsCursorWithNoGap`; browser: "a reload in the middle of a reply shows its text so far, from the read's cursor" |
| A cursor from before a restart, or one the stream dropped, is refused, and the client reads again and follows from the new cursor | `TestChat_RefusesACursorFromBeforeARestart`, `TestService_RefusesACursorTheStreamDropped` (`lab/chat/test`); browser: "a refused cursor rereads the sessions and the thread, and follows from the reread's cursor" |
| Cross-origin writes are refused | `TestRun_RefusesCrossOriginWrites` |
| The data directory and the store's files are the user's alone | `TestRun_CreatesDataDirRestricted`, `TestRun_RestrictsExistingDataDir`, `TestChat_StoresItsFilesForItsUserAlone` |

## Answers

An answer runs under a context the service owns, never a request's, so it outlives its request and
the page, and only Stop or shutdown cancels it. A message sent while an answer runs waits: the
answer's `agent.Answer.Before` hands it to the next model call, so it is stored ahead of that call.
When the answer ends with no other call, the waiting messages start the next answer.

| Claim | Proven by |
|---|---|
| An answer outlives its request and the page | `TestChat_AnswerOutlivesItsRequestAndThePage` |
| A message sent mid-answer joins at the next model call | `TestChat_AMessageSentMidAnswerJoinsAtTheNextModelCall`; browser: "a message sent while the answer runs waits in the strip above the composer, and leaves it once it joins" |
| A message waiting when the answer ends starts the next | `TestChat_AMessageHeldWhenTheAnswerEndsStartsTheNext` |
| Stop and Escape each stop the answer | `TestChat_StopCancelsTheAnswerAndItsReplyEndsIncomplete`; browser: "while the answer runs, Stop replaces Send, and Stop and Escape each stop it" |
| Shutdown cancels the answer, stores its end, and leaves the reply incomplete | `TestChat_ShutdownCancelsTheAnswerAndStoresItsEnd`, `TestService_ShutdownLeavesTheStreamingReplyIncomplete` (`lab/chat/test`) |
| A crash-cut answer continues | `TestChat_ContinuesAnAnswerACrashCutOff`; browser: "an unfinished session shows Continue after its items, and the composer is disabled until it is continued" |
| An answer, and Continue, take the session's model as it stands, and with none configured a message is refused | `TestChat_TheSessionsModelPicksTheModel`, `TestChat_ContinuesAnAnswerACrashCutOff`, `TestChat_RefusesAMessageWithNoModel` |
| A refused send and a failed answer show their problem, and the text goes back | browser: "a refused send and a failed answer each show their problem in the alert above the composer, and the text goes back" |

## Session settings

Each session has its settings, the model alias and the network, which the lab stores beside the
session in its data directory, one JSON file per session written through a temporary file renamed
over it. A new session's are the first alias with the network off. A file that doesn't parse gives
the defaults, and an alias the lab isn't configured with gives the first.
`PUT /api/sessions/{id}/settings` validates and stores them, and publishes the session's
`lab.session.updated`, which carries them, as do the session's read and the list. It is refused
with a 409 while the session's answer runs or waits on decisions. An answer, a sent message's or
Continue's, takes the settings as they stand when it starts; nothing records them per answer.

The toolbar shows the open session's settings, as the service gives them, in read-only
indicators, one per setting, the network's On in the warning color. After them, the Session
settings button, its menu glyph and `m`, opens the dialog that holds every setting. A change there
is stored at once, and the indicators show it before the service answers; when the service refuses
it, the change is rolled back and its problem shows above the composer. While the answer runs or
waits, the controls are disabled and the dialog opens on its heading. Before a new session's first
message, the page keeps its settings, the defaults, and the message stores them when it starts the
session.

| Claim | Proven by |
|---|---|
| A new session takes the defaults | `TestChat_ANewSessionTakesTheDefaultSettings` |
| The settings are validated, and a message carries only its text | `TestChat_ValidatesTheSettingsAndTheMessage` |
| The settings are stored, published, and survive a restart | `TestChat_SettingsAreStoredAndPublishedAndSurviveARestart` |
| Settings the lab can't use take the defaults | `TestChat_SettingsTheLabCantUseTakeTheDefaults` |
| The settings are locked while the answer runs or waits, the dialog opening on its heading | `TestChat_SettingsAreLockedWhileTheAnswerRuns`, `TestTools_TheSessionsNetworkGivesTheAnswerTheNetworkToolkit`; browser: "while the answer runs or waits the settings are disabled, the dialog opening on its heading, …" |
| The indicators show the open session's settings before the Session settings button, read as "Model agent, Network Off", and switch with the session | browser: "the indicators before the Session settings button show the open session's settings, …" |
| The indicators are status: no tab stop, no role, nothing to click | browser: "the indicators are status: Tab skips them, …" |
| The network's indicator is in the warning color while On, and not while Off | browser: "the network's indicator is drawn in the warning color while On, …" |
| The dialog lists Model and Network, and a change is stored at once and shown by the indicators | browser: "the dialog lists Model and Network, each change is stored at once and shown by the indicators, …" |
| `m` opens the dialog on its first control, worked by keyboard, Escape closes it and focus returns, and `m` does nothing in the composer's field or over another dialog | browser: "M opens Session settings on its first control, …", "M types into the composer's field, …"; Help lists it: "Help lists T, ? and S, …" |
| A refused change rolls back, the indicators with it, and shows its problem | browser: "a refused change rolls back, its problem shown above the composer, and the indicators with it" |
| A reload keeps the session's network, and a new session starts off | browser: "a reload keeps the network on for the session it was set in; …" |

## Tools and approvals

The lab builds the toolkit twice at startup, with the network off and with it on, each restricting
the lab's data directory. An answer gets the one its session's network setting names. Where the
kernel can't hold a command, the answers get the file tools alone, and the log says why.

A call is decided by the rules stored in the session's scope, then the lab's scope, and then by the
lab's own rule, which asks on every `run_command`. A call that none of them matches takes
`policy.Default`, so the file tools run without asking. An answer that stops at waiting calls leaves
its session waiting. The card at the thread's end shows each call, with a command's description over
the command, and takes one decision on each: Allow once, Always allow where the call gives its
label, or Deny with a note. Always stores its rule in the session's scope. Each output's line
carries its outcome: Ran, when the call's tool started; Denied, when the person denied it; or
Refused, when it never started for another reason, such as a policy denial. The outputs that
close a cancelled or failed answer carry none.

| Claim | Proven by |
|---|---|
| A file call runs without asking | `TestTools_AFileCallRunsWithoutAsking` |
| A command waits, and runs once approved | `TestTools_ACommandWaitsAndRunsOnceApproved`; browser: "Send decisions waits for a choice on every call, then posts one decision on each" |
| A denial sends its note to the model | `TestTools_ADenialSendsItsNoteToTheModel` |
| A call policy denies is refused | `TestTools_ACallThePolicyDeniesIsRefused` |
| Always stores a rule, and the next matching call runs | `TestTools_AlwaysStoresARuleAndTheNextMatchingCallRuns` |
| Decisions that don't decide each call once are refused | `TestTools_RefusesDecisionsThatDontDecideEachCallOnce` |
| The session's network gives the answer the network's toolkit | `TestTools_TheSessionsNetworkGivesTheAnswerTheNetworkToolkit` |
| The lab's data is restricted from the tools | `TestTools_TheLabsDataIsRestricted` |
| The card shows a command's description over its command, with a Network on condition when its session has the network | browser: "a waiting session's calls show at the thread's end: …" |
| Each session setting comes from the registry: a row in the dialog, an indicator in the toolbar, phrased on the status line, shown as a condition | browser: "the dialog lists Model and Network, …", "while the answer runs or waits the settings are disabled, …", "a waiting session's calls show at the thread's end: …" |
| Each output's line carries its outcome | browser: "each call's output line carries its outcome" |
| A session waiting elsewhere is counted and said in a polite live region | browser: "a session waiting elsewhere is counted on the Sessions button and said in a polite live region, with no toast" |

## The page's layout

The page is web-foundation's application page: exactly the viewport's height, and never scrolling.
The view is a `.fixed-rows` column, and the list and the thread each scroll in their own region.

| Claim | Proven by |
|---|---|
| Nothing scrolls sideways and the page never scrolls, at 390px and 1280px, under forty sessions and unbroken text | browser: "at 390px nothing scrolls sideways and the page never scrolls; the list and the thread scroll in their own regions" |
| A 300-line output, a long command, and four waiting calls scroll inside the thread, the command wrapped, at both widths | browser: "overflowing content scrolls inside the thread at 390px and 1280px: …" |
| At 390px the list is a modal drawer, the header and toolbar each fit one row, the Sessions button's count over its corner, and the Session settings button is its menu glyph and `M` at both widths | browser: "at 1280px the list sits beside the thread; …", "at 390px the header and the toolbar each fit one row, …" |
| At 390px a 40-character alias is cut with an ellipsis, its title in full, with the toolbar one row of the same height and the button in its place | browser: "at 390px a 40-character alias is cut with an ellipsis, …" |
| `t` opens the drawer at 390px, focus in it, Escape closing it and focus returning; docked at 1280px it focuses the open session's row; it does nothing in the composer's field or over a dialog; and Help lists it | browser: "at 390px T opens the sessions drawer, …", "at 1280px, the list docked, T focuses the open session's row, …", "T types into the composer's field, …", "Help lists T, ? and S, …" |
| The status line is a line tall, and the Model select and the Network toggle keep their widths | browser: "the status line is a line tall whether it holds text or not", "the Model select keeps its width whatever its option, …" |
| The composer's field keeps its height from empty to typing | browser: "the composer's field keeps its height from empty to typing, at 390px and 1280px" |
| A code block's long lines wrap by default, and scroll in their own box once Code lines is scroll | browser: "at 390px a long unbroken line in an output and in arguments wraps, nothing sideways, until Code lines in Settings is set to scroll" |

The screenshot review at the end of `lab-shell` captured the view at 390px and 1280px, light and
dark, behind the fixture with forty sessions, a first message past 200 characters, a long command
and description, a 300-line output, and four waiting calls. It found no layout defect.

## What Mikoshi taught

The lab takes these from Mikoshi's chat views (capstone-mikoshi `5d2e275` `web/README.md`):

- **The view's rows.** A `.fixed-rows` column stacks the toolbar, the thread, the status line, the
  queued strip, and the composer, and the thread's frame is the region that scrolls.
- **Decisions in the thread.** The calls a session waits on show in `sl-call-decisions`, slotted
  after the thread's items, inside its frame. The element holds no choice: the view keeps the
  draft.
- **The queue.** A message sent while an answer runs waits and joins it, rather than being refused.
- **The list.** The sessions sit in `sl-drawer`, docked at 48rem and wider and a modal drawer below.
- **One polite live region** says what happens in another session.
- **The design lines.** A view is finished at 390px and 1280px, light and dark, its layout from
  web-foundation alone, as [STANDARDS.md](../STANDARDS.md) says.

## Known limits

- **Some state is kept in memory only.** A failed answer's text and the `unsent` messages are lost
  on a restart.
- **Escape outside a field is consumed** even with nothing running.
- **A clean shutdown's Incomplete never reaches the open page.** Ctrl-C cancels the answer, but
  the page shows Reconnecting… with the reply still marked Streaming. After the restart, the reread
  drops the uncommitted text, and the session reads Done.
- **Each model call is capped at 4,096 output tokens**, reasoning included (`maxOutputTokens` in
  `lab/chat/answer.go`), so a long reasoning answer can fail with `max_output_tokens`. It shows as
  Failed, with its problem above the composer.
- **The browser tests depend on the host's fonts.**
- **The check's gofmt gate walks `lab/client/node_modules`.**
