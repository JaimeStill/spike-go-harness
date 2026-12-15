// The thread's item actions behind a fixture of the lab's API (support/api.ts): each stored message
// offers Fork, a person's Edit too, as the pencil-16 and repo-forked-16 glyphs alone, with no hint,
// whatever the URL's query, and a streaming reply offers neither; Edit is disabled while the answer
// runs, waits, or is unfinished; Edit fills the composer under the editing strip, which shifts the
// thread no more than the queued strip does, and Cancel or Escape give back the text the composer
// held; Send while editing posts the edit, and the thread shows the new branch once the stream
// moves it, and an edit the service refuses shows its message and stays as typed; Fork posts the
// fork and opens it, its actions glyphs too; an update that moves the open session's last entry
// with no append reads its thread again, and one after an append doesn't; and no key reaches an
// item.

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import pencil from "@standards-lab/web-icons/octicon/pencil-16";
import repoForked from "@standards-lab/web-icons/octicon/repo-forked-16";
import { launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { Item } from "../../src/services/api.ts";
import type { FixtureAPI } from "./support/api.ts";
import { clickOn, press } from "./support/app.ts";
import { id, openChat, summary, waitFor } from "./support/chat.ts";
import type { Fixture, Place } from "./support/chat.ts";

let browser: Browser;

before(async () => {
  browser = await launch();
});
after(async () => {
  await browser?.close();
});

const user = (n: number, text: string): Item => ({
  type: "message",
  id: `entry-u${n}`,
  role: "user",
  content: [{ type: "input_text", text }],
});

const assistant = (n: number, text: string): Item => ({
  type: "message",
  id: `entry-a${n}`,
  role: "assistant",
  status: "completed",
  content: [{ type: "output_text", text }],
});

const call = (n: number): Item => ({
  type: "function_call",
  id: `entry-c${n}`,
  call_id: `call-${n}`,
  name: "bash",
  arguments: "ls",
});

const THREAD = [user(1, "First question"), assistant(1, "First answer"), call(1)];

const open = (
  t: { after(fn: () => Promise<void>): void },
  setup: (api: FixtureAPI) => void,
  place?: Place,
): Promise<Fixture> => openChat(browser, t, setup, place);

const opened = (
  t: { after(fn: () => Promise<void>): void },
  fields: Parameters<typeof summary>[1] = {},
  query = "",
): Promise<Fixture> =>
  open(
    t,
    (api) => {
      api.sessions = [summary(1, { last: "entry-c1", ...fields })];
      api.threads.set(id(1), THREAD);
    },
    { path: `?session=${id(1)}${query}` },
  );

const streamOpen = (fixture: Fixture) => waitFor(() => fixture.api.streams > 0, "the event stream");

const THREAD_ROOT = `document.querySelector("sl-chat-thread").shadowRoot`;

const field = `document.querySelector("sl-composer").shadowRoot.querySelector("textarea")`;

const composerValue = (page: Page): Promise<string> =>
  page.evaluate(`document.querySelector("sl-composer").value`);

const posts = (api: FixtureAPI, suffix: string) =>
  api.log.filter(({ method, path }) => method === "POST" && path.endsWith(suffix));

const reads = (api: FixtureAPI) =>
  api.log.filter(({ method, path }) => method === "GET" && path === `sessions/${id(1)}`);

interface Shown {
  role: string;
  actions: { text: string; name: string; disabled: boolean; icon: string | null }[];
}

const shownActions = (page: Page): Promise<Shown[]> =>
  page.evaluate(`[...${THREAD_ROOT}.querySelectorAll(".thread > li")].map((li) => ({
    role: li.querySelector(".role")?.textContent.trim() ?? "",
    actions: [...li.querySelectorAll(".action")].map((button) => ({
      text: button.textContent.trim(),
      name: button.getAttribute("aria-label"),
      disabled: button.disabled,
      icon: button.querySelector("svg")?.outerHTML ?? null,
    })),
  }))`);

const action = (entry: string, name: string): string =>
  `[...${THREAD_ROOT}.querySelectorAll(".thread > li")]
    .find((li) => li.querySelector(".role")?.textContent.trim() &&
      li.textContent.includes(${JSON.stringify(entry)}))
    .querySelector('.action[aria-label=${JSON.stringify(name)}]')`;

const editFirst = action("First question", "Edit this message");
const forkFirst = action("First question", "Fork from this message");

const svg = async (page: Page, markup: string): Promise<string> =>
  page.evaluate(`(() => {
    const template = document.createElement("template");
    template.innerHTML = ${JSON.stringify(markup)};
    return template.content.firstElementChild.outerHTML;
  })()`);

const loaded = (page: Page) =>
  until(page, `${THREAD_ROOT}?.querySelectorAll(".thread .action").length === 3`);

async function typeInto(page: Page, text: string): Promise<void> {
  await page.evaluate(`${field}.focus()`);
  await page.cdp("Input.insertText", { text });
}

test("a person's message offers Edit, pencil-16, and Fork, repo-forked-16, the model's Fork, each its glyph alone, named by its accessible name, with no hint; a call offers nothing, and a streaming reply neither", async (t) => {
  const fixture = await opened(t);
  const { api, page } = fixture;
  await streamOpen(fixture);
  await loaded(page);
  api.publish("lab.reply.streamed", id(1), { call: 2, index: 0, kind: "text", text: "Stream" });
  await until(page, `${THREAD_ROOT}.textContent.includes("Stream")`);
  const [edit, fork] = [await svg(page, pencil), await svg(page, repoForked)];
  const glyphs = { text: "", disabled: false };
  assert.deepEqual(await shownActions(page), [
    {
      role: "User",
      actions: [
        { name: "Edit this message", icon: edit, ...glyphs },
        { name: "Fork from this message", icon: fork, ...glyphs },
      ],
    },
    { role: "Assistant", actions: [{ name: "Fork from this message", icon: fork, ...glyphs }] },
    { role: "", actions: [] },
    { role: "Assistant", actions: [] },
  ]);
  const hints: number = await page.evaluate(
    `${THREAD_ROOT}.querySelectorAll("[popover], [interestfor], [title]").length`,
  );
  assert.equal(hints, 0, "no action has a hint");
});

test("?actions=words switches nothing: the actions stay glyphs alone", async (t) => {
  const { page } = await opened(t, {}, "&actions=words");
  await loaded(page);
  assert.ok(
    (await shownActions(page)).every(({ actions }) =>
      actions.every((a) => a.icon !== null && a.text === ""),
    ),
    "every action is its glyph alone",
  );
});

test("Edit is disabled while the answer runs, waits, or is unfinished, and Fork stays enabled", async (t) => {
  const fixture = await opened(t, { state: "running" });
  const { api, page } = fixture;
  await streamOpen(fixture);
  await loaded(page);
  for (const state of ["running", "waiting", "unfinished", "done"] as const) {
    api.update(summary(1, { state, last: "entry-c1" }));
    await until(page, `${editFirst}.disabled === ${state !== "done"}`);
    assert.equal(await page.evaluate(`${forkFirst}.disabled`), false, `Fork while ${state}`);
  }
});

test("Edit fills the composer under the editing strip; Cancel, and Escape, give back the text it held", async (t) => {
  const fixture = await opened(t);
  const { page } = fixture;
  await loaded(page);
  await typeInto(page, "A draft");

  await clickOn(page, editFirst);
  await until(page, `!document.querySelector(".chat-editing").hidden`);
  const strip: { note: string; cancel: string; above: boolean; label: string } =
    await page.evaluate(`(() => {
      const strip = document.querySelector(".chat-editing");
      return {
        note: strip.querySelector(".chat-editing-note").textContent,
        cancel: strip.querySelector("button").textContent,
        above: strip.getBoundingClientRect().bottom <=
          document.querySelector("sl-composer").getBoundingClientRect().top,
        label: strip.getAttribute("aria-label"),
      };
    })()`);
  assert.deepEqual(strip, {
    note: "Editing a message",
    cancel: "Cancel",
    above: true,
    label: "Editing a message",
  });
  assert.equal(await composerValue(page), "First question");

  await clickOn(page, `document.querySelector(".chat-editing-cancel")`);
  await until(page, `document.querySelector(".chat-editing").hidden`);
  assert.equal(await composerValue(page), "A draft");

  await clickOn(page, editFirst);
  await until(page, `!document.querySelector(".chat-editing").hidden`);
  await page.evaluate(`${field}.focus()`);
  await press(page, "Escape");
  await until(page, `document.querySelector(".chat-editing").hidden`);
  assert.equal(await composerValue(page), "A draft", "Escape in the field");

  await clickOn(page, editFirst);
  await until(page, `!document.querySelector(".chat-editing").hidden`);
  await page.evaluate(`document.activeElement.blur()`);
  await press(page, "Escape");
  await until(page, `document.querySelector(".chat-editing").hidden`);
  assert.equal(await composerValue(page), "A draft", "Escape outside the field");
});

test("the editing strip shifts the thread no more than the queued strip does, and its note keeps to one line", async (t) => {
  for (const width of [390, 1280]) {
    const fixture = await open(
      t,
      (api) => {
        api.sessions = [summary(1, { last: "entry-c1" })];
        api.threads.set(id(1), THREAD);
      },
      { path: `?session=${id(1)}`, width },
    );
    const { api, page } = fixture;
    await streamOpen(fixture);
    await loaded(page);
    const height = (): Promise<number> =>
      page.evaluate(`document.querySelector("sl-chat-thread").getBoundingClientRect().height`);
    const base = await height();
    await clickOn(page, editFirst);
    await until(page, `!document.querySelector(".chat-editing").hidden`);
    const editing = base - (await height());
    const note: { lines: number; sideways: boolean } = await page.evaluate(`(() => {
      const note = document.querySelector(".chat-editing-note");
      return {
        lines: Math.round(note.getBoundingClientRect().height /
          parseFloat(getComputedStyle(note).lineHeight)),
        sideways: document.documentElement.scrollWidth > document.documentElement.clientWidth,
      };
    })()`);
    await clickOn(page, `document.querySelector(".chat-editing-cancel")`);
    await until(page, `document.querySelector(".chat-editing").hidden`);
    api.update(summary(1, { state: "running", last: "entry-c1", queued: [{ text: "Also this" }] }));
    await until(page, `!document.querySelector(".chat-queued").hidden`);
    const queued = base - (await height());
    assert.ok(editing > 0, `at ${width}px the strip takes room while shown`);
    assert.ok(editing <= queued, `at ${width}px: editing ${editing}px, queued ${queued}px`);
    assert.deepEqual(note, { lines: 1, sideways: false }, `at ${width}px`);
  }
});

test("Send while editing posts the edit with its entry and text, gives back the earlier text, and the thread shows the new branch once the stream moves it", async (t) => {
  const fixture = await opened(t);
  const { api, page } = fixture;
  await streamOpen(fixture);
  await loaded(page);
  await typeInto(page, "A draft");
  await clickOn(page, editFirst);
  await until(page, `!document.querySelector(".chat-editing").hidden`);
  await page.evaluate(`${field}.select()`);
  await typeInto(page, "Second question");
  await press(page, "Enter");
  await waitFor(() => posts(api, "/edits").length === 1, "the edit's POST");
  assert.deepEqual(posts(api, "/edits")[0]?.body, {
    entry: "entry-u1",
    text: "Second question",
  });
  assert.equal(posts(api, "/messages").length, 0, "no message is sent");
  await until(page, `document.querySelector(".chat-editing").hidden`);
  assert.equal(await composerValue(page), "A draft");

  api.threads.set(id(1), []);
  api.update(summary(1, { state: "running" }));
  api.threads.set(id(1), [user(2, "Second question")]);
  api.publish("lab.items.appended", id(1), { items: [user(2, "Second question")] });
  api.update(summary(1, { state: "running", last: "entry-u2" }));
  await until(
    page,
    `${THREAD_ROOT}.textContent.includes("Second question") &&
      !${THREAD_ROOT}.textContent.includes("First")`,
  );
});

test("an edit the service refuses shows its message, and the edit stays open with its text as typed", async (t) => {
  const fixture = await opened(t);
  const { api, page } = fixture;
  await streamOpen(fixture);
  await loaded(page);
  await typeInto(page, "A draft");
  const detail =
    "chat: the message can't be edited, since files it holds are missing: image 1, clip 2";
  api.refuseEdit = { status: 409, detail };
  await clickOn(page, editFirst);
  await until(page, `!document.querySelector(".chat-editing").hidden`);
  await page.evaluate(`${field}.select()`);
  const typed = "Second question,\n  as it was typed ";
  await typeInto(page, typed);
  await press(page, "Enter");
  await until(
    page,
    `document.querySelector(".chat-problem").textContent === ${JSON.stringify(detail)}`,
  );
  assert.equal(await composerValue(page), typed);
  assert.equal(await page.evaluate(`document.querySelector(".chat-editing").hidden`), false);
  assert.ok((await page.evaluate(`${THREAD_ROOT}.textContent`)).includes("First question"));

  api.refuseEdit = undefined;
  await press(page, "Enter");
  await until(page, `document.querySelector(".chat-editing").hidden`);
  assert.deepEqual(posts(api, "/edits")[1]?.body, { entry: "entry-u1", text: typed });
  assert.equal(await composerValue(page), "A draft");
});

test("Fork posts the item's entry and opens the new session, its actions glyphs, while the source's answer runs", async (t) => {
  const fixture = await opened(t, { state: "running" });
  const { api, page } = fixture;
  await streamOpen(fixture);
  await loaded(page);
  await clickOn(page, action("First answer", "Fork from this message"));
  await waitFor(() => posts(api, "/forks").length === 1, "the fork's POST");
  assert.deepEqual(posts(api, "/forks")[0]?.body, { entry: "entry-a1" });
  const fork = api.sessions.find((s) => s.origin?.session === id(1));
  assert.ok(fork, "the fixture made the fork");
  await until(
    page,
    `new URLSearchParams(location.search).get("session") === ${JSON.stringify(fork.id)}`,
  );
  await until(page, `${THREAD_ROOT}.querySelectorAll(".thread > li").length === 2`);
  assert.ok(
    (await shownActions(page)).every(({ actions }) => actions.every((a) => a.icon !== null)),
    "the fork's actions are glyphs",
  );
});

test("an update that moves the open session's last entry with no append reads its thread again; one after an append doesn't", async (t) => {
  const fixture = await opened(t);
  const { api, page } = fixture;
  await streamOpen(fixture);
  await loaded(page);
  const before = reads(api).length;

  api.threads.set(id(1), [...THREAD, user(2, "More")]);
  api.publish("lab.items.appended", id(1), { items: [user(2, "More")] });
  api.update(summary(1, { last: "entry-u2" }));
  await until(page, `${THREAD_ROOT}.textContent.includes("More")`);
  api.update(summary(1, { last: "entry-u2" }));
  await new Promise((resolve) => setTimeout(resolve, 200));
  assert.equal(reads(api).length, before, "an append's update reads nothing");

  api.threads.set(id(1), [user(1, "First question"), assistant(3, "Another branch")]);
  api.update(summary(1, { last: "entry-a3", branches: 2 }));
  await waitFor(() => reads(api).length === before + 1, "the thread's read");
  await until(
    page,
    `${THREAD_ROOT}.textContent.includes("Another branch") &&
      !${THREAD_ROOT}.textContent.includes("More")`,
  );
});

test("no key reaches an item: no action carries a key, and E or F does nothing", async (t) => {
  const fixture = await opened(t);
  const { api, page } = fixture;
  await streamOpen(fixture);
  await loaded(page);
  const keyed: number = await page.evaluate(
    `${THREAD_ROOT}.querySelectorAll(".action[aria-keyshortcuts], .action[data-keys], .action[accesskey]").length`,
  );
  assert.equal(keyed, 0);
  await page.evaluate(`document.activeElement.blur()`);
  for (const key of ["e", "f"]) {
    await page.cdp("Input.dispatchKeyEvent", { type: "keyDown", key, text: key });
    await page.cdp("Input.dispatchKeyEvent", { type: "keyUp", key });
  }
  await new Promise((resolve) => setTimeout(resolve, 200));
  assert.equal(posts(api, "/forks").length, 0);
  assert.equal(await page.evaluate(`document.querySelector(".chat-editing").hidden`), true);
});
