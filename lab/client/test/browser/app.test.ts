// The build, served behind the shell NewClient renders, under the base its <base href> names: the
// chat view at the base, reading its sessions from the API base of the config the shell writes
// inline, as #app-config, and no config.json fetched; the not-found view at any other path, its link back home taken by the
// router; and a deep link and a reload, which the service answers with the shell, reach the right
// view. The page module draws the foundation's application page, and its header and view sit inside
// the layout sheet's gutters, off the viewport's edges. Every asset loads, under the base, which
// the document's base URI, the build's relative base, and the router's agree on.

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import { launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import { click, mounted, openWith, reload, route } from "./support/app.ts";
import { FixtureAPI } from "./support/api.ts";
import { CONFIG, serveBuild } from "./support/build.ts";
import type { Served } from "./support/build.ts";
import { waitFor } from "./support/chat.ts";

const apiBase = "/lab-api/";

let browser: Browser;
let app: Served;

before(async () => {
  browser = await launch();
  const api = new FixtureAPI();
  app = await serveBuild({
    config: { ...CONFIG, apiBase },
    api: (request, response) => {
      if (!request.url?.startsWith(apiBase)) return false;
      request.url = `/api/${request.url.slice(apiBase.length)}`;
      return api.handler(request, response);
    },
  });
});
after(async () => {
  await browser?.close();
  await app?.stop();
});

interface Logged {
  page: Page;
  responses: { url: string; status: number }[];
  failures: string[];
}

async function open(path: string, t: { after(fn: () => Promise<void>): void }): Promise<Logged> {
  const responses: Logged["responses"] = [];
  const failures: string[] = [];
  const page = await openWith(browser, "about:blank", async (page) => {
    page.on(
      "Network.responseReceived",
      ({ response }: { response: { url: string; status: number } }) =>
        responses.push({ url: response.url, status: response.status }),
    );
    page.on("Network.loadingFailed", ({ errorText }: { errorText: string }) =>
      failures.push(errorText),
    );
    await page.cdp("Network.enable");
  });
  t.after(() => page.close());
  await page.goto(`${app.origin}${path}`);
  return { page, responses, failures };
}

function assertAllUnderBase({ responses, failures }: Logged): void {
  assert.deepEqual(failures, []);
  assert.deepEqual(
    responses.filter(({ status }) => status >= 400),
    [],
  );
  const base = `${app.origin}${app.base}`;
  assert.deepEqual(
    responses.filter(
      ({ url }) => !url.startsWith(base) && !url.startsWith(`${app.origin}${apiBase}`),
    ),
    [],
  );
  assert.deepEqual(
    responses.filter(({ url }) => url.endsWith("config.json")),
    [],
    "no config.json fetched",
  );
  assert.ok(
    responses.some(({ url }) => url.startsWith(`${base}assets/`)),
    "the assets loaded under the base",
  );
}

test("the base shows the chat view, reading its sessions from the config's API base", async (t) => {
  const logged = await open(app.base, t);
  const { page } = logged;
  await mounted(page, "app-chat");
  assert.deepEqual(await route(page), { path: app.base, tag: "app-chat" });
  assert.equal(await page.evaluate("document.baseURI"), `${app.origin}${app.base}`);
  await until(page, "document.querySelector('.session-empty')?.hidden === false");
  await waitFor(
    () =>
      logged.responses.some(
        ({ url, status }) => url === `${app.origin}${apiBase}sessions` && status === 200,
      ),
    "the sessions' read under the config's API base",
  );
  assertAllUnderBase(logged);
});

test("the application page's header and view sit inside the layout's gutters", async (t) => {
  const { page } = await open(app.base, t);
  await mounted(page, "app-chat");
  const gutters: Record<string, { left: number; right: number }> = await page.evaluate(`
    Object.fromEntries(["header h1", "header .header-actions", "app-chat .chat-composer"].map((selector) => {
      const box = document.querySelector(selector).getBoundingClientRect();
      return [selector, { left: box.left, right: document.documentElement.clientWidth - box.right }];
    }))`);
  for (const [selector, { left, right }] of Object.entries(gutters)) {
    assert.ok(left > 0, `${selector} is flush against the left edge`);
    assert.ok(right > 0, `${selector} is flush against the right edge`);
  }
  const main: { left: number; foot: number } = await page.evaluate(`(() => {
    const box = document.querySelector("main").getBoundingClientRect();
    return { left: box.left, foot: window.innerHeight - box.bottom };
  })()`);
  assert.equal(main.foot, main.left, "<main> fills the screen to one gutter above its foot");
});

test("a deep link to a path no route matches shows the not-found view, and a reload keeps it", async (t) => {
  const logged = await open(`${app.base}no/such/page`, t);
  const { page } = logged;
  await mounted(page, "app-not-found");
  assert.deepEqual(await route(page), { path: `${app.base}no/such/page`, tag: "app-not-found" });

  await reload(page);
  await mounted(page, "app-not-found");
  assert.deepEqual(await route(page), { path: `${app.base}no/such/page`, tag: "app-not-found" });
  assertAllUnderBase(logged);
});

test("the not-found view's link goes home through the router, and a reload there keeps home", async (t) => {
  const logged = await open(`${app.base}missing`, t);
  const { page } = logged;
  await mounted(page, "app-not-found");
  await page.evaluate("window.marker = true");
  await click(page, "app-not-found a");
  await mounted(page, "app-chat");
  assert.deepEqual(await route(page), { path: app.base, tag: "app-chat" });
  assert.equal(
    await page.evaluate("window.marker === true"),
    true,
    "the router took the click without loading the page again",
  );

  await reload(page);
  await mounted(page, "app-chat");
  assert.deepEqual(await route(page), { path: app.base, tag: "app-chat" });
  assertAllUnderBase(logged);
});
