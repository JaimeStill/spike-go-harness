// The lab's chat API, through web-app-sdk's client under the config's API base: the model aliases,
// the sessions, one session's thread, a session created, a message sent, an unfinished answer
// continued, and a running answer stopped. Each call resolves to the SDK's Result, its problem on a
// refusal.
// See ../../../chat/routes.go

import { createClient } from "@standards-lab/web-app-sdk/api.js";
import type { Client, Result } from "@standards-lab/web-app-sdk/api.js";
import type { Cursor } from "@standards-lab/web-app-sdk/events.js";
import type { ThreadItem } from "@standards-lab/web-components/chat-thread.js";

/** Where a session's answering stands. */
export type SessionState = "running" | "waiting" | "unfinished" | "done";

/** A session as the list shows it, chat.Summary. */
export interface Summary {
  id: string;
  /** The first message's first line; empty before one. */
  title: string;
  state: SessionState;
  /** When the session last changed, an RFC 3339 time. */
  activity: string;
  /** The calls that wait on a person's decisions. */
  waiting: number;
  /** The alias answering, while the session runs. */
  model?: string;
  /** True while the answer running was sent with the network on. */
  network?: boolean;
  /** The texts of the messages waiting to join the running answer, oldest first. */
  queued?: string[];
  /** The texts of the messages that waited when the last answer was stopped or failed. */
  unsent?: string[];
  /** True while a broken model call is sent again. */
  retrying?: boolean;
  /** Why the last answer failed. */
  failure?: string;
}

/** A message as it is sent: its text, the alias its answer calls, and whether that answer has the
 * network, chat.Message. */
export interface Message {
  text: string;
  model: string;
  network: boolean;
}

/** The model aliases a message may name, the preferred first, chat.ModelList. */
export interface ModelList {
  models: string[];
}

/** A thread item as the API sends it, with the id of its entry. */
export type Item = ThreadItem & { id: string };

/** The sessions, newest first, and the cursor the stream resumes after. */
export interface Listing {
  sessions: Summary[];
  cursor: Cursor;
}

/** A session's items, oldest first, and the cursor the stream resumes after. */
export interface Thread {
  session: Summary;
  items: Item[];
  cursor: Cursor;
}

/** The chat API's calls. */
export interface ChatAPI {
  client: Client;
  models(signal?: AbortSignal): Promise<Result<ModelList>>;
  list(signal?: AbortSignal): Promise<Result<Listing>>;
  read(id: string, signal?: AbortSignal): Promise<Result<Thread>>;
  create(): Promise<Result<Summary>>;
  send(id: string, message: Message): Promise<Result<Summary>>;
  resume(id: string): Promise<Result<Summary>>;
  stop(id: string): Promise<Result<Summary>>;
}

/** The chat API under `base`. */
export function chatAPI(base: string): ChatAPI {
  const client = createClient({ base });
  const at = (id: string) => `sessions/${encodeURIComponent(id)}`;
  return {
    client,
    models: (signal) => client.get<ModelList>("models", { signal }),
    list: (signal) => client.get<Listing>("sessions", { signal }),
    read: (id, signal) => client.get<Thread>(at(id), { signal }),
    create: () => client.post<Summary>("sessions"),
    send: (id, message) => client.post<Summary>(`${at(id)}/messages`, message),
    resume: (id) => client.post<Summary>(`${at(id)}/continue`),
    stop: (id) => client.post<Summary>(`${at(id)}/stop`),
  };
}
