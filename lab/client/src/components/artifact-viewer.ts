// The artifact viewer's dialog, a modal at most 56rem wide that `show` opens on one version of an
// artifact. Its heading is the name, whole, over a row of controls: the Version select, the
// version's media type and size, and Download, a link to the version's URL. The select offers the
// versions `artifacts` has of the name, the newest first; a version shown that it lacks, as after a
// move to another branch, stays chosen, last, under Not on this branch. The heading and the controls
// stay put, and only the content under them scrolls, in web-components' sl-artifact-viewer, without
// its header.
//
// The viewer reads the version from its URL as it opens and as another version is chosen. Markdown,
// JSON, and other text show as the element shows them; an image shows, and an audio clip plays.
// HTML and SVG render, with the element's `preview` on, under its switch between Preview and Source
// on a row of its own beneath the controls, from the start of the read, so nothing moves as the
// version arrives; a page fills the body, and its Run scripts lets it load libraries from the sites
// the app's config lists. A version with a `page`, such as a slide deck's, shows the page the
// service makes of it there instead, read together with the file, or why there is none, its text
// under Source. Each version opens on Preview. Any other type says that it can't be shown here, its
// content unread, as does text over TEXT_LIMIT, HTML included, with the limit. A refusal, such as a
// missing file's, shows the service's own message, with no Download. One version is read at a time:
// choosing another, closing, `restart`, or a change of `session`, which closes the dialog, aborts
// the read and drops what it showed, stopping a clip and ending a page and its scripts. While
// another version is read the body holds its height. The dialog opens on the select; Escape or
// Close closes it, and focus goes back to what had it. While the focus is in a page, Escape is the
// page's and closes nothing; Close still does, and Escape does again once the focus leaves the
// page, as Shift+Tab from its body moves it to the row above. It renders into light DOM, so the
// page's sheet styles it.

import "@standards-lab/web-components/artifact-viewer.js";
import { viewOf } from "@standards-lab/web-components/artifact-viewer.js";
import { formatBytes } from "@standards-lab/web-foundation/format.js";

import { appConfig } from "../config.ts";
import type { Artifact, Versions } from "../services/api.ts";
import { problemText } from "../services/calls.ts";
import { readFile } from "../services/file.ts";
import type { Form } from "../services/file.ts";
import { dialogHeader, make } from "./dom.ts";

/** The tag the element defines. */
export const artifactViewerTag = "lab-artifact-viewer";

/** The most text the viewer shows, in bytes: 500 kB, whose densest Markdown takes about a second to
 * show. */
export const TEXT_LIMIT = 500_000;

/** What the viewer says of text over the limit. */
export const TOO_LARGE = `Text over ${formatBytes(TEXT_LIMIT)} isn't shown here. Download it to read it.`;

/** What the viewer says of a type it doesn't show. */
export const CANT_SHOW = "This type can't be shown here. Download it to open it.";

/** The label over a version that isn't among the current branch's. */
export const OTHER_BRANCH = "Not on this branch";

/** A version the viewer shows: its name, its number, its URL, and its page's when it has one, with
 * its media type and its size when they are known before it is read. */
export type Shown = Pick<Artifact, "name" | "version" | "url" | "page"> &
  Partial<Pick<Artifact, "media_type" | "size">>;

const SHOWN_VIEWS: readonly string[] = ["markdown", "json", "text", "image", "audio"];

class ArtifactViewer extends HTMLElement {
  readonly #dialog = make("dialog", "dialog-wide artifact-dialog");
  readonly #title = make("h2", "artifact-title");
  readonly #select = make("select", "artifact-version-field");
  readonly #type = make("span", "artifact-type text-break");
  readonly #size = make("span", "artifact-size text-nowrap");
  readonly #download = make("a", "artifact-download");
  readonly #body = make("div", "dialog-body artifact-body");
  #viewer = contentViewer();
  readonly #note = make("p", "artifact-note");
  #artifacts: readonly Versions[] | undefined;
  #session: string | undefined;
  #shown: Shown | undefined;
  #options = "";
  #reading = new AbortController();

