// The components' shared construction: an element made with its class, a button with its text, a
// glyph button's hint, and a modal dialog's header row, its heading then its Close.

import x from "@standards-lab/web-icons/octicon/x-16";

/** A new element of `tag` whose class is `className`. */
export const make = <K extends keyof HTMLElementTagNameMap>(
  tag: K,
  className: string,
): HTMLElementTagNameMap[K] => {
  const made = document.createElement(tag);
  made.className = className;
  return made;
};

/** A new button whose class is `className`, reading `text`, which submits no form. */
export const textButton = (className: string, text: string): HTMLButtonElement => {
  const made = make("button", className);
  made.type = "button";
  made.textContent = text;
  return made;
};

/** A glyph button's hint, a hint popover with `id` reading `text`, hidden from assistive
 * technology. */
export const hint = (id: string, text: string): HTMLDivElement => {
  const made = make("div", "glyph-hint");
  made.id = id;
  made.popover = "hint";
  made.setAttribute("aria-hidden", "true");
  made.textContent = text;
  return made;
};

/** The header row of `dialog`, whose id is set: `title`, then Close, the x-16 glyph and its key
 * Esc, which closes the dialog, with its hint, `<dialog id>-close-hint`. */
export const dialogHeader = (dialog: HTMLDialogElement, title: HTMLElement): HTMLElement => {
  const close = make("button", "glyph-button");
  close.type = "button";
  close.setAttribute("commandfor", dialog.id);
  close.setAttribute("command", "close");
  close.setAttribute("aria-label", "Close");
  close.setAttribute("aria-description", "");
  close.setAttribute("interestfor", `${dialog.id}-close-hint`);
  close.innerHTML = `${x}<span aria-hidden="true"><kbd>Esc</kbd></span>`;
  const header = make("header", "dialog-header");
  header.append(title, close, hint(`${dialog.id}-close-hint`, "Close"));
  return header;
};
