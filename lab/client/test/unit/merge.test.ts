// The three-way merge by line: both sides' changes stand, one both made alike stands once, and one
// they made differently is a conflict between labelled markers, its ends that both have alike out
// of it; the markers are told from any the texts already hold; what is left of them is counted
// whole and in part, a label cut short included; and a text past the lines or the pairs is
// refused, in a time that freezes nothing.

import assert from "node:assert/strict";
import { test } from "node:test";

import { MAX_PAIRS, equalPairs } from "../../src/lines.ts";
import {
  MAX_LINES,
  TOO_ALIKE,
  TOO_LONG,
  conflictsLeft,
  mergeLines,
  type MergedText,
} from "../../src/merge.ts";

const lines = (text: string): string[] => text.split("\n");

const merge = (original: string, yours: string, newer: string, version = 4): MergedText => {
  const merged = mergeLines(lines(original), lines(yours), lines(newer), version);
  assert.ok(!("refused" in merged));
  return merged;
};

const YOURS = "<<<<<<< Your text";
const BETWEEN = "======= Your text above, version 4 below";
const NEWER = ">>>>>>> Version 4";

test("changes to different lines both stand, and one both made alike stands once", () => {
  assert.deepEqual(merge("a\nb\nc\nd\ne\n", "A\nb\nc\nd\ne\n", "a\nb\nc\nd\nE\nf\n"), {
    text: "A\nb\nc\nd\nE\nf\n",
    markers: undefined,
  });
  assert.equal(merge("a\nb\nc", "a\nX\nc", "a\nX\nc").text, "a\nX\nc");
  assert.equal(merge("a\nb\nc", "a\nb\nc", "new").text, "new");
  assert.equal(merge("", "", "").text, "");
  assert.equal(merge("a", "a\nb", "a").text, "a\nb");
});

test("a conflict stands between markers, without the lines at its ends that both have alike", () => {
  const { text, markers } = merge("1\n2\n3\n", "1\nsame\nmine\n3\n", "1\nsame\ntheirs\n3\n");
  assert.equal(text, `1\nsame\n${YOURS}\nmine\n${BETWEEN}\ntheirs\n${NEWER}\n3\n`);
  assert.deepEqual(markers, { yours: YOURS, between: BETWEEN, newer: NEWER });
  assert.equal(
    merge("a\nb\nc", "a\nc", "a\nB\nc").text,
    `a\n${YOURS}\n${BETWEEN}\nB\n${NEWER}\nc`,
    "a line one side took away",
  );
});

test("the markers are longer than any the texts hold that could be taken for them", () => {
  const plain = "<<<<<<< HEAD\n=======\n>>>>>>> main\nTitle\n=======\n";
  assert.equal(merge(`${plain}x`, `${plain}a`, `${plain}b`).markers?.yours, YOURS);
  for (const own of [YOURS, BETWEEN, NEWER, `quoted ${NEWER} again`]) {
    const { text, markers } = merge(`${own}\nx`, `${own}\na`, `${own}\nb`);
    assert.ok(markers);
    assert.equal(markers.yours, `<${YOURS}`);
    assert.deepEqual(conflictsLeft(text, markers), { conflicts: 1, strays: [] });
    assert.deepEqual(conflictsLeft(`${own}\na`, markers), { conflicts: 0, strays: [] });
  }
});

test("what is left counts whole conflicts, and names the marker lines of the others", () => {
  const markers = { yours: YOURS, between: BETWEEN, newer: NEWER };
  const whole = [YOURS, "a", BETWEEN, "b", NEWER];
  const left = (...parts: string[]) => conflictsLeft(parts.join("\n"), markers);
  assert.deepEqual(left("a", "b"), { conflicts: 0, strays: [] });
  assert.deepEqual(left(...whole, "x", ...whole), { conflicts: 2, strays: [] });
  assert.deepEqual(left(...whole.slice(2), ...whole), { conflicts: 1, strays: [BETWEEN, NEWER] });
  assert.deepEqual(left(...whole.slice(0, 4), ...whole), {
    conflicts: 1,
    strays: [YOURS, BETWEEN],
  });
  assert.deepEqual(left(YOURS, "a", NEWER), { conflicts: 0, strays: [YOURS, NEWER] });
  assert.deepEqual(left("======="), { conflicts: 0, strays: [] });
  assert.deepEqual(left(">>>>>>> Version"), { conflicts: 0, strays: [NEWER] }, "a label cut short");
  assert.deepEqual(left(`joined${YOURS} on`), { conflicts: 0, strays: [YOURS] });
});

test("a text over the lines is refused, and one of as many merges", () => {
  const most = Array.from({ length: MAX_LINES }, (_, i) => `${i}`);
  const text = [...most, ""];
  assert.ok(!("refused" in mergeLines(text, text.with(0, "x"), text.with(-2, "y"), 2)));
  const over = ["x", ...text];
  for (const [original, yours, newer] of [
    [over, text, text],
    [text, over, text],
    [text, text, over],
  ] as const) {
    assert.deepEqual(mergeLines(original, yours, newer, 2), { refused: TOO_LONG });
  }
});

test("a text past the pairs is refused at once, the lines ahead of the first change and after the last aside", () => {
  const side = Math.ceil(Math.sqrt(MAX_PAIRS)) + 1;
  const many = Array.from({ length: side }, () => "same");
  const began = performance.now();
  assert.deepEqual(mergeLines(["o", ...many, "o"], ["a", ...many, "a"], ["b", ...many, "b"], 2), {
    refused: TOO_ALIKE,
  });
  const merged = mergeLines([...many, "o"], [...many, "a"], [...many, "b"], 2);
  assert.ok(!("refused" in merged));
  assert.ok(performance.now() - began < 500);
});

test("the most of random lines that merges takes under three seconds", () => {
  let seed = 1;
  const random = () => (seed = (seed * 48271) % 2147483647) / 2147483647;
  const text = () => Array.from({ length: MAX_LINES }, () => `${Math.floor(random() * 330)}`);
  const [original, yours, newer] = [text(), text(), text()];
  assert.ok(equalPairs(original, yours) > 0.9 * MAX_PAIRS);
  const began = performance.now();
  assert.ok(!("refused" in mergeLines(original, yours, newer, 2)));
  assert.ok(performance.now() - began < 3000);
});
