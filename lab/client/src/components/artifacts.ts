// The Artifacts button and its dialog, in the session toolbar after the Branches button. The
// button, Artifacts on the key A, is the package glyph and its key at every width, always enabled;
// `count`, how many artifacts the session's current branch has, is laid over its corner, taking no
// room, and hidden at none. It opens a modal dialog titled Artifacts whose rows are `artifacts`, the
// last saved first, each a button of two lines: the name on one line, cut with an ellipsis, its full
// text in the row's title, over one line of its latest version's number, who saved it, User or
// Assistant, its media type, cut alike, and its size. With none it says how one comes to be, and
// while they are undefined it is aria-busy and holds no row.
//
// The search field over the rows, hidden with no artifacts, keeps those whose name or media type
// holds its text, whatever the case, as it is typed. With none it says so, naming the text, and how
// many match reaches a screen reader once the typing pauses. Past PAGE_SIZE matches the rows sit in
// web-components' sl-pagination, whose summary and controls stay in view as they scroll; typing, or
// another page size, returns to page 1. Only the rows scroll, and a search or a later page keeps the
// height the dialog had before it, so nothing else moves.
//
// The dialog opens on the search field, or on its heading with no artifacts. Pressing a row sends
// `open` with the latest version, and the dialog stays open under what the host opens, so closing
// that returns to the row. New `artifacts` keep the search, the page while it exists, and the focus,
// which goes to the row in its place when its own is gone. Escape, in the field too, or Close closes
// the dialog, which clears the search and returns to page 1, and focus goes back to the button. It
// renders into light DOM, so the page's sheet styles it.

import "@standards-lab/web-components/pagination.js";
import type {
  PageChangeDetail,
  PageSizeChangeDetail,
} from "@standards-lab/web-components/pagination.js";
import { formatBytes } from "@standards-lab/web-foundation/format.js";
import box from "@standards-lab/web-icons/octicon/package-16";

import { saverText } from "../saver.ts";
import type { Artifact, Versions } from "../services/api.ts";
import { dialogHeader, hint, make } from "./dom.ts";

/** The tag the element defines. */
export const artifactsTag = "lab-artifacts";

/** What the button and its dialog are called. */
export const ARTIFACTS_LABEL = "Artifacts";

/** The key that opens the dialog, in keys.js's grammar. */
export const ARTIFACTS_KEY = "a";

/** What the dialog says of a branch with no artifacts. */
export const NO_ARTIFACTS = "No artifacts yet. Ask the agent to save a file as an artifact.";

/** The most artifacts shown with no paging, and the page size until another is chosen. */
export const PAGE_SIZE = 12;

const ANNOUNCE_MS = 500;

/** `open`'s detail: the version to show. */
export interface OpenDetail {
  artifact: Artifact;
}

class Artifacts extends HTMLElement {
  readonly #button = make("button", "glyph-button artifacts-button");
  readonly #count = make("span", "artifacts-count");
  readonly #hint = hint("artifacts-hint", ARTIFACTS_LABEL);
  readonly #dialog = make("dialog", "dialog-wide artifacts-dialog");
  readonly #title = make("h2", "");
  readonly #body = make("div", "dialog-body artifacts-body");
  readonly #field = make("input", "artifacts-search");
  readonly #found = make("p", "visually-hidden");
  readonly #pagination = make("sl-pagination", "artifacts-pages");
  readonly #list = make("ol", "artifact-list list-bare");
  readonly #none = make("p", "artifacts-none");
  readonly #rows = new Map<string, HTMLLIElement>();
  #artifacts: readonly Versions[] | undefined;
  #page = 1;
  #size = PAGE_SIZE;
  #announcing: ReturnType<typeof setTimeout> | undefined;

