// The lab's session settings: every setting a session holds, which each of its answers takes as it
// stands when the answer starts, declared once, in order. Each names its key, the field the
// session's settings carry it under; its label, one or two words; its control, a select or a
// toggle; its value in a new session; its short text on the Session settings button, and the
// glyph and word the button keeps for it where the toolbar is narrow; the phrase the status line
// gives it while an answer runs; and the condition a waiting call's card shows for it. The Session
// settings button and dialog (components/session-settings.ts), what the chat service stores
// (services/chat.ts), the status line (services/status.ts), and the card's conditions
// (views/chat.ts) all read the registry, so a new setting is an entry here.

import cloud from "@standards-lab/web-icons/octicon/cloud-16";
import cloudOffline from "@standards-lab/web-icons/octicon/cloud-offline-16";

import type { Pending } from "./services/api.ts";

/** A setting's value: a select's option or a toggle's state. */
export type SettingValue = string | boolean;

/** A session's value of each setting, by its key, chat.Settings. */
export type SettingValues = Readonly<Record<string, SettingValue>>;

/** What a setting's options and its value in a new session may depend on: the model aliases, the
 * preferred first, empty until they are read. */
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

/** A glyph, an icon's `<svg>` markup, and the word beside it. */
export interface Glyphed {
  glyph: string;
  word: string;
}

/** A session setting. */
export interface SessionSetting {
  /** The field the session's settings carry it under. */
  key: string;
  /** One or two words; the values carry the detail. */
  label: string;
  control: SelectControl | ToggleControl;
  /** Its value in a new session. */
  initial(context: SettingContext): SettingValue;
  /** The Session settings button's short text for a value, such as "agent" or "Network off". */
  short(value: SettingValue): string;
  /** The glyph and word the button keeps for a value where the toolbar is narrow; a setting with
   * none shows nothing there. */
  narrow?(value: SettingValue): Glyphed;
  /** The status line's phrase for the value an answer runs with, empty for none. */
  status?(value: unknown): string;
  /** The card's condition for the value the session of a waiting `call` has, undefined for
   * none. */
  condition?(value: unknown, call: Pending): string | undefined;
}

/** What a command call whose session has the network is marked with. */
export const NETWORK_ON = "Network on";

/** The tool whose calls the network changes, chat's commandTool. */
export const COMMAND_TOOL = "run_command";

/** The model alias a session's answers call. */
export const MODEL: SessionSetting = {
  key: "model",
  label: "Model",
  control: { kind: "select", options: ({ aliases }) => aliases },
  initial: ({ aliases }) => aliases[0] ?? "",
  short: (value) => (typeof value === "string" && value !== "" ? value : "No model"),
  status: (value) => `on ${typeof value === "string" && value !== "" ? value : "the model"}`,
};

const network = {
  glyphs: { off: cloudOffline, on: cloud },
  words: { off: "Off", on: "On" },
};

/** Whether a session's answers have the network. */
export const NETWORK: SessionSetting = {
  key: "network",
  label: "Network",
  control: { kind: "toggle", ...network },
  initial: () => false,
  short: (value) => (value === true ? "Network on" : "Network off"),
  narrow: (value) =>
    value === true
      ? { glyph: network.glyphs.on, word: network.words.on }
      : { glyph: network.glyphs.off, word: network.words.off },
  status: (value) => (value === true ? "network on" : ""),
  condition: (value, call) =>
    value === true && call.tool === COMMAND_TOOL ? NETWORK_ON : undefined,
};

/** The lab's session settings, in the order the button and the dialog give them. */
export const SESSION_SETTINGS: readonly SessionSetting[] = [MODEL, NETWORK];

/** Whether `value` is one `setting` can hold, its select's options read from `context`. */
export const holds = (
  setting: SessionSetting,
  value: unknown,
  context: SettingContext,
): value is SettingValue =>
  setting.control.kind === "toggle"
    ? typeof value === "boolean"
    : typeof value === "string" && setting.control.options(context).includes(value);

/** Every value `setting` can hold, its select's options read from `context`. */
export const possible = (setting: SessionSetting, context: SettingContext): SettingValue[] =>
  setting.control.kind === "toggle" ? [false, true] : [...setting.control.options(context)];

/** Each setting's value in `values`, or its value in a new session where `values` has none it can
 * hold. */
export const settled = (
  settings: readonly SessionSetting[],
  values: SettingValues,
  context: SettingContext,
): SettingValues =>
  Object.fromEntries(
    settings.map((s) => {
      const value = Object.hasOwn(values, s.key) ? values[s.key] : undefined;
      return [s.key, holds(s, value, context) ? value : s.initial(context)];
    }),
  );

/** The status line's phrases for a session's `values`, in order, the empty left out. */
export const statusPhrases = (
  settings: readonly SessionSetting[],
  values: SettingValues,
): string[] => settings.map((s) => s.status?.(values[s.key]) ?? "").filter((p) => p !== "");

/** The card's conditions for a waiting `call` of a session with `values`, in order. */
export const conditions = (
  settings: readonly SessionSetting[],
  values: SettingValues,
  call: Pending,
): string[] =>
  settings
    .map((s) => s.condition?.(values[s.key], call))
    .filter((c): c is string => c !== undefined && c !== "");
