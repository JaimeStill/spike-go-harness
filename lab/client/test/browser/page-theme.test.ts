// The reader's theme on the pages the service makes of decks and whiteboards, the documents module's
// sample pages behind a fixture of the lab's API: a page is drawn in every palette and type the app
// registers, light and dark, forced or the system's, its colors and fonts read in the sealed frame
// itself, and its background and its scrollbar's from a screenshot; a change from another tab or the
// system draws it again, from the top, under Preview and Source alike, with nothing read again and
// the focus, an edit, a merge, and a copy's name untouched; a change of none of its values leaves the
// same frame; an older version or a closed one never comes back with a change, nor over the message
// of a page that can't be made; a model's own HTML and SVG stay as written; and the theme is right
// from sheets as written, with their light-dark() pairs, and holds no text that could end its style
// element.

import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { after, before, test } from "node:test";

import { SETTLED, launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { Artifact } from "../../src/services/api.ts";
import type { FixtureAPI, MadePage, Stored } from "./support/api.ts";
import { click, clickOn, mounted, press } from "./support/app.ts";
import { save } from "./support/artifacts.ts";
import { id } from "./support/chat.ts";
import type { Fixture } from "./support/chat.ts";
import { COLORS, SAMPLES, sampleHTML } from "./support/documents.ts";
import {
  CONTENT,
  FIELD,
  SELECT,
  STATUS,
  VIEWER,
  edit,
  hold,
  openArtifacts,
  says,
  text,
  view,
  write,
} from "./support/editor.ts";

interface Test {
  after(fn: () => Promise<void>): void;
}

interface Choice {
  color?: string;
  type?: string;
  space?: string;
  codeLines?: string;
  scheme?: "light" | "dark";
}

type Scheme = "light" | "dark";

const KEY = "web-foundation.preferences";
const FONTS = "font-heading font-body font-code";
const DERIVED = "muted hue fill line ink divider hex";
const FRAME = `${CONTENT}?.querySelector("iframe.page")`;

const deck = (body: string, page: MadePage): Stored => ({
  type: "text/markdown; variant=slides",
  body,
  page,
});
const colorsDeck = (): Stored => deck("# Deck", { html: sampleHTML(SAMPLES.colorsDeck) });

let browser: Browser;

before(async () => {
  browser = await launch();
});
after(async () => {
  await browser?.close();
});

interface Opened extends Fixture {
  other: Page;
}

async function openWithTab(t: Test, setup: (api: FixtureAPI) => void): Promise<Opened> {
  const fixture = await openArtifacts(browser, t, setup);
  const other = await browser.open(`${fixture.served.origin}${fixture.served.base}`);
  t.after(() => other.close());
  await mounted(other, "app-chat");
  return { ...fixture, other };
}

async function follow({ page, other }: Opened, choice: Choice): Promise<void> {
  await other.evaluate(
    `localStorage.setItem(${JSON.stringify(KEY)}, ${JSON.stringify(JSON.stringify(choice))})`,
  );
  await until(
    page,
    `Object.entries({ color: "palette", type: "type", space: "space", scheme: "scheme" }).every(([key, name]) =>
      document.documentElement.getAttribute("data-" + name) === (${JSON.stringify(choice)}[key] ?? null))`,
  );
}

const system = (page: Page, scheme: Scheme): Promise<unknown> =>
  page.cdp("Emulation.setEmulatedMedia", {
    features: [
      { name: "prefers-reduced-motion", value: "reduce" },
      { name: "prefers-color-scheme", value: scheme },
    ],
  });

const valuesOf = (other: Page, choice: Choice & { scheme: Scheme }): Promise<[string, string][]> =>
  other.evaluate(`(() => {
    const root = document.documentElement;
    const { color, type, scheme } = ${JSON.stringify(choice)};
    for (const [name, value] of Object.entries({ palette: color, type, scheme })) {
      if (value === undefined) root.removeAttribute("data-" + name);
      else root.setAttribute("data-" + name, value);
    }
    const style = getComputedStyle(root);
    return ${JSON.stringify(`${COLORS} ${FONTS}`.split(" "))}.map((name) => {
      const value = style.getPropertyValue("--" + name);
      if (!value) throw new Error("the app has no --" + name);
      return [name, value];
    });
  })()`);

async function inFrame<T>(page: Page, expression: string): Promise<T> {
  const { frameTree } = await page.cdp("Page.getFrameTree");
  const frameId = frameTree.childFrames[0].frame.id;
  const { executionContextId: contextId } = await page.cdp("Page.createIsolatedWorld", { frameId });
  const { result, exceptionDetails } = await page.cdp("Runtime.evaluate", {
    expression,
    contextId,
    awaitPromise: true,
    returnByValue: true,
  });
  if (exceptionDetails) throw new Error(exceptionDetails.exception?.description);
  return result.value;
}

async function drawn(page: Page, than = "null"): Promise<void> {
  await until(page, `!!${FRAME} && ${FRAME} !== ${than}`);
  for (const deadline = Date.now() + 5000; ;) {
    const ready = await inFrame<boolean>(
      page,
      `document.URL === "about:srcdoc" && document.readyState === "complete"`,
    ).catch(() => false);
    if (ready) break;
    assert.ok(Date.now() < deadline, "the frame's page never loaded");
  }
  await page.evaluate(SETTLED);
}

const differences = (page: Page, scheme: Scheme, values: [string, string][]): Promise<string[]> =>
  inFrame(
    page,
    `(() => {
      const root = document.documentElement;
      const probe = document.body.appendChild(document.createElement("i"));
      const compute = (property, value) => {
        probe.style.setProperty(property, value);
        return getComputedStyle(probe).getPropertyValue(property);
      };
      const off = ${JSON.stringify(values)}.flatMap(([name, value]) => {
        const property = name.startsWith("font-") ? "font-family" : "color";
        const [drawn, given] = [compute(property, "var(--" + name + ")"), compute(property, value)];
        return drawn === given ? [] : [name + " is " + drawn + ", not " + given];
      });
      const given = Object.fromEntries(${JSON.stringify(values)});
      const body = getComputedStyle(document.body);
      if (body.backgroundColor !== compute("color", given.bg)) off.push("the background " + body.backgroundColor);
      if (body.color !== compute("color", given.fg)) off.push("the text " + body.color);
      if (body.fontFamily !== compute("font-family", given["font-body"])) off.push("the font " + body.fontFamily);
      if (getComputedStyle(root).colorScheme !== "${scheme}") off.push("color-scheme");
      probe.remove();
      const [style] = document.querySelectorAll("style");
      for (const name of ${JSON.stringify(DERIVED.split(" "))}) {
        if (style.textContent.includes("--" + name + ":")) off.push("--" + name + " is given");
      }
      return off;
    })()`,
  );

async function painted(
  page: Page,
  color: string,
): Promise<{ corner: number[]; track: number[]; given: number[] }> {
  const { data } = await page.cdp("Page.captureScreenshot", { format: "png" });
  return page.evaluate(`(async () => {
    const box = ${FRAME}.getBoundingClientRect();
    const image = new Image();
    image.src = "data:image/png;base64,${data}";
    await image.decode();
    const canvas = Object.assign(document.createElement("canvas"), { width: 1, height: 1 });
    const context = canvas.getContext("2d");
    const pixel = () => [...context.getImageData(0, 0, 1, 1).data].slice(0, 3);
    const at = (x, y) => {
      context.drawImage(image, -Math.round(x), -Math.round(y));
      return pixel();
    };
    const corner = at(box.x + 4, box.y + 4);
    const track = at(box.right - 2, box.y + box.height / 2);
    context.fillStyle = ${JSON.stringify(color)};
    context.fillRect(0, 0, 1, 1);
    return { corner, track, given: pixel() };
  })()`);
}

const keepFrame = (page: Page): Promise<void> => page.evaluate(`void (window.kept = ${FRAME})`);

async function countReads(page: Page): Promise<() => Promise<string[]>> {
  await page.evaluate(`(() => {
    window.reads = [];
    const { fetch } = window;
    window.fetch = (...given) => {
      const { pathname } = new URL(new Request(...given).url);
      if (pathname.includes("/artifacts/")) window.reads.push(pathname);
      return fetch(...given);
    };
  })()`);
  return () => page.evaluate("window.reads");
}

const chosen = (page: Page): Promise<string> =>
  page.evaluate(
    `${CONTENT}.querySelector('input[name="view"]:checked').closest("label").textContent.trim()`,
  );

const toView = (page: Page, n: 0 | 1): Promise<void> =>
  clickOn(page, `${CONTENT}.querySelectorAll('input[name="view"]')[${n}]`);

for (const [what, name, type, sample] of [
  ["a deck", "a.slides.md", "text/markdown; variant=slides", SAMPLES.colorsDeck],
  ["a whiteboard", "a.canvas", "application/vnd.jsoncanvas+json", SAMPLES.colorsBoard],
] as const) {
  test(`${what} is drawn in every palette and type the app registers, light and dark, as another tab chooses them`, async (t) => {
    const opened = await openWithTab(t, (api) =>
      hold(api, 1, [
        save(api, id(1), "entry-1", name, 1, {
          type,
          body: "{}",
          page: { html: sampleHTML(sample) },
        }),
      ]),
    );
    const { page, other } = opened;
    const registry: { color: string[]; type: string[] } = await page.evaluate(
      `globalThis[Symbol.for("web-foundation.registry")]`,
    );
    assert.ok(registry.color.length >= 4 && registry.type.length >= 2);
    const reads = await countReads(page);
    await view(page, name);
    await drawn(page);
    const asked = await reads();
    assert.equal(asked.length, 2, "the file and its page");
    const pages = new Set<string>();
    for (const color of registry.color) {
      for (const type of registry.type) {
        for (const scheme of ["dark", "light"] as const) {
          const where = `${color} ${type} ${scheme}`;
          await keepFrame(page);
          const values = await valuesOf(other, { color, type, scheme });
          await follow(opened, { color, type, scheme });
          await drawn(page, "window.kept");
          assert.deepEqual(await differences(page, scheme, values), [], where);
          const { corner, track, given } = await painted(page, values[0]![1]);
          assert.deepEqual(
            [corner, track],
            [given, given],
            `${where}: the background and scrollbar`,
          );
          pages.add(await page.evaluate(`${FRAME}.srcdoc`));
        }
      }
    }
    assert.equal(pages.size, registry.color.length * registry.type.length * 2);
    assert.deepEqual(await reads(), asked, "nothing is read again");
  });
}

for (const from of ["light", "dark"] as const) {
  const to = from === "light" ? "dark" : "light";
  test(`a page opens in the system's ${from}, and a change to ${to} draws it again from its top, and under Source too, reading nothing`, async (t) => {
    const opened = await openWithTab(t, (api) =>
      hold(api, 1, [save(api, id(1), "entry-1", "a.slides.md", 1, colorsDeck())]),
    );
    const { page, other } = opened;
    await system(page, from);
    const values = {
      [from]: await valuesOf(other, { scheme: from }),
      [to]: await valuesOf(other, { scheme: to }),
    } as Record<Scheme, [string, string][]>;
    const reads = await countReads(page);
    await view(page, "a.slides.md");
    await drawn(page);
    assert.deepEqual(await differences(page, from, values[from]), []);
    const asked = await reads();
    assert.equal(asked.length, 2, "the file and its page");
    await inFrame(page, "scrollTo(0, 300)");
    assert.equal(await inFrame(page, "scrollY"), 300);

    await keepFrame(page);
    await system(page, to);
    await drawn(page, "window.kept");
    assert.deepEqual(await differences(page, to, values[to]), []);
    assert.equal(await inFrame(page, "scrollY"), 0);
    assert.equal(await chosen(page), "Preview");

    await toView(page, 1);
    await until(page, `!${FRAME}`);
    await page.evaluate(`void (window.source = ${CONTENT}.querySelector("pre"))`);
    await system(page, from);
    await until(page, `matchMedia("(prefers-color-scheme: ${from})").matches`);
    await page.evaluate(SETTLED);
    assert.deepEqual(
      [
        await chosen(page),
        await page.evaluate(`${CONTENT}.querySelector("pre") === window.source`),
        await page.evaluate(`window.source.textContent`),
      ],
      ["Source", true, "# Deck"],
    );
    await toView(page, 0);
    await drawn(page);
    assert.deepEqual(await differences(page, from, values[from]), []);
    assert.deepEqual(await reads(), asked, "nothing is read again");
  });
}

test("a palette another tab chooses in its Settings draws a page again under Preview, and stays under Source until Preview is chosen", async (t) => {
  const opened = await openWithTab(t, (api) =>
    hold(api, 1, [save(api, id(1), "entry-1", "a.slides.md", 1, colorsDeck())]),
  );
  const { page, other } = opened;
  await view(page, "a.slides.md");
  await drawn(page);
  const pick = async (color: string) => {
    await other.evaluate(
      `document.querySelector("sl-settings").shadowRoot.querySelector('input[name="color"][value="${color}"]').click()`,
    );
    await until(page, `document.documentElement.dataset.palette === "${color}"`);
  };
  const shows = async (color: string) =>
    assert.deepEqual(
      await differences(page, "light", await valuesOf(other, { color, scheme: "light" })),
      [],
    );
  await keepFrame(page);
  await pick("everforest");
  await drawn(page, "window.kept");
  assert.equal(await chosen(page), "Preview");
  await shows("everforest");

  await toView(page, 1);
  await until(page, `!${FRAME}`);
  await pick("github");
  await page.evaluate(SETTLED);
  assert.equal(await chosen(page), "Source");
  assert.equal(await page.evaluate(`!!${FRAME}`), false);
  await toView(page, 0);
  await drawn(page);
  await shows("github");
});

test("a change of none of a page's values leaves the same frame: the spacing, the default palette by name, and the system's under a forced light", async (t) => {
  const opened = await openWithTab(t, (api) =>
    hold(api, 1, [save(api, id(1), "entry-1", "a.slides.md", 1, colorsDeck())]),
  );
  const { page } = opened;
  await system(page, "light");
  await view(page, "a.slides.md");
  await drawn(page);
  await keepFrame(page);
  const same = async (what: string) => {
    await page.evaluate(SETTLED);
    assert.equal(
      await page.evaluate(`window.kept.isConnected && ${FRAME} === window.kept`),
      true,
      what,
    );
  };
  await follow(opened, { space: "compact" });
  await same("spacing");
  await follow(opened, { color: "zen", type: "mono", scheme: "light" });
  await same("the defaults by name, and light forced");
  await system(page, "dark");
  await until(page, `matchMedia("(prefers-color-scheme: dark)").matches`);
  await same("the system's dark under a forced light");
  await follow(opened, { color: "zen", type: "mono" });
  await drawn(page, "window.kept");
});

test("a change of the theme leaves the focus where it is, in the page or in a copy's name, and an edit as it is", async (t) => {
  const opened = await openWithTab(t, (api) =>
    hold(api, 1, [
      save(api, id(1), "entry-2", "a.slides.md", 2, colorsDeck()),
      save(api, id(1), "entry-1", "a.slides.md", 1, colorsDeck()),
    ]),
  );
  const { page } = opened;
  await view(page, "a.slides.md");
  await drawn(page);
  await clickOn(page, FRAME);
  await until(page, `${CONTENT}.activeElement === ${FRAME}`);
  await keepFrame(page);
  await follow(opened, { scheme: "dark" });
  await drawn(page, "window.kept");
  await until(page, `${CONTENT}.activeElement === ${FRAME}`);
  assert.equal(await inFrame(page, "document.hasFocus()"), true);

  await page.evaluate(`(() => {
    ${SELECT}.selectedIndex = 1;
    ${SELECT}.dispatchEvent(new Event("change", { bubbles: true }));
  })()`);
  const copyName = `document.querySelector(".artifact-copy-name")`;
  await until(
    page,
    `!document.querySelector(".artifact-copy").hidden && !document.querySelector(".artifact-copy").disabled`,
  );
  await drawn(page, "window.kept");
  await click(page, ".artifact-copy");
  await until(page, `document.activeElement === ${copyName}`);
  await page.evaluate(`${copyName}.value = "mine.slides.md"; ${copyName}.setSelectionRange(1, 3)`);
  const named = () =>
    page.evaluate(
      `[document.activeElement === ${copyName}, ${copyName}.value, ${copyName}.selectionStart, ${copyName}.selectionEnd]`,
    );
  await keepFrame(page);
  await follow(opened, { scheme: "light" });
  await drawn(page, "window.kept");
  assert.deepEqual(await named(), [true, "mine.slides.md", 1, 3]);
  await press(page, "Escape");
  await press(page, "Escape");
  await until(page, `!${VIEWER}.open`);

  await edit(page, "a.slides.md");
  await write(page, "# Mine");
  await page.evaluate(`(window.field = ${FIELD}).setSelectionRange(2, 4)`);
  await follow(opened, { scheme: "dark", color: "catppuccin" });
  await page.evaluate(SETTLED);
  assert.deepEqual(
    await page.evaluate(`[window.field === ${FIELD}, document.activeElement === window.field,
      window.field.value, window.field.selectionStart, window.field.selectionEnd, !!${FRAME}]`),
    [true, true, "# Mine", 2, 4, false],
  );
});

test("a change of the theme after a merge leaves the merged text, its caret, the focus, and the status as they are, reading nothing", async (t) => {
  const file = "# One\n\ntwo\n\nthree\n";
  const opened = await openWithTab(t, (api) =>
    hold(api, 1, [save(api, id(1), "entry-1", "a.slides.md", 1, deck(file, { html: "<p>One" }))]),
  );
  const { api, page } = opened;
  await edit(page, "a.slides.md");
  await write(page, file.replace("One", "Mine"));
  const newest = api.artifacts.get(id(1))?.[0]?.versions[0];
  const session = api.sessions[0];
  assert.ok(newest && session);
  api.saveVersion(session, newest, new Uint8Array(Buffer.from(file.replace("three", "theirs"))));
  const merge = `document.querySelector(".artifact-merge")`;
  await until(page, `${merge}.checkVisibility() && !${merge}.disabled`);
  await clickOn(page, merge);
  await says(page, "Version 2 is merged in. Nothing is saved yet.");
  await page.evaluate(`(window.field = ${FIELD}).setSelectionRange(9, 12)`);
  const state = () =>
    page.evaluate(`[window.field === ${FIELD}, document.activeElement === window.field,
      window.field.value, window.field.selectionStart, window.field.selectionEnd,
      ${STATUS}.textContent, !!${FRAME}]`);
  const merged = [
    true,
    true,
    "# Mine\n\ntwo\n\ntheirs\n",
    9,
    12,
    "Version 2 is merged in. Nothing is saved yet.",
    false,
  ];
  assert.deepEqual(await state(), merged);
  const reads = await countReads(page);
  for (const choice of [{ scheme: "dark" }, { scheme: "dark", color: "everforest" }] as const) {
    await follow(opened, choice);
    await page.evaluate(SETTLED);
    assert.deepEqual(await state(), merged);
  }
  assert.deepEqual(await reads(), [], "nothing is read again");
});

test("a change of the theme draws the version shown alone: neither an older one read before it nor one whose page comes late", async (t) => {
  let release = () => {};
  const late = new Promise<void>((resolve) => (release = resolve));
  let made: Artifact[] = [];
  const opened = await openWithTab(t, (api) => {
    made = [
      save(api, id(1), "entry-3", "a.slides.md", 3, deck("# 3", { html: "<p>Three" })),
      save(api, id(1), "entry-2", "a.slides.md", 2, deck("# 2", { html: "<p>Two", hold: late })),
      save(api, id(1), "entry-1", "a.slides.md", 1, deck("# 1", { html: "<p>One" })),
    ];
    hold(api, 1, made as [Artifact, ...Artifact[]]);
  });
  const { page } = opened;
  const choose = (n: number) =>
    page.evaluate(`(() => {
      ${SELECT}.value = ${JSON.stringify(made[n]?.url)};
      ${SELECT}.dispatchEvent(new Event("change", { bubbles: true }));
    })()`);
  await view(page, "a.slides.md");
  await drawn(page);
  assert.equal(await inFrame(page, "document.body.textContent"), "Three");
  await choose(1);
  await until(page, `document.querySelector(".artifact-content").state === "ready"`);
  await follow(opened, { scheme: "dark" });
  await page.evaluate(SETTLED);
  assert.equal(await page.evaluate(`document.querySelector(".artifact-content").page`), "loading");
  await keepFrame(page);
  await choose(2);
  await drawn(page, "window.kept");
  release();
  await keepFrame(page);
  await follow(opened, { scheme: "light" });
  await drawn(page, "window.kept");
  assert.equal(await inFrame(page, "document.body.textContent"), "One");
  assert.equal(
    await inFrame(page, "getComputedStyle(document.documentElement).colorScheme"),
    "light",
  );
});

test("a page the service can't make keeps its message as the theme changes, after a version it could make", async (t) => {
  const refused = "The board isn't valid JSON.";
  const type = "application/vnd.jsoncanvas+json";
  const opened = await openWithTab(t, (api) =>
    hold(api, 1, [
      save(api, id(1), "entry-2", "a.canvas", 2, { type, body: "{}", page: { html: "<p>Two" } }),
      save(api, id(1), "entry-1", "a.canvas", 1, { type, body: "{", page: { refused } }),
    ]),
  );
  const { page } = opened;
  await view(page, "a.canvas");
  await drawn(page);
  await page.evaluate(`(() => {
    ${SELECT}.selectedIndex = 1;
    ${SELECT}.dispatchEvent(new Event("change", { bubbles: true }));
  })()`);
  await until(page, `!!${CONTENT}.querySelector(".unpaged")`);
  await page.evaluate(`void (window.notice = ${CONTENT}.querySelector(".unpaged"))`);
  await follow(opened, { color: "github", scheme: "dark" });
  await page.evaluate(SETTLED);
  assert.deepEqual(
    await page.evaluate(`[window.notice === ${CONTENT}.querySelector(".unpaged"),
      window.notice.textContent.includes(${JSON.stringify(refused)}), !!${FRAME}]`),
    [true, true, false],
  );
});

test("a model's HTML page and SVG are shown byte for byte, with no theme, as one opens, after a deck, and as the theme changes", async (t) => {
  const html = `<!doctype html><html><head><title>Mine</title></head><body><p style="color: red">Mine</p></body></html>\n`;
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="9" height="9"><circle r="4"/></svg>\n`;
  const opened = await openWithTab(t, (api) =>
    hold(
      api,
      1,
      [save(api, id(1), "entry-1", "a.slides.md", 1, colorsDeck())],
      [save(api, id(1), "entry-2", "a.html", 1, text(html, "text/html"))],
      [save(api, id(1), "entry-3", "a.svg", 1, text(svg, "image/svg+xml"))],
    ),
  );
  const { page } = opened;
  await page.evaluate(`(() => {
    window.images = [];
    const create = URL.createObjectURL;
    URL.createObjectURL = (blob) => { window.images.push(blob.text()); return create(blob); };
  })()`);
  const close = async () => {
    await press(page, "Escape");
    await until(page, `!${VIEWER}.open`);
  };
  await view(page, "a.slides.md");
  await drawn(page);
  await close();

  await view(page, "a.html");
  await drawn(page);
  const body = () =>
    page.evaluate(`${FRAME}.srcdoc.replace(/^<!doctype html>(<base [^>]*>)(<meta [^>]*>){2}/, "")`);
  assert.equal(await body(), html);
  await keepFrame(page);
  await follow(opened, { color: "github", scheme: "dark" });
  await page.evaluate(SETTLED);
  assert.equal(await page.evaluate(`${FRAME} === window.kept`), true);
  assert.equal(await body(), html);
  await close();

  await view(page, "a.svg");
  await until(page, `${CONTENT}.querySelector("img.svg")?.naturalWidth === 9`);
  await page.evaluate(`void (window.image = ${CONTENT}.querySelector("img.svg"))`);
  await follow(opened, { color: "catppuccin", scheme: "light" });
  await page.evaluate(SETTLED);
  assert.equal(await page.evaluate(`${CONTENT}.querySelector("img.svg") === window.image`), true);
  assert.deepEqual(await page.evaluate("Promise.all(window.images)"), [svg]);
});

test("a page's colors are those in force from a palette's sheet as written, whose values are light-dark() pairs, as the system changes", async (t) => {
  const sheet = readFileSync(
    "node_modules/@standards-lab/web-foundation/dist/profiles/color/github.css",
    "utf8",
  );
  const opened = await openWithTab(t, (api) =>
    hold(api, 1, [save(api, id(1), "entry-1", "a.slides.md", 1, colorsDeck())]),
  );
  const { page, other } = opened;
  await system(page, "dark");
  await follow(opened, { color: "github" });
  await page.evaluate(`(() => {
    const sheet = new CSSStyleSheet();
    sheet.replaceSync(${JSON.stringify(sheet)});
    document.adoptedStyleSheets.push(sheet);
  })()`);
  assert.match(
    await page.evaluate(`getComputedStyle(document.documentElement).getPropertyValue("--bg")`),
    /^light-dark\(/,
  );
  await view(page, "a.slides.md");
  await drawn(page);
  for (const scheme of ["dark", "light"] as const) {
    if (scheme === "light") {
      await keepFrame(page);
      await system(page, scheme);
      await drawn(page, "window.kept");
    }
    const values = await valuesOf(other, { color: "github", scheme });
    assert.doesNotMatch(values[0]![1], /light-dark/, "the build's sheet gives one color");
    assert.deepEqual(await differences(page, scheme, values), []);
  }
});

test("odd text in a palette or a list of fonts neither ends the style element nor adds a rule, and what is no color is left to the page", async (t) => {
  const { page } = await openWithTab(t, (api) =>
    hold(api, 1, [save(api, id(1), "entry-1", "a.slides.md", 1, colorsDeck())]),
  );
  await system(page, "light");
  const font = `"</style><b id='in'>};body{display:none}", serif`;
  await page.evaluate(`(() => {
    const { style } = document.documentElement;
    style.setProperty("--font-body", ${JSON.stringify(font)});
    style.setProperty("--red", ${JSON.stringify(`"</style><b id='in'>"`)});
    style.setProperty("--green", "red url(x)");
    style.setProperty("--orange", "rgb(1 2 3");
  })()`);
  await view(page, "a.slides.md");
  await drawn(page);
  assert.deepEqual(
    await inFrame(
      page,
      `(() => {
        const [style] = document.querySelectorAll("style");
        const rules = [...style.sheet.cssRules];
        return {
          in: !!document.querySelector("#in"),
          rules: rules.map(({ selectorText }) => selectorText),
          given: ["red", "green", "orange", "blue"].map((name) => rules[0].style.getPropertyValue("--" + name) !== ""),
          red: getComputedStyle(document.documentElement).getPropertyValue("--red"),
          same: CSS.supports("font-family", ${JSON.stringify(font)}) &&
            getComputedStyle(document.body).fontFamily.includes("</style><b id='in'>};body{display:none}"),
          display: getComputedStyle(document.body).display,
        };
      })()`,
    ),
    {
      in: false,
      rules: [":root"],
      given: [false, false, true, true],
      red: "light-dark(#cf222e, #f85149)",
      same: true,
      display: "block",
    },
  );
});
