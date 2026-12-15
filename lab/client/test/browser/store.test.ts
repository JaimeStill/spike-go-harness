// The store backend in Settings behind a fixture of the lab's API (support/api.ts): the Settings
// dialog names the backend the shell's config names, Store and JSONL or PostgreSQL, after the
// reader's preferences, as read-only text with no role, no tab stop, and not in the accent, its
// value's box the same shown or hidden, so its arrival moves nothing; the header names no backend;
// and at 390px and 1280px, with PostgreSQL and a waiting session's count, the header is one row
// with the title whole, and the open Settings dialog scrolls nothing sideways.

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import { launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { StoreBackend } from "../../src/config.ts";
import type { FixtureAPI } from "./support/api.ts";
import { press } from "./support/app.ts";
import { CONFIG } from "./support/build.ts";
import { openChat, summary } from "./support/chat.ts";
import type { Fixture, Place } from "./support/chat.ts";

let browser: Browser;

before(async () => {
  browser = await launch();
});
after(async () => {
  await browser?.close();
});

const ROW = "#settings > .dialog-body > .settings-store-row";
const VALUE = `${ROW} > .settings-store`;

const open = async (
  t: { after(fn: () => Promise<void>): void },
  store: StoreBackend,
  setup: (api: FixtureAPI) => void = () => {},
  place: Place = {},
): Promise<Fixture> => {
  const fixture = await openChat(browser, t, setup, {
    ...place,
    config: { ...CONFIG, store },
  });
  await until(fixture.page, `document.querySelector("${VALUE} > :not([aria-hidden])")`);
  await fixture.page.evaluate(`customElements.whenDefined("sl-settings")`);
  return fixture;
};

const openSettings = async (page: Page): Promise<void> => {
  await page.evaluate(`document.activeElement?.blur()`);
  await press(page, "s");
  await until(page, `document.querySelector("#settings").matches(":modal")`);
};

for (const [store, text] of [
  ["jsonl", "JSONL"],
  ["postgres", "PostgreSQL"],
] as const) {
  test(`Settings shows Store with ${text} after the preferences, as read-only text with no role, no tab stop, and not in the accent`, async (t) => {
    const { page } = await open(t, store);
    await openSettings(page);
    const row: {
      after: string;
      name: string;
      shown: string[];
      read: string;
      role: boolean;
      focusable: boolean;
      controls: boolean;
      accent: boolean;
    } = await page.evaluate(`(() => {
      const row = document.querySelector("${ROW}");
      const value = document.querySelector("${VALUE}");
      const probe = document.createElement("span");
      probe.style.color = "var(--color-accent)";
      row.append(probe);
      const accent = getComputedStyle(probe).color;
      probe.remove();
      const all = [row, ...row.querySelectorAll("*")];
      return {
        after: row.previousElementSibling.localName,
        name: row.querySelector(".head-name").textContent,
        shown: [...value.children].filter((el) => el.checkVisibility({ visibilityProperty: true }))
          .map((el) => el.textContent),
        read: [...value.children].filter((el) => !el.hasAttribute("aria-hidden"))
          .map((el) => el.textContent).join(""),
        role: all.some((el) => el.hasAttribute("role")),
        focusable: all.some((el) => el.tabIndex >= 0),
        controls: !!row.querySelector("input, select, textarea, button, a, [contenteditable]"),
        accent: all.some((el) => getComputedStyle(el).color === accent),
      };
    })()`);
    assert.deepEqual(row, {
      after: "sl-settings",
      name: "Store",
      shown: [text],
      read: text,
      role: false,
      focusable: false,
      controls: false,
      accent: false,
    });
  });
}

test("the header names no backend, for either config", async (t) => {
  for (const store of ["jsonl", "postgres"] as const) {
    const { page } = await open(t, store);
    const header: { text: string; slots: number } = await page.evaluate(`(() => {
      const header = document.querySelector("body > header");
      return { text: header.textContent, slots: header.querySelectorAll("[data-store]").length };
    })()`);
    assert.equal(header.slots, 0, `${store}: the header holds no store slot`);
    for (const label of ["JSONL", "PostgreSQL", "Store"]) {
      assert.ok(!header.text.includes(label), `${store}: the header doesn't read ${label}`);
    }
  }
});

test("the Store value's box is the same with its value hidden, as before the config is read, and shown, and nothing beside it moves", async (t) => {
  for (const store of ["jsonl", "postgres"] as const) {
    const { page } = await open(t, store, () => {}, { width: 390 });
    await openSettings(page);
    const boxes = (): Promise<number[][]> =>
      page.evaluate(`[document.querySelector("${ROW}"), document.querySelector("${ROW} > .head-name"),
        document.querySelector("${VALUE}")].map((el) => {
          const r = el.getBoundingClientRect();
          return [r.left, r.top, r.width, r.height];
        })`);
    const arrived = await boxes();
    await page.evaluate(
      `document.querySelectorAll("${VALUE} > *").forEach((el) => el.setAttribute("aria-hidden", "true"))`,
    );
    assert.deepEqual(await boxes(), arrived, `${store}: the row holds its layout`);
  }
});

test("at 390px and 1280px, with PostgreSQL and a waiting session's count, the header is one row with the title whole, and Settings scrolls nothing sideways", async (t) => {
  for (const width of [390, 1280]) {
    const { page } = await open(
      t,
      "postgres",
      (api) => {
        api.sessions = [summary(1, { state: "waiting", waiting: 1 })];
      },
      { width, height: 700 },
    );
    await until(page, `!document.querySelector(".sessions-count").hidden`);
    const header: { boxes: number[][]; cut: number; sideways: number } =
      await page.evaluate(`(() => {
      const mid = (el) => { const r = el.getBoundingClientRect(); return [Math.round(r.top), Math.round(r.bottom)]; };
      const header = document.querySelector("body > header");
      const title = header.querySelector("h1");
      return {
        boxes: [title, ...header.querySelectorAll(".header-actions > button")].map(mid),
        cut: title.scrollWidth - title.clientWidth,
        sideways: document.documentElement.scrollWidth - document.documentElement.clientWidth,
      };
    })()`);
    const oneRow = header.boxes.every(([top = 0, bottom = 0]) =>
      header.boxes.every(
        ([otherTop = 0, otherBottom = 0]) => top < otherBottom && bottom > otherTop,
      ),
    );
    assert.ok(oneRow, `${width}px: the header is one row: ${header.boxes.join(", ")}`);
    assert.equal(header.cut, 0, `${width}px: harness-lab is whole`);
    assert.equal(header.sideways, 0, `${width}px: the page scrolls nothing sideways`);

    await openSettings(page);
    const settings: { body: number; dialog: number; page: number; lines: number } =
      await page.evaluate(`(() => {
      const dialog = document.querySelector("#settings");
      const body = dialog.querySelector(".dialog-body");
      const value = document.querySelector("${VALUE}");
      return {
        body: body.scrollWidth - body.clientWidth,
        dialog: dialog.scrollWidth - dialog.clientWidth,
        page: document.documentElement.scrollWidth - document.documentElement.clientWidth,
        lines: Math.round(value.getBoundingClientRect().height / parseFloat(getComputedStyle(value).lineHeight)),
      };
    })()`);
    assert.deepEqual(
      settings,
      { body: 0, dialog: 0, page: 0, lines: 1 },
      `${width}px: Settings scrolls nothing sideways, its Store value on one line`,
    );
  }
});
