// The chat view behind a fixture of the lab's API (support/api.ts): the session list, newest first,
// each row its first message on one line, its state, and its last activity; the thread's items, a
// streamed reply shown as Streaming until its committed items replace it, a discarded repeat
// removed and a cancelled reply Incomplete; the thread following new content only while the reader
// is at its end, or once they send; a reload in the middle of a reply showing its text so far from
// the read's cursor; a refused cursor answered by reading the sessions and the thread again and
// following from the reread's cursor, Reconnecting meanwhile; a failed read of the unsent messages
// shown and tried again on the session's next update or when it is opened again; an unfinished
// session's Continue in place of approvals, with the composer disabled until it is continued; New
// session's first message starting a session; the Sessions button's count laid over it; at 390px
// the list a modal drawer, which T opens as the Sessions button does, and at 1280px, the list
// docked, T focusing the open session's row, T typing in the composer's field and doing nothing
// over a dialog; nothing scrolling sideways and the page never scrolling; the status line a line
// tall whether it holds text or not; the composer's field keeping its height from empty to typing;
// and the session's settings: read-only indicators in the toolbar, status with no tab stop and no
// role, read as one line, the network On in the warning color, a long alias cut, and at the
// toolbar's end the Session settings button, its menu glyph and key at every width, kept in its
// place whatever the indicators hold, which opens a dialog that stores a change at once, switching
// with the session, locked while its answer runs or waits, opening on its heading then, rolled back
// when refused, and kept across a reload, the indicators following each change.

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import threeBars from "@standards-lab/web-icons/octicon/three-bars-16";
import { launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { Item } from "../../src/services/api.ts";
import { alias } from "./support/api.ts";
import type { FixtureAPI } from "./support/api.ts";
import { click, mounted, press, reload } from "./support/app.ts";
import {
  SETTINGS_BUTTON,
  closeSettings,
  id,
  openChat,
  indicated,
  indicators,
  openSettings,
  summary,
  waitFor,
} from "./support/chat.ts";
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

const open = (
  t: { after(fn: () => Promise<void>): void },
  setup: (api: FixtureAPI) => void,
  place?: Place,
): Promise<Fixture> => openChat(browser, t, setup, place);

const streamOpen = (fixture: Fixture) => waitFor(() => fixture.api.streams > 0, "the event stream");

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
      summary(2, { state: "running" }),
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

test("the accent is the palette's cyan, and the open session's row is marked by the accent's tint, not a border", async (t) => {
  const { page } = await open(
    t,
    (api) => {
      api.sessions = [summary(2), summary(1)];
    },
    { path: `?session=${id(1)}` },
  );
  await until(page, `document.querySelector(".session-row[aria-current=true]") !== null`);
  const look: {
    accent: string;
    cyan: string;
    current: { background: string; shadow: string; borders: number[]; weight: string };
    other: { background: string };
  } = await page.evaluate(`(() => {
    const root = getComputedStyle(document.documentElement);
    const style = (row) => {
      const s = getComputedStyle(row);
      return {
        background: s.backgroundColor,
        shadow: s.boxShadow,
        borders: [s.borderTopWidth, s.borderRightWidth, s.borderBottomWidth, s.borderLeftWidth].map(parseFloat),
        weight: s.fontWeight,
      };
    };
    return {
      accent: root.getPropertyValue("--color-accent").trim(),
      cyan: root.getPropertyValue("--cyan").trim(),
      current: style(document.querySelector(".session-row[aria-current=true]")),
      other: style(document.querySelector(".session-row:not([aria-current])")),
    };
  })()`);
  assert.equal(look.accent, look.cyan, "the accent hook is the palette's cyan");
  assert.equal(look.current.shadow, "none", "no inset line marks the open row");
  assert.deepEqual(look.current.borders, [0, 0, 0, 0], "no border marks the open row");
  assert.notEqual(look.current.background, look.other.background, "the open row is tinted");
  assert.equal(look.current.weight, "600");
});

test("a streamed reply shows as Streaming, then its committed items replace it", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1, { state: "running" })];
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
      api.sessions = [summary(1, { state: "running" })];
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
  api.update(summary(1, { state: "running", retrying: true }));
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
      api.sessions = [summary(1, { state: "running" })];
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
      api.sessions = [summary(1, { state: "running" })];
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
  api.update(summary(1, { state: "running" }));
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
    [`sessions/${created}/messages`, { text: "A new start" }],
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
      settings: {
        model: "an-alias-long-enough-to-run-far-past-the-status-bar-at-any-viewport-".repeat(4),
        network: false,
      },
    }),
  );
  await until(page, `document.querySelector(".chat-status").textContent.startsWith("Answering")`);
  const full = await page.evaluate(measure);
  assert.equal(full.bar, empty.bar, "the bar keeps its height");
  assert.equal(full.threadBottom, empty.threadBottom, "the thread above didn't move");
  assert.equal(
    await page.evaluate(
      `[...document.querySelectorAll('[role="status"]')].filter((el) => el.checkVisibility()).length`,
    ),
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
    await until(page, `document.querySelector("#setting-model").options.length === 2`);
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
    await until(page, `window.composition.includes("compositionend")`);
    assert.deepEqual(await page.evaluate(`window.composition`), [
      "compositionstart",
      "Enter true",
      "compositionend",
    ]);
    assert.equal(await page.evaluate(`${field}.value`), "Line one\ntwo に");

    await press(page, "Enter");
    await waitFor(() => posts(api, "/messages").length === 1, "the message's POST");
    assert.deepEqual(posts(api, "/messages")[0]?.body, { text: "Line one\ntwo に" });
    assert.equal(await page.evaluate(`${field}.value`), "");
    assert.equal(
      await page.evaluate(`${field}.placeholder`),
      "↵ to send · ⇧↵ for a newline",
      "the placeholder pairs each key's glyph with its verb",
    );
    assert.equal(
      await page.evaluate(`(() => {
        const root = document.querySelector("sl-composer").shadowRoot;
        const id = root.querySelector("textarea").getAttribute("aria-describedby");
        return id ? root.getElementById(id)?.textContent : null;
      })()`),
      "Enter to send, Shift+Enter for a newline",
      "the field's description says the keys in words",
    );
  },
);

