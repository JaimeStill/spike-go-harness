// The session settings' indicators, button, and dialog, at the session toolbar's end. The
// indicators are read-only status, one for each setting in the lab's registry
// (session-settings.ts), in its order, each the registry's indicator for the value in force: the
// model's alias, cut with an ellipsis past 14ch, its full text in its title, and the network's
// glyph and Off or On, On in the warning hook. They are text, with no role and no tab stop; each
// is read as its setting's label and its value, "Model agent, Network Off", from a visually hidden
// span, its drawn form hidden from assistive technology. The button after them, Session settings
// on the key M, is a menu glyph and its key at every width, and keeps its place whatever the
// indicators hold; an element the host appends to it sits between the indicators and the button.
// The button opens a modal dialog of every setting, each on its row beside its visible
// label: a select, labelled by it, a fixed width whatever its option, or a toggle, a glyph button
// named by it, its glyph and its state's word, Off or On, in one footprint, pressed while on. The
// dialog opens on its first control, or on its heading while `disabled`, with no control to work;
// Escape or Close closes it, and focus goes back to the button. While `disabled`, as while the
// session's answer runs or waits, every control is disabled. A control changed sends `change`
// with its setting's key and its new value; the element shows `values` still, until the host
// sets them. Each setting's control's id is `setting-<key>`. After the settings, the dialog's
// Rules section lists `rules`, the session's own, in their order, each its text, wrapping between
// its words, each word kept whole unless it alone is wider than the line, then a Revoke button
// named Revoke <tool> rule, enabled whatever `disabled` holds, which sends `revoke` with the rule's
// id; it reads No rules. while there are none, and while they are undefined it is aria-busy and
// holds nothing, its No rules. line's room reserved. There is no form to add one. A revoked row's
// focus moves to the row now in its place, or the heading. The dialog's top holds its place as the
// section fills. The dialog sends `dialog` as it opens and closes. It renders into light DOM, so
// the page's sheet styles it.

import threeBars from "@standards-lab/web-icons/octicon/three-bars-16";
import x from "@standards-lab/web-icons/octicon/x-16";

import type { Rule } from "../services/api.ts";
import type {
  SessionSetting,
  SettingContext,
  SettingValue,
  SettingValues,
} from "../session-settings.ts";

/** The tag the element defines. */
export const sessionSettingsTag = "lab-session-settings";

/** What the button and its dialog are called. */
export const SESSION_SETTINGS_LABEL = "Session settings";

/** The key that opens the dialog, in keys.js's grammar. */
export const SESSION_SETTINGS_KEY = "m";

/** `change`'s detail: the setting's key and its new value. */
export interface ChangeDetail {
  key: string;
  value: SettingValue;
}

/** `revoke`'s detail: the id of the rule to revoke. */
export interface RevokeDetail {
  rule: string;
}

/** `dialog`'s detail: whether the dialog is open. */
export interface DialogDetail {
  open: boolean;
}

/** What the Rules section reads while the session has no rules of its own. */
export const NO_RULES = "No rules.";

/** Revoke's accessible name for a rule of `tool`. */
export const revokeName = (tool: string): string => `Revoke ${tool} rule`;

const make = <K extends keyof HTMLElementTagNameMap>(
  tag: K,
  className: string,
): HTMLElementTagNameMap[K] => {
  const made = document.createElement(tag);
  made.className = className;
  return made;
};

const hint = (id: string, text: string): HTMLDivElement => {
  const made = make("div", "glyph-hint");
  made.id = id;
  made.popover = "hint";
  made.setAttribute("aria-hidden", "true");
  made.textContent = text;
  return made;
};

interface Control {
  setting: SessionSetting;
  row: HTMLElement;
  input: HTMLSelectElement | HTMLButtonElement;
}

class SessionSettings extends HTMLElement {
  readonly #indicators = make("span", "session-indicators");
  readonly #button = make("button", "glyph-button session-settings-button");
  readonly #dialog = make("dialog", "dialog-fit session-settings-dialog");
  readonly #rows = make("div", "session-settings-rows");
  readonly #rulesTitle = make("h3", "session-rules-title");
  readonly #ruleList = make("ol", "session-rule-list list-bare");
  readonly #noRules = make("p", "session-rules-none");
  readonly #rulesSection = make("section", "session-rules");
  #rules: readonly Rule[] | undefined;
  readonly #title = make("h2", "");
  readonly #hint = hint("session-settings-hint", SESSION_SETTINGS_LABEL);
  #controls: Control[] = [];
  #settings: readonly SessionSetting[] = [];
  #values: SettingValues = {};
  #context: SettingContext = { aliases: [] };
  #disabled = false;
  #shown = "";

