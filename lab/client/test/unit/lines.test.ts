// A file's text in the browser's field and the bytes an edit of it makes: text with no line
// changed gives back its bytes, whatever its endings and its byte order mark; a changed file keeps
// the ending of each line it keeps, and a new line takes the most common; bytes that aren't UTF-8
// are refused; the changes between two texts are the runs taken away and put in; and a comparison
// past the bound is left out, its lines still exact.

import assert from "node:assert/strict";
import { test } from "node:test";

import { MAX_PAIRS, diffLines, matchLines, readText, writeText } from "../../src/lines.ts";
import type { TextFile } from "../../src/lines.ts";

const bytes = (text: string): Uint8Array => new TextEncoder().encode(text);

const read = (text: string): TextFile => {
  const file = readText(bytes(text));
  assert.ok(file);
  return file;
};

const edit = (text: string, change: (held: string) => string): string => {
  const file = read(text);
  return new TextDecoder("utf-8", { ignoreBOM: true }).decode(writeText(file, change(file.text)));
};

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

test("past the bound the lines between the first change and the last match none, and those around them do", () => {
  const many = Array.from({ length: Math.ceil(Math.sqrt(MAX_PAIRS)) + 1 }, () => "same");
  const before = ["head", "old", ...many, "old", "tail"];
  const after = ["head", "new", ...many, "new", "more", "tail"];
  const matched = matchLines(before, after);
  assert.equal(matched[0], 0);
  assert.equal(matched.at(-1), before.length - 1);
  assert.ok(matched.slice(1, -1).every((line) => line === undefined));

  const endings = before.map((_, i) => (i % 3 ? "\n" : "\r\n"));
  const file = read(before.map((line, i) => line + endings[i]).join(""));
  const written = new TextDecoder().decode(writeText(file, `${after.join("\n")}\n`));
  assert.deepEqual(written.split(/\r?\n/), [...after, ""]);
  assert.ok(written.startsWith("head\r\nnew\nsame\nsame\n"));
});

test("500 kB of two kinds of line, mixed endings, changed at both ends, is written within two seconds", () => {
  const body = Array.from(
    { length: 125_000 },
    (_, i) => `${i % 3 ? "a" : "b"}${i % 2 ? "\r\n" : "\n"}`,
  );
  const file = read(body.join(""));
  const began = performance.now();
  const written = writeText(file, `x\n${file.text}y`);
  assert.ok(performance.now() - began < 2000);
  assert.equal(readText(written)?.text, `x\n${file.text}y`);
});

test("the changes between two texts are each run taken away and the run in its place, none past the bound", () => {
  assert.deepEqual(diffLines(["a", "b", "c", "d"], ["a", "B", "c", "d", "e"]), [
    { old: { start: 1, count: 1 }, edited: { start: 1, count: 1 } },
    { old: { start: 4, count: 0 }, edited: { start: 4, count: 1 } },
  ]);
  assert.deepEqual(diffLines(["a"], ["a"]), []);
  const many = Array.from({ length: Math.ceil(Math.sqrt(MAX_PAIRS)) + 1 }, () => "same");
  assert.equal(diffLines(["a", ...many, "a"], ["b", ...many, "b"]), undefined);
});
