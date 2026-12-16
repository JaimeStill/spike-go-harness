// A fixture of the lab's chat API under /api/, for the browser tier: the model aliases, the skills,
// each read of them answered once the hold a case sets is released, or refused with the problem it
// sets, sessions and threads a case sets, the reads and writes the client sends, and the event
// stream, each event a CloudEvents JSON document whose SSE id is its cursor, the fixture's epoch
// and its number. A session's settings PUT are stored and published as the lab does, refused while
// its answer runs or waits. A case publishes events as the server would, and restart() starts a new
// epoch and drops every open stream, so a cursor from before it is refused with the unknown-cursor
// problem, as the lab refuses one after a restart. An edit is answered 202, refused unless the
// session's answer is done, and a fork 201 with a new session, its thread the source's up to the
// entry, published as the lab does. A session's branches are those a case sets; a move is refused
// unless the session's answer is done, and otherwise sets its last entry, its thread to the one a
// case set for that entry, if any, and the current branch, published as the lab does, and answered
// 200. A deletion is refused with a 409 while the session's answer runs, and otherwise drops the
// session and its thread, published as the lab does, and is answered 204. A session's rules are
// those a case sets, in order, each read answered once the hold a case sets is released; a
// revocation drops the rule, published as the lab does, and is answered 204 in any state, or 404
// for a rule the session doesn't hold, or the problem a case sets. A session's unsent messages are
// those a case leaves, read whole, or refused with the problem a case sets, and evict() drops the
// events published so far, so a cursor before the next is refused with the unknown-cursor problem,
// as the lab refuses one whose events its budget dropped. A session's artifacts are those a case
// sets, each read answered once the hold a case sets is released, and its stored files, by their
// path under /api/, are answered with the headers the lab gives them, or as missing, each once its
// own hold is released, and the page of one that has it alike, or refused with a 422. A person's
// edit of an artifact is refused as the lab refuses one, with the problem's type and the words it
// uses, while the session's answer isn't done, for a name the current branch lacks, and for a
// version that isn't its newest, or with the problem a case sets; otherwise it is stored as the
// next version, published as the lab does, and answered 201, with the note a case sets, once the
// hold it sets is released. A copy of a version is refused, held, stored, and answered alike, as
// version 1 of the name it gives, and is refused for a version that isn't on the current branch, a
// name that is taken or isn't allowed, and a version whose bytes are missing. Every request is
// logged with its Last-Event-ID.

import type { IncomingMessage, ServerResponse } from "node:http";

import type {
  Alias,
  Artifact,
  Branch,
  Item,
  Rule,
  Skill,
  SkillList,
  Summary,
  Unsent,
  Versions,
} from "../../../src/services/api.ts";

/** A request the fixture answered: its method, its path with its query, the Last-Event-ID it
 * carried, the body it sent, and the status it was answered with. */
export interface Logged {
  method: string;
  path: string;
  lastEventId?: string;
  body?: unknown;
  status: number;
}

/** A stored file: its media type and its bytes, or, with `missing`, the detail of the problem the
 * lab answers for bytes it no longer has; `hold` is what its read waits on before it answers.
 * `page` is the page the lab makes of it, if its type has one. */
export interface Stored {
  type: string;
  body: string | Uint8Array<ArrayBuffer>;
  missing?: string;
  hold?: Promise<void>;
  page?: MadePage;
}

/** A page the lab makes of a stored file: its HTML, or `refused`, the detail of the problem it
 * answers for a page it can't make; `hold` is what its read waits on before it answers. */
export interface MadePage {
  html?: string;
  refused?: string;
  hold?: Promise<void>;
}

const INLINE = /^(image\/(png|jpeg|gif|webp)|audio\/(wav|mpeg))$/;

const UNKNOWN_CURSOR = "urn:standards-lab:problem:unknown-cursor";

/** The alias `name`, whose model takes no images or audio, with no capability model, with `fields`
 * over it. */
export const alias = (name: string, fields: Partial<Alias> = {}): Alias => ({
  name,
  images: false,
  audio: false,
  images_covered: false,
  audio_covered: false,
  ...fields,
});

