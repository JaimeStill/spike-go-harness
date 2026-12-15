// The Branches button and dialog behind a fixture of the lab's API (support/api.ts): the button is
// disabled at one branch and in a new session, B doing nothing and Help leaving it out; with the
// open branch empty, one earlier branch enables it, before and after a reload; from two
// on it carries the count over its corner, moving nothing; B opens the dialog on the current row,
// marked aria-current, or on its heading when none is, its rows the branches most recent first, each its diverging message's text
// with the full text in its title over its message count and its time as the session list writes
// one; choosing a row posts the move with its last entry, closes the dialog, and the thread is read
// again, and choosing the current row only closes it; every row is disabled while the answer runs;
// and 30 branches of long messages scroll inside the dialog's body at 390px and 1280px, and a
// two-digit count on it and on Artifacts beside a long model alias keeps the toolbar one row at
// 390px, the network's state shown whole, nothing scrolling sideways.

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import gitBranch from "@standards-lab/web-icons/octicon/git-branch-16";
import { launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { Branch, Item } from "../../src/services/api.ts";
import { alias } from "./support/api.ts";
import type { FixtureAPI } from "./support/api.ts";
import { click, clickOn, press } from "./support/app.ts";
import { id, openChat, summary, waitFor } from "./support/chat.ts";
import type { Fixture, Place } from "./support/chat.ts";

let browser: Browser;

before(async () => {
  browser = await launch();
});
after(async () => {
  await browser?.close();
});

const open = (
  t: { after(fn: () => Promise<void>): void },
  setup: (api: FixtureAPI) => void,
  place?: Place,
): Promise<Fixture> => openChat(browser, t, setup, place);

const BUTTON = ".branches-button";
const DIALOG = `document.querySelector("#branches")`;

const branch = (n: number, fields: Partial<Branch> = {}): Branch => ({
  last: `entry-last${n}`,
  entry: `entry-u${n}`,
  text: `Branch ${n}`,
  messages: 2 * n,
  time: new Date(Date.UTC(2026, 11, 9, 10, 60 - n)).toISOString(),
  current: false,
  ...fields,
});

const user = (id: string, text: string): Item => ({
  type: "message",
  id,
  role: "user",
  content: [{ type: "input_text", text }],
});

const posts = (api: FixtureAPI) =>
  api.log.filter((r) => r.method === "POST" && r.path.endsWith("/move"));

const reads = (api: FixtureAPI) =>
  api.log.filter((r) => r.method === "GET" && r.path.endsWith("/branches"));

const settle = () => new Promise((done) => setTimeout(done, 300));

const helpRows = async (page: Page): Promise<string[][]> => {
  await press(page, "?");
  await until(page, `document.querySelector("#help").open`);
  await until(page, `document.querySelector("sl-shortcuts").shadowRoot?.querySelector("tbody tr")`);
  const rows: string[][] = await page.evaluate(`[...document.querySelector("sl-shortcuts")
    .shadowRoot.querySelectorAll("tbody tr")].map((row) => [...row.cells].map((cell) =>
      cell.textContent.replace(/\\s+/g, " ").trim()))`);
  await press(page, "Escape");
  await until(page, `!document.querySelector("#help").open`);
  return rows;
};

interface Shown {
  disabled: boolean;
  count: string | null;
  keys: string | null;
}

const button = (page: Page): Promise<Shown> =>
  page.evaluate(`(() => {
    const button = document.querySelector("${BUTTON}");
    const count = button.querySelector(".branches-count");
    return {
      disabled: button.disabled,
      count: count.checkVisibility() ? count.textContent : null,
      keys: button.getAttribute("aria-keyshortcuts"),
    };
  })()`);

interface Row {
  text: string;
  title: string;
  meta: string;
  time: string;
  current: boolean;
  disabled: boolean;
}

const rows = (page: Page): Promise<Row[]> =>
  page.evaluate(`[...document.querySelectorAll("#branches .branch-row")].map((row) => ({
    text: row.querySelector(".branch-text").textContent,
    title: row.title,
    meta: row.querySelector(".branch-meta").textContent,
    time: row.querySelector("time").dateTime,
    current: row.getAttribute("aria-current") === "true",
    disabled: row.disabled,
  }))`);

const focusedRow = (page: Page): Promise<string> =>
  page.evaluate(`document.activeElement?.dataset?.last ?? document.activeElement?.id ?? ""`);

test("the button is disabled at one branch and in a new session: B does nothing and Help leaves it out", async (t) => {
  const { api, page } = await open(
    t,
    (api) => {
      api.sessions = [summary(1)];
    },
    { path: `?session=${id(1)}` },
  );
  await waitFor(() => api.streams > 0, "the event stream");
  await until(
    page,
    `document.querySelector(".session-settings-button")?.hasAttribute("aria-keyshortcuts")`,
  );
  assert.deepEqual(await button(page), { disabled: true, count: null, keys: "B" });
  assert.equal(
    await page.evaluate(`(() => {
      const svgs = document.querySelector("${BUTTON}").querySelectorAll("svg");
      const template = document.createElement("template");
      template.innerHTML = ${JSON.stringify(gitBranch)};
      return svgs.length === 1 && template.content.firstElementChild.isEqualNode(svgs[0]);
    })()`),
    true,
    "the button draws git-branch-16",
  );
  assert.equal(
    await page.evaluate(
      `(() => {
        const host = document.querySelector("lab-branches");
        return host.previousElementSibling.matches(".session-indicators") &&
          host.nextElementSibling.matches("lab-artifacts");
      })()`,
    ),
    true,
    "the button sits between the indicators and Artifacts",
  );
  await page.evaluate(`document.body.focus()`);
  await press(page, "b");
  await settle();
  assert.equal(await page.evaluate(`${DIALOG}.open`), false, "B opens nothing");
  assert.ok(!(await helpRows(page)).some(([keys]) => keys === "B"), "Help leaves B out");
  assert.equal(reads(api).length, 0, "one branch reads no list");

  await click(page, ".sessions-new");
  await until(page, `!new URLSearchParams(location.search).has("session")`);
  assert.deepEqual(await button(page), { disabled: true, count: null, keys: "B" });
  await page.evaluate(`document.activeElement.blur()`);
  await press(page, "b");
  await settle();
  assert.equal(await page.evaluate(`${DIALOG}.open`), false, "B opens nothing in a new session");
  assert.ok(!(await helpRows(page)).some(([keys]) => keys === "B"), "Help leaves B out");
});

test("from two branches the button carries the count over its corner, moving nothing, and Help lists B", async (t) => {
  const { api, page } = await open(
    t,
    (api) => {
      api.sessions = [summary(1)];
      api.branches.set(id(1), [branch(1, { current: true }), branch(2)]);
    },
    { path: `?session=${id(1)}` },
  );
  await waitFor(() => api.streams > 0, "the event stream");
  await until(
    page,
    `document.querySelector(".session-settings-button")?.hasAttribute("aria-keyshortcuts")`,
  );
  const place = `(() => {
    const at = (s) => document.querySelector(s).getBoundingClientRect();
    return [at("${BUTTON}").x, at("${BUTTON}").width, at(".session-settings-button").x,
      at(".chat-toolbar").height];
  })()`;
  const before: number[] = await page.evaluate(place);
  api.update(summary(1, { branches: 2 }));
  await until(page, `!document.querySelector("${BUTTON}").disabled`);
  assert.deepEqual(await button(page), { disabled: false, count: "2", keys: "B" });
  assert.deepEqual(await page.evaluate(place), before, "the count moves nothing");
  assert.equal(
    await page.evaluate(`(() => {
      const button = document.querySelector("${BUTTON}").getBoundingClientRect();
      const count = document.querySelector(".branches-count").getBoundingClientRect();
      return count.right > button.right - count.width && count.top < button.top + count.height;
    })()`),
    true,
    "the count sits over the button's top end corner",
  );
  const help = await helpRows(page);
  assert.deepEqual(
    help.find(([keys]) => keys === "B"),
    ["B", "Branches"],
  );
  assert.deepEqual(
    help.map(([keys]) => keys),
    ["T", "?", "S", "B", "A", "M", "Escape"],
  );
});

test("B opens Branches on the current row, the rows most recent first with their text, title, and second line", async (t) => {
  const long = `Rewrite the store so ${"every session keeps its branches ".repeat(4)}`.trim();
  const { api, page } = await open(
    t,
    (api) => {
      api.sessions = [summary(1, { branches: 3, last: "entry-last2" })];
      api.branches.set(id(1), [
        branch(1, { text: long, time: summary(1).activity }),
        branch(2, { current: true, messages: 1 }),
        branch(3),
      ]);
    },
    { path: `?session=${id(1)}` },
  );
  await waitFor(() => reads(api).length > 0, "the branches' read");
  await until(page, `document.querySelectorAll("#branches .branch-row").length === 3`);
  await page.evaluate(`document.body.focus()`);
  await press(page, "b");
  await until(page, `${DIALOG}.matches(":modal")`);
  assert.equal(
    await page.evaluate(`document.querySelector("#branches-title").textContent`),
    "Branches",
  );
  assert.equal(await focusedRow(page), "entry-last2", "the dialog opens on the current row");
  const shown = await rows(page);
  const listTime: string = await page.evaluate(
    `document.querySelector(".session-list .session-activity").textContent`,
  );
  assert.deepEqual(
    shown.map(({ text, title, current }) => ({ text, title, current })),
    [
      { text: long, title: long, current: false },
      { text: "Branch 2", title: "Branch 2", current: true },
      { text: "Branch 3", title: "Branch 3", current: false },
    ],
  );
  assert.equal(shown[0]?.meta, `2 messages · ${listTime}`, "the time as the session list's");
  assert.match(shown[1]?.meta ?? "", /^1 message · \S/);
  assert.match(shown[2]?.meta ?? "", /^6 messages · \S/);
  assert.deepEqual(
    shown.map(({ time }) => time),
    [summary(1).activity, branch(2).time, branch(3).time],
  );
  assert.deepEqual(
    await page.evaluate(`(() => {
      const row = document.querySelector("#branches .branch-row");
      const text = row.querySelector(".branch-text");
      const current = document.querySelector('#branches .branch-row[aria-current="true"]');
      const style = getComputedStyle(current);
      return {
        cut: text.scrollWidth > text.clientWidth,
        oneLine: text.getBoundingClientRect().height < 2 * parseFloat(getComputedStyle(text).lineHeight),
        tinted: style.backgroundColor !== getComputedStyle(row).backgroundColor,
        border: ["Top", "Right", "Bottom", "Left"].some((side) => parseFloat(style["border" + side + "Width"]) > 0),
      };
    })()`),
    { cut: true, oneLine: true, tinted: true, border: false },
  );
  await press(page, "Escape");
  await until(page, `!${DIALOG}.open`);
});

test("choosing a row posts the move with its last entry and closes the dialog, and the thread is read again", async (t) => {
  const { api, page } = await open(
    t,
    (api) => {
      api.sessions = [summary(1, { branches: 2, last: "entry-last1" })];
      api.threads.set(id(1), [user("entry-u1", "The first way")]);
      api.branches.set(id(1), [branch(1, { current: true }), branch(2)]);
      api.branchThreads.set("entry-last2", [user("entry-u2", "The second way")]);
    },
    { path: `?session=${id(1)}` },
  );
  await waitFor(() => api.streams > 0, "the event stream");
  await until(page, `document.querySelectorAll("#branches .branch-row").length === 2`);
  await click(page, BUTTON);
  await until(page, `${DIALOG}.matches(":modal")`);
  await clickOn(page, `document.querySelector('#branches .branch-row[data-last="entry-last2"]')`);
  await waitFor(() => posts(api).length === 1, "the move");
  assert.deepEqual(posts(api)[0]?.body, { entry: "entry-last2" });
  await until(page, `!${DIALOG}.open`);
  const root = `document.querySelector("sl-chat-thread").shadowRoot`;
  await until(page, `${root}.textContent.includes("The second way")`);
  assert.equal(
    await page.evaluate(`${root}.textContent.includes("The first way")`),
    false,
    "the thread shows the branch moved to",
  );
  await until(
    page,
    `document.querySelector('#branches .branch-row[aria-current="true"]')?.dataset.last === "entry-last2"`,
  );
});

test("with the open branch empty, as after an edit of the first message came back, one earlier branch enables the button, and B, its row, and a reload reach it", async (t) => {
  const { api, page } = await open(
    t,
    (api) => {
      api.sessions = [summary(1, { last: "entry-last1" })];
      api.threads.set(id(1), [user("entry-u1", "The first way")]);
      api.branches.set(id(1), [branch(1)]);
      api.branchThreads.set("entry-last1", [user("entry-u1", "The first way")]);
    },
    { path: `?session=${id(1)}` },
  );
  const root = `document.querySelector("sl-chat-thread").shadowRoot`;
  const showsFirst = `${root}.textContent.includes("The first way")`;
  await waitFor(() => api.streams > 0, "the event stream");
  await until(page, showsFirst);
  assert.equal((await button(page)).disabled, true, "the open branch alone leaves it disabled");
  const moveAway = () => {
    api.threads.set(id(1), []);
    api.branches.set(id(1), [branch(1)]);
    api.update(summary(1, { title: "", last: undefined }));
  };
  const enabled = `!document.querySelector("${BUTTON}").disabled`;
  const listed = `document.querySelectorAll("#branches .branch-row").length === 1`;

  moveAway();
  await until(page, `!(${showsFirst})`);
  for (const reloaded of [false, true]) {
    if (reloaded) await page.goto(await page.evaluate(`location.href`));
    await until(page, `${listed} && ${enabled}`);
    await until(page, `document.querySelector("${BUTTON}").hasAttribute("aria-keyshortcuts")`);
    assert.deepEqual(await button(page), { disabled: false, count: "1", keys: "B" });
    assert.equal(
      await page.evaluate(`document.querySelector("${BUTTON}").getAttribute("aria-description")`),
      "1 branch",
    );
  }
  await page.evaluate(`document.activeElement.blur()`);
  await press(page, "b");
  await until(page, `${DIALOG}.matches(":modal")`);
  assert.equal(
    await focusedRow(page),
    "branches-title",
    "with none current it opens on its heading",
  );
  assert.deepEqual(
    (await rows(page)).map(({ text, current, disabled }) => ({ text, current, disabled })),
    [{ text: "Branch 1", current: false, disabled: false }],
  );
  await clickOn(page, `document.querySelector("#branches .branch-row")`);
  await waitFor(() => posts(api).length === 1, "the move");
  assert.deepEqual(posts(api)[0]?.body, { entry: "entry-last1" });
  await until(page, `!${DIALOG}.open && ${showsFirst}`);
  await until(page, `document.querySelector("${BUTTON}").disabled`);
});

test("choosing the current row only closes the dialog", async (t) => {
  const { api, page } = await open(
    t,
    (api) => {
      api.sessions = [summary(1, { branches: 2, last: "entry-last1" })];
      api.branches.set(id(1), [branch(1, { current: true }), branch(2)]);
    },
    { path: `?session=${id(1)}` },
  );
  await until(page, `document.querySelectorAll("#branches .branch-row").length === 2`);
  await page.evaluate(`document.body.focus()`);
  await press(page, "b");
  await until(page, `${DIALOG}.matches(":modal")`);
  assert.equal(await focusedRow(page), "entry-last1");
  await press(page, "Enter");
  await until(page, `!${DIALOG}.open`);
  await settle();
  assert.equal(posts(api).length, 0, "no move is posted");
});

test("every row is disabled while the answer runs, the dialog opening on its heading, until it is done", async (t) => {
  const { api, page } = await open(
    t,
    (api) => {
      api.sessions = [summary(1, { branches: 2, state: "running", last: "entry-last1" })];
      api.branches.set(id(1), [branch(1, { current: true }), branch(2)]);
    },
    { path: `?session=${id(1)}` },
  );
  await waitFor(() => api.streams > 0, "the event stream");
  await until(page, `document.querySelectorAll("#branches .branch-row").length === 2`);
  await page.evaluate(`document.body.focus()`);
  await press(page, "b");
  await until(page, `${DIALOG}.matches(":modal")`);
  assert.deepEqual(
    (await rows(page)).map(({ disabled }) => disabled),
    [true, true],
  );
  assert.equal(await focusedRow(page), "branches-title", "the dialog opens on its heading");
  await clickOn(page, `document.querySelector('#branches .branch-row[data-last="entry-last2"]')`);
  await settle();
  assert.equal(posts(api).length, 0, "a disabled row posts nothing");
  assert.equal(await page.evaluate(`${DIALOG}.open`), true);
  api.update(summary(1, { branches: 2, last: "entry-last1" }));
  await until(
    page,
    `[...document.querySelectorAll("#branches .branch-row")].every((r) => !r.disabled)`,
  );
});

for (const width of [1280, 390]) {
  test(`at ${width}px 30 branches of messages past 200 characters scroll inside the dialog's body, nothing sideways`, async (t) => {
    const text = (n: number) =>
      `Branch ${n}: ${"rework the session store so that every branch keeps its own path ".repeat(4)}`;
    const many = Array.from({ length: 30 }, (_, i) =>
      branch(i + 1, { text: text(i + 1), current: i === 17 }),
    );
    const { api, page } = await open(
      t,
      (api) => {
        api.sessions = [summary(1, { branches: 30, last: many[17]?.last })];
        api.branches.set(id(1), many);
      },
      { path: `?session=${id(1)}`, width, height: width === 390 ? 844 : 800 },
    );
    await waitFor(() => reads(api).length > 0, "the branches' read");
    await until(page, `document.querySelectorAll("#branches .branch-row").length === 30`);
    await page.evaluate(`document.body.focus()`);
    await press(page, "b");
    await until(page, `${DIALOG}.matches(":modal")`);
    assert.equal(await focusedRow(page), many[17]?.last);
    assert.deepEqual(
      await page.evaluate(`(() => {
        const dialog = document.querySelector("#branches");
        const body = dialog.querySelector(".dialog-body");
        const texts = [...dialog.querySelectorAll(".branch-text")];
        const line = parseFloat(getComputedStyle(texts[0]).lineHeight);
        const header = dialog.querySelector(".dialog-header").getBoundingClientRect();
        return {
          bodyScrolls: body.scrollHeight > body.clientHeight,
          dialogInView: dialog.getBoundingClientRect().bottom <= innerHeight && header.top >= 0,
          dialogSideways: dialog.scrollWidth > dialog.clientWidth || body.scrollWidth > body.clientWidth,
          pageSideways: document.documentElement.scrollWidth > innerWidth,
          oneLine: texts.every((t) => t.getBoundingClientRect().height < 2 * line),
          titled: texts.every((t) => t.parentElement.title === t.textContent && t.textContent.length > 200),
          currentInView: (() => {
            const at = document.activeElement.getBoundingClientRect();
            const box = body.getBoundingClientRect();
            return at.top >= box.top && at.bottom <= box.bottom;
          })(),
        };
      })()`),
      {
        bodyScrolls: true,
        dialogInView: true,
        dialogSideways: false,
        pageSideways: false,
        oneLine: true,
        titled: true,
        currentInView: true,
      },
    );
  });
}

test("at 390px two two-digit counts beside a 40-character model alias keep the toolbar one row, the network shown whole, nothing sideways", async (t) => {
  const longest = "a-model-alias-that-runs-forty-characters";
  assert.equal(longest.length, 40);
  const { api, page } = await open(
    t,
    (api) => {
      api.models = [longest, "agent"].map((name) => alias(name));
      api.sessions = [
        summary(1, { branches: 12, artifacts: 50, settings: { model: longest, network: false } }),
      ];
      api.branches.set(
        id(1),
        Array.from({ length: 12 }, (_, i) => branch(i + 1, { current: i === 0 })),
      );
    },
    { path: `?session=${id(1)}`, width: 390, height: 844 },
  );
  await waitFor(() => api.streams > 0, "the event stream");
  await until(
    page,
    `document.querySelector(".session-indicator-text")?.textContent === ${JSON.stringify(longest)}`,
  );
  assert.deepEqual(await button(page), { disabled: false, count: "12", keys: "B" });
  assert.deepEqual(
    await page.evaluate(`(() => {
      const toolbar = document.querySelector(".chat-toolbar");
      const at = (s) => document.querySelector(s).getBoundingClientRect();
      const tops = [at(".session-indicators"), at("${BUTTON}"), at(".session-settings-button")]
        .map((r) => Math.round(r.top + r.height / 2));
      return {
        oneRow: new Set(tops).size === 1 && toolbar.getBoundingClientRect().height < 2 * at("${BUTTON}").height,
        inside: at(".session-settings-button").right <= toolbar.getBoundingClientRect().right,
        aliasCut: (() => {
          const text = document.querySelector(".session-indicator-text");
          return text.scrollWidth > text.clientWidth;
        })(),
        networkShown: (() => {
          const text = document.querySelector('[data-setting="network"] .session-indicator-text');
          const [word, row] = [text.getBoundingClientRect(), at(".session-indicators")];
          return text.textContent === "Off" && text.scrollWidth <= text.clientWidth && word.right <= row.right;
        })(),
        aliasShown: at('[data-setting="model"] .session-indicator-text').width > 48,
        apart: at("${BUTTON}").right < at(".artifacts-button").left &&
          at(".branches-count").right < at(".artifacts-button").left &&
          at(".artifacts-count").right < at(".session-settings-button").left,
        countsShown: [".branches-count", ".artifacts-count"].every(
          (s) => at(s).top >= document.querySelector("main").getBoundingClientRect().top),
        countWhole: at(".branches-count").height < 1.5 * parseFloat(getComputedStyle(document.querySelector(".branches-count")).lineHeight),
        pageSideways: document.documentElement.scrollWidth > innerWidth,
        workSideways: document.querySelector(".chat-work").scrollWidth > document.querySelector(".chat-work").clientWidth,
      };
    })()`),
    {
      oneRow: true,
      inside: true,
      aliasCut: true,
      networkShown: true,
      countsShown: true,
      aliasShown: true,
      apart: true,
      countWhole: true,
      pageSideways: false,
      workSideways: false,
    },
  );
});
