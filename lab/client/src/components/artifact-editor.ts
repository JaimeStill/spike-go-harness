// The artifact viewer's editor: `draft`, a person's edit of an artifact (drafts.ts), in the
// browser's plain field, under a row of the version it began from, Discard, and Save, and a status
// line. It is a dialog's body, whose field alone scrolls, so the dialog is as tall as it may be and
// nothing moves as a person types. The field takes every key but Escape, the dialog's; its long
// lines wrap unless Code lines in Settings is Scroll. Each change goes to the draft at once.
//
// Save is disabled while nothing has changed, until the session's answer, whose state is `answer`,
// is done, and while a save is under way, when Discard is too and the field is read-only. The
// status line says which, and that the text is kept, or why the last save failed. Its room is kept
// while it is empty, for the longest of the first; a longer reason takes its room from the field,
// and one past a third of the window's height scrolls. Save and Discard send `save` and `discard`.
// A press of Save moves the focus to the field, as does Save's being disabled while it has the
// focus. It renders into light DOM, so the page's sheet styles it.

import { draftStatus } from "../drafts.ts";
import type { Draft } from "../drafts.ts";
import type { SessionState } from "../services/api.ts";
import { make } from "./dom.ts";

/** The tag the element defines. */
export const artifactEditorTag = "lab-artifact-editor";

class ArtifactEditor extends HTMLElement {
  readonly #from = make("span", "artifact-editing-from text-nowrap");
  readonly #discard = make("button", "artifact-discard");
  readonly #save = make("button", "artifact-save");
  readonly #status = make("p", "artifact-status status-line");
  readonly #field = make("textarea", "artifact-field scroll-frame code-lines");
  #draft: Draft | undefined;
  #answer: SessionState | undefined;

  constructor() {
    super();
    this.#discard.type = "button";
    this.#discard.textContent = "Discard";
    this.#save.type = "button";
    this.#save.textContent = "Save";
    this.#status.setAttribute("role", "status");
    this.#field.autofocus = true;
    this.#field.spellcheck = false;
    this.#field.autocapitalize = "off";
    this.#field.autocomplete = "off";
    this.#field.addEventListener("input", () => {
      if (!this.#draft) return;
      this.#draft.text = this.#field.value;
      this.refresh();
    });
    this.#save.addEventListener("click", () => {
      this.focusField();
      this.dispatchEvent(new CustomEvent("save"));
    });
    this.#discard.addEventListener("click", () => this.dispatchEvent(new CustomEvent("discard")));
  }

  connectedCallback(): void {
    if (this.hasChildNodes()) return;
    const row = make("div", "artifact-editing");
    row.append(this.#from, this.#discard, this.#save);
    this.append(row, this.#status, this.#field);
  }

  /** The draft being edited. A draft shown again keeps the caret's place. */
  set draft(draft: Draft) {
    this.#draft = draft;
    this.#from.textContent = `Editing version ${draft.from.version}`;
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

  /** Shows what has changed of the draft, as after a save of it. */
  refresh(): void {
    if (!this.#draft) return;
    const { saving } = this.#draft;
    const { saves, text } = draftStatus(this.#draft, this.#answer);
    if (!saves && document.activeElement === this.#save) this.focusField();
    this.#save.disabled = !saves;
    this.#discard.disabled = saving;
    this.#field.readOnly = saving;
    if (this.#status.textContent !== text) this.#status.textContent = text;
  }

  /** Moves the focus to the field. */
  focusField(): void {
    this.#field.focus();
  }
}

customElements.define(artifactEditorTag, ArtifactEditor);

declare global {
  interface HTMLElementTagNameMap {
    [artifactEditorTag]: ArtifactEditor;
  }
}
