// The chat view's cases' shared setup: the sessions' ids and summaries, the built app opened over a
// FixtureAPI at a viewport's size, a wait on the fixture's own state, and the Session settings
// button and its dialog, opened once its rules are read.

import { until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { AppConfig } from "../../../src/config.ts";
import type { Summary } from "../../../src/services/api.ts";
import { FixtureAPI } from "./api.ts";
import { click, mounted, press } from "./app.ts";
import { CONFIG, serveBuild } from "./build.ts";
import type { Served } from "./build.ts";

/** The id of session `n`, a UUIDv7. */
export const id = (n: number): string => `01a25b41-0000-7000-8000-${String(n).padStart(12, "0")}`;

/** Session `n`'s summary, done and titled `Session n`, with a new session's settings, with
 * `fields` over it. */
export const summary = (n: number, fields: Partial<Summary> = {}): Summary => ({
  id: id(n),
  title: `Session ${n}`,
  state: "done",
  activity: new Date(Date.UTC(2026, 11, 9, 9, n)).toISOString(),
  waiting: 0,
  settings: { model: "agent", network: false },
  branches: 1,
  last: "entry-last",
  artifacts: 0,
  ...fields,
});

/** An open chat view: the fixture behind it, the build's server, and the page. */
export interface Fixture {
  api: FixtureAPI;
  served: Served;
  page: Page;
}

/** Where a case opens the view: the path under the base, the viewport, 1280 by 800 unset, and the
 * config the shell writes, build.ts's CONFIG unset. */
export interface Place {
  path?: string;
  width?: number;
  height?: number;
  config?: AppConfig;
}

/** Opens the build over a new FixtureAPI that `setup` fills, at `place`, with reduced motion,
 * closing the page and the server when `t` ends; resolves once the chat view is mounted, its
 * components are defined, and its composer shows, unless `setup` holds the skills. */
export async function openChat(
  browser: Browser,
  t: { after(fn: () => Promise<void>): void },
  setup: (api: FixtureAPI) => void,
  place: Place = {},
): Promise<Fixture> {
  const api = new FixtureAPI();
  setup(api);
  const served = await serveBuild({ api: api.handler, config: place.config ?? CONFIG });
  const page = await browser.open("about:blank");
  t.after(async () => {
    await page.close();
    await served.stop();
  });
  const { width = 1280, height = 800 } = place;
  await page.cdp("Emulation.setEmulatedMedia", {
    features: [{ name: "prefers-reduced-motion", value: "reduce" }],
  });
  await page.cdp("Emulation.setDeviceMetricsOverride", {
    width,
    height,
    deviceScaleFactor: 1,
    mobile: false,
  });
  await page.goto(`${served.origin}${served.base}${place.path ?? ""}`);
  await mounted(page, "app-chat");
  await until(
    page,
    `["sl-drawer", "sl-chat-thread", "sl-call-decisions"].every((tag) => customElements.get(tag))`,
  );
  if (!api.holdSkills) {
    await until(page, `document.querySelector("sl-composer").ariaBusy === null`);
  }
  return { api, served, page };
}

/** Resolves once `condition`, a check of the fixture's state, holds, polling it for 5 seconds;
 * rejects naming `what` when it never does. */
export async function waitFor(condition: () => boolean, what = "the condition"): Promise<void> {
  const deadline = Date.now() + 5000;
  while (!condition()) {
    if (Date.now() > deadline) throw new Error(`timed out waiting for ${what}`);
    await new Promise((resolve) => setTimeout(resolve, 20));
  }
}

/** The Session settings button. */
export const SETTINGS_BUTTON = ".session-settings-button";

/** Opens the Session settings dialog with its button, as a mouse does, resolving once it is
 * modal and its Rules section shows the rules read, or No rules. */
export async function openSettings(page: Page): Promise<void> {
  await click(page, SETTINGS_BUTTON);
  await until(page, `document.querySelector("#session-settings").matches(":modal")`);
  await until(
    page,
    `document.querySelector("#session-settings .session-rule, #session-settings .session-rules-none:not([hidden])")`,
  );
}

/** Closes the Session settings dialog with Escape, resolving once it is closed. */
export async function closeSettings(page: Page): Promise<void> {
  await press(page, "Escape");
  await until(page, `!document.querySelector("#session-settings").open`);
}

/** What the toolbar's indicators show: each one's drawn text, and what a screen reader reads of
 * them all. */
export interface Indicators {
  shown: string[];
  reading: string;
}

/** The toolbar's indicators. */
export const indicators = (page: Page): Promise<Indicators> =>
  page.evaluate(`(() => {
    const all = [...document.querySelectorAll(".chat-toolbar .session-indicator")];
    return {
      shown: all.map((el) => el.querySelector(".session-indicator-text")?.textContent ?? ""),
      reading: all.map((el) => el.querySelector(".visually-hidden")?.textContent ?? "").join(""),
    };
  })()`);

/** Resolves once a screen reader reads the toolbar's indicators as `reading`. */
export const indicated = (page: Page, reading: string): Promise<void> =>
  until(
    page,
    `[...document.querySelectorAll(".chat-toolbar .session-indicator .visually-hidden")].map((el) => el.textContent).join("") === ${JSON.stringify(reading)}`,
  );
