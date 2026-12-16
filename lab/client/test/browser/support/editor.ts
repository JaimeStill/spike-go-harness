// The artifact viewer and its editor, as the cases that edit an artifact drive them: the elements,
// as page expressions, the session's artifacts and the view opened on them, the presses and the
// typing a person makes, what the editor says and holds, and how it is laid out.

import assert from "node:assert/strict";

import { until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { Artifact, SessionState } from "../../../src/services/api.ts";
import type { FixtureAPI, Stored } from "./api.ts";
import { clickOn, press } from "./app.ts";
import { save, saving, versionsOf } from "./artifacts.ts";
import { id, openChat, summary, waitFor } from "./chat.ts";
import type { Fixture, Place } from "./chat.ts";

/** The thread's shadow root. */
export const THREAD = `document.querySelector("sl-chat-thread").shadowRoot`;

/** The viewer's dialog. */
export const VIEWER = `document.querySelector("#artifact")`;

/** The shadow root of what the viewer shows. */
export const CONTENT = `document.querySelector(".artifact-content")?.shadowRoot`;

/** The editor's field. */
export const FIELD = `document.querySelector(".artifact-field")`;

/** The editor's Save. */
export const SAVE = `document.querySelector(".artifact-save")`;

/** The editor's Discard. */
export const DISCARD = `document.querySelector(".artifact-discard")`;

/** The viewer's Edit. */
export const EDIT = `document.querySelector(".artifact-edit")`;

/** The editor's status line. */
export const STATUS = `document.querySelector(".artifact-status")`;

/** The viewer's Version select. */
export const SELECT = `document.querySelector(".artifact-version-field")`;

/** The most text that is shown and edited, in bytes. */
export const LIMIT = 500_000;

/** What the status line says last of a text that isn't saved. */
export const KEPT = "Your text is kept.";

/** A stored file of `body`, plain text unless `type` says otherwise. */
export const text = (body: string | Uint8Array<ArrayBuffer>, type = "text/plain"): Stored => ({
  type,
  body,
});

/** Gives session `n` the artifacts whose versions each of `lists` is, the newest first, and the thread
 * that saved them. */
export function hold(api: FixtureAPI, n: number, ...lists: [Artifact, ...Artifact[]][]): void {
  api.sessions = [
    ...api.sessions.filter((s) => s.id !== id(n)),
    summary(n, { artifacts: lists.length }),
  ];
  api.artifacts.set(
    id(n),
    lists.map((l) => versionsOf(...l)),
  );
  api.threads.set(
    id(n),
    lists.flatMap((l) => l.toReversed()).flatMap((a) => saving(a.entry, a)),
  );
}

/** Opens session 1 over a new fixture that `setup` fills, at `place`, resolving once the event stream
 * is open and the artifacts are listed. */
export async function openArtifacts(
  browser: Browser,
  t: { after(fn: () => Promise<void>): void },
  setup: (api: FixtureAPI) => void,
  place: Place = {},
): Promise<Fixture> {
  const fixture = await openChat(browser, t, setup, { path: `?session=${id(1)}`, ...place });
  await waitFor(() => fixture.api.streams > 0, "the event stream");
  await until(fixture.page, `document.querySelectorAll(".artifact-row").length > 0`);
  return fixture;
}

/** A setup of session 1 with one artifact at version 1, whose text is `body`. */
export const oneFile =
  (body: string | Uint8Array<ArrayBuffer>, name = "tides.md", type = "text/markdown") =>
  (api: FixtureAPI) =>
    hold(api, 1, [save(api, id(1), "entry-1", name, 1, text(body, type))]);

/** The Artifacts dialog's row of the artifact `name`. */
export const row = (name: string): string =>
  `document.querySelector('.artifact-row[data-name=${JSON.stringify(name)}]')`;

/** Whether the viewer has read what it shows, or shows the editor. */
export const settled = `${VIEWER}.open && (!!${FIELD} || !!document.querySelector(".artifact-note") ||
  ["ready", "error"].includes(document.querySelector(".artifact-content")?.state))`;

/** Opens the artifact `name` in the viewer, resolving once it is read. */
export async function view(page: Page, name = "tides.md"): Promise<void> {
  await page.evaluate(`${row(name)}.click()`);
  await until(page, settled);
}

/** Whether Edit shows. */
export const editable = `!${EDIT}.hidden && ${EDIT}.checkVisibility({ visibilityProperty: true })`;

/** Opens the artifact `name` in the viewer, then its editor with Edit. */
export async function edit(page: Page, name = "tides.md"): Promise<void> {
  await view(page, name);
  await until(page, editable);
  await clickOn(page, EDIT);
  await until(page, `document.activeElement === ${FIELD}`);
}

/** Puts `value` in the field as a paste over all of it does. */
export const write = (page: Page, value: string): Promise<void> =>
  page.evaluate(`(() => {
    const field = ${FIELD};
    field.value = ${JSON.stringify(value)};
    field.dispatchEvent(new InputEvent("input", { bubbles: true }));
  })()`);

/** The field's text. */
export const held = (page: Page): Promise<string> => page.evaluate(`${FIELD}.value`);

/** Resolves once the status line reads `said`. */
export const says = (page: Page, said: string): Promise<unknown> =>
  until(page, `${STATUS}.textContent === ${JSON.stringify(said)}`);

/** Whether Save is enabled. */
export const saves = (page: Page): Promise<boolean> => page.evaluate(`!${SAVE}.disabled`);

/** Closes the viewer with Escape. */
export const close = async (page: Page): Promise<void> => {
  await press(page, "Escape");
  await until(page, `!${VIEWER}.open`);
};

/** Moves session 1's answer to `state`, as the stream tells it. */
export const answer = (api: FixtureAPI, state: SessionState): void => {
  const now = api.sessions.find((s) => s.id === id(1));
  assert.ok(now);
  api.update({ ...now, state });
};

/** A promise for the fixture to wait on, and what resolves it. */
export const gate = (): { hold: Promise<void>; release: () => void } => {
  let release = () => {};
  const hold = new Promise<void>((resolve) => (release = resolve));
  return { hold, release };
};

/** The text of `bytes`, its byte order mark kept. */
export const utf8 = (bytes: Buffer | undefined): string =>
  new TextDecoder("utf-8", { ignoreBOM: true }).decode(bytes);

/** Whether the viewer is in view, the elements in it wider than their box, and those that scroll down. */
export const fits = (page: Page): Promise<unknown> =>
  page.evaluate(`(() => {
    const dialog = ${VIEWER};
    const box = dialog.getBoundingClientRect();
    const all = [document.documentElement, document.body, dialog, ...dialog.querySelectorAll("*")];
    const drawn = all.filter((el) => el.checkVisibility() && !el.closest("svg, select, .glyph-hint"));
    const scrolling = (el) => !["visible", "clip"].includes(getComputedStyle(el).overflowY);
    return {
      inView: box.top >= 0 && box.bottom <= innerHeight && box.left >= 0 && box.right <= innerWidth,
      sideways: drawn.filter((el) => el.scrollWidth > el.clientWidth && el.clientWidth > 0).map((el) => el.className),
      scrolls: drawn.filter((el) => scrolling(el) && el.scrollHeight > el.clientHeight).map((el) => el.classList[0]),
    };
  })()`);

/** Where the viewer, its rows, and its field are drawn. */
export const places = (page: Page): Promise<unknown> =>
  page.evaluate(`[${VIEWER}, ...${VIEWER}.querySelectorAll(
    ".dialog-header, .artifact-editing-from, .artifact-discard, .artifact-save, .artifact-status, .artifact-field",
  )].map((el) => {
    const { x, y, width, height } = el.getBoundingClientRect();
    return [x, y, width, height];
  })`);
