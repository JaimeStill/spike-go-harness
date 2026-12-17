// The look of decks and whiteboards, on the sample pages that the documents module's Show made, in
// every palette the app registers, light and dark: each text has a contrast of at least 4.5 on what
// is behind it, and each edge and each colored border at least 3, for a whiteboard's six colors and
// for a color of the file's own, whatever its hue and its lightness; each color keeps its hue; the
// default colors are web-foundation's GitHub palette; a whiteboard's labels and padding keep to the
// room its Go code counts on; and a browser's font size setting leaves a whiteboard as it was.

import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { after, before, test } from "node:test";

import { SETTLED, launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";
import type { Server } from "@standards-lab/web-tooling/server.js";

import { serveBuild } from "./support/build.ts";
import type { Served } from "./support/build.ts";
import { COLORS, SAMPLES, paint, resize, serveSamples, themes } from "./support/documents.ts";
import type { Theme } from "./support/documents.ts";

const CONTRAST = readFileSync(new URL("./support/contrast.js", import.meta.url), "utf8");

const LEAST_TEXT = 4.5;
const LEAST_LINE = 3;

const TEXTS = [
  "h1",
  "h3",
  "p",
  "strong",
  "p > code",
  "h1 > code",
  "p > a",
  "h1 > a",
  "a > code",
  ".missing",
  "blockquote > p",
  "blockquote code",
  "blockquote a",
  "th",
  "th > a",
  "th > code",
  "td",
  "td > a",
  "td > code",
  "li",
  "pre > code",
  ".html",
];
const DECK = [...TEXTS, "h2", "h4", "del", "em", "ol", "li input", ".number"];
const BOARD = [...TEXTS, ".kind", ".kind + p > a", ".group > p", ".edges b"];

const NAMES = { 1: "red", 2: "orange", 3: "yellow", 4: "green", 5: "cyan", 6: "purple" };
const OWN = "#00ff55";

interface Test {
  after(fn: () => Promise<void>): void;
  diagnostic(message: string): void;
}

let browser: Browser;
let app: Served;
let samples: Server;
let every: Theme[];

before(async () => {
  browser = await launch();
  app = await serveBuild();
  samples = await serveSamples();
  every = await themes(browser, app);
  assert.ok(every.length >= 8, `the app registers ${every.length / 2} palettes`);
  assert.equal(new Set(every.map(({ values }) => values)).size, every.length);
});
after(async () => {
  await browser?.close();
  await app?.stop();
  await samples?.stop();
});

async function open(t: Test, sample: string): Promise<Page> {
  const page = await browser.open(`${samples.origin}/${sample}`);
  t.after(() => page.close());
  return page;
}

async function openWhole(t: Test, sample: string): Promise<Page> {
  const page = await open(t, sample);
  const { width, height } = await page.evaluate(
    "({ width: document.documentElement.scrollWidth, height: document.documentElement.scrollHeight })",
  );
  await resize(page, width, height);
  return page;
}

async function find(page: Page, drawn: string[]): Promise<Record<string, number>> {
  assert.deepEqual(
    await page.evaluate(
      `${JSON.stringify(drawn)}.filter((selector) => !document.querySelector("main " + selector))`,
    ),
    [],
    "the sample lacks what it is to show",
  );
  await page.evaluate(CONTRAST);
  return page.evaluate("contrast.find()");
}

type Worst = Record<string, { ratio: number; name: string }>;

class Ledger {
  readonly #failures: string[] = [];
  readonly #worst = new Map<string, { ratio: number; line: string }>();

  note(where: string, worst: Worst): void {
    for (const [kind, { ratio, name }] of Object.entries(worst)) {
      const line = `${kind} ${ratio.toFixed(2)}, ${where}: ${name}`;
      if (!(ratio >= (kind === "text" ? LEAST_TEXT : LEAST_LINE))) this.#failures.push(line);
      if (!(ratio >= (this.#worst.get(kind)?.ratio ?? Infinity))) {
        this.#worst.set(kind, { ratio, line });
      }
    }
  }

  close(t: Test): void {
    for (const { line } of this.#worst.values()) t.diagnostic(line);
    const { length } = this.#failures;
    assert.equal(length, 0, `${length} too faint:\n${this.#failures.slice(0, 20).join("\n")}`);
  }
}

async function measureEvery(t: Test, page: Page, found: Record<string, number>): Promise<void> {
  const ledger = new Ledger();
  for (const theme of every) {
    await paint(page, theme);
    const worst: Worst = await page.evaluate("contrast.measure()");
    assert.deepEqual(Object.keys(worst).sort(), Object.keys(found).sort());
    ledger.note(`${theme.palette} ${theme.scheme}`, worst);
  }
  ledger.close(t);
}

function hex(hue: number, saturation: number, lightness: number): string {
  const spread = saturation * Math.min(lightness, 1 - lightness);
  const channel = (n: number) => {
    const at = (n + hue / 30) % 12;
    const value = lightness - spread * Math.max(-1, Math.min(at - 3, 9 - at, 1));
    return Math.round(value * 255)
      .toString(16)
      .padStart(2, "0");
  };
  return `#${channel(0)}${channel(8)}${channel(4)}`;
}

const GRAYS = [0, 0.25, 0.5, 0.75, 1].map((lightness) => hex(0, 0, lightness));
const HUES = Array.from({ length: 12 }, (_, i) => i * 30).flatMap((hue) =>
  [1, 0.5].flatMap((saturation) =>
    [0.15, 0.35, 0.5, 0.65, 0.85].map((lightness) => hex(hue, saturation, lightness)),
  ),
);

test("every text of a deck can be read in every palette, light and dark", async (t) => {
  const page = await openWhole(t, SAMPLES.colorsDeck);
  const found = await find(page, DECK);
  t.diagnostic(`found ${JSON.stringify(found)}`);
  assert.ok(found.text >= 34);
  await measureEvery(t, page, found);
});

test("every text, edge, and colored border of a whiteboard can be read in every palette, light and dark", async (t) => {
  const page = await openWhole(t, SAMPLES.colorsBoard);
  const found = await find(page, BOARD);
  t.diagnostic(`found ${JSON.stringify(found)}`);
  for (const [kind, least] of Object.entries({
    text: 440,
    border: 136,
    "label border": 8,
    edge: 72,
    tip: 40,
  })) {
    assert.ok(found[kind] >= least, `found ${found[kind]} of ${kind}, want at least ${least}`);
  }
  await measureEvery(t, page, found);
});

test("what a color of a whiteboard's own draws can be read in every palette, whatever its hue and lightness", async (t) => {
  const page = await openWhole(t, SAMPLES.colorsBoard);
  await find(page, BOARD);
  const ledger = new Ledger();
  const colors = [...GRAYS, ...HUES];
  for (const theme of every) {
    await paint(page, theme);
    const worst: Worst[] = await page.evaluate(`(() => {
      const own = document.querySelectorAll('[style*="--hex"]');
      return ${JSON.stringify(colors)}.map((hex) => {
        for (const element of own) element.style.setProperty("--hex", hex);
        return contrast.measure(true);
      });
    })()`);
    assert.deepEqual(Object.keys(worst[0]).sort(), [
      "border",
      "edge",
      "label border",
      "text",
      "tip",
    ]);
    worst.forEach((one, i) => ledger.note(`${theme.palette} ${theme.scheme} ${colors[i]}`, one));
  }
  ledger.close(t);
});

test("colors 1 to 6 are the palette's red, orange, yellow, green, cyan, and purple, and a whiteboard's own keeps its hue", async (t) => {
  const page = await openWhole(t, SAMPLES.colorsBoard);
  for (const theme of every) {
    await paint(page, theme);
    const off: string[] = await page.evaluate(`(() => {
      const probe = document.body.appendChild(document.createElement("i"));
      const hueOf = (color) => {
        probe.style.color = "oklch(from " + color + " l c h)";
        const [, hue] = /^oklch\\([\\d.]+ [\\d.]+ ([\\d.]+)\\)$/.exec(getComputedStyle(probe).color);
        return Number(hue);
      };
      const off = [];
      const compare = (node, color) => {
        const [drawn, given] = [hueOf(getComputedStyle(node).borderTopColor), hueOf(color)];
        if (!(Math.abs(((drawn - given + 540) % 360) - 180) < 1)) {
          off.push(node.textContent.trim() + " in " + color + " has the hue " + drawn + ", not " + given);
        }
      };
      const named = (text) => {
        const nodes = [...document.querySelectorAll(".node")].filter((n) => n.textContent.trim() === text);
        if (nodes.length === 0) throw new Error("no node says " + text);
        return nodes;
      };
      const tokens = getComputedStyle(document.documentElement);
      for (const [digit, name] of Object.entries(${JSON.stringify(NAMES)})) {
        for (const node of named(digit)) compare(node, tokens.getPropertyValue("--" + name));
      }
      const [own] = named(${JSON.stringify(OWN)});
      for (const hex of ${JSON.stringify(HUES)}) {
        own.style.setProperty("--hex", hex);
        compare(own, hex);
      }
      probe.remove();
      return off;
    })()`);
    assert.deepEqual(off, [], `${theme.palette} ${theme.scheme}`);
  }
});

test("a page with no theme has the colors of web-foundation's GitHub palette, light and dark", async (t) => {
  const page = await open(t, SAMPLES.colorsDeck);
  const colors = (): Promise<string[]> =>
    page.evaluate(`(() => {
      const probe = document.body.appendChild(document.createElement("i"));
      const found = ${JSON.stringify(COLORS.split(" "))}.map((name) => {
        probe.style.color = "var(--" + name + ")";
        return name + " " + getComputedStyle(probe).color;
      });
      probe.remove();
      return found;
    })()`);
  for (const scheme of ["light", "dark"] as const) {
    await page.cdp("Emulation.setEmulatedMedia", {
      features: [{ name: "prefers-color-scheme", value: scheme }],
    });
    const own = await colors();
    const github = every.find((theme) => theme.palette === "github" && theme.scheme === scheme);
    assert.ok(github);
    await paint(page, github);
    assert.deepEqual(own, await colors(), scheme);
    await page.evaluate(`document.querySelector("#theme").remove()`);
  }
});

test("a whiteboard's labels cover no other and no edge of the board, and a small node's padding is an eighth of it, never more than a large one's", async (t) => {
  const page = await openWhole(t, SAMPLES.labelsBoard);
  const drawn: {
    labels: { name: string; left: number; top: number; right: number; bottom: number }[];
    reach: { width: number; height: number };
    nodes: { least: number; padding: number }[];
  } = await page.evaluate(`(() => {
    const main = document.querySelector("main");
    return {
      labels: [...document.querySelectorAll(".edges b")].map((label) => {
        const { left, top, right, bottom } = label.getBoundingClientRect();
        return { name: label.textContent.slice(0, 20), left, top, right, bottom };
      }),
      reach: { width: main.offsetWidth, height: main.offsetHeight },
      nodes: [...document.querySelectorAll(".node")].map((node) => ({
        least: Math.min(node.offsetWidth, node.offsetHeight),
        padding: parseFloat(getComputedStyle(node).paddingTop),
      })),
    };
  })()`);
  const { labels, reach, nodes } = drawn;
  assert.equal(labels.length, 9);
  for (const [i, one] of labels.entries()) {
    const inside =
      one.left >= 40 &&
      one.top >= 40 &&
      one.right <= reach.width - 40 &&
      one.bottom <= reach.height - 40;
    assert.ok(inside, `${one.name} is ${JSON.stringify(one)} in ${JSON.stringify(reach)}`);
    for (const other of labels.slice(i + 1)) {
      const apart =
        one.right <= other.left ||
        other.right <= one.left ||
        one.bottom <= other.top ||
        other.bottom <= one.top;
      assert.ok(apart, `${JSON.stringify(one)} covers ${JSON.stringify(other)}`);
    }
  }
  const largest = nodes.find(({ least }) => least === 200)?.padding ?? NaN;
  assert.deepEqual(
    nodes.map(({ padding }) => padding),
    nodes.map(({ least }) => Math.min(Math.floor(least / 8), largest)),
  );
});

test("twice the browser's font size leaves a whiteboard's text, padding, and labels as they were, and doubles a deck's", async (t) => {
  const boxes = (page: Page): Promise<string[]> =>
    page.evaluate(`[...document.querySelectorAll("main, main *")].map((element) => {
      const { fontSize, lineHeight, padding } = getComputedStyle(element);
      const { x, y, width, height } = element.getBoundingClientRect();
      const name = [element.localName, ...element.classList].join(".");
      return [name, fontSize, lineHeight, padding, x, y, width, height].join(" ");
    })`);
  const double = async (page: Page) => {
    await page.cdp("Page.setFontSizes", { fontSizes: { standard: 32, fixed: 26 } });
    await until(page, "getComputedStyle(document.documentElement).fontSize === '32px'");
    await page.evaluate(SETTLED);
  };

  const board = await openWhole(t, SAMPLES.colorsBoard);
  const was = await boxes(board);
  assert.ok(was.length >= 850, `found ${was.length} elements`);
  await double(board);
  assert.deepEqual(await boxes(board), was);

  const deck = await open(t, SAMPLES.colorsDeck);
  const size = `parseFloat(getComputedStyle(document.querySelector(".number")).fontSize)`;
  const small = await deck.evaluate(size);
  await double(deck);
  assert.equal(await deck.evaluate(size), 2 * small);
});

for (const width of [390, 1280]) {
  test(`at ${width}px a deck of long bullets, tables, code, and words scrolls only down, and a whiteboard no further than its nodes`, async (t) => {
    const reach = "document.documentElement.scrollWidth";
    const deck = await open(t, SAMPLES.longDeck);
    await resize(deck, width, 800);
    assert.equal(
      await deck.evaluate(reach),
      await deck.evaluate("document.documentElement.clientWidth"),
    );
    assert.deepEqual(
      await deck.evaluate(`[...document.querySelectorAll("main *")]
        .filter((box) => getComputedStyle(box).overflowX === "auto" && box.scrollWidth > box.clientWidth)
        .map((box) => box.className || box.localName)`),
      ["table", "pre"],
    );

    const board = await open(t, SAMPLES.longBoard);
    await resize(board, width, 800);
    assert.equal(
      await board.evaluate(reach),
      await board.evaluate("document.querySelector('main').offsetWidth"),
    );
  });
}
