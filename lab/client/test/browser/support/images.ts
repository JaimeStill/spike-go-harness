// Images for the chat view's cases: a real PNG of any size, as the data URL a message carries,
// files attached through the composer's own picker, and what the composer and the thread show of
// each.

import { crc32, deflateSync } from "node:zlib";

import type { Page } from "@standards-lab/web-tooling/browser.js";

import { wav } from "./clips.ts";
import type { Sound } from "./clips.ts";

const chunk = (type: string, data: Buffer): Buffer => {
  const body = Buffer.concat([Buffer.from(type, "latin1"), data]);
  const length = Buffer.alloc(4);
  const sum = Buffer.alloc(4);
  length.writeUInt32BE(data.length);
  sum.writeUInt32BE(crc32(body));
  return Buffer.concat([length, body, sum]);
};

/** A `width` by `height` PNG, a gradient of gray from one corner to the other, as a base64 data
 * URL. */
export function pngURL(width: number, height: number): string {
  const header = Buffer.alloc(13);
  header.writeUInt32BE(width, 0);
  header.writeUInt32BE(height, 4);
  header.set([8, 0, 0, 0, 0], 8);
  const rows = Buffer.alloc((width + 1) * height);
  for (let y = 0; y < height; y += 1) {
    for (let x = 0; x < width; x += 1) {
      rows[y * (width + 1) + x + 1] = 40 + Math.floor((175 * (x / width + y / height)) / 2);
    }
  }
  const png = Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk("IHDR", header),
    chunk("IDAT", deflateSync(rows)),
    chunk("IEND", Buffer.alloc(0)),
  ]);
  return `data:image/png;base64,${png.toString("base64")}`;
}

/** A file to attach: its name, and the data URL it holds, its type the URL's unless it gives one; or
 * its type and size, its bytes zero; or its type and the sound of the WAV the page makes it from; or
 * its type and the parts the page joins it from, each a data URL's bytes repeated a count of times. */
export type Attached = { name: string } & (
  | { url: string; type?: string }
  | { type: string; size: number }
  | { type: string; sound: Sound }
  | { type: string; parts: (readonly [url: string, count: number])[] }
);

/** Attaches `files` through the composer's picker, as choosing them in it does. */
export const attach = (page: Page, files: Attached[]): Promise<void> =>
  page.evaluate(`(async () => {
    const picked = new DataTransfer();
    for (const file of ${JSON.stringify(files)}) {
      const repeated = async ([url, count]) =>
        Array(count).fill(new Uint8Array(await (await fetch(url)).arrayBuffer()));
      const bytes = file.sound
        ? (${wav})(file.sound)
        : file.parts
          ? new Blob((await Promise.all(file.parts.map(repeated))).flat())
          : file.url === undefined
            ? new Uint8Array(file.size)
            : await (await fetch(file.url)).arrayBuffer();
      const type = file.type ?? file.url.slice("data:".length, file.url.indexOf(";"));
      picked.items.add(new File([bytes], file.name, { type }));
    }
    const composer = document.querySelector("sl-composer");
    const picker = composer.shadowRoot.querySelector("#picker");
    picker.files = picked.files;
    picker.dispatchEvent(new Event("change"));
    await composer.updateComplete;
  })()`);

/** The names of the files the composer holds, as its chips show them. */
export const attachments = (page: Page): Promise<string[]> =>
  page.evaluate(
    `[...document.querySelector("sl-composer").shadowRoot.querySelectorAll(".attachment .name")].map((el) => el.textContent)`,
  );

/** An image the thread shows: its source, its accessible name, and its caption. */
export interface ShownImage {
  src: string;
  alt: string;
  caption: string;
}

/** The thread's images, in order. */
export const threadImages = (page: Page): Promise<ShownImage[]> =>
  page.evaluate(
    `[...document.querySelector("sl-chat-thread").shadowRoot.querySelectorAll("figure:has(img)")].map((figure) => ({
      src: figure.querySelector("img").getAttribute("src"),
      alt: figure.querySelector("img").alt,
      caption: figure.querySelector("figcaption").textContent,
    }))`,
  );
