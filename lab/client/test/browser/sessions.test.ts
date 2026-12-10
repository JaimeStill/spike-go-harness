// The Sessions pane behind a fixture of the lab's API (support/api.ts): a fork's row reads Fork
// before its state and time, and any other row doesn't; the pane's top is one row of New session
// then Delete, as words by default and as the plus-16 and trash-16 glyphs alone under
// ?actions=glyphs, named New session and Delete session, with no hint and no key; Delete is
// disabled while no session is open or its answer runs; its dialog opens on its heading, Close at
// its header's end, asks Delete "<title>"? over Cancel then a red Delete, and Cancel, Close, or
// Escape close it with nothing sent;
// Delete sends the DELETE and leaves the empty New session view, ?actions= kept; a 409 shows as the
// alert, the session kept open; the stream's deletion drops the row on every page and empties a
// page that has the session open; and at 390px and 1280px, 40 forks with long titles, and a title
// past 200 characters in the dialog, scroll nothing sideways.

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import plus from "@standards-lab/web-icons/octicon/plus-16";
import trash from "@standards-lab/web-icons/octicon/trash-16";
import x from "@standards-lab/web-icons/octicon/x-16";
import { launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { Item } from "../../src/services/api.ts";
import type { FixtureAPI } from "./support/api.ts";
import { click, mounted, press } from "./support/app.ts";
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

const DELETE = ".sessions-delete > button";
const DIALOG = `document.querySelector("#delete-session")`;

const user = (n: number, text: string): Item => ({
  type: "message",
  id: `entry-u${n}`,
  role: "user",
  content: [{ type: "input_text", text }],
});

const deletes = (api: FixtureAPI) => api.log.filter((r) => r.method === "DELETE");

const settle = () => new Promise((done) => setTimeout(done, 300));

const streamOpen = (fixture: Fixture) => waitFor(() => fixture.api.streams > 0, "the event stream");

const query = (page: Page): Promise<Record<string, string>> =>
  page.evaluate(`Object.fromEntries(new URLSearchParams(location.search))`);

const opened = (
  t: { after(fn: () => Promise<void>): void },
  fields: Parameters<typeof summary>[1] = {},
  search = "",
  place: Place = {},
): Promise<Fixture> =>
  open(
    t,
    (api) => {
      api.sessions = [summary(1, fields), summary(2)];
      api.threads.set(id(1), [user(1, "First question")]);
    },
    { path: `?session=${id(1)}${search}`, ...place },
  );

const openDialog = async (page: Page): Promise<void> => {
  await until(page, `!document.querySelector("${DELETE}").disabled`);
  await click(page, DELETE);
  await until(page, `${DIALOG}.matches(":modal")`);
};

interface Action {
  name: string;
  text: string;
  icon: string | null;
  hint: boolean;
  keys: boolean;
}

const actions = (page: Page): Promise<Action[]> =>
  page.evaluate(`[...document.querySelectorAll(".sessions-actions > button, .sessions-delete > button")].map((button) => {
    const svgs = button.querySelectorAll("svg");
    const icon = svgs.length === 1 ? svgs[0].outerHTML : svgs.length === 0 ? null : "several";
    return {
      name: button.getAttribute("aria-label") ?? button.textContent.trim(),
      text: button.textContent.trim(),
      icon,
      hint: button.hasAttribute("interestfor"),
      keys: button.hasAttribute("data-keys") || button.hasAttribute("aria-keyshortcuts"),
    };
  })`);

const svgOf = (page: Page, markup: string): Promise<string> =>
  page.evaluate(`(() => {
    const template = document.createElement("template");
    template.innerHTML = ${JSON.stringify(markup)};
    return template.content.firstElementChild.outerHTML;
  })()`);

test("a fork's row reads Fork before its state and time, and a row without an origin doesn't", async (t) => {
  const { page } = await open(t, (api) => {
    api.sessions = [summary(1), summary(2, { origin: { session: id(1), entry: "entry-u1" } })];
  });
  await until(page, `document.querySelectorAll(".session-row").length === 2`);
  const metas: Record<string, string> = await page.evaluate(`Object.fromEntries(
    [...document.querySelectorAll(".session-row")].map((row) => [
      row.dataset.id,
      row.querySelector(".session-meta").innerText.replace(/\\s+/g, " ").trim(),
    ]))`);
  const time = (n: number): Promise<string> =>
    page.evaluate(`document.querySelector('.session-row[data-id="${id(n)}"] time').textContent`);
  assert.equal(metas[id(2)], `Fork · Done ${await time(2)}`);
  assert.equal(metas[id(1)], `Done ${await time(1)}`);
});

test("in words, the default, the pane's top is one row of the text buttons New session then Delete, with no hint and no key", async (t) => {
  const { page } = await opened(t);
  await until(page, `document.querySelectorAll(".session-row").length === 2`);
  const none = { icon: null, hint: false, keys: false };
  assert.deepEqual(await actions(page), [
    { name: "New session", text: "New session", ...none },
    { name: "Delete", text: "Delete", ...none },
  ]);
  const row: { tops: boolean; before: boolean } = await page.evaluate(`(() => {
    const [fresh, del] = document.querySelectorAll(".sessions-actions > button, .sessions-delete > button");
    const a = fresh.getBoundingClientRect();
    const b = del.getBoundingClientRect();
    return {
      tops: Math.abs(a.top - b.top) < 1,
      before: a.right <= b.left,
    };
  })()`);
  assert.deepEqual(row, { tops: true, before: true }, "New session then Delete, on one row");
});

test("in glyphs, New session is plus-16 and Delete trash-16, each its glyph alone, named New session and Delete session, with no hint", async (t) => {
  const { page } = await opened(t, {}, "&actions=glyphs");
  await until(page, `document.querySelectorAll(".session-row").length === 2`);
  const none = { text: "", hint: false, keys: false };
  assert.deepEqual(await actions(page), [
    { name: "New session", icon: await svgOf(page, plus), ...none },
    { name: "Delete session", icon: await svgOf(page, trash), ...none },
  ]);
  assert.equal(
    await page.evaluate(
      `document.querySelectorAll(".sessions-pane [popover]:not(#delete-session [popover])").length`,
    ),
    0,
    "the pane's buttons have no hint",
  );
});

test("Delete is disabled with no session open and while the open session's answer runs", async (t) => {
  const fixture = await opened(t, { state: "running" });
  const { api, page } = fixture;
  await streamOpen(fixture);
  await until(page, `document.querySelectorAll(".session-row").length === 2`);
  await settle();
  assert.equal(await page.evaluate(`document.querySelector("${DELETE}").disabled`), true);
  api.update(summary(1));
  await until(page, `!document.querySelector("${DELETE}").disabled`);
  api.update(summary(1, { state: "running" }));
  await until(page, `document.querySelector("${DELETE}").disabled`);
  api.update(summary(1, { state: "waiting" }));
  await until(page, `!document.querySelector("${DELETE}").disabled`);

  await click(page, ".sessions-new");
  await until(page, `!new URLSearchParams(location.search).has("session")`);
  assert.equal(await page.evaluate(`document.querySelector("${DELETE}").disabled`), true);
});

test("the dialog opens on its heading, Close at its header's end, asks to delete the session by its title over Cancel then a red Delete, and Cancel, Close, and Escape close it with nothing sent", async (t) => {
  const fixture = await opened(t);
  const { api, page } = fixture;
  await openDialog(page);
  const shown: {
    heading: string;
    focus: string;
    autofocus: boolean;
    text: string;
    header: string[];
    close: { name: string; glyph: string; keys: string; hint: string; command: string };
    controls: string[];
    red: boolean;
  } = await page.evaluate(`(() => {
    const dialog = ${DIALOG};
    const heading = dialog.querySelector(".dialog-header > h2");
    const close = dialog.querySelector(".dialog-header > button");
    return {
      heading: heading.textContent,
      focus: document.activeElement === heading ? "heading" : document.activeElement.textContent,
      autofocus: heading.autofocus && heading.tabIndex === -1 && !close.autofocus,
      text: dialog.querySelector(".dialog-body").textContent,
      header: [...dialog.querySelector(".dialog-header").children].map((el) => el.localName),
      close: {
        name: close.getAttribute("aria-label"),
        glyph: close.querySelector("svg").outerHTML,
        keys: close.querySelector("kbd").textContent,
        hint: document.getElementById(close.getAttribute("interestfor")).textContent,
        command: close.getAttribute("command") + " " + close.getAttribute("commandfor"),
      },
      controls: [...dialog.querySelectorAll(".dialog-actions > button")].map((b) => b.textContent),
      red: dialog.querySelector(".dialog-actions > button:last-child").matches(".button-red"),
    };
  })()`);
  assert.deepEqual(shown, {
    heading: "Delete session",
    focus: "heading",
    autofocus: true,
    text: 'Delete "Session 1"? Its forks stay.',
    header: ["h2", "button", "div"],
    close: {
      name: "Close",
      glyph: await svgOf(page, x),
      keys: "Esc",
      hint: "Close",
      command: "close delete-session",
    },
    controls: ["Cancel", "Delete"],
    red: true,
  });

  await click(page, "#delete-session .dialog-actions > button:first-child");
  await until(page, `!${DIALOG}.open`);
  await openDialog(page);
  await click(page, "#delete-session .dialog-header > button");
  await until(page, `!${DIALOG}.open`);
  await openDialog(page);
  await press(page, "Escape");
  await until(page, `!${DIALOG}.open`);
  await settle();
  assert.equal(deletes(api).length, 0, "nothing is sent");
  assert.equal((await query(page)).session, id(1), "the session stays open");
});

test("Delete sends the DELETE and leaves the empty New session view, ?actions= kept", async (t) => {
  const fixture = await opened(t, {}, "&actions=glyphs");
  const { api, page } = fixture;
  await streamOpen(fixture);
  await openDialog(page);
  await click(page, "#delete-session .delete-session-confirm");
  await until(page, `!${DIALOG}.open`);
  await waitFor(() => deletes(api).length === 1, "the DELETE");
  assert.deepEqual(
    deletes(api).map(({ path, status }) => [path, status]),
    [[`sessions/${id(1)}`, 204]],
  );
  await until(page, `!new URLSearchParams(location.search).has("session")`);
  assert.deepEqual(await query(page), { actions: "glyphs" });
  await until(page, `!document.querySelector('.session-row[data-id="${id(1)}"]')`);
  const view: { items: number; current: number; disabled: boolean; problem: string } =
    await page.evaluate(`({
      items: document.querySelector("sl-chat-thread").shadowRoot.querySelectorAll(".thread > li").length,
      current: document.querySelectorAll('.session-row[aria-current="true"]').length,
      disabled: document.querySelector("${DELETE}").disabled,
      problem: document.querySelector(".chat-problem").textContent,
    })`);
  assert.deepEqual(view, { items: 0, current: 0, disabled: true, problem: "" });
});

test("a 409 shows as the alert, and the session stays open", async (t) => {
  const fixture = await opened(t);
  const { api, page } = fixture;
  await streamOpen(fixture);
  await openDialog(page);
  api.sessions = api.sessions.map((s) => (s.id === id(1) ? { ...s, state: "running" } : s));
  await click(page, "#delete-session .delete-session-confirm");
  await waitFor(() => deletes(api).length === 1, "the DELETE");
  await until(
    page,
    `document.querySelector(".chat-problem").textContent === "chat: the session's answer is running"`,
  );
  assert.equal((await query(page)).session, id(1));
  assert.equal(
    await page.evaluate(`document.querySelectorAll(".session-row").length`),
    2,
    "the row stays",
  );
});

test("the stream's deletion drops the row on every page, and moves a page with the session open to the empty view", async (t) => {
  const fixture = await opened(t, {}, "&actions=glyphs");
  const { api, served, page } = fixture;
  await streamOpen(fixture);
  const other = await browser.open(
    `${served.origin}${served.base}?session=${id(1)}&actions=glyphs`,
  );
  t.after(() => other.close());
  await mounted(other, "app-chat");
  await waitFor(() => api.streams > 1, "the second page's stream");
  await until(other, `document.querySelectorAll(".session-row").length === 2`);

  api.sessions = api.sessions.filter((s) => s.id !== id(2));
  api.publish("lab.session.deleted", id(2), { id: id(2) });
  for (const p of [page, other]) {
    await until(p, `document.querySelectorAll(".session-row").length === 1`);
    assert.equal((await query(p)).session, id(1), "a session not open stays open elsewhere");
  }

  await openDialog(page);
  await click(page, "#delete-session .delete-session-confirm");
  await until(other, `document.querySelectorAll(".session-row").length === 0`);
  await until(other, `!new URLSearchParams(location.search).has("session")`);
  assert.deepEqual(await query(other), { actions: "glyphs" });
  assert.equal(
    await other.evaluate(
      `document.querySelector("sl-chat-thread").shadowRoot.querySelectorAll(".thread > li").length`,
    ),
    0,
    "the other page shows the empty view",
  );
});

test("no key reaches Delete: D and the Delete key open nothing, send nothing, and Help lists no Delete", async (t) => {
  const fixture = await opened(t);
  const { api, page } = fixture;
  await streamOpen(fixture);
  await until(page, `!document.querySelector("${DELETE}").disabled`);
  await page.evaluate(`document.body.focus()`);
  await press(page, "d");
  await press(page, "Delete");
  await settle();
  assert.equal(await page.evaluate(`${DIALOG}.open`), false);
  assert.equal(deletes(api).length, 0);
  await press(page, "?");
  await until(page, `document.querySelector("sl-shortcuts").shadowRoot?.querySelector("tbody tr")`);
  const help: string = await page.evaluate(`document.querySelector("#help").innerText`);
  assert.doesNotMatch(help, /delete/i);
});

test("at 390px and 1280px, 40 forks with long titles and a dialog with a title past 200 characters scroll nothing sideways", async (t) => {
  const long = `${"A long first message about the harness and its sessions ".repeat(4)}${"x".repeat(60)}`;
  assert.ok(long.length > 200);
  for (const width of [390, 1280]) {
    const { page } = await open(
      t,
      (api) => {
        api.sessions = Array.from({ length: 40 }, (_, n) =>
          summary(n + 1, {
            title: `${n} ${long}`,
            ...(n % 2 ? { origin: { session: id(n), entry: "entry-u1" } } : {}),
          }),
        );
      },
      { path: `?session=${id(1)}`, width, height: 700 },
    );
    await until(page, `document.querySelectorAll(".session-row").length === 40`);
    if (width === 390) {
      await click(page, "#sessions-button");
      await until(page, `document.querySelector(".session-row")?.getClientRects().length > 0`);
    }
    const list: { sideways: number; listSideways: number; listScrolls: boolean; row: boolean } =
      await page.evaluate(`(() => {
        const root = document.documentElement;
        const list = document.querySelector(".sessions-list");
        const actions = document.querySelector(".sessions-actions").getBoundingClientRect();
        return {
          sideways: root.scrollWidth - root.clientWidth,
          listSideways: list.scrollWidth - list.clientWidth,
          listScrolls: list.scrollHeight > list.clientHeight,
          row: actions.top >= 0 && actions.bottom <= list.getBoundingClientRect().top,
        };
      })()`);
    assert.deepEqual(
      list,
      { sideways: 0, listSideways: 0, listScrolls: true, row: true },
      `${width}px: the list scrolls down only, its actions in view above it`,
    );
    await openDialog(page);
    const dialog: {
      sideways: number;
      dialogSideways: number;
      bodySideways: number;
      fits: boolean;
    } = await page.evaluate(`(() => {
        const root = document.documentElement;
        const dialog = ${DIALOG};
        const body = dialog.querySelector(".dialog-body");
        const box = dialog.getBoundingClientRect();
        return {
          sideways: root.scrollWidth - root.clientWidth,
          dialogSideways: dialog.scrollWidth - dialog.clientWidth,
          bodySideways: body.scrollWidth - body.clientWidth,
          fits: box.left >= 0 && box.right <= innerWidth,
        };
      })()`);
    assert.deepEqual(
      dialog,
      { sideways: 0, dialogSideways: 0, bodySideways: 0, fits: true },
      `${width}px: the dialog's long title wraps`,
    );
  }
});
