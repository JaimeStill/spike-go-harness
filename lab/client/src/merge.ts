// The three-way merge, by line, of a person's text with a newer version of the file their edit
// began from: what either changed of the original is in the merged text, and a change both made
// alike is there once. Where they changed the same lines, or lines that touch, differently, it is a
// conflict: both sides stand there, under labelled marker lines, less the lines at its ends that
// both have alike. node-diff3 finds the parts; the text is built here, since its own leaves the
// middle marker a bare =======, which Markdown reads as a heading's underline.
//
// The markers are told from lines the file already holds, such as a Git tutorial's: their runs of
// <, =, and > are 7 long, as Git's are, and longer when either text has a line that a marker of 7
// could be taken for. So conflictsLeft finds this merge's own alone, whole or with their labels cut
// short, wherever the person has moved them.
//
// The texts are merged whole where they can be, and otherwise in the pieces that lines.ts cuts at
// lines unchanged in all three, which no conflict reaches across. The merge refuses a text past
// MAX_LINES, and texts whose pieces are too alike, past MAX_PAIRS, which could freeze the page. It
// touches no DOM, so the unit tier drives it.

import { diff3Merge } from "node-diff3";

import { MAX_PAIRS, pairsOf, piecesOf, sharedEnds, textsOf } from "./lines.ts";

/** The most lines a merge takes, in each of its three texts. */
export const MAX_LINES = 40_000;

/** Why a text past MAX_LINES isn't merged. */
export const TOO_LONG = `Merge can't take over ${MAX_LINES.toLocaleString("en-US")} lines.`;

/** Why a text past MAX_PAIRS isn't merged. */
export const TOO_ALIKE = "Merge can't take this many repeated lines.";

/** The marker lines of one merge's conflicts, each the same in every conflict. */
export interface Markers {
  /** Ahead of the person's lines. */
  yours: string;
  /** Between the person's lines and the newer version's. */
  between: string;
  /** After the newer version's lines. */
  newer: string;
}

/** A merged text, and the markers of its conflicts, undefined for none. */
export interface MergedText {
  text: string;
  markers?: Markers;
}

/** Why a text isn't merged, in words. */
export interface Unmerged {
  refused: string;
}

/** What is left of a merge's conflicts in a text. */
export interface Left {
  /** The conflicts whose three marker lines all stand, in order. */
  conflicts: number;
  /** The marker lines of the others. */
  strays: readonly string[];
}

/** Merges `yours`, the person's lines, with `newer`, those of version `version`, both made from
 * `original`, comparing at most `most` pairs of equal lines. */
export function mergeLines(
  original: readonly string[],
  yours: readonly string[],
  newer: readonly string[],
  version: number,
  most = MAX_PAIRS,
): MergedText | Unmerged {
  const all = [original, yours, newer];
  if (all.some((lines) => countOf(lines) > MAX_LINES)) return { refused: TOO_LONG };
  const pieces = piecesOf(all, most);
  if (pairsOf(all, pieces) > most) return { refused: TOO_ALIKE };

  const markers = markersFor([...yours, ...newer], version);
  let conflicts = false;
  const mergePiece = ([o = [], a = [], b = []]: readonly (readonly string[])[]) =>
    diff3Merge<string>(a, o, b).flatMap(({ ok, conflict }) => {
      if (ok) return ok;
      conflicts = true;
      const ends = sharedEnds(conflict.a, conflict.b);
      const inner = (lines: readonly string[]) => lines.slice(ends.head, lines.length - ends.tail);
      return [
        ...conflict.a.slice(0, ends.head),
        markers.yours,
        ...inner(conflict.a),
        markers.between,
        ...inner(conflict.b),
        markers.newer,
        ...conflict.a.slice(conflict.a.length - ends.tail),
      ];
    });
  let at = 0;
  const merged = pieces.flatMap((piece) => {
    const { start, count } = piece[0] ?? { start: at, count: 0 };
    const alike = original.slice(at, start);
    at = start + count;
    return [...alike, ...mergePiece(textsOf(all, piece))];
  });
  const lines = [...merged, ...original.slice(at)];
  return { text: lines.join("\n"), markers: conflicts ? markers : undefined };
}

/** What is left in `text` of the conflicts that `markers` mark. */
export function conflictsLeft(text: string, markers: Markers): Left {
  const lines = [markers.yours, markers.between, markers.newer];
  const found = lines
    .flatMap((line, rank) => placesOf(text, stemOf(line)).map((at) => ({ at, rank })))
    .sort((one, other) => one.at - other.at);
  const groups: number[][] = [];
  for (const { rank } of found) {
    const group = groups.at(-1);
    if (group && rank > (group.at(-1) ?? 0)) group.push(rank);
    else groups.push([rank]);
  }
  const whole = groups.filter(({ length }) => length === lines.length);
  const strays = groups.filter(({ length }) => length < lines.length).flat();
  return { conflicts: whole.length, strays: strays.map((rank) => lines[rank] ?? "") };
}

function countOf(lines: readonly string[]): number {
  return lines.at(-1) === "" ? lines.length - 1 : lines.length;
}

const MARKER = /^(?:<+|=+|>+) \w+/;

const stemOf = (marker: string): string => MARKER.exec(marker)?.[0] ?? marker;

function markersFor(lines: readonly string[], version: number): Markers {
  for (let size = 7; ; size += 1) {
    const markers = {
      yours: `${"<".repeat(size)} Your text`,
      between: `${"=".repeat(size)} Your text above, version ${version} below`,
      newer: `${">".repeat(size)} Version ${version}`,
    };
    const stems = Object.values(markers).map(stemOf);
    if (!lines.some((line) => stems.some((stem) => line.includes(stem)))) return markers;
  }
}

function placesOf(text: string, part: string): number[] {
  const places: number[] = [];
  for (let at = text.indexOf(part); at >= 0; at = text.indexOf(part, at + part.length)) {
    places.push(at);
  }
  return places;
}
