// Images behind a fixture of the lab's API (support/api.ts): files attached in the composer go with
// the message as data URLs, a message the service refuses giving its text and its files back; one
// sent while the answer runs shows its text and its count in the queued strip, and comes back whole
// when the answer is stopped, read once from the unsent route; one refused because four wait shows
// the reason and stays in the composer; a reader whose cursor the stream dropped rereads and shows
// every item with its images; the thread shows a message's images and an output's as they came,
// each captioned with the session's model while it takes none, from the first they show, the
// caption following the model with nothing moving, and shows a stored image and a stored clip by
// their URLs beside ones given as data; the composer refuses a type, a size, and a fifth
// file with the reason, and sends no images without text; Edit says a message's images stay and
// posts its text alone, holding the draft's own attachments meanwhile; and at 390px and 1280px
// images of 4000×300 and 300×4000, a 40-character alias in their captions, and four long file names
// scroll nothing sideways.

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import { launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { Item } from "../../src/services/api.ts";
import { alias } from "./support/api.ts";
import type { FixtureAPI } from "./support/api.ts";
import { clickOn, press } from "./support/app.ts";
import { closeSettings, id, openChat, openSettings, summary, waitFor } from "./support/chat.ts";
import type { Fixture, Place } from "./support/chat.ts";
import { clip, dataURLOf, threadClips } from "./support/clips.ts";
import { attach, attachments, pngURL, threadImages } from "./support/images.ts";

let browser: Browser;

before(async () => {
  browser = await launch();
});
after(async () => {
  await browser?.close();
});

const A = pngURL(8, 6);
const B = pngURL(6, 8);
const MIB = 1024 * 1024;

const person = (text: string, ...urls: string[]): Item => ({
  type: "message",
  id: "entry-u1",
  role: "user",
  content: [
    { type: "input_text", text },
    ...urls.map((image_url) => ({ type: "input_image" as const, image_url })),
  ],
});

const viewed = (...urls: string[]): Item[] => [
  {
    type: "function_call",
    id: "entry-c1",
    call_id: "call-1",
    name: "fs_view",
    arguments: '{"path":"chart.png"}',
  },
  {
    type: "function_call_output",
    id: "entry-o1",
    call_id: "call-1",
    output: [
      { type: "input_text", text: "chart.png · image/png" },
      ...urls.map((image_url) => ({ type: "input_image" as const, image_url })),
    ],
  },
];

const opened = async (
  t: { after(fn: () => Promise<void>): void },
  items: Item[] = [],
  fields: Parameters<typeof summary>[1] = {},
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

const field = `document.querySelector("sl-composer").shadowRoot.querySelector("textarea")`;

const write = async (page: Page, text: string): Promise<void> => {
  await page.evaluate(`${field}.focus()`);
  await page.cdp("Input.insertText", { text });
};

const posts = (api: FixtureAPI, suffix: string) =>
  api.log.filter(({ method, path }) => method === "POST" && path.endsWith(suffix));

const unsentReads = (api: FixtureAPI) =>
  api.log.filter(({ method, path }) => method === "GET" && path.endsWith("/unsent")).length;

const draft = (page: Page): Promise<string> =>
  page.evaluate(`document.querySelector("sl-composer").value`);

const refusals = (page: Page): Promise<string[]> =>
  page.evaluate(
    `[...document.querySelector("sl-composer").shadowRoot.querySelectorAll(".refusal")].map((el) => el.textContent.replace(/\\s+/g, " ").trim())`,
  );

test("attached images go with the message as data URLs, in order, and the strip clears; a refused message gives back its text and its files", async (t) => {
  const { api, page } = await opened(t);
  await attach(page, [
    { name: "a.png", url: A },
    { name: "b.png", url: B },
  ]);
  assert.deepEqual(await attachments(page), ["a.png", "b.png"]);
  await write(page, "Compare these");
  await press(page, "Enter");
  await waitFor(() => posts(api, "/messages").length === 1, "the message's POST");
  assert.deepEqual(posts(api, "/messages")[0]?.body, { text: "Compare these", images: [A, B] });
  assert.deepEqual(await attachments(page), [], "the strip clears");

  api.refuse = { status: 400, detail: "chat: the message's images can't be sent: image 1 isn't" };
  await attach(page, [{ name: "c.png", url: B }]);
  await write(page, "And this");
  await press(page, "Enter");
  await until(
    page,
    `document.querySelector(".chat-problem").textContent.includes("can't be sent: image 1")`,
  );
  await until(page, `document.querySelector("sl-composer").files.length === 1`);
  assert.equal(await draft(page), "And this");
  assert.deepEqual(await attachments(page), ["c.png"]);

  api.refuse = undefined;
  await write(page, "");
  await press(page, "Enter");
  await waitFor(() => posts(api, "/messages").length === 3, "the message's second POST");
  assert.deepEqual(posts(api, "/messages")[2]?.body, { text: "And this", images: [B] });
});

test("a message with images sent mid-answer shows its text and its count in the strip, and comes back with its images when the answer stops", async (t) => {
  const { api, page } = await opened(t, [], { state: "running" });
  await until(page, `document.querySelector("sl-composer").busy`);
  await attach(page, [
    { name: "a.png", url: A },
    { name: "b.png", url: B },
  ]);
  await write(page, "Also these");
  await press(page, "Enter");
  await waitFor(() => posts(api, "/messages").length === 1, "the queued message's POST");
  assert.deepEqual(posts(api, "/messages")[0]?.body, { text: "Also these", images: [A, B] });
  assert.deepEqual(await attachments(page), [], "the strip clears");

  api.update(
    summary(1, {
      state: "running",
      queued: [{ text: "Also these", images: 2 }, { text: "One", images: 1 }, { text: "None" }],
    }),
  );
  await until(page, `!document.querySelector(".chat-queued").hidden`);
  assert.deepEqual(
    await page.evaluate(
      `[...document.querySelectorAll(".chat-queued-item")].map((li) => li.textContent)`,
    ),
    ["Also these · 2 images", "One · 1 image", "None"],
  );

  for (const round of [1, 2]) {
    api.leave(summary(1), [{ text: "Also these", images: [A, B] }, { text: "Then this" }]);
    await until(page, `document.querySelector("sl-composer").files.length === 2`);
    assert.equal(unsentReads(api), round, "the unsent messages are read once as they go back");
    assert.equal(await draft(page), "Also these\n\nThen this");
    assert.deepEqual(await attachments(page), ["image-1.png", "image-2.png"]);
    await write(page, "");
    await press(page, "Enter");
    await waitFor(() => posts(api, "/messages").length === 1 + round, "the message sent again");
    assert.deepEqual(posts(api, "/messages")[round]?.body, {
      text: "Also these\n\nThen this",
      images: [A, B],
    });
    api.update(summary(1, { state: "running" }));
    await until(page, `document.querySelector("sl-composer").busy`);
  }
});

test("a message refused because four wait shows the reason and keeps its text and its images in the composer", async (t) => {
  const { api, page } = await opened(t, [], { state: "running" });
  await until(page, `document.querySelector("sl-composer").busy`);
  const reason = "chat: 4 messages already wait to join the answer; send this one once they join";
  api.refuse = { status: 409, detail: reason };
  await attach(page, [
    { name: "a.png", url: A },
    { name: "b.png", url: B },
  ]);
  await write(page, "A fifth");
  await press(page, "Enter");
  await until(
    page,
    `document.querySelector(".chat-problem").textContent === ${JSON.stringify(reason)}`,
  );
  await until(page, `document.querySelector("sl-composer").files.length === 2`);
  assert.equal(await draft(page), "A fifth");
  assert.deepEqual(await attachments(page), ["a.png", "b.png"]);
  assert.deepEqual(posts(api, "/messages")[0]?.body, { text: "A fifth", images: [A, B] });
});

test("a reader whose cursor the stream dropped rereads, and the thread shows every item with its images", async (t) => {
  const { api, page } = await opened(t);
  const old = api.cursor;
  const reads = api.log.length;
  const look = person("Look", A, B);
  const reply: Item = {
    type: "message",
    id: "entry-a1",
    role: "assistant",
    content: [{ type: "output_text", text: "Two squares." }],
  };
  api.threads.set(id(1), [look, reply]);
  api.evict();
  api.publish("lab.items.appended", id(1), { items: [look] });
  api.publish("lab.items.appended", id(1), { items: [reply], committed: 1 });
  api.update(summary(1, { last: reply.id }));
  api.evict();

  await until(
    page,
    `document.querySelector("sl-chat-thread").shadowRoot.textContent.includes("Two squares.")`,
    10000,
  );
  assert.deepEqual(
    (await threadImages(page)).map(({ src }) => src),
    [A, B],
  );
  await waitFor(() => api.streams > 0, "the stream to reopen");
  const since = api.log
    .slice(reads)
    .map(
      ({ method, path, lastEventId, status }) =>
        `${method} ${path} ${lastEventId ?? "-"} ${status}`,
    );
  const refused = since.indexOf(`GET events ${old} 400`);
  assert.ok(refused >= 0, `the dropped cursor was sent and refused: ${since.join(", ")}`);
  assert.deepEqual(since.slice(refused + 1, refused + 4), [
    "GET sessions - 200",
    `GET sessions/${id(1)} - 200`,
    `GET events ${api.cursor} 200`,
  ]);
});

test("the thread shows a message's images and an output's, each captioned while the session's model takes none, the caption following the model with nothing moving", async (t) => {
  const { api, page } = await opened(t, [person("Look at these", A, B), ...viewed(B)]);
  const caption = "Not sent: agent cannot receive images";
  const all = (text: string) => [
    { src: A, alt: "Image", caption: text },
    { src: B, alt: "Image", caption: text },
    { src: B, alt: "Image from fs_view", caption: text },
  ];
  const captioned = (text: string) =>
    until(
      page,
      `[...document.querySelector("sl-chat-thread").shadowRoot.querySelectorAll("figcaption")].length === 3 &&
        [...document.querySelector("sl-chat-thread").shadowRoot.querySelectorAll("figcaption")].every((el) => el.textContent === ${JSON.stringify(text)})`,
    );
  const places = (): Promise<number[]> =>
    page.evaluate(
      `[...document.querySelector("sl-chat-thread").shadowRoot.querySelectorAll("img, figcaption")].map((el) => el.getBoundingClientRect().height)`,
    );
  await captioned(caption);
  assert.deepEqual(await threadImages(page), all(caption));
  const before = await places();
  for (const [model, text] of [
    ["frontier", ""],
    ["agent", caption],
  ] as const) {
    api.update(summary(1, { last: "entry-o1", settings: { model, network: false } }));
    await captioned(text);
  }

  const choose = async (model: string) => {
    await openSettings(page);
    await page.evaluate(`(() => {
      const select = document.querySelector("#setting-model");
      select.value = ${JSON.stringify(model)};
      select.dispatchEvent(new Event("change", { bubbles: true }));
    })()`);
    await closeSettings(page);
  };
  await choose("frontier");
  await captioned("");
  assert.deepEqual(await threadImages(page), all(""));
  assert.deepEqual(await places(), before, "a caption gone moves nothing");
  await choose("agent");
  await captioned(caption);
});

test("a stored image and a stored clip show by their URLs, loaded from the service, beside ones given as data", async (t) => {
  const at = (index: number) => `sessions/${id(1)}/entries/entry-u1/parts/${index}`;
  const sound = clip(1);
  const { page, served } = await opened(
    t,
    [
      {
        type: "message",
        id: "entry-u1",
        role: "user",
        content: [
          { type: "input_text", text: "Stored, then not" },
          { type: "input_image", image_url: `/api/${at(1)}` },
          { type: "go-ai:input_audio", format: "wav", audio_url: `/api/${at(2)}` },
          { type: "input_image", image_url: B },
          {
            type: "go-ai:input_audio",
            format: "wav",
            data: Buffer.from(sound).toString("base64"),
          },
        ],
      },
    ],
    {},
    {},
    (api) => {
      api.files.set(at(1), {
        type: "image/png",
        body: Buffer.from(A.split(",")[1] ?? "", "base64"),
      });
      api.files.set(at(2), { type: "audio/wav", body: sound });
    },
  );
  await until(
    page,
    `(() => {
      const root = document.querySelector("sl-chat-thread").shadowRoot;
      const [images, clips] = [root.querySelectorAll("img"), root.querySelectorAll("audio")];
      return images.length === 2 && [...images].every((i) => i.complete && i.naturalWidth > 0) &&
        clips.length === 2 && [...clips].every((c) => Math.abs(c.duration - 1) < 0.01);
    })()`,
  );
  assert.deepEqual(
    (await threadImages(page)).map(({ src }) => src),
    [`${served.origin}/api/${at(1)}`, B],
  );
  assert.deepEqual(
    (await threadClips(page)).map(({ src }) => src),
    [`${served.origin}/api/${at(2)}`, dataURLOf(sound)],
  );
});

test("a thread's images show captioned from the first, so a caption never arrives after its image", async (t) => {
  const release = Promise.withResolvers<void>();
  const { api, page } = await openChat(
    browser,
    t,
    (api) => {
      api.sessions = [summary(1, { last: "entry-u1" })];
      api.threads.set(id(1), [person("Look", A)]);
      api.holdModels = release.promise;
    },
    { path: `?session=${id(1)}` },
  );
  await new Promise((resolve) => setTimeout(resolve, 300));
  assert.equal((await threadImages(page)).length, 0, "no image shows before the models are read");
  release.resolve();
  await waitFor(() => api.streams > 0, "the event stream");
  await until(
    page,
    `document.querySelector("sl-chat-thread").shadowRoot.querySelector("figcaption")?.textContent === "Not sent: agent cannot receive images"`,
  );
});

test("the composer refuses another type, a file past 5 MiB, and a fifth, each with its reason, and sends no image without text", async (t) => {
  const { api, page } = await opened(t);
  await attach(page, [
    { name: "drawing.svg", type: "image/svg+xml", size: 10 },
    { name: "huge.png", type: "image/png", size: 5 * MIB + 1 },
    { name: "1.png", type: "image/png", size: 5 * MIB },
    { name: "2.jpg", type: "image/jpeg", size: 10 },
    { name: "3.gif", type: "image/gif", size: 10 },
    { name: "4.webp", type: "image/webp", size: 10 },
    { name: "5.png", type: "image/png", size: 10 },
  ]);
  assert.deepEqual(await attachments(page), ["1.png", "2.jpg", "3.gif", "4.webp"]);
  const said = await refusals(page);
  assert.equal(said.length, 3);
  assert.match(
    said[0] ?? "",
    /^drawing\.svg isn't an accepted type: image\/png, image\/jpeg, image\/gif, image\/webp, audio\/\*$/,
  );
  assert.match(said[1] ?? "", /^huge\.png is larger than 5\.2 MB$/);
  assert.match(said[2] ?? "", /^5\.png is past the limit of 4 files$/);

  await page.evaluate(`${field}.focus()`);
  await press(page, "Enter");
  assert.equal(
    await page.evaluate(
      `document.querySelector("sl-composer").shadowRoot.querySelector(".action").disabled`,
    ),
    true,
    "images alone aren't sendable",
  );
  await new Promise((resolve) => setTimeout(resolve, 200));
  assert.equal(posts(api, "/messages").length, 0, "nothing was sent");
  assert.equal((await attachments(page)).length, 4, "the images stay attached");
});

test("Edit says the message's images stay, offers no attachments, and posts the text alone; ending it gives the draft's attachments back", async (t) => {
  const { api, page } = await opened(t, [person("First question", A, B)]);
  const edit = `document.querySelector("sl-chat-thread").shadowRoot.querySelector('.action[aria-label="Edit this message"]')`;
  const note = `document.querySelector(".chat-editing-note").textContent`;
  const attachControl = `document.querySelector("sl-composer").shadowRoot.querySelector(".attach") !== null`;
  await until(page, `${edit} && !${edit}.disabled`);
  await attach(page, [{ name: "draft.png", url: A }]);
  await write(page, "A draft");

  await clickOn(page, edit);
  await until(page, `!document.querySelector(".chat-editing").hidden`);
  assert.equal(await page.evaluate(note), "Editing · its 2 images stay");
  await until(page, `!(${attachControl})`);
  assert.equal(await draft(page), "First question");
  assert.deepEqual(await attachments(page), [], "the draft's attachments aren't the edit's");

  await page.evaluate(`document.querySelector(".chat-editing-cancel").click()`);
  await until(page, attachControl);
  assert.equal(await draft(page), "A draft");
  assert.deepEqual(await attachments(page), ["draft.png"]);

  await clickOn(page, edit);
  await until(page, `!document.querySelector(".chat-editing").hidden`);
  await write(page, ", again");
  await press(page, "Enter");
  await waitFor(() => posts(api, "/edits").length === 1, "the edit's POST");
  assert.deepEqual(Object.keys(posts(api, "/edits")[0]?.body as object).sort(), ["entry", "text"]);
  await until(page, `document.querySelector(".chat-editing").hidden`);
  await until(page, attachControl);
  assert.deepEqual(await attachments(page), ["draft.png"]);
});

test("wide and tall images, captions with a 40-character alias, and four long file names scroll nothing sideways at 390px and 1280px", async (t) => {
  const long = "a-model-alias-that-runs-forty-characters";
  const [wide, tall] = [pngURL(4000, 300), pngURL(300, 4000)];
  for (const width of [390, 1280]) {
    const { page } = await opened(
      t,
      [person("Compare these", wide, tall), ...viewed(wide, tall)],
      { settings: { model: long, network: false } },
      { width, height: 844 },
      (api) => {
        api.models = [alias(long)];
      },
    );
    await attach(
      page,
      [1, 2, 3, 4].map((n) => ({ name: `${"a-long-file-name-".repeat(8)}${n}.png`, url: A })),
    );
    await until(
      page,
      `[...document.querySelector("sl-chat-thread").shadowRoot.querySelectorAll("figcaption")].filter((el) => el.textContent.includes(${JSON.stringify(long)})).length === 4`,
    );
    assert.deepEqual(
      await page.evaluate(`(async () => {
        const thread = document.querySelector("sl-chat-thread");
        const composer = document.querySelector("sl-composer");
        const images = [...thread.shadowRoot.querySelectorAll("img")];
        for (const el of thread.shadowRoot.querySelectorAll("details")) el.open = true;
        await Promise.all(images.map((image) => image.decode()));
        const within = (el, box) => el.left >= box.left && el.right <= box.right + 0.5;
        const frame = thread.shadowRoot.querySelector(".frame");
        return {
          page: document.documentElement.scrollWidth > innerWidth,
          thread: frame.scrollWidth > frame.clientWidth,
          inside: [...images, ...thread.shadowRoot.querySelectorAll("figcaption")].every((el) =>
            within(el.getBoundingClientRect(), frame.getBoundingClientRect())),
          chips: [...composer.shadowRoot.querySelectorAll(".attachment")].map((el) =>
            within(el.getBoundingClientRect(), composer.getBoundingClientRect())),
          aspects: images.map((el) => {
            const { width, height } = el.getBoundingClientRect();
            return width > 0 && Math.abs(width / height / (el.naturalWidth / el.naturalHeight) - 1) < 0.05;
          }),
        };
      })()`),
      {
        page: false,
        thread: false,
        inside: true,
        chips: [true, true, true, true],
        aspects: [true, true, true, true],
      },
      `at ${width}px`,
    );
  }
});
