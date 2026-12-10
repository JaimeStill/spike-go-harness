// The Delete button and its dialog, in the Sessions pane after New session, acting on the open
// session. The button reads Delete in the words version and is the trash-16 glyph alone, named
// Delete session, with no hint, in the glyphs version (actions.ts); it binds no key. It is disabled
// while `disabled`, as while no session is open or its answer runs. It opens a modal dialog on the
// foundation's dialog column, titled Delete session, with Close, the x-16 glyph and its key Esc, at
// its header's end, which opens on its heading: its body asks Delete "<title>"? and says the
// session's forks stay, the title wrapping, and its actions are Cancel, then a red Delete. Delete
// closes the dialog and sends `delete` with the session's id; Cancel, Close, or Escape only closes
// it. A change of the open session closes it. It renders into light
// DOM, so the page's sheet styles it.

import trash from "@standards-lab/web-icons/octicon/trash-16";
import x from "@standards-lab/web-icons/octicon/x-16";

import { glyph } from "../actions.ts";

/** The tag the element defines. */
export const deleteSessionTag = "lab-delete-session";

/** What the dialog is called, and the glyph button's accessible name. */
export const DELETE_TITLE = "Delete session";

/** What the dialog asks of the session titled `title`. */
export const deleteQuestion = (title: string): string => `Delete "${title}"? Its forks stay.`;

/** The session Delete acts on: its id and the title its row shows. */
export interface Target {
  id: string;
  title: string;
}

/** `delete`'s detail: the id of the session to delete. */
export interface DeleteDetail {
  id: string;
}

const make = <K extends keyof HTMLElementTagNameMap>(
  tag: K,
  className: string,
): HTMLElementTagNameMap[K] => {
  const made = document.createElement(tag);
  made.className = className;
  return made;
};

const hint = (id: string, text: string): HTMLDivElement => {
  const made = make("div", "glyph-hint");
  made.id = id;
  made.popover = "hint";
  made.setAttribute("aria-hidden", "true");
  made.textContent = text;
  return made;
};

class DeleteSession extends HTMLElement {
  readonly #button = make("button", "delete-session-button");
  readonly #dialog = make("dialog", "dialog-fit delete-session-dialog");
  readonly #text = make("p", "delete-session-text");
  readonly #confirm = make("button", "button-red delete-session-confirm");
  #target: Target | undefined;

  constructor() {
    super();
    this.#dialog.id = "delete-session";
    this.#dialog.setAttribute("aria-labelledby", "delete-session-title");
    this.#dialog.setAttribute("aria-describedby", "delete-session-text");
    const title = make("h2", "");
    title.id = "delete-session-title";
    title.tabIndex = -1;
    title.autofocus = true;
    title.textContent = DELETE_TITLE;
    const close = make("button", "glyph-button");
    close.type = "button";
    close.setAttribute("commandfor", this.#dialog.id);
    close.setAttribute("command", "close");
    close.setAttribute("aria-label", "Close");
    close.setAttribute("aria-description", "");
    close.setAttribute("interestfor", "delete-session-close-hint");
    close.innerHTML = `${x}<span aria-hidden="true"><kbd>Esc</kbd></span>`;
    const header = make("header", "dialog-header");
    header.append(title, close, hint("delete-session-close-hint", "Close"));
    this.#text.id = "delete-session-text";
    const body = make("div", "dialog-body");
    body.append(this.#text);
    const cancel = make("button", "delete-session-cancel");
    cancel.type = "button";
    cancel.textContent = "Cancel";
    cancel.setAttribute("commandfor", this.#dialog.id);
    cancel.setAttribute("command", "close");
    this.#confirm.type = "button";
    this.#confirm.textContent = "Delete";
    this.#confirm.addEventListener("click", () => {
      const target = this.#target;
      this.#dialog.close();
      if (!target) return;
      this.dispatchEvent(
        new CustomEvent<DeleteDetail>("delete", { detail: { id: target.id }, bubbles: true }),
      );
    });
    const actions = make("footer", "dialog-actions");
    actions.append(cancel, this.#confirm);
    this.#dialog.append(header, body, actions);
    this.#button.type = "button";
    this.#button.setAttribute("commandfor", this.#dialog.id);
    this.#button.setAttribute("command", "show-modal");
    const icon = glyph(trash);
    if (icon) {
      this.#button.classList.add("glyph-button");
      this.#button.setAttribute("aria-label", DELETE_TITLE);
      this.#button.innerHTML = icon;
    } else {
      this.#button.textContent = "Delete";
    }
    this.#button.disabled = true;
  }

  connectedCallback(): void {
    this.replaceChildren(this.#button, this.#dialog);
  }

  /** The open session, undefined while none is. */
  set target(target: Target | undefined) {
    if (target?.id !== this.#target?.id && this.#dialog.open) this.#dialog.close();
    this.#target = target;
    const text = target ? deleteQuestion(target.title) : "";
    if (this.#text.textContent !== text) this.#text.textContent = text;
  }

  /** Whether the button is disabled. */
  set disabled(disabled: boolean) {
    this.#button.disabled = disabled;
  }
}

customElements.define(deleteSessionTag, DeleteSession);

declare global {
  interface HTMLElementTagNameMap {
    [deleteSessionTag]: DeleteSession;
  }
}
