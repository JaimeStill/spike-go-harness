// A person's edits of artifacts that aren't saved, kept in the page until each is saved or
// discarded: closing the viewer or opening another session drops none, and a reload drops all. A
// session has at most one draft of an artifact's name. A draft keeps the version its edit began
// from and that version's text beside the person's, which a save needs to rebuild the file's line
// endings (lines.ts), and a merge with a newer version (merge.ts) needs whole. Merged, it begins
// from the version merged, and keeps what it was before, its earlier merges included, until the
// merge is undone or the draft goes. It also keeps whether a save of it is under way, and why the
// last one failed, so both show when the artifact is opened again. It touches no DOM, so the unit
// tier drives it.
//
// A draft stands against its session's current branch: the branch's newest version of its name may
// be another than the one it began from, newer than it or, after a move of the branch, no
// successor of it, which the status line says as it is; or the branch may have no such name, when
// nothing can be saved there.

import type { Problem } from "@standards-lab/web-app-sdk/api.js";

import type { TextFile } from "./lines.ts";
import { conflictsLeft } from "./merge.ts";
import type { Markers, MergedText } from "./merge.ts";
import { SAVE_BUSY, SAVE_STALE } from "./services/api.ts";
import type { Artifact, SessionState, Versions } from "./services/api.ts";

/** An edit of an artifact that isn't saved. */
export interface Draft {
  readonly session: string;
  /** The version the edit began from, or was last merged with, which a save names. */
  from: Artifact;
  /** That version's text. */
  original: TextFile;
  /** The person's text, as the field holds it. */
  text: string;
  /** Whether a save of it is under way. */
  saving: boolean;
  /** Why its last save failed; undefined once another begins. */
  refusal?: Problem;
  /** Its last merge that isn't undone. */
  merge?: Merge;
  /** Why its text wasn't merged when last asked; undefined once the text changes. */
  unmerged?: string;
}

/** A merge of a draft with a newer version. */
export interface Merge {
  /** The draft as it was. */
  readonly before: Pick<Draft, "from" | "original" | "text" | "merge">;
  /** The merged text, before the person changes it. */
  readonly text: string;
  /** The markers of its conflicts, undefined for none. */
  readonly markers?: Markers;
}

/** The current branch's newest version of a draft's name, when the draft didn't begin from it. */
export interface Newer {
  version: Artifact;
  /** Whether it came after the version the draft began from. */
  follows: boolean;
  /** Its text, undefined until it is read. */
  file?: TextFile;
  /** Why its text can't be had, a clause whose subject is the version. */
  fault?: string;
}

/** How a draft stands against the current branch. */
export interface Standing {
  /** Whether the branch has no artifact of its name. */
  lacks: boolean;
  newer?: Newer;
}

/** What the status line says while nothing has changed. */
export const UNCHANGED = "Nothing has changed yet.";

/** What the status line says while a save is under way. */
export const SAVING = "Saving…";

/** What the status line says last of a text that can't be saved yet, or wasn't. */
export const KEPT = "Your text is kept.";

/** What the status line says of a draft whose name the current branch lacks. */
export const LACKS = "The current branch doesn't have this file.";

/** What the status line asks before it undoes a merge whose text the person has since changed. */
export const UNDO_ASKS =
  "Undo merge also drops what you changed since the merge. Press it again to undo.";

/** Why nothing can be saved in a session whose answer isn't done, by its state. */
export const UNDONE: Partial<Record<SessionState, string>> = {
  running: "Waiting for the answer to end.",
  waiting: "Waiting on your decisions.",
  unfinished: "Continue the unfinished answer first.",
};

/** Whether `draft`'s text differs from the version's it began from. */
export const isChanged = (draft: Draft): boolean => draft.text !== draft.original.text;

/** Why `what`, a save or a copy, failed, in words: the service's reason, or, for a failure that
 * gives none and may come after the version was stored, what failed. */
export function refusalText(
  { status, title, detail }: Problem,
  what: "save" | "copy" = "save",
): string {
  if (status === 0 || detail === undefined) {
    return `${title}. The ${what} may not have gone through.`;
  }
  return /[.!?]$/.test(detail) ? detail : `${detail}.`;
}

/** How `draft` stands against the artifacts `lists` of its session's current branch; the newer
 * version's text isn't read yet. */
export function standingOf({ from }: Draft, lists: readonly Versions[]): Standing {
  const versions = lists.find(({ name }) => name === from.name)?.versions ?? [];
  const [version] = versions;
  if (!version) return { lacks: true };
  if (version.url === from.url) return { lacks: false };
  return { lacks: false, newer: { version, follows: versions.some((v) => v.url === from.url) } };
}

