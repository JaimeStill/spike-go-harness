// The Artifacts button and its dialog, in the session toolbar after the Branches button. The
// button, Artifacts on the key A, is the package glyph and its key at every width, always enabled;
// `count`, how many artifacts the session's current branch has, is laid over its corner, taking no
// room, and hidden at none. It opens a modal dialog titled Artifacts whose body, the region that
// scrolls, lists `artifacts`, the last saved first, each a button of two lines: the name on one
// line, cut with an ellipsis, its full text in the row's title, over one line of its latest
// version's number, its media type, cut alike, and its size. With none it says how one comes to be,
// and while they are undefined it is aria-busy and holds nothing. The dialog opens on the first
// row, or on its heading with no row. Pressing a row sends `open` with the latest version, and the
// dialog stays open under what the host opens, so closing that returns to the row. Escape or Close
// closes it, and focus goes back to the button. It renders into light DOM, so the page's sheet
// styles it.

import { formatBytes } from "@standards-lab/web-foundation/format.js";
import box from "@standards-lab/web-icons/octicon/package-16";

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

/** `open`'s detail: the version to show. */
export interface OpenDetail {
  artifact: Artifact;
}

class Artifacts extends HTMLElement {
  readonly #button = make("button", "glyph-button artifacts-button");
  readonly #count = make("span", "artifacts-count");
  readonly #hint = hint("artifacts-hint", ARTIFACTS_LABEL);
  readonly #dialog = make("dialog", "dialog-fit artifacts-dialog");
  readonly #title = make("h2", "");
  readonly #body = make("div", "dialog-body");
  readonly #list = make("ol", "artifact-list list-bare");
  readonly #none = make("p", "artifacts-none");
  readonly #rows = new Map<string, HTMLLIElement>();
  #artifacts: readonly Versions[] | undefined;

  constructor() {
    super();
    this.#dialog.id = "artifacts";
    this.#dialog.setAttribute("aria-labelledby", "artifacts-title");
    this.#title.id = "artifacts-title";
    this.#title.tabIndex = -1;
    this.#title.textContent = ARTIFACTS_LABEL;
    const header = dialogHeader(this.#dialog, this.#title);
    this.#list.setAttribute("aria-labelledby", this.#title.id);
    this.#none.textContent = NO_ARTIFACTS;
    this.#body.append(this.#list, this.#none);
    this.#dialog.append(header, this.#body);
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

  #render(): void {
    const shown = this.#artifacts ?? [];
    const names = new Set(shown.map(({ name }) => name));
    for (const [name, row] of this.#rows) {
      if (names.has(name)) continue;
      row.remove();
      this.#rows.delete(name);
    }
    shown.forEach(({ name, versions }, index) => {
      const row = this.#rows.get(name) ?? this.#row(name);
      const button = row.firstElementChild as HTMLButtonElement;
      button.autofocus = index === 0;
      const latest = versions[0];
      if (latest) fill(button, latest);
      const at = this.#list.children[index];
      if (at !== row) this.#list.insertBefore(row, at ?? null);
    });
    this.#title.autofocus = shown.length === 0;
    this.#none.hidden = this.#artifacts === undefined || shown.length > 0;
    this.#body.ariaBusy = String(this.#artifacts === undefined);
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

function fill(button: HTMLButtonElement, { version, media_type, size }: Artifact): void {
  const shown = [`v${version}`, media_type, formatBytes(size)];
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
