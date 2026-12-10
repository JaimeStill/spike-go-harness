// The Branches button and its dialog, in the session toolbar before the Session settings button.
// The button, Branches on the key B, is the git-branch glyph and its key at every width; it is
// disabled while `count` is under two, as in a new session, so its key is inactive and Help leaves
// it out, and from two on the count is laid over its corner, taking no room. It opens a modal
// dialog titled Branches whose body, the region that scrolls, lists the session's branches flat,
// the most recent activity first, each a button of two lines: the diverging message's text on one
// line, cut with an ellipsis, its full text in the row's title, over its message count and the time
// of its last entry. The current branch's row is aria-current, and the dialog opens on it, or on
// its heading while `disabled`, as while the session's answer runs, waits, or is unfinished, when
// every row is disabled. Choosing a row sends `move` with its branch's last entry and closes the
// dialog; choosing the current row only closes it. Escape or Close closes it, and focus goes back
// to the button. It renders into light DOM, so the page's sheet styles it.

import { formatDateTime } from "@standards-lab/web-foundation/format.js";
import gitBranch from "@standards-lab/web-icons/octicon/git-branch-16";
import x from "@standards-lab/web-icons/octicon/x-16";

import type { Branch } from "../services/api.ts";

/** The tag the element defines. */
export const branchesTag = "lab-branches";

/** What the button and its dialog are called. */
export const BRANCHES_LABEL = "Branches";

/** The key that opens the dialog, in keys.js's grammar. */
export const BRANCHES_KEY = "b";

/** `move`'s detail: the last entry of the branch chosen. */
export interface MoveDetail {
  entry: string;
}

/** A row's second line: its branch's message count and the time of its last entry. */
export const branchMeta = (branch: Branch): { messages: string; time: string } => ({
  messages: `${branch.messages} ${branch.messages === 1 ? "message" : "messages"}`,
  time: formatDateTime(new Date(branch.time)),
});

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

class Branches extends HTMLElement {
  readonly #button = make("button", "glyph-button branches-button");
  readonly #count = make("span", "branches-count");
  readonly #hint = hint("branches-hint", BRANCHES_LABEL);
  readonly #dialog = make("dialog", "dialog-fit branches-dialog");
  readonly #title = make("h2", "");
  readonly #list = make("ol", "branch-list list-bare");
  readonly #rows = new Map<string, HTMLLIElement>();
  #branches: readonly Branch[] = [];
  #total = 0;
  #disabled = false;

  constructor() {
    super();
    this.#dialog.id = "branches";
    this.#dialog.setAttribute("aria-labelledby", "branches-title");
    this.#title.id = "branches-title";
    this.#title.tabIndex = -1;
    this.#title.textContent = BRANCHES_LABEL;
    const close = make("button", "glyph-button");
    close.type = "button";
    close.setAttribute("commandfor", this.#dialog.id);
    close.setAttribute("command", "close");
    close.setAttribute("aria-label", "Close");
    close.setAttribute("aria-description", "");
    close.setAttribute("interestfor", "branches-close-hint");
    close.innerHTML = `${x}<span aria-hidden="true"><kbd>Esc</kbd></span>`;
    const header = make("header", "dialog-header");
    header.append(this.#title, close, hint("branches-close-hint", "Close"));
    this.#list.setAttribute("aria-labelledby", this.#title.id);
    const body = make("div", "dialog-body");
    body.append(this.#list);
    this.#dialog.append(header, body);
    this.#button.type = "button";
    this.#button.setAttribute("commandfor", this.#dialog.id);
    this.#button.setAttribute("command", "show-modal");
    this.#button.setAttribute("aria-label", BRANCHES_LABEL);
    this.#button.setAttribute("aria-description", "");
    this.#button.setAttribute("interestfor", this.#hint.id);
    this.#button.dataset.keys = BRANCHES_KEY;
    this.#button.innerHTML = `${gitBranch}<span aria-hidden="true"><kbd>${BRANCHES_KEY.toUpperCase()}</kbd></span>`;
    this.#count.setAttribute("aria-hidden", "true");
    this.#button.append(this.#count);
    this.#list.addEventListener("click", (event) => {
      const row = (event.target as Element).closest<HTMLButtonElement>("button[data-last]");
      const entry = row?.dataset.last;
      if (!row || entry === undefined) return;
      if (row.getAttribute("aria-current") !== "true") {
        this.dispatchEvent(
          new CustomEvent<MoveDetail>("move", { detail: { entry }, bubbles: true }),
        );
      }
      this.#dialog.close();
    });
    this.#render();
  }

  connectedCallback(): void {
    this.replaceChildren(this.#button, this.#hint, this.#dialog);
  }

  /** The session's branches, the most recent activity first. */
  set branches(branches: readonly Branch[]) {
    this.#branches = branches;
    this.#render();
  }

  get branches(): readonly Branch[] {
    return this.#branches;
  }

  /** How many branches the open session has, zero in a new session. */
  set count(count: number) {
    this.#total = count;
    this.#render();
  }

  /** Whether every row is disabled. */
  set disabled(disabled: boolean) {
    this.#disabled = disabled;
    this.#render();
  }

  #render(): void {
    const several = this.#total >= 2;
    this.#button.disabled = !several;
    this.#count.hidden = !several;
    const count = String(this.#total);
    if (this.#count.textContent !== count) this.#count.textContent = count;
    this.#button.setAttribute("aria-description", several ? `${count} branches` : "");
    const seen = new Set<string>();
    let current = false;
    this.#branches.forEach((branch, index) => {
      seen.add(branch.last);
      const row = this.#rows.get(branch.last) ?? this.#row(branch.last);
      fill(row, branch, this.#disabled);
      current ||= branch.current && !this.#disabled;
      if (this.#list.children[index] !== row) {
        this.#list.insertBefore(row, this.#list.children[index] ?? null);
      }
    });
    for (const [last, row] of this.#rows) {
      if (seen.has(last)) continue;
      row.remove();
      this.#rows.delete(last);
    }
    this.#title.autofocus = !current;
  }

  #row(last: string): HTMLLIElement {
    const row = document.createElement("li");
    const button = make("button", "branch-row");
    button.type = "button";
    button.dataset.last = last;
    const text = make("span", "branch-text text-truncate");
    const meta = make("span", "branch-meta text-quiet-xs");
    const messages = make("span", "branch-messages text-nowrap");
    const time = make("time", "branch-time text-nowrap");
    meta.append(messages, " · ", time);
    button.append(text, meta);
    row.append(button);
    this.#rows.set(last, row);
    return row;
  }
}

function fill(row: HTMLLIElement, branch: Branch, disabled: boolean): void {
  const button = row.firstElementChild as HTMLButtonElement;
  if (branch.current) button.setAttribute("aria-current", "true");
  else button.removeAttribute("aria-current");
  button.disabled = disabled;
  button.autofocus = branch.current && !disabled;
  button.title = branch.text;
  const [text, meta] = button.children as unknown as [HTMLElement, HTMLElement];
  const [messages, time] = meta.children as unknown as [HTMLElement, HTMLTimeElement];
  set(text, branch.text);
  const shown = branchMeta(branch);
  set(messages, shown.messages);
  if (time.dateTime !== branch.time) {
    time.dateTime = branch.time;
    time.textContent = shown.time;
  }
}

function set(element: Element, text: string): void {
  if (element.textContent !== text) element.textContent = text;
}

customElements.define(branchesTag, Branches);

declare global {
  interface HTMLElementTagNameMap {
    [branchesTag]: Branches;
  }
}
