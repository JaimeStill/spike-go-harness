// The chat view behind a fixture of the lab's API (support/api.ts): the session list, newest first,
// each row its first message on one line, its state, and its last activity; the thread's items,
// a streamed reply shown as Streaming until its committed items replace it, a discarded repeat
// removed and a cancelled reply Incomplete; the thread following new content only while the reader
// is at its end, or once they send; a reload in the middle of a reply showing its text so far from
// the read's cursor; a refused cursor answered by reading the sessions and the thread again and
// following from the reread's cursor, Reconnecting meanwhile; an unfinished session's Continue in
// place of approvals, with the composer disabled until it is continued; New session's first
// message starting a session; the Sessions button's count laid over it; at 390px the list a
// modal drawer, nothing scrolling sideways and the page never scrolling; and the status line a line
// tall whether it holds text or not.

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import { launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { Item, Summary } from "../../src/services/api.ts";
import { FixtureAPI } from "./support/api.ts";
import { click, mounted, press, reload } from "./support/app.ts";
import { serveBuild } from "./support/build.ts";
import type { Served } from "./support/build.ts";

let browser: Browser;

before(async () => {
  browser = await launch();
});
after(async () => {
  await browser?.close();
});

const id = (n: number) => `01a25b41-0000-7000-8000-${String(n).padStart(12, "0")}`;

const summary = (n: number, fields: Partial<Summary> = {}): Summary => ({
  id: id(n),
  title: `Session ${n}`,
  state: "done",
  activity: new Date(Date.UTC(2026, 11, 9, 9, n)).toISOString(),
  waiting: 0,
  ...fields,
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

interface Fixture {
  api: FixtureAPI;
  served: Served;
  page: Page;
}

async function open(
  t: { after(fn: () => Promise<void>): void },
  setup: (api: FixtureAPI) => void,
  options: { path?: string; width?: number; height?: number } = {},
): Promise<Fixture> {
  const api = new FixtureAPI();
  setup(api);
  const served = await serveBuild({ api: api.handler });
  const page = await browser.open("about:blank");
  t.after(async () => {
    await page.close();
    await served.stop();
  });
  const { width = 1280, height = 800 } = options;
  await page.cdp("Emulation.setEmulatedMedia", {
    features: [{ name: "prefers-reduced-motion", value: "reduce" }],
  });
  await page.cdp("Emulation.setDeviceMetricsOverride", {
    width,
    height,
    deviceScaleFactor: 1,
    mobile: false,
  });
  await page.goto(`${served.origin}${served.base}${options.path ?? ""}`);
  await mounted(page, "app-chat");
  await until(page, `customElements.get("sl-drawer") && customElements.get("sl-chat-thread")`);
  return { api, served, page };
}

const streamOpen = (fixture: Fixture) => waitFor(() => fixture.api.streams > 0, "the event stream");

async function waitFor(condition: () => boolean, what = "the condition"): Promise<void> {
  const deadline = Date.now() + 5000;
  while (!condition()) {
    if (Date.now() > deadline) throw new Error(`timed out waiting for ${what}`);
    await new Promise((resolve) => setTimeout(resolve, 20));
  }
}

/** The thread's items as the thread shows them: each message's role, its status when it has one,
 * and its text, in order. */
const shown = (page: Page): Promise<string[]> =>
  page.evaluate(`[...document.querySelector("sl-chat-thread").shadowRoot.querySelectorAll(".thread > li")]
    .map((li) => [".role", ".status", ".content"]
      .map((part) => li.querySelector(part)?.textContent.replace(/\\s+/g, " ").trim())
      .filter(Boolean)
      .join(" "))`);

const statusOf = (page: Page): Promise<string> =>
  page.evaluate(`document.querySelector(".chat-status").textContent`);

async function typeAndSend(page: Page, text: string): Promise<void> {
  await page.evaluate(
    `document.querySelector("sl-composer").shadowRoot.querySelector("textarea").focus()`,
  );
  await page.cdp("Input.insertText", { text });
  await press(page, "Enter");
}

test("the list shows the sessions newest first, each its first message on one line, its state, and its activity", async (t) => {
  const long = "A first message long enough to run past the list's width many times over, ".repeat(
    3,
  );
  const { page } = await open(t, (api) => {
    api.sessions = [
      summary(1, { title: long }),
      summary(3, { state: "unfinished" }),
      summary(2, { state: "running", model: "agent" }),
    ];
  });
  await until(page, `document.querySelectorAll(".session-row").length === 3`);
  const rows: { title: string; state: string; time: string; oneLine: boolean; cut: boolean }[] =
    await page.evaluate(`[...document.querySelectorAll(".session-row")].map((row) => {
      const title = row.querySelector(".session-title");
      const line = parseFloat(getComputedStyle(title).lineHeight);
      return {
        title: title.textContent,
        state: row.querySelector(".session-state").textContent,
        time: row.querySelector("time").dateTime,
        oneLine: title.getBoundingClientRect().height <= line + 1,
        cut: title.scrollWidth > title.clientWidth,
      };
    })`);
  assert.deepEqual(
    rows.map(({ title, state }) => [title, state]),
    [
      ["Session 3", "Unfinished"],
      ["Session 2", "Running"],
      [long, "Done"],
    ],
  );
  assert.equal(rows[2]?.time, summary(1).activity);
  assert.ok(
    rows.every(({ oneLine }) => oneLine),
    "every title is one line",
  );
  assert.ok(rows[2]?.cut, "the long title is cut to the line");
});

test("a streamed reply shows as Streaming, then its committed items replace it", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1, { state: "running", model: "agent" })];
      api.threads.set(id(1), [user(1, "Say hello")]);
    },
    { path: `?session=${id(1)}` },
  );
  const { api, page } = fixture;
  await streamOpen(fixture);
  await until(page, `document.querySelector(".chat-status").textContent === "Answering on agent"`);
  api.publish("lab.reply.streamed", id(1), { call: 1, index: 0, kind: "text", text: "Hel" });
  api.publish("lab.reply.streamed", id(1), { call: 1, index: 0, kind: "text", text: "lo" });
  await until(
    page,
    `document.querySelector("sl-chat-thread").shadowRoot.textContent.includes("Hello")`,
  );
  assert.deepEqual(await shown(page), ["User Say hello", "Assistant Streaming Hello"]);

  api.publish("lab.items.appended", id(1), { items: [assistant(1, "Hello.")], committed: 1 });
  api.update(summary(1));
  await until(
    page,
    `!document.querySelector("sl-chat-thread").shadowRoot.textContent.includes("Streaming")`,
  );
  assert.deepEqual(await shown(page), ["User Say hello", "Assistant Hello."]);
  assert.equal(await statusOf(page), "");
});

