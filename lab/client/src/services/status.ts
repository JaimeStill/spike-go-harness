// What the status line says of the session open: Reconnecting while the stream is read again;
// otherwise its answer's state: Answering or Retrying, then the phrase of each of the session's
// settings (session-settings.ts), which the answer runs with, such as the model and the network
// on; Waiting on n approvals, Unfinished, or Failed, whose problem the alert above the composer
// says; and nothing for a session that is done, or none.

import { SESSION_SETTINGS, statusPhrases } from "../session-settings.ts";
import type { SessionSetting } from "../session-settings.ts";
import type { Summary } from "./api.ts";
import type { Connection } from "./model.ts";

/** What the status line says while the stream is read again. */
export const RECONNECTING = "Reconnecting…";

/** What the status line says of an unfinished session. */
export const UNFINISHED = "Unfinished: a restart cut the answer off. Continue it to go on.";

/** What the status line says of a session whose last answer failed. */
export const FAILED = "Failed";

/** The status line's text for `session` while the stream is `connection`, phrasing its
 * `settings` while its answer runs. */
export function statusText(
  session: Summary | undefined,
  connection: Connection,
  settings: readonly SessionSetting[] = SESSION_SETTINGS,
): string {
  if (connection === "reconnecting") return RECONNECTING;
  if (!session) return "";
  switch (session.state) {
    case "running": {
      const verb = session.retrying ? "Retrying" : "Answering";
      const phrases = statusPhrases(settings, session.settings);
      return phrases.length ? `${verb} ${phrases.join(" · ")}` : verb;
    }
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
