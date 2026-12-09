// The chat's service: the model the view shows, kept current from the API. It reads the sessions,
// then the thread open, then follows every session's events on the one stream, read through
// web-app-sdk's sseSequence from the sessions' cursor. The sequence resumes from its last cursor
// when the stream breaks. When the server refuses a cursor (unknown-cursor), as it does after a
// restart, or the sequence runs out of attempts, the stream is Reconnecting until the sessions and
// the thread open are read again, and the stream follows from the reread's cursor. A thread's read
// pairs with a cursor before its reply's first streamed text, so a reload in the middle of an
// answer shows the text so far. It also reads the model aliases, opens a session, starts one, sends
// a message, which waits to join the answer while one runs, continues an unfinished answer, stops
// a running one, and sends the decisions on the calls a session waits on; a refusal is its
// `problem`, until the next action. A message goes with the value of each answer setting
// (answer-settings.ts), each its setting's first value on each load and, for a setting reset per
// session, in each session opened; a select's value not among its options goes back to its first
// value once the aliases are read. The choices made so far
// on each session's waiting calls are kept here, by session and call, until they are sent; a
// reload loses them.

import type { Problem } from "@standards-lab/web-app-sdk/api.js";
import { UnknownCursorError } from "@standards-lab/web-app-sdk/events.js";
import type { Cursor } from "@standards-lab/web-app-sdk/events.js";
import { sseSequence } from "@standards-lab/web-app-sdk/events/sse.js";

import type { Choice } from "@standards-lab/web-components/call-decisions.js";