  constructor() {
    super();
    this.#dialog.id = "artifact";
    this.#dialog.setAttribute("aria-labelledby", "artifact-title");
    this.#title.id = "artifact-title";
    const header = dialogHeader(this.#dialog, this.#title);
    const label = make("label", "artifact-version-label");
    this.#select.autofocus = true;
    label.append("Version ", this.#select);
    const meta = make("span", "artifact-meta text-quiet-s");
    meta.append(this.#type, this.#size);
    this.#download.textContent = "Download";
    const controls = make("div", "artifact-controls");
    controls.append(label, meta, this.#download);
    this.#note.setAttribute("role", "status");
    this.#dialog.append(header, controls, this.#body);
    this.#select.addEventListener("change", () => {
      const { value } = this.#select;
      const chosen = this.#versions.find(({ url }) => url === value);
      if (chosen) this.#read(chosen);
    });
    this.#dialog.addEventListener("close", () => {
      if (!this.#dialog.open) this.#drop();
    });
  }

  connectedCallback(): void {
    this.replaceChildren(this.#dialog);
  }

  disconnectedCallback(): void {
    this.#drop();
  }

  /** The current branch's artifacts; undefined until they are read. */
  set artifacts(artifacts: readonly Versions[] | undefined) {
    if (artifacts === this.#artifacts) return;
    this.#artifacts = artifacts;
    this.#offer();
  }

  /** The open session; a change of it closes the dialog. */
  set session(session: string | undefined) {
    if (session === this.#session) return;
    this.#session = session;
    this.#drop();
    this.#dialog.close();
  }

  /** Reads the version shown again, as after a move of the session's branch, so a page starts
   * over with its scripts off; nothing while the dialog is closed. */
  restart(): void {
    const shown = this.#shown;
    if (shown && this.#dialog.open) this.#read(shown);
  }

  /** Opens the dialog on `shown`, or shows it in the dialog already open. */
  show(shown: Shown): void {
    this.#body.style.minBlockSize = "";
    this.#title.textContent = shown.name;
    this.#read(this.#listed(shown) ?? shown);
    if (!this.#dialog.open) this.#dialog.showModal();
  }

  get #versions(): readonly Artifact[] {
    const name = this.#shown?.name;
    return this.#artifacts?.find((a) => a.name === name)?.versions ?? [];
  }

  #listed({ url }: Shown): Artifact | undefined {
    return this.#artifacts?.flatMap(({ versions }) => versions).find((v) => v.url === url);
  }

  #drop(): void {
    this.#reading.abort();
    this.#shown = undefined;
    this.#viewer.content = "";
    this.#body.replaceChildren();
    this.#body.style.minBlockSize = "";
  }

  #read(shown: Shown): void {
    this.#reading.abort();
    this.#reading = new AbortController();
    if (this.#dialog.open) {
      this.#body.style.minBlockSize = `${this.#body.getBoundingClientRect().height}px`;
    }
    this.#shown = shown;
    this.#offer();
    this.#describe(shown.media_type, shown.size);
    this.#download.href = shown.url;
    this.#download.download = shown.name;
    this.#download.hidden = false;
    this.#viewer = contentViewer();
    this.#viewer.name = shown.name;
    this.#viewer.contentType = shown.media_type ?? "";
    this.#viewer.state = "loading";
    this.#body.replaceChildren(this.#viewer);
    void this.#fill(shown, this.#reading.signal);
    if (shown.page) void this.#fillPage(shown.page, this.#reading.signal);
  }

  async #fill(shown: Shown, signal: AbortSignal): Promise<void> {
    let note = "";
    const wants = (type: string, size = 0): Form | undefined => {
      const { view, content } = viewOf(shown.media_type || type);
      if (!SHOWN_VIEWS.includes(view)) note = CANT_SHOW;
      else if (content === "text" && size > TEXT_LIMIT) note = TOO_LARGE;
      return note === "" ? content : undefined;
    };
    const read = await readFile(shown.url, wants, signal);
    if (signal.aborted) return;
    this.#body.style.minBlockSize = "";
    if (!read.ok || note !== "") this.#reading.abort();
    if (!read.ok) {
      this.#viewer.message = problemText(read.problem);
      this.#viewer.state = "error";
      this.#download.hidden = true;
      return;
    }
    const type = shown.media_type || read.data.type;
    this.#describe(type, shown.size ?? read.data.size);
    if (note !== "") {
      this.#note.textContent = note;
      this.#body.replaceChildren(this.#note);
      return;
    }
    this.#viewer.contentType = type;
    this.#viewer.content = read.data.content ?? "";
    this.#viewer.state = "ready";
  }

  async #fillPage(url: string, signal: AbortSignal): Promise<void> {
    this.#viewer.page = "loading";
    const read = await readFile(url, () => "text", signal);
    if (signal.aborted) return;
    this.#viewer.page = read.ok
      ? { html: String(read.data.content) }
      : { message: problemText(read.problem) };
  }

  #describe(type = "", size?: number): void {
    this.#type.textContent = type;
    this.#size.textContent = size === undefined ? "" : formatBytes(size);
  }

  #offer(): void {
    const shown = this.#shown;
    if (!shown) return;
    const versions = this.#versions;
    const elsewhere = !versions.some(({ url }) => url === shown.url);
    const options = JSON.stringify([versions, elsewhere, shown.url, this.#artifacts === undefined]);
    if (options === this.#options) return;
    this.#options = options;
    const option = ({ version, url }: Shown) => new Option(String(version), url);
    const offered: HTMLElement[] = versions.map(option);
    if (elsewhere && this.#artifacts === undefined) offered.push(option(shown));
    else if (elsewhere) {
      const group = document.createElement("optgroup");
      group.label = OTHER_BRANCH;
      group.append(option(shown));
      offered.push(group);
    }
    this.#select.replaceChildren(...offered);
    this.#select.value = shown.url;
  }
}

function contentViewer(): HTMLElementTagNameMap["sl-artifact-viewer"] {
  const { libraries } = appConfig();
  const viewer = make("sl-artifact-viewer", "artifact-content");
  return Object.assign(viewer, { noHeader: true, preview: true, libraries });
}

customElements.define(artifactViewerTag, ArtifactViewer);

declare global {
  interface HTMLElementTagNameMap {
    [artifactViewerTag]: ArtifactViewer;
  }
}
