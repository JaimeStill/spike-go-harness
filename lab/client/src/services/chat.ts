// The chat's service: the model the view shows, kept current from the API. It reads the sessions,
// then the thread open, then follows every session's events on the one stream, read through
// web-app-sdk's sseSequence from the sessions' cursor. The sequence resumes from its last cursor
// when the stream breaks. When the server refuses a cursor (unknown-cursor), as it does after a
// restart, or the sequence runs out of attempts, the stream is Reconnecting until the sessions and
// the thread open are read again, and the stream follows from the reread's cursor. A thread's read
// pairs with a cursor before its reply's first streamed text, so a reload in the middle of an
// answer shows the text so far. It also opens a session, starts one, sends a message, and continues
// an unfinished answer; a refusal is its `problem`, until the next action.

import type { Problem } from "@standards-lab/web-app-sdk/api.js";
import { UnknownCursorError } from "@standards-lab/web-app-sdk/events.js";
import type { Cursor } from "@standards-lab/web-app-sdk/events.js";
import { sseSequence } from "@standards-lab/web-app-sdk/events/sse.js";

import type { ChatAPI } from "./api.ts";
import { ChatModel } from "./model.ts";

/** How many tries in a row the sequence makes to keep its stream before it fails. */
export const ATTEMPTS = 3;

/** The milliseconds between tries, the sequence's and a reread's. */
export const DELAY = 1000;

const sleep = (ms: number, signal: AbortSignal) =>
  new Promise<void>((resolve) => {
    const timer = setTimeout(resolve, ms);
    signal.addEventListener("abort", () => (clearTimeout(timer), resolve()), { once: true });
  });

/** A problem's text, its detail, or its title when it has none. */
export const problemText = (problem: Problem): string => problem.detail ?? problem.title;

/** The chat's service over `api`. */
export class Chat extends EventTarget {
  readonly model = new ChatModel();
  readonly #api: ChatAPI;
  #problem = "";

  constructor(api: ChatAPI) {
    super();
    this.#api = api;
    this.model.addEventListener("change", () => this.dispatchEvent(new Event("change")));
  }

  /** The last action's refusal, empty when it had none. */
  get problem(): string {
    return this.#problem;
  }

  /** Reads the sessions and the session with `open`, then follows the stream until `signal`
   * aborts. */
  async start(open: string | undefined, signal: AbortSignal): Promise<void> {
    this.model.select(open);
    const events = sseSequence({
      client: this.#api.client,
      path: "events",
      attempts: ATTEMPTS,
      delay: DELAY,
    });
    let cursor = await this.#reread(signal);
    while (!signal.aborted && cursor !== undefined) {
      try {
        for await (const delivery of events.read({ after: cursor, signal })) {
          this.model.connection = "live";
          this.model.apply(delivery.event);
          cursor = delivery.cursor;
        }
        return;
      } catch (error) {
        if (signal.aborted) return;
        this.model.connection = "reconnecting";
        if (error instanceof UnknownCursorError) {
          cursor = await this.#reread(signal);
          continue;
        }
        await this.#reachable(signal);
      }
    }
  }

  /** Opens the session with `id`, undefined for a new session's empty thread, and reads it. */
  async select(id: string | undefined): Promise<void> {
    this.#refuse("");
    this.model.select(id);
    if (id === undefined) return;
    const read = await this.#api.read(id);
    if (read.ok) this.model.read(read.data);
    else this.#refuse(problemText(read.problem));
  }

  /** Sends `text` to the session open, or to a session it starts when none is open. Resolves
   * false, with the refusal as `problem`, when the API refuses either. */
  async send(text: string): Promise<boolean> {
    this.#refuse("");
    let id = this.model.open;
    if (id === undefined) {
      const created = await this.#api.create();
      if (!created.ok) return this.#refuse(problemText(created.problem));
      id = created.data.id;
      this.model.update(created.data);
      this.model.select(id);
    }
    const sent = await this.#api.send(id, text);
    if (!sent.ok) return this.#refuse(problemText(sent.problem));
    return true;
  }

  /** Continues the open session's unfinished answer. */
  async resume(): Promise<boolean> {
    this.#refuse("");
    const id = this.model.open;
    if (id === undefined) return false;
    const resumed = await this.#api.resume(id);
    if (!resumed.ok) return this.#refuse(problemText(resumed.problem));
    return true;
  }

  #refuse(problem: string): false {
    if (problem !== this.#problem) {
      this.#problem = problem;
      this.dispatchEvent(new Event("change"));
    }
    return false;
  }

  /** Reads the sessions, then the thread open, until both succeed or `signal` aborts, and resolves
   * to the sessions' cursor, the one to follow from. */
  async #reread(signal: AbortSignal): Promise<Cursor | undefined> {
    while (!signal.aborted) {
      const listing = await this.#api.list(signal);
      const open = this.model.open;
      const thread =
        listing.ok && open !== undefined ? await this.#api.read(open, signal) : undefined;
      if (listing.ok && (thread === undefined || thread.ok || thread.problem.status === 404)) {
        this.model.replace(listing.data);
        if (thread?.ok) {
          this.model.select(open);
          this.model.read(thread.data);
        } else if (thread) this.model.select(undefined);
        this.model.connection = "live";
        return listing.data.cursor;
      }
      this.model.connection = "reconnecting";
      await sleep(DELAY, signal);
    }
    return undefined;
  }

  /** Waits until the API answers the sessions' read, then marks the stream live again. */
  async #reachable(signal: AbortSignal): Promise<void> {
    while (!signal.aborted) {
      await sleep(DELAY, signal);
      if ((await this.#api.list(signal)).ok) {
        this.model.connection = "live";
        return;
      }
    }
  }
}