test("a discarded repeat is removed, and a cancelled reply shows as Incomplete", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1, { state: "running", model: "agent" })];
      api.threads.set(id(1), [user(1, "Go")]);
    },
    { path: `?session=${id(1)}` },
  );
  const { api, page } = fixture;
  await streamOpen(fixture);
  api.publish("lab.reply.streamed", id(1), { call: 1, index: 0, kind: "text", text: "Broken" });
  await until(
    page,
    `document.querySelector("sl-chat-thread").shadowRoot.textContent.includes("Broken")`,
  );
  api.publish("lab.reply.discarded", id(1), { call: 1 });
  api.update(summary(1, { state: "running", model: "agent", retrying: true }));
  await until(
    page,
    `!document.querySelector("sl-chat-thread").shadowRoot.textContent.includes("Broken")`,
  );
  assert.deepEqual(await shown(page), ["User Go"]);
  assert.equal(await statusOf(page), "Retrying on agent");

  api.publish("lab.reply.streamed", id(1), { call: 1, index: 0, kind: "text", text: "Half way" });
  api.publish("lab.reply.incomplete", id(1), { call: 1 });
  api.update(summary(1));
  await until(
    page,
    `document.querySelector("sl-chat-thread").shadowRoot.textContent.includes("Incomplete")`,
  );
  assert.deepEqual(await shown(page), ["User Go", "Assistant Incomplete Half way"]);
});

test("the thread follows new text only while the reader is at its end, and once they send", async (t) => {
  const items = Array.from({ length: 30 }, (_, n) => [
    user(n, `Question ${n}`),
    assistant(n, `Answer ${n}`),
  ]).flat();
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1, { state: "running", model: "agent" })];
      api.threads.set(id(1), items);
    },
    { path: `?session=${id(1)}` },
  );
  const { api, page } = fixture;
  await streamOpen(fixture);
  const frame = `document.querySelector("sl-chat-thread").shadowRoot.querySelector(".frame")`;
  const atEnd = `(() => { const f = ${frame}; return f.scrollHeight - f.clientHeight - f.scrollTop <= 2; })()`;
  await until(page, `${frame}.scrollHeight > ${frame}.clientHeight && ${atEnd}`);

  await page.evaluate(`${frame}.scrollTop = 0`);
  api.publish("lab.reply.streamed", id(1), {
    call: 1,
    index: 0,
    kind: "text",
    text: "More text\n\n".repeat(20),
  });
  await until(
    page,
    `document.querySelector("sl-chat-thread").shadowRoot.textContent.includes("More text")`,
  );
  assert.equal(
    await page.evaluate(`${frame}.scrollTop`),
    0,
    "the reader who scrolled up keeps their place",
  );

  await page.evaluate(`${frame}.scrollTop = ${frame}.scrollHeight`);
  api.publish("lab.reply.streamed", id(1), {
    call: 1,
    index: 0,
    kind: "text",
    text: "And more.\n\n".repeat(20),
  });
  await until(
    page,
    `document.querySelector("sl-chat-thread").shadowRoot.textContent.includes("And more.")`,
  );
  await until(page, atEnd);

  api.publish("lab.items.appended", id(1), { items: [assistant(99, "Done.")], committed: 1 });
  api.update(summary(1));
  await page.evaluate(`${frame}.scrollTop = 0`);
  await typeAndSend(page, "Follow-up");
  await waitFor(
    () => api.log.some(({ method, path }) => method === "POST" && path.endsWith("/messages")),
    "the message's POST",
  );
  assert.deepEqual(api.log.findLast(({ method }) => method === "POST")?.body, {
    text: "Follow-up",
    model: "agent",
    network: false,
  });
  api.publish("lab.items.appended", id(1), { items: [user(100, "Follow-up")] });
  await until(
    page,
    `document.querySelector("sl-chat-thread").shadowRoot.textContent.includes("Follow-up")`,
  );
  await until(page, atEnd);
});

