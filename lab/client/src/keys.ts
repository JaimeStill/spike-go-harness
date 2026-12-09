// The app's own keys, beside the header's, which keys.js binds by each button's data-keys. In a
// composer, Enter sends and Shift+Enter adds a newline, and a key pressed while an input method
// composes does nothing; while the composer is busy, Enter hands its text to be queued, since the
// composer sends nothing then. Escape stops the running answer when no dialog is open: in the
// composer's field, here, and elsewhere through the foundation's register, which leaves Escape to
// a modal, the drawer's included, and lists it in Help.

import type { Composer } from "@standards-lab/web-components/composer.js";
import { register } from "@standards-lab/web-foundation/keys.js";

/** What Help calls Escape's binding. */
export const STOP_LABEL = "Stop the answer";

/** What a composer's keys do beyond the composer's own send(). */
export interface ComposerKeys {
  /** Takes the text Enter sends while the composer is busy. */
  queue(text: string): void;
  /** Stops the running answer, returning false when none runs. */
  stop(): boolean;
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
        if (!event.shiftKey && keys.stop()) event.preventDefault();
        return;
      }
      if (event.key !== "Enter" || event.shiftKey) return;
      event.preventDefault();
      if (!composer.busy) return composer.send();
      const text = composer.value;
      if (composer.disabled || text.trim() === "") return;
      composer.value = "";
      keys.queue(text);
    },
    { signal },
  );
}

/** Binds Escape outside a field to `stop` until `signal` aborts. */
export function bindStop(stop: () => boolean, signal: AbortSignal): void {
  const unbind = register("Escape", STOP_LABEL, () => void stop());
  signal.addEventListener("abort", unbind, { once: true });
}
