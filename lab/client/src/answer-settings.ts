// The lab's answer settings: every setting a message carries for the answer it starts, declared
// once, in order. Each names the field it is sent as, its label, one or two words, and its control,
// a select or a toggle; its first value and when it goes back to it, on each load alone or also in
// each session opened; the phrase the status line gives it while the answer runs; and the
// condition a waiting call's card shows for it. The session's summary and each waiting call report
// a setting's value under its key, as the message sent it. The toolbar's group of controls
// (components/answer-settings.ts), what the chat service sends (services/chat.ts), the status line
// (services/status.ts), and the card's conditions (views/chat.ts) all read the registry, so a new
// setting is an entry here.

import cloud from "@standards-lab/web-icons/octicon/cloud-16";
import cloudOffline from "@standards-lab/web-icons/octicon/cloud-offline-16";

/** A setting's value: a select's option or a toggle's state. */
export type SettingValue = string | boolean;

/** What a setting's options and first value may depend on: the model aliases, the preferred
 * first, empty until they are read. */
export interface SettingContext {
  aliases: readonly string[];
}

/** A select, a fixed width whatever its option, labelled by its setting's label. */
export interface SelectControl {
  kind: "select";
  /** The options, each its value and its text. */
  options(context: SettingContext): readonly string[];
}

/** A toggle, a glyph button pressed while on, its glyph and its state's word in one footprint,
 * named by its setting's label. */
export interface ToggleControl {
  kind: "toggle";
  /** Each state's glyph, an icon's `<svg>` markup. */
  glyphs: { off: string; on: string };
  /** Each state's word. */
  words: { off: string; on: string };
}

/** When a setting goes back to its first value: on each load alone, or also in each session
 * opened. */
export type Reset = "load" | "session";

/** A per-answer setting. */
export interface AnswerSetting {
  /** The field a message sends it as, and the summary and a waiting call report it under. */
  key: string;
  /** One or two words; the values carry the detail. */
  label: string;
  control: SelectControl | ToggleControl;
  /** Its first value. */
  initial(context: SettingContext): SettingValue;
  reset: Reset;
  /** The status line's phrase for the value an answer runs with, empty for none. */
  status?(value: unknown): string;
  /** The card's condition for the value a waiting call's answer has, undefined for none. */
  condition?(value: unknown): string | undefined;
}

/** What a command call whose answer has the network is marked with. */
export const NETWORK_ON = "Network on";

/** The model alias an answer calls. */
export const MODEL: AnswerSetting = {
  key: "model",
  label: "Model",
  control: { kind: "select", options: ({ aliases }) => aliases },
  initial: ({ aliases }) => aliases[0] ?? "",
  reset: "load",
  status: (value) => `on ${typeof value === "string" && value !== "" ? value : "the model"}`,
};

/** Whether an answer has the network. */
export const NETWORK: AnswerSetting = {
  key: "network",
  label: "Network",
  control: {
    kind: "toggle",
    glyphs: { off: cloudOffline, on: cloud },
    words: { off: "Off", on: "On" },
  },
  initial: () => false,
  reset: "session",
  status: (value) => (value === true ? "network on" : ""),
  condition: (value) => (value === true ? NETWORK_ON : undefined),
};

/** The lab's answer settings, in the toolbar's order. */
export const ANSWER_SETTINGS: readonly AnswerSetting[] = [MODEL, NETWORK];

const reported = (record: object, key: string): unknown =>
  Object.prototype.hasOwnProperty.call(record, key)
    ? (record as Record<string, unknown>)[key]
    : undefined;

/** The status line's phrases for the settings `answer` reports, in order, the empty left out. */
export const statusPhrases = (settings: readonly AnswerSetting[], answer: object): string[] =>
  settings.map((s) => s.status?.(reported(answer, s.key)) ?? "").filter((p) => p !== "");

/** The card's conditions for the settings `call` reports, in order. */
export const conditions = (settings: readonly AnswerSetting[], call: object): string[] =>
  settings
    .map((s) => s.condition?.(reported(call, s.key)))
    .filter((c): c is string => c !== undefined && c !== "");
