// The app's own keys, beside the header's, which keys.js binds by each button's data-keys: in a
// composer, Enter sends and Shift+Enter adds a newline, and a key pressed while an input method
// composes does neither.

import type { Composer } from "@standards-lab/web-components/composer.js";

/** Binds a composer's keys until `signal` aborts: Enter calls the composer's send(). */
export function bindComposer(composer: Composer, signal: AbortSignal): void {
  composer.addEventListener(
    "keydown",
    (event) => {
      if (event.isComposing || event.keyCode === 229) return;
      if (!(event.composedPath()[0] instanceof HTMLTextAreaElement)) return;
      if (event.key !== "Enter" || event.shiftKey || event.altKey || event.ctrlKey || event.metaKey)
        return;
      event.preventDefault();
      composer.send();
    },
    { signal },
  );
}
