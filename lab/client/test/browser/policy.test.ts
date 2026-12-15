// The page's Content-Security-Policy, the Go package's Policy, in the build: a page given as text in
// a sandboxed frame, as an artifact's preview is, runs its own scripts and styles and keeps its own
// base, and can't leave for any address, by a script or a frame's address, the app's own origin
// included; an image loads only from the app's origin, data:, and blob:; the page holds no
// <object>, its own origin's included; and no other page frames the app. Each refusal has a
// control, the same page with no policy, in which the request arrives.

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import { launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";
import { serve } from "@standards-lab/web-tooling/server.js";
import type { Server } from "@standards-lab/web-tooling/server.js";

import { FixtureAPI } from "./support/api.ts";
import { mounted } from "./support/app.ts";
import { POLICY, serveBuild } from "./support/build.ts";
import type { Served } from "./support/build.ts";
import { waitFor } from "./support/chat.ts";

let browser: Browser;
let other: Server;
let reached: string[] = [];
let host = "";

before(async () => {
  browser = await launch();
  other = await serve({
    root: "dist",
    handler: (request, response) => {
      reached.push(request.url ?? "");
      response.writeHead(200, { "content-type": "text/html" });
      response.end(request.url === "/host" ? host : "<!doctype html><p>Elsewhere");
      return true;
    },
  });
});
after(async () => {
  await browser?.close();
  await other?.stop();
});

interface Opened {
  api: FixtureAPI;
  served: Served;
  page: Page;
}

async function open(
  t: { after(fn: () => Promise<void>): void },
  policy: string,
  url = (served: Served) => `${served.origin}${served.base}`,
): Promise<Opened> {
  reached = [];
  const api = new FixtureAPI();
  const served = await serveBuild({ api: api.handler, policy });
  const page = await browser.open("about:blank");
  t.after(async () => {
    await page.close();
    await served.stop();
  });
  await page.goto(url(served));
  return { api, served, page };
}

const settle = () => new Promise((done) => setTimeout(done, 500));

const frame = (markup: string): string => `(() => {
  const frame = document.createElement("iframe");
  frame.setAttribute("sandbox", "allow-scripts");
  frame.srcdoc = ${JSON.stringify(markup)};
  document.body.append(frame);
})()`;

test("the service's policy is read from the Go package", () => {
  assert.match(POLICY, /^frame-src 'none'; img-src 'self' data: blob:;/);
});

const leaving: [string, (url: string) => string][] = [
  [
    "a sandboxed frame's script setting its location",
    (url) => frame(`<!doctype html><script>location.href = ${JSON.stringify(url)}</script>`),
  ],
  [
    "a frame's own address",
    (url) =>
      `document.body.append(Object.assign(document.createElement("iframe"), { src: "${url}" }))`,
  ],
];

for (const [what, act] of leaving) {
  test(`${what} reaches another origin with no policy, and not under the page's`, async (t) => {
    const address = `${other.origin}/left?held=typed`;
    const control = await open(t, "");
    await mounted(control.page, "app-chat");
    await control.page.evaluate(act(address));
    await waitFor(() => reached.includes("/left?held=typed"), "the request with no policy");

    const { page } = await open(t, POLICY);
    await mounted(page, "app-chat");
    await page.evaluate(act(address));
    await settle();
    assert.deepEqual(reached, []);
  });
}

for (const [what, element] of [
  ["a frame", "iframe"],
  ["an <object>", "object"],
] as const) {
  test(`${what} loads the page's own origin with no policy, and not under the page's`, async (t) => {
    const loading = `document.body.append(Object.assign(document.createElement("${element}"),
      { ${element === "iframe" ? "src" : "data"}: "/api/${element}" }))`;
    const asked = ({ api }: Opened) => api.log.some(({ path }) => path === element);
    const control = await open(t, "");
    await mounted(control.page, "app-chat");
    await control.page.evaluate(loading);
    await waitFor(() => asked(control), "the request with no policy");
    const held = await open(t, POLICY);
    await mounted(held.page, "app-chat");
    await held.page.evaluate(loading);
    await settle();
    assert.equal(asked(held), false);
  });
}

test("an image from another origin loads with no policy, and not under the page's; the app's own, data:, and blob: images do", async (t) => {
  const image = (src: string) => `new Promise((done) => {
    const img = new Image();
    img.src = ${src};
    img.onload = () => done(true);
    img.onerror = () => done(false);
  })`;
  const png =
    "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGNgYGD4DwABBAEAwS2OUAAAAABJRU5ErkJggg==";
  const outside = JSON.stringify(`${other.origin}/image.png`);
  const control = await open(t, "");
  await mounted(control.page, "app-chat");
  await control.page.evaluate(image(outside));
  await waitFor(() => reached.includes("/image.png"), "the request with no policy");

  const { api, page } = await open(t, POLICY);
  await mounted(page, "app-chat");
  assert.equal(await page.evaluate(image(outside)), false);
  assert.deepEqual(reached, []);
  api.files.set("image.png", {
    type: "image/png",
    body: Buffer.from(png.split(",")[1] ?? "", "base64"),
  });
  for (const src of [
    JSON.stringify("/api/image.png"),
    JSON.stringify(png),
    `URL.createObjectURL(await (await fetch(${JSON.stringify(png)})).blob())`,
  ]) {
    const loaded = `(async () => { const src = ${src}; return ${image("src")}; })()`;
    assert.equal(await page.evaluate(loaded), true, src);
  }
});

test("a page given as text in a sandboxed frame keeps its scripts, its styles, and its own base", async (t) => {
  const { page } = await open(t, POLICY);
  await mounted(page, "app-chat");
  await page.evaluate(`addEventListener("message", (event) => { window.told = event.data; })`);
  await page.evaluate(
    frame(`<!doctype html><base href="about:srcdoc"><style>p { color: rgb(1, 2, 3) }</style><p>Page
      <script>parent.postMessage({
        base: document.baseURI,
        color: getComputedStyle(document.querySelector("p")).color,
      }, "*")</script>`),
  );
  await until(page, "window.told");
  assert.deepEqual(await page.evaluate("window.told"), {
    base: "about:srcdoc",
    color: "rgb(1, 2, 3)",
  });
});

test("another site's page frames the app with no policy, and not under the page's", async (t) => {
  const framing = (served: Served) => {
    host = `<!doctype html><iframe src="${served.origin}${served.base}"></iframe>`;
    return `${other.origin}/host`;
  };
  const control = await open(t, "", framing);
  await waitFor(() => control.api.log.length > 0, "the framed app's first read");
  const { api } = await open(t, POLICY, framing);
  await settle();
  assert.deepEqual(api.log, []);
});
