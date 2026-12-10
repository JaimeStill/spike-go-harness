// The session list: the person's sessions, newest first, each a button whose row holds its first
// message cut to one line, or "New session" before one, then, for a fork, its Fork mark, and its
// state and its last activity, which break only between themselves. The open session's button is
// aria-current. A button activated sends `select` with the session's id. The rows are kept by id
// across renders, so focus stays on a row as the list changes. It renders into light DOM, so the
// page's sheet styles it.

import { formatDateTime } from "@standards-lab/web-foundation/format.js";

import type { Summary } from "../services/api.ts";
import { stateLabel } from "../services/status.ts";

/** The tag the element defines. */
export const sessionListTag = "lab-session-list";

/** What a session with no message yet is called. */
export const UNTITLED = "New session";

/** What a fork's row says before its state. */
export const FORK_MARK = "Fork ·";

/** What the list says while it holds no session. */
export const NO_SESSIONS = "No sessions yet.";

/** `select`'s detail: the id of the session chosen. */
export interface SelectDetail {
  id: string;
}

class SessionList extends HTMLElement {
  readonly #list = document.createElement("ol");
  readonly #empty = document.createElement("p");
  readonly #rows = new Map<string, HTMLLIElement>();
  #sessions: readonly Summary[] = [];
  #current: string | undefined;

  constructor() {
    super();
    this.#list.className = "session-list list-bare";
    this.#list.setAttribute("aria-label", "Sessions");
    this.#empty.className = "session-empty text-quiet-s";
    this.#empty.textContent = NO_SESSIONS;
    this.#list.addEventListener("click", (event) => {
      const button = (event.target as Element).closest<HTMLButtonElement>("button[data-id]");
      if (!button?.dataset.id) return;
      this.dispatchEvent(
        new CustomEvent<SelectDetail>("select", {
          detail: { id: button.dataset.id },
          bubbles: true,
        }),
      );
    });
  }

  connectedCallback(): void {
    this.replaceChildren(this.#empty, this.#list);
    this.#render();
  }

  /** The sessions, newest first. */
  set sessions(sessions: readonly Summary[]) {
    this.#sessions = sessions;
    this.#render();
  }

  /** The id of the session open. */
  set current(id: string | undefined) {
    this.#current = id;
    this.#render();
  }

  /** Focuses the open session's button, or the first. */
  focusCurrent(): void {
    const buttons = [...this.#list.querySelectorAll<HTMLButtonElement>("button[data-id]")];
    (buttons.find((b) => b.dataset.id === this.#current) ?? buttons[0])?.focus();
  }

  #render(): void {
    const seen = new Set<string>();
    this.#sessions.forEach((session, index) => {
      seen.add(session.id);
      const row = this.#rows.get(session.id) ?? this.#row(session.id);
      fill(row, session, session.id === this.#current);
      if (this.#list.children[index] !== row)
        this.#list.insertBefore(row, this.#list.children[index] ?? null);
    });
    for (const [id, row] of this.#rows) {
      if (seen.has(id)) continue;
      row.remove();
      this.#rows.delete(id);
    }
    this.#empty.hidden = this.#sessions.length > 0;
  }

  #row(id: string): HTMLLIElement {
    const row = document.createElement("li");
    const button = document.createElement("button");
    button.type = "button";
    button.className = "session-row";
    button.dataset.id = id;
    const title = document.createElement("span");
    title.className = "session-title text-truncate";
    const meta = document.createElement("span");
    meta.className = "session-meta text-quiet-xs";
    const fork = document.createElement("span");
    fork.className = "session-fork text-nowrap";
    fork.textContent = FORK_MARK;
    const state = document.createElement("span");
    state.className = "session-state text-nowrap";
    const time = document.createElement("time");
    time.className = "session-activity text-nowrap";
    meta.append(fork, " ", state, " ", time);
    button.append(title, meta);
    row.append(button);
    this.#rows.set(id, row);
    return row;
  }
}

function fill(row: HTMLLIElement, session: Summary, current: boolean): void {
  const button = row.firstElementChild as HTMLButtonElement;
  if (current) button.setAttribute("aria-current", "true");
  else button.removeAttribute("aria-current");
  button.dataset.state = session.state;
  const [title, meta] = button.children as unknown as [HTMLElement, HTMLElement];
  const [fork, state, time] = meta.children as unknown as [
    HTMLElement,
    HTMLElement,
    HTMLTimeElement,
  ];
  fork.hidden = session.origin === undefined;
  set(title, session.title || UNTITLED);
  title.title = session.title || UNTITLED;
  set(state, stateLabel(session));
  if (time.dateTime !== session.activity) {
    time.dateTime = session.activity;
    time.textContent = formatDateTime(new Date(session.activity));
  }
}

function set(element: Element, text: string): void {
  if (element.textContent !== text) element.textContent = text;
}

customElements.define(sessionListTag, SessionList);

declare global {
  interface HTMLElementTagNameMap {
    [sessionListTag]: SessionList;
  }
}