test("a message sent while the answer runs waits in the strip above the composer, and leaves it once it joins", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1, { state: "running" })];
      api.threads.set(id(1), [user(1, "First")]);
    },
    { path: `?session=${id(1)}` },
  );
  const { api, page } = fixture;
  await streamOpen(fixture);
  await until(page, `document.querySelector("sl-composer").busy`);
  await typeAndSend(page, "Also this");
  await waitFor(() => posts(api, "/messages").length === 1, "the queued message's POST");
  assert.deepEqual(posts(api, "/messages")[0]?.body, { text: "Also this" });
  assert.equal(await page.evaluate(`${field}.value`), "", "the field cleared");

  api.update(summary(1, { state: "running", queued: [{ text: "Also this" }] }));
  await until(page, `!document.querySelector(".chat-queued").hidden`);
  const strip: { texts: string[]; above: boolean } = await page.evaluate(`(() => ({
    texts: [...document.querySelectorAll(".chat-queued-item")].map((li) => li.textContent),
    above: document.querySelector(".chat-queued").getBoundingClientRect().bottom <=
      document.querySelector("sl-composer").getBoundingClientRect().top,
  }))()`);
  assert.deepEqual(strip, { texts: ["Also this"], above: true });

  api.publish("lab.items.appended", id(1), { items: [user(2, "Also this")] });
  api.update(summary(1, { state: "running" }));
  await until(page, `document.querySelector(".chat-queued").hidden`);
  assert.deepEqual(await shown(page), ["User First", "User Also this"]);
});