import { ANSWER_SETTINGS } from "../answer-settings.ts";
import type { AnswerSetting, SettingContext, SettingValue } from "../answer-settings.ts";
import type { ChatAPI, Decision, Message } from "./api.ts";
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
  #aliases: string[] = [];
  #settings: readonly AnswerSetting[] = [];
  #values = new Map<string, SettingValue>();
  #choices = new Map<string, ReadonlyMap<string, Choice>>();
  #deciding = false;

  constructor(api: ChatAPI, settings: readonly AnswerSetting[] = ANSWER_SETTINGS) {
    super();
    this.#api = api;
    this.settings = settings;
    this.model.addEventListener("change", () => this.dispatchEvent(new Event("change")));
  }

  /** The last action's refusal, empty when it had none. */
  get problem(): string {
    return this.#problem;
  }

  /** The model aliases a message may name, the preferred first; empty until they are read. */
  get aliases(): string[] {
    return this.#aliases;
  }

  /** What the answer settings' options and first values depend on. */
  get context(): SettingContext {
    return { aliases: this.#aliases };
  }

  /** The answer settings a message carries; a setting new to the list starts at its first value. */
  get settings(): readonly AnswerSetting[] {
    return this.#settings;
  }

  set settings(settings: readonly AnswerSetting[]) {
    this.#settings = settings;
    for (const key of this.#values.keys()) {
      if (!settings.some((s) => s.key === key)) this.#values.delete(key);
    }
    this.#settle();
    this.dispatchEvent(new Event("change"));
  }

  /** The value the next message sends for each answer setting, by its key. */
  get values(): ReadonlyMap<string, SettingValue> {
    return this.#values;
  }

  /** Sets the value the next message sends for the answer setting `key`. */
  set(key: string, value: SettingValue): void {
    if (!this.#settings.some((s) => s.key === key) || this.#values.get(key) === value) return;
    this.#values.set(key, value);
    this.dispatchEvent(new Event("change"));
  }

  /** The choices made so far on the open session's waiting calls, by each call's entry. */
  get choices(): ReadonlyMap<string, Choice> {
    return this.#choices.get(this.model.open ?? "") ?? new Map<string, Choice>();
  }

  /** Whether the decisions are being sent. */
  get deciding(): boolean {
    return this.#deciding;
  }

  /** Keeps `choice` as the choice on the open session's waiting call at `entry`. */
  choose(entry: string, choice: Choice): void {
    const id = this.model.open;
    if (id === undefined) return;
    this.#choices.set(id, new Map([...this.choices, [entry, choice]]));
    this.dispatchEvent(new Event("change"));
  }

  /** Sends the choices on the open session's waiting calls as its decisions, a denial with its note
   * and an approval for good where it can be. Resolves false, sending nothing, when a call has no
   * choice, and with the refusal as `problem` when the API refuses them. */
  async decide(): Promise<boolean> {
    const id = this.model.open;
    const pending = this.model.current?.state === "waiting" ? this.model.current.pending : [];
    if (id === undefined || !pending?.length || this.#deciding) return false;
    const choices = this.choices;
    const decisions: Decision[] = [];
    for (const call of pending) {
      const choice = choices.get(call.entry);
      if (choice?.decision === undefined) return false;
      const decision: Decision = { entry: call.entry, approve: choice.decision === "approve" };
      const note = choice.note.trim();
      if (!decision.approve && note !== "") decision.note = note;
      if (decision.approve && choice.always && call.always) decision.always = true;
      decisions.push(decision);
    }
    this.#refuse("");
    this.#deciding = true;
    this.dispatchEvent(new Event("change"));
    const decided = await this.#api.decide(id, decisions);
    this.#deciding = false;
    if (decided.ok) {
      this.#choices.delete(id);
      this.model.update(decided.data);
      return true;
    }
    this.dispatchEvent(new Event("change"));
    return this.#refuse(problemText(decided.problem));
  }

  /** Reads the model aliases, the sessions, and the session with `open`, then follows the stream
   * until `signal` aborts. */
  async start(open: string | undefined, signal: AbortSignal): Promise<void> {
    this.model.select(open);
    void this.#readAliases(signal);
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
    this.#reset("session");
    this.model.select(id);
    if (id === undefined) return;
    const read = await this.#api.read(id);
    if (read.ok) this.model.read(read.data);
    else this.#refuse(problemText(read.problem));
  }

  /** Sends `text` to the session open, or to a session it starts when none is open, with each
   * answer setting's value. While the session's answer runs, the message waits to join it.
   * Resolves false, with the refusal as `problem`, when the API refuses either. */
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
    const message: Message = { ...Object.fromEntries(this.#values), text };
    const sent = await this.#api.send(id, message);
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

  /** Stops the open session's running answer. Resolves false when none runs, or the API refuses. */
  async stop(): Promise<boolean> {
    const id = this.model.open;
    if (id === undefined || this.model.current?.state !== "running") return false;
    this.#refuse("");
    const stopped = await this.#api.stop(id);
    if (!stopped.ok) return this.#refuse(problemText(stopped.problem));
    return true;
  }

  #reset(reset: AnswerSetting["reset"]): void {
    let changed = false;
    for (const setting of this.#settings) {
      if (setting.reset !== reset) continue;
      const value = setting.initial(this.context);
      changed ||= this.#values.get(setting.key) !== value;
      this.#values.set(setting.key, value);
    }
    if (changed) this.dispatchEvent(new Event("change"));
  }

  #settle(): void {
    const context = this.context;
    for (const { key, control, initial } of this.#settings) {
      const value = this.#values.get(key);
      const kept =
        value !== undefined &&
        (control.kind === "toggle"
          ? typeof value === "boolean"
          : typeof value === "string" && control.options(context).includes(value));
      if (!kept) this.#values.set(key, initial(context));
    }
  }

  #refuse(problem: string): false {
    if (problem !== this.#problem) {
      this.#problem = problem;
      this.dispatchEvent(new Event("change"));
    }
    return false;
  }

  async #readAliases(signal: AbortSignal): Promise<void> {
    while (!signal.aborted) {
      const read = await this.#api.models(signal);
      if (read.ok) {
        this.#aliases = read.data.models;
        this.#settle();
        this.dispatchEvent(new Event("change"));
        return;
      }
      await sleep(DELAY, signal);
    }
  }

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
