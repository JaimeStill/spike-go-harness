// The answer settings' group, at the session toolbar's end: a control for each setting the lab's
// registry (answer-settings.ts) declares, in its order, each a fixed width. A select is labelled by
// its setting's label; a toggle is a glyph button named by it, its glyph and its state's word, Off
// or On, in one footprint, pressed while on, its label shown as its hint in the toolbar, where it
// has no visible label. The group holds as many controls as there are slots, three below 48rem and
// five at 48rem and wider, so the toolbar stays one row; when the settings outnumber the slots, the
// first fill all but the last slot, and the last holds Answer settings, a glyph button that opens a
// modal dialog of the rest, each on its row beside its visible label, with no hint to cover the
// next row. The dialog opens on its first control, or on its heading while `disabled`, with no
// control to work; Escape or Close closes it, and focus goes back to the button. While `disabled`,
// as while an answer runs, every control is disabled. A control changed sends `change` with its
// setting's key and its new value; the group shows `values` still, until the host sets them. Each
// setting's id is `setting-<key>`. It renders into light DOM, so the page's sheet styles it.

import sliders from "@standards-lab/web-icons/octicon/sliders-16";
import x from "@standards-lab/web-icons/octicon/x-16";

import type { AnswerSetting, SettingContext, SettingValue } from "../answer-settings.ts";

/** The tag the element defines. */
export const answerSettingsTag = "lab-answer-settings";

/** What the disclosure of the settings that don't fit is called. */
export const DISCLOSURE_LABEL = "Answer settings";

/** The slots below 48rem and at 48rem and wider. */
export const SLOTS = { narrow: 3, wide: 5 };

/** `change`'s detail: the setting's key and its new value. */
export interface ChangeDetail {
  key: string;
  value: SettingValue;
}

const WIDE = "(width >= 48rem)";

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
  setting: AnswerSetting;
  element: HTMLElement;
  input: HTMLSelectElement | HTMLButtonElement;
}

class AnswerSettings extends HTMLElement {
  readonly #wide = matchMedia(WIDE);
  readonly #inline = make("div", "answer-settings-inline");
  readonly #more = make("button", "glyph-button answer-settings-more");
  readonly #dialog = make("dialog", "dialog-fit answer-settings-dialog");
  readonly #rows = make("div", "dialog-body answer-settings-rows");
  readonly #title = make("h2", "");
  #controls: Control[] = [];
  #settings: readonly AnswerSetting[] = [];
  #values: ReadonlyMap<string, SettingValue> = new Map();
  #context: SettingContext = { aliases: [] };
  #disabled = false;
  #listening?: AbortController;

  constructor() {
    super();
    this.#dialog.id = "answer-settings";
    this.#dialog.setAttribute("aria-labelledby", "answer-settings-title");
    this.#title.id = "answer-settings-title";
    this.#title.tabIndex = -1;
    this.#title.textContent = DISCLOSURE_LABEL;
    const close = make("button", "glyph-button");
    close.type = "button";
    close.setAttribute("commandfor", this.#dialog.id);
    close.setAttribute("command", "close");
    close.setAttribute("aria-label", "Close");
    close.setAttribute("aria-description", "");
    close.setAttribute("interestfor", "answer-settings-close-hint");
    close.innerHTML = `${x}<span aria-hidden="true"><kbd>Esc</kbd></span>`;
    const header = make("header", "dialog-header");
    header.append(this.#title, close, hint("answer-settings-close-hint", "Close"));
    this.#dialog.append(header, this.#rows);
    this.#more.type = "button";
    this.#more.setAttribute("commandfor", this.#dialog.id);
    this.#more.setAttribute("command", "show-modal");
    this.#more.setAttribute("aria-label", DISCLOSURE_LABEL);
    this.#more.setAttribute("aria-description", "");
    this.#more.setAttribute("interestfor", "answer-settings-hint");
    this.#more.innerHTML = sliders;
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
    this.#listening = new AbortController();
    this.#wide.addEventListener("change", () => this.#place(), {
      signal: this.#listening.signal,
    });
    this.replaceChildren(
      this.#inline,
      this.#more,
      hint("answer-settings-hint", DISCLOSURE_LABEL),
      this.#dialog,
    );
    this.#place();
  }

  disconnectedCallback(): void {
    this.#listening?.abort();
  }

  /** The settings, in order. */
  set settings(settings: readonly AnswerSetting[]) {
    this.#settings = settings;
    this.#controls = settings.map((setting) => this.#build(setting));
    this.#place();
    this.#render();
  }

  get settings(): readonly AnswerSetting[] {
    return this.#settings;
  }

  /** Each setting's value, by its key. */
  set values(values: ReadonlyMap<string, SettingValue>) {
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

  #build(setting: AnswerSetting): Control {
    const id = `setting-${setting.key}`;
    const { control } = setting;
    if (control.kind === "select") {
      const select = make("select", "answer-select-field");
      select.id = id;
      select.dataset.setting = setting.key;
      const label = make("label", "answer-setting answer-select");
      label.append(`${setting.label} `, select);
      return { setting, element: label, input: select };
    }
    const button = make("button", "glyph-button answer-toggle");
    button.type = "button";
    button.id = id;
    button.dataset.setting = setting.key;
    button.setAttribute("aria-label", setting.label);
    button.setAttribute("aria-description", "");
    button.setAttribute("aria-pressed", "false");
    button.innerHTML = `<span aria-hidden="true"><span class="off">${control.glyphs.off}</span><span class="on">${control.glyphs.on}</span></span><span aria-hidden="true"><span class="off">${control.words.off}</span><span class="on">${control.words.on}</span></span>`;
    const name = make("span", "answer-toggle-name");
    name.setAttribute("aria-hidden", "true");
    name.textContent = setting.label;
    const wrap = make("span", "answer-setting");
    wrap.append(name, button, hint(`${id}-hint`, setting.label));
    return { setting, element: wrap, input: button };
  }

  #place(): void {
    const slots = this.#wide.matches ? SLOTS.wide : SLOTS.narrow;
    const overflowing = this.#controls.length > slots;
    const shown = overflowing ? slots - 1 : this.#controls.length;
    this.#inline.replaceChildren(...this.#controls.slice(0, shown).map((c) => c.element));
    const rest = this.#controls.slice(shown);
    this.#rows.replaceChildren(...rest.map((c) => c.element));
    for (const [i, { input }] of this.#controls.entries()) {
      input.autofocus = i === shown;
      if (!(input instanceof HTMLButtonElement)) continue;
      if (i < shown) input.setAttribute("interestfor", `${input.id}-hint`);
      else input.removeAttribute("interestfor");
    }
    this.#more.hidden = !overflowing;
    if (!overflowing && this.#dialog.open) this.#dialog.close();
  }

  #render(): void {
    this.#title.autofocus = this.#disabled;
    for (const { setting, input } of this.#controls) {
      const value = this.#values.get(setting.key);
      input.disabled = this.#disabled;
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
  }
}

customElements.define(answerSettingsTag, AnswerSettings);

declare global {
  interface HTMLElementTagNameMap {
    [answerSettingsTag]: AnswerSettings;
  }
}