test("at 390px the queued strip wraps each message whole in the small type, and past a quarter of the pane it scrolls on its own", async (t) => {
  const long = "Then summarize what you listed in one sentence long enough to wrap at this width. ";
  const queued = [long.repeat(2), ...Array.from({ length: 12 }, (_, i) => `Message ${i + 1}`)];
  const { page } = await open(
    t,
    (api) => {
      api.sessions = [summary(1, { state: "running", queued: queued.map((text) => ({ text })) })];
      api.threads.set(id(1), [user(1, "First")]);
    },
    { path: `?session=${id(1)}`, width: 390, height: 844 },
  );
  await until(page, `!document.querySelector(".chat-queued").hidden`);
  const strip: {
    texts: string[];
    wrapped: boolean;
    small: boolean;
    capped: boolean;
    scrolls: boolean;
    sideways: boolean;
  } = await page.evaluate(`(() => {
    const strip = document.querySelector(".chat-queued");
    const first = strip.querySelector(".chat-queued-item");
    const line = parseFloat(getComputedStyle(first).lineHeight);
    const probe = document.createElement("span");
    probe.style.fontSize = "var(--text-s)";
    document.body.append(probe);
    const small = getComputedStyle(probe).fontSize === getComputedStyle(first).fontSize;
    probe.remove();
    const pane = document.querySelector(".chat-work").getBoundingClientRect().height;
    strip.scrollTop = strip.scrollHeight;
    return {
      texts: [...strip.querySelectorAll(".chat-queued-item")].map((li) => li.textContent),
      wrapped: first.getBoundingClientRect().height > line * 1.5 && first.scrollWidth <= first.clientWidth,
      small,
      capped: strip.getBoundingClientRect().height <= pane / 4 + 1,
      scrolls: strip.scrollTop > 0,
      sideways: document.documentElement.scrollWidth > document.documentElement.clientWidth,
    };
  })()`);
  assert.deepEqual(strip.texts, queued);
  assert.ok(strip.wrapped, "the long message wraps whole, nothing cut");
  assert.ok(strip.small, "the strip is in the small type");
  assert.ok(strip.capped, "the strip is at most a quarter of the pane");
  assert.ok(strip.scrolls, "past that it scrolls on its own");
  assert.equal(strip.sideways, false, "nothing scrolls sideways");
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
  const control = `document.querySelector("sl-composer").shadowRoot.querySelector(".action")`;
  const visible = `[...${control}.children].find((s) => s.getAttribute("aria-hidden") !== "true").textContent`;
  assert.equal(await page.evaluate(visible), "Send");
  await focusField(page);
  await press(page, "Escape");
  await new Promise((resolve) => setTimeout(resolve, 100));
  assert.equal(posts(api, "/stop").length, 0, "Escape stops nothing while no answer runs");

  api.update(summary(1, { state: "running" }));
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
      api.sessions = [summary(1, { state: "running" })];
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
        summary(2, {
          failure: "the model is down",
          unsent: [{ text: "Waited" }, { text: "Then this" }],
        }),
      ];
      api.unsent.set(id(2), [{ text: "Waited" }, { text: "Then this" }]);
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

test("the alert shows whichever came last: a failure after a refusal replaces it, and a new refusal replaces the failure", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1, { state: "running" })];
    },
    { path: `?session=${id(1)}` },
  );
  const { api, page } = fixture;
  await streamOpen(fixture);
  const alert = `document.querySelector(".chat-problem").textContent`;
  const reason = "chat: 4 messages already wait to join the answer; send this one once they join";
  api.refuse = { status: 409, detail: reason };
  await typeAndSend(page, "A fifth");
  await until(page, `${alert} === ${JSON.stringify(reason)}`);

  api.update(summary(1, { failure: "max_output_tokens" }));
  await until(page, `${alert} === "The answer failed: max_output_tokens"`).catch(async () =>
    assert.fail(`the alert says ${JSON.stringify(await page.evaluate(alert))}`),
  );

  api.refuse = { status: 409, detail: "The session waits on a person's decisions." };
  await typeAndSend(page, "Again");
  await until(page, `${alert} === "The session waits on a person's decisions."`);
});

const unsentReads = (api: FixtureAPI) =>
  api.log.filter(({ method, path }) => method === "GET" && path.endsWith("/unsent")).length;

test("a failed read of the unsent messages shows its problem, and is tried again on the session's next update or when it is opened again, never on every render", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1), summary(2)];
    },
    { path: `?session=${id(1)}` },
  );
  const { api, page } = fixture;
  await streamOpen(fixture);
  const alert = `document.querySelector(".chat-problem").textContent`;
  const draft = `document.querySelector("sl-composer").value`;
  const row = (n: number) => `document.querySelector('.session-row[data-id="${id(n)}"]')`;

  api.refuseUnsent = { status: 503, detail: "the store can't be read" };
  api.leave(summary(1), [{ text: "Waited" }]);
  await until(page, `${alert} === "the store can't be read"`);
  api.update(summary(2, { title: "Elsewhere" }));
  await until(page, `${row(2)}.textContent.includes("Elsewhere")`);
  assert.equal(unsentReads(api), 1, "the failed read isn't tried again on every render");
  assert.equal(await page.evaluate(draft), "");

  api.refuseUnsent = undefined;
  api.leave(summary(1), [{ text: "Waited" }]);
  await until(page, `${draft} === "Waited"`);
  assert.equal(unsentReads(api), 2, "the session's next update tries it once again");

  api.refuseUnsent = { status: 503, detail: "the store can't be read" };
  api.leave(summary(1), [{ text: "Waited" }, { text: "Then this" }]);
  await waitFor(() => unsentReads(api) === 3, "the read of the second set");
  api.refuseUnsent = undefined;
  await click(page, `.session-row[data-id="${id(2)}"]`);
  await until(page, `location.search.includes("${id(2)}")`);
  assert.equal(unsentReads(api), 3);
  await click(page, `.session-row[data-id="${id(1)}"]`);
  await until(page, `${draft}.endsWith("Then this")`);
  assert.equal(unsentReads(api), 4, "opening the session again tries it once again");
});