test("a reload in the middle of a reply shows its text so far, from the read's cursor", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1, { state: "running", model: "agent" })];
      api.threads.set(id(1), [user(1, "Count")]);
    },
    { path: `?session=${id(1)}` },
  );
  const { api, page } = fixture;
  await streamOpen(fixture);
  api.readCursor = api.cursor;
  api.publish("lab.reply.streamed", id(1), { call: 1, index: 0, kind: "text", text: "One" });
  api.publish("lab.reply.streamed", id(1), { call: 1, index: 0, kind: "text", text: " two" });
  await until(
    page,
    `document.querySelector("sl-chat-thread").shadowRoot.textContent.includes("One two")`,
  );

  await reload(page);
  await mounted(page, "app-chat");
  await until(
    page,
    `document.querySelector("sl-chat-thread")?.shadowRoot?.textContent.includes("One two")`,
  );
  assert.deepEqual(await shown(page), ["User Count", "Assistant Streaming One two"]);
  const resumed = api.log.findLast(({ path }) => path === "events");
  assert.equal(resumed?.lastEventId, api.readCursor, "the stream resumed from the read's cursor");
});

test("a refused cursor rereads the sessions and the thread, and follows from the reread's cursor", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1)];
      api.threads.set(id(1), [user(1, "Before")]);
    },
    { path: `?session=${id(1)}` },
  );
  const { api, page } = fixture;
  await streamOpen(fixture);
  api.update(summary(1, { title: "Before" }));
  await until(page, `document.querySelector(".session-title").textContent === "Before"`);
  const old = api.cursor;
  await page.evaluate(`(() => {
    window.statuses = [];
    new MutationObserver(() => window.statuses.push(document.querySelector(".chat-status").textContent))
      .observe(document.querySelector(".chat-status"), { childList: true, characterData: true, subtree: true });
  })()`);
  const reads = api.log.length;

  api.sessions = [summary(1, { title: "After" }), summary(2, { title: "New since" })];
  api.threads.set(id(1), [user(1, "Before"), assistant(1, "After the restart")]);
  api.restart();
  await until(page, `document.querySelectorAll(".session-row").length === 2`, 10000);
  await until(
    page,
    `document.querySelector("sl-chat-thread").shadowRoot.textContent.includes("After the restart")`,
  );
  await waitFor(() => api.streams > 0, "the stream to reopen");

  const since = api.log
    .slice(reads)
    .map(
      ({ method, path, lastEventId, status }) =>
        `${method} ${path} ${lastEventId ?? "-"} ${status}`,
    );
  const refused = since.indexOf(`GET events ${old} 400`);
  assert.ok(refused >= 0, `the old cursor was sent and refused: ${since.join(", ")}`);
  assert.deepEqual(since.slice(refused + 1, refused + 4), [
    "GET sessions - 200",
    `GET sessions/${id(1)} - 200`,
    `GET events ${api.cursor} 200`,
  ]);
  assert.ok(
    (await page.evaluate("window.statuses")).includes("Reconnecting…"),
    "the status line said Reconnecting",
  );
  assert.equal(await statusOf(page), "");
});

test("an unfinished session shows Continue after its items, and the composer is disabled until it is continued", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1, { state: "unfinished" })];
      api.threads.set(id(1), [user(1, "Where was I?")]);
    },
    { path: `?session=${id(1)}` },
  );
  const { api, page } = fixture;
  await streamOpen(fixture);
  await until(page, `!document.querySelector(".chat-continue").hidden`);
  assert.equal(await page.evaluate(`document.querySelector(".chat-continue").slot`), "after");
  assert.equal(await page.evaluate(`document.querySelector("sl-composer").disabled`), true);
  assert.match(await statusOf(page), /^Unfinished/);

  await click(page, ".chat-continue-button");
  await waitFor(
    () =>
      api.log.some(
        ({ method, path }) => method === "POST" && path === `sessions/${id(1)}/continue`,
      ),
    "the continue POST",
  );
  api.update(summary(1, { state: "running", model: "agent" }));
  await until(page, `document.querySelector(".chat-continue").hidden`);
  assert.equal(await page.evaluate(`document.querySelector("sl-composer").disabled`), false);
  assert.equal(await statusOf(page), "Answering on agent");
});

