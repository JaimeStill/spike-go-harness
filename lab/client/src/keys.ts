// The app's own keys, beside the header's, which keys.js binds by each button's data-keys. In a
// composer, Enter sends and Shift+Enter adds a newline, and a key pressed while an input method
// composes does nothing; while the composer is busy, Enter hands its text, its attached files, and
// its chosen command to be queued, since the composer sends nothing then, a command alone included.
// The keys the composer's open list of commands uses never get here. Escape cancels the running
// operation when no dialog is open, the edit of a message, or else the running answer and the
// conversion of a message's audio files: in the composer's field, here, and elsewhere through the
// foundation's register, which leaves Escape to a modal, the drawer's included, and lists it in
// Help. No key reaches a thread's item.

import type { Command, Composer } from "@standards-lab/web-components/composer.js";
import { register } from "@standards-lab/web-foundation/keys.js";

/** What Help calls Escape's binding. */
export const CANCEL_LABEL = "Stop the answer or cancel the edit";

/** What a composer's keys do beyond the composer's own send(). */
export interface ComposerKeys {
  /** Takes the text, the files, and the chosen command, a list of at most one, Enter sends while
   * the composer is busy. */
  queue(text: string, files: File[], chosen: readonly Command[]): void;
  /** Cancels the running operation, the edit, or else the answer and a conversion, returning false
   * when none runs. */
  cancel(): boolean;
}

/** Binds a composer's keys until `signal` aborts. */
export function bindComposer(composer: Composer, keys: ComposerKeys, signal: AbortSignal): void {
  composer.addEventListener(
    "keydown",
    (event) => {
      if (event.isComposing || event.keyCode === 229) return;
      if (!(event.composedPath()[0] instanceof HTMLTextAreaElement)) return;
      if (event.altKey || event.ctrlKey || event.metaKey) return;
      if (event.key === "Escape") {
        if (!event.shiftKey && keys.cancel()) event.preventDefault();
        return;
      }
      if (event.key !== "Enter" || event.shiftKey) return;
      event.preventDefault();
      if (!composer.busy) return composer.send();
      const { value: text, chosen } = composer;
      if (composer.disabled || (text.trim() === "" && !chosen.length)) return;
      const files = [...composer.files];
      composer.value = "";
      composer.files = [];
      composer.chosen = [];
      keys.queue(text, files, chosen);
    },
    { signal },
  );
}

/** Binds Escape outside a field to `cancel` until `signal` aborts. */
export function bindCancel(cancel: () => boolean, signal: AbortSignal): void {
  const unbind = register("Escape", CANCEL_LABEL, () => void cancel());
  signal.addEventListener("abort", unbind, { once: true });
}
