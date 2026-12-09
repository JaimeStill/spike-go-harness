// The chat view, at the base: a .fixed-rows column filling main, its one row the panes. The
// sessions pane is web-components' sl-drawer, labelled Sessions and frameless: at 48rem and wider
// it is docked beside the thread, below it a modal drawer the header's Sessions button opens. It
// holds New session, which opens an empty thread whose first message starts a session, over the
// session list (components/session-list.ts), which scrolls in its own region. Choosing a session
// opens it, keeps its id in the `session` query parameter so a reload opens it again, and closes
// the modal drawer. The thread pane is a column of fixed rows around the thread: the toolbar, its
// start empty, reserved for the Agent select, and at its end the group of session settings
// (components/session-settings.ts), one control for each setting in the view's `settings`, the
// lab's registry (session-settings.ts) unless a host sets its own, showing the open session's
// settings, a change stored at once, all disabled while its answer runs or waits; the session's
// items in sl-chat-thread, verbose, so calls and outputs show folded, its frame the region that
// scrolls and follows new content only while the reader is at its end or has just sent a message,
// with a streaming reply shown as Streaming, each call's output with its outcome, and slotted after
// the items an unfinished session's Continue or, in its place, the calls a waiting session's answer
// stopped at, in web-components' sl-call-decisions: a command's description over its command, each
// call's conditions as the session's settings give them, such as Network on when its session has
// the network, with no owner, which names whose call it is; any other call's arguments, and Always
// allow, labelled by what it allows, only where the call can be approved for good; the choices are
// the chat service's, and Send decisions sends them; the status bar, a line tall in every state,
// the answer's state at its start, with the session's settings' phrases while it runs, in the
// page's one polite live region, and the usage slot, empty, at its end; the alert, the last
// action's refusal or the failure of the session's last answer; the strip of messages that wait to
// join the running answer; and the composer, its placeholder spelling out both keys, as many rows
// tall as that placeholder wraps to at its width, so its height holds as typing begins, disabled
// while the session waits on Continue or on decisions, and busy while its answer runs, Stop in
// Send's place and Enter queueing a message. The texts of messages that waited when an answer was
// stopped or failed go back into the composer. The header's Sessions button carries the count of
// sessions waiting on a person, laid over it, and the status line's live region also says, out of
// sight and taking no room, how many sessions other than the one open wait, so a person hears of
// one without a toast. The view's state comes from the chat service (services/chat.ts), which
// follows the event stream while the view is mounted. It renders into light DOM, so the page's
// sheet styles it.

import "@standards-lab/web-components/call-decisions.js";
import type { ChooseDetail, PendingCall } from "@standards-lab/web-components/call-decisions.js";
import "@standards-lab/web-components/chat-thread.js";
import "@standards-lab/web-components/composer.js";
import "@standards-lab/web-components/drawer.js";
import type { SendDetail } from "@standards-lab/web-components/composer.js";

import { SESSION_SETTINGS, conditions } from "../session-settings.ts";
import type { SessionSetting, SettingValues } from "../session-settings.ts";
import { appConfig } from "../config.ts";
import "../components/session-settings.ts";
import type { ChangeDetail } from "../components/session-settings.ts";
import "../components/session-list.ts";
import type { SelectDetail } from "../components/session-list.ts";
import { bindComposer, bindStop } from "../keys.ts";
import { appRouter } from "../router.ts";
import { chatAPI } from "../services/api.ts";
import type { Pending } from "../services/api.ts";
import { Chat } from "../services/chat.ts";
import { statusText } from "../services/status.ts";

/** The chat view's tag, which the router mounts. */
export const chatTag = "app-chat";

/** The query parameter that holds the open session's id. */
export const SESSION_PARAM = "session";

/** What the composer says. */
export const PLACEHOLDER = "↵ to send · ⇧↵ for a newline";

/** The rows the composer shows below each of its widths, in rem, narrowest first: as many as the
 * placeholder wraps to there in the widest type, mono, so its height holds as typing begins. */
export const PLACEHOLDER_ROWS: readonly { below: number; rows: number }[] = [
  { below: 23.25, rows: 2 },
];

/** The rows the composer shows at `width` rem wide. */
export const placeholderRows = (width: number): number =>
  PLACEHOLDER_ROWS.find((r) => width < r.below)?.rows ?? 1;

/** What the strip of messages waiting to join the answer says above them. */
export const QUEUED = "Waiting to join the answer";

/** What an unfinished session says above its Continue. */
export const CUT_OFF = "A restart cut this answer off before it ended.";

/** What the live region says of `n` sessions other than the one open that wait on a person. */
export const elsewhereText = (n: number): string =>
  n === 0 ? "" : `${n} other ${n === 1 ? "session waits" : "sessions wait"} on approvals`;

