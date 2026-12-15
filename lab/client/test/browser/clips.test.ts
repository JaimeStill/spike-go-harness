// Audio clips behind a fixture of the lab's API (support/api.ts): the pinned browser converts each
// audio file to the one WAV the service takes, resampled without aliasing and mixed down, and sends
// one already in that form as it is; it refuses by name a file it can't decode, one with no sound,
// one past five minutes, undecoded where its duration is known, and one past 200 MB, the text and
// every file back in the composer; an MP3 that states no length goes by its samples, however long
// the browser estimates it, measured a part at a time, a part that fails to decode counted as the
// longest audio its bytes hold, and is refused undecoded past 100 minutes; while it converts, the
// status line says so, the page answers, no second message goes out, and Stop gives the message
// back, while it is measured too, decoding no other part; a playing clip plays on as a reply
// streams, items arrive, and the stream is read again; each kind of media is captioned only while
// the session's alias neither takes it nor has it covered; the status line says what a handoff
// asks, on its one line, until it ends, cut beside the usage slot at 390px when both kinds are asked
// about; the queued and editing strips count clips; and at
// 390px and 1280px captions on both kinds, long file names, and a handoff's long transcript, marked
// Ran, scroll nothing sideways.

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import { SETTLED, launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { Item, Summary } from "../../src/services/api.ts";
import { alias } from "./support/api.ts";
import type { FixtureAPI } from "./support/api.ts";
import { click, clickOn, press } from "./support/app.ts";
import { id, openChat, summary, waitFor } from "./support/chat.ts";
import type { Fixture, Place } from "./support/chat.ts";
import {
  clip,
  clipHead,
  dataURLOf,
  mediaURL,
  peakAt,
  sentClip,
  threadClips,
  unstatedMP3,
  wav,
} from "./support/clips.ts";
import { attach, attachments, pngURL, threadImages } from "./support/images.ts";
import type { Attached } from "./support/images.ts";

let browser: Browser;

before(async () => {
  browser = await launch();
});
after(async () => {
  await browser?.close();
});

const PNG = pngURL(8, 6);
const CLIP = dataURLOf(clip(0.5));
const LONGER = dataURLOf(clip(0.75));
const TONE: Attached = { name: "tone.mp3", url: mediaURL("tone.mp3", "audio/mpeg") };

const image = (image_url: string) => ({ type: "input_image" as const, image_url });

const audio = (url: string) => ({
  type: "go-ai:input_audio" as const,
  data: url.slice(url.indexOf(",") + 1),
  format: "wav" as const,
});

const person = (n: number, text: string, ...media: ReturnType<typeof image | typeof audio>[]) =>
  ({
    type: "message",
    id: `entry-u${n}`,
    role: "user",
    content: [{ type: "input_text", text }, ...media],
  }) satisfies Item;

const asked = (n: number, name: string, args: string, output: string): Item[] => [
  { type: "function_call", id: `entry-c${n}`, call_id: `call-${n}`, name, arguments: args },
  {
    type: "function_call_output",
    id: `entry-o${n}`,
    call_id: `call-${n}`,
    output,
    outcome: "Ran",
  },
];

const opened = async (
  t: { after(fn: () => Promise<void>): void },
  items: Item[] = [],
  fields: Partial<Summary> = {},
  place: Place = {},
  setup: (api: FixtureAPI) => void = () => {},
): Promise<Fixture> => {
  const fixture = await openChat(
    browser,
    t,
    (api) => {
      api.sessions = [summary(1, { last: items.at(-1)?.id, ...fields })];
      api.threads.set(id(1), items);
      setup(api);
    },
    { path: `?session=${id(1)}`, ...place },
  );
  await waitFor(() => fixture.api.streams > 0, "the event stream");
  return fixture;
};

const composer = `document.querySelector("sl-composer")`;
const thread = `document.querySelector("sl-chat-thread").shadowRoot`;
const status = `document.querySelector(".chat-status-text").textContent`;
const problem = `document.querySelector(".chat-problem").textContent`;

const write = async (page: Page, text: string): Promise<void> => {
  await page.evaluate(`${composer}.shadowRoot.querySelector("textarea").focus()`);
  await page.cdp("Input.insertText", { text });
};

const posts = (api: FixtureAPI, suffix = "/messages") =>
  api.log.filter(({ method, path }) => method === "POST" && path.endsWith(suffix));

const draft = (page: Page): Promise<string> => page.evaluate(`${composer}.value`);

const decodes = (page: Page): Promise<number> => page.evaluate("window.decodes");

const watchDecodes = (page: Page): Promise<void> =>
  page.evaluate(`(() => {
    window.decodes = 0;
    const decode = BaseAudioContext.prototype.decodeAudioData;
    BaseAudioContext.prototype.decodeAudioData = async function (...args) {
      window.decodes += 1;
      await window.holding;
      if (window.failing?.(args[0].byteLength)) throw new DOMException("No frame", "EncodingError");
      return decode.apply(this, args);
    };
  })()`);

const hold = (page: Page): Promise<void> =>
  page.evaluate(
    `void (window.holding = new Promise((resolve) => (window.release = () => resolve())))`,
  );

const release = (page: Page): Promise<void> => page.evaluate("window.release()");

const sent = async (fixture: Fixture, files: Attached[], text: string, nth = 1) => {
  await attach(fixture.page, files);
  await write(fixture.page, text);
  await press(fixture.page, "Enter");
  await waitFor(() => posts(fixture.api).length === nth, "the message's POST");
  return posts(fixture.api)[nth - 1]?.body as { text: string; images?: string[]; clips?: string[] };
};

test("a 44.1 kHz stereo WAV, an MP3, and an Opus recording that states no duration go as 16 kHz mono 16-bit WAVs with a 44-byte header, resampled without aliasing and mixed down, beside the message's images", async (t) => {
  const fixture = await opened(t);
  const stereo = wav({
    seconds: 1.5,
    rate: 44100,
    channels: [
      [
        [440, 0.4],
        [14000, 0.4],
      ],
      [[1000, 0.2]],
    ],
  });
  const body = await sent(
    fixture,
    [
      { name: "stereo.wav", url: dataURLOf(stereo) },
      { name: "a.png", url: PNG },
      TONE,
      { name: "recorded.webm", url: mediaURL("recorded.webm", "audio/webm") },
    ],
    "Compare these",
  );
  assert.deepEqual(Object.keys(body), ["text", "images", "clips"]);
  assert.deepEqual(body.images, [PNG]);
  assert.equal(body.clips?.length, 3);
  const [first, ...compressed] = (body.clips ?? []).map(sentClip);

  assert.deepEqual(first?.head, clipHead(24000));
  assert.equal(first?.held, 48000);
  const peak = (hertz: number) => peakAt(first?.samples ?? new Int16Array(), hertz);
  assert.ok(Math.abs(peak(440) - 0.2) < 0.01, `the left tone at half its peak, ${peak(440)}`);
  assert.ok(Math.abs(peak(1000) - 0.1) < 0.01, `the right tone at half its peak, ${peak(1000)}`);
  assert.ok(peak(2000) < 0.005, `the 14 kHz tone isn't folded to 2 kHz, ${peak(2000)}`);

  for (const [i, { head, samples }] of compressed.entries()) {
    const what = ["the MP3", "the recording"][i];
    assert.ok(Math.abs(samples.length - 16000) < 800, `${what}'s second is ${samples.length}`);
    assert.deepEqual(head, clipHead(samples.length), what);
    const [tone, off] = [peakAt(samples, 440), peakAt(samples, 600)];
    assert.ok(tone > 0.1 && off < tone / 20, `${what}: 440 Hz ${tone}, 600 Hz ${off}`);
  }
});

test("a file already in the service's form goes byte for byte, undecoded, whatever type its picker gave it, and one with a chunk more is converted to it", async (t) => {
  const fixture = await opened(t);
  await watchDecodes(fixture.page);
  const body = await sent(
    fixture,
    [{ name: "plain.wav", url: CLIP, type: "audio/x-wav" }],
    "Listen",
  );
  assert.deepEqual(body, { text: "Listen", clips: [CLIP] });
  assert.equal(await decodes(fixture.page), 0, "it isn't decoded");

  const plain = clip(0.5);
  const chunk = new Uint8Array([...new TextEncoder().encode("junk"), 2, 0, 0, 0, 1, 1]);
  const listed = new Uint8Array([...plain.slice(0, 36), ...chunk, ...plain.slice(36)]);
  new DataView(listed.buffer).setUint32(4, listed.length - 8, true);
  const again = await sent(fixture, [{ name: "listed.wav", url: dataURLOf(listed) }], "Again", 2);
  assert.deepEqual(sentClip(again.clips?.[0] ?? "").head, clipHead(8000));
  assert.equal(await decodes(fixture.page), 1);
});

const minutes = (seconds: number) => ({
  type: "audio/wav",
  sound: { seconds, rate: 8000, channels: [[]] },
});

const REFUSED: { what: string; file: Attached; says: string; decoded: number }[] = [
  {
    what: "a file that isn't audio",
    file: { name: "notes.mp3", type: "audio/mpeg", size: 5000 },
    says: "notes.mp3 can't be decoded as audio.",
    decoded: 0,
  },
  {
    what: "a file of 33 bytes of text",
    file: {
      name: "notes.mp3",
      url: dataURLOf(new TextEncoder().encode("These are some notes, not audio.\n"), "audio/mpeg"),
    },
    says: "notes.mp3 can't be decoded as audio.",
    decoded: 0,
  },
  {
    what: "an empty file",
    file: { name: "empty.mp3", type: "audio/mpeg", size: 0 },
    says: "empty.mp3 holds no sound.",
    decoded: 0,
  },
  {
    what: "a WAV that is its header alone",
    file: { name: "head.wav", type: "audio/wav", sound: minutes(0).sound },
    says: "head.wav holds no sound.",
    decoded: 0,
  },
  {
    what: "a video with no audio track",
    file: { name: "silent.webm", url: mediaURL("silent.webm", "audio/webm") },
    says: "silent.webm holds no sound.",
    decoded: 1,
  },
  {
    what: "a file past five minutes",
    file: { name: "long.wav", ...minutes(301) },
    says: "long.wav is longer than 5 minutes.",
    decoded: 0,
  },
  {
    what: "a file past five minutes by less than a second",
    file: { name: "just-long.wav", ...minutes(300.5) },
    says: "just-long.wav is longer than 5 minutes.",
    decoded: 1,
  },
  {
    what: "a file past five minutes that states no duration",
    file: { name: "unstated.webm", url: mediaURL("unstated.webm", "audio/webm") },
    says: "unstated.webm is longer than 5 minutes.",
    decoded: 0,
  },
  {
    what: "a file past five minutes in the service's form",
    file: {
      name: "long-clip.wav",
      type: "audio/wav",
      sound: { seconds: 300.5, rate: 16000, channels: [[]] },
    },
    says: "long-clip.wav is longer than 5 minutes.",
    decoded: 0,
  },
];

test("each file that can't be sent is refused by name with its reason, a known length without decoding it, nothing is sent, and the text and every attachment stay", async (t) => {
  const { api, page } = await opened(t);
  await watchDecodes(page);
  for (const { what, file, says, decoded } of REFUSED) {
    const before = await decodes(page);
    await attach(page, [{ name: "a.png", url: PNG }, file, { name: "plain.wav", url: CLIP }]);
    await write(page, "What is this?");
    await press(page, "Enter");
    await until(page, `${problem} === ${JSON.stringify(says)}`).catch(async () =>
      assert.fail(`${what}: the alert says ${JSON.stringify(await page.evaluate(problem))}`),
    );
    await until(page, `${composer}.files.length === 3`);
    assert.equal(await draft(page), "What is this?", what);
    assert.deepEqual(await attachments(page), ["a.png", file.name, "plain.wav"], what);
    assert.equal(await page.evaluate(status), "", `${what}: the status line is empty again`);
    assert.equal(await page.evaluate(`${composer}.busy`), false, what);
    assert.equal((await decodes(page)) - before, decoded, `${what}: how often it is decoded`);
    await page.evaluate(`void Object.assign(${composer}, { value: "", files: [] })`);
  }
  assert.equal(posts(api).length, 0, "nothing is sent");

  await attach(page, [
    { name: "notes.mp3", type: "audio/mpeg", size: 5000 },
    { name: "long.wav", ...minutes(301) },
  ]);
  await write(page, "And these?");
  await press(page, "Enter");
  await until(
    page,
    `${problem} === "notes.mp3 can't be decoded as audio. long.wav is longer than 5 minutes."`,
  );
  assert.equal(posts(api).length, 0);
});

test("an MP3 that states no length goes when its samples run at most five minutes, however long the browser estimates it, and one past them is refused, measured a part at a time and undecoded past 100 minutes", async (t) => {
  const fixture = await opened(t);
  const { page } = fixture;
  await watchDecodes(page);
  const body = await sent(fixture, [unstatedMP3("estimated.mp3", 290)], "Transcribe this");
  const seconds = sentClip(body.clips?.[0] ?? "").samples.length / 16000;
  assert.ok(Math.abs(seconds - 290) < 0.1, `it goes as ${seconds} s, not 290`);

  const longer: { file: Attached; parts: number; decoded: number }[] = [
    { file: unstatedMP3("just-over.mp3", 302), parts: 10, decoded: 10 },
    { file: unstatedMP3("ten-minutes.mp3", 600), parts: 19, decoded: 10 },
    { file: unstatedMP3("two-hours.mp3", 7200, true), parts: 28, decoded: 0 },
  ];
  for (const { file, parts, decoded } of longer) {
    const before = await decodes(page);
    await attach(page, [file]);
    await write(page, "And this?");
    await press(page, "Enter");
    const says = `${file.name} is longer than 5 minutes.`;
    await until(page, `${problem} === ${JSON.stringify(says)}`).catch(async () =>
      assert.fail(`${file.name}: the alert says ${JSON.stringify(await page.evaluate(problem))}`),
    );
    const n = (await decodes(page)) - before;
    assert.equal(
      n,
      decoded,
      `${file.name}: decoded ${n} times, want the ${decoded} of its ${parts} parts up to the limit and never the whole`,
    );
    await page.evaluate(`void Object.assign(${composer}, { value: "", files: [] })`);
  }
  assert.equal(posts(fixture.api).length, 1, "only the first is sent");
});

test("an MP3 that states no length counts a part that fails to decode as the longest audio its bytes hold, so one past five minutes is never decoded whole, and a short last part adds next to nothing", async (t) => {
  const fixture = await opened(t);
  const { page } = fixture;
  await watchDecodes(page);
  const part = 256 * 1024;
  await page.evaluate(`void (window.failing = (bytes) => bytes < ${part})`);
  const before = await decodes(page);
  const body = await sent(fixture, [unstatedMP3("short-last.mp3", 298.08)], "Transcribe this");
  const seconds = sentClip(body.clips?.[0] ?? "").samples.length / 16000;
  assert.ok(Math.abs(seconds - 298.08) < 0.1, `it goes as ${seconds} s, not 298.08`);
  assert.equal(
    (await decodes(page)) - before,
    11,
    "its 10 parts, the last failing, then the whole",
  );

  await page.evaluate(`void (window.failing = (bytes) => bytes <= ${part})`);
  const measuring = await decodes(page);
  await attach(page, [unstatedMP3("ten-minutes.mp3", 600)]);
  await write(page, "And this?");
  await press(page, "Enter");
  const says = "ten-minutes.mp3 is longer than 5 minutes.";
  await until(page, `${problem} === ${JSON.stringify(says)}`).catch(async () =>
    assert.fail(`the alert says ${JSON.stringify(await page.evaluate(problem))}`),
  );
  const n = (await decodes(page)) - measuring;
  assert.equal(
    n,
    2,
    `decoded ${n} times, want 2 failed parts counted past the limit and never the whole`,
  );
  assert.equal(posts(fixture.api).length, 1, "only the first is sent");
});

test("five minutes of 44.1 kHz stereo, 53 MB, attaches and goes as five minutes, and a file past 200 MB is refused as it is attached", async (t) => {
  const { api, page } = await opened(t);
  await attach(page, [{ name: "huge.wav", type: "audio/wav", size: 200_000_001 }]);
  assert.deepEqual(await attachments(page), []);
  assert.equal(
    await page.evaluate(
      `${composer}.shadowRoot.querySelector(".refusal").textContent.replace(/\\s+/g, " ").trim()`,
    ),
    "huge.wav is larger than 200 MB",
  );

  await attach(page, [
    {
      name: "five.wav",
      type: "audio/wav",
      sound: { seconds: 300, rate: 44100, channels: [[[440, 0.4]], [[440, 0.4]]] },
    },
  ]);
  assert.deepEqual(await attachments(page), ["five.wav"]);
  await write(page, "Transcribe this");
  await press(page, "Enter");
  await until(page, `${status} === "Converting 1 clip"`);
  await until(page, `${status} !== "Converting 1 clip"`);
  await waitFor(() => posts(api).length === 1, "the message's POST");
  const body = posts(api)[0]?.body as { clips: string[] };
  assert.deepEqual(sentClip(body.clips[0] ?? "").head, clipHead(300 * 16000));
});

test("while a clip converts, the status line says so, and a second Send keeps its text in the field; the first goes once, then the second", async (t) => {
  const { api, page } = await opened(t);
  await watchDecodes(page);
  await hold(page);
  await attach(page, [TONE, { ...TONE, name: "again.mp3" }]);
  await write(page, "First");
  const action = `${composer}.shadowRoot.querySelector(".action")`;
  await clickOn(page, action);
  await until(page, `${status} === "Converting 2 clips"`);
  assert.equal(await page.evaluate(`${composer}.busy`), true, "Stop is in Send's place");
  await press(page, "Enter");
  await write(page, "Second");
  for (let i = 0; i < 2; i += 1) await press(page, "Enter");
  await until(page, `${composer}.value === "Second"`);
  await new Promise((resolve) => setTimeout(resolve, 200));
  assert.equal(posts(api).length, 0, "no message goes out while a clip converts");
  assert.equal(await draft(page), "Second");

  await release(page);
  await waitFor(() => posts(api).length === 1, "the first message's POST");
  await until(page, `!${composer}.busy`);
  assert.equal(await page.evaluate(status), "");
  await press(page, "Enter");
  await waitFor(() => posts(api).length === 2, "the second message's POST");
  assert.deepEqual(
    posts(api).map(({ body }) => {
      const { text, clips = [] } = body as { text: string; clips?: string[] };
      return [text, clips.length];
    }),
    [
      ["First", 2],
      ["Second", 0],
    ],
  );
});

test("an edit sent while a clip converts isn't sent, and stays in the field to send once the message has gone", async (t) => {
  const { api, page } = await opened(t, [person(1, "First question")]);
  await watchDecodes(page);
  await hold(page);
  await attach(page, [TONE]);
  await write(page, "Listen");
  await press(page, "Enter");
  await until(page, `${status} === "Converting 1 clip"`);
  await page.evaluate(`${thread}.querySelector('.action[aria-label="Edit this message"]').click()`);
  await until(page, `${composer}.value === "First question"`);
  await press(page, "Enter");
  await new Promise((resolve) => setTimeout(resolve, 200));
  assert.equal(posts(api, "/edits").length, 0, "no edit goes out while a clip converts");
  assert.equal(await draft(page), "First question");
  await release(page);
  await waitFor(() => posts(api).length === 1, "the message's POST");
  await until(page, `!${composer}.busy`);
  assert.equal(await draft(page), "First question", "the edit stays");
  await press(page, "Enter");
  await waitFor(() => posts(api, "/edits").length === 1, "the edit's POST");
});

test("a clip sent with no session open starts one session, whatever else is sent or opened while it converts, and doesn't leave the session opened meanwhile", async (t) => {
  const { api, page } = await openChat(browser, t, (api) => {
    api.sessions = [summary(1)];
    api.threads.set(id(1), []);
  });
  await waitFor(() => api.streams > 0, "the event stream");
  await watchDecodes(page);
  await hold(page);
  await attach(page, [TONE]);
  await write(page, "Transcribe this");
  await press(page, "Enter");
  await until(page, `${status} === "Converting 1 clip"`);
  await write(page, "Another");
  await press(page, "Enter");
  await click(page, `.session-row[data-id="${id(1)}"]`);
  await until(page, `location.search.includes(${JSON.stringify(id(1))})`);
  await release(page);
  await waitFor(() => posts(api).length === 1, "the message's POST");
  assert.equal(posts(api, "sessions").length, 1, "one session is started");
  assert.ok(!posts(api)[0]?.path.includes(id(1)), "the message goes to the session it started");
  await until(page, `!${composer}.busy`);
  assert.ok((await page.evaluate("location.search")).includes(id(1)), "the one opened stays open");
  assert.equal(await draft(page), "Another");
});

test("Stop and Escape end a conversion, nothing sent, the text and the files back in the composer, and Stop ends the running answer too", async (t) => {
  const { api, page } = await opened(t);
  await watchDecodes(page);
  const start = async (files: Attached[]) => {
    await hold(page);
    await attach(page, files);
    await press(page, "Enter");
    await until(page, `${status} === "Converting 1 clip"`);
  };
  const back = async () => {
    await release(page);
    await until(page, `!${status}.startsWith("Converting")`);
    await until(page, `${composer}.files.length === 2`);
    assert.equal(await draft(page), "Listen");
    assert.deepEqual(await attachments(page), ["tone.mp3", "a.png"]);
    assert.equal(await page.evaluate(problem), "");
  };
  await write(page, "Listen");
  await start([TONE, { name: "a.png", url: PNG }]);
  await press(page, "Escape");
  await back();
  await start([]);
  await clickOn(page, `${composer}.shadowRoot.querySelector(".action")`);
  await back();
  assert.equal(posts(api, "/stop").length, 0, "no answer runs to stop");

  api.update(summary(1, { state: "running" }));
  await until(page, `${composer}.busy`);
  await start([]);
  await clickOn(page, `${composer}.shadowRoot.querySelector(".action")`);
  await waitFor(() => posts(api, "/stop").length === 1, "the answer's stop");
  await back();
  assert.equal(posts(api).length, 0, "nothing is sent");
});

test("Stop while an MP3 that states no length is measured ends it, decoding no other part, nothing sent, the text and the file back in the composer", async (t) => {
  const { api, page } = await opened(t);
  await watchDecodes(page);
  await hold(page);
  await write(page, "Listen");
  await attach(page, [unstatedMP3("ten-minutes.mp3", 600)]);
  await press(page, "Enter");
  await until(page, `${status} === "Converting 1 clip" && window.decodes === 1`);
  await clickOn(page, `${composer}.shadowRoot.querySelector(".action")`);
  await release(page);
  await until(page, `!${status}.startsWith("Converting")`);
  await until(page, `${composer}.files.length === 1`);
  assert.equal(await decodes(page), 1, "only the part decoding when Stop came");
  assert.equal(await draft(page), "Listen");
  assert.deepEqual(await attachments(page), ["ten-minutes.mp3"]);
  assert.equal(await page.evaluate(problem), "");
  assert.equal(posts(api).length, 0, "nothing is sent");
});

const streamed = (call: number, text: string) => ({ call, index: 0, kind: "text", text });

const said = (n: number, text: string): Item => ({
  type: "message",
  id: `entry-a${n}`,
  role: "assistant",
  status: "completed",
  content: [{ type: "output_text", text }],
});

test("a playing clip plays on, never loaded again, as a reply streams, items arrive, a handoff starts, a caption comes, and the stream is read again after a restart", async (t) => {
  const playing = dataURLOf(clip(60));
  const { api, page } = await opened(t, [person(1, "Listen", audio(playing))]);
  await until(page, `${thread}.querySelector("audio")?.readyState > 0`);
  await page.cdp("Runtime.evaluate", { expression: "0", userGesture: true });
  await page.evaluate(`(async () => {
    const player = (window.player = ${thread}.querySelector("audio"));
    window.interruptions = [];
    player.muted = true;
    await player.play();
    for (const type of ["emptied", "loadstart", "pause", "seeking"])
      player.addEventListener(type, () => window.interruptions.push(type));
  })()`);
  let at = 0;
  const playsOn = async (step: string) => {
    await until(page, `window.player.currentTime > ${at}`, 2000).catch(() =>
      assert.fail(`${step}: the clip stopped`),
    );
    const now: { same: boolean; time: number; interruptions: string[] } = await page.evaluate(`({
        same: ${thread}.querySelector("audio") === window.player,
        time: window.player.currentTime,
        interruptions: window.interruptions,
      })`);
    assert.deepEqual([now.same, now.interruptions], [true, []], step);
    at = now.time;
  };
  const shows = (text: string) =>
    until(page, `${thread}.textContent.includes(${JSON.stringify(text)})`);

  api.update(summary(1, { state: "running", last: "entry-u1", handoff: { clips: 1 } }));
  await until(page, `${status} === "Asking audio about 1 clip"`);
  await playsOn("a handoff starts");
  const items = asked(1, "transcribe_audio", '{"clip":1}', "A steady tone.");
  api.publish("lab.items.appended", id(1), { items });
  await shows("transcribe_audio");
  await playsOn("the handoff's items arrive");
  for (const word of ["It is ", "a tone ", "of 440 Hz."]) {
    api.publish("lab.reply.streamed", id(1), streamed(1, word));
    await shows(word.trim());
    await playsOn(`the reply streams ${word}`);
  }
  api.publish("lab.items.appended", id(1), {
    items: [said(1, "All of it, stored.")],
    committed: 1,
  });
  await shows("All of it, stored.");
  await playsOn("the reply is stored");
  api.threads.set(id(1), [
    person(1, "Listen", audio(playing)),
    ...items,
    said(1, "All of it, stored."),
  ]);
  api.update(summary(1, { last: "entry-a1", settings: { model: "frontier", network: false } }));
  await until(page, `${thread}.querySelector("figcaption").textContent.includes("frontier")`);
  await playsOn("the caption changes");
  const reads = () => api.log.filter(({ path }) => path === `sessions/${id(1)}`).length;
  const before = reads();
  api.restart();
  await waitFor(() => reads() > before && api.streams > 0, "the thread read again");
  await playsOn("the stream is read again");
});

test("each kind of media is captioned only while the session's alias neither takes it nor has it covered, in every combination, with nothing moving", async (t) => {
  const bits = [false, true];
  const aliases = bits.flatMap((images) =>
    bits.flatMap((images_covered) =>
      bits.flatMap((audio) =>
        bits.map((audio_covered) =>
          alias(`m-${[images, images_covered, audio, audio_covered].map(Number).join("")}`, {
            images,
            images_covered,
            audio,
            audio_covered,
          }),
        ),
      ),
    ),
  );
  const { api, page } = await opened(
    t,
    [person(1, "Compare", image(PNG), audio(CLIP)), person(2, "And", audio(LONGER))],
    { settings: { model: "m-0000", network: false } },
    {},
    (api) => {
      api.models = aliases;
    },
  );
  const tops = (): Promise<number[]> =>
    page.evaluate(
      `[...${thread}.querySelectorAll("img, audio, figcaption")].map((el) => el.getBoundingClientRect().top)`,
    );
  await until(page, `${thread}.querySelectorAll("audio").length === 2`);
  await until(page, `[...${thread}.querySelectorAll("img")].every((el) => el.complete)`);
  const places = await tops();
  assert.equal(aliases.length, 16);
  for (const { name, images, images_covered, audio, audio_covered } of aliases) {
    api.update(summary(1, { last: "entry-u2", settings: { model: name, network: false } }));
    const indicator = `document.querySelector(".session-indicator-text").textContent`;
    await until(page, `${indicator} === ${JSON.stringify(name)}`);
    await page.evaluate(`document.querySelector("sl-chat-thread").updateComplete`);
    const ofImages = images || images_covered ? "" : `Not sent: ${name} cannot receive images`;
    const ofClips = audio || audio_covered ? "" : `Not sent: ${name} cannot receive audio`;
    assert.deepEqual(
      await threadImages(page),
      [{ src: PNG, alt: "Image", caption: ofImages }],
      name,
    );
    assert.deepEqual(
      await threadClips(page),
      [
        { src: CLIP, name: "Clip", caption: ofClips },
        { src: LONGER, name: "Clip", caption: ofClips },
      ],
      name,
    );
    assert.deepEqual(await tops(), places, `${name}: nothing moves`);
  }
});

const LONG_ALIAS = "a-model-alias-that-runs-forty-characters";

for (const width of [390, 1280]) {
  test(`at ${width}px the status line says what a handoff asks, on one line, cut at 390px only when it asks about both kinds, and goes back to its own text however the handoff ends, with nothing moving`, async (t) => {
    const items = [person(1, "Compare", image(PNG), audio(CLIP))];
    const settings = { model: LONG_ALIAS, network: true };
    const { api, page } = await opened(
      t,
      items,
      { state: "running", settings },
      { width, height: 844 },
      (api) => {
        api.models = [alias(LONG_ALIAS, { images_covered: true, audio_covered: true })];
      },
    );
    await page.evaluate(`document.documentElement.dataset.type = "mono"`);
    const answering = `Answering on ${LONG_ALIAS} · network on`;
    const says = (text: string) => until(page, `${status} === ${JSON.stringify(text)}`);
    const boxes = (): Promise<number[][]> =>
      page.evaluate(`${SETTLED}.then(() => [".chat-toolbar", ".chat-bar", "sl-chat-thread", "sl-composer"].map((selector) => {
        const { top, left, width, height } = document.querySelector(selector).getBoundingClientRect();
        return [top, left, width, height];
      }))`);
    const whole = (): Promise<boolean> =>
      page.evaluate(`(() => {
        const line = document.querySelector(".chat-status");
        const text = document.querySelector(".chat-status-text").getBoundingClientRect();
        return text.right <= line.getBoundingClientRect().right && text.height < 2 * parseFloat(getComputedStyle(line).lineHeight);
      })()`);
    await says(answering);
    const places = await boxes();
    const handing = async (handoff: Summary["handoff"], text: string) => {
      api.update(summary(1, { state: "running", settings, handoff }));
      await says(text);
      if (handoff) {
        const fits = width > 390 || !(handoff.images && handoff.clips);
        assert.equal(await whole(), fits, `${text} ${fits ? "shows whole" : "is cut"}`);
      }
      assert.deepEqual(await boxes(), places, `${text}: nothing moves`);
    };
    await handing({ images: 1 }, "Asking vision about 1 image");
    await handing({ images: 2 }, "Asking vision about 2 images");
    await handing({ clips: 1 }, "Asking audio about 1 clip");
    await handing({ images: 2, clips: 1 }, "Asking vision about 2 images, audio 1 clip");
    await handing({ images: 12, clips: 12 }, "Asking vision about 12 images, audio 12 clips");
    await handing(undefined, answering);
    await handing({ images: 2, clips: 1 }, "Asking vision about 2 images, audio 1 clip");
    api.update(summary(1, { settings, last: "entry-u1" }));
    await says("");
    assert.deepEqual(await boxes(), places, "a stopped answer moves nothing");
    await handing({ images: 2, clips: 1 }, "Asking vision about 2 images, audio 1 clip");
    api.update(summary(1, { settings, last: "entry-u1", failure: "the store is gone" }));
    await says("Failed");
  });
}

test("a queued message counts its images and clips, and one that comes back unsent brings them, the clips sent again byte for byte", async (t) => {
  const { api, page } = await opened(t, [], { state: "running" });
  await until(page, `${composer}.busy`);
  const body = await sent(
    { api, page } as Fixture,
    [
      { name: "a.png", url: PNG },
      { name: "a.wav", url: CLIP },
    ],
    "Also these",
  );
  assert.deepEqual(body, { text: "Also these", images: [PNG], clips: [CLIP] });
  api.update(
    summary(1, {
      state: "running",
      queued: [
        { text: "Both", images: 2, clips: 1 },
        { text: "Clips", clips: 2 },
        { text: "Image", images: 1 },
        { text: "None" },
      ],
    }),
  );
  await until(page, `!document.querySelector(".chat-queued").hidden`);
  assert.deepEqual(
    await page.evaluate(
      `[...document.querySelectorAll(".chat-queued-item")].map((li) => li.textContent)`,
    ),
    ["Both · 2 images and 1 clip", "Clips · 2 clips", "Image · 1 image", "None"],
  );

  await watchDecodes(page);
  api.leave(summary(1), [
    { text: "Also these", images: [PNG], clips: [CLIP] },
    { text: "Then this", clips: [LONGER] },
  ]);
  await until(page, `${composer}.files.length === 3`);
  assert.deepEqual(await attachments(page), ["image-1.png", "clip-1.wav", "clip-2.wav"]);
  assert.equal(await draft(page), "Also these\n\nThen this");
  await press(page, "Enter");
  await waitFor(() => posts(api).length === 2, "the message sent again");
  assert.deepEqual(posts(api)[1]?.body, {
    text: "Also these\n\nThen this",
    images: [PNG],
    clips: [CLIP, LONGER],
  });
  assert.equal(await decodes(page), 0);
});

test("Edit says which of a message's images and clips stay, whole at 390px, and posts its text alone", async (t) => {
  const cases = [
    { media: [image(PNG), image(PNG), audio(CLIP)], says: "its 2 images and 1 clip stay" },
    { media: [image(PNG), audio(CLIP)], says: "its 1 image and 1 clip stay" },
    { media: [audio(CLIP), audio(LONGER)], says: "its 2 clips stay" },
    { media: [audio(CLIP)], says: "its clip stays" },
    { media: [image(PNG)], says: "its image stays" },
  ];
  const { api, page } = await opened(
    t,
    cases.map(({ media }, i) => person(i + 1, `Question ${i + 1}`, ...media)),
    {},
    { width: 390, height: 844 },
  );
  const edits = `[...${thread}.querySelectorAll('.action[aria-label="Edit this message"]')]`;
  await until(page, `${edits}.length === ${cases.length} && ${edits}.every((el) => !el.disabled)`);
  for (const [i, { says }] of cases.entries()) {
    await page.evaluate(`${edits}[${i}].click()`);
    await until(page, `${composer}.value === "Question ${i + 1}"`);
    const note: { text: string; whole: boolean } = await page.evaluate(`(() => {
      const note = document.querySelector(".chat-editing-note");
      return { text: note.textContent, whole: note.scrollWidth <= note.clientWidth };
    })()`);
    assert.deepEqual(note, { text: `Editing · ${says}`, whole: true });
  }
  await write(page, ", again");
  await press(page, "Enter");
  await waitFor(() => posts(api, "/edits").length === 1, "the edit's POST");
  assert.deepEqual(Object.keys(posts(api, "/edits")[0]?.body as object).sort(), ["entry", "text"]);
});

for (const width of [390, 1280]) {
  test(`at ${width}px captions with a 40-character alias on both kinds, four long file names, a refusal, and a handoff's long transcript, marked Ran, scroll nothing sideways`, async (t) => {
    const transcript = `${"So the next thing we should talk about is the schedule. ".repeat(80)}${"unbroken".repeat(60)}`;
    const { api, page } = await opened(
      t,
      [person(1, "Compare these", image(pngURL(4000, 300)), audio(CLIP))],
      { state: "running", settings: { model: LONG_ALIAS, network: false } },
      { width, height: 844 },
      (api) => {
        api.models = [alias(LONG_ALIAS)];
      },
    );
    api.publish("lab.items.appended", id(1), {
      items: [
        ...asked(1, "describe_image", '{"image":1,"question":"Describe it."}', "A gray gradient."),
        ...asked(2, "transcribe_audio", '{"clip":1}', transcript),
      ],
    });
    await until(page, `${thread}.textContent.includes("unbrokenunbroken")`);
    api.update(summary(1, { settings: { model: LONG_ALIAS, network: false }, last: "entry-o2" }));
    const long = (n: number, extension: string) =>
      `${"a_long_file_name_".repeat(8)}${n}.${extension}`;
    await attach(page, [
      { name: long(1, "png"), url: PNG },
      { name: long(2, "mp3"), type: "audio/mpeg", size: 5000 },
      { name: long(3, "png"), url: PNG },
      { name: long(4, "wav"), url: CLIP },
    ]);
    await write(page, "And these?");
    await press(page, "Enter");
    await until(page, `${problem} === "${long(2, "mp3")} can't be decoded as audio."`);
    await until(page, `${composer}.files.length === 4`);
    assert.deepEqual(
      await page.evaluate(`(async () => {
        for (const el of ${thread}.querySelectorAll("details")) el.open = true;
        await ${SETTLED};
        const frame = ${thread}.querySelector(".frame");
        const within = (el, box) => {
          const [inner, outer] = [el.getBoundingClientRect(), box.getBoundingClientRect()];
          return inner.left >= outer.left - 0.5 && inner.right <= outer.right + 0.5;
        };
        const alert = document.querySelector(".chat-problem");
        return {
          page: document.documentElement.scrollWidth > innerWidth,
          thread: frame.scrollWidth > frame.clientWidth,
          outputs: [...${thread}.querySelectorAll("pre, pre > code")].filter((el) => el.scrollWidth > el.clientWidth && getComputedStyle(el).display !== "inline").length,
          media: [...${thread}.querySelectorAll("audio, img, figcaption")].map((el) => within(el, frame)),
          captions: [...${thread}.querySelectorAll("figcaption")].map((el) => el.textContent),
          chips: [...${composer}.shadowRoot.querySelectorAll(".attachment")].map((el) => within(el, ${composer})),
          alert: alert.scrollWidth > alert.clientWidth,
          ran: ${thread}.textContent.split("Ran").length - 1,
        };
      })()`),
      {
        page: false,
        thread: false,
        outputs: 0,
        media: [true, true, true, true],
        captions: [
          `Not sent: ${LONG_ALIAS} cannot receive images`,
          `Not sent: ${LONG_ALIAS} cannot receive audio`,
        ],
        chips: [true, true, true, true],
        alert: false,
        ran: 2,
      },
    );
  });
}
