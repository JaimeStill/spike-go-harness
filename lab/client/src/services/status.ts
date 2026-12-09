// What the status line says of the session open: Reconnecting while the stream is read again;
// otherwise its answer's state: Answering or Retrying on the model answering, marked when the
// answer has the network, Waiting on n approvals, Unfinished, or Failed, whose problem the alert
// above the composer says; and nothing for a session that is done, or none.

import type { Summary } from "./api.ts";
import type { Connection } from "./model.ts";

/** What the status line says while the stream is read again. */
export const RECONNECTING = "Reconnecting…";

/** What the status line says of an unfinished session. */
export const UNFINISHED = "Unfinished: a restart cut the answer off. Continue it to go on.";

/** What the status line says of a session whose last answer failed. */
export const FAILED = "Failed";

/** The status line's text for `session` while the stream is `connection`. */
export function statusText(session: Summary | undefined, connection: Connection): string {
  if (connection === "reconnecting") return RECONNECTING;
  if (!session) return "";
  switch (session.state) {
    case "running":
      return `${session.retrying ? "Retrying" : "Answering"} on ${session.model ?? "the model"}${session.network ? " · network on" : ""}`;
    case "waiting":
      return `Waiting on ${session.waiting} ${session.waiting === 1 ? "approval" : "approvals"}`;
    case "unfinished":
      return UNFINISHED;
    default:
      return session.failure ? FAILED : "";
  }
}

/** A session's state as its row in the list names it. */
export function stateLabel(session: Summary): string {
  switch (session.state) {
    case "running":
      return "Running";
    case "waiting":
      return "Waiting";
    case "unfinished":
      return "Unfinished";
    default:
      return "Done";
  }
}
