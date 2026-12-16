// The artifact viewer's editor: `draft`, a person's edit of an artifact (drafts.ts), in the
// browser's plain field, under a row of the version it began from, Discard, and Save, and a status
// line. It is a dialog's body, whose field alone scrolls, so the dialog is as tall as it may be
// and nothing moves as a person types. The field takes every key but Escape, the dialog's; its
// long lines wrap unless Code lines in Settings is Scroll. Each change goes to the draft at once.
//
// Save is disabled while nothing has changed, until the session's answer, whose state is `answer`,
// is done, while the current branch lacks the file, while a merge's conflicts are left, and while
// a save is under way, when Discard is too and the field is read-only. The status line says which,
// and that the text is kept, or why the last save failed. Its room is kept while it is empty, for
// the longest of the first; a longer reason takes its room from the field, and one past a third of
// the window's height scrolls. Save and Discard send `save` and `discard`. A press of Save moves
// the focus to the field, as does a button's being disabled or hidden while it has the focus.
//
// While `standing` has a newer version, the status line says so, Save reads Save as newest, and
// Merge stands beside the line, disabled until the version is read, when it can't be, and while an
// earlier merge's conflicts are left. A switch, a pair of radios as the viewer's own is, then
// changes the field for a read-only list of what the version changed (artifact-changes.ts), made
// as it is first shown, and back, the field keeping its text, its caret, its scroll, and the
// browser's undo. After a merge the switch stays, for what the version merged changed, and Undo
// merge stands at the end of the status line's row. Merge sends `merge`, and so does Undo merge
// `undo`: at once while the merged text is as it was, and otherwise on a second press, the status
// line first saying what goes with it. Discard keeps its place as a newer version arrives, and a
// field that is scrolled keeps its lines where they were drawn as the rows above it grow. It
// renders into light DOM, so the page's sheet styles it.

import { UNDO_ASKS, draftStatus, hasConflicts } from "../drafts.ts";
import type { Draft, Standing } from "../drafts.ts";
import type { TextFile } from "../lines.ts";
import type { SessionState } from "../services/api.ts";
import { changeList, changeNote } from "./artifact-changes.ts";
import { make } from "./dom.ts";

/** The tag the element defines. */
export const artifactEditorTag = "lab-artifact-editor";

interface Compared {
  version: number;
  before: TextFile;
  after?: TextFile;
  fault?: string;
}

class ArtifactEditor extends HTMLElement {
  readonly #row = make("div", "artifact-editing");
  readonly #from = make("span", "artifact-editing-from text-nowrap");
  readonly #discard = button("artifact-discard", "Discard");
  readonly #save = make("button", "artifact-save");
  readonly #saveLabel = make("span", "");
  readonly #newestLabel = make("span", "");
  readonly #status = make("p", "artifact-status status-line");
  readonly #merge = button("artifact-merge", "Merge");
  readonly #undo = button("artifact-undo-merge", "Undo merge");
  readonly #views = make("div", "artifact-views");
  readonly #textView = radio();
  readonly #changesView = radio();
  readonly #changesLabel = document.createTextNode("");
  readonly #field = make("textarea", "artifact-field scroll-frame code-lines");
  readonly #changes = make("div", "artifact-changes scroll-frame code-lines");
  #draft: Draft | undefined;
  #answer: SessionState | undefined;
  #standing: Standing = { lacks: false };
  #listed: Compared | undefined;
  #asking = false;