test("New session's first message starts a session and sends to it", async (t) => {
  const fixture = await open(t, (api) => {
    api.sessions = [summary(1)];
  });
  const { api, page } = fixture;
  await streamOpen(fixture);
  await click(page, ".sessions-new");
  await typeAndSend(page, "A new start");
  await waitFor(() => api.log.some(({ path }) => path.endsWith("/messages")), "the message's POST");
  const posts = api.log
    .filter(({ method }) => method === "POST")
    .map(({ path, body }) => [path, body]);
  const created = api.sessions.find(({ id: sid }) => sid !== id(1))?.id;
  assert.deepEqual(posts, [
    ["sessions", undefined],
    [`sessions/${created}/messages`, { text: "A new start", model: "agent", network: false }],
  ]);
  await until(
    page,
    `new URLSearchParams(location.search).get("session") === ${JSON.stringify(created)}`,
  );
  await until(
    page,
    `document.querySelector(".session-row[aria-current=true]")?.dataset.id === ${JSON.stringify(created)}`,
  );
});

test("the Sessions button's count of sessions waiting is laid over it, taking no room", async (t) => {
  const fixture = await open(t, (api) => {
    api.sessions = [summary(1)];
  });
  const { api, page } = fixture;
  await streamOpen(fixture);
  const boxes = `[...document.querySelectorAll("body > header .header-actions > button")].map((b) => {
    const r = b.getBoundingClientRect();
    return [r.x, r.y, r.width, r.height];
  })`;
  const before = await page.evaluate(boxes);
  assert.equal(await page.evaluate(`document.querySelector(".sessions-count").hidden`), true);

  api.update(summary(1, { state: "waiting", waiting: 2 }));
  api.update(summary(2, { state: "waiting", waiting: 1 }));
  await until(
    page,
    `document.querySelector(".sessions-count").textContent === "2" && !document.querySelector(".sessions-count").hidden`,
  );
  assert.deepEqual(await page.evaluate(boxes), before, "the count moved no button");
  assert.equal(
    await page.evaluate(`document.querySelector("#sessions-button").getAttribute("aria-label")`),
    "Sessions, 2 waiting",
  );
  const over: boolean = await page.evaluate(`(() => {
    const b = document.querySelector("#sessions-button").getBoundingClientRect();
    const c = document.querySelector(".sessions-count").getBoundingClientRect();
    return c.left < b.right && c.right > b.left && c.top < b.bottom && c.bottom > b.top;
  })()`);
  assert.ok(over, "the count sits over the button");
});

test("at 1280px the list sits beside the thread; at 390px it is a modal drawer the Sessions button opens", async (t) => {
  const wide = await open(t, (api) => {
    api.sessions = [summary(1), summary(2)];
  });
  await until(wide.page, `document.querySelectorAll(".session-row").length === 2`);
  const beside: { docked: boolean; listRight: number; threadLeft: number } = await wide.page
    .evaluate(`(() => ({
    docked: document.querySelector("sl-drawer").matches(":state(docked)"),
    listRight: document.querySelector(".sessions-list").getBoundingClientRect().right,
    threadLeft: document.querySelector("sl-chat-thread").getBoundingClientRect().left,
  }))()`);
  assert.equal(beside.docked, true);
  assert.ok(beside.listRight <= beside.threadLeft, "the list sits beside the thread");

  const narrow = await open(
    t,
    (api) => {
      api.sessions = [summary(1), summary(2)];
    },
    { width: 390, height: 700 },
  );
  const { page } = narrow;
  await until(page, `document.querySelector("sl-drawer").matches(":state(drawer)")`);
  assert.equal(
    await page.evaluate(`document.querySelector(".sessions-list").getClientRects().length`),
    0,
    "the list takes no room while closed",
  );
  await click(page, "#sessions-button");
  await until(
    page,
    `document.querySelector("sl-drawer").shadowRoot.querySelector("dialog")?.matches(":modal")`,
  );
  await until(
    page,
    `document.querySelectorAll(".session-row").length === 2 && document.querySelector(".session-row").getClientRects().length > 0`,
  );
  await click(page, `.session-row[data-id="${id(1)}"]`);
  await until(page, `!document.querySelector("sl-drawer").open`);
  await until(
    page,
    `new URLSearchParams(location.search).get("session") === ${JSON.stringify(id(1))}`,
  );
});