const controls = `(() => {
  const select = document.querySelector("#setting-model");
  const toggle = document.querySelector("#setting-network");
  return {
    options: [...select.options].map((o) => o.value),
    label: select.labels[0]?.firstChild.textContent.trim(),
    model: select.value,
    selectDisabled: select.disabled,
    pressed: toggle.getAttribute("aria-pressed"),
    name: toggle.getAttribute("aria-label"),
    toggleDisabled: toggle.disabled,
    rows: [...document.querySelectorAll("#session-settings .session-setting")].map((row) =>
      [row.querySelector(".session-toggle-name")?.textContent ?? row.firstChild.textContent.trim(),
        row.querySelector("[data-setting]").id]),
  };
})()`;

const pressed = (page: Page, value: boolean) =>
  until(
    page,
    `document.querySelector("#setting-network").getAttribute("aria-pressed") === "${value}"`,
  );

const puts = (api: FixtureAPI) =>
  api.log.filter(({ method, path }) => method === "PUT" && path.endsWith("/settings"));

const chooseModel = (page: Page, alias: string) =>
  page.evaluate(`(() => {
    const select = document.querySelector("#setting-model");
    select.value = ${JSON.stringify(alias)};
    select.dispatchEvent(new Event("change", { bubbles: true }));
  })()`);

test("the indicators before the Session settings button show the open session's settings, read as one line, and switch with the session", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1), summary(2, { settings: { model: "frontier", network: true } })];
    },
    { path: `?session=${id(1)}` },
  );
  const { page } = fixture;
  await streamOpen(fixture);
  await indicated(page, "Model agent, Network Off");
  assert.deepEqual(await indicators(page), {
    shown: ["agent", "Off"],
    reading: "Model agent, Network Off",
  });
  assert.deepEqual(
    await page.evaluate(`(() => {
      const end = document.querySelector(".chat-toolbar-end");
      return [...end.children].filter((el) => el.checkVisibility()).map((el) => el.className);
    })()`),
    ["session-indicators", "branches", "artifacts", "glyph-button session-settings-button"],
    "the indicators come before the Branches and Session settings buttons, at the toolbar's end",
  );
  await click(page, `.session-row[data-id="${id(2)}"]`);
  await indicated(page, "Model frontier, Network On");
  assert.deepEqual((await indicators(page)).shown, ["frontier", "On"]);
  await click(page, ".sessions-new");
  await indicated(page, "Model agent, Network Off");
});

test("the dialog lists Model and Network, each change is stored at once and shown by the indicators, and a message carries only its text", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1)];
    },
    { path: `?session=${id(1)}` },
  );
  const { api, page } = fixture;
  await streamOpen(fixture);
  await indicated(page, "Model agent, Network Off");
  await openSettings(page);
  assert.deepEqual(await page.evaluate(controls), {
    options: ["agent", "frontier"],
    label: "Model",
    model: "agent",
    selectDisabled: false,
    pressed: "false",
    name: "Network",
    toggleDisabled: false,
    rows: [
      ["Model", "setting-model"],
      ["Network", "setting-network"],
    ],
  });

  await click(page, "#setting-network");
  await pressed(page, true);
  await waitFor(() => puts(api).length === 1, "the network's PUT");
  await indicated(page, "Model agent, Network On");
  await chooseModel(page, "frontier");
  await waitFor(() => puts(api).length === 2, "the model's PUT");
  await indicated(page, "Model frontier, Network On");
  assert.deepEqual((await indicators(page)).shown, ["frontier", "On"]);
  assert.deepEqual(
    puts(api).map(({ path, body }) => [path, body]),
    [
      [`sessions/${id(1)}/settings`, { model: "agent", network: true }],
      [`sessions/${id(1)}/settings`, { model: "frontier", network: true }],
    ],
  );
  await closeSettings(page);
  await typeAndSend(page, "Look it up");
  await waitFor(() => posts(api, "/messages").length === 1, "the message's POST");
  assert.deepEqual(posts(api, "/messages")[0]?.body, { text: "Look it up" });
});

