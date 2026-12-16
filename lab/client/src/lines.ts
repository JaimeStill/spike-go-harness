// A file's text as a person edits it in the browser's plain field, and the bytes an edit makes. A
// field holds every line ending as one LF, and a decoder drops a byte order mark, so a file is read
// from its bytes into its lines, each line's own ending, and whether a mark leads it, and an edit's
// bytes are built from those: each line the edit didn't change keeps its ending, each new one takes
// the file's most common, and the mark stays. Text with no line changed gives back the same bytes.
//
// Only a file whose endings are mixed needs its lines matched to the edit's. node-diff3 matches
// those between the first changed line and the last, unless they hold more than MAX_PAIRS pairs of
// equal lines, which could take it seconds and hundreds of megabytes: past that every line between
// them takes the most common ending, its text exact all the same. The same comparison, under the
// same bound, gives the changes between two versions, which the editor lists, and a merge
// (merge.ts) counts the pairs too. It touches no DOM, so the unit tier drives it.

import { diffIndices } from "node-diff3";

/** The most pairs of equal lines, one from the file and one from the edit, that are matched: five
 * million, at most about a third of a second. */
export const MAX_PAIRS = 5_000_000;

/** A file of UTF-8 text. */
export interface TextFile {
  /** Whether a byte order mark leads it. */
  mark: boolean;
  /** Its text as a field holds it, every line ending an LF, without the mark. */
  text: string;
  /** Its lines, without their endings; one more than `endings`. */
  lines: readonly string[];
  /** The ending of each line but the last. */
  endings: readonly string[];
}

const ENDING = /\r\n|\r|\n/;
const MARK = "﻿";

/** The file whose bytes are `bytes`; undefined when they aren't UTF-8. */
export function readText(bytes: Uint8Array): TextFile | undefined {
  let decoded: string;
  try {
    decoded = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true }).decode(bytes);
  } catch {
    return undefined;
  }
  const mark = decoded.startsWith(MARK);
  const body = mark ? decoded.slice(MARK.length) : decoded;
  const lines = body.split(ENDING);
  const endings = body.match(new RegExp(ENDING, "g")) ?? [];
  return { mark, text: lines.join("\n"), lines, endings };
}

/** The bytes of `file` edited to `text`, a field's, whose every line ending is an LF. */
export function writeText(file: TextFile, text: string): Uint8Array<ArrayBuffer> {
  const common = commonEnding(file.endings);
  let written = common === "\n" ? text : text.replaceAll("\n", common);
  if (new Set(file.endings).size > 1) {
    const lines = text.split("\n");
    const kept = matchLines(file.lines, lines);
    const last = lines.length - 1;
    written = lines
      .map((line, i) => (i === last ? line : line + (file.endings[kept[i] ?? -1] ?? common)))
      .join("");
  }
  return new TextEncoder().encode(file.mark ? MARK + written : written);
}

/** The line of `before` that each line of `after` is, undefined for a new one: the lines ahead of
 * the first change and after the last, and between them the longest run in order that both hold, or
 * none past MAX_PAIRS. */
export function matchLines(
  before: readonly string[],
  after: readonly string[],
): (number | undefined)[] {
  const matched = after.map((): number | undefined => undefined);
  let [from, to] = [0, 0];
  const keep = (until: number) => {
    for (; to < until; from += 1, to += 1) matched[to] = from;
  };
  for (const { old, edited } of diffLines(before, after) ?? [spanOf(before, after)]) {
    keep(edited.start);
    from = old.start + old.count;
    to = edited.start + edited.count;
  }
  keep(after.length);
  return matched;
}

/** A run of lines: the index of its first, and how many. */
export interface Run {
  start: number;
  count: number;
}

/** One change: the run of the old lines it takes away, and the run of the new ones in its place. */
export interface Hunk {
  old: Run;
  edited: Run;
}

/** The changes that make `before` into `after`, in order, none for equal lines; undefined when the
 * lines between the first and the last hold more than MAX_PAIRS pairs of equal lines. */
export function diffLines(
  before: readonly string[],
  after: readonly string[],
): readonly Hunk[] | undefined {
  const { old, edited } = spanOf(before, after);
  const a = before.slice(old.start, old.start + old.count);
  const b = after.slice(edited.start, edited.start + edited.count);
  if (equalPairs(a, b) > MAX_PAIRS) return undefined;
  return diffIndices(a, b).map(({ buffer1, buffer2 }) => ({
    old: { start: old.start + buffer1[0], count: buffer1[1] },
    edited: { start: edited.start + buffer2[0], count: buffer2[1] },
  }));
}

/** How many lines all of `lists` begin with alike, the head, and how many of the rest they all end
 * with alike, the tail. */
export function sharedEnds(...lists: readonly (readonly string[])[]): {
  head: number;
  tail: number;
} {
  const [first = [], ...others] = lists;
  const shortest = Math.min(...lists.map(({ length }) => length));
  let head = 0;
  while (head < shortest && others.every((l) => l[head] === first[head])) head += 1;
  let tail = 0;
  while (tail < shortest - head && others.every((l) => l.at(-1 - tail) === first.at(-1 - tail))) {
    tail += 1;
  }
  return { head, tail };
}

/** How many pairs of equal lines `before` and `after` hold, one from each, which is what comparing
 * them costs. */
export function equalPairs(before: readonly string[], after: readonly string[]): number {
  const counts = new Map<string, number>();
  for (const line of before) counts.set(line, (counts.get(line) ?? 0) + 1);
  return after.reduce((pairs, line) => pairs + (counts.get(line) ?? 0), 0);
}

function spanOf(before: readonly string[], after: readonly string[]): Hunk {
  const { head, tail } = sharedEnds(before, after);
  return {
    old: { start: head, count: before.length - tail - head },
    edited: { start: head, count: after.length - tail - head },
  };
}

function commonEnding(endings: readonly string[]): string {
  const counts = new Map<string, number>();
  for (const ending of endings) counts.set(ending, (counts.get(ending) ?? 0) + 1);
  return [...counts].reduce((most, next) => (next[1] > most[1] ? next : most), ["\n", 0])[0];
}