const PAGES = "Writes an HTML page or an SVG that the lab's artifact viewer can show.";

/** The skill with the full name `name`, which both the model and people may run, with `fields` over
 * it. */
export const skill = (name: string, description: string, fields: Partial<Skill> = {}): Skill => ({
  name,
  description,
  people_only: false,
  model_only: false,
  ...fields,
});

const SAVE_PROBLEM = "urn:harness-lab:problem:";

const isName = (name: string): boolean =>
  name !== "." &&
  name !== ".." &&
  !/[/\\\p{Cc}]/u.test(name) &&
  Buffer.byteLength(name) >= 1 &&
  Buffer.byteLength(name) <= 255;

const BUSY: Record<string, string> = {
  running: "An answer is running. Save once it ends.",
  waiting: "The session waits on your decisions. Make them, then save once the answer ends.",
  unfinished: "The last answer was cut off. Continue it, then save once it ends.",
};

/** The fixture. */
export class FixtureAPI {
  /** The sessions, in any order; the listing sends them newest first. */
  sessions: Summary[] = [];
  /** Each session's committed items, by id. */
  threads = new Map<string, Item[]>();
  /** Every request answered, in order. */
  readonly log: Logged[] = [];
  /** Each session's branches, by id, the most recent activity first. */
  branches = new Map<string, Branch[]>();
  /** The thread a move to each branch's last entry gives its session, by that entry. */
  branchThreads = new Map<string, Item[]>();
  /** The artifacts on each session's current branch, by id, the last saved first. */
  artifacts = new Map<string, Versions[]>();
  /** What each read of a session's artifacts waits on before it answers. */
  holdArtifacts?: Promise<void>;
  /** The stored files, by their path under /api/. */
  files = new Map<string, Stored>();
  /** The bytes of each edit of an artifact received, in order. */
  readonly edits: Buffer[] = [];
  /** What each edit or copy of an artifact waits on before it answers. */
  holdSave?: Promise<void>;
  /** The note an edit or a copy of an artifact is saved with. */
  saveNote?: string;
  /** What an edit or a copy of an artifact answers in place of 201: a problem of this status, of
   * the type whose suffix is `type` if any, with no detail when it has none. */
  refuseSave?: { status: number; type?: string; detail?: string };
  /** What an edit answers in place of 202: a problem of this status. */
  refuseEdit?: { status: number; detail: string };
  /** Each session's messages left unsent, whole, by id. */
  unsent = new Map<string, Unsent[]>();
  /** Each session's own rules, by id, in the order they were added. */
  rules = new Map<string, Rule[]>();
  /** What each read of a session's rules waits on before it answers. */
  holdRules?: Promise<void>;
  /** What a revocation answers in place of 204: a problem of this status. */
  refuseRevoke?: { status: number; detail: string };
  /** The model aliases the models read lists, agent taking no images or audio and frontier images
   * alone, with no capability model, unless a case sets its own. */
  models: Alias[] = [alias("agent"), alias("frontier", { images: true })];
  /** What the skills read lists, the lab's own skill alone unless a case sets its own. */
  skills: SkillList = { skills: [skill("harness-lab:artifact-page", PAGES)], faults: [] };
  /** What each read of the skills waits on before it answers. */
  holdSkills?: Promise<void>;
  /** What a read of the skills answers in place of 200: a problem of this status. */
  refuseSkills?: { status: number; detail: string };
  /** What the models read waits on before it answers. */
  holdModels?: Promise<void>;
  /** What a message's or a continue's POST answers in place of 202: a problem of this status. */
  refuse?: { status: number; detail: string };
  /** What a settings PUT answers in place of 200: a problem of this status. */
  refuseSettings?: { status: number; detail: string };
  /** What an unsent read answers in place of 200: a problem of this status. */
  refuseUnsent?: { status: number; detail: string };
  /** The cursor the reads pair with in place of the last event's, as the lab's thread read gives
   * the one before its streaming reply's first text. */
  readCursor?: string;

  #epoch = 1;
  #events: { seq: number; data: string }[] = [];
  #evicted = 0;
  #streams = new Set<ServerResponse>();
  #created = 0;

