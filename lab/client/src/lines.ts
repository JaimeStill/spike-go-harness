// A file's text as a person edits it in the browser's plain field, and the bytes an edit makes. A
// field holds every line ending as one LF, and a decoder drops a byte order mark, so a file is read
// from its bytes into its lines, each line's own ending, and whether a mark leads it, and an edit's
// bytes are built from those: each line the edit didn't change keeps its ending, each new one takes
// the file's most common, and the mark stays. Text with no line changed gives back the same bytes.
//
// Only a file whose endings are mixed needs its lines matched to the edit's. The same comparison
// gives the changes between two versions, which the editor lists, and the pieces that a merge
// (merge.ts) merges. node-diff3 compares the lines between the first changed one and the last, whole
// when they hold at most MAX_PAIRS pairs of equal lines, so its answer is the longest match. Past
// that, which could take it seconds and hundreds of megabytes, the texts are cut into pieces at
// anchors, as a patience diff is: lines that each text holds once, in the same order in all, whose
// neighbours are alike too. An anchor stands unchanged in every text, so changes on either side of
// it never touch, cut there or not. A piece ends at the first anchor past PIECE_LINES lines, so that
// node-diff3 chooses among equal lines as it does on the whole text. Anchors that cost more lines
// than they are, such as a few lines moved across thousands of two kinds, are no guide, and the
// texts stay whole.
//
// Pieces that still hold more than MAX_PAIRS in all are too alike: there is no list, and no merge.
// An edit is saved all the same. The lines of a piece too alike are matched in order instead, in
// time that grows with their number alone, and so are those of a whole text that is cut, where that
// keeps more of them, as it may once a block has moved past repeated lines. Where that may have
// missed one whose ending isn't the most common, writeText says so. It touches no DOM, so the unit
// tier drives it.

import { diffIndices } from "node-diff3";

/** The most pairs of equal lines, one from each of two texts, that a comparison takes, all its
 * pieces together. */
export const MAX_PAIRS = 5_000_000;

const PIECE_LINES = 100;
const PIECE_PAIRS = PIECE_LINES ** 2;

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

/** The bytes of an edited file. */
export interface Written {
  bytes: Uint8Array<ArrayBuffer>;
  /** Whether a line the edit didn't change may have another ending than it had. */
  unsure: boolean;
}

/** `file` edited to `text`, a field's, whose every line ending is an LF. */
export function writeText(file: TextFile, text: string): Written {
  const common = commonEnding(file.endings);
  let written = common === "\n" ? text : text.replaceAll("\n", common);
  let unsure = false;
  if (new Set(file.endings).size > 1) {
    const lines = text.split("\n");
    const { matched, missed } = matchLines(file.lines, lines);
    const last = lines.length - 1;
    written = lines
      .map((line, i) => (i === last ? line : line + (file.endings[matched[i] ?? -1] ?? common)))
      .join("");
    unsure = missed.some((run) => linesIn(file.endings, run).some((ending) => ending !== common));
  }
  return { bytes: new TextEncoder().encode(file.mark ? MARK + written : written), unsure };
}

/** The lines of a text that an edit of it keeps. */
export interface Matched {
  /** The old line that each new one is, undefined for one that is new. */
  matched: readonly (number | undefined)[];
  /** The runs of old lines, matched in order alone, where a kept line may have been missed. */
  missed: readonly Run[];
}

