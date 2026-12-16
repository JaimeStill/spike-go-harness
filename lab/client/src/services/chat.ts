// The chat's service: the model the view shows, kept current from the API. It reads the sessions,
// then the thread open, then follows every session's events on the one stream, read through
// web-app-sdk's sseSequence from the sessions' cursor. The sequence resumes from its last cursor
// when the stream breaks. When the server refuses a cursor (unknown-cursor), as it does after a
// restart, or the sequence runs out of attempts, the stream is Reconnecting until the sessions and
// the thread open are read again, and the stream follows from the reread's cursor. A thread's read
// pairs with a cursor before its reply's first streamed text, so a reload in the middle of an
// answer shows the text so far. It reads the model aliases ahead of the sessions, trying again
// beside them while the read fails. It also opens a session, starts one, sends a message with its
// images and clips, each read into a data URL first, an audio file converted to a clip (clips.ts),
// which waits to join the answer while one runs, continues an unfinished answer, stops a running
// one, reads a session's messages left unsent, whole, sends the decisions on the calls a session
// waits on, sends an edit of a person's message, forks a session from a message, opening the fork,
// moves the open session to a branch, and deletes the open session, leaving none open; a refusal is
// its `problem`, until the next action, and so is why a message whose skill couldn't be loaded came
// back. While a message with audio files is converted and sent, no other message or edit goes out,
// and Stop ends the conversion, sending nothing. When the stream moves the open session's branch,
// as a move or an edit does, it reads the session's thread again and dispatches `move`. It reads
// the open session's branches again whenever its summary changes, as when another session opens or
// the stream updates it, while it has one that isn't the current one, and its current branch's
// artifacts alike, while it has any. It saves a person's edit of one of them, the new version among
// the artifacts as the save resolves, ahead of the stream's word of it, and so is the newest one when
// the save is refused as stale. It saves a copy of a version as a new artifact alike. While the
// rules are watched, as while the Session settings dialog is open, it reads the open session's
// rules, again when another session opens and on each of the stream's updates of the open
// session, so a rule added on another page appears; a new session has none. It revokes one of
// them, dropping it once the API answers, and reads them again when the API knows no such rule.
// The open session's settings (session-settings.ts) are the service's, read with the session; a
// change is stored at once, shown before the service answers and rolled back when it refuses,
// and none is made while the session's answer runs or waits. Before a new session's first
// message, its settings start at each one's value in a new session and are kept here, then
// stored once the message starts the session. The choices made so far on each session's waiting
// calls are kept here, by session and call, until they are sent; a reload loses them.

import { UnknownCursorError } from "@standards-lab/web-app-sdk/events.js";
import type { Cursor } from "@standards-lab/web-app-sdk/events.js";
import { sseSequence } from "@standards-lab/web-app-sdk/events/sse.js";

import type { Result } from "@standards-lab/web-app-sdk/api.js";
import type { Choice } from "@standards-lab/web-components/call-decisions.js";

import { isAudio, readMedia } from "../attachments.ts";
import { SESSION_SETTINGS, settled } from "../session-settings.ts";
import { returnedText } from "../skills.ts";
import type {
  SessionSetting,
  SettingContext,
  SettingValue,
  SettingValues,
} from "../session-settings.ts";
import type {
  Alias,
  Artifact,
  Branch,
  ChatAPI,
  Decision,
  Message,
  Rule,
  Saved,
  Summary,
  Unsent,
  Versions,
} from "./api.ts";
import { SAVE_STALE } from "./api.ts";
import { DELAY, problemText, sleep } from "./calls.ts";
import { ChatModel, EVENT, otherBranches } from "./model.ts";

/** How many tries in a row the sequence makes to keep its stream before it fails. */
export const ATTEMPTS = 3;

