// A file's text in the browser's field and the bytes an edit of it makes: text with no line
// changed gives back its bytes, whatever its endings and its byte order mark; a changed file keeps
// the ending of each line it keeps, and a new line takes the most common; bytes that aren't UTF-8
// are refused; the changes between two texts are the runs taken away and put in, and give the new
// text when applied to the old; a text past the bound is compared in pieces; and where its pieces
// are too alike, its lines are matched in order, which says where it may have missed one.

import assert from "node:assert/strict";
import { test } from "node:test";

import {
  MAX_PAIRS,
  diffLines,
  matchLines,
  pairsOf,
  piecesOf,
  readText,
  writeText,
} from "../../src/lines.ts";
import type { TextFile } from "../../src/lines.ts";
import { edited, generated, halfBlank } from "./support/texts.ts";

const bytes = (text: string): Uint8Array => new TextEncoder().encode(text);

const read = (text: string): TextFile => {
  const file = readText(bytes(text));
  assert.ok(file);
  return file;
};

const edit = (text: string, change: (held: string) => string): string => {
  const file = read(text);
  return decode(writeText(file, change(file.text)).bytes);
};

const decode = (written: Uint8Array): string =>
  new TextDecoder("utf-8", { ignoreBOM: true }).decode(written);

const ended = (lines: readonly string[], endings: (i: number) => string): string =>
  lines.map((line, i) => line + endings(i)).join("");

const alternating = (count: number): string[] =>
  Array.from({ length: count }, (_, i) => (i % 2 ? "a" : "b"));

test("text with no line changed gives back the same bytes", () => {
  for (const text of [
    "",
    "one line",
    "a\nb\n",
    "a\r\nb\r\n",
    "a\rb\rc",
    "a\r\nb\nc\rd\n\r\n\r\r\n",
    "﻿",
    "﻿a\r\nb",
    "﻿﻿two marks\n",
    "nul \0, line separator  , form feed \f, 🌊\r\n",
  ]) {
    assert.equal(
      edit(text, (held) => held),
      text,
      JSON.stringify(text),
    );
  }
});

test("a field's text has an LF for each ending, and no byte order mark", () => {
  assert.equal(read("﻿a\r\nb\rc\nd").text, "a\nb\nc\nd");
  assert.equal(read("﻿a").mark, true);
  assert.equal(read("a").mark, false);
});

test("a new line takes the file's one ending, and the mark stays", () => {
  assert.equal(
    edit("﻿a\r\nb\r\n", (t) => t.replace("b", "b\nnew")),
    "﻿a\r\nb\r\nnew\r\n",
  );
  assert.equal(
    edit("a\rb", (t) => `${t}\nc`),
    "a\rb\rc",
  );
  assert.equal(
    edit("one line", (t) => `${t}\n`),
    "one line\n",
  );
});

test("in a file of mixed endings each kept line keeps its own and new ones take the most common", () => {
  const mixed = "a\r\nb\nc\r\nd\re\r\nf";
  assert.equal(
    edit(mixed, () => "new\nb\nmore\nc\nd\nf\nlast"),
    "new\r\nb\nmore\r\nc\r\nd\rf\r\nlast",
  );
  assert.equal(
    edit(mixed, () => "b\nd"),
    "b\nd",
  );
  assert.equal(
    edit(mixed, () => "d\na\nb\nc"),
    "d\r\na\r\nb\nc",
    "a line moved is a new one",
  );
  assert.equal(
    edit("a\nb\r\nc", () => "x\ny\nz"),
    "x\ny\nz",
    "of two as common, the first in the file",
  );
});

test("bytes that aren't UTF-8 are no text", () => {
  for (const bad of [[0xff], [0x61, 0x80], [0xc3], [0xed, 0xa0, 0x80], [0xff, 0xfe, 0x61, 0x00]]) {
    assert.equal(readText(new Uint8Array(bad)), undefined);
  }
});

test("4,700 lines, half of them blank, changed at both ends, keep every ending", () => {
  const before = halfBlank(4700);
  const ending = (i: number) => (i % 10 === 3 ? "\n" : "\r\n");
  const after = before.with(0, "first").with(-2, "last");
  const file = read(ended(before, ending));
  const { bytes: written, unsure } = writeText(file, `${after.join("\n")}\n`);
  assert.equal(decode(written), ended(after, ending));
  assert.equal(unsure, false);
  assert.deepEqual(diffLines(before, after), [
    { old: { start: 0, count: 1 }, edited: { start: 0, count: 1 } },
    { old: { start: 4698, count: 1 }, edited: { start: 4698, count: 1 } },
  ]);
});