test("while the answer runs or waits the settings are disabled, the dialog opening on its heading, and the status line reads the session's settings", async (t) => {
  const on = { model: "frontier", network: true };
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1, { state: "running", settings: on })];
    },
    { path: `?session=${id(1)}` },
  );
  const { api, page } = fixture;
  await streamOpen(fixture);
  await until(page, `document.querySelector("#setting-model").options.length === 2`);
  await until(
    page,
    `document.querySelector(".chat-status").textContent === "Answering on frontier · network on"`,
  );
  await openSettings(page);
  assert.equal(
    await page.evaluate(`document.activeElement.id`),
    "session-settings-title",
    "the dialog opens on its heading",
  );
  const running = await page.evaluate(controls);
  assert.deepEqual(
    [running.model, running.pressed, running.selectDisabled, running.toggleDisabled],
    ["frontier", "true", true, true],
    "the running session's settings show, disabled",
  );
  await closeSettings(page);

  const pending = { entry: "entry-c1", tool: "run_command", arguments: "ls" };
  api.update(summary(1, { state: "waiting", waiting: 1, pending: [pending], settings: on }));
  await until(page, `document.querySelector(".chat-status").textContent.startsWith("Waiting")`);
  await openSettings(page);
  assert.equal(await page.evaluate(`document.activeElement.id`), "session-settings-title");
  const waiting = await page.evaluate(controls);
  assert.deepEqual(
    [waiting.selectDisabled, waiting.toggleDisabled],
    [true, true],
    "disabled while it waits",
  );
  await closeSettings(page);

  api.update(summary(1, { settings: on }));
  await until(page, `!document.querySelector("#setting-network").disabled`);
  await openSettings(page);
  assert.equal(
    await page.evaluate(`document.activeElement.id`),
    "setting-model",
    "once done, the dialog opens on its first control",
  );
  assert.equal(puts(api).length, 0, "nothing was stored");
});

test("a refused change rolls back, its problem shown above the composer, and the indicators with it", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1)];
      api.refuseSettings = { status: 409, detail: "chat: the session's answer is running" };
    },
    { path: `?session=${id(1)}` },
  );
  const { api, page } = fixture;
  await streamOpen(fixture);
  await until(page, `document.querySelector("#setting-model").options.length === 2`);
  await indicated(page, "Model agent, Network Off");
  await page.evaluate(`(() => {
    const seen = (window.indicatorsSeen = []);
    const indicators = document.querySelector(".session-indicators");
    new MutationObserver(() => seen.push(indicators.textContent)).observe(indicators, {
      childList: true,
      subtree: true,
      characterData: true,
    });
  })()`);
  await openSettings(page);
  await click(page, "#setting-network");
  await waitFor(() => puts(api).length === 1, "the network's PUT");
  await until(
    page,
    `document.querySelector(".chat-problem").textContent === "chat: the session's answer is running"`,
  );
  await pressed(page, false);
  await indicated(page, "Model agent, Network Off");
  const seen: string[] = await page.evaluate(`window.indicatorsSeen`);
  assert.ok(
    seen.some((text) => text.includes("Network On")),
    `the indicators showed the change before the refusal: ${seen.join(" | ")}`,
  );
});

test("a reload keeps the network on for the session it was set in; a new session starts off, and its first message stores the settings chosen for it", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1)];
    },
    { path: `?session=${id(1)}` },
  );
  const { api, page } = fixture;
  await streamOpen(fixture);
  await until(page, `document.querySelector("#setting-model").options.length === 2`);
  await openSettings(page);
  await click(page, "#setting-network");
  await waitFor(() => puts(api).length === 1, "the network's PUT");

  await reload(page);
  await mounted(page, "app-chat");
  await until(page, `document.querySelector("#setting-model")?.options.length === 2`);
  await pressed(page, true);

  await click(page, ".sessions-new");
  await pressed(page, false);
  await openSettings(page);
  await click(page, "#setting-network");
  await pressed(page, true);
  await closeSettings(page);
  assert.equal(puts(api).length, 1, "nothing is stored before the session starts");
  await typeAndSend(page, "Fresh");
  await waitFor(() => posts(api, "/messages").length === 1, "the message's POST");
  const created = api.sessions.find(({ id: sid }) => sid !== id(1))?.id;
  assert.deepEqual(
    api.log
      .filter(({ method }) => method !== "GET")
      .slice(1)
      .map(({ method, path, body }) => [method, path, body]),
    [
      ["POST", "sessions", undefined],
      ["PUT", `sessions/${created}/settings`, { model: "agent", network: true }],
      ["POST", `sessions/${created}/messages`, { text: "Fresh" }],
    ],
  );
  await pressed(page, true);
});

