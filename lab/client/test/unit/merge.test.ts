// The three-way merge by line: both sides' changes stand, one both made alike stands once, and one
// they made differently is a conflict between labelled markers, its ends that both have alike out
// of it; the markers are told from any the texts already hold; what is left of them is counted
// whole and in part, a label cut short included; texts merged in pieces merge as the whole does;
// and a text past the lines or the pairs is refused, one just under both merged.

import assert from "node:assert/strict";
import { test } from "node:test";

import { MAX_PAIRS, pairsOf, piecesOf } from "../../src/lines.ts";
import {
  MAX_LINES,
  TOO_ALIKE,
  TOO_LONG,
  conflictsLeft,
  mergeLines,
  type MergedText,
} from "../../src/merge.ts";
import { edited, generated, halfBlank } from "./support/texts.ts";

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

test("a text past the pairs is refused, the lines ahead of the first change and after the last aside", () => {
  const side = Math.ceil(Math.sqrt(MAX_PAIRS)) + 1;
  const many = Array.from({ length: side }, () => "same");
  assert.deepEqual(mergeLines(["o", ...many, "o"], ["a", ...many, "a"], ["b", ...many, "b"], 2), {
    refused: TOO_ALIKE,
  });
  const merged = mergeLines([...many, "o"], [...many, "a"], [...many, "b"], 2);
  assert.ok(!("refused" in merged));
});

test("as many lines as Merge takes, with nearly as many pairs, merge", () => {
  let seed = 1;
  const random = () => (seed = (seed * 48271) % 2147483647) / 2147483647;
  const text = () => Array.from({ length: MAX_LINES }, () => `${Math.floor(random() * 330)}`);
  const [original, yours, newer] = [text(), text(), text()];
  const texts = [original, yours, newer];
  assert.ok(pairsOf(texts, piecesOf(texts)) > 0.9 * MAX_PAIRS);
  assert.ok(!("refused" in mergeLines(original, yours, newer, 2)));
});

test("as many lines as Merge takes, half of them blank, changed at both ends by both, merge", () => {
  for (const count of [4700, MAX_LINES]) {
    const original = halfBlank(count);
    const yours = original.with(0, "my first").with(-4, "my last");
    const newer = original.with(2, "their first").with(-2, "their last");
    assert.deepEqual(mergeLines(original, yours, newer, 2), {
      text: newer.with(0, "my first").with(-4, "my last").join("\n"),
      markers: undefined,
    });
    const other = mergeLines(original, yours, original.with(0, "their first").with(-2, "x"), 2);
    assert.ok(!("refused" in other) && other.markers);
    assert.ok(other.text.startsWith(`${YOURS}\nmy first\n`));
    assert.deepEqual(conflictsLeft(other.text, other.markers), { conflicts: 1, strays: [] });
  }
});

test("wherever pieces are cut, changes with a line between them are apart, and those that touch a conflict", () => {
  const original = halfBlank(400);
  const ends = original.with(0, "ends").with(-1, "ends");
  const most = 20_000;
  for (let at = 2; at < 396; at += 1) {
    const yours = ends.with(at, "mine");
    const apart = original.with(at + 2, "theirs");
    assert.ok(piecesOf([original, yours, apart], most).length > 1);
    assert.deepEqual(mergeLines(original, yours, apart, 2, most), {
      text: yours.with(at + 2, "theirs").join("\n"),
      markers: undefined,
    });
    for (const touching of [at, at + 1]) {
      const newer = original.with(touching, "theirs");
      const merged = mergeLines(original, yours, newer, 2, most);
      assert.ok(!("refused" in merged) && merged.markers, `line ${at}`);
      assert.equal(conflictsLeft(merged.text, merged.markers).conflicts, 1);
    }
  }
});

test("generated texts merged in pieces merge as the whole does, and to each side's own lines", () => {
  const random = generated(7);
  let [inPieces, conflicts] = [0, 0];
  for (let round = 0; round < 600; round += 1) {
    const original = random.text(200 + random.below(400));
    const yours = edited(random, original);
    const newer = edited(random, original);
    const texts = [original, yours, newer];
    const whole = mergeLines(original, yours, newer, 4);
    const most = pairsOf(texts, piecesOf(texts)) - 1;
    const merged = mergeLines(original, yours, newer, 4, most);
    if ("refused" in merged) continue;
    inPieces += 1;
    assert.deepEqual(merged, whole);
    if (merged.markers) conflicts += 1;
    for (const [side, taken] of [
      [yours, "yours"],
      [newer, "newer"],
    ] as const) {
      const held: ReadonlySet<string> = new Set(resolved(merged, taken));
      const added = side.filter((line) => !original.includes(line));
      assert.ok(added.every((line) => held.has(line)));
      const neither = original.filter((line) => !yours.includes(line) && !newer.includes(line));
      assert.ok(neither.every((line) => !held.has(line)));
    }
  }
  assert.ok(inPieces > 500 && conflicts > 20, `${inPieces} in pieces, ${conflicts} in conflict`);
});

test("generated changes on one side alone, lines moved too, merge cleanly to that side", () => {
  const random = generated(5);
  for (let round = 0; round < 200; round += 1) {
    const original = random.text(200 + random.below(400));
    const changed = edited(random, original, { moves: true });
    const most = pairsOf([original, changed], piecesOf([original, changed])) - 1;
    const clean = { text: changed.join("\n"), markers: undefined };
    for (const merged of [
      mergeLines(original, changed, original, 2, most),
      mergeLines(original, original, changed, 2, most),
      mergeLines(original, changed, changed, 2, most),
    ]) {
      if (!("refused" in merged)) assert.deepEqual(merged, clean);
    }
  }
});

function resolved({ text }: MergedText, taken: "yours" | "newer"): string[] {
  let side: "both" | "yours" | "newer" = "both";
  return lines(text).filter((line) => {
    if (line === YOURS) side = "yours";
    else if (line === BETWEEN) side = "newer";
    else if (line === NEWER) side = "both";
    else return side === "both" || side === taken;
    return false;
  });
}
