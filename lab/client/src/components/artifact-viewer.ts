// The artifact viewer's dialog, a modal at most 56rem wide that `show` opens on one version of an
// artifact. Its heading is the name, whole, over a row of controls: the Version select, who saved
// the version, User or Assistant, its media type and size, Edit, and Download, a link to the
// version's URL. The select offers the versions `artifacts` has of the name, the newest first; a
// version shown that it lacks, as after a move to another branch, stays chosen, last, under Not on
// this branch. The heading and the controls stay put, and only the content under them scrolls, in
// web-components' sl-artifact-viewer, without its header.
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
// page, as Shift+Tab from its body moves it to the row above.
//
// Edit shows, its room kept, once the version is read, on the newest of the name on the current
// branch alone, and for UTF-8 text up to TEXT_LIMIT alone. It puts the editor (artifact-editor.ts)
// in place of the controls and the content, with the focus in its field, on a new draft
// (drafts.ts), which the page keeps, for the session and the name, until Save or Discard. While
// there is one, opening the artifact, at any version, opens the draft, and neither `restart` nor
// new `artifacts` touch it; closing drops one whose text hasn't changed. A reload or a closed tab
// asks first while any draft has changed. Save gives `service` the bytes the edit makes, then shows
// the new version, under a line that says it was saved and the check's note, if any; the line's
// room stays until the dialog closes or another edit begins. A refusal shows in the editor, the
// text kept. A save that ends once its edit is no longer shown changes nothing shown. Discard shows
// the version the edit began from. After either the focus is on the select. It renders into light
// DOM, so the page's sheet styles it.

import "@standards-lab/web-components/artifact-viewer.js";
import { viewOf } from "@standards-lab/web-components/artifact-viewer.js";
import type { Result } from "@standards-lab/web-app-sdk/api.js";
import { formatBytes } from "@standards-lab/web-foundation/format.js";

import { appConfig } from "../config.ts";
import { Drafts, isChanged } from "../drafts.ts";
import type { Draft } from "../drafts.ts";
import { readText, writeText } from "../lines.ts";
import type { TextFile } from "../lines.ts";
import { saverText } from "../saver.ts";
import type { Artifact, Saved, SessionState, Versions } from "../services/api.ts";
import { problemText } from "../services/calls.ts";
import { readFile } from "../services/file.ts";
import type { Form } from "../services/file.ts";
import "./artifact-editor.ts";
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

/** A version the viewer shows: its name, its number, who saved it, its URL, and its page's when it
 * has one, with its media type and its size when they are known before it is read. */
export type Shown = Pick<Artifact, "name" | "version" | "saved_by" | "url" | "page"> &
  Partial<Pick<Artifact, "media_type" | "size">>;

/** What saves an edit: the chat's service. */
export interface EditService {
  /** Saves `bytes`, an edit of the version `from`, as its name's next version in `session`. */
  saveEdit(session: string, from: Artifact, bytes: Uint8Array<ArrayBuffer>): Promise<Result<Saved>>;
}

/** What the viewer says once an edit is saved as `version`, with the check's `note`, if any. */
export const savedText = (version: number, note = ""): string =>
  `Saved as version ${version}. ${note}`.trim();

const SHOWN_VIEWS: readonly string[] = ["markdown", "json", "text", "image", "audio"];

const drafts = new Drafts();

addEventListener("beforeunload", (event) => {
  if (drafts.changed) event.preventDefault();
});