  constructor() {
    super();
    this.#dialog.id = "artifacts";
    this.#dialog.setAttribute("aria-labelledby", "artifacts-title");
    this.#title.id = "artifacts-title";
    this.#title.tabIndex = -1;
    this.#title.textContent = ARTIFACTS_LABEL;
    const header = dialogHeader(this.#dialog, this.#title);
    this.#list.setAttribute("aria-labelledby", this.#title.id);
    this.#field.type = "search";
    this.#field.placeholder = "Search by name or type";
    this.#field.setAttribute("aria-label", "Search artifacts");
    this.#field.autocomplete = "off";
    this.#field.spellcheck = false;
    this.#field.autofocus = true;
    this.#found.setAttribute("role", "status");
    this.#body.append(this.#list, this.#pagination, this.#none);
    this.#dialog.append(header, this.#field, this.#found, this.#body);
    this.#button.type = "button";
    this.#button.setAttribute("commandfor", this.#dialog.id);
    this.#button.setAttribute("command", "show-modal");
    this.#button.setAttribute("aria-label", ARTIFACTS_LABEL);
    this.#button.setAttribute("aria-description", "");
    this.#button.setAttribute("interestfor", this.#hint.id);
    this.#button.dataset.keys = ARTIFACTS_KEY;
    this.#button.innerHTML = `${box}<span aria-hidden="true"><kbd>${ARTIFACTS_KEY.toUpperCase()}</kbd></span>`;
    this.#count.setAttribute("aria-hidden", "true");
    this.#count.hidden = true;
    this.#button.append(this.#count);
    this.#list.addEventListener("click", (event) => {
      const row = (event.target as Element).closest("button");
      const name = row?.dataset.name;
      const artifact = this.#artifacts?.find((a) => a.name === name)?.versions[0];
      if (!artifact) return;
      this.dispatchEvent(
        new CustomEvent<OpenDetail>("open", { detail: { artifact }, bubbles: true }),
      );
    });
    this.#field.addEventListener("input", () => this.#turn(1));
    this.#field.addEventListener("keydown", (event) => {
      if (event.key !== "Escape" || event.isComposing || event.keyCode === 229) return;
      event.preventDefault();
      this.#dialog.close();
    });
    this.#pagination.addEventListener("page-change", (event) => {
      this.#turn((event as CustomEvent<PageChangeDetail>).detail.page ?? 1);
    });
    this.#pagination.addEventListener("page-size-change", (event) => {
      this.#size = (event as CustomEvent<PageSizeChangeDetail>).detail.size;
      this.#turn(1);
    });
    this.#dialog.addEventListener("beforetoggle", ({ newState }) => {
      if (newState !== "closed") return;
      this.#field.value = "";
      this.#turn(1);
    });
    this.#render();
  }

  connectedCallback(): void {
    this.replaceChildren(this.#button, this.#hint, this.#dialog);
  }

  /** How many artifacts the open session's current branch has, zero in a new session. */
  set count(count: number) {
    const text = String(count);
    if (this.#count.textContent === text) return;
    this.#count.textContent = text;
    this.#count.hidden = count === 0;
    this.#button.setAttribute(
      "aria-description",
      count === 0 ? "" : `${count} ${count === 1 ? "artifact" : "artifacts"}`,
    );
  }

  /** The current branch's artifacts, the last saved first; undefined until they are read. */
  set artifacts(artifacts: readonly Versions[] | undefined) {
    if (artifacts === this.#artifacts) return;
    this.#artifacts = artifacts;
    this.#render();
  }

  get #query(): string {
    return this.#field.value.trim();
  }

  get #matches(): readonly Versions[] {
    const query = this.#query.toLowerCase();
    return (this.#artifacts ?? []).filter(({ name, versions }) =>
      [name, versions[0]?.media_type ?? ""].some((text) => text.toLowerCase().includes(query)),
    );
  }

  #turn(page: number): void {
    if (this.#body.style.flexBasis === "") {
      this.#body.style.flexBasis = `${this.#body.getBoundingClientRect().height}px`;
    }
    this.#page = page;
    this.#render();
    this.#list.firstElementChild?.scrollIntoView({ block: "nearest" });
  }

  #render(): void {
    const focused = this.#dialog.contains(document.activeElement) ? document.activeElement : null;
    const row = [...this.#list.children].findIndex((item) => item.contains(focused));
    const matches = this.#matches;
    const empty = this.#artifacts?.length === 0;
    const paged = matches.length > PAGE_SIZE;
    const size = this.#size;
    if (this.#artifacts) {
      this.#page = Math.min(this.#page, Math.max(1, Math.ceil(matches.length / size)));
    }
    this.#pagination.hidden = !paged;
    Object.assign(this.#pagination, { page: this.#page, size, total: matches.length });
    const holder = paged ? this.#pagination : this.#body;
    if (this.#list.parentElement !== holder) holder.prepend(this.#list);
    this.#fill(matches.slice((this.#page - 1) * size, this.#page * size));
    this.#field.hidden = empty;
    this.#title.autofocus = empty;
    this.#none.hidden = this.#artifacts === undefined || matches.length > 0;
    this.#none.textContent = empty ? NO_ARTIFACTS : noMatch(this.#query);
    this.#body.ariaBusy = String(this.#artifacts === undefined);
    if (empty || (this.#query === "" && this.#page === 1)) this.#body.style.flexBasis = "";
    this.#announce(matches.length);
    if (focused instanceof HTMLElement) this.#refocus(focused, row);
  }

  #refocus(focused: HTMLElement, row: number): void {
    const stays = focused.isConnected && focused.checkVisibility();
    if (stays && document.activeElement === focused) return;
    const rows = this.#list.querySelectorAll("button");
    const inPlace = rows[Math.min(row, rows.length - 1)];
    const next = stays ? focused : (inPlace ?? (this.#field.hidden ? this.#title : this.#field));
    next.focus();
  }

  #announce(count: number): void {
    clearTimeout(this.#announcing);
    const query = this.#query;
    let text = "";
    if (query !== "" && this.#artifacts?.length) {
      const matching = count === 1 ? "1 artifact matches" : `${count} artifacts match`;
      text = count === 0 ? noMatch(query) : matching;
    }
    this.#announcing = setTimeout(() => {
      if (this.#found.textContent !== text) this.#found.textContent = text;
    }, ANNOUNCE_MS);
  }

  #fill(shown: readonly Versions[]): void {
    const names = new Set(shown.map(({ name }) => name));
    for (const [name, row] of this.#rows) {
      if (names.has(name)) continue;
      row.remove();
      this.#rows.delete(name);
    }
    shown.forEach(({ name, versions }, index) => {
      const row = this.#rows.get(name) ?? this.#row(name);
      const latest = versions[0];
      if (latest) fill(row.firstElementChild as HTMLButtonElement, latest);
      const at = this.#list.children[index];
      if (at !== row) this.#list.insertBefore(row, at ?? null);
    });
  }

  #row(name: string): HTMLLIElement {
    const row = document.createElement("li");
    const button = make("button", "artifact-row");
    button.type = "button";
    button.dataset.name = name;
    button.title = name;
    const text = make("span", "artifact-name text-truncate");
    text.textContent = name;
    const meta = make("span", "artifact-meta text-quiet-xs");
    meta.append(
      make("span", "artifact-version text-nowrap"),
      " · ",
      make("span", "artifact-saver text-nowrap"),
      " · ",
      make("span", "artifact-type text-truncate"),
      " · ",
      make("span", "artifact-size text-nowrap"),
    );
    button.append(text, meta);
    row.append(button);
    this.#rows.set(name, row);
    return row;
  }
}

const noMatch = (query: string): string => `No artifacts match “${query}”.`;

function fill(button: HTMLButtonElement, latest: Artifact): void {
  const { version, saved_by, media_type, size } = latest;
  const shown = [`v${version}`, saverText(saved_by), media_type, formatBytes(size)];
  button.querySelectorAll(".artifact-meta > span").forEach((part, i) => {
    const text = shown[i] ?? "";
    if (part.textContent !== text) part.textContent = text;
  });
}

customElements.define(artifactsTag, Artifacts);

declare global {
  interface HTMLElementTagNameMap {
    [artifactsTag]: Artifacts;
  }
}