test("at 390px the header and the toolbar each fit one row, the Sessions button its glyph and key alone, its count over it, the Session settings button its menu glyph and key at both widths, and nothing scrolls sideways", async (t) => {
  for (const width of [390, 1280]) {
    const { page } = await open(
      t,
      (api) => {
        api.sessions = [summary(1, { state: "waiting", waiting: 1 })];
      },
      { path: `?session=${id(1)}`, width, height: 700 },
    );
    await until(page, `document.querySelector("#setting-model").options.length === 2`);
    await until(page, `document.querySelectorAll(".session-row").length === 1`);
    const layout: {
      header: number[][];
      toolbar: number[][];
      sideways: number;
      label: boolean;
      name: string;
      countOver: boolean;
      button: { name: string; text: string; glyphs: number; menu: boolean };
    } = await page.evaluate(`(() => {
      const mid = (el) => { const r = el.getBoundingClientRect(); return [Math.round(r.top), Math.round(r.bottom)]; };
      const header = document.querySelector("body > header");
      const toolbar = document.querySelector(".chat-toolbar");
      const button = toolbar.querySelector("${SETTINGS_BUTTON}");
      return {
        header: [header.querySelector("h1"), ...header.querySelectorAll(".header-actions > button"),
          ...[...document.querySelector("#sessions-button").children]
            .filter((el) => !el.matches(".sessions-count") && el.checkVisibility())].map(mid),
        toolbar: [button, ...toolbar.querySelectorAll(".session-indicator")]
          .filter((el) => el.checkVisibility()).map(mid),
        sideways: document.documentElement.scrollWidth - document.documentElement.clientWidth,
        label: document.querySelector(".sessions-label").getClientRects().length > 0,
        name: document.querySelector("#sessions-button").getAttribute("aria-label"),
        countOver: (() => {
          const b = document.querySelector("#sessions-button").getBoundingClientRect();
          const c = document.querySelector(".sessions-count").getBoundingClientRect();
          return c.width > 0 && c.left < b.right && c.right > b.right && c.top < b.top && c.bottom > b.top;
        })(),
        button: {
          name: button.getAttribute("aria-label"),
          text: button.innerText.trim(),
          glyphs: button.querySelectorAll("svg").length,
          menu: (() => {
            const template = document.createElement("template");
            template.innerHTML = ${JSON.stringify(threeBars)};
            return template.content.firstElementChild.isEqualNode(button.querySelector("svg"));
          })(),
        },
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
    assert.ok(layout.countOver, `${width}px: the count sits over the Sessions button's corner`);
    assert.equal(
      layout.label,
      width === 1280,
      `${width}px: the Sessions button reads Sessions only where the header has room`,
    );
    assert.deepEqual(
      layout.button,
      { name: "Session settings", text: "M", glyphs: 1, menu: true },
      `${width}px: the Session settings button is its menu glyph and its key`,
    );
  }
});

const LONG_ALIAS = "a-model-alias-of-forty-characters-long-x";

test("at 390px a 40-character alias is cut with an ellipsis, its title in full, the toolbar one row of the same height, the button in its place, and nothing scrolls sideways", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1)];
      api.models = ["agent", LONG_ALIAS].map((name) => alias(name));
    },
    { path: `?session=${id(1)}`, width: 390, height: 844 },
  );
  const { api, page } = fixture;
  await streamOpen(fixture);
  await indicated(page, "Model agent, Network Off");
  const measure = (): Promise<{
    toolbar: number;
    button: number[];
    rows: boolean;
    cut: boolean;
    title: string;
    sideways: number;
  }> =>
    page.evaluate(`new Promise((done) => requestAnimationFrame(() => {
      const toolbar = document.querySelector(".chat-toolbar");
      const button = toolbar.querySelector("${SETTINGS_BUTTON}").getBoundingClientRect();
      const text = toolbar.querySelector('.session-indicator[data-setting="model"] .session-indicator-text');
      const boxes = [toolbar.querySelector("${SETTINGS_BUTTON}"), ...toolbar.querySelectorAll(".session-indicator")]
        .map((el) => el.getBoundingClientRect());
      done({
        toolbar: toolbar.getBoundingClientRect().height,
        button: [button.left, button.right, button.top],
        rows: boxes.every((a) => boxes.every((b) => a.top < b.bottom && a.bottom > b.top)),
        cut: text.scrollWidth > text.clientWidth,
        title: text.title,
        sideways: document.documentElement.scrollWidth - document.documentElement.clientWidth,
      });
    }))`);
  const short = await measure();
  api.update(summary(1, { settings: { model: LONG_ALIAS, network: true } }));
  await indicated(page, `Model ${LONG_ALIAS}, Network On`);
  const long = await measure();
  assert.deepEqual(
    long,
    { ...short, cut: true, title: LONG_ALIAS },
    "the alias is cut, and nothing else moves",
  );
  assert.equal(short.cut, false, "a short alias is whole");
  assert.equal(long.rows, true, "the toolbar is one row");
  assert.equal(long.sideways, 0, "nothing scrolls sideways");
});

