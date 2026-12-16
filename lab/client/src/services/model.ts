// The chat's state, apart from the page: the sessions, newest first; the session open, and its
// committed items; each session's reply still streaming, provisional until the append that commits
// it; and whether the event stream is live. The stream's events change it as they arrive, and a
// reread replaces it. A summary of the open session whose last entry changed with no append since
// the one before, as a move or an edit publishes, moves its branch: the open session's items are
// replaced by its thread's next read, keeping those appended since the move. An append may also
// change the items before it: it gives an output cleared another outcome, and puts a compaction's
// marker just before an item; both are kept, and made again in a read that was on its way. A
// deleted session leaves the list, and when it is the one open, no session is open. It dispatches
// `remove`, with the session's id, as a session leaves the list, a reread's that lacks it included,
// and `change` after each change. It touches no DOM, so the unit tier drives it.
// See ../../../chat/answer.go

import type { CloudEvent } from "@standards-lab/web-app-sdk/events.js";
import type { ThreadItem } from "@standards-lab/web-components/chat-thread.js";

import type { Appended, Item, Listing, Marker, Summary, Thread } from "./api.ts";

/** The event types the stream sends, chat's Type constants. */
export const EVENT = {
  updated: "lab.session.updated",
  streamed: "lab.reply.streamed",
  discarded: "lab.reply.discarded",
  incomplete: "lab.reply.incomplete",
  appended: "lab.items.appended",
  deleted: "lab.session.deleted",
} as const;

/** `remove`'s detail: the id of the session that left the list. */
export interface RemoveDetail {
  id: string;
}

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

/** How many branches of `summary`'s session aren't its current one. Its current branch is none of
 * them while that is empty, as after an edit of the first message came back. */
export const otherBranches = ({ branches, last }: Summary): number =>
  last ? branches - 1 : branches;

/** The chat's state. */
export class ChatModel extends EventTarget {
  #sessions = new Map<string, Summary>();
  #provisional = new Map<string, Provisional[]>();
  #open: string | undefined;
  #items: Item[] = [];
  #appended = false;
  #moved: number | undefined;
  #outcomes = new Map<string, string>();
  #markers = new Map<string, Marker>();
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

  /** The open session's committed items, oldest first. */
  get items(): readonly Item[] {
    return this.#items;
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
    const before = this.#sessions;
    this.#sessions = new Map(listing.sessions.map((s) => [s.id, s]));
    for (const id of before.keys()) if (!this.#sessions.has(id)) this.#removed(id);
    this.#provisional.clear();
    this.#changed();
  }

  /** Sets a session's summary, adding the session when the list doesn't hold it. */
  update(summary: Summary): void {
    this.#sessions.set(summary.id, summary);
    this.#changed();
  }

  /** Drops the session with `id`, opening none when it is the one open. */
  remove(id: string): void {
    const listed = this.#sessions.delete(id);
    const streamed = this.#provisional.delete(id);
    if (listed) this.#removed(id);
    if (id === this.#open) return this.select(undefined);
    if (listed || streamed) this.#changed();
  }

  /** Opens the session with `id`, with no items until its thread is read; undefined opens none. */
  select(id: string | undefined): void {
    this.#open = id;
    this.#items = [];
    this.#appended = false;
    this.#moved = undefined;
    this.#unmark();
    this.#changed();
  }

  /** Sets the open session's items from a read of its thread, keeping any the stream committed
   * since the read was sent, or, once its branch moved, since the move. A read of another session
   * than the one open changes nothing. */
  read(thread: Thread): void {
    if (thread.session.id !== this.#open) return;
    const ids = new Set(thread.items.map(({ id }) => id));
    const kept = this.#moved === undefined ? this.#items : this.#items.slice(this.#moved);
    this.#items = this.#marked([
      ...thread.items,
      ...kept.filter(({ id, type }) => type !== "compaction" && !ids.has(id)),
    ]);
    this.#moved = undefined;
    this.#appended = false;
    this.#sessions.set(thread.session.id, thread.session);
    this.#changed();
  }

  /** Applies one of the stream's events, returning true when it moved the open session's branch,
   * so its thread is to be read again. */
  apply(event: CloudEvent): boolean {
    const id = event.subject ?? "";
    let moved = false;
    switch (event.type) {
      case EVENT.updated: {
        const summary = event.data as Summary;
        if (id === this.#open) {
          const last = typeof summary.last === "string" ? summary.last : undefined;
          moved = !this.#appended && last !== this.#sessions.get(id)?.last;
          this.#appended = false;
          if (moved) {
            this.#moved = this.#items.length;
            this.#unmark();
          }
        }
        this.#sessions.set(id, summary);
        break;
      }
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
        const { items, committed, outcomes = {}, markers = [] } = event.data as Appended;
        if (id === this.#open) {
          const ids = new Set(this.#items.map((item) => item.id));
          for (const [output, outcome] of Object.entries(outcomes)) {
            this.#outcomes.set(output, outcome);
          }
          for (const marker of markers) this.#markers.set(marker.item.id, marker);
          this.#items = this.#marked([
            ...this.#items,
            ...items.filter((item) => !ids.has(item.id)),
          ]);
          this.#appended = true;
        }
        if (committed) this.#drop(id, committed);
        break;
      }
      case EVENT.deleted: {
        const { id: deleted } = event.data as { id?: string };
        this.remove(deleted ?? id);
        return false;
      }
      default:
        return false;
    }
    this.#changed();
    return moved;
  }

  #marked(items: Item[]): Item[] {
    const out = items.map((item) => {
      const outcome = this.#outcomes.get(item.id);
      return outcome !== undefined && item.type === "function_call_output"
        ? { ...item, outcome }
        : item;
    });
    for (const { before, item } of this.#markers.values()) {
      if (out.some(({ id }) => id === item.id)) continue;
      const at = before === undefined ? out.length : out.findIndex(({ id }) => id === before);
      if (at >= 0) out.splice(at, 0, item);
    }
    return out;
  }

  #unmark(): void {
    this.#outcomes.clear();
    this.#markers.clear();
  }

  #drop(id: string, call: number): void {
    const kept = (this.#provisional.get(id) ?? []).filter((p) => p.call !== call);
    if (kept.length) this.#provisional.set(id, kept);
    else this.#provisional.delete(id);
  }

  #removed(id: string): void {
    this.dispatchEvent(new CustomEvent<RemoveDetail>("remove", { detail: { id } }));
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
