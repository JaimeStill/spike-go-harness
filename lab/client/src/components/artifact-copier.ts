// The artifact viewer's name row: `copy`, a person's copy of an older version (copies.ts), as a
// field for the new artifact's name, Cancel, and Create, over a status line whose room is kept
// while it is empty. It is hidden while there is no copy.
//
// Create is disabled while the name is empty, until the session's answer, whose state is `answer`,
// is done, and while the copy is being made, when Cancel is too and the field is read-only. The
// status line says which, or why the last try failed, until another begins or, for a refusal of the
// name, the name changes. A reason past a third of the window's height scrolls. Create, and Enter in
// the field, send `create`; Cancel, and Escape anywhere in the row, send `cancel`, so Escape closes
// the row and not the dialog around it. While the copy is being made Escape does nothing. Create's
// press moves the focus to the field, as does a button's being disabled while it has the focus. It
// renders into light DOM, so the page's sheet styles it.

import { copyStatus, renameCopy } from "../copies.ts";
import type { Copy } from "../copies.ts";
import type { SessionState } from "../services/api.ts";
import { make } from "./dom.ts";

/** The tag the element defines. */
export const artifactCopierTag = "lab-artifact-copier";

class ArtifactCopier extends HTMLElement {
  readonly #form = make("form", "artifact-copy-row");
  readonly #field = make("input", "artifact-copy-name");
  readonly #cancel = make("button", "artifact-copy-cancel");
  readonly #create = make("button", "artifact-copy-create");
  readonly #status = make("p", "artifact-copy-status status-line");
  #copy: Copy | undefined;
  #answer: SessionState | undefined;

  constructor() {
    super();
    const label = make("label", "artifact-copy-label");
    const said = make("span", "text-nowrap");
    said.textContent = "New name";
    label.append(said, this.#field);
    this.#field.type = "text";
    this.#field.spellcheck = false;
    this.#field.autocapitalize = "off";
    this.#field.autocomplete = "off";
    this.#field.enterKeyHint = "done";
    this.#cancel.type = "button";
    this.#cancel.textContent = "Cancel";
    this.#create.type = "submit";
    this.#create.textContent = "Create";
    this.#status.setAttribute("role", "status");
    this.#form.append(label, this.#cancel, this.#create, this.#status);
    this.#field.addEventListener("input", () => {
      if (!this.#copy) return;
      renameCopy(this.#copy, this.#field.value);
      this.refresh();
    });
    this.#form.addEventListener("submit", (event) => {
      event.preventDefault();
      this.#field.focus();
      this.dispatchEvent(new CustomEvent("create"));
    });
    this.#cancel.addEventListener("click", () => this.#send());
    this.#form.addEventListener("keydown", (event) => {
      if (event.key !== "Escape" || event.isComposing || event.keyCode === 229) return;
      event.preventDefault();
      if (!this.#copy?.saving) this.#send();
    });
  }

  connectedCallback(): void {
    this.hidden = !this.#copy;
    this.replaceChildren(this.#form);
  }

  /** The copy whose name is being given, the first `selected` characters of it selected and the
   * focus in the field; undefined for none. */
  show(copy: Copy | undefined, selected = 0): void {
    this.#copy = copy;
    this.hidden = !copy;
    this.#field.value = copy?.name ?? "";
    this.refresh();
    if (!copy) return;
    this.#field.focus();
    this.#field.setSelectionRange(0, selected);
  }

  /** Where the session's answer stands. */
  set answer(answer: SessionState | undefined) {
    this.#answer = answer;
    this.refresh();
  }

  /** Moves the focus to the field. */
  focusField(): void {
    this.#field.focus();
  }

  /** Shows what has changed of the copy, as after a try at it. */
  refresh(): void {
    const copy = this.#copy;
    const focused = document.activeElement;
    const { creates, text } = copy ? copyStatus(copy, this.#answer) : { creates: false, text: "" };
    this.#create.disabled = !creates;
    this.#cancel.disabled = !!copy?.saving;
    this.#field.readOnly = !!copy?.saving;
    if (this.#status.textContent !== text) this.#status.textContent = text;
    if (copy && focused && this.contains(focused) && focused.matches(":disabled")) {
      this.#field.focus();
    }
  }

  #send(): void {
    this.dispatchEvent(new CustomEvent("cancel"));
  }
}

customElements.define(artifactCopierTag, ArtifactCopier);

declare global {
  interface HTMLElementTagNameMap {
    [artifactCopierTag]: ArtifactCopier;
  }
}
