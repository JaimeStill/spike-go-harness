// The page module, which the shell loads with blocking="render" after the theme module (theme.ts)
// and ahead of the app's entry (main.ts), so the page is drawn before the browser first paints: it
// writes the foundation's application page into the shell's empty <body>, its header with the title
// and the Sessions, Help, and Settings buttons, <main>, where the router mounts each view, and the
// Help and Settings dialogs. Each header button shows its key, which keys.js binds by its
// data-keys: T, ?, and S. The Sessions button reads Sessions where the header has room, its glyph
// and key alone below that, and carries the count of sessions waiting on a person, hidden at none
// and laid over the button, which the chat view keeps. Help lists the keys the foundation binds,
// then the message field's own. Settings holds the reader's preferences, then a read-only row
// naming the store backend in force, Store and its value, a head row of plain text: JSONL and
// PostgreSQL stacked in one .alternatives cell as wide as the wider, each hidden until main shows
// the one the config names, so its arrival moves nothing; then the skills (components/skills.ts).
// The glyphs are web-icons' modules, each its icon's <svg> markup, since the service renders the
// page and no build fills a marker.

import discussion from "@standards-lab/web-icons/octicon/comment-discussion-16";
import gear from "@standards-lab/web-icons/octicon/gear-16";
import question from "@standards-lab/web-icons/octicon/question-16";
import x from "@standards-lab/web-icons/octicon/x-16";

import { STORE_LABELS } from "./config.ts";

const title = "harness-lab";

const storeLabels = Object.entries(STORE_LABELS)
  .map(([backend, label]) => `<span data-store="${backend}" aria-hidden="true">${label}</span>`)
  .join("");

document.body.className = "page-app";
document.body.innerHTML = `
  <header>
    <h1>${title}</h1>
    <div class="header-actions">
      <button
        type="button"
        id="sessions-button"
        class="glyph-button sessions-button"
        aria-label="Sessions"
        aria-description=""
        aria-controls="sessions"
        data-keys="t"
        interestfor="sessions-hint"
      >
        ${discussion}
        <span class="sessions-label" aria-hidden="true">Sessions</span>
        <span aria-hidden="true"><kbd>T</kbd></span>
        <span class="sessions-count" aria-hidden="true" hidden>0</span>
      </button>
      <div id="sessions-hint" class="glyph-hint" popover="hint" aria-hidden="true">Sessions</div>
      <button
        type="button"
        class="glyph-button"
        commandfor="help"
        command="show-modal"
        aria-label="Help"
        aria-description=""
        data-keys="?"
        interestfor="help-hint"
      >
        ${question}
        <span aria-hidden="true"><kbd>?</kbd></span>
      </button>
      <div id="help-hint" class="glyph-hint" popover="hint" aria-hidden="true">Help</div>
      <button
        type="button"
        class="glyph-button"
        commandfor="settings"
        command="show-modal"
        aria-label="Settings"
        aria-description=""
        data-keys="s"
        interestfor="settings-hint"
      >
        ${gear}
        <span aria-hidden="true"><kbd>S</kbd></span>
      </button>
      <div id="settings-hint" class="glyph-hint" popover="hint" aria-hidden="true">Settings</div>
    </div>
  </header>
  <main></main>
  <dialog id="help" class="dialog-fit" aria-labelledby="help-title">
    <header class="dialog-header">
      <h2 id="help-title" tabindex="-1" autofocus>Keyboard shortcuts</h2>
      <button
        type="button"
        class="glyph-button"
        commandfor="help"
        command="close"
        aria-label="Close"
        aria-description=""
        interestfor="help-close-hint"
      >
        ${x}
        <span aria-hidden="true"><kbd>Esc</kbd></span>
      </button>
      <div id="help-close-hint" class="glyph-hint" popover="hint" aria-hidden="true">Close</div>
    </header>
    <div class="dialog-body">
      <sl-shortcuts></sl-shortcuts>
      <h3 id="field-keys-title" class="field-keys-title">In the message field</h3>
      <table class="field-keys" aria-labelledby="field-keys-title">
        <thead>
          <tr>
            <th scope="col">Keys</th>
            <th scope="col">Action</th>
          </tr>
        </thead>
        <tbody>
          <tr>
            <td><kbd>Enter</kbd></td>
            <td>Send, or queue while an answer runs</td>
          </tr>
          <tr>
            <td><kbd>Shift</kbd>+<kbd>Enter</kbd></td>
            <td>New line</td>
          </tr>
          <tr>
            <td><kbd>/</kbd></td>
            <td>Choose a skill, at the start of a message</td>
          </tr>
        </tbody>
      </table>
    </div>
  </dialog>
  <dialog id="settings" class="dialog-wide" aria-labelledby="settings-title">
    <header class="dialog-header">
      <h2 id="settings-title">Settings</h2>
      <button
        type="button"
        class="glyph-button"
        commandfor="settings"
        command="close"
        aria-label="Close"
        aria-description=""
        interestfor="settings-close-hint"
      >
        ${x}
        <span aria-hidden="true"><kbd>Esc</kbd></span>
      </button>
      <div id="settings-close-hint" class="glyph-hint" popover="hint" aria-hidden="true">Close</div>
    </header>
    <div class="dialog-body">
      <sl-settings></sl-settings>
      <p class="settings-store-row head-row">
        <span class="head-name">Store</span>
        <span class="settings-store alternatives text-nowrap">${storeLabels}</span>
      </p>
      <lab-skills class="settings-skills"></lab-skills>
    </div>
  </dialog>`;