  /** The cursor of the last event published, the one a read pairs with. */
  get cursor(): string {
    return `${this.#epoch}.${this.#events.at(-1)?.seq ?? this.#evicted}`;
  }

  /** Publishes an event of `type` about the session `subject` with `data`, to every open stream,
   * and returns its cursor. */
  publish(type: string, subject: string, data: unknown): string {
    const seq = (this.#events.at(-1)?.seq ?? this.#evicted) + 1;
    const id = `${this.#epoch}.${seq}`;
    const doc = JSON.stringify({
      specversion: "1.0",
      id,
      source: "/harness-lab",
      type,
      subject,
      datacontenttype: "application/json",
      time: new Date().toISOString(),
      data,
    });
    this.#events.push({ seq, data: doc });
    for (const stream of this.#streams) stream.write(`id: ${id}\ndata: ${doc}\n\n`);
    return id;
  }

  /** Sets a session's summary, adding the session, and publishes it as the lab does. */
  update(summary: Summary): void {
    this.sessions = [...this.sessions.filter(({ id }) => id !== summary.id), summary];
    this.publish("lab.session.updated", summary.id, summary);
  }

  /** Leaves `messages` unsent in the session `summary`, whose unsent are then their counts, and
   * publishes it as the lab does. */
  leave(summary: Summary, messages: Unsent[]): void {
    this.unsent.set(summary.id, messages);
    this.update({
      ...summary,
      unsent: messages.map(({ text, images = [], clips = [], skills, reason }) => ({
        text,
        ...(skills ? { skills } : {}),
        ...(reason ? { reason } : {}),
        ...(images.length ? { images: images.length } : {}),
        ...(clips.length ? { clips: clips.length } : {}),
      })),
    });
  }

  /** Drops every event published so far from what a stream resumes after, and ends every open
   * stream. */
  evict(): void {
    this.#evicted = this.#events.at(-1)?.seq ?? this.#evicted;
    this.#events = [];
    for (const stream of this.#streams) stream.destroy();
    this.#streams.clear();
  }

  /** Starts a new epoch, with no events, and ends every open stream. */
  restart(): void {
    this.#epoch += 1;
    this.#events = [];
    this.#evicted = 0;
    for (const stream of this.#streams) stream.destroy();
    this.#streams.clear();
  }

  /** The name of the artifact whose version is served at `url`, undefined for none. */
  nameOf(url: string): string | undefined {
    const listed = [...this.artifacts.values()].flat().flatMap(({ versions }) => versions);
    const linked = [...this.threads.values()]
      .flat()
      .flatMap((item) => (item.type === "function_call_output" ? (item.artifacts ?? []) : []));
    return listed.find((v) => v.url === url)?.name ?? linked.find(({ href }) => href === url)?.name;
  }

  /** Stores `body` as the version after `newest`, saved by a person, as the last entry of
   * `summary`'s session, and publishes it as the lab does. */
  saveVersion(summary: Summary, newest: Artifact, body: Uint8Array<ArrayBuffer>): Artifact {
    return this.#store(summary, newest, newest.version + 1, body);
  }

  #store(
    summary: Summary,
    { name, media_type }: Pick<Artifact, "name" | "media_type">,
    number: number,
    body: Uint8Array<ArrayBuffer>,
  ): Artifact {
    const { id } = summary;
    this.#created += 1;
    const entry = `entry-edit-${this.#created}`;
    const path = `sessions/${id}/entries/${entry}/artifacts/0`;
    this.files.set(path, { type: media_type, body });
    const version: Artifact = {
      entry,
      index: 0,
      name,
      version: number,
      media_type,
      size: body.length,
      saved_by: "user",
      url: `/api/${path}`,
    };
    const lists = this.artifacts.get(id) ?? [];
    const versions = lists.find((a) => a.name === name)?.versions ?? [];
    this.artifacts.set(id, [
      { name, versions: [version, ...versions] },
      ...lists.filter((a) => a.name !== name),
    ]);
    const call = { call_id: `edit_${this.#created}`, name: "save_artifact", arguments: "{}" };
    const items: Item[] = [
      { type: "function_call", id: `${entry}-call`, status: "completed", ...call },
      {
        type: "function_call_output",
        id: entry,
        call_id: call.call_id,
        output: "Saved.",
        outcome: "User",
        artifacts: [{ name, version: version.version, href: version.url }],
      },
    ];
    this.threads.set(id, [...(this.threads.get(id) ?? []), ...items]);
    this.publish("lab.items.appended", id, { items });
    this.update({ ...summary, last: entry, artifacts: this.artifacts.get(id)?.length ?? 0 });
    return version;
  }

  /** How many event streams are open. */
  get streams(): number {
    return this.#streams.size;
  }

  /** The handler serveBuild offers every request; it claims those under /api/. */
  readonly handler = async (request: IncomingMessage, response: ServerResponse) => {
    const url = new URL(request.url ?? "/", "http://host");
    if (!url.pathname.startsWith("/api/")) return false;
    const path = url.pathname.slice("/api/".length);
    const method = request.method ?? "GET";
    const lastEventId = request.headers["last-event-id"] as string | undefined;
    let body: unknown;
    const chunks: Buffer[] = [];
    for await (const chunk of request) chunks.push(chunk as Buffer);
    const edited = /^sessions\/([^/]+)\/entries\/([^/]+)\/artifacts\/(\d+)\/edits$/.exec(path);
    const copied = /^sessions\/([^/]+)\/entries\/([^/]+)\/artifacts\/(\d+)\/copies$/.exec(path);
    const raw = Buffer.concat(chunks);
    if (edited) body = raw.toString("utf8");
    else if (chunks.length) body = JSON.parse(raw.toString("utf8"));
    const answer = (status: number, data?: unknown, type = "application/json") => {
      this.log.push({ method, path: path + url.search, lastEventId, body, status });
      response.writeHead(status, { "content-type": type, "cache-control": "no-store" });
      response.end(data === undefined ? undefined : JSON.stringify(data));
      return true;
    };
    const problem = (status: number, detail?: string, type = "about:blank", extras = {}) =>
      answer(
        status,
        { type, status, title: "Refused", detail, ...extras },
        "application/problem+json",
      );
    const saving = edited ?? copied;
    if (method === "POST" && saving) {
      const id = saving[1] ?? "";
      const refused = (status: number, type: string, detail?: string, extras = {}) =>
        problem(status, detail, `${SAVE_PROBLEM}save-${type}`, extras);
      if (edited) this.edits.push(raw);
      await this.holdSave;
      const summary = this.sessions.find((s) => s.id === id);
      const source = path.replace(/\/(edits|copies)$/, "");
      const url = `/api/${source}`;
      const name = this.nameOf(url);
      if (!summary || name === undefined) return problem(404, "No such artifact.");
      if (this.refuseSave) {
        const { status, type, detail } = this.refuseSave;
        return type ? refused(status, type, detail) : problem(status, detail);
      }
      if (summary.state !== "done") return refused(409, "busy", BUSY[summary.state]);
      const versions = this.artifacts.get(id)?.find((a) => a.name === name)?.versions ?? [];
      const newest = versions[0];
      if (!newest || (copied && !versions.some((v) => v.url === url))) {
        return refused(
          409,
          "not-on-branch",
          "The session's current branch doesn't have this version. Switch to the branch that has it, then save.",
        );
      }
      const noted = this.saveNote ? { note: this.saveNote } : {};
      if (copied) {
        const { name: to } = body as { name: string };
        const from = this.files.get(source);
        if (!isName(to)) return refused(422, "name", "That name can't be used.");
        if (this.artifacts.get(id)?.some((a) => a.name === to)) {
          return refused(
            409,
            "name-taken",
            "An artifact here already has that name. Choose another.",
          );
        }
        if (!from || from.missing !== undefined) {
          return refused(404, "missing", "The version's file is missing, so it can't be copied.");
        }
        const bytes = new Uint8Array(Buffer.from(from.body));
        const version = this.#store(summary, { name: to, media_type: from.type }, 1, bytes);
        return answer(201, { version, ...noted });
      }
      if (newest.url !== url) {
        return refused(
          409,
          "stale",
          `The edit didn't begin from the newest version, which is version ${newest.version}.`,
          { newest },
        );
      }
      const version = this.saveVersion(summary, newest, new Uint8Array(raw));
      return answer(201, { version, ...noted });
    }

    if (method === "GET" && path === "events") {
      let after = 0;
      if (lastEventId !== undefined) {
        const [epoch, seq] = lastEventId.split(".").map(Number);
        const last = this.#events.at(-1)?.seq ?? this.#evicted;
        if (epoch !== this.#epoch || !(seq >= this.#evicted && seq <= last)) {
          return problem(400, `unknown cursor ${lastEventId}`, UNKNOWN_CURSOR);
        }
        after = seq;
      }
      this.log.push({ method, path, lastEventId, status: 200 });
      response.writeHead(200, { "content-type": "text/event-stream", "cache-control": "no-store" });
      response.flushHeaders();
      for (const e of this.#events) {
        if (e.seq > after) response.write(`id: ${this.#epoch}.${e.seq}\ndata: ${e.data}\n\n`);
      }
      this.#streams.add(response);
      response.on("close", () => this.#streams.delete(response));
      return true;
    }
    if (method === "GET" && path === "models") {
      await this.holdModels;
      return answer(200, { models: this.models });
    }
    if (method === "GET" && path === "skills") {
      await this.holdSkills;
      if (this.refuseSkills) return problem(this.refuseSkills.status, this.refuseSkills.detail);
      return answer(200, this.skills);
    }
    if (method === "GET" && path === "sessions") {
      const sessions = [...this.sessions].sort((a, b) => (a.id < b.id ? 1 : -1));
      return answer(200, { sessions, cursor: this.readCursor ?? this.cursor });
    }
    const file = this.files.get(path);
    if (method === "GET" && file) {
      await file.hold;
      if (file.missing !== undefined) return problem(404, file.missing);
      this.log.push({ method, path, status: 200 });
      response.writeHead(200, {
        "content-type": file.type,
        "content-length": Buffer.byteLength(file.body),
        "cache-control": "private, max-age=31536000, immutable",
        "x-content-type-options": "nosniff",
        "content-security-policy": "sandbox; default-src 'none'",
        ...(INLINE.test(file.type) ? {} : { "content-disposition": "attachment" }),
      });
      response.end(file.body);
      return true;
    }
    const made = this.files.get(path.replace(/\/page$/, ""))?.page;
    if (method === "GET" && path.endsWith("/page") && made) {
      await made.hold;
      if (made.refused !== undefined) return problem(422, made.refused);
      this.log.push({ method, path, status: 200 });
      response.writeHead(200, {
        "content-type": "text/html; charset=utf-8",
        "cache-control": "no-store",
        "x-content-type-options": "nosniff",
        "content-security-policy": "sandbox; default-src 'none'",
        "content-disposition": "attachment",
      });
      response.end(made.html);
      return true;
    }
    const ruled = /^sessions\/([^/]+)\/rules(?:\/([^/]+))?$/.exec(path);
    if (ruled) {
      const id = decodeURIComponent(ruled[1] ?? "");
      const summary = this.sessions.find((s) => s.id === id);
      if (!summary) return problem(404, "No session has that id.");
      const held = this.rules.get(id) ?? [];
      if (method === "GET" && ruled[2] === undefined) {
        await this.holdRules;
        return answer(200, { rules: this.rules.get(id) ?? [] });
      }
      if (method === "DELETE" && ruled[2] !== undefined) {
        if (this.refuseRevoke) return problem(this.refuseRevoke.status, this.refuseRevoke.detail);
        const rule = decodeURIComponent(ruled[2]);
        if (!held.some((r) => r.id === rule)) {
          return problem(404, "chat: no rule in force in the session's scope has that id");
        }
        this.rules.set(
          id,
          held.filter((r) => r.id !== rule),
        );
        this.update(summary);
        return answer(204);
      }
    }
    const one =
      /^sessions\/([^/]+)(?:\/(messages|continue|stop|decisions|settings|edits|forks|branches|move|unsent|artifacts))?$/.exec(
        path,
      );
    if (method === "POST" && path === "sessions") {
      this.#created += 1;
      const summary: Summary = {
        id: `01a00000-0000-7000-8000-${String(900000000000 + this.#created)}`,
        title: "",
        state: "done",
        activity: new Date().toISOString(),
        waiting: 0,
        settings: { model: this.models[0]?.name ?? "", network: false },
        branches: 0,
        artifacts: 0,
      };
      this.update(summary);
      this.threads.set(summary.id, []);
      return answer(201, summary);
    }
    if (one) {
      const id = decodeURIComponent(one[1] ?? "");
      const summary = this.sessions.find((s) => s.id === id);
      if (!summary) return problem(404, "No session has that id.");
      if (method === "DELETE" && !one[2]) {
        if (summary.state === "running") {
          return problem(409, "chat: the session's answer is running");
        }
        this.sessions = this.sessions.filter((s) => s.id !== id);
        this.threads.delete(id);
        this.publish("lab.session.deleted", id, { id });
        return answer(204);
      }
      if (method === "GET" && !one[2]) {
        const items = this.threads.get(id) ?? [];
        return answer(200, { session: summary, items, cursor: this.readCursor ?? this.cursor });
      }
      if (method === "PUT" && one[2] === "settings") {
        if (this.refuseSettings) {
          return problem(this.refuseSettings.status, this.refuseSettings.detail);
        }
        if (summary.state === "running" || summary.state === "waiting") {
          return problem(409, "chat: the session's answer is running");
        }
        const stored = { ...summary, settings: body as Summary["settings"] };
        this.update(stored);
        return answer(200, stored);
      }
      if (method === "GET" && one[2] === "unsent") {
        if (this.refuseUnsent) return problem(this.refuseUnsent.status, this.refuseUnsent.detail);
        return answer(200, { messages: this.unsent.get(id) ?? [] });
      }
      if (method === "GET" && one[2] === "branches") {
        return answer(200, { branches: this.branches.get(id) ?? [] });
      }
      if (method === "GET" && one[2] === "artifacts") {
        const artifacts = this.artifacts.get(id) ?? [];
        await this.holdArtifacts;
        return answer(200, { artifacts });
      }
      if (method === "POST" && one[2] === "move") {
        if (summary.state !== "done") return problem(409, "chat: the session's answer is running");
        const { entry } = body as { entry: string };
        const branches = this.branches.get(id) ?? [];
        if (!branches.some((b) => b.last === entry))
          return problem(400, "chat: no branch ends there");
        this.branches.set(
          id,
          branches.map((b) => ({ ...b, current: b.last === entry })),
        );
        const thread = this.branchThreads.get(entry);
        if (thread) this.threads.set(id, thread);
        const moved = { ...summary, last: entry };
        this.update(moved);
        return answer(200, moved);
      }
      if (method === "POST" && one[2] === "edits") {
        if (summary.state !== "done") return problem(409, "chat: the session's answer is running");
        if (this.refuseEdit) return problem(this.refuseEdit.status, this.refuseEdit.detail);
        return answer(202, summary);
      }
      if (method === "POST" && one[2] === "forks") {
        const { entry } = body as { entry: string };
        const items = this.threads.get(id) ?? [];
        const at = items.findIndex((item) => item.id === entry);
        if (at < 0) return problem(400, "chat: no message has that entry");
        this.#created += 1;
        const fork: Summary = {
          id: `01a00000-0000-7000-8000-${String(900000000000 + this.#created)}`,
          title: summary.title,
          state: "done",
          activity: new Date().toISOString(),
          waiting: 0,
          settings: summary.settings,
          branches: 1,
          artifacts: 0,
          last: entry,
          origin: { session: id, entry },
        };
        this.threads.set(fork.id, items.slice(0, at + 1));
        this.update(fork);
        return answer(201, fork);
      }
      if (method === "POST" && one[2] && one[2] !== "settings") {
        if (this.refuse && one[2] !== "stop")
          return problem(this.refuse.status, this.refuse.detail);
        return answer(202, summary);
      }
    }
    return problem(404, "No such route.");
  };
}