test("at 390px nothing scrolls sideways and the page never scrolls; the list and the thread scroll in their own regions", async (t) => {
  const items = Array.from({ length: 30 }, (_, n) => [
    user(n, `A question with a long unbroken token ${"x".repeat(80)}`),
    assistant(n, `Answer ${n}`),
  ]).flat();
  const sessions = Array.from({ length: 40 }, (_, n) => summary(n + 1));
  for (const width of [390, 1280]) {
    const { page } = await open(
      t,
      (api) => {
        api.sessions = sessions;
        api.threads.set(id(1), items);
      },
      { path: `?session=${id(1)}`, width, height: 700 },
    );
    await until(
      page,
      `document.querySelector("sl-chat-thread").shadowRoot.querySelectorAll(".thread > li").length === 60`,
    );
    if (width === 390) {
      await click(page, "#sessions-button");
      await until(page, `document.querySelector(".session-row")?.getClientRects().length > 0`);
    }
    const layout: Record<string, number | boolean> = await page.evaluate(`(() => {
      const root = document.documentElement;
      const list = document.querySelector(".sessions-list");
      const frame = document.querySelector("sl-chat-thread").shadowRoot.querySelector(".frame");
      window.scrollTo(0, 1000);
      return {
        sideways: root.scrollWidth - root.clientWidth,
        pageScroll: window.scrollY,
        listScrolls: list.scrollHeight > list.clientHeight,
        threadScrolls: frame.scrollHeight > frame.clientHeight,
        threadSideways: frame.scrollWidth - frame.clientWidth,
      };
    })()`);
    assert.equal(layout.sideways, 0, `${width}px: nothing scrolls sideways`);
    assert.equal(layout.pageScroll, 0, `${width}px: the page doesn't scroll`);
    assert.equal(layout.listScrolls, true, `${width}px: the list scrolls in its region`);
    assert.equal(layout.threadScrolls, true, `${width}px: the thread scrolls in its region`);
    assert.equal(layout.threadSideways, 0, `${width}px: the thread doesn't scroll sideways`);
  }
});

test("the status line is a line tall whether it holds text or not", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1)];
      api.threads.set(id(1), [user(1, "Hi")]);
    },
    { path: `?session=${id(1)}` },
  );
  const { api, page } = fixture;
  await streamOpen(fixture);
  const measure = `(() => {
    const bar = document.querySelector(".chat-bar").getBoundingClientRect();
    const thread = document.querySelector("sl-chat-thread").getBoundingClientRect();
    return { bar: bar.height, threadBottom: thread.bottom, text: document.querySelector(".chat-status").textContent };
  })()`;
  const empty = await page.evaluate(measure);
  assert.equal(empty.text, "");
  assert.ok(empty.bar > 0, "the empty status bar holds its line");
  api.update(
    summary(1, {
      state: "running",
      model: "an-alias-long-enough-to-run-far-past-the-status-bar-at-any-viewport-".repeat(4),
    }),
  );
  await until(page, `document.querySelector(".chat-status").textContent.startsWith("Answering")`);
  const full = await page.evaluate(measure);
  assert.equal(full.bar, empty.bar, "the bar keeps its height");
  assert.equal(full.threadBottom, empty.threadBottom, "the thread above didn't move");
  assert.equal(
    await page.evaluate(`document.querySelectorAll('[role="status"]').length`),
    1,
    "the page has one polite live region",
  );
});

const field = `document.querySelector("sl-composer").shadowRoot.querySelector("textarea")`;

const posts = (api: FixtureAPI, suffix: string) =>
  api.log.filter(({ method, path }) => method === "POST" && path.endsWith(suffix));

async function focusField(page: Page): Promise<void> {
  await page.evaluate(`${field}.focus()`);
}

