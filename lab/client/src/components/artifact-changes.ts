// What a newer version of an artifact changed, as a read-only list: each run of lines it took away,
// in del elements, each with a minus and its number in the old version, then the lines it put in
// their place, in ins elements, each with a plus and its number in the new one, with no unchanged
// line between the runs. Where there is no line to list, or too many, a note says so in its place.
// It is content for the region that scrolls it (artifact-editor.ts), in light DOM, so the page's
// sheet styles it.

import { diffLines } from "../lines.ts";
import type { Run, TextFile } from "../lines.ts";
import { make } from "./dom.ts";

/** The most changed lines that are listed, taken away and put in. */
export const MAX_CHANGED = 10_000;

/** What version `version`, whose text is `after`, changed of `before`. */
export function changeList(before: TextFile, after: TextFile, version: number): HTMLElement {
  const hunks = diffLines(before.lines, after.lines);
  const lines = hunks?.reduce((sum, { old, edited }) => sum + old.count + edited.count, 0);
  if (!hunks || lines === undefined || lines > MAX_CHANGED) {
    return changeNote(`Version ${version} changes too much to list here.`);
  }
  if (lines === 0) {
    const same =
      before.mark === after.mark && before.endings.every((end, i) => end === after.endings[i]);
    return changeNote(
      same
        ? `Version ${version} changes nothing.`
        : `Version ${version} changes only how its lines end, or its byte order mark.`,
    );
  }
  const list = make("div", "artifact-change-list");
  const digits = String(Math.max(before.lines.length, after.lines.length)).length;
  list.style.setProperty("--change-digits", String(digits));
  for (const { old, edited } of hunks) {
    const change = make("div", "artifact-change");
    change.append(
      ...linesOf("del", "-", before.lines, old),
      ...linesOf("ins", "+", after.lines, edited),
    );
    list.append(change);
  }
  return list;
}

/** A note in the list's place. */
export function changeNote(text: string): HTMLElement {
  const note = make("p", "artifact-change-note");
  note.textContent = text;
  return note;
}

function linesOf(
  tag: "del" | "ins",
  sign: string,
  lines: readonly string[],
  { start, count }: Run,
): HTMLElement[] {
  return lines.slice(start, start + count).map((line, i) => {
    const number = make("span", "artifact-change-number");
    number.textContent = `${sign}${start + i + 1}`;
    const text = make("span", "artifact-change-text");
    text.textContent = line;
    const row = make(tag, "artifact-change-line");
    row.append(number, text);
    return row;
  });
}
