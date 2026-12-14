// The browser tier's reading of the app: which view a page shows, and the navigations and key
// presses a person makes, through the DevTools Protocol. Each wait is web-tooling's page wait,
// until, which polls an expression inside the page.

import { until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

/** Where a page is: its URL path, and the tag of <main>'s first element, null when it has none. */
export interface Route {
  path: string;
  tag: string | null;
}

/** The page's URL path and the tag of the view its router mounted in <main>. */
export const route = (page: Page): Promise<Route> =>
  page.evaluate(
    "({ path: location.pathname, tag: document.querySelector('main')?.firstElementChild?.localName ?? null })",
  );

/** Resolves once the page's router has mounted `tag`. */
export const mounted = (page: Page, tag: string): Promise<unknown> =>
  until(
    page,
    `document.querySelector('main')?.firstElementChild?.localName === ${JSON.stringify(tag)}`,
  );

/** Clicks the element `selector` finds, as a mouse does, at its center. */
export const click = (page: Page, selector: string): Promise<void> =>
  clickOn(page, `document.querySelector(${JSON.stringify(selector)})`);

/** Clicks the element the page expression `element` evaluates to, as a mouse does, at its center,
 * one in a shadow root included, with `modifiers` held, as the protocol numbers them, 2 for Ctrl. */
export async function clickOn(page: Page, element: string, modifiers = 0): Promise<void> {
  const { x, y }: { x: number; y: number } = await page.evaluate(`(() => {
    const box = (${element}).getBoundingClientRect();
    return { x: box.x + box.width / 2, y: box.y + box.height / 2 };
  })()`);
  for (const type of ["mousePressed", "mouseReleased"]) {
    await page.cdp("Input.dispatchMouseEvent", {
      type,
      x,
      y,
      button: "left",
      clickCount: 1,
      modifiers,
    });
  }
}

const KEYS = {
  a: { key: "a", code: "KeyA", windowsVirtualKeyCode: 65, text: "a" },
  b: { key: "b", code: "KeyB", windowsVirtualKeyCode: 66, text: "b" },
  d: { key: "d", code: "KeyD", windowsVirtualKeyCode: 68, text: "d" },
  Delete: { key: "Delete", code: "Delete", windowsVirtualKeyCode: 46 },
  s: { key: "s", code: "KeyS", windowsVirtualKeyCode: 83, text: "s" },
  m: { key: "m", code: "KeyM", windowsVirtualKeyCode: 77, text: "m" },
  t: { key: "t", code: "KeyT", windowsVirtualKeyCode: 84, text: "t" },
  "?": { key: "?", code: "Slash", windowsVirtualKeyCode: 191, modifiers: 8, text: "?" },
  Escape: { key: "Escape", code: "Escape", windowsVirtualKeyCode: 27 },
  Tab: { key: "Tab", code: "Tab", windowsVirtualKeyCode: 9 },
  Enter: { key: "Enter", code: "Enter", windowsVirtualKeyCode: 13, text: "\r" },
  "Shift+Enter": {
    key: "Enter",
    code: "Enter",
    windowsVirtualKeyCode: 13,
    modifiers: 8,
    text: "\r",
  },
};

/** Presses and releases `name`, as a keyboard does, on the page's focused element. */
export async function press(page: Page, name: keyof typeof KEYS): Promise<void> {
  const { text, ...key } = { text: undefined, ...KEYS[name] };
  await page.cdp("Input.dispatchKeyEvent", {
    type: text === undefined ? "rawKeyDown" : "keyDown",
    ...key,
    ...(text === undefined ? {} : { text, unmodifiedText: text }),
  });
  await page.cdp("Input.dispatchKeyEvent", { type: "keyUp", ...key });
}

/** Types `text` in the page's focused field, as a keyboard does, a character at a time. */
export async function type(page: Page, text: string): Promise<void> {
  for (const key of text) {
    const windowsVirtualKeyCode = key.toUpperCase().charCodeAt(0);
    const event = { key, windowsVirtualKeyCode };
    await page.cdp("Input.dispatchKeyEvent", { type: "keyDown", ...event, text: key });
    await page.cdp("Input.dispatchKeyEvent", { type: "keyUp", ...event });
  }
}

/** Reloads the page, as the browser's button does, resolving once the new document has loaded. */
export async function reload(page: Page): Promise<void> {
  const loaded = new Promise((resolve) => page.on("Page.loadEventFired", resolve));
  await page.cdp("Page.reload");
  await loaded;
}

/** Opens a blank page, runs `prepare` on it (enabling a protocol domain, say), then loads `url`. */
export async function openWith(
  browser: Browser,
  url: string,
  prepare: (page: Page) => Promise<void>,
): Promise<Page> {
  const page = await browser.open("about:blank");
  await prepare(page);
  await page.goto(url);
  return page;
}
