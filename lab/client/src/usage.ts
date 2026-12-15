// What the status bar's usage slot says of the session open: how full its context is and the
// tokens it used, "62%" and "48k", in the compact form sl-chat-thread gives a compaction's
// estimates in, so the slot and the thread's markers agree; and the same in words, in full
// numbers, with what its last answer used. A session with no reply yet has none, and one whose
// alias compacts nothing has no percentage.

import type { Usage } from "./services/api.ts";

/** What the slot shows: the context's percentage of its window, empty with compaction off, the
 * session's tokens, and both in words. */
export interface UsageText {
  context: string;
  tokens: string;
  words: string;
}

const COMPACT = new Intl.NumberFormat(undefined, { notation: "compact" });
const WHOLE = new Intl.NumberFormat();

/** A count of tokens in its compact form, such as "48k" or "1.2M". */
export const compactTokens = (n: number): string => COMPACT.format(n).replace("K", "k");

/** The slot's text for `usage`, undefined before a session's first reply. */
export function usageText(usage: Usage | undefined): UsageText | undefined {
  if (!usage) return undefined;
  const { context, window, total, input, output } = usage;
  const percent = window ? `${Math.round((context / window) * 100)}%` : "";
  const held = window
    ? `Context about ${percent} of its window: ${WHOLE.format(context)} of ${WHOLE.format(window)} tokens.`
    : `Compaction off. Context about ${WHOLE.format(context)} tokens.`;
  const answer =
    input + output > 0
      ? ` Last answer: ${WHOLE.format(input)} tokens in, ${WHOLE.format(output)} out.`
      : "";
  return {
    context: percent,
    tokens: compactTokens(total),
    words: `${held} Session total: ${WHOLE.format(total)} tokens.${answer}`,
  };
}