test("in a piece too alike to compare lines are matched in order, and one that may be missed is told", () => {
  const body = alternating(6000);
  const ending = (i: number) => (i % 3 ? "\r\n" : "\n");
  const before = ["old", ...body, "old"];
  const file = read(ended(before, ending));

  const ends = ["new", ...body, "new"];
  const exact = writeText(file, `${ends.join("\n")}\n`);
  const kept = ended(body, (i) => ending(i + 1));
  assert.equal(decode(exact.bytes), `new\r\n${kept}new\r\n`);
  assert.equal(exact.unsure, false, "every line that could be kept was");

  const within = ends.toSpliced(3000, 0, "a", "a", "a");
  const told = writeText(file, `${within.join("\n")}\n`);
  assert.equal(readText(told.bytes)?.text, `${within.join("\n")}\n`);
  assert.equal(told.unsure, true);

  const same = writeText(
    read(ended(["\n", ...before], (i) => (i ? "\r\n" : ""))),
    `\n${within.join("\n")}\n`,
  );
  assert.equal(same.unsure, false, "every line there ends in the most common");
});

test("lines moved across thousands of two kinds anchor nothing", () => {
  const body = alternating(6000);
  const moved = Array.from({ length: 10 }, (_, i) => `moved ${i}`);
  const before = ["old", ...body, ...moved, "end"];
  const after = [...moved, ...body, "new", "end"];
  assert.equal(piecesOf([before, after]).length, 1);
  assert.equal(diffLines(before, after), undefined);
  const { matched } = matchLines(before, after);
  assert.deepEqual(
    matched.slice(10, 6010),
    body.map((_, i) => i + 1),
  );
});

test("a block moved past repeated lines in a long text leaves them their endings, and says it may not", () => {
  const ending = (i: number) => (i % 5 ? "\r\n" : "\n");
  const rows = alternating(400);
  const moved = Array.from({ length: 100 }, (_, i) => `moved ${i}`);
  const [head, tail] = [halfBlank(2500), halfBlank(2500).map((line) => line && `${line} again`)];
  const before = ["old", ...head, ...rows, ...moved, ...tail, "old end"];
  const after = ["new", ...head, ...moved, ...rows, ...tail, "new end"];
  assert.ok(piecesOf([before, after]).length > 1);
  const { bytes: written, unsure } = writeText(
    read(ended(before, ending)),
    `${after.join("\n")}\n`,
  );
  const result = readText(written);
  assert.equal(result?.text, `${after.join("\n")}\n`);
  const from = 1 + head.length;
  assert.deepEqual(
    result?.endings.slice(from + moved.length, from + moved.length + rows.length),
    rows.map((_, i) => ending(from + i)),
  );
  assert.equal(unsure, true);
});

test("500 kB of two kinds of line, mixed endings, changed at both ends, is written exactly", () => {
  const body = Array.from(
    { length: 125_000 },
    (_, i) => `${i % 3 ? "a" : "b"}${i % 2 ? "\r\n" : "\n"}`,
  );
  const file = read(body.join(""));
  const { bytes: written } = writeText(file, `x\n${file.text}y`);
  assert.equal(readText(written)?.text, `x\n${file.text}y`);
});

test("the changes between two texts are each run taken away and the run in its place, none past the bound", () => {
  assert.deepEqual(diffLines(["a", "b", "c", "d"], ["a", "B", "c", "d", "e"]), [
    { old: { start: 1, count: 1 }, edited: { start: 1, count: 1 } },
    { old: { start: 4, count: 0 }, edited: { start: 4, count: 1 } },
  ]);
  assert.deepEqual(diffLines(["a"], ["a"]), []);
  const many = Array.from({ length: Math.ceil(Math.sqrt(MAX_PAIRS)) + 1 }, () => "same");
  const differ = (line: string) => [line, "x", ...many, line];
  assert.equal(diffLines(differ("a"), differ("b").toSpliced(1, 1)), undefined);
});

test("the changes between generated texts, whole or in pieces, give the new text when applied to the old", () => {
  const random = generated(11);
  let inPieces = 0;
  for (let round = 0; round < 400; round += 1) {
    const before = random.text(200 + random.below(400));
    const after = edited(random, before, { moves: round % 2 === 1 });
    const pairs = pairsOf([before, after], piecesOf([before, after]));
    for (const most of [MAX_PAIRS, pairs - 1]) {
      const hunks = diffLines(before, after, most);
      if (!hunks) continue;
      if (most < MAX_PAIRS) inPieces += 1;
      const applied = hunks.toReversed().reduce<string[]>((lines, hunk) => {
        const { start, count } = hunk.edited;
        return lines.toSpliced(
          hunk.old.start,
          hunk.old.count,
          ...after.slice(start, start + count),
        );
      }, before);
      assert.deepEqual(applied, after);
      const { matched, missed } = matchLines(before, after, most);
      const kept = matched.filter((line) => line !== undefined);
      assert.ok(matched.every((line, i) => line === undefined || before[line] === after[i]));
      assert.ok(kept.every((line, i) => i === 0 || line > (kept[i - 1] ?? -1)));
      const put = hunks.reduce((sum, hunk) => sum + hunk.edited.count, 0);
      if (missed.length === 0) assert.equal(kept.length, after.length - put);
      else assert.ok(kept.length > after.length - put);
    }
  }
  assert.ok(inPieces > 250, `${inPieces} compared in pieces`);
});