test(
  "Enter sends, Shift+Enter adds a newline, and Enter during an input method's composition sends nothing, while Enter after it ends does",
  { timeout: 30_000 },
  async (t) => {
    const fixture = await open(
      t,
      (api) => {
        api.sessions = [summary(1)];
      },
      { path: `?session=${id(1)}` },
    );
    const { api, page } = fixture;
    await streamOpen(fixture);
    await until(page, `document.querySelector(".chat-model-select").options.length === 2`);
    await focusField(page);
    await page.cdp("Input.insertText", { text: "Line one" });
    await press(page, "Shift+Enter");
    await page.cdp("Input.insertText", { text: "two " });
    assert.equal(await page.evaluate(`${field}.value`), "Line one\ntwo ");
    await page.evaluate(`(() => {
      window.composition = [];
      const f = ${field};
      for (const type of ["compositionstart", "compositionend"]) f.addEventListener(type, () => window.composition.push(type));
      f.addEventListener("keydown", (e) => { if (e.key === "Enter") window.composition.push("Enter " + e.isComposing); }, true);
    })()`);

    await page.cdp("Input.imeSetComposition", { text: "に", selectionStart: 1, selectionEnd: 1 });
    for (const type of ["rawKeyDown", "keyUp"]) {
      await page.cdp("Input.dispatchKeyEvent", {
        type,
        key: "Enter",
        code: "Enter",
        windowsVirtualKeyCode: 13,
      });
    }
    await new Promise((resolve) => setTimeout(resolve, 200));
    assert.equal(posts(api, "/messages").length, 0, "Enter during the composition sent nothing");
    await page.cdp("Input.insertText", { text: "に" });
    await new Promise((resolve) => setTimeout(resolve, 200));
    assert.deepEqual(await page.evaluate(`window.composition`), [
      "compositionstart",
      "Enter true",
      "compositionend",
    ]);
    assert.equal(await page.evaluate(`${field}.value`), "Line one\ntwo に");

    await press(page, "Enter");
    await waitFor(() => posts(api, "/messages").length === 1, "the message's POST");
    assert.deepEqual(posts(api, "/messages")[0]?.body, {
      text: "Line one\ntwo に",
      model: "agent",
      network: false,
    });
    assert.equal(await page.evaluate(`${field}.value`), "");
    assert.equal(
      await page.evaluate(`${field}.placeholder`),
      "↵ sends · ⇧↵ newline",
      "the placeholder names the keys",
    );
  },
);

test("a message sent while the answer runs waits in the strip above the composer, and leaves it once it joins", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1, { state: "running", model: "agent" })];
      api.threads.set(id(1), [user(1, "First")]);
    },
    { path: `?session=${id(1)}` },
  );
  const { api, page } = fixture;
  await streamOpen(fixture);
  await until(page, `document.querySelector("sl-composer").busy`);
  await typeAndSend(page, "Also this");
  await waitFor(() => posts(api, "/messages").length === 1, "the queued message's POST");
  assert.deepEqual(posts(api, "/messages")[0]?.body, {
    text: "Also this",
    model: "agent",
    network: false,
  });
  assert.equal(await page.evaluate(`${field}.value`), "", "the field cleared");

  api.update(summary(1, { state: "running", model: "agent", queued: ["Also this"] }));
  await until(page, `!document.querySelector(".chat-queued").hidden`);
  const strip: { texts: string[]; above: boolean } = await page.evaluate(`(() => ({
    texts: [...document.querySelectorAll(".chat-queued-item")].map((li) => li.textContent),
    above: document.querySelector(".chat-queued").getBoundingClientRect().bottom <=
      document.querySelector("sl-composer").getBoundingClientRect().top,
  }))()`);
  assert.deepEqual(strip, { texts: ["Also this"], above: true });

  api.publish("lab.items.appended", id(1), { items: [user(2, "Also this")] });
  api.update(summary(1, { state: "running", model: "agent" }));
  await until(page, `document.querySelector(".chat-queued").hidden`);
  assert.deepEqual(await shown(page), ["User First", "User Also this"]);
});

test("while the answer runs, Stop replaces Send, and Stop and Escape each stop it", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1)];
    },
    { path: `?session=${id(1)}` },
  );
  const { api, page } = fixture;
  await streamOpen(fixture);
  const control = `document.querySelector("sl-composer").shadowRoot.querySelector("button")`;
  const visible = `[...${control}.children].find((s) => s.getAttribute("aria-hidden") !== "true").textContent`;
  assert.equal(await page.evaluate(visible), "Send");
  await focusField(page);
  await press(page, "Escape");
  await new Promise((resolve) => setTimeout(resolve, 100));
  assert.equal(posts(api, "/stop").length, 0, "Escape stops nothing while no answer runs");

  api.update(summary(1, { state: "running", model: "agent" }));
  await until(page, `document.querySelector("sl-composer").busy`);
  assert.equal(await page.evaluate(visible), "Stop");
  await page.evaluate(`${control}.click()`);
  await waitFor(() => posts(api, "/stop").length === 1, "Stop's POST");
  assert.equal(posts(api, "/stop")[0]?.path, `sessions/${id(1)}/stop`);

  await focusField(page);
  await press(page, "Escape");
  await waitFor(() => posts(api, "/stop").length === 2, "Escape's POST from the field");
  await page.evaluate(`document.activeElement?.blur(); document.body.focus()`);
  await press(page, "Escape");
  await waitFor(() => posts(api, "/stop").length === 3, "Escape's POST from the page");
});

