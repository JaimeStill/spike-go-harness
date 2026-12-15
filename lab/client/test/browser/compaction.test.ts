// A compacted session in the chat view, behind the fixture: the status bar's usage slot, empty
// before the first reply, then the context's share of its window and the session's tokens, shorter
// at 390px, the tokens alone with compaction off, the same in words out of sight and outside the
// live region, following the running answer and the session's alias; the bar a line tall and
// nothing moving as the figures arrive and grow, the status text cut beside the longest of them;
// a compaction's marker put before the item its event names, a summary opened staying open as the
// thread goes on, two in order, its text a Markdown reply's and no page's; an output cleared by an
// event saying so on its line and holding its whole text still; each branch showing its own; and a
// 300-line summary and 30 cleared outputs scrolling nothing sideways.

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import { launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { Item, Summary, Usage } from "../../src/services/api.ts";
import { alias } from "./support/api.ts";
import type { FixtureAPI } from "./support/api.ts";
import { id, openChat, summary, waitFor } from "./support/chat.ts";
import type { Fixture, Place } from "./support/chat.ts";

let browser: Browser;

before(async () => {
  browser = await launch();
});
after(async () => {
  await browser?.close();
});

const LONG_ALIAS = "a-model-alias-that-runs-forty-characters";

const spoken = (n: string, role: "user" | "assistant", text: string): Item =>
  role === "user"
    ? { type: "message", id: n, role, content: [{ type: "input_text", text }] }
    : { type: "message", id: n, role, content: [{ type: "output_text", text }] };

const call = (n: number): Item => ({
  type: "function_call",
  id: `call-${n}`,
  call_id: `c${n}`,
  name: "fs_read",
  arguments: "{}",
});

const output = (n: number, outcome: string): Item => ({
  type: "function_call_output",
  id: `out-${n}`,
  call_id: `c${n}`,
  output: `the whole of file ${n}`,
  outcome,
});

const marker = (n: number, text: string): Item => ({
  type: "compaction",
  id: `mark-${n}`,
  summary: text,
  tokens_before: 96_000,
  tokens_after: 18_000,
});

const used = (fields: Partial<Usage> = {}): Usage => ({
  context: 81_265,
  window: 131_072,
  total: 48_000,
  input: 12_000,
  output: 1_200,
  ...fields,
});

const opened = async (
  t: { after(fn: () => Promise<void>): void },
  items: Item[],
  fields: Partial<Summary> = {},
  place: Place = {},
  setup: (api: FixtureAPI) => void = () => {},
): Promise<Fixture> => {
  const fixture = await openChat(
    browser,
    t,
    (api) => {
      api.sessions = [summary(1, fields)];
      api.threads.set(id(1), items);
      setup(api);
    },
    { path: `?session=${id(1)}`, ...place },
  );
  await waitFor(() => fixture.api.streams > 0, "the event stream");
  if (items.length) await until(fixture.page, `${shown}.length === ${items.length}`);
  return fixture;
};

const shown = `[...document.querySelector("sl-chat-thread").shadowRoot.querySelectorAll(".thread > li")]
  .map((li) => (li.querySelector(".function_call") ? "Call" : (li.querySelector(".outcome") ?? li.querySelector(".kind") ?? li.querySelector(".content")).textContent.replace(/\\s+/g, " ").trim()))`;

const drawn = `document.querySelector(".chat-usage-drawn").innerText`;
const words = `document.querySelector(".chat-usage-words").textContent`;

const usageShows = (page: Page, text: string) =>
  until(page, `${drawn} === ${JSON.stringify(text)}`);

const layout = (page: Page) =>
  page.evaluate(`(() => {
    const line = document.createElement("div");
    line.textContent = "X";
    line.style.fontSize = getComputedStyle(document.querySelector(".chat-bar")).fontSize;
    document.querySelector(".chat-work").append(line);
    const lineHeight = line.getBoundingClientRect().height;
    line.remove();
    const frame = document.querySelector("sl-chat-thread").shadowRoot.querySelector(".frame");
    const status = document.querySelector(".chat-status");
    const slot = document.querySelector(".chat-usage").getBoundingClientRect();
    const figures = document.querySelector(".chat-usage-drawn").getBoundingClientRect();
    const bar = document.querySelector(".chat-bar").getBoundingClientRect();
    return {
      lines: bar.height / lineHeight,
      boxes: [".chat-toolbar", "sl-chat-thread", ".chat-bar", ".chat-status", ".chat-usage", "sl-composer"].map((s) => {
        const { x, y, width, height } = document.querySelector(s).getBoundingClientRect();
        return [s, x, y, width, height];
      }),
      sideways: [document.documentElement, document.querySelector(".chat-bar"), frame].map((el) => el.scrollWidth - el.clientWidth),
      cut: status.scrollWidth > status.clientWidth,
      whole: figures.left >= slot.left - 0.5 && figures.right <= bar.right + 0.5 && figures.height < 2 * lineHeight,
    };
  })()`);

for (const [width, full, over, off] of [
  [1280, "Context 62% · 48k tokens", "Context 104% · 1.2M tokens", "48k tokens"],
  [390, "62% · 48k", "104% · 1.2M", "48k"],
] as const) {
  test(`at ${width}px the usage slot is empty before the first reply, then shows the context and the session's tokens, with both in words, and nothing moves as they arrive and grow`, async (t) => {
    const { api, page } = await opened(
      t,
      [spoken("u1", "user", "Hi")],
      { state: "running" },
      { width, height: 844 },
    );
    await until(page, `document.querySelector(".chat-status-text").textContent !== ""`);
    assert.equal(await page.evaluate(drawn), "");
    assert.equal(await page.evaluate(words), "");
    const empty = await layout(page);
    assert.ok(Math.abs(empty.lines - 1) < 0.05, `the bar is ${empty.lines} lines tall`);

    const grows = async (usage: Usage, text: string, said: string) => {
      api.update(summary(1, { state: "running", usage }));
      await usageShows(page, text);
      assert.equal(await page.evaluate(words), said);
      const now = await layout(page);
      assert.deepEqual(now.boxes, empty.boxes, `${text}: nothing moves`);
      assert.equal(now.whole, true, `${text} shows whole on one line`);
    };
    await grows(
      used(),
      full,
      "Context about 62% of its window: 81,265 of 131,072 tokens. Session total: 48,000 tokens. Last answer: 12,000 tokens in, 1,200 out.",
    );
    await grows(
      used({ context: 136_315, total: 1_200_000, input: 0, output: 0 }),
      over,
      "Context about 104% of its window: 136,315 of 131,072 tokens. Session total: 1,200,000 tokens.",
    );
    await grows(
      used({ window: undefined }),
      off,
      "Compaction off. Context about 81,265 tokens. Session total: 48,000 tokens. Last answer: 12,000 tokens in, 1,200 out.",
    );
    assert.deepEqual(
      await page.evaluate(`(() => {
        const slot = document.querySelector(".chat-usage");
        return [slot.closest('[role="status"], [aria-live]'), slot.firstElementChild.getAttribute("aria-hidden")];
      })()`),
      [null, "true"],
      "the slot is announced by no live region, and read once",
    );
  });

  test(`at ${width}px the longest status text gives way to the widest figures on a bar one line tall, nothing sideways`, async (t) => {
    const settings = { model: LONG_ALIAS, network: true };
    const { page } = await opened(
      t,
      [spoken("u1", "user", "Hi")],
      {
        state: "running",
        settings,
        usage: used({ context: 131_072, total: 999_400_000 }),
        retrying: true,
      },
      { width, height: 844 },
      (api) => (api.models = [alias(LONG_ALIAS)]),
    );
    await page.evaluate(`document.documentElement.dataset.type = "mono"`);
    await usageShows(page, width === 390 ? "100% · 999M" : "Context 100% · 999M tokens");
    const now = await layout(page);
    assert.ok(Math.abs(now.lines - 1) < 0.05, `the bar is ${now.lines} lines tall`);
    assert.deepEqual(now.sideways, [0, 0, 0]);
    assert.equal(now.whole, true, "the figures show whole");
    assert.equal(now.cut, width === 390, "the status text is cut only when it has no room");
    assert.equal(
      await page.evaluate(`document.querySelector(".chat-status-text").textContent`),
      `Retrying on ${LONG_ALIAS} · network on`,
    );
  });

  test(`at ${width}px a 300-line summary opens, and 30 cleared outputs show, with nothing sideways`, async (t) => {
    const long = Array.from({ length: 300 }, (_, i) => `${i + 1}. ${"unbroken".repeat(20)}`);
    const items: Item[] = [];
    for (let n = 1; n <= 30; n += 1) items.push(call(n), output(n, "Ran · cleared"));
    items.splice(20, 0, marker(1, long.join("\n")));
    const { page } = await opened(t, items, { usage: used() }, { width, height: 844 });
    const lines: string[] = await page.evaluate(shown);
    assert.equal(lines.filter((l) => l === "Ran · cleared").length, 30);
    const tall = await page.evaluate(`(() => {
      const root = document.querySelector("sl-chat-thread").shadowRoot;
      const details = root.querySelector(".compaction details");
      details.open = true;
      return details.querySelectorAll(".content li").length;
    })()`);
    assert.equal(tall, 300);
    assert.deepEqual((await layout(page)).sideways, [0, 0, 0]);
  });
}

test("the slot follows the session's alias, and switches with the session", async (t) => {
  const { api, page } = await opened(t, [], { usage: used() }, {}, (api) => {
    api.sessions.push(summary(2));
  });
  await usageShows(page, "Context 62% · 48k tokens");
  api.update(summary(1, { usage: used({ window: 262_144 }) }));
  await usageShows(page, "Context 31% · 48k tokens");
  await page.evaluate(`[...document.querySelectorAll(".session-row")].at(0).click()`);
  await usageShows(page, "");
});

const LINE = "Earlier messages summarized";

test("an event puts each marker before its item and says an output is cleared, the thread showing every item, and a summary opened stays open as the thread goes on", async (t) => {
  const { api, page } = await opened(t, [
    spoken("u1", "user", "One"),
    call(1),
    output(1, "Ran"),
    spoken("u2", "user", "Two"),
    spoken("a2", "assistant", "Second"),
  ]);
  const append = (data: unknown) => api.publish("lab.items.appended", id(1), data);
  append({ items: [], outcomes: { "out-1": "Ran · cleared" } });
  await until(page, `${shown}[2] === "Ran · cleared"`);
  append({
    items: [],
    markers: [{ before: "u2", item: marker(1, "# Kept\n\n<img src=x onerror=alert(1)>") }],
  });
  await until(page, `${shown}[3] === "${LINE}"`);
  const opened1 = `document.querySelector("sl-chat-thread").shadowRoot.querySelectorAll(".compaction details")[0]`;
  await page.evaluate(`${opened1}.open = true`);
  assert.deepEqual(
    await page.evaluate(
      `[${opened1}.querySelector("h1, h2, h3, h4, h5, h6")?.textContent.trim(), ${opened1}.querySelectorAll("img").length]`,
    ),
    ["Kept", 0],
    "the summary is Markdown, its markup never the page's",
  );
  append({ items: [], markers: [{ before: "a2", item: marker(2, "Later") }] });
  append({ items: [spoken("u3", "user", "Three")] });
  await until(page, `${shown}.length === 8`);
  assert.deepEqual(await page.evaluate(shown), [
    "One",
    "Call",
    "Ran · cleared",
    LINE,
    "Two",
    LINE,
    "Second",
    "Three",
  ]);
  assert.equal(await page.evaluate(`${opened1}.open`), true, "the summary opened stays open");
  assert.match(
    await page.evaluate(
      `document.querySelector("sl-chat-thread").shadowRoot.querySelectorAll(".thread > li")[2].textContent`,
    ),
    /the whole of file 1/,
    "the cleared output shows whole",
  );
});

test("each branch shows its own markers, cleared outputs, and figures", async (t) => {
  const before = [spoken("u1", "user", "One"), call(1), output(1, "Ran")];
  const { api, page } = await opened(
    t,
    [
      ...before.slice(0, 2),
      output(1, "Ran · cleared"),
      marker(1, "S"),
      spoken("u2", "user", "Two"),
    ],
    { usage: used(), last: "u2", branches: 2 },
  );
  api.threads.set(id(1), [...before, spoken("u3", "user", "Deux")]);
  api.update(summary(1, { usage: used({ context: 13_107 }), last: "u3", branches: 2 }));
  await until(page, `${shown}.at(-1) === "Deux"`);
  assert.deepEqual(await page.evaluate(shown), ["One", "Call", "Ran", "Deux"]);
  await usageShows(page, "Context 10% · 48k tokens");
});
