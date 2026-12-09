// The session settings' button and dialog, at the session toolbar's end. The button, Session
// settings on the key M, shows the values in force in short form: each setting's short text from
// the lab's registry (session-settings.ts), in its order, such as "agent · Network off", each
// value as wide as the setting's longest, so the button keeps its width as the values change.
// Where the toolbar is narrow it shows instead each setting's narrow glyph and word, such as the
// network's cloud and Off. Its name carries every value in full, "Session settings: agent, Network
// off". It opens a modal dialog of every setting, each on its row beside its visible label: a
// select, labelled by it, a fixed width whatever its option, or a toggle, a glyph button named by
// it, its glyph and its state's word, Off or On, in one footprint, pressed while on. The dialog
// opens on its first control, or on its heading while `disabled`, with no control to work; Escape
// or Close closes it, and focus goes back to the button. While `disabled`, as while the session's
// answer runs or waits, every control is disabled. A control changed sends `change` with its
// setting's key and its new value; the element shows `values` still, until the host sets them.
// Each setting's control's id is `setting-<key>`. It renders into light DOM, so the page's sheet
// styles it.

import x from "@standards-lab/web-icons/octicon/x-16";

import { possible } from "../session-settings.ts";
import type {
  Glyphed,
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

/** The button's name for the settings' short texts, in order. */
export const buttonName = (shorts: readonly string[]): string =>
  `${SESSION_SETTINGS_LABEL}: ${shorts.join(", ")}`;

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

const glyphed = ({ glyph, word }: Glyphed): HTMLSpanElement => {
  const made = make("span", "session-summary-glyphed");
  made.innerHTML = glyph;
  made.append(word);
  return made;
};

const stack = (
  values: readonly SettingValue[],
  value: SettingValue,
  each: (v: SettingValue) => Node,
) => {
  const made = make("span", "session-summary-stack");
  for (const v of values.includes(value) ? values : [...values, value]) {
    const variant = make("span", v === value ? "current" : "");
    variant.append(each(v));
    made.append(variant);
  }
  return made;
};

interface Control {
  setting: SessionSetting;
  row: HTMLElement;
  input: HTMLSelectElement | HTMLButtonElement;
}

class SessionSettings extends HTMLElement {
  readonly #button = make("button", "glyph-button session-settings-button");
  readonly #wide = make("span", "session-summary session-summary-wide");
  readonly #narrow = make("span", "session-summary session-summary-narrow");
  readonly #dialog = make("dialog", "dialog-fit session-settings-dialog");
  readonly #rows = make("div", "dialog-body session-settings-rows");
  readonly #title = make("h2", "");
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
    this.#dialog.append(header, this.#rows);
    this.#button.type = "button";
    this.#button.setAttribute("commandfor", this.#dialog.id);
    this.#button.setAttribute("command", "show-modal");
    this.#button.setAttribute("aria-label", SESSION_SETTINGS_LABEL);
    this.#button.setAttribute("aria-description", "");
    this.#button.setAttribute("interestfor", "session-settings-hint");
    this.#button.dataset.keys = SESSION_SETTINGS_KEY;
    this.#wide.setAttribute("aria-hidden", "true");
    this.#narrow.setAttribute("aria-hidden", "true");
    const key = make("span", "");
    key.setAttribute("aria-hidden", "true");
    key.innerHTML = `<kbd>${SESSION_SETTINGS_KEY.toUpperCase()}</kbd>`;
    this.#button.append(this.#wide, this.#narrow, key);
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
    this.replaceChildren(
      this.#button,
      hint("session-settings-hint", SESSION_SETTINGS_LABEL),
      this.#dialog,
    );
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

  #summarize(): void {
    const parts = this.#settings.map((setting) => ({
      setting,
      value: this.#value(setting),
      values: possible(setting, this.#context),
    }));
    const shown = JSON.stringify(parts.map(({ value, values }) => [value, values]));
    if (shown === this.#shown) return;
    this.#shown = shown;
    const wide = parts.flatMap(({ setting, value, values }, i) => [
      ...(i > 0 ? [" · "] : []),
      stack(values, value, (v) => document.createTextNode(setting.short(v))),
    ]);
    this.#wide.replaceChildren(...wide);
    const narrow = parts.flatMap(({ setting, value, values }) => {
      const { narrow } = setting;
      return narrow ? [stack(values, value, (v) => glyphed(narrow(v)))] : [];
    });
    this.#narrow.replaceChildren(...narrow);
    this.#button.setAttribute(
      "aria-label",
      buttonName(parts.map(({ setting, value }) => setting.short(value))),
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
          options.some((o, i) => input.options[i]?.value !== o)
        ) {
          input.replaceChildren(...options.map((o) => new Option(o, o)));
        }
        if (typeof value === "string" && input.value !== value) input.value = value;
        if (options.length === 0) input.disabled = true;
      } else {
        input.setAttribute("aria-pressed", String(value === true));
      }
    }
    this.#summarize();
  }
}

customElements.define(sessionSettingsTag, SessionSettings);

declare global {
  interface HTMLElementTagNameMap {
    [sessionSettingsTag]: SessionSettings;
  }
}
