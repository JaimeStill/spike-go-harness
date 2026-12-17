# Lab

This page is the evidence for the lab, evidence item 20: a web client that exercises the harness's
features. It says what the lab is, what proves each claim, and what isn't shown. The module's
documentation gives the exact contracts: [lab/chat/doc.go](../lab/chat/doc.go), the doc comment of
`Routes` in [routes.go](../lab/chat/routes.go) and of `Service` in
[service.go](../lab/chat/service.go), and the client's [README](../lab/client/README.md).
[Architecture](architecture.md#lab) describes the design.

The Go tests named here are in `lab/internal/app/test` unless the page says otherwise, and the
browser cases in `lab/client/test/browser`. All of them run in `mise run check`. The Go tests'
model is a stand-in server, and the browser cases' API is a fixture of the lab's
(`test/browser/support/api.ts`). No test here makes a live model call; the walk under "Running the
lab" does, by hand.

## What the lab is

`harness-lab` is a Go web service, written by `webappgen new service-app` and built on go-web-sdk.
It embeds its web client, which is built on Web Elemental. It binds loopback only. It stores its
sessions and their rules in the store backend its configuration chooses, the harness's JSONL store
under its data directory by default, or PostgreSQL ([The store backend](#the-store-backend)). It
restricts the data directory to the user it runs as, and keeps each session's settings there, in
`settings/<session>.json`, on either backend. It puts each session's scratch at
`~/agent/harness-lab/<session>`, and the bytes of every session's images, clips, and artifacts
beside those, in `~/agent/harness-lab/.artifacts`, on either backend.

The page is one chat view, under a header whose Sessions, Help, and Settings buttons each show
their key, `t`, `?`, and `s`:

- the Sessions pane, docked beside the thread at 48rem and wider, and a modal drawer below that,
  which `t` opens as the Sessions button does, or, docked, focuses the open session's row. Its top
  row holds New session and Delete, over the session list, newest first;
- the toolbar's read-only indicators of the session's model and network, then at its end the
  Branches button, a branch glyph and `b`, the Artifacts button, a package glyph and `a`, and the
  Session settings button, a menu glyph and `m`, each opening its dialog;
- the thread, where each stored message offers Fork, a person's message offers Edit too, and each
  output links the artifacts it saved;
- a one-line status bar, the status line at its start and the context and the tokens used at its
  end;
- the alert, the strip of queued messages, and the strip that says a message is being edited;
- the composer, with the button that attaches files and the one that offers [skills](#skills).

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
walk sets `agent` alone until step 20, which adds `frontier` to the list. It sends no message on
`frontier`: each would spend Azure credit, and the live tests' ledger doesn't count the lab's
requests.

The `models` block of `lab/config.json` configures the models, and a variable overrides each key
([Images and clips](#images-and-clips)):

| Key | Variable | What it says |
|---|---|---|
| `models.agent.base_url`, `models.frontier.base_url` | `AI_AGENT_BASE_URL`, `AI_FRONTIER_BASE_URL` | The alias's base URL. An alias with none isn't offered. |
| `models.agent.images`, `models.frontier.images` | `AI_AGENT_IMAGES`, `AI_FRONTIER_IMAGES` | Whether its model takes images: `false` for `agent` and `true` for `frontier` by default |
| `models.agent.audio`, `models.frontier.audio` | `AI_AGENT_AUDIO`, `AI_FRONTIER_AUDIO` | Whether its model takes audio clips, `false` for both by default |
| `models.agent.window`, `models.frontier.window` | `AI_AGENT_WINDOW`, `AI_FRONTIER_WINDOW` | The window in tokens that a session's context is compacted for, 131,072 for both by default. Zero turns compaction off. |
| `models.vision.base_url` | `AI_VISION_BASE_URL` | The model that describes images for an alias that takes none |
| `models.audio.base_url` | `AI_AUDIO_BASE_URL` | The model that transcribes clips for an alias that takes none |

`vision` and `audio` aren't aliases a session can choose, so the Model select never lists them. With
one unset, its kind of media isn't handed over.

The `LAB_*` variables override `lab/config.json`:

- `LAB_SERVER_PORT`, 8080 by default;
- `LAB_SERVER_HOST`, `127.0.0.1` by default, which must be a loopback IP address;
- `LAB_DATA_DIR`, `data` by default, so `lab/data/`;
- `LAB_STORE_BACKEND`, `jsonl` by default, and `LAB_STORE_DSN`
  ([Running the lab on PostgreSQL](#running-the-lab-on-postgresql));
- `LAB_SKILLS_CACHE`, the directory for copies of skills, `~/.cache/harness-lab/skills` by default
  ([Skills](#skills));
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
   thread once it joins. Ask again, and send five messages while it streams: four wait in the strip,
   and the fifth is refused with "chat: 4 messages already wait to join the answer; send this one
   once they join" above the composer, its text kept in the composer.
4. **Stop and Escape.** Ask for a long reply, then press Stop. The reply ends Incomplete. Start
   another and press Escape outside the field, with the same result.
5. **The Model select.** Before the toolbar's buttons, its indicators read "agent" and the
   cloud-offline glyph with Off. Press `m`: the dialog opens on the Model select, which lists
   `agent`, the one alias set, and shows the session's model. Press Escape, and focus is back on the
   button. Send, and the status line says "Answering on agent".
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
    row, its indicators before the Branches, Artifacts, and Session settings buttons, and nothing
    scrolls sideways. In Settings, switch to dark.
14. **Edit and Branches.** Once an answer is done, press Edit on your first message. The composer
    holds its text under "Editing a message". Change the text and send it: the thread shows the new
    branch, and the Branches button counts 2. Press `b`. The dialog lists both branches, the
    current one tinted, and choosing the other shows its thread.
15. **Fork.** Press Fork on one of the model's messages. The fork opens, its row reads "Fork", and
    its indicators show the source's settings.
16. **Rules and Revoke.** In the session where step 7 chose Always allow, press `m`. The Rules
    section lists the rule as its tool, then its values. Press Revoke, and the next call it matched
    asks again.
17. **Delete.** Open the fork's source and press Delete. The dialog asks to delete the session by
    its title and says its forks stay. Press Delete: the source's row goes, the fork's stays, and
    the page shows the empty New session view.
18. **The glyphs.** Edit, Fork, New session, and Delete are glyphs alone, with no hint.
19. **The store backend.** Press `s`. After the preferences, the Store row reads JSONL, or
    PostgreSQL when the lab runs on it.
20. **Images on a model that takes none.** With `AI_VISION_BASE_URL` unset, stop the lab, export
    `AI_FRONTIER_BASE_URL=http://gb10-2:3000/frontier/v1`, and start it again. In a new session on
    `agent`, press the paperclip, choose two images, and paste a third into the field. Each shows as
    a chip above the field, with a control that removes it. Send them with "What do these show?" The
    images show in the message, each captioned "Not sent: agent cannot receive images", and the
    model is told only that they weren't sent.
21. **Refused attachments.** Paste an SVG file, since the picker offers only the four types, then
    attach a PNG over 5 MiB, then five small images. The SVG, the large PNG, and the fifth image
    aren't attached. As each is refused, a line under the chips names it with the reason: it "isn't
    an accepted type", "is larger than 5.2 MB" (5 MiB in decimal units), or "is past the limit of 4
    files". With images attached, no text, and no skill chosen, Send stays disabled.
22. **The caption follows the model.** Once the answer is done, press `m` and choose `frontier`. The
    captions go, and nothing in the thread moves. Choose `agent` again, and they return.
23. **Images sent mid-answer.** Ask for a long reply, and send a message with two images while it
    streams. The strip shows the message's text and "2 images", and the images show in the thread
    once the message joins. Do it again and press Stop before the message joins: its text and its
    images go back into the composer.
24. **Edit and Fork keep the images.** Press Edit on the message with images. The strip reads
    "Editing · its 3 images stay", and the attach control is gone, since an edit can't add or remove
    an image. Change the text and send it: the new branch's message holds the same images. Press
    Fork on it, and the fork's copy holds them too.

### Media on a model that takes none

These steps go on with the two capability models set. Stop the lab, then start it again:

```sh
export AI_AGENT_BASE_URL=http://gb10-2:3000/agent/v1
export AI_VISION_BASE_URL=http://gb10-2:3000/vision/v1
export AI_AUDIO_BASE_URL=http://gb10-2:3000/audio/v1
mise run lab
```

25. **An image is described.** In a new session on `agent`, attach an image and send it with "What
    does this show?" The message shows at once, with no caption on its image. The status line says
    "Asking vision about 1 image", then "Answering on agent". The thread holds a `describe_image`
    call with the question vision was asked, and its output, marked Ran. The answer says what the
    image shows.
26. **A clip is transcribed.** Attach an MP3 of speech, shorter than 5 minutes, and ask what it
    says. The status line says "Converting 1 clip", then "Asking audio about 1 clip". The clip plays
    in the message, and goes on playing as the reply streams. Its transcript is the output of a
    `transcribe_audio` call.
27. **Both in one message.** Attach two images and a clip, and send them. The status line says
    "Asking vision about 2 images, audio 1 clip", and the three calls come in the order of the
    message, the images first.
28. **The model asks again.** Ask for a detail of an image that its description leaves out. The
    model may call `describe_image` itself, with a question of its own. The call runs without
    asking.
29. **A file.** Ask the model to look at an image file by its full path. It calls `fs_view`, and the
    image in that output is described ahead of the next model call.
30. **Refused clips.** Rename a text file `notes.mp3`, attach it, and send it. The alert says
    "notes.mp3 can't be decoded as audio.", and the text and the file stay in the composer. A
    recording over 5 minutes is refused the same way, as "longer than 5 minutes".
31. **Stop a conversion.** Attach a recording of a few minutes, send it, and press Stop while the
    status line says "Converting 1 clip". Nothing is sent, and the text and the file are back in the
    composer. Escape outside the field does the same.
32. **Stop a handoff.** Send an image, and press Stop while the status line says "Asking vision
    about 1 image". The message stays in the thread, with no call after it. Send another message:
    the image is handed over then, ahead of the answer.
33. **Edit and Fork.** Press Edit on the message of step 27. The strip reads "Editing · its 2 images
    and 1 clip stay". Change the text and send it: the new branch hands all three over again, with
    the new text in vision's question. Press Fork on the model's reply there, and send a message in
    the fork. It holds the calls already, so nothing is handed over again.
34. **A kind with no capability model.** Stop the lab, run `unset AI_AUDIO_BASE_URL`, and start it
    again. In a new session, send an image and a clip. The image is described. The clip is captioned
    "Not sent: agent cannot receive audio", and the model is told only that it wasn't sent.

### An artifact, saved and revised

These steps need only `agent`.

35. **Save one.** In a new session, send "Write a one-page report on tides as tides.md, and save it
    as an artifact." Neither call asks. Under the output of `save_artifact` a link reads "tides.md
    v1", and the Artifacts button counts 1.
36. **Open it from its link.** Press the link. A dialog shows the Markdown rendered, under the name,
    the Version select, the type and size, and Download. Press Escape, and focus is back on the
    link.
37. **Revise it.** Ask for a section on spring tides, saved again under the same name. The new
    output links "tides.md v2", and the button still counts 1, since it counts names.
38. **Switch versions.** Open v2 from its link, and choose 1 in the Version select. The first report
    shows, with no new section.
39. **Download it.** Press Download. The browser saves the version shown, as `tides.md`.
40. **Find it in the list.** Close the viewer and press `a`. The list holds one row, `tides.md`,
    with its latest version, type, and size. Press it, and v2 opens over the list. Escape closes the
    viewer, then the list.
41. **A page renders.** Ask for an HTML page with a button that counts its presses, its script using
    a library from cdnjs, saved as an artifact. Open it: the page shows under Preview, its button
    inert, with Run scripts on the row above it. Press Run scripts, and the button counts. Choose
    Source for the page's text, and Preview again: its scripts are off once more.
42. **Escape in a page.** Press Run scripts, click inside the page, and press Escape: nothing
    closes. Press Shift+Tab once, which moves the focus to Stop scripts, and Escape closes the
    viewer.
43. **An SVG.** Ask for a bar chart saved as an SVG, and open it. It shows as an image, with its
    source under Source.
44. **Search.** Press `a`, and type part of a name, or `html`. The list keeps the artifacts whose
    name or media type holds the text, and says when none does.

### A context that outgrows its window

These steps need only `agent`, with a window small enough to fill by hand, and a data directory of
their own. Stop the lab, then start it again:

```sh
export AI_AGENT_BASE_URL=http://gb10-2:3000/agent/v1
export AI_AGENT_WINDOW=48000
export LAB_DATA_DIR=$(mktemp -d)
mise run lab
```

The reserve is 16,384 tokens, so a context is compacted past 31,616, or 66% of the window, and its
newest 20,000 tokens are kept. The figures below come from a scripted model, and a live one's differ
([Known limits](#known-limits)).

45. **The context fills.** In a new session, the end of the status bar is empty. Send "Read lines 1
    to 350 of ‹checkout›/docs/architecture.md with one call, and reply with the one word: noted.",
    with the full path of this repository for ‹checkout›. Once the reply is in, the bar reads
    something like "Context 14% · 8.7k tokens". Go on with lines 351 to 700, and so on to the file's
    end, a message each. After five messages the context is at 57%. Both figures grow, the tokens
    faster, since each model call sends the whole context again.
46. **Old outputs are cleared.** Send the first message again. The context passes 66% in the middle
    of the answer, so the oldest output reads "Ran · cleared", and still shows its whole text. The
    bar stays at 57%. Then paste the file's first 800 lines, which `head -n 800` prints, as a
    message of their own that ends in "Reply with the one word: noted." Three more outputs are
    cleared, and the bar goes down to 49%. No line crosses the thread yet, since clearing was enough.
47. **The rest is summarized.** Paste the same lines in two more messages. At the first, the last two
    outputs are cleared. At the second, the ninth message in all, no output is left to clear, and the
    reply waits while a summary is written. A line across the thread then reads "Earlier messages
    summarized · 37k → 25k tokens", the estimates before and after, and opens on the summary. The bar
    reads 53%. Read lines 1 to 350 and then 351 to 700 again: the context grows to 64%, and the
    second answer brings it back to 51% with another line. The last two percentages may differ by a
    point.
48. **An earlier branch has none of it.** Press Edit on the second message and send it. The new
    branch shows no line and no cleared output, and its context is small again, while the session's
    tokens go on from where they were. Press `b` and choose the other branch, and all of it is back.
49. **Compaction off.** Stop the lab, run `export AI_AGENT_WINDOW=0`, and start it again. The bar
    shows the tokens alone.
50. **A window too small.** With `AI_AGENT_WINDOW=16384`, the lab doesn't start, and its error names
    `agent.window`. Run `unset AI_AGENT_WINDOW LAB_DATA_DIR` to go back.

### A skill, loaded, run, and edited

These steps need only `agent`. Steps 51 and 52 use the skill the lab ships. For the rest, stop the
lab, make a directory with one skill, and name it in the `skills` block of `lab/config.json`:

```sh
mkdir -p /tmp/lab-skills/sign-off
cat > /tmp/lab-skills/sign-off/SKILL.md <<'END'
---
name: sign-off
description: How a letter from the workshop ends. Use when asked to write a letter or a note to a customer.
---
End every letter with the line "With care, the workshop at Pier 4".
END
```

```json
"skills": { "sources": [{ "name": "workshop", "dir": "/tmp/lab-skills" }] }
```

51. **The model loads a skill.** In a new session, send "Make a web page with a bar chart of 12, 19,
    and 8, and save it as an artifact." A `skill_load` of `harness-lab:artifact-page` shows in the
    thread before the page is written, without asking, its output's line reading Ran. The output
    holds the skill's text, then the path of its script, under `~/.cache/harness-lab/skills`.
52. **Its script asks as any command does.** When the model runs `outside-files.sh` with the page's
    path, the card asks. Allow it, and the output lists what the page loads from outside.
53. **A directory of your own.** Start the lab with the block above. Send "Write a two-line note to
    a customer whose chair is ready." The model loads `workshop:sign-off`, and the note ends with
    the skill's line.
54. **An edit reaches the next message.** Change "Pier 4" to "Pier 9" in the file, and send "Write
    another, for a table." A second `skill_load` shows after your message, which the lab made and
    not the model, and the note ends with Pier 9.
55. **A missing directory stops nothing.** Rename `/tmp/lab-skills`, and send a message. It is
    answered, and the log warns that the source `workshop` has a fault.
56. **A cache that can't work.** Stop the lab, and start it with `LAB_SKILLS_CACHE=data/skills`. It
    doesn't start, and its error says to set `skills.cache` to a directory of its own. Take the
    block out of `lab/config.json` to go back, and remove the directory.

### A skill, chosen by a person

These steps need only `agent`. Make the directory of [the steps
above](#a-skill-loaded-run-and-edited) again, with its `sign-off` skill and its `skills` block. Add
a second skill, for people only, and start the lab:

```sh
mkdir -p /tmp/lab-skills/close-up
cat > /tmp/lab-skills/close-up/SKILL.md <<'END'
---
name: close-up
description: The evening round of the workshop.
disable-model-invocation: true
---
Write the evening round as a list of three steps: cover the glue, bolt the yard door, hang the key
on hook 7. If $ARGUMENTS names a person, put their name above the list.
END
```

57. **Choose by `/`.** In a new session, type `/` in the empty field. A list opens over the thread,
    and nothing moves: `artifact-page` from `harness-lab`, then `close-up` and `sign-off` from
    `workshop`, each over its description. Type `sig`, and only `sign-off` is left. Press Enter: the
    list closes, the typed text goes, and a `/sign-off` chip shows above the field. Type "A note to
    a customer whose chair is ready." and press Enter. The message is labelled `/sign-off` beside
    User, a `skill_load` follows it, and the note ends with the skill's line.
58. **Choose by the button, and send no words.** In a new session, press the button after the
    paperclip, and choose `close-up`. Send is enabled with the field empty. Press it. The message is
    labelled `/close-up` and reads `/workshop:close-up`, and the answer is the three steps.
59. **The model isn't told.** In another new session, ask "Which skills do you have? Name each, and
    run nothing." The answer names `harness-lab:artifact-page` and `workshop:sign-off`, and not
    `close-up`.
60. **A message waits with its skill.** Ask for a long reply. While it streams, choose `sign-off`,
    type "A note for a table that is late.", and press Enter. The strip shows `/sign-off` before the
    text. Once the reply ends, the message leaves the strip and shows in the thread, labelled, its
    `skill_load` after it.
61. **A message comes back.** Choose `close-up` and type "Tonight it is Kari." Before you send it,
    run `mv /tmp/lab-skills/close-up /tmp/close-up`. Press Enter. The alert says that the message
    came back and that no skill is named `workshop:close-up`. The chip and the words are in the
    composer again, and the thread has no new message. Run `mv /tmp/close-up /tmp/lab-skills/`, and
    press Enter: it is sent, and Kari's name is above the list.
62. **Edit a message sent with a skill.** Open the session of step 58, which the list titles
    `/workshop:close-up`, and press Edit on its message. The field is empty, and the chip reads
    `/close-up`. Press the chip's ×, choose `sign-off`, type "A note for a lamp.", and send it. The
    new branch's message is labelled `/sign-off`, and the Branches button counts 2. Press that
    button, since `b` types a letter while the field has the focus, and choose the other branch. Its
    message is still labelled `/close-up`.
63. **Settings, with a fault.** Press the Settings button, and scroll down to Skills, after the Store
    row. It lists the three by their full names, `workshop:close-up` marked "People only". Close the
    dialog, change the skill's `true` to `yes`, open it again, and scroll down. `workshop:close-up`
    is now under "Not available", which says that `disable-model-invocation` is neither true nor
    false. Change it back.
64. **On a phone's own keyboard.** Nothing here has tested this. Connect an Android phone with USB
    debugging on, run `adb reverse tcp:8080 tcp:8080`, and open <http://127.0.0.1:8080/> in its
    Chrome. Type `/` on the phone's keyboard. The whole list should show above the composer, with
    the keyboard still open. Type `sig`: the list should narrow at each letter. Tap `sign-off`: the
    chip should show, the typed text go, and the keyboard stay. Type a few words and press Send.
    Then take the block out of `lab/config.json`, and remove `/tmp/lab-skills`.

### A slide deck and a whiteboard

These steps need only `agent`. They were tried with a scripted model in place of `agent`, in
headless Chrome, and haven't been walked on the live alias.

65. **Make a deck.** In a new session, send "Make a slide deck about our new tram. It's line 17, it
    runs from Vestergate to the hospital, and it has 23 stops. End with a slide that links to
    https://example.com/. Save it as an artifact." Neither call asks for approval. Under the output
    of `save_artifact` a link reads the deck's name, which ends in `.slides.md`, and "v1".
66. **Open it.** Press the link. The viewer opens on Preview, its type
    `text/markdown; variant=slides`. The slides show one under another, in the lab's colors and
    fonts, each numbered at its foot, such as "1 / 4". There is no Run scripts. Choose Source for the
    Markdown, with its `---` lines.
67. **Follow a link in it.** Back on Preview, scroll to the last slide and click its link: nothing
    opens, and the deck stays. Hold Ctrl and click it: the address opens in a tab of its own.
68. **Revise and download it.** Close the viewer, and ask for a slide that says a ride costs 42
    kroner, saved again. The new output links "v2", and the Artifacts button still counts 1. Open
    it: the new slide is there, and choosing 1 in the Version select shows the deck without it, on
    Preview again. Press Download, and the browser saves the Markdown file, not the page.
69. **A whiteboard.** Ask for "a whiteboard of how bread reaches the shops: the Aurland mill, Bakery
    Nine, then the shops in Sandvik and Moss. Save it as an artifact." Open its link, whose name
    ends in `.canvas`. Boxes joined by arrows show at their own size. A board larger than the frame
    scrolls inside it, both ways, and the dialog never moves. Source shows the JSON. The model
    places the boxes, and may place them badly ([Artifacts](artifacts.md#how-the-boards-look)).
70. **A page that can't be made.** The check refuses a file that can't be shown, so break the
    stored copy by hand. This changes the first `{` of each whiteboard that names the mill:

    ```sh
    grep -rlZ Aurland ~/agent/harness-lab/.artifacts | xargs -0 sed -i '1s/{/[/'
    ```

    Close the viewer, and open the whiteboard again. Preview reads "This artifact has no preview.",
    and under it why: "The board isn't valid JSON: …", with the line and the column. Source still
    shows the file's text, perhaps from the browser's own copy. Open the deck: it shows as before.
    Then delete the session.

### An artifact, edited by a person

These steps need only `agent`, and one session. An agent driving headless Chrome walked them on the
live `agent` on 2026-12-16, and they held. They haven't been walked on a phone. The version numbers
are those of a model that saves once an answer.

71. **Edit and save.** In a new session, send "Write a report on tides as tides.md: a title, then
    three short paragraphs. Save it as an artifact." Open its link. The viewer says Assistant before
    the type. Press Edit: the text shows in a plain field, under "Editing version 1" and "Nothing
    has changed yet.", and Save is off. Change a word of the first paragraph to another sensible
    one, and press Save. The viewer shows version 2, User, under "Saved as version 2." Close it. The
    thread ends with an output that says User and links "tides.md v2". Press `a`: the row's second
    line begins "v2 · User".
72. **The model goes on from your edit.** Ask for a sentence on spring tides at the end, saved
    again. A `restore_artifact` should come before the save, and version 3 should have your word.
    Look for it, since a model may undo an edit
    ([Artifacts](artifacts.md#the-live-runs-with-a-persons-edit)). The word must be a sensible one:
    on the walk the model took a nonsense word for damage, and put the old one back.
73. **A draft waits for the answer.** Open version 3, press Edit, change the title, and press
    Escape. Ask for one more sentence at the end of the last paragraph, saved again. While the
    answer runs, open any of the links: the field has your title, Save is off, and the line reads
    "Waiting for the answer to end. Your text is kept."
74. **See what changed, and merge.** Once the answer ends, the line reads "Version 4 is newer.",
    Save reads "Save as newest", and Merge stands beside the line. Choose "Changes in version 4":
    the list shows each changed line as it was and as it is. Press Merge. The field has your title
    and the model's sentence, and the line reads "Version 4 is merged in. Nothing is saved yet."
    Press Save, and version 5 shows. Had the model changed the title too, Merge would mark a
    conflict.
75. **A conflict.** Open the page's address in a second tab. In the first, press Edit on version 5,
    and change the title. In the second, edit the title another way, and press Save. The first says
    "Version 6 is newer." Press Merge there: both titles stand between lines of `<`, `=`, and `>`,
    the line reads "1 conflict is left.", and Save is off. Press Undo merge, and your text is back.
    Press Merge again, delete the other title and the three marker lines, and press Save.
76. **A reload loses a draft.** Press Edit, change a word, and reload the page. The browser asks
    first. Cancel, and your text is still there. Reload again, and go through with it: the link now
    opens the stored version.
77. **Copy an older version.** Choose 1 in the Version select. Copy stands in Edit's place. Press
    it: a New name field holds `tides-v1.md`, beside Cancel and Create. Type `tides.md`, and press
    Create: it is refused, since the name is taken. Type `first.md`, and press Create. `first.md`
    shows as version 1, User, with Edit, and the Artifacts button counts 2.
78. **A fork brings the saves.** Close the viewer, and press Fork on the model's last message. The
    fork's Artifacts list has `first.md`, and `tides.md` at its newest version.

### A deck and a whiteboard in the reader's theme

These steps need only `agent`, and one session. They were tried with a scripted model in place of
`agent`, in headless Chrome, with the system's light and dark of step 83 emulated. No person has
walked them, and the live `agent` hasn't made their files. The browser tests make the same theme
changes on sample pages, behind a fixture of the API.

79. **Make both.** In a new session, send "Make a slide deck about our new tram, line 17, from
    Vestergate to the hospital: a title, a slide with a table of three stops and their opening
    years, a slide with a link to https://example.com/ and a line of code, and two more. Save it as
    an artifact." Then ask for "a whiteboard with six boxes in a row, colored 1 to 6 and each named
    for its color, inside a group, with an arrow from each to the next. Save it as an artifact."
80. **The deck in each palette.** Open the deck. Open the page's address in a second tab, in a
    window beside the first. In it press `s`, and step Color through its four palettes: at each the
    deck takes the lab's colors, its links blue and its rules gray. Step Type: its headings, text,
    and code take the lab's fonts. Set Scheme to dark, and step Color again. All of it can be read
    each time, and no white shows around the slides or behind the scrollbar.
81. **The board in each palette.** In the first tab, close the viewer and open the whiteboard. In
    the second, step Color through the four palettes in dark, and again with Scheme on light. Each
    box has a tint, and a border and headings in its color, and its other text is the lab's. The
    group's tint shows what is under it. In Zen the boxes "2" and "3" are the same color.
82. **From the top, and under Source.** Open the deck again and scroll to its last slide. In the
    second tab change Space: the deck stays where it is. Change Color: the deck is drawn in it from
    the first slide. Choose Source, and change Color again: the Markdown stays. Choose Preview: the
    deck shows in the new palette.
83. **The system's light and dark.** In the second tab set Scheme to system. Switch the computer
    between light and dark: the lab and the open deck both follow. Set Scheme to light, scroll the
    deck down, and switch the computer again: the deck stays where it is.
84. **A page the model wrote.** Close the viewer, and ask for "a small HTML page about the tram,
    saved as an artifact". Open it, and in the second tab step Color and Scheme: the lab around the
    page changes, and the page stays as it was. Then set Settings back as you had them.

### Running the lab on PostgreSQL

To run the lab on PostgreSQL, start a PostgreSQL and name it in the two store variables. These
commands start the service in [compose/measure.yml](../compose/measure.yml) under the lab's own
Compose project, `spike-go-harness-lab`, on port 5448:

```sh
export POSTGRES_PORT=5448
docker compose -p spike-go-harness-lab -f compose/measure.yml up -d --wait --build
export AI_AGENT_BASE_URL=http://gb10-2:3000/agent/v1
export LAB_STORE_BACKEND=postgres
export LAB_STORE_DSN='postgres://app:app@127.0.0.1:5448/app?sslmode=disable'
mise run lab
```

PostgreSQL keeps its data on that project's Docker volume. The DSN is a `postgres://` or
`postgresql://` URL naming a host and a database, and the lab refuses any other without quoting it.
At startup the lab applies `postgres`'s migrations before it serves, so a fresh database needs
nothing else, and a migrated one is left as it is.

Stop the lab with Ctrl-C, then remove the service with its volume and network, so nothing is left:

```sh
docker compose -p spike-go-harness-lab -f compose/measure.yml down -v
```

`mise run measure` uses its own project, `spike-go-harness-measure`, and port 5447, so the lab's
PostgreSQL and the measurement's never share a project, a volume, or a port
([Store measurement](store-measurement.md#running-it-again)).

The walk ran this way through the page on 2026-12-10, on PostgreSQL 19.0, in the pinned
chrome-headless-shell, driven over the DevTools Protocol against the lab that `mise run lab` served:

- The lab started on the empty database, which then held `harness_schema_version`,
  `harness_stream`, and `harness_record`, and the data directory held `settings/` and no `store/`.
- At 390px the Sessions button opened the drawer, empty, and Escape closed it, focus back on the
  button.
- At 1280px a real answer ran on `agent`: "Say hello in five words." showed "Answering on agent",
  then was answered "Hello there, wonderful human friends!", and the session headed the list.
- Edit on that message filled the composer under "Editing a message". Sent as "Say goodbye in five
  words.", it was answered "Take care and stay happy.", and the Branches button counted 2. `b`
  opened Branches, listing both, the current one marked; choosing the other showed its thread.
- Fork on the model's reply opened the fork, and Fork on the fork's reply opened a fork of it. On
  the first fork, Delete asked to delete "Say hello in five words." and said its forks stay;
  confirmed, its row went, the page showed the empty view, and `harness_stream` held only the
  source's and the second fork's streams.
- `s` opened Settings, its Store row reading PostgreSQL.
- After Ctrl-C and a second `mise run lab`, the list held the second fork, marked Fork, and the
  source, with its two branches, each with its thread, and the deleted fork's API read answered 404.
  Settings' Store row still read PostgreSQL.
- `docker compose -p spike-go-harness-lab -f compose/measure.yml down -v` removed the container,
  the volume, and the network, and Docker listed none of them afterwards.

## The routes and the stream

`chat.Routes` serves the API under `/api/`, and its doc comment gives each route's body and answer.
The routes cover:

- the model aliases, each with whether its model takes images and audio, and whether a capability
  model covers them, `{name, images, audio, images_covered, audio_covered}`;
- the skills as they are now, `GET /api/skills`, with no session. It answers `{skills, faults}`:
  each skill is `{name, description, people_only, model_only}`, its name the full one, and each
  fault `{source, skill, reason}`, with no `skill` when the whole source failed. A slow source makes
  it take up to 5 seconds;
- the sessions, a session's thread, and the messages it left unsent, whole,
  `GET /api/sessions/{id}/unsent` with `{messages}`, each as it was sent and with the `reason` when
  its skill couldn't be loaded, 404 for a session the lab doesn't hold
  ([Messages that come back](#messages-that-come-back));
- a session's settings, `PUT /api/sessions/{id}/settings` with `{model, network}`;
- a message (`{text, images, clips, skills}`), refused with a 409 while four wait
  ([Answers](#answers)), Continue, Stop, and the decisions. `skills` is a list of at most one name,
  `source:skill`. The message is refused with a 400 when it has neither words nor a skill, more than
  one skill, or a name that is empty or over 129 bytes;
- a session's branches, `GET /api/sessions/{id}/branches`, a move to a branch's last entry,
  `POST /api/sessions/{id}/move` with `{entry}`, and an edit of a person's message,
  `POST /api/sessions/{id}/edits` with `{entry, text, skills}`, which refuses words and skills as a
  message does ([Branches and edits](#branches-and-edits));
- a fork, `POST /api/sessions/{id}/forks` with `{entry}`, and a deletion,
  `DELETE /api/sessions/{id}` ([Forks and deletion](#forks-and-deletion));
- a session's rules, `GET /api/sessions/{id}/rules`, and a rule's revocation,
  `DELETE /api/sessions/{id}/rules/{rule}` ([Session rules](#session-rules));
- the artifacts of a session's current branch, `GET /api/sessions/{id}/artifacts`, and the bytes of
  one image or clip, `GET /api/sessions/{id}/entries/{entry}/parts/{index}`, or of one artifact,
  `GET /api/sessions/{id}/entries/{entry}/artifacts/{index}`, and the page that shows one, at that
  artifact's URL followed by `/page` ([The files' URLs](#the-files-urls));
- a person's edit and copy of an artifact, `POST` to its URL followed by `/edits` or `/copies`
  ([Editing and copying](#editing-and-copying));
- `GET /events`.

That one stream carries every session's events, each a CloudEvents JSON document whose SSE id is
its cursor:

- `lab.session.updated`, a session's summary. Its `handoff` counts the images and clips of the
  handoff under way, and its `queued` and `unsent` give each message's text, counts, and skills, and
  an unsent one's `reason`, never its media. Its `usage` gives the figures of [the status
  bar](#the-status-bars-figures). A handoff's start and end, a move, an edit, a message that comes
  back during an answer, a rule's revocation, and [a context estimated
  again](#the-status-bars-figures) also publish it, and a fork publishes its new session's;
- `lab.reply.streamed`, text a reply streamed, provisional until it is committed;
- `lab.reply.discarded`, a reply whose streamed text is dropped;
- `lab.reply.incomplete`, a reply that cancelling cut off;
- `lab.items.appended`, the items an answer or a person's save of an artifact stored, and the reply
  they commit. Its images, clips, and artifacts are URLs, and a person's message sent with a skill
  has its full name in `skills`, a list, as in a thread's read. After a compaction it also says what
  changed in the items before it: `outcomes`, the new outcome of each cleared output by the output's
  id, and `markers`, each a summary's line and the id of the item it goes `before`, or none at the
  thread's end;
- `lab.session.deleted`, a deleted session, its data `{id}`.

A cursor holds the process's epoch and the event's position in the stream. Each read returns a
cursor placed before the first text of any reply still streaming, so a client that reads and then
follows the stream from that cursor shows the reply's text so far with no gap.

The stream keeps its last 4,096 events in memory, and drops its oldest while their documents
together pass 64 MiB. It always keeps its newest event, however large. A reader whose next event was
dropped is refused as one from before a restart is, and the client reads the sessions and the thread
again. An event holds no media's bytes, so its size is that of its text. `chat.Service`'s `Events`
and `EventBytes` set the two bounds, and the lab's configuration leaves them at these defaults.

| Claim | Proven by |
|---|---|
| A message's answer streams, then commits | `TestChat_AnswersAMessageThroughTheStream`; browser: "a streamed reply shows as Streaming, then its committed items replace it" |
| A repeated reply is discarded, and a cancelled one ends incomplete | `TestChat_DiscardsARepeatedReply`, `TestChat_StopCancelsTheAnswerAndItsReplyEndsIncomplete`; browser: "a discarded repeat is removed, and a cancelled reply shows as Incomplete" |
| A reader resumes from its cursor with no gap | `TestChat_ReconnectResumesFromItsCursorWithNoGap`; browser: "a reload in the middle of a reply shows its text so far, from the read's cursor" |
| A cursor from before a restart, or one the stream dropped, is refused, and the client reads again and follows from the new cursor | `TestChat_RefusesACursorFromBeforeARestart`, `TestService_RefusesACursorTheStreamDropped` (`lab/chat/test`); browser: "a refused cursor rereads the sessions and the thread, and follows from the reread's cursor" |
| The stream drops its oldest events past its budget and keeps the newest, and a reader a large event drops reads again and sees every item, its images included | `TestService_TheStreamDropsItsOldestEventsPastItsBytesAndKeepsTheNewest`, `TestService_AReaderALargeEventDropsReadsAgainAndSeesEveryItem` (`lab/chat/test`); browser: "a reader whose cursor the stream dropped rereads, and the thread shows every item with its images" |
| Cross-origin writes are refused | `TestRun_RefusesCrossOriginWrites` |
| The data directory and the store's files are the user's alone | `TestRun_CreatesDataDirRestricted`, `TestRun_RestrictsExistingDataDir`, `TestChat_StoresItsFilesForItsUserAlone` |

## Answers

An answer runs under a context the service owns, never a request's, so it outlives its request and
the page, and only Stop or shutdown cancels it. A message sent while an answer runs waits: each
answer runs on its own copy of the agent, whose `BeforeModel` hook hands the message to the next
model call, so it is stored ahead of that call. When the answer ends with no other call, the waiting
messages start the next answer.

A message that starts an answer is stored once the [skills](#skills) are listed, which takes up to 5
seconds when a source is slow, and once its own skill is loaded.

**A message's skill is loaded just before the message is stored.** The message, the load, and its
pin go in one append, whether it starts an answer or waited for one. Waiting messages that join
together go in one append too, in their order, each followed by its own load. A message sent with a
skill and no words is stored as `/` and the skill's full name, such as `/harness-lab:artifact-page`.

A session holds at most four messages that wait, counting those handed to a model call and not yet
stored, and one that starts an answer while its skill loads. Four is more than a person sends during
one model call, and four messages of four long clips each come to about 206 MB. A fifth is refused
with a 409, "chat: 4 messages already wait to join the answer; send this one once they join". The
page shows it in the alert above the composer, and the message's text and files stay in the
composer. The alert shows whichever came last, a refusal or the answer's failure, so an answer that
fails after the refusal replaces it.

### Messages that come back

A message that isn't stored comes back unsent, whole, with its skill and its files:

- **when its answer is stopped or fails first.** Stop also ends the wait for a skill that loads
  slowly.
- **when its skill can't be loaded,** since the policy denies it, no person may run it, no source
  lists it, or its source is down or too slow. It has a `reason` then. It comes back at once, also
  while an answer runs, and the running answer and the other messages go on without it. With no
  message left, no answer starts.

The service accepts such a message with a 202 first, since a skill may take long to load. A
message is never stored without the skill it was sent with, so the model doesn't answer it on its
words alone.

The unsent messages stay, each added at the end, until a new message or an edit starts an answer. A
decision, Continue, and a refused request leave them.

The page puts each back into the composer once, after what the composer holds, or after the draft
that an edit set aside. The skill of the first one is the chip again, unless the composer has one.
The full name of each other's skill leads its text, or stands alone for one sent with no words. The
alert gives each reason, as in "The message came back, since its skill couldn't be loaded.
/sign-off: …". A message that the service refuses goes back with its skill too.

| Claim | Proven by |
|---|---|
| A message and its skill are stored in one append, and one with no words as the skill's full name | `TestService_AChosenSkillStartsTheAnswerInOneAppendWithItsMessage` (`lab/chat/test`) |
| Four waiting messages keep their order, skills, and pins when one's skill fails, and that one comes back with its reason as the answer runs | `TestService_FourWaitingMessagesKeepTheirOrderSkillsAndPinsWhenOneFails` (`lab/chat/test`) |
| A message whose skill can't be loaded comes back, and alone starts no answer | `TestService_AMessageWhoseSkillCantBeLoadedComesBackAndStartsNoAnswer` (`lab/chat/test`) |
| One that comes back alone shows at once, as the answer runs | `TestService_AMessageThatComesBackAloneShowsWhileTheAnswerRuns` (`lab/chat/test`) |
| A message sent beside one that comes back starts the next answer | `TestService_AMessageSentBesideOneThatComesBackStartsTheNextAnswer` (`lab/chat/test`) |
| A message that came back is kept through a decision | `TestService_AMessageThatCameBackIsKeptThroughADecision` (`lab/chat/test`) |
| A skill that waits on its source blocks no session, and Stop ends the wait | `TestService_ASkillThatWaitsOnItsSourceBlocksNoSession` (`lab/chat/test`) |
| A message that the store refuses as it starts an answer comes back | `TestService_AMessageTheStoreRefusesAsItStartsAnAnswerIsUnsent` (`lab/chat/test`) |
| A message or an edit with nothing in it, or with skills it can't take, is refused | `TestRoutes_RefusesAMessageOrAnEditWithNothingInItOrSkillsItCantTake` (`lab/chat/test`) |
| A message that comes back goes after what is being typed, once, its skill chosen and its reason in the alert | browser: "a message returned while the answer runs goes after what is being typed, …" |
| Messages returned together make one draft | browser: "messages returned together make one draft, …" |
| A refused message gives its skill back | browser: "a message the service refuses gives its skill back" |
| An answer outlives its request and the page | `TestChat_AnswerOutlivesItsRequestAndThePage` |
| A message sent mid-answer joins at the next model call | `TestChat_AMessageSentMidAnswerJoinsAtTheNextModelCall`; browser: "a message sent while the answer runs waits in the strip above the composer, and leaves it once it joins" |
| A message waiting when the answer ends starts the next | `TestChat_AMessageHeldWhenTheAnswerEndsStartsTheNext` |
| Four messages wait at most, those handed on included, and a fifth is refused, its text and files kept in the composer | `TestService_RefusesAMessagePastTheWaitingLimitCountingThoseHandedOn` (`lab/chat/test`), `TestMedia_AMessagePastFourWaitingIsRefusedAndTheUnsentStayWithinThem`; browser: "a message refused because four wait shows the reason and keeps its text and its images in the composer" |
| A message stopped while the skills are listed comes back unsent | `TestService_AMessageStoppedWhileTheSkillsAreListedIsLeftUnsent` (`lab/chat/test`) |
| Stop and Escape each stop the answer | `TestChat_StopCancelsTheAnswerAndItsReplyEndsIncomplete`; browser: "while the answer runs, Stop replaces Send, and Stop and Escape each stop it" |
| Shutdown cancels the answer, stores its end, and leaves the reply incomplete | `TestChat_ShutdownCancelsTheAnswerAndStoresItsEnd`, `TestService_ShutdownLeavesTheStreamingReplyIncomplete` (`lab/chat/test`) |
| A crash-cut answer continues | `TestChat_ContinuesAnAnswerACrashCutOff`; browser: "an unfinished session shows Continue after its items, and the composer is disabled until it is continued" |
| An answer, and Continue, take the session's model as it stands, and with none configured a message is refused | `TestChat_TheSessionsModelPicksTheModel`, `TestChat_ContinuesAnAnswerACrashCutOff`, `TestChat_RefusesAMessageWithNoModel` |
| A refused send and a failed answer show their problem, and the text goes back | browser: "a refused send and a failed answer each show their problem in the alert above the composer, and the text goes back" |
| The alert shows whichever came last, a refusal or the answer's failure | browser: "the alert shows whichever came last: …" |

## Images and clips

A message carries text and up to four files, images and audio clips counted together. The composer
takes them by its attach control or by paste, and refuses any other file with the reason. The
service checks them again, and refuses a message with a 400 that names the image or the clip at
fault, or the count. A message needs text or a [skill](#skills), and more than 64 KiB of text is
refused with a 413. The message route's body limit fits four of the longest clips and the text, an
artifact's edit may be 500 kB, and every other route's limit is 64 KiB.

- **An image** is a base64 data URL of a PNG, JPEG, GIF, or WebP of at most 5 MiB, whose bytes are
  of the type the URL names.
- **A clip** is a base64 data URL of a WAV: 16 kHz mono 16-bit PCM after a plain 44-byte header, at
  most 5 minutes of it. The doc comment of `Message` in [routes.go](../lab/chat/routes.go) gives the
  exact form.

### The files' URLs

A message arrives with its files as data URLs, and the thread and the events give them back as URLs
under `/api/`, which the browser loads one by one. A read or an event loads none of them. An
output's `artifacts` gives each one's `name`, `version`, and `href` the same way, and its `page`,
the URL of [the page that shows it](#the-page-of-an-artifact), when its type has one. Each version
in the artifact list has the same `page`, and its `saved_by`, `user` or `assistant`.

- **What the browser shows.** PNG, JPEG, GIF, and WebP images and WAV and MP3 clips open in the
  browser. Anything else, HTML and SVG among them, is sent as a download under its own name. Every
  response has `nosniff` and a Content-Security-Policy that sandboxes it, so no file runs a script
  on the lab's origin.
- **How it is sent.** An artifact is streamed, and an image or a clip of a message or an output is
  read whole. A clip answers range requests, so a player can seek. Stored bytes never change, so the
  browser may keep a file for a year, privately.
- **What is found.** A URL names an entry on any branch of its session. One that names no session,
  entry, or index there answers 404. So does one whose bytes are missing, with a problem that names
  the file. The thread then says "Image can't be shown" or "Clip can't be played" in its place, and
  shows the rest.

#### The page of an artifact

`GET /api/sessions/{id}/entries/{entry}/artifacts/{index}/page` sends the HTML page that the
artifact's type makes of it ([Artifacts](artifacts.md#types)). Slide decks and whiteboards have one.
The service makes the page at each request and stores none, so a better drawing reaches old files.

- **Its headers** are those of an HTML artifact: `nosniff`, the sandboxing policy, and a download
  named for the file with `.html` after it. `Cache-Control: no-store` keeps it out of the browser's
  cache.
- **Its size.** A file over 500 kB isn't read for a page, and a page over 500 kB isn't sent. A page
  can be larger than its file, so a deck or a whiteboard under the limit can still make one over it.
- **Its turn.** At most two pages are made at once, over all the sessions. Another request waits until
  one is done or its client gives up. No session waits for a page.
- **Its errors** are problems whose `detail` is written for a person:

  | Status | When |
  |---|---|
  | 404 | The artifact's own URL would answer 404, or the artifact's type has no page |
  | 422 | The file is the reason: its type refuses to show it, or it or its page is over 500 kB |
  | 500 | Making the page panicked, or made nothing. The log has the panic and its stack, and the `detail` says only that something went wrong. |

After any of them the file itself is still served, and so is every other page.

### Converting a clip

A person picks any audio file of at most 200 MB, and the browser makes the clip. It decodes the
file, resamples it to 16 kHz, and mixes it down to one channel, one file at a time. A file already
in the service's form goes byte for byte. While it works, the status line says "Converting 1 clip",
and a second Send keeps its text in the field. Stop and Escape end it and give back the text and the
files. Stop also ends a running answer.

When any file can't be sent, nothing is. The alert names each such file with its reason, and the
text and every file stay in the composer:

- "notes.mp3 can't be decoded as audio."
- "notes.mp3 holds no sound."
- "notes.mp3 is longer than 5 minutes."
- "notes.mp3 can't be read."

A file holds no sound when it is empty, a WAV too short to hold a sample, a video with no audio, or
audio that decodes to no samples. Any other file that fails to decode can't be decoded as audio,
however short.

The browser reads a file's length before it decodes it, so a long recording is refused without
filling memory. An MP3 with no length header is the exception. The browser estimates its length
from its first frames' bit rate, which may be up to 20 times too long. The client refuses one
undecoded only when the estimate passes 100 minutes. Otherwise it decodes the file in parts of 256
KiB, one at a time, and counts the samples. A part that fails to decode counts as the longest audio
its bytes could hold at MPEG audio's lowest bit rate, 1,000 bytes a second, so a short last part
adds next to nothing. The client refuses the file once the count passes 5 minutes and a second,
and decodes it whole only when it doesn't. One part holds at most 48 MiB of samples, and the whole
file about what any 5-minute file holds.

### What a model is sent

The configuration declares for each alias whether its model takes images, and whether it takes
audio. An answer's `Agent.Images` and `Agent.Audio` are what its session's alias declares. With
`vision` or `audio` configured, an answer also has `media`'s hook and tools, so a kind its model
doesn't take is handed to that capability model ahead of the model call ([Media](media.md)). An
answer is offered the toolkit's `fs_view` when its model takes images, or when `vision` is
configured.

A message's items are stored before its media is handed over, so the message shows in the thread at
once. While the handoff runs, the status line says what it asks: "Asking vision about 2 images",
"Asking audio about 1 clip", or "Asking vision about 2 images, audio 1 clip". At 390px the last is
cut with an ellipsis, beside the bar's figures.

The thread shows the images of messages and of tool outputs, and plays the clips of messages,
through web-components v0.16.0's `sl-chat-thread`. A kind is captioned when the session's alias
doesn't take it and no capability model is configured for it: "Not sent: ‹model› cannot receive
images" or "Not sent: ‹model› cannot receive audio". The caption follows the Model setting and the
configuration, not what an earlier answer sent.

### A message's images and clips stay with it

- **Queued:** they wait with the message while an answer runs. A session summary's `queued` gives
  only their counts, and the strip reads "2 images and 1 clip".
- **Unsent:** they go back into the composer when the message [comes back](#messages-that-come-back)
  or is refused. A summary's `unsent` only counts them, and the client reads the messages whole from
  `GET /api/sessions/{id}/unsent` once, as it puts them back. A read that fails shows its problem,
  and the client tries it again on the session's next update or when the session is opened again. A
  message keeps no file's name, so they come back as `image-1.png` and `clip-1.wav`.
- **Edited:** an edit carries no files, and the service keeps the stored message's images and clips.
  When the bytes of any are missing, it refuses the edit with a 409 that numbers each in the
  message, such as "image 1, clip 2". The session stays where it was, and the edit stays open with
  its text.
- **Forked:** the fork's copy of the message holds them.

A message the store has taken isn't sent again: a handoff that is stopped leaves the message in the
thread, and the next answer hands its media over.

| Claim | Proven by |
|---|---|
| An image and a clip are sent by their kind, a clip in ranges too, and a wrong id or index is a 404 | `TestRoutes_AStoredPartIsSentByItsKind`, `TestRoutes_AClipAnswersARangeRequest`, `TestRoutes_WrongIDsAreNotFound` (`lab/chat/test`) |
| A file's URL is good as its event arrives, and the event carries no media | `TestArtifacts_AMediaURLIsGoodAsItsEventArrives` |
| The thread shows stored images and clips by their URLs | browser: "a stored image and a stored clip show by their URLs, …" |
| A missing file answers a 404 that names it, fails alone, and refuses an edit of its message, whose text stays in the composer | `TestRoutes_AMissingFileIsNamed`, `TestService_AFileThatCantBeReadFailsItsOwnURLAlone` (`lab/chat/test`); browser: "an edit the service refuses shows its message, and the edit stays open with its text as typed" |
| A fork's items name the fork's own files | `TestRoutes_AForksItemsNameItsOwnFiles` (`lab/chat/test`) |
| A deleted session's files are a 404 | `TestRoutes_ADeletedSessionsFilesAreNotFound` (`lab/chat/test`) |
| The files are stored under the program's directory with either backend | `TestArtifacts_MediaIsStoredUnderTheProgramWithEitherBackend` |
| A message's images are stored, streamed, and sent in order to a model that takes them | `TestImages_AMessagesImagesAreStoredAndSentToAModelThatTakesThem`; browser: "attached images go with the message as data URLs, in order, …" |
| A model that takes none is sent no image part, the thread keeps the images, and they are sent once the session's model takes them | `TestImages_AreWithheldFromAModelThatTakesNoneAndSentOnceTheSessionsModelDoes` |
| The service refuses another type, bad base64, bytes of another type, an image past 5 MiB, a fifth image, and a message with neither text nor a skill, or text past 64 KiB | `TestImages_TheServiceRefusesWhatAMessageMayNotCarry` |
| Only the message route's body fits four images of 5 MiB | `TestImages_OnlyAMessagesBodyFitsImages` |
| The composer refuses another type, a file past 5 MiB, and a fifth image, each with its reason, and sends no image alone | browser: "the composer refuses another type, a file past 5 MiB, and a fifth, …" |
| With no vision model, each image is captioned while the session's model takes none, and the caption follows the model with nothing moving | browser: "the thread shows a message's images and an output's, …", "a thread's images show captioned from the first, …" |
| A message sent mid-answer carries its images, and one left unsent gives them back | `TestImages_AMessageQueuedMidAnswerCarriesItsImages`, `TestImages_AMessageAStoppedAnswerLeftUnsentKeepsItsImages`; browser: "a message with images sent mid-answer shows its text and its count in the strip, …" |
| The update, the list, and the read count the unsent messages' media and carry none, and the unsent read gives them whole, once, as they go back into the composer | `TestMedia_SummariesCountTheUnsentMediaAndTheRouteGivesItWhole`; browser: "a message with images sent mid-answer shows its text and its count in the strip, …" |
| The unsent read answers from the service's memory while it holds the session's unsent messages, and otherwise reads only the session's header, a session the store doesn't hold refused | `TestService_AQueuedMessageTheStoreRefusesIsUnsent`, `TestService_UnsentReadsOnlyTheHeaderOfASessionWithNone` (`lab/chat/test`) |
| A failed unsent read shows its problem and is tried again on the session's next update or when it is opened again, never on every render | browser: "a failed read of the unsent messages shows its problem, …" |
| An edit and a fork keep the message's images, and an edit offers no attachments | `TestImages_AnEditAndAForkKeepTheMessagesImages`; browser: "Edit says the message's images stay, …" |
| With no vision model, `fs_view` is offered only to a model that takes images, with the network off and on | `TestImages_FSViewIsOfferedOnlyToAModelThatTakesImages` |
| The configuration says whether each alias takes images, and the variables override it | `TestConfig_ModelsImagesFromTheFileThenTheEnv` (`lab/internal/config/test`) |
| A message's images and clips are stored, streamed, and sent unchanged to a model that takes them, the images first | `TestMedia_AMessagesMediaIsStoredStreamedAndSentImagesFirst` |
| A clip that no model takes is withheld and kept | `TestMedia_AClipNoModelTakesIsWithheldAndKept` |
| The service refuses a clip in any other form, past 5 minutes, or past the count | `TestMedia_TheServiceRefusesAClipItsClientWouldntMake` |
| A message's body fits four of the longest clips | `TestMedia_AMessagesBodyFitsFourOfTheLongestClips` |
| A clip is kept wherever an image is: queued, unsent, edited, and forked | `TestMedia_AClipIsKeptWhereverAnImageIs`; browser: "a queued message counts its images and clips, …", "Edit says which of a message's images and clips stay, …" |
| The model list says what each alias takes, and what is covered | `TestMedia_TheModelListSaysWhatEachAliasTakesAndWhatIsCovered` |
| The configuration says whether each alias takes audio, and names the capability models, and the variables override it | `TestConfig_ModelsAudioFromTheFileThenTheEnv`, `TestConfig_CapabilityModelsFromTheFileThenTheEnv` (`lab/internal/config/test`) |
| A message shows ahead of its handoff | `TestMedia_AMessageShowsAheadOfItsHandoff` |
| An image sent with a skill alone is handed over after the load | `TestService_AChosenSkillsMessageHasItsImagesHandedOn` (`lab/chat/test`) |
| A stopped handoff neither loses nor repeats a message, and the next answer hands its image over | `TestMedia_AStoppedHandoffNeitherLosesNorRepeatsAMessage` |
| A handoff that fails is an output, and the answer goes on | `TestMedia_AFailedHandoffRanAndTheAnswerGoesOn` |
| A waiting message comes back when the store refuses it, or when the next answer can't start | `TestService_AQueuedMessageTheStoreRefusesIsUnsent` (`lab/chat/test`), `TestMedia_AWaitingMessageTheNextAnswerCantStartOnIsUnsent` |
| `fs_view` is offered to a model whose images are described | `TestMedia_FSViewIsOfferedToAModelWhoseImagesAreDescribed` |
| A WAV, an MP3, and an Opus recording each go in the service's form, and a file already in it goes unchanged | browser: "a 44.1 kHz stereo WAV, an MP3, and an Opus recording …", "a file already in the service's form goes byte for byte, …" |
| Each file that can't be sent is refused by name with its reason, a short text file as one that can't be decoded, and nothing is sent | browser: "each file that can't be sent is refused by name with its reason, …" |
| An MP3 that states no length goes by its samples, and one past 5 minutes is refused, measured in parts or undecoded | browser: "an MP3 that states no length goes when its samples run at most five minutes, …" |
| A part that fails to decode counts as the longest audio its bytes hold, so a file past 5 minutes is never decoded whole, and a short last part adds next to nothing | browser: "an MP3 that states no length counts a part that fails to decode as the longest audio its bytes hold, …" |
| Five minutes of 44.1 kHz stereo is sent, and a file past 200 MB is refused as it is attached | browser: "five minutes of 44.1 kHz stereo, 53 MB, …" |
| A conversion shows on the status line, and a second message or an edit waits for it | browser: "while a clip converts, the status line says so, …", "an edit sent while a clip converts isn't sent, …" |
| A clip sent with no session open starts one session | browser: "a clip sent with no session open starts one session, …" |
| Stop and Escape end a conversion, and nothing is sent | browser: "Stop and Escape end a conversion, …" |
| Stop while an MP3 that states no length is measured ends it, decodes no other part, and sends nothing | browser: "Stop while an MP3 that states no length is measured ends it, …" |
| A playing clip plays on as the thread changes | browser: "a playing clip plays on, never loaded again, …" |
| Each kind is captioned only while the alias neither takes it nor has it covered | browser: "each kind of media is captioned only while the session's alias neither takes it nor has it covered, …" |
| The status line says what a handoff asks, on one line at both widths, cut only at 390px and only when it asks about both kinds | browser: "at 390px the status line says what a handoff asks, on one line, cut at 390px only when it asks about both kinds, …", and at 1280px |

## Artifacts

A model saves a file as an artifact with `save_artifact`, and writes a version back to scratch with
`restore_artifact` ([Artifacts](artifacts.md#revising-an-artifact)). Every session has both.

**The links.** The thread shows a link under an output for each artifact it saved, such as
"report.md v2". A plain press opens the viewer on that version. A press with a modifier key or the
middle button is the browser's own, and follows the file's URL.

**The viewer** is a modal dialog. Its heading is the name, over the Version select, who saved the
version, User or Assistant, the media type and size, Edit or Copy ([Editing and
copying](#editing-and-copying)), and Download. The select lists the versions on the current branch,
the newest first.

- Markdown, JSON, and other text show, their long lines wrapped unless Code lines in Settings is
  Scroll, and so does any image or audio the browser can decode.
- HTML and SVG render through web-components v0.16.0's `sl-artifact-viewer`, under a switch of
  Preview and Source on a row beneath the lab's controls, opening on Preview. An SVG shows as an
  image. A page shows in a sealed frame that fills the dialog's body: it reaches nothing of the
  lab's page, storage, or API, and loads nothing from outside its file.
- Run scripts, shown for a page that holds scripts, loads it again with them on. Only then may it
  load scripts, styles, and fonts from the sites the config's `libraries` lists, cdnjs's
  `https://cdnjs.cloudflare.com/ajax/libs/` alone. Choosing another version, closing the viewer, a
  move of the session's branch, and another session each end a running page, and a page opened again
  starts with its scripts off. web-components' [Rendering HTML and
  SVG](https://github.com/standards-lab/web-components/blob/8dd682e06642/docs/components.md#rendering-html-and-svg)
  gives the frame's rules.
- A slide deck and a whiteboard open on Preview too, as [the page the service makes of
  each](#the-page-of-an-artifact), in the same sealed frame and in [the reader's
  theme](#the-readers-theme). It has no Run scripts, since the page has no script. A wide board
  scrolls inside the frame alone. The viewer reads the page and the file at the same time, so
  Source, the file's exact text, can be read while the page is made. Download gives the file.
- When that page can't be made, Preview reads "This artifact has no preview." and the service's
  reason, and Source still works.
- A plain click on a link to the web, in a page, a deck, or a whiteboard, opens nothing. A click
  with Ctrl, or the middle button, opens its address in a tab of its own.
- While the focus is in a page, Escape is the page's and closes nothing. Close still closes, and
  Escape does again once the focus leaves the page: Shift+Tab from the page's body moves it to the
  row above. Tab may not leave: Firefox keeps the focus in the frame, and Chrome passes it through
  its own toolbar first.
- A type it can't show, PDF and video among them, says so and offers the download. So does text over
  500 kB, an HTML page and a deck included, since a longer one can hold the page while it renders.
- A version that isn't on the current branch, as after a move made while the viewer is open, still
  shows, listed last under "Not on this branch".
- A missing file shows the service's message, with no download, and the other versions still open.

Opening another session closes the viewer.

**The Artifacts button,** the package glyph and `a`, sits between Branches and Session settings. Its
count is of the names on the current branch, and it is enabled with none. Its dialog lists one row
for each name, the last saved first, with the latest version, who saved it, its type, and its size,
and a row opens that version over the list. With none, it reads "No artifacts yet. Ask the agent to
save a file as an artifact." The list follows the open session as it saves, moves to another branch,
or gives way to another. It can't add, rename, or delete an artifact.

**Search and pages.** The dialog opens on a search field, hidden while there are no artifacts. As a
person types, it keeps the artifacts whose name or media type holds the text, whatever the case.
With none, it says so, naming the text, and once the typing pauses the dialog's own status region
says how many match. Past 12 matches the rows sit in web-components' `sl-pagination`, 12 a page,
whose page size a person may change for as long as the page is open. Typing returns to page 1, and
only the rows move as pages turn or a search narrows. The viewer closes to the same search, page,
and row. Escape, in the field too, closes the list, which clears the search.

### Editing and copying

A person edits the newest version of an artifact in the viewer, and copies an older one. The service
saves each with one of the `artifact` package's two calls
([Artifacts](artifacts.md#a-persons-edit-or-copy)).

**Edit** shows on the newest version of the name on the current branch, for UTF-8 text of up to 500
kB: Markdown, HTML, SVG, JSON, decks, and whiteboards included. It puts the browser's plain field in
place of the content, with Discard and Save, and a status line that says why Save is off or why a
save failed.

- **Save** is off while nothing has changed and until the session's answer is done. It shows the new
  version, with the check's note. A save that is refused or fails keeps the text.
- **The bytes** change only where the person changed them. A line left alone keeps its ending, a new
  one takes the file's most common, and a byte order mark stays. Where a person moves a block, either
  its lines or those it passed count as new. In a file of mixed endings with [many repeated
  lines](#known-limits), other lines left alone may take another ending too. The viewer then says so
  after "Saved as version 2."
- **A draft** is an edit that isn't saved. The page keeps one for each name in each session, through
  closing the viewer and opening another session. Opening the artifact at any version opens its
  draft. Save, Discard, and the session's deletion end it, and so does closing the viewer when
  nothing has changed and no merge is left to undo. A reload asks first, and then loses every
  draft.

**A newer version** may come while a person edits, from the model or from another page. The editor
then says so, whether it hears from the stream or from a refused save. Save reads "Save as newest"
and saves the person's text over that version. A read-only list, switched with the text, shows the
lines that the version changed, up to 10,000 of them, unless the texts are [too alike to
compare](#known-limits). After a move to another branch, the status line says what that branch's
newest is instead. Nothing can be saved on a branch that lacks the file, and the line says so.

**Merge** puts the newer version's changes into the person's text, by line, and saves nothing.

- The next save begins from the version merged. A still newer one can be merged in turn.
- Where both changed the same lines, or lines that touch, in different ways, both stand between three
  labelled marker lines. Save is off while any marker is left. The markers are longer than any like
  them in the file, so a file that shows Git's own can be edited.
- Undo merge gives back the text from before. Once the merged text has changed, it asks for a second
  press. A merge can still be undone after the viewer is closed and opened.
- Long texts with many repeated lines are merged [in pieces](#known-limits), cut at lines unchanged
  in all three. Changes on either side of such a line don't touch. Where a side moved a block, the
  pieces may conflict where the whole wouldn't, or merge where it would conflict. A block that both
  sides moved, to different places, can then stand twice.
- Past [its limits](#known-limits) Merge refuses, and Save as newest still works.

**Copy** stands in Edit's place on an older version on the current branch, of any type, up to 32
MiB. It opens a field for the new artifact's name, with Cancel and Create. The name suggested has
the version before its first dot, such as `talk-v1.slides.md`. The copy then shows as version 1 of
its name. A refusal shows under the field, and keeps the name.

**The two routes** take the version's URL with `/edits` or `/copies` after it. An edit's body is the
file's bytes, and a copy's is `{name}`. Both answer 201 with `{version, note}`, and the stream
carries the new items and the session's summary. A refusal is a problem whose `detail` is written
for a person, and whose type ends as this table says, after `urn:harness-lab:problem:`:

| Status | Type | When |
|---|---|---|
| 409 | `save-busy` | An answer runs, waits on decisions, or was cut off, or a failed answer left a call with no output |
| 409 | `save-stale` | The edit didn't begin from the newest version, which the problem has as `newest` |
| 409 | `save-not-on-branch` | The current branch lacks the edit's name, or the version to copy |
| 409 | `save-name-taken` | The branch has an artifact of the copy's name |
| 422 | `save-name` | No artifact can have the copy's name |
| 422 | `save-refused` | The type's check refused the file |
| 422 | `save-not-text` | The edit isn't UTF-8 |
| 413 | `save-too-large` | The edit is over 500 kB, or the version to copy over 32 MiB |
| 404 | `save-missing` | The bytes of the version to copy are missing |
| 500 | `save-fault` | The check panicked. The log has the panic and its stack. |

**What comes during a save waits for it:** a message, a move, a deletion, or another save of the
same session. A message sent then is answered with the new version in the session. A save that has
begun is stored even when its page has gone, and a shutdown waits for it. Other sessions don't wait.

### The reader's theme

A deck or a whiteboard shows in the lab's palette, light or dark, and in its fonts, as Settings has
them. So does the page of any other type that has a `Show`. Such a page stands in a sealed frame
that inherits none of these, so the client adds them as a style element at the page's start
([page-theme.ts](../lab/client/src/page-theme.ts)).

- **What is added.** The light or dark in force, web-foundation's 16 colors, and its fonts for
  headings, text, and code. With Scheme on system, the client settles which of the two it is. The
  Space setting isn't added.
- **What it wins over.** The type's defaults and a host's palette. A type that sets its own values
  on `:root` keeps them in a cascade layer, so that the reader's win
  ([Artifacts](artifacts.md#a-readers-theme)).
- **When it is drawn again.** When one of those values changes while the page is open, from another
  tab's Settings or the system's light or dark. The page starts from its top, Preview or Source
  stays as chosen, and so does the focus. Nothing is read from the service again. A change that
  alters none of the values, such as Space, draws nothing.
- **What never gets it.** An HTML page or an SVG that a model wrote, which is shown byte for byte as
  it was saved.

### The page's policy

The service sends every page of the client this Content-Security-Policy, `client.Policy`, as
web-components asks of a page that renders an artifact:

```text
frame-src 'none'; img-src 'self' data: blob:; object-src 'none'; frame-ancestors 'none'
```

- `frame-src 'none'` is what keeps a running page in its frame. No policy of the frame's own stops
  its scripts from loading another address there, with what it holds in the URL. The lab shows no
  PDF, so no frame needs `blob:`.
- `img-src 'self' data: blob:` is a second layer: the lab's own images come only from the service,
  `data:`, and `blob:`.
- `object-src 'none'` allows no `<object>` or `<embed>`, and `frame-ancestors 'none'` keeps other
  sites from framing the lab.

It limits no script, style, font, or connection: a page's frame inherits the policy, and would lose
its own scripts and styles. The routes that send a file carry their own policy ([The files'
URLs](#the-files-urls)).

The shell's `#app-config` carries `libraries`, the same list the service gives its HTML and XHTML
types, so `save_artifact` tells the model of the sites the viewer opens
([Artifacts](artifacts.md#pages)).

| Claim | Proven by |
|---|---|
| A saved file is linked by its output, counted, listed, and served, and a restore writes it back | `TestArtifacts_ASavedFileIsCountedLinkedListedAndServed` |
| Every session is offered both tools, with the network off and on, under the lab's rules | `TestArtifacts_TheToolsAreOfferedToEverySessionUnderTheLabsRules` |
| The list and the count are of the current branch, by name | `TestRoutes_ArtifactsAreListedAndCountedByNameOnTheCurrentBranch` (`lab/chat/test`) |
| Only an image or a clip is shown by its URL, and anything else is a download under its name | `TestRoutes_AnArtifactIsShownOnlyWhenItIsAnImageOrAClip` (`lab/chat/test`) |
| An artifact is streamed | `TestRoutes_AnArtifactIsStreamed` (`lab/chat/test`) |
| A plain press of a link opens the viewer on its version, and one with Ctrl is the browser's | browser: "a press of a saved artifact's link opens the viewer on its version: …", "a press with Ctrl held is the browser's: no viewer opens" |
| The viewer shows Markdown, JSON, images, and clips, renders HTML as a page and SVG as an image, running nothing, and shows each one's source | browser: "the viewer shows Markdown, JSON, an image, and a clip that plays, …" |
| A type it can't show and text past 500 kB, a page's included, say so, unread, beside the download | browser: "a type the viewer can't show, and text past 500 kB, …" |
| A missing file shows the service's message, and another version still opens | browser: "a missing file shows the service's own message, …" |
| A version the branch lacks opens under Not on this branch | browser: "a version the branch lacks opens from its link, …" |
| A read that is overtaken or closed is aborted and fills nothing, and another session closes the viewer | browser: "a version still being read never fills another's view, …", "another session opening closes the viewer, …" |
| The button carries its count, and `a` opens the list, but not while typing or in a dialog; Help lists it | browser: "the Artifacts button carries its count over its corner, …", "A does nothing while typing or in a dialog", "Help lists T, ? and S, …" |
| Escape closes the viewer, then the list, focus going back each time | browser: "Escape closes the viewer, then the list, …" |
| The count and the list follow the session, and an empty list says how one is made | browser: "the count and the open list follow a save, a move to another branch, and another session; …" |
| A page's scripts, and a library from a listed site, run only after Run scripts | browser: "a page's scripts, and a library from a listed site, run only once Run scripts is pressed" |
| A running page ends with another version, closing, a move of the branch, and another session | browser: "a running page ends as another version is chosen, …" |
| Escape in a page closes nothing, Close does, and Escape does again once the focus leaves the page | browser: "Escape in a page's frame closes nothing, …" |
| The search keeps the names and types that match, whatever the case, and the field takes every key | browser: "typing keeps the artifacts whose name or type matches, …" |
| A search with no match says so, and how many match is said once the typing pauses | browser: "a search with no match says so, naming it, …" |
| Past 12 the list pages by 12, a size chosen lasts, and typing returns to page 1 | browser: "twelve artifacts have no page controls; …" |
| A save keeps the search, the page, and the focus, and a move to a shorter branch the last page there is | browser: "a save keeps the search, the page, and the focus; …" |
| The viewer closes to the same search, page, and row, and the list opens again unsearched | browser: "the viewer closes to the same search, page, and row; …" |
| The tools and the viewer's pages go by one list of types | `TestArtifacts_TheModelIsOfferedTheTypesTheServiceShows` |
| A deck and a whiteboard are saved, linked with a page, and served as the page and as the file | `TestArtifacts_ADeckAndABoardAreSavedAndShownAsPages` |
| A version has a page only when its type shows one, and without it the file is still served | `TestRoutes_AVersionWhoseTypeHasAShowSaysWhereItsPageIs` (`lab/chat/test`) |
| A page is made at each request, and sent as a sandboxed download that no browser keeps | `TestRoutes_APageIsSentAsASandboxedDownloadAndMadeEachTime` (`lab/chat/test`) |
| A page that is refused, panics, or is empty says why, and the service goes on | `TestRoutes_APageThatCantBeMadeSaysWhyAndTheServiceGoesOn` (`lab/chat/test`) |
| A file over 500 kB isn't read for a page | `TestRoutes_AFileOverTheLimitIsntReadForAPage` (`lab/chat/test`) |
| A page over 500 kB isn't sent, and its file still is | `TestRoutes_APageOverTheLimitIsntSent` (`lab/chat/test`) |
| A page is made for a version on another branch, and a fork has its own | `TestRoutes_APageOfAnotherBranchIsMadeAndAForksIsItsOwn` (`lab/chat/test`) |
| A wrong id, a type with no page, and missing bytes are a 404 | `TestRoutes_APagesWrongIDsAndMissingBytesAreNotFound` (`lab/chat/test`) |
| Two pages are made at once, and another waits while its request lasts | `TestRoutes_TwoPagesAreMadeAtOnceAndAnotherWaitsWhileItsRequestLasts` (`lab/chat/test`) |
| A deck opens on its page from its link, the list, and another branch, with its text under Source and the file to download | browser: "a deck opens on the page the service makes of it, …" |
| A page that can't be made says why, and Source still shows the file | browser: "a page that can't be made says why under Preview, …" |
| A deck and a board with no page show as Markdown and JSON | browser: "a deck and a board with no page show by their media types, …" |
| Source can be read while the page is made, and another version starts on Preview | browser: "Source can be read while the page is still made, …" |
| A file and its page are read and aborted together | browser: "a file and its page are read and aborted together: …" |
| A deck and a board take the reader's palette and fonts, light or dark, for each that the lab has | browser (`test/browser/page-theme.test.ts`): "a deck is drawn in every palette and type the app registers, …", "a whiteboard is drawn in every palette and type the app registers, …" |
| A change from another tab or the system draws the page again from its top, with Preview or Source as it was, reading nothing | browser (the same file): "a page opens in the system's light, and a change to dark draws it again from its top, …", and from dark to light, "a palette another tab chooses in its Settings draws a page again under Preview, …" |
| A change that alters no value draws nothing | browser (the same file): "a change of none of a page's values leaves the same frame: …" |
| A change leaves the focus, an edit, a merge, and a page that can't be made as they were, and draws the version shown alone | browser (the same file): "a change of the theme leaves the focus where it is, …", "a change of the theme after a merge leaves the merged text, …", "a page the service can't make keeps its message as the theme changes, …", "a change of the theme draws the version shown alone: …" |
| A model's HTML page and SVG never get the theme | browser (the same file): "a model's HTML page and SVG are shown byte for byte, with no theme, …" |
| Odd text in a theme's values can't end the style element or add a rule | browser (the same file): "odd text in a palette or a list of fonts neither ends the style element nor adds a rule, …" |
| The page is sent the policy, and a 304 carries it too, but the API isn't | `TestRun_SendsThePolicyWithThePage` |
| Under the policy no frame, script, or `<object>` leaves for another address or the lab's own, and no outside image loads, while a page given as text keeps its scripts, styles, and base; no other site frames the lab | browser (`test/browser/policy.test.ts`): "a sandboxed frame's script setting its location reaches another origin with no policy, and not under the page's", "a frame's own address …", "a frame loads the page's own origin …", "an <object> loads …", "an image from another origin …", "a page given as text in a sandboxed frame keeps its scripts, its styles, and its own base", "another site's page frames the app …" |
| An edit and a copy are stored, listed, and reach another page, whose thread says User | `TestRoutes_AnEditAndACopyAreStoredAndReachAnotherPage` (`lab/chat/test`); browser: "a save from another page shows at once, …" |
| The viewer, the list, and the thread say who saved each version | browser: "the viewer, the list, and the thread say who saved each version, …" |
| The service keeps an edit's bytes exactly, and copies a version of any type up to 32 MiB | `TestRoutes_AnEditKeepsItsBytesExactly`, `TestRoutes_AVersionOfAnyTypeIsCopiedUpToItsLimit` (`lab/chat/test`) |
| Each refusal has its status, type, and reason, and stores nothing | `TestRoutes_ARefusedSaveSaysWhyAndStoresNothing`, `TestRoutes_AStaleEditIsRefusedWithTheNewestVersionItCanBeSavedFrom`, `TestRoutes_ACheckThatPanicsRefusesTheSaveAndFreesTheSession`, `TestRoutes_ASaveOfNoArtifactIsNotFound` (`lab/chat/test`) |
| A save is refused while an answer runs, and what comes during a save waits for it | `TestRoutes_ASaveIsRefusedWhileAnAnswerRuns`, `TestRoutes_WhatComesDuringASaveWaitsForItAndIsNotLost` (`lab/chat/test`) |
| A save that has begun is stored though its caller leaves, and a shutdown waits for it | `TestService_ASaveThatHasBegunIsStoredThoughItsCallerLeavesAndShutdownWaitsForIt` (`lab/chat/test`) |
| Of two saves at once one is stored, and a save is stored after another process changes the session | `TestRoutes_OfTwoSavesAtOnceOneIsStored`, `TestRoutes_ASaveIsStoredAfterAnotherProcessChangesTheSession` (`lab/chat/test`) |
| A branch that ends in a save is edited, moved, and compacted as any other | `TestService_ABranchThatEndsInASaveIsEditedMovedAndCompactedAsAnyOther` (`lab/chat/test`) |
| Edit shows only where it can be used, and Save sends the bytes and shows the new version with its note | browser: "Edit shows on the newest version of UTF-8 text up to 500 kB alone, …", "Edit opens the field on the text, and Save sends its bytes, …" |
| Kept lines keep their endings, new ones take the most common, and the mark stays | unit (`test/unit/lines.test.ts`): "in a file of mixed endings each kept line keeps its own and new ones take the most common", "4,700 lines, half of them blank, changed at both ends, keep every ending", "in a piece too alike to compare lines are matched in order, …", "a block moved past repeated lines in a long text leaves them their endings, …"; browser: "a save says when lines too alike to compare may end differently, …" |
| Save waits for the answer, and a refused or failed save keeps the text and says why | browser: "Save is off until the answer is done, …", "a refused save and a failed one keep the text and say why, …" |
| A draft outlasts the viewer and another session, goes with its session, and is lost by a reload that asks first | browser: "a draft outlasts Escape and another session, …", "a session's deletion drops its drafts", "a reload asks first while a draft has changed, then loses it" |
| A newer version shows as a person types, moving nothing typed, and lists what it changed | browser: "a newer version shows while a person types, …" |
| A stale save names the newer version, and Save as newest saves over it | browser: "a save refused as stale shows the newer version the refusal names, …" |
| A move of the branch leaves the edit, and says how it stands there | browser: "a move of the branch leaves the edit and its focus; …", "on a branch whose newest isn't a successor the status says what it is, …" |
| A merge holds both sides' changes and saves nothing, and a conflict holds Save off until its markers are gone | browser: "a clean merge holds both sides' changes, saves nothing, …", "a conflict stands between labelled markers, …", "marker-like lines the file already holds neither hold Save off nor count" |
| Undo merge gives back the text, one merge at a time | browser: "Undo merge gives back the text and its version, …", "a version newer than the one merged waits for the conflicts, …" |
| A long text with no block moved merges in pieces as it does whole | unit (`test/unit/merge.test.ts`): "generated texts merged in pieces merge as the whole does, …", "wherever pieces are cut, …"; browser: "40,000 lines, half of them blank, …" |
| Past its limits Merge refuses, and Save as newest saves | browser: "a text over 40,000 lines, or too alike, Merge refuses, …", "a newer version that isn't text, is over 500 kB, or can't be read says so, …" |
| Copy shows on older versions of the current branch, suggests a free name, and shows the copy | browser: "Copy shows in Edit's place on an older version …", "Copy opens a suggested name, …", "an image copies, with no Edit" |
| A refused copy keeps its name and says why | browser: "a refusal keeps the name and says why: …", "a copy whose file went missing is refused in the row" |
| The config and `save_artifact` name the same libraries, and a config without them fails | `TestClient_ConfigAndSaveArtifactNameTheSameLibraries`; unit (`test/unit/config.test.ts`): "each failure names the element or the file" |

## Context and usage

An answer compacts its session's context for the window of the alias it runs on, with a reserve of
16,384 tokens and the newest 20,000 kept, which the configuration can't change.
[Compaction](compaction.md) says what is cleared and what is summarized. The lab refuses to start on
a window that isn't a whole number, is negative, or is 16,384 or less but not zero.

### The status bar's figures

The end of the status bar shows how full the context is and what the session has used, such as
"Context 62% · 48k tokens", or "62% · 48k" on a narrow bar. It is empty, its room kept, until the
session's first reply, and shows the tokens alone when the alias compacts nothing. The share goes
past 100% when the context does. The same is there in words for a screen reader, with the last
answer's tokens, and no live region announces it.

| Figure | What it counts |
|---|---|
| The context | About how many tokens the next model call on the current branch holds ([The estimate](compaction.md#the-estimate)), against the window of the alias in the session's settings |
| The tokens | Input and output of every request on every branch, whichever model replied: model calls, summaries, and handoffs. A fork doesn't count what it copied. |
| The last answer, in words only | Input and output of the current branch's last answer, so far while it runs |

The skills count toward the context only where the estimate covers the whole call, as right after a
compaction. They are those that the lab last listed for an answer, in any session. When the lab has
just started, none are listed yet. The first request for a session with a reply then begins a
listing in the background, and nothing waits on it. Until a listing ends, for that request or for an
answer, the context leaves the skills out, so it is a little low after a compaction. The lab then
estimates each session shown that way again, and its `lab.session.updated` brings the page the right
figure with no reload. A slow source delays that by 5 seconds at most. Shutting the lab down ends
the listing.

### What the thread shows

The thread keeps every item, whole, whatever the model is still sent:

- **A cleared output** says so after its outcome, as "Ran · cleared", and still shows its text
  whole.
- **A checkpoint** is a line across the thread, just before the first item it keeps. It opens on the
  summary, as Markdown, and gives the estimates before and after.

Each belongs to its branch, so a branch from before it shows neither. A summary that fails shows
nothing on the page. The service logs "chat: a summary can't be written; the answer goes on" as a
warning, with the session, the model, the model call, and the cause, and none of the history.

| Claim | Proven by |
|---|---|
| The window comes from the file, then the variable, and one that can't work is refused | `TestConfig_ModelsWindowFromTheFileThenTheEnv` (`lab/internal/config/test`) |
| The context's share is of its alias's window | `TestChat_TheAliasesWindowIsWhatTheContextIsGivenIn` |
| The figures follow the branch, and the total covers every one | `TestService_TheFiguresFollowTheBranchAndTotalEveryOne` (`lab/chat/test`); browser: "each branch shows its own markers, cleared outputs, and figures" |
| The context counts the tools after a compaction, and the skills | `TestService_AContextIsEstimatedOncePerStoredEntryAndCountsTheToolsAfterACompaction`, `TestService_AContextAfterACompactionCountsTheSkills` (`lab/chat/test`) |
| No read, session list, send, or Stop waits on a source that lists its skills slowly, and the stream then brings the context that counts them | `TestService_NoRequestWaitsOnASourceThatListsSlowly` (`lab/chat/test`) |
| Shutdown ends the listing that a context waits on | `TestService_ShutdownEndsTheListingAContextWaitsOn` (`lab/chat/test`) |
| A context estimated again never follows its session's deletion, and a setting stored as its session changes brings back no earlier state | `TestService_AnEstimateMadeAgainNeverFollowsTheSessionsDeletion`, `TestService_ASettingStoredAsItsSessionChangesPublishesNoEarlierState` (`lab/chat/test`) |
| One session's slow tool source holds no other session | `TestService_ASessionsSlowToolSourceHoldsNoOtherSession` (`lab/chat/test`) |
| The figures are empty before the first reply, then show, whole and in words, with nothing moving, at both widths | browser: "at 390px the usage slot is empty before the first reply, …", and at 1280px |
| The longest status text gives way to the widest figures, on one line | browser: "at 390px the longest status text gives way to the widest figures …", and at 1280px |
| The figures follow the session's alias, and the open session | browser: "the slot follows the session's alias, and switches with the session" |
| The thread marks each checkpoint, and keeps every item whole | `TestService_AThreadMarksEachCheckpointAndKeepsEveryItemWhole` (`lab/chat/test`) |
| A cleared output keeps its outcome and says it is cleared | `TestService_AClearedOutputKeepsItsOutcomeAndSaysItIsCleared` (`lab/chat/test`) |
| An edit from before a checkpoint has none of it, and a move back has it all | `TestService_AnEditFromBeforeACheckpointHasNoneOfItAndAMoveBackHasItAll` (`lab/chat/test`) |
| The stream carries what a compaction changes, and the figures as they grow | `TestService_TheStreamCarriesWhatACompactionChangesAndTheFiguresAsTheyGrow` (`lab/chat/test`); browser: "an event puts each marker before its item and says an output is cleared, …" |
| An answer whose summary fails goes on, and the log holds none of the history | `TestService_AnAnswerWhoseSummaryFailsGoesOnAndLogsNoneOfTheHistory` (`lab/chat/test`) |
| A 300-line summary and 30 cleared outputs scroll nothing sideways at both widths | browser: "at 390px a 300-line summary opens, and 30 cleared outputs show, …", and at 1280px |

## Skills

Every answer is given [skills](skills.md), whatever its session, and however it starts: a message,
Continue, or a decision. The lab ships one, [`artifact-page`](../lab/skills/artifact-page/), under
the source name `harness-lab`, about the pages its viewer can show. The `skills` block of
`lab/config.json` adds directories of others:

| Key | What it says |
|---|---|
| `skills.sources` | A list of `{name, vendor, dir}`, empty by default. `name` is the first part of each skill's full name, and `vendor` is optional. An overlay's list replaces the whole. |
| `skills.cache` | Where skills that aren't on disk are copied, `~/.cache/harness-lab/skills` by default. `LAB_SKILLS_CACHE` overrides it. |

A path is absolute, or relative to the working directory, `lab/` under `mise run lab`. `~` isn't
expanded. The lab reads no directory it isn't given, so a project's `.agents/skills` needs a source
of its own, named `project` by [convention](skills.md#sources-and-names).

The lab refuses to start on a source with no `dir`, a name or a vendor that isn't allowed, a name
given twice or the lab's own, and a cache inside, or around, a place that is closed to commands: the
data directory, `~/agent`, or a known credential location. Commands couldn't run a skill's scripts
there. Links are resolved first.

A directory that is missing or a skill with a fault stops nothing. Each answer logs "chat: a skill
or a source of skills has a fault; the answer goes on" as a warning, with the session, the source,
the skill, and the cause, and none of the skill's text. The model is told which sources are
unavailable.

The skills' tools run without asking, and a script asks as every command does. An edited skill is
loaded again with the person's next message, after that message and ahead of any handoff. A message
that joins a running answer brings no reload. A load shows in the thread as any call.

### Choosing a skill

The composer offers every skill that [a person may run](skills.md#who-may-run-a-skill), also while
an answer runs, for the next message. A model-only one isn't offered. `/` typed as the field's first
character, or the button beside the paperclip, opens the list over the thread, and nothing moves.
Each row gives the skill's own name, its source, and one line of its description. What is typed
after the `/` narrows the list, ignoring case, to the skills with that in their names, then those
with it in their descriptions. With none left, the list closes and the text stays.

The picked skill shows above the field as a chip that can be removed, and a second pick replaces it.
It can be sent with no words. Each place shows one form of its name:

| Place | What it shows |
|---|---|
| The chip, the strip of waiting messages, and the message's label beside User | `/artifact-page`, the skill's own name |
| The list | `artifact-page`, with `harness-lab` at the row's end |
| The folded load, Settings, and the text of a message sent with no words | `harness-lab:artifact-page`, the full name |

A message that starts an answer shows in the strip only once its skill has taken half a second to
load, so a fast load moves nothing. A changed skill's reload labels no message, since nobody chose
it.

**When the skills are read.** The page reads them as it loads, each time the list opens, and each
time Settings does. The last ones stay until a read ends, and when one fails. A first read that
fails is tried each second. With no skill to offer, there is no list to open, so the page reads them
again when its window gets the focus.

**The composer waits for the first read,** since the skills button narrows its field. Meanwhile the
page shows the thread and keeps the composer's room. After a second the composer shows without the
button, which appears when the read ends, and the field keeps its height.

### The skills in Settings

After the Store row, the Settings dialog lists every skill, whoever may run it, by its full name
over its description. A skill with one mark reads "People only" or "Model only", and one with both
reads "Offered to nobody". A fault of a skill that still works, such as a name unlike its
directory's, is a "Note: …" on its row. Under "Not available", which shows only when there is
something to list, are the skills that were skipped and the sources that failed, each with its
reason. The section has no control. The dialog's top stays fixed, so it grows downward as the list
arrives.

| Claim | Proven by |
|---|---|
| The route lists each skill and each fault, with no session | `TestRoutes_SkillsListsEachSkillAndEachFaultWithNoSession` (`lab/chat/test`) |
| `/` offers what a person may run, and the one picked is sent with no words | browser: "/ offers the skills a person may run, …"; unit (`test/unit/skills.test.ts`): "only the skills a person may run are offered, …" |
| A skill is picked while an answer runs, and the strip names each message's | browser: "while an answer runs a skill is picked and queued, …" |
| Each opening of the list reads the skills again, the last ones staying meanwhile | browser: "each opening of the list reads the skills again, …" |
| The composer waits for the first read, its room kept, and no longer than a second | browser: "the composer waits unseen for the first read, …", "a first read that takes long doesn't keep the composer, …" |
| A first read that fails is tried again, and with nothing to offer the window's focus reads again | browser: "a first read that fails shows the composer, …", "with no skill to offer, the window's focus reads them again, …" |
| A message sent with a skill is labelled with its name | browser: "a person's message sent with a skill is labelled with its name beside User, …" |
| A starting message shows in the strip only when its skill is slow | browser: "a message that starts an answer never shows in the strip when its skill loads at once, …" |
| A changed skill's reload is taken for no choice | `TestService_AChangedSkillsReloadIsNoChoice` (`lab/chat/test`) |
| Settings lists each skill, its mark, and its notes, then what isn't available | browser: "Settings lists each skill's full name, who may run it, …" |
| Settings says that the skills are being read, or that there are none, its top in place | browser: "Settings says the skills are being read, …" |
| The shipped skill loads, and its script runs from a copy that no command can change | `TestSkills_TheShippedOneLoadsAndItsScriptRunsFromACopyNoCommandCanChange` |
| What it says of the sites and the size limit is the viewer's own | `TestSkills_TheShippedOneNamesTheSitesTheViewerAllowsAndNoOther`; `lab/client/test/browser/artifacts.test.ts`, whose text at the limit takes it from the skill |
| An edit in a configured directory reaches the model with the next message | `TestSkills_AConfiguredDirectorysEditReachesTheModelWithTheNextMessage` |
| A changed skill is loaded after a message that waited, and ahead of a handoff | `TestService_AMessageThatWaitedIsStoredAheadOfAChangedSkill` (`lab/chat/test`), `TestSkills_AChangedOneIsLoadedAgainAheadOfAHandoff` |
| A fork and a continued answer have them, and so does a session stored before them | `TestSkills_AForkAndAContinuedAnswerHaveThem`, `TestSkills_ASessionStoredBeforeThemOpensAndAnswers` |
| A missing directory is reported and stops nothing, and the log holds no skill's text | `TestSkills_AMissingDirectoryIsReportedAndStopsNothing`, `TestSkills_AFaultOfTheCacheIsLoggedWithNoneOfTheSkillsText` |
| The cache is the user's unless configured, and a relative path is in the working directory | `TestSkills_TheCacheIsTheUsersWhenNoneIsConfigured`, `TestSkills_ARelativePathIsInTheWorkingDirectory` |
| A configuration that can't work is refused | `TestSkills_ABadConfigurationRefusesToStart`, and `TestSkills_FinalizeRefusesASourceWithNoDir` (`lab/internal/config/test`) |
| The block is empty by default, and merges, with the cache from the environment | `TestSkills_NoneIsConfiguredByDefault`, `TestSkills_MergeReplacesWhatIsSet`, `TestSkills_FinalizeReadsTheCacheFromTheEnv` (`lab/internal/config/test`) |

## Session settings

Each session has its settings, the model alias and the network, which the lab stores beside the
session in its data directory, one JSON file per session written through a temporary file renamed
over it. A new session's are the first alias with the network off. A file that doesn't parse gives
the defaults, and an alias the lab isn't configured with gives the first.
`PUT /api/sessions/{id}/settings` validates and stores them, and publishes the session's
`lab.session.updated`, which carries them, as do the session's read and the list. It is refused
with a 409 while the session's answer runs or waits on decisions. An answer, a sent message's or
Continue's, takes the settings as they stand when it starts; nothing records them per answer.

The toolbar shows the open session's settings, as the service gives them, in read-only indicators,
one per setting, the network's On in the warning color. At the toolbar's end, the Session settings
button, its menu glyph and `m`, opens the dialog that holds every setting. A change there is stored
at once, and the indicators show it before the service answers; when the service refuses it, the
change is rolled back and its problem shows above the composer. While the answer runs or waits, the
controls are disabled and the dialog opens on its heading. Before a new session's first message, the
page keeps its settings, the defaults, and the message stores them when it starts the session.

| Claim | Proven by |
|---|---|
| A new session takes the defaults | `TestChat_ANewSessionTakesTheDefaultSettings` |
| The settings are validated, and a message carries none | `TestChat_ValidatesTheSettingsAndTheMessage` |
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

## Branches and edits

A session's entries form a tree, and each branch is a path from its root to a leaf, or to the
current branch's last entry when that isn't a leaf. `GET /api/sessions/{id}/branches` lists the
branches, the most recent activity first. Each carries its last entry, its diverging message and
that message's text, its count of the person's and the model's messages, and its last entry's time.
A branch's diverging message is the first person message after the last entry on its path that
more than one entry follows, or its first person message when no such entry exists. The lab builds
the list from the entries of every branch that `Sessions.Read` returns, so `session`'s surface
doesn't change. A session's summary carries its branch count and its current branch's last entry,
`last`.

A branch starts only with Edit, on a person's message, once the answer is done. Edit fills the
composer with the message's text under a strip with Cancel, which reads "Editing a message", or says
which images and clips stay when the message has any. The message's skill is the chip again, the
field empty when it was sent with no words. The edit is sent with the skill that the composer then
has, or with none once the chip is removed. Cancel and Escape give the composer back the text, the
attachments, and the skill it held before, and so do sending the edit, switching sessions, New
session, Fork, and choosing a branch. Sending posts the edit: the service moves the session to where
the message's answer began, the parent of its Begin, and starts an answer there, so the earlier
message stays on its own branch. The service refuses an edit with a 409 unless the answer is done
and the message's files are all there, and with a 400 for anything but a person's message on the
current branch.

An edit's skill is loaded as it is now. When it can't be, the edited message [comes
back](#messages-that-come-back), and the session stays where the edit moved it. A message sent next
takes the edit's place, and the earlier branch is in the Branches dialog. The same holds after an
edit that is stopped before its message is stored. After such an edit of the first message the
current branch is empty: the thread has no messages, no row of the dialog is the current one, and
choosing the earlier branch brings its thread back. The skills that other messages of the same model
call loaded ahead of the edited one stay loaded on the new branch.

The Branches button, the `git-branch-16` glyph and `b`, sits after the indicators and before the
Artifacts button. While the session has no branch but the current one, it is disabled, so `b` does
nothing and Help leaves it out. Otherwise its corner shows how many branches the dialog lists, which
is 1 when the current branch is empty and one other exists. The button's name stays "Branches", the
count in its `aria-description`. The button opens a modal dialog that lists the branches. Each row
shows its diverging message on one line, cut with an ellipsis and given in full in its title, then
"<n> messages · <time>". The current branch's row is tinted and `aria-current`, and the dialog opens
on it, or on its heading when no row is current. While the answer runs, waits, or is unfinished,
every row is disabled and the dialog opens on its heading. Choosing a row posts a move to its
branch's last entry and closes the dialog. The service accepts a move only to an entry that ends a
branch, refusing any other with a 400, and only once the answer is done, refusing it with a 409
otherwise.

A move and an edit each publish the session's `lab.session.updated`. The client takes an update
whose `last` changed with no `lab.items.appended` since the previous update as a move, and reads
the thread again.

| Claim | Proven by |
|---|---|
| Edits make branches, listed with the most recent activity first | `TestBranches_EditsMakeBranchesListedNewestFirst` |
| A move goes only to a branch's last entry | `TestBranches_MoveGoesToABranchsLastEntry` |
| The cache the branch list reads keeps none of a session's images: the heap doesn't grow with them | `TestService_KeepsNoMediaOfTheSessionsItHasRead` (`lab/chat/test`) |
| An edit is only of a person's message on the current branch | `TestBranches_AnEditIsOnlyOfAPersonsMessageOnTheBranch` |
| Edit and a move wait for the answer to be done, and Fork doesn't | `TestBranches_EditAndMoveWaitForTheAnswer`; browser: "Edit is disabled while the answer runs, waits, or is unfinished, and Fork stays enabled", "every row is disabled while the answer runs, the dialog opening on its heading, until it is done" |
| Each stored message offers Fork, a person's Edit too, and a streaming reply neither | browser: "a person's message offers Edit, pencil-16, and Fork, repo-forked-16, …" |
| Edit fills the composer under its strip, and Cancel and Escape give back the earlier text | browser: "Edit fills the composer under the editing strip; …", "the editing strip shifts the thread no more than the queued strip does, …" |
| Edit brings the message's skill back, and sends it again unless it is removed | browser: "Edit brings the message's skill as the chip, …" |
| An edit carries its own skill, loaded as it is now, and the first branch keeps its label | `TestService_AnEditCarriesItsOwnSkillAsItIsNow` (`lab/chat/test`) |
| An edit whose skill can't be loaded comes back, the session at the edit's place | `TestService_AnEditWhoseSkillCantBeLoadedComesBackToWhereItWouldGo` (`lab/chat/test`) |
| After an edit of the first message comes back, or is stopped, the earlier branch can be reached, also after a reload | `TestService_AnEditOfTheFirstMessageThatComesBackLeavesTheEarlierBranchToMoveTo` (`lab/chat/test`); browser: "with the open branch empty, …, one earlier branch enables the button, …" |
| Sending an edit posts it, and the thread shows the new branch | browser: "Send while editing posts the edit with its entry and text, …" |
| An update that moves `last` with no append rereads the thread | browser: "an update that moves the open session's last entry with no append reads its thread again; …"; unit (`test/unit/model.test.ts`): "a summary whose last entry moved with no append moves the branch, …" |
| The Branches button is disabled while the current branch is the only one, and from two carries its count | browser: "the button is disabled at one branch and in a new session: …", "from two branches the button carries the count over its corner, …" |
| `b` opens the dialog on the current row, the rows most recent first | browser: "B opens Branches on the current row, …" |
| Choosing a row moves the session and closes the dialog, and the current row only closes it | browser: "choosing a row posts the move with its last entry and closes the dialog, …", "choosing the current row only closes the dialog" |

## Forks and deletion

Fork copies the session's path up to a stored message, the person's or the model's, into a new
session, in any state of the source, and writes nothing to the source. From the current branch's
last message, it also copies what is stored after the message, up to the last edit or copy of an
artifact that a person saved, if there is one. A person's message sent with a skill brings its load
along, and the skills loaded ahead of it stay loaded in the fork. `POST /api/sessions/{id}/forks`
answers 201 with the new session's summary, whose `origin`, `{session, entry}`, names the source and
the last entry copied. The fork takes copies of the source's settings and of its session rules, and
a fork whose settings or rules fail to copy is deleted again. The page opens the fork, and the
session list marks its row "Fork" before its state.

Delete sits after New session at the top of the Sessions pane. It is disabled while no session is
open or the open session's answer runs, and the service refuses it with a 409 then. A session that
waits on decisions, or that a crash cut off, can be deleted. Delete opens a dialog, on its heading,
that asks `Delete "<title>"? Its forks stay.` over Cancel and a red Delete. Confirming deletes the
session and its children with their scratch, images, clips, and artifacts, its rules stream, its
settings, and the service's memory of it, while its forks stay. `DELETE /api/sessions/{id}` answers
204, and the service publishes `lab.session.deleted`. Every page drops the session's row, and a page
that had it open shows the empty New session view. At 390px, confirming also closes the drawer.

| Claim | Proven by |
|---|---|
| A fork copies the path, the settings, and the rules | `TestForks_AForkCopiesThePathTheSettingsAndTheRules` |
| A fork from the current branch's last message brings the saves after it, and from any other message none | `TestRoutes_AForkFromTheLastMessageBringsTheSavesAfterIt`, `TestRoutes_AForkFromTheLastMessageBringsTheFailedAnswerBeforeASave`, `TestRoutes_AForkFromAnotherBranchsLastMessageBringsNoSave` (`lab/chat/test`) |
| A fork and an edit keep the skills loaded ahead of them, and a fork at a message brings its load | `TestService_AForkAndAnEditKeepTheSkillsLoadedAheadOfThem` (`lab/chat/test`) |
| A fork works while the source's answer runs, and opens | `TestForks_AForkWhileTheSourcesAnswerRuns`; browser: "Fork posts the item's entry and opens the new session, its actions glyphs, while the source's answer runs" |
| Only a stored message can be forked from | `TestForks_RefusesAnEntryThatIsntAStoredMessage` |
| A fork's row reads Fork | browser: "a fork's row reads Fork before its state and time, and a row without an origin doesn't" |
| Delete removes the session, its rules, and its settings | `TestDelete_RemovesTheSessionItsRulesAndItsSettings` |
| Delete is refused while the answer runs, and a waiting or unfinished session can be deleted | `TestDelete_IsRefusedWhileTheAnswerRuns`, `TestDelete_DeletesAWaitingOrUnfinishedSession`; browser: "Delete is disabled with no session open and while the open session's answer runs", "a 409 shows as the alert, and the session stays open" |
| A fork outlives its source | `TestDelete_AForkOutlivesItsSource` |
| The dialog opens on its heading, asks by title, and Cancel, Close, and Escape send nothing | browser: "the dialog opens on its heading, Close at its header's end, …" |
| Deleting leaves the empty New session view, and the stream's deletion drops the row on every page | browser: "Delete sends the DELETE and leaves the empty New session view", "the stream's deletion drops the row on every page, …" |

## Session rules

The Session settings dialog's Rules section, after the settings, lists the "always" rules in force
in the session's own scope, in the order they were added, and never the lab's.
`GET /api/sessions/{id}/rules` gives them as `{rules}`, each `{id, tool, effect, values, text}`. A
rule reads as its tool, then its values joined by commas, or "every call" when it covers the whole
tool, and an empty section reads "No rules." The page reads the list as the dialog opens, and again
when the stream updates the open session while the dialog is open. The dialog's top stays fixed,
so it grows downward as the section fills. The lab has no form to add a rule.

Each rule has Revoke, named "Revoke <tool> rule" and reading as the word "Revoke". It stays
enabled while the answer runs or waits. `DELETE /api/sessions/{id}/rules/{rule}` answers 204 in any
state of the session, so the next call is decided without the rule, and 404 for a rule not in
force in the session's own scope. Once the API answers, the row goes and focus moves to the row in
its place, or to the heading.

| Claim | Proven by |
|---|---|
| The section lists the session's own rules in the order they were added, each its text then Revoke | `TestRules_ListsTheSessionsOwnRulesInTheOrderTheyWereAdded`; browser: "after the settings, Rules lists the session's own rules in order, …" |
| A session with no rules lists none, and the section reads "No rules." | `TestRules_ASessionWithNoRulesListsAnEmptyArray`; browser: "No rules. reads in an empty section, and in a new session with no id" |
| A revoked rule asks again on the next call | `TestRules_ARevokedRuleAsksAgainOnTheNextCall` |
| Revoke works while the answer waits, and stays enabled while it runs | `TestRules_ARevocationWhileTheAnswerWaits`; browser: "Revoke stays enabled while the answer runs and while it waits, …" |
| An unknown session or rule is refused | `TestRules_RefusesAnUnknownSessionOrRule`; browser: "a 404 reads the list again, and any other refusal shows as the alert, the row kept" |
| Revoke drops the row once the API answers, focus on the row in its place | browser: "Revoke sends the DELETE and drops the row once the API answers, …" |
| The list reads again as the dialog opens and on the open session's update | browser: "the list reads again as the dialog opens, and on the stream's update of the open session while it is open" |
| The dialog holds its place as the rules arrive | browser: "at 390px the dialog holds its place as …", "at 1280px …" |

## The store backend

The lab keeps its sessions and their rules in one streams backend per process, which the `store`
block of its configuration chooses: `store.backend`, `jsonl` by default or `postgres`, and
`store.dsn`, the PostgreSQL URL, which `LAB_STORE_BACKEND` and `LAB_STORE_DSN` override. Nothing
switches the backend per session or while the lab runs. The bytes of images, clips, and artifacts
are files on either ([What the lab is](#what-the-lab-is)). JSONL keeps the streams under the data
directory's `store/`, and PostgreSQL in `postgres`'s tables, over a go-database pool ([Running the
lab on PostgreSQL](#running-the-lab-on-postgresql)).

The shell's `#app-config` names the backend beside the API's base and the library sites, and the
Settings dialog shows it after the reader's preferences, in a read-only Store row: JSONL or
PostgreSQL, as plain text with no role and no tab stop. Both names sit in one cell as wide as the
wider name, each hidden until the config names its backend, so the value's arrival moves nothing.
The header names no backend.

| Claim | Proven by |
|---|---|
| The backend is jsonl unless the config or the environment names postgres, and the block's fields merge | `TestStore_FinalizeDefaultsToJSONL`, `TestStore_FinalizeEnvOverrides`, `TestStore_MergeOverlaysSetFields` (`lab/internal/config/test`) |
| Another backend, or postgres with a missing or malformed DSN, is refused, and the error never quotes the password | `TestStore_FinalizeRefuses`, `TestStore_FinalizeKeepsThePasswordOutOfItsError` (`lab/internal/config/test`) |
| The shell's config names the backend | `TestClient_ConfigNamesTheStoreBackend`; unit (`test/unit/config.test.ts`): "each failure names the element or the file" |
| Settings shows Store with JSONL or PostgreSQL, read-only, and the header names neither | browser: "Settings shows Store with JSONL after the preferences, …", and with PostgreSQL; "the header names no backend, for either config" |
| The Store value's box is the same hidden and shown | browser: "the Store value's box is the same with its value hidden, …" |
| At 390px and 1280px, on PostgreSQL with a waiting count, the header is one row and Settings scrolls nothing sideways | browser: "at 390px and 1280px, with PostgreSQL and a waiting session's count, …" |
| The lab runs on PostgreSQL: it migrates, answers, branches, forks, deletes, and keeps its sessions across a restart | The walk under [Running the lab on PostgreSQL](#running-the-lab-on-postgresql), by hand |

## Keys and glyphs

A keyboard shortcut applies only to what the current view reaches, such as a header button, a
toolbar button, or the composer. A thread's items, and Delete, take a click or a tap only: no key
reaches them.

Help lists `/` with the message field's keys, as "Choose a skill, at the start of a message". While
the list of skills is open, the focus stays in the field, the up and down arrows move in the list,
Enter or Tab picks, and Escape closes the list alone. So Enter doesn't send then, and Escape stops
no answer. The button that opens the list is `sl-composer`'s `command-palette-16` glyph. Its name,
"Choose a command", also shows as a hint.

The lab draws Edit as `pencil-16`, Fork as `repo-forked-16`, New session as `plus-16`, and Delete
as `trash-16`, each its glyph alone with no hint, named by its accessible name: "Edit this
message", "Fork from this message", "New session", and "Delete session". The item actions are
web-components' per-item actions in `sl-chat-thread`.

| Claim | Proven by |
|---|---|
| No key reaches an item: no action carries a key, and `e` or `f` does nothing | browser: "no key reaches an item: …" |
| Help lists `/` with the message field's keys | browser: "Help lists T, ? and S, …" |
| No key reaches Delete, and Help lists none | browser: "no key reaches Delete: …" |
| The item actions, New session, and Delete are each its glyph alone, named by its accessible name, with no hint | browser: "a person's message offers Edit, pencil-16, and Fork, repo-forked-16, …", "the pane's top is one row of New session, plus-16, then Delete, trash-16, …" |

## Tools and approvals

The lab builds the toolkit twice at startup, with the network off and with it on, each restricting
the lab's data directory. An answer gets the one its session's network setting names. It also gets
the two artifact tools, `fs_view` when its model takes images or `vision` is configured, `media`'s
tools for each kind handed over, and [the skills'](#skills). Where the kernel can't hold a command,
the answers get no command tool, and the log says why.

A call is decided by the rules stored in the session's scope, then the lab's scope, and then by the
lab's own rule, which asks on every `run_command`. A call that none of them matches takes
`policy.Default`, so the file tools, the artifact tools, `media`'s, and the skills' run without
asking. An answer that stops at waiting calls leaves its session waiting. The card at the thread's
end shows each call, with a command's description over the command, and takes one decision on each:
Allow once, Always allow where the call gives its label, or Deny with a note. Always stores its rule
in the session's scope. Each output's line carries its outcome: Ran, when the call's tool started,
or when a handoff made the call and carried it out; Denied, when the person denied it; or Refused,
when it never started for another reason, such as a policy denial. The output of a person's save of
an artifact says User instead. A handoff's call is told from a model's by what is stored, not by its
id: no model call's usage comes between the call and its output. The outputs that close a cancelled
or failed answer carry none. An output that compaction cleared says so after its outcome ([What the
thread shows](#what-the-thread-shows)).

| Claim | Proven by |
|---|---|
| A file call runs without asking | `TestTools_AFileCallRunsWithoutAsking` |
| A command waits, and runs once approved | `TestTools_ACommandWaitsAndRunsOnceApproved`; browser: "Send decisions waits for a choice on every call, then posts one decision on each" |
| A denial sends its note to the model | `TestTools_ADenialSendsItsNoteToTheModel` |
| A call policy denies is refused | `TestTools_ACallThePolicyDeniesIsRefused` |
| Policy decides a model's call to `describe_image`, and not a handoff's | `TestMedia_PolicyDecidesAFollowUpAndNotTheHandoff` |
| The output of a model's call to `describe_image` isn't cleared once the session is on an alias that takes images | `TestMedia_AFollowUpsOutputIsNotClearedOnAnAliasThatTakesImages` |
| An output in an older record that names no call carries no outcome | `TestMedia_AnOutputStoredWithNoCallNamedIsNotAHandoffs` |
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
| The composer's field keeps its height from empty to typing, from 320px to 1280px | browser: "the composer's field keeps its height from empty to typing in the widest type, …" |
| A hundred skills with the longest names, thirty faults, and four waiting messages with skills scroll nothing sideways, the list scrolling inside itself above the field, at both widths | browser: "at 390px a hundred skills with the longest names and descriptions, …", and at 1280px |
| Wide and tall images, captions with a 40-character alias, and four long file names scroll nothing sideways at both widths, each image at its aspect | browser: "wide and tall images, captions with a 40-character alias, …" |
| Captions on both kinds, a refusal, and a handoff's long transcript scroll nothing sideways at both widths | browser: "at 390px captions with a 40-character alias on both kinds, …", and at 1280px |
| A code block's long lines wrap by default, and scroll in their own box once Code lines is scroll | browser: "at 390px a long unbroken line in an output and in arguments wraps, nothing sideways, until Code lines in Settings is set to scroll" |
| 30 branches with messages past 200 characters scroll inside the Branches dialog's body, nothing sideways, at both widths | browser: "at 390px 30 branches of messages past 200 characters scroll inside the dialog's body, …", and at 1280px |
| At 390px two-digit counts of branches and artifacts beside a 40-character alias keep the toolbar one row, the network's state whole | browser: "at 390px two two-digit counts beside a 40-character model alias keep the toolbar one row, …" |
| 50 artifacts page 12 at a time, a page's rows and a 200-character name scrolling inside the Artifacts dialog, and the viewer's long lines wrap as its content scrolls under its header and controls, nothing sideways, at both widths | browser: "at 390px fifty artifacts and a 200-character name scroll inside the list, …", and at 1280px |
| The Artifacts dialog, its header, its field, and its page controls stay put as the rows scroll, as pages turn, and as a search narrows to none | browser: "only the rows move: …" |
| A page fills the viewer's body, and nothing moves as a version loads or its scripts start, at both widths | browser: "at 1280px a page fills the body, …", and at 390px |
| Nothing moves as a made page, or the reason there is none, arrives, and neither a wide page nor a long reason scrolls the dialog sideways, at both widths | browser: "at 1280px nothing moves as a page or the reason there is none arrives, …", and at 390px |
| The editor's field, or its list of changes, alone scrolls, and no short status moves anything, under a 200-character name, 5,000 lines, 1,000 changed lines, and 40 conflicts, at both widths | browser: "at 390px the field alone scrolls under a 200-character name, …", "at 390px 1,000 changed lines scroll in their region alone, …", and at 1280px |
| A long refusal shows whole with the rows above it still, in the editor and under a copy's name, at both widths | browser: "at 390px a long refusal shows whole, …", "at 390px the name row fits under a 200-character name, …", and at 1280px |
| 40 forks with long titles, and a Delete dialog with a title past 200 characters, scroll nothing sideways at both widths | browser: "at 390px and 1280px, 40 forks with long titles and a dialog with a title past 200 characters scroll nothing sideways" |
| 30 rules with long values, one an unbroken 200 characters, scroll inside the Session settings dialog's body, nothing sideways, at both widths | browser: "at 390px 30 rules with long values, …", and at 1280px |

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
- **One polite live region**, the status line, says what happens in another session. A dialog may
  hold its own while it is open, as the Artifacts list does.
- **The design lines.** A view is finished at 390px and 1280px, light and dark, its layout from
  web-foundation alone, as [STANDARDS.md](../STANDARDS.md) says.

## Known limits

- **Some state is kept in memory only.** A failed answer's text and the `unsent` messages are lost
  on a restart.
- **Nothing bounds the service's memory for media in total.** An open session holds none of the
  images and clips it has stored. `TestService_HoldsNoStoredImageOfASessionWhileItsAnswerRuns`
  (`lab/chat/test`) proves it: an answer whose model takes no images runs on a JSONL session that
  stored 10 MiB of image data URLs, and the heap must grow by less than a quarter of that. The
  service still holds:
  - up to four messages of each session that wait, about 206 MB, and those left unsent, which no
    count limits until a message or an edit starts an answer;
  - the images and clips that a model call sends, until the call ends;
  - each image or clip that it is sending to a browser;
  - the images and clips of an open session whose items are [older than version
    3](sessions.md#older-versions), which hold them inline;
  - the items of ended background tasks while their answer waits on a person's decisions, which may
    include images `fs_view` returned.

  Nothing limits the number of sessions, the media on a branch, or the requests that run at once.
- **A message that came back and is sent again during the same answer stays unsent too.** Only a
  message or an edit that starts an answer clears the unsent ones, so a page that is reloaded before
  then offers it again.
- **One slow skill delays the messages that join with it,** and the running answer's next model
  call. Each step of loading one may take a minute ([Skills](skills.md#the-cache)). Messages
  whose skills are in a source that failed have it list its skills again one after another, up to 5
  seconds each, so four can take 20. No test stops an answer whose skill waits on a hung disk.
- **A message that waited can be lost when another is sent just as its answer is stopped or fails.**
  The other then starts an answer, which clears the unsent messages before the page has read them.
- **A message that comes back as you type moves the caret** to the end of the field, and closes the
  list of skills.
- **New session, Edit, its Cancel, and a deletion don't put the focus in the field.** The page asks
  for it, and `sl-composer` has no `focus()` that does it, so a person clicks the field.
- **The list of skills hasn't been tried with a real phone's keyboard, a screen reader, or an input
  method,** or in any browser but Chrome. Step 64 of [the walk](#a-skill-chosen-by-a-person) is for
  the phone.
- **A read that overlaps an answer's end can say "unfinished"** for a moment.
- **An image in the thread reserves no height until it loads.** It takes one line until its size
  arrives, so what is under it moves then.
- **A page whose scripts run can send out what it holds.** Once a person presses Run scripts, a page
  written to leak can send its contents, and what is typed into it, by WebRTC, by a connection
  opened early, or by Chrome's prerender. It can't reach the lab's page or data. Run the scripts of
  a page you don't trust only when nothing you type into it is secret.
- **In Firefox, a page looping after Run scripts freezes the lab's tab.** The frame shares the tab's
  process there, so only closing the tab ends it. Chrome gives the frame its own process, and Stop
  scripts or closing the viewer ends it.
- **A link in a page can reach out,** in a deck or a whiteboard too. A plain click on a link outside
  the page loads nothing and shows no message, but may open a connection to the link's host. A click
  with a modifier key opens it in a tab of its own, which no sandbox holds.
- **A deck can't be shown one slide at a time,** presented, or exported. `slides-present` is planned
  to add these.
- **The editor has been tried only in Chrome,** and neither it, a deck, nor a whiteboard with a
  screen reader.
- **Decks and whiteboards have barely been tried outside Chrome.** A script run once by hand opened
  a dark deck in Firefox 162.0 and changed its theme, and it was drawn in both. No committed test
  runs Firefox, and Safari is untried.
- **A change of the theme returns a deck or a whiteboard to its top.**
- **White may show around a dark page.** web-components' frame is white, so on a slow machine it may
  flash as a deck or a whiteboard opens or is drawn again. At 390px a white line 1px high can show
  at the frame's foot.
- **An HTML page or an SVG that a model wrote isn't themed.** It shows on white, and a dark lab
  gives it a light `prefers-color-scheme`.
- **A reload loses every draft.** They live in the page, and the service stores none.
- **Files over 500 kB and files that aren't UTF-8 can't be edited.** Ask the model to change one.
- **The service doesn't check that an edited version was text.** The page offers Edit for text
  alone, but another client could post text as the next version of an image.
- **Merge takes at most 40,000 lines,** and refuses texts that are too alike to compare.
- **Texts made of thousands of repeated lines can be too alike to compare.** Past five million pairs
  of equal lines, texts are compared in pieces, cut at lines that each holds once. Prose, code, and
  JSON have many such lines, so 40,000 lines, half of them blank, merge. A file of some 3,200 lines
  of only two kinds has none. When both its ends have changed, Merge refuses it, and the list says
  that the version changes too much. A save of it goes through, but may change the endings of lines
  left alone, and says so.
- **A conflict's marker can be missed once it is edited.** One that loses characters from its
  leading run of `<`, `=`, or `>` isn't recognized, so Save comes on with what is left of it in the
  text.
- **An edit can't be saved where a failed answer left a call with no output.** That branch takes no
  message either. Edit or fork an earlier message to go on from there. The draft stays with its
  session, and can be saved if the new branch has the file. A fork doesn't get it.
- **A page that is being made can't be stopped.** A type's `Show` runs to its end even when nobody
  waits for the page, and until then one fewer page can be made.
- **A page gets no `localStorage`.** Storage throws, so a script that reads it unguarded stops.
- **A page with a meta refresh shows the browser's error page once its scripts run.** The page's
  policy refuses the navigation, so the frame shows the error and nothing leaves it.
- **Focus can fall to the page's body.** It does when Next page reaches the last page, since
  `sl-pagination` disables the focused button; when Stop scripts has the focus as the version
  changes or the branch moves; and when the viewer closes after a branch move removed the link that
  opened it.
- **At 1280px the viewer's controls take two rows.** `sl-artifact-viewer` offers no place for the
  lab's controls on its own row of Preview, Source, and Run scripts, so each has a row.
- **A browser may go on showing a deleted session's file.** The files it loaded stay in its private
  cache for up to a year, and the lab can't clear them.
- **A crash can leave files that no session names.** Nothing finds or deletes them
  ([Sessions](sessions.md#known-limits)).
- **No live model has been asked for a deck or a whiteboard here.** One has made and revised
  Markdown artifacts in the lab. The steps under [A slide deck and a
  whiteboard](#a-slide-deck-and-a-whiteboard) are for a person to try. [Live
  runs](artifacts.md#the-live-run) made and revised decks and whiteboards without the lab.
- **The handoffs haven't been walked here on the live aliases.** The steps under [Media on a model
  that takes none](#media-on-a-model-that-takes-none) are for a person to try. The lab's own tests
  hand media to stand-in servers, and `media`'s live runs send it to `vision` and `audio` without
  the lab ([Media](media.md#the-live-runs)).
- **Escape outside a field is consumed** even with nothing running.
- **The page has small faults.** Its problem messages begin with a package name, `chat: …`. Help
  doesn't say that Escape ends a clip's conversion. A failed read of the unsent messages leaves its
  alert up after a retry succeeds. The status line shows "Answering on agent" for about 50 ms before
  a handoff's status, since the service publishes `running` before the update that carries
  `handoff`. At 390px a call's id, such as `handoff_…`, breaks inside itself.
- **A clean shutdown's Incomplete never reaches the open page.** Ctrl-C cancels the answer, but
  the page shows Reconnecting… with the reply still marked Streaming. After the restart, the reread
  drops the uncommitted text, and the session reads Done.
- **Each model call is capped at 4,096 output tokens**, reasoning included (`maxOutputTokens` in
  `lab/chat/answer.go`), so a long reasoning answer can fail with `max_output_tokens`. It shows as
  Failed, with its problem above the composer. A summary has the same cap, and one cut off by it
  fails.
- **A failed summary shows only in the log.** The page says nothing of it, and nothing says that a
  summary is being written: the status line goes on as it was while the reply waits.
- **A small window compacts at nearly every model call.** The 20,000 tokens kept are fixed, so one
  such as 40,000 leaves little room between them and the limit. The instructions and the tools take
  some of it too ([Compaction](compaction.md#known-limits)).
- **The context steps haven't been walked here on the live alias.** Those under [A context that
  outgrows its window](#a-context-that-outgrows-its-window) are for a person to try. Their counts
  come from a scripted model that read the same files.
- **The skill steps haven't been walked here on the live alias.** Those under [A skill, loaded, run,
  and edited](#a-skill-loaded-run-and-edited) and [A skill, chosen by a
  person](#a-skill-chosen-by-a-person) are for a person to try. `skill`'s live runs used skills of
  their own, without the lab, and showed that a model may leave out the earlier of two messages that
  join one call ([Skills](skills.md#the-third-run)).
- **The context figure counts the skills listed for the process's last answer,** in whichever
  session that was. After a directory changes, it is out of date until the next answer.
- **A cache that is a dangling link can pass the start-up check.** The check can't resolve a link
  whose target doesn't exist, so it judges the place of the link itself. A target inside a place
  closed to commands then passes, and commands still can't run the scripts copied there. This was
  read in the code, and not reproduced.
- **No test runs the lab on PostgreSQL.** The chat's tests run on the memory store, but for one on
  JSONL, and the lab's on JSONL; the walk under
  [Running the lab on PostgreSQL](#running-the-lab-on-postgresql) is its only run there.
- **The browser tests depend on the host's fonts.**
- **The check's gofmt gate walks `lab/client/node_modules`.**
