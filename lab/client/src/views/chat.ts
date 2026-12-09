// The chat view, at the base: a .fixed-rows column filling main, its one row the panes. The
// sessions pane is web-components' sl-drawer, labelled Sessions and frameless: at 48rem and wider
// it is docked beside the thread, below it a modal drawer the header's Sessions button opens. It
// holds New session, which opens an empty thread whose first message starts a session, over the
// session list (components/session-list.ts), which scrolls in its own region. Choosing a session
// opens it, keeps its id in the `session` query parameter so a reload opens it again, and closes
// the modal drawer. The thread pane is a column of fixed rows around the thread: the toolbar, its
// start empty and its end reserved for the model and network controls; the session's items in
// sl-chat-thread, verbose, so calls and outputs show folded, its frame the region that scrolls and
// follows new content only while the reader is at its end or has just sent a message, with a
// streaming reply shown as Streaming and an unfinished session's Continue slotted after the items,
// where approvals wait; the status bar, a line tall in every state, the answer's state at its
// start, in the page's one polite live region, and the usage slot, empty, at its end; the refusal
// of the last action; and the composer, disabled while the session waits on Continue or on
// decisions. The header's Sessions button carries the count of sessions waiting on a person,
// laid over it. The view's state comes from the chat service (services/chat.ts), which follows
// the event stream while the view is mounted. It renders into light DOM, so the page's sheet
// styles it.

import "@standards-lab/web-components/chat-thread.js";
import "@standards-lab/web-components/composer.js";
import "@standards-lab/web-components/drawer.js";
import type { SendDetail } from "@standards-lab/web-components/composer.js";

import { appConfig } from "../config.ts";
import "../components/session-list.ts";
import type { SelectDetail } from "../components/session-list.ts";
import { bindComposer } from "../keys.ts";
import { appRouter } from "../router.ts";
import { chatAPI } from "../services/api.ts";
import { Chat } from "../services/chat.ts";
import { statusText } from "../services/status.ts";

/** The chat view's tag, which the router mounts. */
export const chatTag = "app-chat";

/** The query parameter that holds the open session's id. */
export const SESSION_PARAM = "session";

/** What the composer says. */
export const PLACEHOLDER = "Send a message";

/** What an unfinished session says above its Continue. */
export const CUT_OFF = "A restart cut this answer off before it ended.";

const element = <K extends keyof HTMLElementTagNameMap>(
  tag: K,
  className: string,
): HTMLElementTagNameMap[K] => {
  const made = document.createElement(tag);
  made.className = className;
  return made;
};

/** The session the location opens; the router mounts a view before its own match is current. */
const openedAt = (): string | undefined =>
  new URLSearchParams(location.search).get(SESSION_PARAM) ?? undefined;

class AppChat extends HTMLElement {
  #listening?: AbortController;

  connectedCallback(): void {
    const listening = new AbortController();
    this.#listening = listening;
    const { signal } = listening;
    const router = appRouter();
    const chat = new Chat(chatAPI(new URL(appConfig().apiBase, document.baseURI).href));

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

    const toolbar = element("div", "chat-toolbar");
    toolbar.append(element("div", "chat-toolbar-start"), element("div", "chat-toolbar-end"));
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
    thread.append(resume);
    const status = element("p", "chat-status status-line");
    status.setAttribute("role", "status");
    const usage = element("span", "chat-usage");
    const bar = element("div", "chat-bar");
    bar.append(status, usage);
    const problem = element("p", "chat-problem");
    problem.setAttribute("role", "alert");
    const composer = element("sl-composer", "chat-composer");
    composer.label = "Message";
    composer.placeholder = PLACEHOLDER;
    const work = element("section", "chat-work fixed-rows");
    work.setAttribute("aria-label", "Thread");
    work.append(toolbar, thread, bar, problem, composer);

    const panes = element("div", "chat-panes");
    panes.append(drawer, work);
    this.classList.add("fixed-rows", "chat-view");
    this.replaceChildren(panes);

    const sessionsButton = document.querySelector<HTMLButtonElement>("#sessions-button");
    const count = sessionsButton?.querySelector<HTMLElement>(".sessions-count");

    const render = () => {
      const { model } = chat;
      list.sessions = model.sessions;
      list.current = model.open;
      thread.items = model.thread;
      const current = model.current;
      const text = statusText(current, model.connection);
      if (status.textContent !== text) status.textContent = text;
      if (problem.textContent !== chat.problem) problem.textContent = chat.problem;
      resume.hidden = current?.state !== "unfinished";
      composer.disabled = current?.state === "unfinished" || current?.state === "waiting";
      const waiting = model.waiting;
      if (count && sessionsButton) {
        count.hidden = waiting === 0;
        count.textContent = String(waiting);
        sessionsButton.setAttribute(
          "aria-label",
          waiting === 0 ? "Sessions" : `Sessions, ${waiting} waiting`,
        );
      }
      if (openedAt() !== model.open) void router.query({ [SESSION_PARAM]: model.open });
    };
    chat.addEventListener("change", render, { signal });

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
    composer.addEventListener(
      "send",
      (event) => {
        const { text } = (event as CustomEvent<SendDetail>).detail;
        void chat.send(text).then((sent) => {
          if (!sent && composer.value === "") composer.value = text;
        });
      },
      { signal },
    );
    bindComposer(composer, signal);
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
  }
}

customElements.define(chatTag, AppChat);