test("Escape closes the drawer or a dialog and stops nothing while one is open", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1, { state: "running", model: "agent" })];
    },
    { path: `?session=${id(1)}`, width: 390, height: 700 },
  );
  const { api, page } = fixture;
  await streamOpen(fixture);
  await until(page, `document.querySelector("sl-composer").busy`);
  await click(page, "#sessions-button");
  const drawerModal = `document.querySelector("sl-drawer").shadowRoot.querySelector("dialog")?.matches(":modal")`;
  await until(page, drawerModal);
  await until(page, `document.querySelector(".session-row")?.getClientRects().length > 0`);
  await page.evaluate(`document.querySelector(".session-row").focus()`);
  await press(page, "Escape");
  await until(page, `!document.querySelector("sl-drawer").open`);

  await press(page, "?");
  await until(page, `document.querySelector("#help").open`);
  await press(page, "Escape");
  await until(page, `!document.querySelector("#help").open`);
  await new Promise((resolve) => setTimeout(resolve, 200));
  assert.equal(posts(api, "/stop").length, 0, "Escape stopped nothing while a dialog was open");

  await press(page, "Escape");
  await waitFor(() => posts(api, "/stop").length === 1, "Escape's POST once no dialog is open");
});

test("a refused send and a failed answer each show their problem in the alert above the composer, and the text goes back", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1)];
    },
    { path: `?session=${id(1)}` },
  );
  const { api, page } = fixture;
  await streamOpen(fixture);
  api.refuse = { status: 409, detail: "The session waits on a person's decisions." };
  await typeAndSend(page, "Keep me");
  await until(page, `document.querySelector(".chat-problem").textContent !== ""`);
  const alert = `(() => {
    const p = document.querySelector(".chat-problem");
    return { role: p.getAttribute("role"), text: p.textContent,
      above: p.getBoundingClientRect().bottom <= document.querySelector("sl-composer").getBoundingClientRect().top };
  })()`;
  assert.deepEqual(await page.evaluate(alert), {
    role: "alert",
    text: "The session waits on a person's decisions.",
    above: true,
  });
  await until(page, `${field}.value === "Keep me"`);

  const failed = await open(
    t,
    (api) => {
      api.sessions = [
        summary(2, { failure: "the model is down", unsent: ["Waited", "Then this"] }),
      ];
    },
    { path: `?session=${id(2)}` },
  );
  await until(
    failed.page,
    `document.querySelector(".chat-problem").textContent.includes("model is down")`,
  );
  assert.equal((await failed.page.evaluate(alert)).text, "The answer failed: the model is down");
  await until(failed.page, `${field}.value === "Waited\\n\\nThen this"`);
  assert.equal(await statusOf(failed.page), "Failed");
});

test("Model and the network toggle sit at the toolbar's end, disabled while the answer runs; the toggle is off after a reload and in a new session, and the status line marks network on", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1)];
    },
    { path: `?session=${id(1)}` },
  );
  const { api, page } = fixture;
  await streamOpen(fixture);
  const controls = `(() => {
    const select = document.querySelector(".chat-model-select");
    const toggle = document.querySelector(".chat-network");
    return {
      options: [...select.options].map((o) => o.value),
      label: select.labels[0]?.firstChild.textContent.trim(),
      model: select.value,
      selectDisabled: select.disabled,
      pressed: toggle.getAttribute("aria-pressed"),
      name: toggle.getAttribute("aria-label"),
      toggleDisabled: toggle.disabled,
      atEnd: toggle.closest(".chat-toolbar-end") !== null && select.closest(".chat-toolbar-end") !== null,
    };
  })()`;
  await until(page, `document.querySelector(".chat-model-select").options.length === 2`);
  assert.deepEqual(await page.evaluate(controls), {
    options: ["agent", "frontier"],
    label: "Model",
    model: "agent",
    selectDisabled: false,
    pressed: "false",
    name: "Network",
    toggleDisabled: false,
    atEnd: true,
  });
  await click(page, ".chat-network");
  await until(
    page,
    `document.querySelector(".chat-network").getAttribute("aria-pressed") === "true"`,
  );
  await page.evaluate(`(() => {
    const select = document.querySelector(".chat-model-select");
    select.value = "frontier";
    select.dispatchEvent(new Event("change", { bubbles: true }));
  })()`);
  await typeAndSend(page, "Look it up");
  await waitFor(() => posts(api, "/messages").length === 1, "the message's POST");
  assert.deepEqual(posts(api, "/messages")[0]?.body, {
    text: "Look it up",
    model: "frontier",
    network: true,
  });

  api.update(summary(1, { state: "running", model: "frontier", network: true }));
  await until(
    page,
    `document.querySelector(".chat-status").textContent === "Answering on frontier · network on"`,
  );
  const running = await page.evaluate(controls);
  assert.equal(running.selectDisabled, true, "Model is disabled while the answer runs");
  assert.equal(running.toggleDisabled, true, "the toggle is disabled while the answer runs");

  await reload(page);
  await mounted(page, "app-chat");
  await until(page, `document.querySelector(".chat-model-select")?.options.length === 2`);
  assert.equal(
    (await page.evaluate(controls)).pressed,
    "false",
    "the toggle is off after a reload",
  );

  api.update(summary(1));
  await until(page, `!document.querySelector(".chat-network").disabled`);
  await click(page, ".chat-network");
  await until(
    page,
    `document.querySelector(".chat-network").getAttribute("aria-pressed") === "true"`,
  );
  await click(page, ".sessions-new");
  await until(
    page,
    `document.querySelector(".chat-network").getAttribute("aria-pressed") === "false"`,
  );
});