  constructor() {
    super();
    this.#dialog.id = "session-settings";
    this.#dialog.setAttribute("aria-labelledby", "session-settings-title");
    this.#title.id = "session-settings-title";
    this.#title.tabIndex = -1;
    this.#title.textContent = SESSION_SETTINGS_LABEL;
    const close = make("button", "glyph-button");
    close.type = "button";
    close.setAttribute("commandfor", this.#dialog.id);
    close.setAttribute("command", "close");
    close.setAttribute("aria-label", "Close");
    close.setAttribute("aria-description", "");
    close.setAttribute("interestfor", "session-settings-close-hint");
    close.innerHTML = `${x}<span aria-hidden="true"><kbd>Esc</kbd></span>`;
    const header = make("header", "dialog-header");
    header.append(this.#title, close, hint("session-settings-close-hint", "Close"));
    this.#rulesTitle.id = "session-rules-title";
    this.#rulesTitle.textContent = "Rules";
    this.#ruleList.setAttribute("aria-labelledby", this.#rulesTitle.id);
    this.#noRules.textContent = NO_RULES;
    this.#noRules.hidden = true;
    this.#rulesSection.setAttribute("aria-labelledby", this.#rulesTitle.id);
    this.#rulesSection.ariaBusy = "true";
    this.#rulesSection.append(this.#rulesTitle, this.#ruleList, this.#noRules);
    this.#ruleList.addEventListener("click", (event) => {
      const revoke = (event.target as Element).closest<HTMLButtonElement>("button[data-rule]");
      const rule = revoke?.dataset.rule;
      if (rule === undefined) return;
      this.dispatchEvent(
        new CustomEvent<RevokeDetail>("revoke", { detail: { rule }, bubbles: true }),
      );
    });
    const body = make("div", "dialog-body session-settings-body");
    body.append(this.#rows, this.#rulesSection);
    this.#dialog.append(header, body);
    this.#dialog.addEventListener("toggle", (event) => {
      const open = (event as ToggleEvent).newState === "open";
      this.dispatchEvent(new CustomEvent<DialogDetail>("dialog", { detail: { open } }));
    });
    this.#button.type = "button";
    this.#button.setAttribute("commandfor", this.#dialog.id);
    this.#button.setAttribute("command", "show-modal");
    this.#button.setAttribute("aria-label", SESSION_SETTINGS_LABEL);
    this.#button.setAttribute("aria-description", "");
    this.#button.setAttribute("interestfor", "session-settings-hint");
    this.#button.dataset.keys = SESSION_SETTINGS_KEY;
    this.#button.innerHTML = `${threeBars}<span aria-hidden="true"><kbd>${SESSION_SETTINGS_KEY.toUpperCase()}</kbd></span>`;
    this.addEventListener("change", (event) => {
      if (event instanceof CustomEvent) return;
      event.stopPropagation();
      const select = event.target as HTMLSelectElement;
      const key = select.dataset.setting;
      if (key) this.#change(key, select.value);
    });
    this.addEventListener("click", (event) => {
      const toggle = (event.target as Element).closest<HTMLButtonElement>("button[data-setting]");
      const key = toggle?.dataset.setting;
      if (key) this.#change(key, toggle.getAttribute("aria-pressed") !== "true");
    });
  }

  connectedCallback(): void {
    const own = new Set<Element>([this.#indicators, this.#button, this.#hint, this.#dialog]);
    const hosted = [...this.children].filter((child) => !own.has(child));
    this.replaceChildren(this.#indicators, ...hosted, this.#button, this.#hint, this.#dialog);
  }

  /** The settings, in order. */
  set settings(settings: readonly SessionSetting[]) {
    this.#settings = settings;
    this.#controls = settings.map((setting) => this.#build(setting));
    this.#rows.replaceChildren(...this.#controls.map((c) => c.row));
    this.#shown = "";
    this.#render();
  }

  get settings(): readonly SessionSetting[] {
    return this.#settings;
  }

  /** Each setting's value, by its key. */
  set values(values: SettingValues) {
    this.#values = values;
    this.#render();
  }

  /** The session's own rules, in order; undefined until they are read. */
  set rules(rules: readonly Rule[] | undefined) {
    if (rules === this.#rules) return;
    this.#rules = rules;
    this.#renderRules();
  }

  /** What the settings' options depend on. */
  set context(context: SettingContext) {
    this.#context = context;
    this.#render();
  }

  /** Whether every control is disabled. */
  set disabled(disabled: boolean) {
    this.#disabled = disabled;
    this.#render();
  }

  #renderRules(): void {
    const rules = this.#rules ?? [];
    const focused = document.activeElement;
    const at = [...this.#ruleList.children].findIndex((row) => row.contains(focused));
    const rows = new Map(
      [...this.#ruleList.children].map((row) => [(row as HTMLElement).dataset.rule, row]),
    );
    const shown = rules.map((rule) => {
      const row = rows.get(rule.id);
      return row?.getAttribute("data-text") === rule.text &&
        row.getAttribute("data-tool") === rule.tool
        ? row
        : ruleRow(rule);
    });
    if (shown.length !== rows.size || shown.some((row, i) => this.#ruleList.children[i] !== row)) {
      this.#ruleList.replaceChildren(...shown);
    }
    this.#noRules.hidden = this.#rules === undefined || rules.length > 0;
    this.#rulesSection.ariaBusy = String(this.#rules === undefined);
    if (at >= 0 && !this.#ruleList.contains(focused)) {
      const next = this.#ruleList.children[Math.min(at, shown.length - 1)];
      (next?.querySelector("button") ?? this.#title).focus();
    }
  }

  #change(key: string, value: SettingValue): void {
    this.dispatchEvent(
      new CustomEvent<ChangeDetail>("change", { detail: { key, value }, bubbles: true }),
    );
  }

  #build(setting: SessionSetting): Control {
    const id = `setting-${setting.key}`;
    const { control } = setting;
    if (control.kind === "select") {
      const select = make("select", "session-select-field");
      select.id = id;
      select.dataset.setting = setting.key;
      const label = make("label", "session-setting session-select");
      label.append(`${setting.label} `, select);
      return { setting, row: label, input: select };
    }
    const button = make("button", "glyph-button session-toggle");
    button.type = "button";
    button.id = id;
    button.dataset.setting = setting.key;
    button.setAttribute("aria-label", setting.label);
    button.setAttribute("aria-pressed", "false");
    button.innerHTML = `<span aria-hidden="true"><span class="off">${control.glyphs.off}</span><span class="on">${control.glyphs.on}</span></span><span aria-hidden="true"><span class="off">${control.words.off}</span><span class="on">${control.words.on}</span></span>`;
    const name = make("span", "session-toggle-name");
    name.setAttribute("aria-hidden", "true");
    name.textContent = setting.label;
    const row = make("span", "session-setting");
    row.append(name, button);
    return { setting, row, input: button };
  }

  #value(setting: SessionSetting): SettingValue {
    return this.#values[setting.key] ?? setting.initial(this.#context);
  }

  #indicate(): void {
    const parts = this.#settings.map((setting) => ({
      setting,
      shown: setting.indicator(this.#value(setting)),
    }));
    const shown = JSON.stringify(parts.map(({ setting, shown }) => [setting.key, shown]));
    if (shown === this.#shown) return;
    this.#shown = shown;
    this.#indicators.replaceChildren(
      ...parts.map(({ setting, shown: { text, glyph, tone } }, i) => {
        const made = make("span", "session-indicator");
        made.dataset.setting = setting.key;
        if (tone) made.dataset.tone = tone;
        const read = make("span", "visually-hidden");
        read.textContent = `${setting.label} ${text}${i < parts.length - 1 ? ", " : ""}`;
        const drawn = make("span", "session-indicator-drawn");
        drawn.setAttribute("aria-hidden", "true");
        if (glyph) drawn.innerHTML = glyph;
        const word = make("span", "session-indicator-text");
        word.title = text;
        word.textContent = text;
        drawn.append(word);
        made.append(read, drawn);
        return made;
      }),
    );
  }

  #render(): void {
    for (const [i, { setting, input }] of this.#controls.entries()) {
      const value = this.#values[setting.key];
      input.disabled = this.#disabled;
      input.autofocus = i === 0 && !this.#disabled;
      if (input instanceof HTMLSelectElement && setting.control.kind === "select") {
        const options = setting.control.options(this.#context);
        if (
          input.options.length !== options.length ||
          options.some((o, j) => input.options[j]?.value !== o)
        ) {
          input.replaceChildren(...options.map((o) => new Option(o, o)));
        }
        if (typeof value === "string" && input.value !== value) input.value = value;
        if (options.length === 0) input.disabled = true;
      } else {
        input.setAttribute("aria-pressed", String(value === true));
      }
    }
    this.#indicate();
  }
}

function ruleRow(rule: Rule): HTMLLIElement {
  const row = make("li", "session-rule");
  row.dataset.rule = rule.id;
  row.dataset.text = rule.text;
  row.dataset.tool = rule.tool;
  const text = make("span", "session-rule-text");
  const words = rule.text.split(/\s+/).filter((word) => word !== "");
  words.forEach((word, i) => {
    const part = make("span", "text-break");
    part.textContent = word;
    text.append(...(i ? [" ", part] : [part]));
  });
  const revoke = make("button", "session-rule-revoke");
  revoke.type = "button";
  revoke.dataset.rule = rule.id;
  revoke.setAttribute("aria-label", revokeName(rule.tool));
  revoke.textContent = "Revoke";
  row.append(text, revoke);
  return row;
}

customElements.define(sessionSettingsTag, SessionSettings);

declare global {
  interface HTMLElementTagNameMap {
    [sessionSettingsTag]: SessionSettings;
  }
}
