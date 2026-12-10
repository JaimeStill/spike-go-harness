// The header's store label behind a fixture of the lab's API (support/api.ts): the backend the
// shell's config names, JSONL or PostgreSQL, as read-only text after the title, with no role, no
// tab stop, and not in the accent; its box the same whether its value is shown or not, so its
// arrival moves nothing; and at 390px and 1280px, with PostgreSQL and a waiting session's count,
// the header one row, the label whole on one line, and nothing scrolling sideways.

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import { launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { StoreBackend } from "../../src/config.ts";
import type { FixtureAPI } from "./support/api.ts";
import { press } from "./support/app.ts";
import { openChat, summary } from "./support/chat.ts";
import type { Fixture, Place } from "./support/chat.ts";

let browser: Browser;

before(async () => {
  browser = await launch();
});
after(async () => {
  await browser?.close();
});

const LABEL = "body > header > .store-label";

const open = (
  t: { after(fn: () => Promise<void>): void },
  store: StoreBackend,
  setup: (api: FixtureAPI) => void = () => {},
  place: Place = {},
): Promise<Fixture> =>
  openChat(browser, t, setup, { ...place, config: { apiBase: "/api/", store } });

const shown = (page: Page): Promise<unknown> =>
  until(page, `document.querySelector("${LABEL} > :not([aria-hidden])")`);

for (const [store, text] of [
  ["jsonl", "JSONL"],
  ["postgres", "PostgreSQL"],
] as const) {
  test(`the header names the ${text} backend after the title as read-only text, with no role, no tab stop, and not in the accent`, async (t) => {
    const { page } = await open(t, store);
    await shown(page);
    const label: {
      after: string;
      shown: string[];
      read: string;
      role: boolean;
      focusable: boolean;
      accent: boolean;
    } = await page.evaluate(`(() => {
      const label = document.querySelector("${LABEL}");
      const probe = document.createElement("span");
      probe.style.color = "var(--color-accent)";
      label.append(probe);
      const accent = getComputedStyle(probe).color === getComputedStyle(label).color;
      probe.remove();
      return {
        after: label.previousElementSibling.localName,
        shown: [...label.children].filter((el) => el.checkVisibility({ visibilityProperty: true }))
          .map((el) => el.textContent),
        read: [...label.children].filter((el) => !el.hasAttribute("aria-hidden"))
          .map((el) => el.textContent).join(""),
        role: label.hasAttribute("role") || [...label.children].some((el) => el.hasAttribute("role")),
        focusable: label.tabIndex >= 0 || !!label.querySelector("[tabindex], a, button, input"),
        accent,
      };
    })()`);
    assert.deepEqual(label, {
      after: "h1",
      shown: [text],
      read: text,
      role: false,
      focusable: false,
      accent: false,
    });
    await page.evaluate(`document.activeElement?.blur()`);
    await press(page, "Tab");
    assert.equal(
      await page.evaluate(`document.activeElement.id`),
      "sessions-button",
      "Tab passes over the label to the Sessions button",
    );
  });
}

test("the label's box is the same with its value hidden, as before the config is read, and shown, and nothing beside it moves", async (t) => {
  for (const store of ["jsonl", "postgres"] as const) {
    const { page } = await open(t, store, () => {}, { width: 390 });
    await shown(page);
    const boxes = (): Promise<number[][]> =>
      page.evaluate(`[document.querySelector("body > header > h1"), document.querySelector("${LABEL}"),
        document.querySelector("body > header > .header-actions")].map((el) => {
          const r = el.getBoundingClientRect();
          return [r.left, r.top, r.width, r.height];
        })`);
    const arrived = await boxes();
    await page.evaluate(
      `document.querySelectorAll("${LABEL} > *").forEach((el) => el.setAttribute("aria-hidden", "true"))`,
    );
    assert.deepEqual(await boxes(), arrived, `${store}: the header holds its layout`);
  }
});

test("at 390px and 1280px the header with PostgreSQL and a waiting session's count is one row, the label whole on one line, and nothing scrolls sideways", async (t) => {
  for (const width of [390, 1280]) {
    const { page } = await open(
      t,
      "postgres",
      (api) => {
        api.sessions = [summary(1, { state: "waiting", waiting: 1 })];
      },
      { width, height: 700 },
    );
    await shown(page);
    await until(page, `!document.querySelector(".sessions-count").hidden`);
    const layout: { boxes: number[][]; lines: number; sideways: number } =
      await page.evaluate(`(() => {
      const mid = (el) => { const r = el.getBoundingClientRect(); return [Math.round(r.top), Math.round(r.bottom)]; };
      const header = document.querySelector("body > header");
      const label = document.querySelector("${LABEL}");
      return {
        boxes: [header.querySelector("h1"), label, ...header.querySelectorAll(".header-actions > button")].map(mid),
        lines: Math.round(label.getBoundingClientRect().height / parseFloat(getComputedStyle(label).lineHeight)),
        sideways: document.documentElement.scrollWidth - document.documentElement.clientWidth,
      };
    })()`);
    const oneRow = layout.boxes.every(([top = 0, bottom = 0]) =>
      layout.boxes.every(
        ([otherTop = 0, otherBottom = 0]) => top < otherBottom && bottom > otherTop,
      ),
    );
    assert.ok(oneRow, `${width}px: the header is one row: ${layout.boxes.join(", ")}`);
    assert.equal(layout.lines, 1, `${width}px: the label is one line`);
    assert.equal(layout.sideways, 0, `${width}px: nothing scrolls sideways`);
  }
});
