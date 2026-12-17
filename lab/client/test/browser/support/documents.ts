// The documents module's sample pages: the decks and whiteboards its Show made, committed beside
// their sources in the module's tests, served as files, and the palettes the app registers, read
// from its page, as the custom properties a viewer gives a document's page.
// See documents/canvas/test/samples_test.go
// See documents/slides/test/samples_test.go

import { readFileSync } from "node:fs";

import { serve } from "@standards-lab/web-tooling/server.js";
import type { Server } from "@standards-lab/web-tooling/server.js";
import { SETTLED } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import { mounted } from "./app.ts";
import type { Served } from "./build.ts";

/** The sample pages, each at its path under the server serveSamples starts. */
export const SAMPLES = {
  /** A deck of every element that Markdown draws. */
  colorsDeck: "slides/test/testdata/colors.slides.md.html",
  /** A whiteboard of every element and color, in groups of every color listed before and after. */
  colorsBoard: "canvas/test/testdata/colors.canvas.html",
  /** A deck of what is too long for a slide: bullets, columns, a line of code, and a word. */
  longDeck: "slides/test/testdata/long.slides.md.html",
  /** A whiteboard of 200 nodes, a text longer than its node and a long group label among them. */
  longBoard: "canvas/test/testdata/long.canvas.html",
  /** A whiteboard of edges that share their ends, under short labels and long, and small nodes. */
  labelsBoard: "canvas/test/testdata/labels.canvas.html",
};

const DOCUMENTS = "../../documents";

/** Serves the documents module's directory, the sample pages in it. */
export const serveSamples = (): Promise<Server> => serve({ root: DOCUMENTS });

/** A sample page's HTML, as Show made it. */
export const sampleHTML = (sample: string): string =>
  readFileSync(`${DOCUMENTS}/${sample}`, "utf8");

/** The names of the 16 colors a palette gives, without their dashes. */
export const COLORS =
  "bg bg-1 bg-2 border border-2 fg fg-2 fg-3 red orange yellow green cyan blue purple magenta";

/** One palette the app registers, in light or in dark. */
export interface Theme {
  palette: string;
  scheme: "light" | "dark";
  /** The theme's color-scheme and its 16 colors, as declarations. */
  values: string;
}

/** Every palette the app registers, each in light and in dark, as the app's own styles give it. */
export async function themes(browser: Browser, app: Served): Promise<Theme[]> {
  const page = await browser.open(`${app.origin}${app.base}`);
  try {
    await mounted(page, "app-chat");
    return await page.evaluate(`(() => {
      const root = document.documentElement;
      const names = globalThis[Symbol.for("web-foundation.registry")].color;
      return names.flatMap((palette) => ["light", "dark"].map((scheme) => {
        root.setAttribute("data-palette", palette);
        root.setAttribute("data-scheme", scheme);
        const style = getComputedStyle(root);
        const colors = ${JSON.stringify(COLORS.split(" "))}.map((name) => {
          const value = style.getPropertyValue("--" + name);
          if (!value) throw new Error(palette + " has no --" + name);
          return "--" + name + ":" + value;
        });
        return { palette, scheme, values: ["color-scheme:" + scheme, ...colors].join(";") };
      }));
    })()`);
  } finally {
    await page.close();
  }
}

/** Gives the page the theme as a viewer does, in a style element of its own, in no layer. It throws
 * when the page doesn't take one of the theme's values. */
export const paint = (page: Page, { values }: Theme): Promise<void> =>
  page.evaluate(`(() => {
    const style = document.querySelector("#theme") ?? document.createElement("style");
    style.id = "theme";
    style.textContent = ${JSON.stringify(`:root{${values}}`)};
    document.head.append(style);
    const given = style.sheet.cssRules[0].style;
    const taken = getComputedStyle(document.documentElement);
    for (const name of given) {
      const [value, want] = [taken.getPropertyValue(name), given.getPropertyValue(name)];
      if (value !== want) throw new Error(name + " is " + value + ", not " + want);
    }
  })()`);

/** Sets the page's window to `width` by `height`, resolving once the page is drawn in it. */
export async function resize(page: Page, width: number, height: number): Promise<void> {
  await page.cdp("Emulation.setDeviceMetricsOverride", {
    width,
    height,
    deviceScaleFactor: 1,
    mobile: false,
  });
  await page.evaluate(SETTLED);
}