class ArtifactViewer extends HTMLElement {
  readonly #dialog = make("dialog", "dialog-wide artifact-dialog");
  readonly #title = make("h2", "artifact-title");
  readonly #select = make("select", "artifact-version-field");
  readonly #saver = make("span", "artifact-saver text-nowrap");
  readonly #type = make("span", "artifact-type text-break");
  readonly #size = make("span", "artifact-size text-nowrap");
  readonly #edit = make("button", "artifact-edit");
  readonly #download = make("a", "artifact-download");
  readonly #controls = make("div", "artifact-controls");
  readonly #saved = make("p", "artifact-saved text-quiet-s");
  readonly #editor = make("lab-artifact-editor", "dialog-body artifact-editor");
  readonly #body = make("div", "dialog-body artifact-body");
  #viewer = contentViewer();
  readonly #note = make("p", "artifact-note");
  #artifacts: readonly Versions[] | undefined;
  #session: string | undefined;
  #shown: Shown | undefined;
  #options = "";
  #reading = new AbortController();
  #text: TextFile | undefined;
  #draft: Draft | undefined;
  #service: EditService | undefined;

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
    meta.append(this.#saver, this.#type, this.#size);
    this.#edit.type = "button";
    this.#edit.textContent = "Edit";
    this.#edit.hidden = true;
    this.#download.textContent = "Download";
    this.#controls.append(label, meta, this.#edit, this.#download);
    this.#saved.setAttribute("role", "status");
    this.#note.setAttribute("role", "status");
    this.#dialog.append(header, this.#controls, this.#saved, this.#body);
    this.#select.addEventListener("change", () => {
      const { value } = this.#select;
      const chosen = this.#versions.find(({ url }) => url === value);
      if (!chosen) return;
      this.#saved.textContent = "";
      this.#read(chosen);
    });
    this.#edit.addEventListener("click", () => this.#begin());
    this.#editor.addEventListener("save", () => void this.#save());
    this.#editor.addEventListener("discard", () => this.#discard());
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
    this.#offerEdit();
  }

  /** What saves an edit. */
  set service(service: EditService) {
    this.#service = service;
  }

  /** Where the open session's answer stands, which an edit's save waits on. */
  set answer(answer: SessionState | undefined) {
    if (answer !== undefined && answer !== "done" && this.#session !== undefined) {
      drafts.settle(this.#session);
    }
    this.#editor.answer = answer;
  }

  /** Drops the drafts of `session`, which was deleted. */
  forget(session: string): void {
    drafts.forget(session);
  }

  /** The open session; a change of it closes the dialog. */
  set session(session: string | undefined) {
    if (session === this.#session) return;
    this.#session = session;
    this.#drop();
    this.#dialog.close();
  }

  /** Reads the version shown again, as after a move of the session's branch, so a page starts
   * over with its scripts off; nothing while the dialog is closed or an edit is shown. */
  restart(): void {
    const shown = this.#shown;
    if (shown && this.#dialog.open && !this.#draft) this.#read(shown);
  }

  /** Opens the dialog on `shown`, or on the draft of its name, or shows it in the dialog already
   * open. */
  show(shown: Shown): void {
    this.#leave();
    this.#title.textContent = shown.name;
    const draft = this.#session === undefined ? undefined : drafts.of(this.#session, shown.name);
    if (draft) this.#write(draft);
    else this.#read(this.#listed(shown) ?? shown);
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
    this.#empty();
    this.#leave();
  }

  #empty(): void {
    this.#reading.abort();
    this.#shown = undefined;
    this.#text = undefined;
    this.#viewer.content = "";
    this.#body.replaceChildren();
    this.#body.style.flexBasis = "";
  }

  #leave(): void {
    if (this.#draft && !isChanged(this.#draft)) drafts.drop(this.#draft);
    this.#draft = undefined;
    this.#editor.replaceWith(this.#body);
    this.#controls.hidden = false;
    this.#body.style.flexBasis = "";
    this.#saved.textContent = "";
    this.#saved.classList.remove("status-line");
  }

  #begin(): void {
    const [newest] = this.#versions;
    const text = this.#text;
    if (this.#session === undefined || !text || newest?.url !== this.#shown?.url) return;
    this.#write(drafts.begin(this.#session, newest, text));
    this.#editor.focusField();
  }

  #write(draft: Draft): void {
    this.#empty();
    this.#leave();
    this.#draft = draft;
    this.#controls.hidden = true;
    this.#editor.draft = draft;
    this.#body.replaceWith(this.#editor);
  }

  #discard(): void {
    const draft = this.#draft;
    if (!draft) return;
    drafts.drop(draft);
    this.#readAfter(draft.from);
  }

  async #save(): Promise<void> {
    const draft = this.#draft;
    if (!draft || !this.#service) return;
    draft.refusal = undefined;
    draft.saving = true;
    this.#editor.refresh();
    const bytes = writeText(draft.original, draft.text);
    const saved = await this.#service.saveEdit(draft.session, draft.from, bytes);
    draft.saving = false;
    if (saved.ok) drafts.drop(draft);
    else draft.refusal = saved.problem;
    if (this.#draft !== draft) return;
    if (!saved.ok) return this.#editor.refresh();
    const { version, note } = saved.data;
    this.#readAfter(version);
    this.#saved.classList.add("status-line");
    this.#saved.textContent = savedText(version.version, note);
  }

  #readAfter(version: Artifact): void {
    const { height } = this.#editor.getBoundingClientRect();
    this.#leave();
    this.#read(this.#listed(version) ?? version);
    this.#body.style.flexBasis = `${height}px`;
    this.#select.focus();
  }

  #read(shown: Shown): void {
    this.#reading.abort();
    this.#reading = new AbortController();
    if (this.#dialog.open) {
      this.#body.style.flexBasis = `${this.#body.getBoundingClientRect().height}px`;
    }
    this.#shown = shown;
    this.#text = undefined;
    this.#offer();
    this.#offerEdit();
    this.#saver.textContent = saverText(shown.saved_by);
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
    this.#body.style.flexBasis = "";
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
    const { bytes } = read.data;
    this.#text = bytes && bytes.length <= TEXT_LIMIT ? readText(bytes) : undefined;
    this.#offerEdit();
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

  #offerEdit(): void {
    this.#edit.hidden = !this.#text || this.#versions[0]?.url !== this.#shown?.url;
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