/** The lines of `before` that `after` keeps, comparing at most `most` pairs of equal lines. */
export function matchLines(
  before: readonly string[],
  after: readonly string[],
  most = MAX_PAIRS,
): Matched {
  const matched = after.map((): number | undefined => undefined);
  const missed: Run[] = [];
  let [from, to, spent] = [0, 0, 0];
  const keep = (until: number) => {
    for (; to < until; from += 1, to += 1) matched[to] = from;
  };
  const pass = ({ old, edited }: Hunk) => {
    keep(edited.start);
    from = old.start + old.count;
    to = edited.start + edited.count;
  };
  const pieces = piecesOf([before, after], most);
  for (const piece of pieces) {
    const [a = [], b = []] = textsOf([before, after], piece);
    const hunk = hunkOf(piece);
    const pairs = pairsIn([a, b]);
    if (spent + pairs <= most) {
      spent += pairs;
      hunksIn(a, b, hunk).forEach(pass);
      continue;
    }
    pass(hunk);
    const inOrder = matchInOrder(a, b);
    inOrder.forEach((line, i) => {
      if (line !== undefined) matched[hunk.edited.start + i] = hunk.old.start + line;
    });
    if (countKept(inOrder) < countShared(a, b)) missed.push(hunk.old);
  }
  keep(after.length);
  if (pieces.length > 1) {
    const inOrder = matchInOrder(before, after);
    if (countKept(inOrder) > countKept(matched)) {
      return { matched: inOrder, missed: [{ start: 0, count: before.length }] };
    }
  }
  return { matched, missed };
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

/** The changes that make `before` into `after`, in order, none for equal lines; undefined when they
 * hold more than `most` pairs of equal lines to compare. */
export function diffLines(
  before: readonly string[],
  after: readonly string[],
  most = MAX_PAIRS,
): readonly Hunk[] | undefined {
  const lists = [before, after];
  const pieces = piecesOf(lists, most);
  if (pairsOf(lists, pieces) > most) return undefined;
  return pieces.flatMap((piece) => {
    const [a = [], b = []] = textsOf(lists, piece);
    return hunksIn(a, b, hunkOf(piece));
  });
}

/** The part of some texts that is compared at once: a run of lines of each, in the texts' order. */
export type Piece = readonly Run[];

/** The pieces of `lists` that hold every difference between them, in order: the lines outside them
 * are alike in all. There is one, from the first difference to the last, unless it holds more than
 * `most` pairs of equal lines and has anchors to be cut at. */
export function piecesOf(
  lists: readonly (readonly string[])[],
  most = MAX_PAIRS,
): readonly Piece[] {
  const whole = trim(
    lists,
    lists.map(({ length }) => ({ start: 0, count: length })),
  );
  if (whole.every(({ count }) => count === 0)) return [];
  if (pairsOf(lists, [whole]) <= most) return [whole];
  const anchors = anchorsOf(lists, whole);
  const pieces = cutAt(anchors, whole);
  if (misleads(lists, whole, pieces, anchors.length)) return [whole];
  return pieces.flatMap((piece) => {
    const differing = trim(lists, piece);
    if (differing.every(({ count }) => count === 0)) return [];
    return [pairsOf(lists, [piece]) > PIECE_PAIRS ? differing : piece];
  });
}

/** How many pairs of equal lines comparing `pieces` of `lists` takes: in each, the most that the
 * first text has with one of the others, the lines they begin with alike aside. */
export function pairsOf(lists: readonly (readonly string[])[], pieces: readonly Piece[]): number {
  return pieces.reduce((sum, piece) => sum + pairsIn(textsOf(lists, piece)), 0);
}

/** The lines of each of `lists` that `piece` holds. */
export function textsOf(
  lists: readonly (readonly string[])[],
  piece: Piece,
): readonly (readonly string[])[] {
  return lists.map((lines, k) => linesIn(lines, piece[k] ?? NONE));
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

const NONE: Run = { start: 0, count: 0 };

const linesIn = (lines: readonly string[], { start, count }: Run): readonly string[] =>
  lines.slice(start, start + count);

const hunkOf = ([old = NONE, edited = NONE]: Piece): Hunk => ({ old, edited });

function hunksIn(a: readonly string[], b: readonly string[], { old, edited }: Hunk): Hunk[] {
  return diffIndices(a, b).map(({ buffer1, buffer2 }) => ({
    old: { start: old.start + buffer1[0], count: buffer1[1] },
    edited: { start: edited.start + buffer2[0], count: buffer2[1] },
  }));
}

function trim(lists: readonly (readonly string[])[], piece: Piece): Piece {
  const { head, tail } = sharedEnds(...textsOf(lists, piece));
  return piece.map(({ start, count }) => ({ start: start + head, count: count - head - tail }));
}

function pairsIn([first = [], ...others]: readonly (readonly string[])[]): number {
  return Math.max(
    ...others.map((other) => {
      const { head } = sharedEnds(first, other);
      const counts = countsOf(first.slice(head));
      return other.slice(head).reduce((pairs, line) => pairs + (counts.get(line) ?? 0), 0);
    }),
  );
}

function countsOf(lines: readonly string[]): Map<string, number> {
  const counts = new Map<string, number>();
  for (const line of lines) counts.set(line, (counts.get(line) ?? 0) + 1);
  return counts;
}

function anchorsOf(lists: readonly (readonly string[])[], whole: Piece): (readonly number[])[] {
  const [first = new Map<string, number>(), ...others] = lists.map((lines, k) =>
    placesOfUnique(lines, whole[k] ?? NONE),
  );
  const common = [...first]
    .map(([line, at]) => [at, ...others.map((places) => places.get(line) ?? -1)])
    .filter((places) => !places.includes(-1) && [-1, 1].every((by) => isAlike(lists, places, by)));
  return others.reduce((anchors, _, k) => longestRising(anchors, k + 1), common);
}

function placesOfUnique(lines: readonly string[], { start, count }: Run): Map<string, number> {
  const places = new Map<string, number>();
  for (let at = start; at < start + count; at += 1) {
    const line = lines[at] ?? "";
    places.set(line, places.has(line) ? -1 : at);
  }
  return places;
}

function isAlike(
  lists: readonly (readonly string[])[],
  places: readonly number[],
  by: number,
): boolean {
  const beside = lists.map((lines, k) => lines[(places[k] ?? 0) + by]);
  return beside.every((line) => line === beside[0]);
}

function longestRising(anchors: readonly number[][], k: number): number[][] {
  const at = (i: number | undefined) => anchors[i ?? -1]?.[k] ?? -1;
  const ends: number[] = [];
  const behind = anchors.map((_, i) => {
    let [low, high] = [0, ends.length];
    while (low < high) {
      const middle = (low + high) >>> 1;
      if (at(ends[middle]) < at(i)) low = middle + 1;
      else high = middle;
    }
    ends[low] = i;
    return ends[low - 1];
  });
  const rising: number[][] = [];
  for (let i = ends.at(-1); i !== undefined; i = behind[i]) rising.push(anchors[i] ?? []);
  return rising.reverse();
}

function cutAt(anchors: readonly (readonly number[])[], whole: Piece): Piece[] {
  const pieces: Piece[] = [];
  let starts = whole.map(({ start }) => start);
  const upTo = (ends: readonly number[]) =>
    starts.map((start, k) => ({ start, count: (ends[k] ?? start) - start }));
  for (const anchor of anchors) {
    const piece = upTo(anchor);
    if (piece.every(({ count }) => count < PIECE_LINES)) continue;
    pieces.push(piece);
    starts = anchor.map((at) => at + 1);
  }
  return [...pieces, upTo(whole.map(({ start, count }) => start + count))];
}

function misleads(
  lists: readonly (readonly string[])[],
  whole: Piece,
  pieces: readonly Piece[],
  anchors: number,
): boolean {
  const [first = [], ...others] = textsOf(lists, whole);
  const cut = pieces.map((piece) => textsOf(lists, piece));
  return others.some((other, k) => {
    const shared = cut.reduce((sum, t) => sum + countShared(t[0] ?? [], t[k + 1] ?? []), 0);
    const kept = shared + pieces.length - 1;
    return countKept(matchInOrder(first, other)) - kept > anchors;
  });
}

function countShared(before: readonly string[], after: readonly string[]): number {
  const counts = countsOf(before);
  let shared = 0;
  for (const [line, count] of countsOf(after)) shared += Math.min(count, counts.get(line) ?? 0);
  return shared;
}

const countKept = (matched: readonly (number | undefined)[]): number =>
  matched.filter((line) => line !== undefined).length;

function matchInOrder(before: readonly string[], after: readonly string[]): (number | undefined)[] {
  const matched = after.map((): number | undefined => undefined);
  const [nextOld, nextNew] = [searchOf(before), searchOf(after)];
  let [from, to] = [0, 0];
  while (from < before.length && to < after.length) {
    const [old, edited] = [before[from] ?? "", after[to] ?? ""];
    if (old === edited) {
      matched[to] = from;
      from += 1;
      to += 1;
      continue;
    }
    const [oldAt, newAt] = [nextOld(edited, from), nextNew(old, to)];
    if (oldAt === undefined || newAt === undefined) {
      if (oldAt === undefined) to += 1;
      if (newAt === undefined) from += 1;
    } else if (oldAt - from <= newAt - to) from = oldAt;
    else to = newAt;
  }
  return matched;
}

function searchOf(lines: readonly string[]): (line: string, from: number) => number | undefined {
  const places = new Map<string, { at: number[]; next: number }>();
  lines.forEach((line, i) => {
    const held = places.get(line);
    if (held) held.at.push(i);
    else places.set(line, { at: [i], next: 0 });
  });
  return (line, from) => {
    const held = places.get(line);
    if (!held) return undefined;
    while ((held.at[held.next] ?? from) < from) held.next += 1;
    return held.at[held.next];
  };
}

function commonEnding(endings: readonly string[]): string {
  const counts = new Map<string, number>();
  for (const ending of endings) counts.set(ending, (counts.get(ending) ?? 0) + 1);
  return [...counts].reduce((most, next) => (next[1] > most[1] ? next : most), ["\n", 0])[0];
}