test("the network's indicator is drawn in the warning color while On, and in the toolbar's own color while Off", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1)];
    },
    { path: `?session=${id(1)}` },
  );
  const { api, page } = fixture;
  await streamOpen(fixture);
  const colors = `(() => {
    const toolbar = document.querySelector(".chat-toolbar");
    const probe = document.createElement("span");
    probe.style.color = "var(--color-warning, var(--orange))";
    toolbar.append(probe);
    const warning = getComputedStyle(probe).color;
    probe.remove();
    const network = toolbar.querySelector('.session-indicator[data-setting="network"]');
    return {
      warning,
      text: getComputedStyle(toolbar).color,
      network: getComputedStyle(network).color,
      glyph: getComputedStyle(network.querySelector("svg path")).fill,
    };
  })()`;
  await indicated(page, "Model agent, Network Off");
  const off: { warning: string; text: string; network: string; glyph: string } =
    await page.evaluate(colors);
  assert.notEqual(off.warning, off.text, "the warning color differs from the text's");
  assert.equal(off.network, off.text, "Off is drawn in the toolbar's color");
  api.update(summary(1, { settings: { model: "agent", network: true } }));
  await indicated(page, "Model agent, Network On");
  const on: { warning: string; text: string; network: string; glyph: string } =
    await page.evaluate(colors);
  assert.equal(on.network, on.warning, "On is drawn in the warning color");
  assert.equal(on.glyph, on.warning, "its glyph too");
});

test("the indicators are status: Tab skips them, they have no role, and a click on them opens nothing", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1)];
    },
    { path: `?session=${id(1)}`, width: 390, height: 844 },
  );
  const { page } = fixture;
  await streamOpen(fixture);
  await indicated(page, "Model agent, Network Off");
  assert.deepEqual(
    await page.evaluate(`[...document.querySelectorAll(".session-indicators, .session-indicators *")]
      .filter((el) => el.hasAttribute("role") || el.hasAttribute("tabindex") || el.matches("a, button, input, select") || el.tabIndex >= 0)
      .map((el) => el.outerHTML)`),
    [],
    "no indicator has a role or a tab stop",
  );
  await page.evaluate(`document.querySelector('body > header [commandfor="settings"]').focus()`);
  await press(page, "Tab");
  assert.equal(
    await page.evaluate(`document.activeElement.matches(".artifacts-button")`),
    true,
    "Tab goes from the header's last button past the indicators to the Artifacts button",
  );
  await click(page, '.session-indicator[data-setting="network"]');
  await click(page, '.session-indicator[data-setting="model"]');
  await new Promise((done) => setTimeout(done, 300));
  assert.equal(
    await page.evaluate(`document.querySelector("#session-settings").open`),
    false,
    "a click on an indicator opens nothing",
  );
});

const modalDrawer = `document.querySelector("sl-drawer").shadowRoot.querySelector("dialog")?.matches(":modal")`;

const focusAt = (page: Page): Promise<string> =>
  page.evaluate(`(() => {
    const active = document.activeElement;
    if (active === document.querySelector("#sessions-button")) return "button";
    if (active?.matches(".session-row")) return "row " + active.dataset.id;
    if (active === document.querySelector("sl-drawer")) return "drawer";
    return active?.id || active?.localName || "";
  })()`);

