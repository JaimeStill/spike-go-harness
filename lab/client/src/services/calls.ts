// What the services share of their calls: a problem's text, and the wait between tries.

import type { Problem } from "@standards-lab/web-app-sdk/api.js";

/** The milliseconds between tries, the event sequence's and a reread's. */
export const DELAY = 1000;

/** Resolves after `ms` milliseconds, or once `signal` aborts. */
export const sleep = (ms: number, signal?: AbortSignal): Promise<void> =>
  new Promise((resolve) => {
    const timer = setTimeout(resolve, ms);
    signal?.addEventListener("abort", () => (clearTimeout(timer), resolve()), { once: true });
  });

/** A problem's text, its detail, or its title when it has none. */
export const problemText = (problem: Problem): string => problem.detail ?? problem.title;
