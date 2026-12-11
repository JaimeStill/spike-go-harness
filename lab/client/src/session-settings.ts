// The lab's session settings: every setting a session holds, which each of its answers takes as it
// stands when the answer starts, declared once, in order. Each names its key, the field the
// session's settings carry it under; its label, one or two words; its control, a select or a
// toggle; its value in a new session; the read-only indicator the toolbar shows for its value,
// before the Session settings button; the phrase the status line gives it while an answer runs; the
// condition a waiting call's card shows for it; and the caption it gives the thread's images, and
// the one it gives its audio clips. The toolbar's indicators and the Session settings button and
// dialog (components/session-settings.ts), what the chat service stores (services/chat.ts), the
// status line (services/status.ts), and the card's conditions and the media's captions
// (views/chat.ts) all read the registry, so a new setting is an entry here.

import cloud from "@standards-lab/web-icons/octicon/cloud-16";
import cloudOffline from "@standards-lab/web-icons/octicon/cloud-offline-16";

import type { Alias, Pending } from "./services/api.ts";

/** A setting's value: a select's option or a toggle's state. */
export type SettingValue = string | boolean;

/** A session's value of each setting, by its key, chat.Settings. */
export type SettingValues = Readonly<Record<string, SettingValue>>;

/** A kind of media a message carries, the field an alias says it takes it under. */
export type MediaKind = "images" | "audio";

/** What a setting's options, its value in a new session, and its media's captions may depend on: the
 * model aliases, the preferred first, empty until they are read. */
export interface SettingContext {
  aliases: readonly Alias[];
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

/** What a setting's indicator shows for a value: its text, an optional glyph before it, an
 * icon's `<svg>` markup, and an optional tone, the color role it is drawn in. */
export interface Indicator {
  text: string;
  glyph?: string;
  tone?: "warning";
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
  /** The toolbar's read-only indicator for a value, such as "agent", or the cloud and On. */
  indicator(value: SettingValue): Indicator;
  /** The status line's phrase for the value an answer runs with, empty for none. */
  status?(value: unknown): string;
  /** The card's condition for the value the session of a waiting `call` has, undefined for
   * none. */
  condition?(value: unknown, call: Pending): string | undefined;
  /** The caption under each of the thread's images, or under each of its clips, as `kind` says, for
   * the session's value, undefined for none. */
  caption?(kind: MediaKind, value: unknown, context: SettingContext): string | undefined;
}

/** What a command call whose session has the network is marked with. */
export const NETWORK_ON = "Network on";

/** The tool whose calls the network changes, chat's commandTool. */
export const COMMAND_TOOL = "run_command";

/** The model alias a session's answers call. */
export const MODEL: SessionSetting = {
  key: "model",
  label: "Model",
  control: { kind: "select", options: ({ aliases }) => aliases.map(({ name }) => name) },
  initial: ({ aliases }) => aliases[0]?.name ?? "",
  indicator: (value) => ({
    text: typeof value === "string" && value !== "" ? value : "No model",
  }),
  status: (value) => `on ${typeof value === "string" && value !== "" ? value : "the model"}`,
  caption: (kind, value, { aliases }) =>
    aliases.some((alias) => alias.name === value && !alias[kind] && !alias[`${kind}_covered`])
      ? `Not sent: ${String(value)} cannot receive ${kind}`
      : undefined,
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
  indicator: (value) =>
    value === true
      ? { glyph: network.glyphs.on, text: network.words.on, tone: "warning" }
      : { glyph: network.glyphs.off, text: network.words.off },
  status: (value) => (value === true ? "network on" : ""),
  condition: (value, call) =>
    value === true && call.tool === COMMAND_TOOL ? NETWORK_ON : undefined,
};

/** The lab's session settings, in the order the indicators and the dialog give them. */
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

/** The caption under each of the thread's media of `kind` in a session with `values`, the first
 * setting's that gives one; undefined for none. */
export const mediaCaption = (
  kind: MediaKind,
  settings: readonly SessionSetting[],
  values: SettingValues,
  context: SettingContext,
): string | undefined =>
  settings.map((s) => s.caption?.(kind, values[s.key], context)).find((c) => c !== undefined);
