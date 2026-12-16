// A person's copy of an older version of an artifact as a new one: whether a version is one to copy
// or to edit, and, while the copy's name is being given, the name suggested, and whether the copy can
// be made yet. A copy is kept only while its name row is
// open. It touches no DOM, so the unit tier drives it.

import type { Problem } from "@standards-lab/web-app-sdk/api.js";

import { UNDONE, refusalText } from "./drafts.ts";
import { SAVE_BUSY, SAVE_NAME, SAVE_NAME_TAKEN } from "./services/api.ts";
import type { Artifact, SessionState } from "./services/api.ts";

/** A copy that isn't made yet. */
export interface Copy {
  readonly session: string;
  /** The version it copies. */
  readonly from: Artifact;
  /** The new artifact's name, as the field holds it. */
  name: string;
  /** Whether it is being made. */
  saving: boolean;
  /** Why it wasn't made when last asked; undefined once another begins. */
  refusal?: Problem;
}

/** The largest version the service copies, in bytes: 32 MiB. */
export const COPY_LIMIT = 33_554_432;

/** What a person may do with a version: edit it in place, or copy it as a new artifact. */
export type Action = "edit" | "copy";

/** What a person may do with the version at `url` of an artifact whose versions on the current
 * branch are `versions`, the newest first: edit the newest, once its text is `readable`, and copy an
 * older one up to COPY_LIMIT. Undefined for neither, as for a version the branch lacks. */
export function actionOn(
  versions: readonly Pick<Artifact, "url" | "size">[],
  url: string | undefined,
  readable: boolean,
): Action | undefined {
  const at = versions.findIndex((version) => version.url === url);
  if (at === 0) return readable ? "edit" : undefined;
  return (versions[at]?.size ?? Infinity) <= COPY_LIMIT ? "copy" : undefined;
}

/** The longest name an artifact has, in bytes of UTF-8. */
export const NAME_LIMIT = 255;

/** What the status line says while the name is empty. */
export const NAMELESS = "Type a name for the copy.";

/** What the status line says while the copy is being made. */
export const CREATING = "Creating…";

/** A suggested name, and the part of it ahead of its suffix, the part a person would change. */
export interface Suggestion {
  name: string;
  stem: string;
}

const bytesOf = (text: string): number => new TextEncoder().encode(text).length;

/** The name suggested for a copy of `version` of the artifact `name` on a branch whose artifacts
 * have the names `taken`: the version goes ahead of the first dot, as "-v1" for version 1, so a deck's
 * name keeps its whole suffix. Dots that start a name are part of its stem, and a name with no other
 * dot takes the version at its end. While the name is taken, a number from 2 follows the version. A
 * name past NAME_LIMIT loses the end of its stem, and where its suffix leaves the stem no room, as
 * much of the suffix's start as it must, up to a later dot. */
export function suggestedName(
  { name, version }: Pick<Artifact, "name" | "version">,
  taken: readonly string[],
): Suggestion {
  for (let n = 1; ; n += 1) {
    const made = marked(name, n === 1 ? `-v${version}` : `-v${version}-${n}`);
    if (!taken.includes(made.name)) return made;
  }
}

function marked(name: string, mark: string): Suggestion {
  const leading = /^\.*/.exec(name)?.[0].length ?? 0;
  const dots = [...name.matchAll(/\./g)].map(({ index }) => index).filter((at) => at >= leading);
  for (const dot of [...dots, name.length]) {
    const suffix = name.slice(dot);
    const kept = cut(name.slice(0, dot), NAME_LIMIT - bytesOf(mark + suffix));
    if (kept !== "") return { name: kept + mark + suffix, stem: kept + mark };
  }
  return { name: mark, stem: mark };
}

function cut(text: string, room: number): string {
  let kept = "";
  let left = room;
  for (const { segment } of new Intl.Segmenter().segment(text)) {
    left -= bytesOf(segment);
    if (left < 0) break;
    kept += segment;
  }
  return kept;
}

/** The name `copy` is made with: the field's, without the spaces around it. */
export const nameOf = ({ name }: Copy): string => name.trim();

/** Gives `copy` the name `name`, dropping a refusal of the name it had. */
export function renameCopy(copy: Copy, name: string): void {
  copy.name = name;
  const refused = copy.refusal?.type;
  if (refused === SAVE_NAME || refused === SAVE_NAME_TAKEN) copy.refusal = undefined;
}

/** Drops `copy`'s refusal for an answer that wasn't done, once the page sees that answer, whose end
 * allows the copy. */
export function settleCopy(copy: Copy): void {
  if (copy.refusal?.type === SAVE_BUSY) copy.refusal = undefined;
}

/** Whether `copy` can be made in a session whose answer stands at `state`, and what the status line
 * says of it, empty when there is nothing to say. */
export function copyStatus(
  copy: Copy,
  state: SessionState | undefined,
): { creates: boolean; text: string } {
  if (copy.saving) return { creates: false, text: CREATING };
  const undone = state && UNDONE[state];
  if (undone) return { creates: false, text: undone };
  if (nameOf(copy) === "") return { creates: false, text: NAMELESS };
  return { creates: true, text: copy.refusal ? refusalText(copy.refusal, "copy") : "" };
}
