// The chat's state, apart from the page: the sessions, newest first; the session open, and its
// committed items; each session's reply still streaming, provisional until the append that commits
// it; and whether the event stream is live. The stream's events change it as they arrive, and a
// reread replaces it. It dispatches `change` after each change. It touches no DOM, so the unit
// tier drives it.
// See ../../../chat/answer.go

import type { CloudEvent } from "@standards-lab/web-app-sdk/events.js";
import type { ThreadItem } from "@standards-lab/web-components/chat-thread.js";

import type { Item, Listing, Summary, Thread } from "./api.ts";

/** The event types the stream sends, chat's Type constants. */
export const EVENT = {
  updated: "lab.session.updated",
  streamed: "lab.reply.streamed",
  discarded: "lab.reply.discarded",
  incomplete: "lab.reply.incomplete",
  appended: "lab.items.appended",
} as const;

/** Whether the event stream is delivering, or being read again after it failed. */
export type Connection = "live" | "reconnecting";

type Kind = "text" | "reasoning" | "refusal";

interface Delta {
  call: number;
  index: number;
  kind: Kind;
  text: string;
}

interface Provisional extends Delta {
  incomplete: boolean;
}

/** The chat's state. */
export class ChatModel extends EventTarget {
  #sessions = new Map<string, Summary>();
  #provisional = new Map<string, Provisional[]>();
  #open: string | undefined;
  #items: Item[] = [];
  #connection: Connection = "live";

  /** The sessions, newest first. */
  get sessions(): Summary[] {
    return [...this.#sessions.values()].sort((a, b) => (a.id < b.id ? 1 : a.id > b.id ? -1 : 0));
  }

  /** The id of the session open, undefined while none is, as before a new session's first
   * message. */
  get open(): string | undefined {
    return this.#open;
  }

  /** The session open, as the list has it. */
  get current(): Summary | undefined {
    return this.#open === undefined ? undefined : this.#sessions.get(this.#open);
  }

  /** How many sessions wait on a person's decisions. */
  get waiting(): number {
    return [...this.#sessions.values()].filter(({ state }) => state === "waiting").length;
  }

  /** Whether the stream is live. */
  get connection(): Connection {
    return this.#connection;
  }

  set connection(connection: Connection) {
    if (connection === this.#connection) return;
    this.#connection = connection;
    this.#changed();
  }

  /** Whether the session open has a reply streaming. */
  get streaming(): boolean {
    return (this.#provisional.get(this.#open ?? "") ?? []).some(({ incomplete }) => !incomplete);
  }

  /** The items the open session's thread shows: its committed items, then its provisional
   * reply, in progress, or incomplete once its answer was cancelled. */
  get thread(): ThreadItem[] {
    const provisional = (this.#provisional.get(this.#open ?? "") ?? []).map(threadItem);
    return [...this.#items, ...provisional];
  }

  /** Replaces the sessions with a reread's, and drops every provisional reply, which the stream
   * delivers again from the reread's cursor. */
  replace(listing: Listing): void {
    this.#sessions = new Map(listing.sessions.map((s) => [s.id, s]));
    this.#provisional.clear();
    this.#changed();
  }

  /** Sets a session's summary, adding the session when the list doesn't hold it. */
  update(summary: Summary): void {
    this.#sessions.set(summary.id, summary);
    this.#changed();
  }

  /** Opens the session with `id`, with no items until its thread is read; undefined opens none. */
  select(id: string | undefined): void {
    this.#open = id;
    this.#items = [];
    this.#changed();
  }

  /** Sets the open session's items from a read of its thread, keeping any the stream committed
   * since the read was sent. A read of another session than the one open changes nothing. */
  read(thread: Thread): void {
    if (thread.session.id !== this.#open) return;
    const ids = new Set(thread.items.map(({ id }) => id));
    this.#items = [...thread.items, ...this.#items.filter(({ id }) => !ids.has(id))];
    this.#sessions.set(thread.session.id, thread.session);
    this.#changed();
  }

  /** Applies one of the stream's events. */
  apply(event: CloudEvent): void {
    const id = event.subject ?? "";
    switch (event.type) {
      case EVENT.updated:
        this.#sessions.set(id, event.data as Summary);
        break;
      case EVENT.streamed: {
        const delta = event.data as Delta;
        const replies = this.#provisional.get(id) ?? [];
        const held = replies.find(
          (p) => p.call === delta.call && p.index === delta.index && p.kind === delta.kind,
        );
        if (held) held.text += delta.text;
        else replies.push({ ...delta, incomplete: false });
        this.#provisional.set(id, replies);
        break;
      }
      case EVENT.discarded:
        this.#drop(id, (event.data as { call: number }).call);
        break;
      case EVENT.incomplete: {
        const { call } = event.data as { call: number };
        for (const p of this.#provisional.get(id) ?? []) if (p.call === call) p.incomplete = true;
        break;
      }
      case EVENT.appended: {
        const { items, committed } = event.data as { items: Item[]; committed?: number };
        if (id === this.#open) {
          const ids = new Set(this.#items.map((item) => item.id));
          this.#items = [...this.#items, ...items.filter((item) => !ids.has(item.id))];
        }
        if (committed) this.#drop(id, committed);
        break;
      }
      default:
        return;
    }
    this.#changed();
  }

  #drop(id: string, call: number): void {
    const kept = (this.#provisional.get(id) ?? []).filter((p) => p.call !== call);
    if (kept.length) this.#provisional.set(id, kept);
    else this.#provisional.delete(id);
  }

  #changed(): void {
    this.dispatchEvent(new Event("change"));
  }
}

function threadItem(p: Provisional): ThreadItem {
  const id = `streaming-${p.call}-${p.index}-${p.kind}`;
  const status = p.incomplete ? "incomplete" : "in_progress";
  switch (p.kind) {
    case "reasoning":
      return { type: "reasoning", id, status, content: [{ type: "reasoning_text", text: p.text }] };
    case "refusal":
      return {
        type: "message",
        id,
        role: "assistant",
        status,
        content: [{ type: "refusal", refusal: p.text }],
      };
    default:
      return {
        type: "message",
        id,
        role: "assistant",
        status,
        content: [{ type: "output_text", text: p.text }],
      };
  }
}
