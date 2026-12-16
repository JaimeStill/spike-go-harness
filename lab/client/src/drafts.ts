// A person's edits of artifacts that aren't saved, kept in the page until each is saved or
// discarded: closing the viewer or opening another session drops none, and a reload drops all. A
// session has at most one draft of an artifact's name. A draft keeps the version its edit began
// from and that version's text beside the person's, which a save needs to rebuild the file's line
// endings (lines.ts), and a merge with a newer version needs whole. It also keeps whether a save of
// it is under way, and why the last one failed, so both show when the artifact is opened again. It
// touches no DOM, so the unit tier drives it.

import type { Problem } from "@standards-lab/web-app-sdk/api.js";

import type { TextFile } from "./lines.ts";
import { SAVE_BUSY } from "./services/api.ts";
import type { Artifact, SessionState } from "./services/api.ts";

/** An edit of an artifact that isn't saved. */
export interface Draft {
  readonly session: string;
  /** The version the edit began from, which a save names. */
  readonly from: Artifact;
  /** That version's text. */
  readonly original: TextFile;
  /** The person's text, as the field holds it. */
  text: string;
  /** Whether a save of it is under way. */
  saving: boolean;
  /** Why its last save failed; undefined once another begins. */
  refusal?: Problem;
}

/** What the status line says while nothing has changed. */
export const UNCHANGED = "Nothing has changed yet.";

/** What the status line says while a save is under way. */
export const SAVING = "Saving…";

/** What the status line says last of a text that can't be saved yet, or wasn't. */
export const KEPT = "Your text is kept.";

const UNDONE: Partial<Record<SessionState, string>> = {
  running: "Waiting for the answer to end.",
  waiting: "Waiting on your decisions.",
  unfinished: "Continue the unfinished answer first.",
};

/** Whether `draft`'s text differs from the version's it began from. */
export const isChanged = (draft: Draft): boolean => draft.text !== draft.original.text;

/** Why a save failed, in words: the service's reason, or, for a failure that gives none and may
 * come after the version was stored, what failed. */
export function refusalText({ status, title, detail }: Problem): string {
  if (status === 0 || detail === undefined) return `${title}. The save may not have gone through.`;
  return /[.!?]$/.test(detail) ? detail : `${detail}.`;
}

/** Whether `draft` can be saved in a session whose answer stands at `state`, and what the status
 * line says of it, empty when there is nothing to say. */
export function draftStatus(
  draft: Draft,
  state: SessionState | undefined,
): { saves: boolean; text: string } {
  const undone = state && UNDONE[state];
  if (draft.saving) return { saves: false, text: SAVING };
  if (undone) return { saves: false, text: `${undone} ${KEPT}` };
  if (!isChanged(draft)) return { saves: false, text: UNCHANGED };
  return { saves: true, text: draft.refusal ? `${refusalText(draft.refusal)} ${KEPT}` : "" };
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