const pendingCall = (
  settings: readonly SessionSetting[],
  values: SettingValues,
  call: Pending,
): PendingCall => {
  const marked = conditions(settings, values, call);
  return {
    id: call.entry,
    tool: call.tool,
    arguments: call.arguments,
    ...(call.summary ? { summary: call.summary } : {}),
    ...(call.always ? { always: call.always } : {}),
    ...(marked.length ? { conditions: marked } : {}),
  };
};

const element = <K extends keyof HTMLElementTagNameMap>(
  tag: K,
  className: string,
): HTMLElementTagNameMap[K] => {
  const made = document.createElement(tag);
  made.className = className;
  return made;
};

const openedAt = (): string | undefined =>
  new URLSearchParams(location.search).get(SESSION_PARAM) ?? undefined;

class AppChat extends HTMLElement {
  #listening?: AbortController;
  #settings: readonly SessionSetting[] = SESSION_SETTINGS;
  #chat?: Chat;
  #group?: HTMLElementTagNameMap["lab-session-settings"];

  /** The session settings the toolbar offers, the lab's registry unless set. */
  get settings(): readonly SessionSetting[] {
    return this.#settings;
  }

  set settings(settings: readonly SessionSetting[]) {
    this.#settings = settings;
    if (this.#group) this.#group.settings = settings;
    if (this.#chat) this.#chat.settings = settings;
  }

  connectedCallback(): void {
    const listening = new AbortController();
    this.#listening = listening;
    const { signal } = listening;
    const router = appRouter();
    const chat = new Chat(
      chatAPI(new URL(appConfig().apiBase, document.baseURI).href),
      this.#settings,
    );
    this.#chat = chat;

    const drawer = element("sl-drawer", "chat-sessions");
    drawer.id = "sessions";
    drawer.label = "Sessions";
    drawer.frameless = true;
    const fresh = element("button", "sessions-new");
    fresh.type = "button";
    fresh.textContent = "New session";
    const list = element("lab-session-list", "sessions-list scroll-frame");
    const pane = element("div", "sessions-pane fixed-rows");
    pane.append(fresh, list);
    drawer.append(pane);

    const group = element("lab-session-settings", "chat-toolbar-end session-settings");
    group.settings = this.#settings;
    this.#group = group;
    const toolbar = element("div", "chat-toolbar");
    toolbar.append(element("div", "chat-toolbar-start"), group);
    const thread = element("sl-chat-thread", "chat-thread");
    thread.verbose = true;
    const resume = element("div", "chat-continue");
    resume.slot = "after";
    resume.hidden = true;
    const cutOff = element("p", "chat-continue-note");
    cutOff.textContent = CUT_OFF;
    const resumeButton = element("button", "chat-continue-button");
    resumeButton.type = "button";
    resumeButton.textContent = "Continue";
    resume.append(cutOff, resumeButton);
    const decisions = element("sl-call-decisions", "chat-decisions");
    decisions.slot = "after";
    thread.append(resume, decisions);
    const status = element("p", "chat-status status-line");
    status.setAttribute("role", "status");
    const stateText = element("span", "chat-status-text");
    const elsewhere = element("span", "visually-hidden chat-elsewhere");
    status.append(stateText, elsewhere);
    const usage = element("span", "chat-usage");
    const bar = element("div", "chat-bar");
    bar.append(status, usage);
    const problem = element("p", "chat-problem");
    problem.setAttribute("role", "alert");
    const queuedList = element("ol", "chat-queued-list list-bare");
    const queuedNote = element("p", "chat-queued-note text-quiet-xs");
    queuedNote.textContent = QUEUED;
    const queued = element("div", "chat-queued");
    queued.setAttribute("aria-label", "Queued messages");
    queued.setAttribute("role", "group");
    queued.hidden = true;
    queued.append(queuedNote, queuedList);
    const composer = element("sl-composer", "chat-composer");
    composer.label = "Message";
    composer.placeholder = PLACEHOLDER;
    const rows = new ResizeObserver(([entry]) => {
      const rem = parseFloat(getComputedStyle(document.documentElement).fontSize);
      const width = entry?.borderBoxSize[0]?.inlineSize ?? 0;
      const fit = placeholderRows(width / rem);
      if (composer.minRows !== fit) composer.minRows = fit;
    });
    rows.observe(composer);
    signal.addEventListener("abort", () => rows.disconnect(), { once: true });
    const work = element("section", "chat-work fixed-rows");
    work.setAttribute("aria-label", "Thread");
    work.append(toolbar, thread, bar, problem, queued, composer);

    const panes = element("div", "chat-panes");
    panes.append(drawer, work);
    this.classList.add("fixed-rows", "chat-view");
    this.replaceChildren(panes);

    const sessionsButton = document.querySelector<HTMLButtonElement>("#sessions-button");
    const count = sessionsButton?.querySelector<HTMLElement>(".sessions-count");

    const restored = new Map<string, string>();
    let shownCalls = "";
    const render = () => {
      const { model } = chat;
      list.sessions = model.sessions;
      list.current = model.open;
      thread.items = model.thread;
      const current = model.current;
      const running = current?.state === "running";
      const text = statusText(current, model.connection, chat.settings);
      if (stateText.textContent !== text) stateText.textContent = text;
      const alert =
        chat.problem || (current?.failure ? `The answer failed: ${current.failure}` : "");
      if (problem.textContent !== alert) problem.textContent = alert;
      resume.hidden = current?.state !== "unfinished";
      const calls = current?.state === "waiting" ? (current.pending ?? []) : [];
      const values = chat.values;
      const callsKey = JSON.stringify([calls, chat.settings.map((s) => s.key), values]);
      if (callsKey !== shownCalls) {
        shownCalls = callsKey;
        decisions.calls = calls.map((call) => pendingCall(chat.settings, values, call));
      }
      decisions.choices = chat.choices;
      decisions.busy = chat.deciding;
      composer.disabled = current?.state === "unfinished" || current?.state === "waiting";
      composer.busy = running;
      const held = running ? (current?.queued ?? []) : [];
      queued.hidden = held.length === 0;
      if (
        queuedList.children.length !== held.length ||
        held.some((t, i) => queuedList.children[i]?.textContent !== t)
      ) {
        queuedList.replaceChildren(
          ...held.map((t) => {
            const item = element("li", "chat-queued-item text-truncate");
            item.textContent = t;
            return item;
          }),
        );
      }
      const unsent = current?.unsent ?? [];
      const key = unsent.join("\u0000");
      if (current && unsent.length && restored.get(current.id) !== key) {
        restored.set(current.id, key);
        composer.value = [composer.value, ...unsent].filter((t) => t.trim() !== "").join("\n\n");
      }
      group.context = chat.context;
      group.values = values;
      group.disabled = chat.locked;
      const waiting = model.waiting;
      if (count && sessionsButton) {
        count.hidden = waiting === 0;
        count.textContent = String(waiting);
        sessionsButton.setAttribute(
          "aria-label",
          waiting === 0 ? "Sessions" : `Sessions, ${waiting} waiting`,
        );
      }
      const others = elsewhereText(
        model.sessions.filter((s) => s.state === "waiting" && s.id !== model.open).length,
      );
      if (elsewhere.textContent !== others) elsewhere.textContent = others;
      if (openedAt() !== model.open) void router.query({ [SESSION_PARAM]: model.open });
    };
    chat.addEventListener("change", render, { signal });
    group.addEventListener(
      "change",
      (event) => {
        if (!(event instanceof CustomEvent)) return;
        const { key, value } = (event as CustomEvent<ChangeDetail>).detail;
        void chat.set(key, value);
      },
      { signal },
    );

    list.addEventListener(
      "select",
      (event) => {
        drawer.close();
        void chat.select((event as CustomEvent<SelectDetail>).detail.id);
      },
      { signal },
    );
    fresh.addEventListener(
      "click",
      () => {
        drawer.close();
        void chat.select(undefined);
        composer.focus();
      },
      { signal },
    );
    resumeButton.addEventListener("click", () => void chat.resume(), { signal });
    decisions.addEventListener(
      "choose",
      (event) => {
        const { id, choice } = (event as CustomEvent<ChooseDetail>).detail;
        chat.choose(id, choice);
      },
      { signal },
    );
    decisions.addEventListener("decide", () => void chat.decide(), { signal });
    const send = (text: string) =>
      void chat.send(text).then((sent) => {
        if (!sent) composer.value = [text, composer.value].filter((t) => t !== "").join("\n\n");
      });
    const stop = () => {
      if (chat.model.current?.state !== "running") return false;
      void chat.stop();
      return true;
    };
    composer.addEventListener(
      "send",
      (event) => send((event as CustomEvent<SendDetail>).detail.text),
      { signal },
    );
    composer.addEventListener("stop", () => void stop(), { signal });
    bindComposer(composer, { queue: send, stop }, signal);
    bindStop(stop, signal);
    sessionsButton?.addEventListener(
      "click",
      () => {
        if (drawer.matches(":state(docked)")) list.focusCurrent();
        else drawer.show();
      },
      { signal },
    );

    void chat.start(openedAt(), signal);
    render();
  }

  disconnectedCallback(): void {
    this.#listening?.abort();
    this.#chat = undefined;
    this.#group = undefined;
  }
}

customElements.define(chatTag, AppChat);