/** What the status line says of a newer version than `draft`'s. */
export function newerText({ from }: Draft, { version: { version }, follows }: Newer): string {
  if (follows) return `Version ${version} is newer.`;
  return version === from.version
    ? `The current branch has another version ${version}.`
    : `The current branch's newest is version ${version}.`;
}

/** Whether marker lines of `draft`'s last merge are left in its text. */
export const hasConflicts = (draft: Draft): boolean => leftText(draft) !== "";

/** Whether `draft` can be saved in a session whose answer stands at `state`, over the newer version
 * when `standing` has one, and what the status line says of it, empty when there is nothing to
 * say. */
export function draftStatus(
  draft: Draft,
  state: SessionState | undefined,
  { lacks, newer }: Standing = { lacks: false },
): { saves: boolean; text: string } {
  if (draft.saving) return { saves: false, text: SAVING };
  const undone = state && UNDONE[state];
  const left = leftText(draft);
  const changed = isChanged(draft);
  const saves = !lacks && !undone && left === "" && changed;
  const said = [left];
  if (lacks) said.push(LACKS);
  if (newer) said.push(newerText(draft, newer));
  const barred = newer?.fault ? `It ${newer.fault}, so Merge is off.` : draft.unmerged;
  if (newer && barred) said.push(barred, saves ? "Save as newest still works." : "");
  if (undone) said.push(undone, KEPT);
  else if (lacks) said.push(KEPT);
  else if (!changed) said.push(draft.merge ? sameText(draft) : UNCHANGED);
  else if (draft.refusal) {
    const stale = newer && draft.refusal.type === SAVE_STALE;
    said.push(stale ? "Your edit wasn't saved." : refusalText(draft.refusal), KEPT);
  } else if (draft.merge && left === "" && !newer) {
    said.push(`Version ${draft.from.version} is merged in. Nothing is saved yet.`);
  }
  return { saves, text: said.filter((part) => part !== "").join(" ") };
}

const sameText = ({ from }: Draft): string => `Your text is the same as version ${from.version}.`;

function leftText({ text, merge }: Draft): string {
  if (!merge?.markers) return "";
  const { conflicts, strays } = conflictsLeft(text, merge.markers);
  const whole = conflicts === 1 ? "1 conflict is left" : `${conflicts} conflicts are left`;
  const [first] = strays;
  if (first === undefined) return conflicts === 0 ? "" : `${whole}.`;
  const also = conflicts === 0 ? "" : `${whole}. `;
  return strays.length === 1
    ? `${also}A marker line is left: ${first}.`
    : `${also}${strays.length} marker lines are left, the first: ${first}.`;
}

/** Puts `merged`, `draft`'s text merged with the version `from`, whose text is `original`, in the
 * draft, which then begins from that version. */
export function applyMerge(
  draft: Draft,
  from: Artifact,
  original: TextFile,
  merged: MergedText,
): void {
  const before = {
    from: draft.from,
    original: draft.original,
    text: draft.text,
    merge: draft.merge,
  };
  draft.from = from;
  draft.original = original;
  draft.text = merged.text;
  draft.merge = { before, ...merged };
  draft.refusal = undefined;
  draft.unmerged = undefined;
}

/** Puts `draft` back as it was before its last merge, what the person changed since gone. */
export function undoMerge(draft: Draft): void {
  if (!draft.merge) return;
  Object.assign(draft, draft.merge.before, { refusal: undefined, unmerged: undefined });
}

/** The page's drafts. */
export class Drafts {
  readonly #drafts = new Map<string, Draft>();

  /** Whether any draft's text has changed. */
  get changed(): boolean {
    return [...this.#drafts.values()].some(isChanged);
  }

  /** The draft of the artifact `name` in `session`, undefined for none. */
  of(session: string, name: string): Draft | undefined {
    return this.#drafts.get(keyOf(session, name));
  }

  /** A new draft in `session` of the version `from`, whose text is `original`, in place of any of
   * its name. */
  begin(session: string, from: Artifact, original: TextFile): Draft {
    const draft: Draft = { session, from, original, text: original.text, saving: false };
    this.#drafts.set(keyOf(session, from.name), draft);
    return draft;
  }

  /** Drops `draft`, saved or discarded. */
  drop({ session, from }: Draft): void {
    this.#drafts.delete(keyOf(session, from.name));
  }

  /** Drops the drafts of `session`, which was deleted. */
  forget(session: string): void {
    for (const draft of this.#drafts.values()) if (draft.session === session) this.drop(draft);
  }

  /** Drops the refusal for an answer that wasn't done from each of `session`'s drafts, once the page
   * sees that answer, whose end allows the save. */
  settle(session: string): void {
    for (const draft of this.#drafts.values()) {
      if (draft.session === session && draft.refusal?.type === SAVE_BUSY) draft.refusal = undefined;
    }
  }
}

const keyOf = (session: string, name: string): string => JSON.stringify([session, name]);