test("at 390px T opens the sessions drawer, focus in it, and Escape closes it, focus back on the Sessions button", async (t) => {
  const { page } = await open(
    t,
    (api) => {
      api.sessions = [summary(1), summary(2)];
    },
    { path: `?session=${id(2)}`, width: 390, height: 700 },
  );
  await until(page, `document.querySelector("sl-drawer").matches(":state(drawer)")`);
  await until(page, `document.querySelector("#sessions-button").hasAttribute("aria-keyshortcuts")`);
  assert.deepEqual(
    await page.evaluate(`(() => {
      const button = document.querySelector("#sessions-button");
      return [button.getAttribute("aria-keyshortcuts"), button.querySelector("kbd")?.textContent,
        button.querySelector("kbd")?.checkVisibility()];
    })()`),
    ["T", "T", true],
    "the button declares and shows its key",
  );
  await page.evaluate(`document.body.focus()`);
  await press(page, "t");
  await until(page, modalDrawer);
  assert.equal(await focusAt(page), "drawer", "focus moves into the drawer");
  await press(page, "Escape");
  await until(page, `!document.querySelector("sl-drawer").open`);
  await page.evaluate(`new Promise((done) => setTimeout(done, 100))`);
  assert.equal(await focusAt(page), "button", "focus returns to the Sessions button");
});

test("at 1280px, the list docked, T focuses the open session's row, as the Sessions button does", async (t) => {
  const { page } = await open(
    t,
    (api) => {
      api.sessions = [summary(1), summary(2), summary(3)];
    },
    { path: `?session=${id(2)}` },
  );
  await until(page, `document.querySelector("sl-drawer").matches(":state(docked)")`);
  await until(
    page,
    `document.querySelector(".session-row[aria-current=true]")?.dataset.id === ${JSON.stringify(id(2))}`,
  );
  await page.evaluate(`document.body.focus()`);
  await press(page, "t");
  await until(page, `document.activeElement?.matches(".session-row")`);
  assert.equal(await focusAt(page), `row ${id(2)}`);
  assert.equal(await page.evaluate(`${modalDrawer} === true`), false, "nothing modal opens");
});

test("T types into the composer's field, and does nothing while a dialog is open", async (t) => {
  const { page } = await open(t, () => {}, { width: 390, height: 700 });
  await until(page, `document.querySelector("#sessions-button").hasAttribute("aria-keyshortcuts")`);
  await page.evaluate(`${field}.focus()`);
  await press(page, "t");
  await until(page, `${field}.value === "t"`);
  assert.equal(await page.evaluate(`document.querySelector("sl-drawer").open`), false);

  await page.evaluate(`document.querySelector('[commandfor="help"]').click()`);
  await until(page, `document.querySelector("#help").matches(":modal")`);
  await press(page, "t");
  await new Promise((done) => setTimeout(done, 300));
  assert.equal(
    await page.evaluate(`document.querySelector("sl-drawer").open`),
    false,
    "T does nothing over Help",
  );
});

test("the composer's field keeps its height from empty to typing in the widest type, from 320px to 1280px", async (t) => {
  for (const width of [320, 350, 384, 390, 465, 500, 518, 1280]) {
    const { page } = await open(t, () => {}, { width, height: 844 });
    await page.evaluate(
      `Object.assign(document.documentElement.dataset, { type: "mono", space: "regular" })`,
    );
    await until(page, `${field}.placeholder !== ""`);
    const height = () =>
      page.evaluate(
        `new Promise((done) => requestAnimationFrame(() => done(${field}.getBoundingClientRect().height)))`,
      ) as Promise<number>;
    const empty = await height();
    await focusField(page);
    await page.cdp("Input.insertText", { text: "x" });
    await until(page, `${field}.value === "x"`);
    assert.equal(await height(), empty, `${width}px: the field's height holds as typing begins`);
  }
});

test("the Model select keeps its width whatever its option, and the Network toggle On and Off", async (t) => {
  const { page } = await open(t, (api) => {
    api.models = ["agent", "frontier", "an-alias-far-longer-than-the-others"].map((name) =>
      alias(name),
    );
  });
  await until(page, `document.querySelector("#setting-model").options.length === 3`);
  await openSettings(page);
  const widths: number[] = await page.evaluate(`(() => {
    const select = document.querySelector("#setting-model");
    const toggle = document.querySelector("#setting-network");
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