test("at 390px the header and the toolbar each fit one row, the Sessions button its glyph alone, and nothing scrolls sideways", async (t) => {
  for (const width of [390, 1280]) {
    const { page } = await open(
      t,
      (api) => {
        api.sessions = [summary(1, { state: "waiting", waiting: 1 })];
      },
      { path: `?session=${id(1)}`, width, height: 700 },
    );
    await until(page, `document.querySelector(".chat-model-select").options.length === 2`);
    await until(page, `document.querySelectorAll(".session-row").length === 1`);
    const layout: {
      header: number[][];
      toolbar: number[][];
      end: number;
      available: number;
      sideways: number;
      label: boolean;
      name: string;
      placeholderLines: number;
    } = await page.evaluate(`(() => {
      const mid = (el) => { const r = el.getBoundingClientRect(); return [Math.round(r.top), Math.round(r.bottom)]; };
      const header = document.querySelector("body > header");
      const toolbar = document.querySelector(".chat-toolbar");
      return {
        header: [header.querySelector("h1"), ...header.querySelectorAll(".header-actions > button")].map(mid),
        toolbar: [toolbar.querySelector(".chat-model-select"), toolbar.querySelector(".chat-network")].map(mid),
        end: toolbar.querySelector(".chat-toolbar-end").getBoundingClientRect().width,
        available: toolbar.getBoundingClientRect().width,
        sideways: document.documentElement.scrollWidth - document.documentElement.clientWidth,
        label: document.querySelector(".sessions-label").getClientRects().length > 0,
        name: document.querySelector("#sessions-button").getAttribute("aria-label"),
        placeholderLines: (() => {
          const f = document.querySelector("sl-composer").shadowRoot.querySelector("textarea");
          const empty = f.scrollHeight;
          f.value = "x";
          const one = f.scrollHeight;
          f.value = "";
          return empty / one;
        })(),
      };
    })()`);
    const oneRow = (boxes: number[][]) =>
      boxes.every(([top = 0, bottom = 0]) =>
        boxes.every(([otherTop = 0, otherBottom = 0]) => top < otherBottom && bottom > otherTop),
      );
    assert.ok(
      oneRow(layout.header),
      `${width}px: the header is one row: ${layout.header.join(", ")}`,
    );
    assert.ok(
      oneRow(layout.toolbar),
      `${width}px: the toolbar is one row: ${layout.toolbar.join(", ")}`,
    );
    assert.equal(layout.sideways, 0, `${width}px: nothing scrolls sideways`);
    assert.equal(layout.name, "Sessions, 1 waiting");
    assert.equal(layout.placeholderLines, 1, `${width}px: the placeholder fits one line`);
    if (width === 390) {
      assert.ok(
        layout.end <= 300,
        `the toolbar's controls take ${layout.end}px of ${layout.available}px`,
      );
      assert.equal(layout.label, false, "at 390px the Sessions button is its glyph alone");
    } else assert.equal(layout.label, true, "at 1280px the Sessions button reads Sessions");
  }
});

test("the Model select keeps its width whatever option is chosen", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1)];
      api.models = ["agent", "frontier", "an-alias-far-longer-than-the-others"];
    },
    { path: `?session=${id(1)}` },
  );
  const { page } = fixture;
  await until(page, `document.querySelector(".chat-model-select").options.length === 3`);
  const widths: number[] = await page.evaluate(`(() => {
    const select = document.querySelector(".chat-model-select");
    const toggle = document.querySelector(".chat-network");
    return [...select.options].map((o) => {
      select.value = o.value;
      return select.getBoundingClientRect().width;
    }).concat((() => {
      select.lastElementChild.remove();
      return select.getBoundingClientRect().width;
    })(), ["true", "false"].map((p) => {
      toggle.setAttribute("aria-pressed", p);
      return toggle.getBoundingClientRect().width;
    }));
  })()`);
  const [a, b, c, shorter, on, off] = widths;
  assert.ok(
    a === b && b === c && c === shorter,
    `the select's widths ${widths.slice(0, 4).join(", ")} are one, whatever its options`,
  );
  assert.equal(on, off, "the toggle keeps its width On and Off");
});