  constructor() {
    super();
    this.#save.type = "button";
    this.#saveLabel.textContent = "Save";
    this.#newestLabel.textContent = "Save as newest";
    const labels = make("span", "alternatives");
    labels.append(this.#saveLabel, this.#newestLabel);
    this.#save.append(labels);
    this.#status.setAttribute("role", "status");
    this.#views.setAttribute("role", "radiogroup");
    this.#views.setAttribute("aria-label", "View");
    this.#textView.checked = true;
    this.#changes.tabIndex = 0;
    this.#changes.setAttribute("role", "region");
    this.#field.autofocus = true;
    this.#field.spellcheck = false;
    this.#field.autocapitalize = "off";
    this.#field.autocomplete = "off";
    this.#field.addEventListener("input", () => {
      if (!this.#draft) return;
      this.#draft.text = this.#field.value;
      this.#draft.unmerged = undefined;
      this.#asking = false;
      this.refresh();
    });
    this.#save.addEventListener("click", () => {
      this.focusField();
      this.dispatchEvent(new CustomEvent("save"));
    });
    this.#discard.addEventListener("click", () => this.dispatchEvent(new CustomEvent("discard")));
    this.#merge.addEventListener("click", () => this.dispatchEvent(new CustomEvent("merge")));
    this.#undo.addEventListener("click", ({ detail }) => this.#pressUndo(detail));
    this.#undo.addEventListener("blur", () => {
      if (!this.#asking) return;
      this.#asking = false;
      this.refresh();
    });
    this.#views.addEventListener("change", () => this.refresh());
  }

  connectedCallback(): void {
    if (this.hasChildNodes()) return;
    const line = make("div", "artifact-standing");
    line.append(this.#status, this.#merge, this.#undo);
    this.#row.append(this.#from, this.#discard, this.#save, line);
    this.#views.append(
      labelled(this.#textView, "Your text"),
      labelled(this.#changesView, this.#changesLabel),
    );
    this.append(this.#row, this.#views, this.#field, this.#changes);
  }

  /** The draft being edited, shown as its text. A draft shown again keeps the caret's place. */
  set draft(draft: Draft) {
    this.#draft = draft;
    this.#asking = false;
    this.#textView.checked = true;
    this.#field.setAttribute("aria-label", `Text of ${draft.from.name}`);
    if (this.#field.value !== draft.text) {
      this.#field.value = draft.text;
      this.#field.setSelectionRange(0, 0);
    }
    this.refresh();
  }

  /** Where the session's answer stands. */
  set answer(answer: SessionState | undefined) {
    if (answer === this.#answer) return;
    this.#answer = answer;
    this.refresh();
  }

  /** How the draft stands against the session's current branch. */
  set standing(standing: Standing) {
    this.#standing = standing;
    this.refresh();
  }

  /** Shows what has changed of the draft, as after a save of it. */
  refresh(): void {
    const draft = this.#draft;
    if (!draft) return;
    const top = this.#field.hidden ? undefined : this.#fieldTop;
    const focused = document.activeElement;
    const { newer } = this.#standing;
    const { saves, text } = draftStatus(draft, this.#answer, this.#standing);
    const said = this.#asking ? UNDO_ASKS : text;
    this.#from.textContent = `Editing version ${draft.from.version}`;
    this.#row.classList.toggle("artifact-outdated", !!newer);
    this.#saveLabel.ariaHidden = String(!!newer);
    this.#newestLabel.ariaHidden = String(!newer);
    this.#save.disabled = !saves;
    this.#discard.disabled = draft.saving;
    this.#merge.hidden = !newer;
    this.#merge.disabled = draft.saving || !newer?.file || hasConflicts(draft);
    this.#undo.hidden = !draft.merge;
    this.#undo.disabled = draft.saving;
    this.#field.readOnly = draft.saving;
    if (this.#status.textContent !== said) this.#status.textContent = said;
    this.#showView(this.#compared(draft));
    if (top !== undefined && !this.#field.hidden && this.#field.scrollTop > 0) {
      this.#field.scrollTop += this.#fieldTop - top;
    }
    if (focused && this.contains(focused) && !canFocus(focused)) this.focusField();
  }

  /** Moves the focus to the field, or to the switch while the list is in the field's place. */
  focusField(): void {
    if (this.#field.hidden) this.#changesView.focus();
    else this.#field.focus();
  }

  /** Moves the focus and the caret to the first place in the field that holds `text`, scrolled
   * into view, or to its start when there is none or `text` is undefined. */
  reveal(text?: string): void {
    const at = text === undefined ? 0 : Math.max(0, this.#field.value.indexOf(text));
    this.#field.blur();
    this.#field.setSelectionRange(at, at);
    this.#field.focus();
  }

  get #fieldTop(): number {
    return this.#field.getBoundingClientRect().top;
  }

  #pressUndo(presses: number): void {
    const { merge, text } = this.#draft ?? {};
    if (!merge || (this.#asking && presses > 1)) return;
    if (this.#asking || text === merge.text) {
      this.dispatchEvent(new CustomEvent("undo"));
      return;
    }
    this.#asking = true;
    this.refresh();
  }

  #compared({ original, from, merge }: Draft): Compared | undefined {
    const { newer } = this.#standing;
    if (newer) {
      const { version, file, fault } = newer;
      return { version: version.version, before: original, after: file, fault };
    }
    return merge && { version: from.version, before: merge.before.original, after: original };
  }

  #showView(compared: Compared | undefined): void {
    this.#views.hidden = !compared;
    if (!compared) this.#textView.checked = true;
    const label = compared ? `Changes in version ${compared.version}` : "";
    if (this.#changesLabel.data !== label) this.#changesLabel.data = label;
    this.#changes.setAttribute("aria-label", label);
    const listing = this.#changesView.checked;
    this.#field.hidden = listing;
    this.#changes.hidden = !listing;
    if (!compared) {
      this.#listed = undefined;
      this.#changes.replaceChildren();
    } else if (listing && !isSame(compared, this.#listed)) {
      this.#listed = compared;
      this.#changes.replaceChildren(listOf(compared));
      this.#changes.scrollTo(0, 0);
    }
  }
}

function listOf({ version, before, after, fault }: Compared): HTMLElement {
  if (after) return changeList(before, after, version);
  return changeNote(
    fault
      ? `Version ${version} ${fault}, so its changes can't be shown.`
      : `Reading version ${version}…`,
  );
}

const isSame = (one: Compared, other: Compared | undefined): boolean =>
  one.version === other?.version &&
  one.before === other.before &&
  one.after === other.after &&
  one.fault === other.fault;

const canFocus = (element: Element): boolean =>
  element.checkVisibility() && !element.matches(":disabled");

function button(className: string, text: string): HTMLButtonElement {
  const made = make("button", className);
  made.type = "button";
  made.textContent = text;
  return made;
}

function radio(): HTMLInputElement {
  const made = make("input", "");
  made.type = "radio";
  made.name = "artifact-view";
  return made;
}

function labelled(input: HTMLInputElement, text: string | Text): HTMLLabelElement {
  const label = make("label", "artifact-view");
  label.append(input, text);
  return label;
}

customElements.define(artifactEditorTag, ArtifactEditor);

declare global {
  interface HTMLElementTagNameMap {
    [artifactEditorTag]: ArtifactEditor;
  }
}