/** The chat's service over `api`. */
export class Chat extends EventTarget {
  readonly model = new ChatModel();
  readonly #api: ChatAPI;
  #problem = "";
  #aliases: Alias[] = [];
  readonly #settings: readonly SessionSetting[] = SESSION_SETTINGS;
  #draft: SettingValues = {};
  #storing?: { id: string; values: SettingValues };
  #choices = new Map<string, ReadonlyMap<string, Choice>>();
  #deciding = false;
  #carrying?: { clips: number; abort: AbortController };
  #branches: readonly Branch[] = [];
  #branchesOf: Summary | undefined;
  #artifacts: readonly Versions[] | undefined = [];
  #artifactsOf: Summary | undefined;
  #artifactsRead = 0;
  #watching = false;
  #rules: readonly Rule[] | undefined;
  #rulesOf: string | undefined;
  #rulesRead = 0;

  constructor(api: ChatAPI) {
    super();
    this.#api = api;
    this.model.addEventListener("change", () => {
      this.#followBranches();
      this.#followArtifacts();
      if (this.#watching && this.model.open !== this.#rulesOf) void this.#readRules();
      this.dispatchEvent(new Event("change"));
    });
  }

  /** The open session's branches, the most recent activity first; empty while none but the
   * current one is there, or no session is open. */
  get branches(): readonly Branch[] {
    return this.#branches;
  }

  /** The artifacts on the open session's current branch, the last saved first; empty in a new
   * session, and undefined until they are read. */
  get artifacts(): readonly Versions[] | undefined {
    return this.model.open !== undefined && !this.model.current ? undefined : this.#artifacts;
  }

  /** Saves `bytes`, a person's edit of the version `from`, as the next version of its name in the
   * session with `id`, whether or not it is the one open. Resolves to the new version, then among
   * `artifacts` if its session is open, and the check's note; or to the refusal, which isn't
   * `problem`, since the edit shows it. The newest version that a refusal as stale names is then
   * among `artifacts` too. */
  async saveEdit(
    id: string,
    from: Artifact,
    bytes: Uint8Array<ArrayBuffer>,
  ): Promise<Result<Saved>> {
    const saved = await this.#api.saveEdit(id, from, new Blob([bytes]));
    if (saved.ok) this.#addVersion(id, saved.data.version);
    else if (saved.problem.type === SAVE_STALE && saved.problem.newest) {
      this.#addVersion(id, saved.problem.newest as Artifact);
    }
    return saved;
  }

  /** Saves a copy of the version `from` as version 1 of a new artifact, `name`, in the session with
   * `id`, whether or not it is the one open. Resolves as saveEdit does. */
  async saveCopy(id: string, from: Artifact, name: string): Promise<Result<Saved>> {
    const saved = await this.#api.saveCopy(id, from, name);
    if (saved.ok) this.#addVersion(id, saved.data.version);
    return saved;
  }

  /** The open session's own rules, in the order they were added; empty in a new session, and
   * undefined until they are read. */
  get rules(): readonly Rule[] | undefined {
    return this.#rulesOf === this.model.open ? this.#rules : undefined;
  }

  /** Starts reading the open session's rules, at once and as they change, or stops. */
  watchRules(watching: boolean): void {
    this.#watching = watching;
    if (watching) void this.#readRules();
  }

  /** Revokes the open session's rule with `rule`, dropping it from `rules` once the API answers.
   * Resolves false, reading the rules again, when the API knows no such rule, and with the refusal
   * as `problem` when it refuses otherwise. */
  async revoke(rule: string): Promise<boolean> {
    const id = this.model.open;
    if (id === undefined) return false;
    this.#refuse("");
    const revoked = await this.#api.revoke(id, rule);
    if (revoked.ok) {
      if (this.#rulesOf === id && this.#rules?.some((r) => r.id === rule)) {
        this.#rules = this.#rules.filter((r) => r.id !== rule);
        this.dispatchEvent(new Event("change"));
      }
      return true;
    }
    if (revoked.problem.status === 404) {
      await this.#readRules();
      return false;
    }
    return this.#refuse(problemText(revoked.problem));
  }

  /** The last action's refusal, empty when it had none. */
  get problem(): string {
    return this.#problem;
  }

  /** The model aliases a session's settings may name, the preferred first; empty until they are
   * read. */
  get aliases(): Alias[] {
    return this.#aliases;
  }

  /** What the session settings' options and values in a new session depend on. */
  get context(): SettingContext {
    return { aliases: this.#aliases };
  }

  /** The session settings. */
  get settings(): readonly SessionSetting[] {
    return this.#settings;
  }

  /** The open session's value of each setting, by its key; a value it lacks, or can't hold, is the
   * setting's value in a new session. */
  get values(): SettingValues {
    const open = this.model.open;
    let values = this.#draft;
    if (open !== undefined) {
      values =
        this.#storing?.id === open ? this.#storing.values : (this.model.current?.settings ?? {});
    }
    return settled(this.#settings, values, this.context);
  }

  /** Whether the open session's settings are locked, while its answer runs or waits. */
  get locked(): boolean {
    const state = this.model.current?.state;
    return state === "running" || state === "waiting";
  }

  /** Sets the open session's setting `key` to `value`, and stores the settings, showing them at
   * once. Resolves false, sending nothing, while they are locked, and with the refusal as `problem`,
   * the settings as they were, when the API refuses them. */
  async set(key: string, value: SettingValue): Promise<boolean> {
    if (!this.#settings.some((s) => s.key === key) || this.locked) return false;
    const values = { ...this.values, [key]: value };
    const id = this.model.open;
    if (id === undefined) {
      this.#draft = values;
      this.dispatchEvent(new Event("change"));
      return true;
    }
    this.#refuse("");
    const storing = { id, values };
    this.#storing = storing;
    this.dispatchEvent(new Event("change"));
    const stored = await this.#api.settings(id, values);
    if (this.#storing === storing) this.#storing = undefined;
    if (stored.ok) {
      this.model.update(stored.data);
      return true;
    }
    this.dispatchEvent(new Event("change"));
    return this.#refuse(problemText(stored.problem));
  }

  /** Whether a message with audio files is being converted or sent, while which no other goes
   * out. */
  get carrying(): boolean {
    return this.#carrying !== undefined;
  }

  /** How many audio files are being converted to clips, zero once they are. */
  get converting(): number {
    return this.#carrying?.clips ?? 0;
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

  /** Reads the model aliases, which the thread's captions need as its images first show, then the
   * sessions and the session with `open`, then follows the stream until `signal` aborts. */
  async start(open: string | undefined, signal: AbortSignal): Promise<void> {
    this.model.select(open);
    if (!(await this.#readAliases(signal))) void this.#retryAliases(signal);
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
          const { event } = delivery;
          if (this.model.apply(event)) {
            void this.#reload(signal);
            this.dispatchEvent(new Event("move"));
          }
          if (this.#watching && event.type === EVENT.updated && event.subject === this.model.open) {
            void this.#readRules();
          }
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

  /** Opens the session with `id`, undefined for a new session's empty thread, its settings each
   * one's value in a new session, and reads it. */
  async select(id: string | undefined): Promise<void> {
    this.#refuse("");
    this.#draft = {};
    this.model.select(id);
    if (id === undefined) return;
    const read = await this.#api.read(id);
    if (read.ok) this.model.read(read.data);
    else this.#refuse(problemText(read.problem));
  }

  /** Sends `text`, `files`, images and audio files, and the `skills` chosen for it, at most one by
   * its full name, to the session open, or to a session it starts when none is open, with the
   * settings chosen for it stored first, opened unless another was opened meanwhile. While the
   * session's answer runs, the message waits to join it. Resolves false, with the refusal as
   * `problem`, when a file can't be read or converted, nothing then sent, or when the API refuses
   * any of them; and with no problem, sending nothing, when stop() ends the conversion, or while
   * another message with audio files is being sent. */
  async send(
    text: string,
    files: readonly File[] = [],
    skills: readonly string[] = [],
  ): Promise<boolean> {
    if (this.#carrying) return false;
    const clips = files.filter(isAudio).length;
    if (clips === 0) return this.#send(text, files, skills);
    const carrying = { clips, abort: new AbortController() };
    this.#carrying = carrying;
    this.dispatchEvent(new Event("change"));
    try {
      return await this.#send(text, files, skills, carrying.abort.signal);
    } finally {
      this.#carrying = undefined;
      this.dispatchEvent(new Event("change"));
    }
  }

  async #send(
    text: string,
    files: readonly File[],
    skills: readonly string[],
    signal?: AbortSignal,
  ): Promise<boolean> {
    this.#refuse("");
    let id = this.model.open;
    const before = this.values;
    const message: Message = { text, ...(skills.length ? { skills } : {}) };
    if (files.length) {
      try {
        const { images, clips } = await readMedia(files, signal);
        if (images.length) message.images = images;
        if (clips.length) message.clips = clips;
        signal?.throwIfAborted();
      } catch (error) {
        return signal?.aborted ? false : this.#refuse((error as Error).message);
      }
      if (this.#carrying) {
        this.#carrying.clips = 0;
        this.dispatchEvent(new Event("change"));
      }
    }
    if (id === undefined) {
      const draft = this.model.open === undefined ? this.values : before;
      const created = await this.#api.create();
      if (!created.ok) return this.#refuse(problemText(created.problem));
      id = created.data.id;
      const chosen = settled(this.#settings, created.data.settings, this.context);
      const differs = Object.entries(draft).some(([key, value]) => chosen[key] !== value);
      const stored = differs ? await this.#api.settings(id, draft) : created;
      this.#draft = {};
      this.model.update(stored.ok ? stored.data : created.data);
      if (this.model.open === undefined) this.model.select(id);
      if (!stored.ok) return this.#refuse(problemText(stored.problem));
    }
    const sent = await this.#api.send(id, message);
    if (!sent.ok) return this.#refuse(problemText(sent.problem));
    return true;
  }

  /** Sends `text` in place of the text of the open session's person's message at `entry`, whose
   * images and clips the service keeps, with `skills` in place of its own, which starts an answer
   * from where that message's answer began. Resolves false, with the refusal as `problem`, when the
   * API refuses it, and with none, sending nothing, while one with audio files is being sent. */
  async edit(entry: string, text: string, skills: readonly string[] = []): Promise<boolean> {
    if (this.#carrying) return false;
    this.#refuse("");
    const id = this.model.open;
    if (id === undefined) return false;
    const edited = await this.#api.edit(id, {
      entry,
      text,
      ...(skills.length ? { skills } : {}),
    });
    if (!edited.ok) return this.#refuse(problemText(edited.problem));
    return true;
  }

  /** Forks the open session from its message at `entry` and opens the fork. Resolves false, with
   * the refusal as `problem`, when the API refuses it. */
  async fork(entry: string): Promise<boolean> {
    this.#refuse("");
    const id = this.model.open;
    if (id === undefined) return false;
    const forked = await this.#api.fork(id, { entry });
    if (!forked.ok) return this.#refuse(problemText(forked.problem));
    this.model.update(forked.data);
    await this.select(forked.data.id);
    return true;
  }

  /** Deletes the session with `id`, the open one, which leaves none open. Resolves false, with
   * the refusal as `problem`, when the API refuses it, the session kept open. */
  async remove(id: string): Promise<boolean> {
    this.#refuse("");
    const removed = await this.#api.remove(id);
    if (!removed.ok) return this.#refuse(problemText(removed.problem));
    this.#choices.delete(id);
    this.model.remove(id);
    return true;
  }

  /** Moves the open session to the branch whose last entry is `entry`; the stream's update then
   * reads its thread again. Resolves false, sending nothing, unless its answer is done, and with
   * the refusal as `problem` when the API refuses it. */
  async move(entry: string): Promise<boolean> {
    const id = this.model.open;
    if (id === undefined || this.model.current?.state !== "done") return false;
    this.#refuse("");
    const moved = await this.#api.move(id, { entry });
    if (!moved.ok) return this.#refuse(problemText(moved.problem));
    return true;
  }

  /** The messages left unsent in the session with `id`, whole, in the order its summary has them.
   * Resolves undefined, with the refusal as `problem`, when the API refuses the read. */
  async unsent(id: string): Promise<Unsent[] | undefined> {
    const read = await this.#api.unsent(id);
    if (read.ok) return read.data.messages;
    this.#refuse(problemText(read.problem));
    return undefined;
  }

  /** Sets `problem` to why those of `messages` whose skill couldn't be loaded came back, leaving it
   * as it is when there are none. */
  cameBack(messages: readonly Unsent[]): void {
    const text = returnedText(messages);
    if (text) this.#refuse(text);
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

  /** Stops the open session's running answer, and the conversion of a message's audio files, whose
   * send() then resolves false. Resolves false when no answer runs, or the API refuses. */
  async stop(): Promise<boolean> {
    this.#carrying?.abort.abort();
    const id = this.model.open;
    if (id === undefined || this.model.current?.state !== "running") return false;
    this.#refuse("");
    const stopped = await this.#api.stop(id);
    if (!stopped.ok) return this.#refuse(problemText(stopped.problem));
    return true;
  }

  #refuse(problem: string): false {
    if (problem !== this.#problem) {
      this.#problem = problem;
      this.dispatchEvent(new Event("change"));
    }
    return false;
  }

  #followBranches(): void {
    const current = this.model.current;
    if (current === this.#branchesOf) return;
    this.#branchesOf = current;
    if (current === undefined || otherBranches(current) === 0) {
      if (this.#branches.length) this.#branches = [];
      return;
    }
    void this.#readBranches(current);
  }

  async #readBranches(summary: Summary): Promise<void> {
    const read = await this.#api.branches(summary.id);
    if (this.#branchesOf !== summary) return;
    if (!read.ok) {
      this.#refuse(problemText(read.problem));
      return;
    }
    this.#branches = read.data.branches;
    this.dispatchEvent(new Event("change"));
  }

  #followArtifacts(): void {
    const current = this.model.current;
    const before = this.#artifactsOf;
    if (current === before) return;
    this.#artifactsOf = current;
    if (!current?.artifacts) {
      this.#artifacts = [];
      return;
    }
    if (current.id !== before?.id) this.#artifacts = undefined;
    void this.#readArtifacts(current);
  }

  #addVersion(id: string, version: Artifact): void {
    const current = this.model.current;
    if (current?.id !== id) return;
    const { name, url } = version;
    const artifacts = this.#artifacts;
    const versions = artifacts?.find((a) => a.name === name)?.versions ?? [];
    if (artifacts && !versions.some((v) => v.url === url)) {
      const others = artifacts.filter((a) => a.name !== name);
      this.#artifacts = [{ name, versions: [version, ...versions] }, ...others];
      this.dispatchEvent(new Event("change"));
    }
    void this.#readArtifacts(current);
  }

  async #readArtifacts(summary: Summary): Promise<void> {
    const reading = (this.#artifactsRead += 1);
    const read = await this.#api.artifacts(summary.id);
    if (this.#artifactsOf !== summary || reading !== this.#artifactsRead) return;
    if (!read.ok) {
      this.#refuse(problemText(read.problem));
      return;
    }
    this.#artifacts = read.data.artifacts;
    this.dispatchEvent(new Event("change"));
  }

  async #readRules(): Promise<void> {
    const id = this.model.open;
    const read = (this.#rulesRead += 1);
    if (id === undefined) {
      this.#rulesOf = undefined;
      this.#rules = [];
      this.dispatchEvent(new Event("change"));
      return;
    }
    if (this.#rulesOf !== id) {
      this.#rulesOf = id;
      this.#rules = undefined;
    }
    const listed = await this.#api.rules(id);
    if (read !== this.#rulesRead) return;
    if (!listed.ok) {
      this.#refuse(problemText(listed.problem));
      return;
    }
    this.#rules = listed.data.rules;
    this.dispatchEvent(new Event("change"));
  }

  async #reload(signal: AbortSignal): Promise<void> {
    const id = this.model.open;
    if (id === undefined) return;
    const read = await this.#api.read(id, signal);
    if (read.ok) this.model.read(read.data);
    else if (!signal.aborted) this.#refuse(problemText(read.problem));
  }

  async #readAliases(signal: AbortSignal): Promise<boolean> {
    const read = await this.#api.models(signal);
    if (!read.ok) return false;
    this.#aliases = read.data.models;
    this.dispatchEvent(new Event("change"));
    return true;
  }

  async #retryAliases(signal: AbortSignal): Promise<void> {
    while (!signal.aborted) {
      await sleep(DELAY, signal);
      if (await this.#readAliases(signal)) return;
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
