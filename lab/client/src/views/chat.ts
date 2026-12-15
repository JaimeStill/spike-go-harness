// The chat view, at the base: a .fixed-rows column filling main, its one row the panes. The
// sessions pane is web-components' sl-drawer, labelled Sessions and frameless: at 48rem and wider
// it is docked beside the thread, below it a modal drawer the header's Sessions button opens. It
// holds one row of New session, which opens an empty thread whose first message starts a session,
// then Delete and its dialog (components/delete-session.ts), disabled while no session is open or
// its answer runs, over the session list (components/session-list.ts), which scrolls in its own
// region. Both are the plus-16 and trash-16 glyphs alone, named New session and Delete session,
// with no hint. Delete deletes the open session and leaves the empty thread New session opens, as
// does the stream's deletion of the session open, which drops its row on every page; a refusal
// shows as the alert, the session kept open. Choosing a session opens it, keeps its id in the
// `session` query parameter so a reload opens it again, and closes the modal drawer. The thread
// pane is a column of fixed rows around the thread: the toolbar, its start empty, reserved for the
// Agent select, and at its end the open session's settings' read-only indicators, then the Branches
// button and its dialog (components/branches.ts), on the key B, enabled from two branches on, its
// count laid over it, its rows disabled unless the answer is done, a row chosen moving the session
// to its branch and the thread read again, then the Artifacts button and its dialog
// (components/artifacts.ts), on the key A, its count laid over it, for the artifacts on the current
// branch, then the Session settings button and its dialog (components/session-settings.ts), on the
// key M, for every setting in the lab's registry (session-settings.ts), a change in the dialog
// stored at once, every control disabled while its answer runs or waits, and its Rules section the
// open session's own rules, read as the dialog opens and as the stream updates the session while it
// is open, a Revoke revoking one in any state, its refusal shown as the alert; the session's items
// in sl-chat-thread, verbose, so calls and outputs show folded, its frame the region that scrolls
// and follows new content only while the reader is at its end or has just sent a message, with a
// streaming reply shown as Streaming, each stored message offering Fork, which forks the session
// from it and opens the fork as choosing it in the list does, and a person's message Edit too,
// disabled unless the session's answer is done, each action the pencil-16 or repo-forked-16 glyph
// alone, with no hint, each call's output with its outcome, said to be cleared once the model is no
// longer sent it, and a link to each artifact it saved, which a plain press, as a row of the
// Artifacts dialog does, opens in the viewer (components/artifact-viewer.ts), closed as another
// session opens and read again as the branch moves, each image and audio clip of a message or an
// output, the two kinds captioned as the session's settings give them while its model neither takes
// the kind nor has a capability model asked about it, and slotted after the items an unfinished
// session's Continue or, in its place, the calls a waiting session's answer stopped at, in
// web-components' sl-call-decisions: a command's description over its command, each call's
// conditions as the session's settings give them, such as Network on when its session has the
// network, with no owner, which names whose call it is; any other call's arguments, and Always
// allow, labelled by what it allows, only where the call can be approved for good; the choices are
// the chat service's, and Send decisions sends them; the status bar, a line tall in every state,
// the answer's state at its start, with the session's settings' phrases while it runs, or what a
// handoff asks, or that a message's audio files are being converted, in the page's one polite live
// region, and at its end the usage slot (usage.ts), its room reserved while it is empty, before the
// session's first reply: how full the context is and the tokens the session used, such as "Context
// 62% · 48k tokens", or "62% · 48k" below 30rem, or the tokens alone when the session's alias
// compacts nothing, and, out of sight and not live, the same in words with what the last answer
// used; the alert, whichever came last of the last action's refusal and the session's failure; the
// strip of messages that wait to join the running answer, each its text and how many images and
// clips it has; the strip that says a message is being edited, and that its images and clips stay,
// with Cancel; and the composer, which takes up to four files in all, images of the service's types
// and size and audio files, refusing any other, its placeholder pairing each key's glyph with its
// verb, its field's description the keys in words, as many rows tall as that placeholder wraps to
// at its width, so its height holds as typing begins, disabled while the session waits on Continue
// or on decisions, and busy while its answer runs, Stop in Send's place and Enter queueing a
// message, or while a message's audio files are converted and sent, when Enter keeps its text in
// the field and Stop gives the message back. The messages that waited when an answer was stopped or
// failed go back into the composer, read whole once, their images and clips attached again, as does
// a message whose file can't be converted, or that the service refuses; a read that fails shows its
// problem as the alert, and is tried again on the session's next update or when it is opened again.
// Edit fills the composer with its message's text and shows the editing strip; Send then sends the
// edit in place of a message, whose images and clips the service keeps, so the composer offers no
// attachments meanwhile, and Cancel or Escape ends the edit. Ending it, or the edit's sending,
// gives the composer back the text and the attachments it held before. The header's Sessions button
// carries the count of sessions waiting on a person, laid over it, and the status line's live
// region also says, out of sight and taking no room, how many sessions other than the one open
// wait, so a person hears of one without a toast. The view's state comes from the chat service
// (services/chat.ts), which follows the event stream while the view is mounted. It renders into
// light DOM, so the page's sheet styles it.
import "@standards-lab/web-components/call-decisions.js";
import type { ChooseDetail, PendingCall } from "@standards-lab/web-components/call-decisions.js";
import "@standards-lab/web-components/chat-thread.js";
import type {
  ActionDetail,
  ArtifactDetail,
  ItemAction,
} from "@standards-lab/web-components/chat-thread.js";
import "@standards-lab/web-components/composer.js";
import "@standards-lab/web-components/drawer.js";
import type { SendDetail } from "@standards-lab/web-components/composer.js";
import pencil from "@standards-lab/web-icons/octicon/pencil-16";
import plus from "@standards-lab/web-icons/octicon/plus-16";
import repoForked from "@standards-lab/web-icons/octicon/repo-forked-16";

import {
  MAX_FILE_SIZES,
  MAX_IMAGE_SIZE,
  MAX_MEDIA,
  MEDIA_TYPES,
  mediaFiles,
} from "../attachments.ts";
import { mediaText } from "../counts.ts";
import type { MediaCounts } from "../counts.ts";
import { conditions, mediaCaption } from "../session-settings.ts";
import type { MediaKind, SessionSetting, SettingValues } from "../session-settings.ts";
import { appConfig } from "../config.ts";
import "../components/artifact-viewer.ts";
import "../components/artifacts.ts";
import type { OpenDetail } from "../components/artifacts.ts";
import "../components/branches.ts";
import "../components/delete-session.ts";
import type { DeleteDetail } from "../components/delete-session.ts";
import type { MoveDetail } from "../components/branches.ts";
import "../components/session-settings.ts";
import type { ChangeDetail, DialogDetail, RevokeDetail } from "../components/session-settings.ts";
import "../components/session-list.ts";
import { UNTITLED } from "../components/session-list.ts";
import type { SelectDetail } from "../components/session-list.ts";
import { bindCancel, bindComposer } from "../keys.ts";
import { appRouter } from "../router.ts";
import { chatAPI } from "../services/api.ts";
import type { Item, Pending, Queued, SessionState, Summary } from "../services/api.ts";
import { Chat } from "../services/chat.ts";
import { convertingText, statusText } from "../services/status.ts";
import { usageText } from "../usage.ts";

/** The chat view's tag, which the router mounts. */
export const chatTag = "app-chat";

/** The query parameter that holds the open session's id. */
export const SESSION_PARAM = "session";

/** What the composer says. */
export const PLACEHOLDER = "↵ to send · ⇧↵ for a newline";

/** The composer's keys in words, its field's accessible description. */
export const KEYS_DESCRIPTION = "Enter to send, Shift+Enter for a newline";

/** The rows the composer shows below each of its widths, in rem, narrowest first: as many as the
 * placeholder wraps to there in the widest type, mono, so its height holds as typing begins. */
export const PLACEHOLDER_ROWS: readonly { below: number; rows: number }[] = [
  { below: 17.75, rows: 3 },
  { below: 26, rows: 2 },
];

/** The rows the composer shows at `width` rem wide. */
export const placeholderRows = (width: number): number =>
  PLACEHOLDER_ROWS.find((r) => width < r.below)?.rows ?? 1;

/** What the strip of messages waiting to join the answer says above them. */
export const QUEUED = "Waiting to join the answer";

/** What the strip says while a message is being edited. */
export const EDITING = "Editing a message";

/** What the strip says while a message with `images` images and `clips` clips is being edited,
 * short enough to show whole at 390px. */
export const editingText = ({ images = 0, clips = 0 }: MediaCounts): string => {
  if (images + clips === 0) return EDITING;
  if (images + clips === 1) return `Editing · its ${images ? "image" : "clip"} stays`;
  return `Editing · its ${mediaText({ images, clips })} stay`;
};

/** What the strip of queued messages says of one's images and clips, empty for none. */
export const queuedMedia = (message: Queued): string => {
  const counts = mediaText(message);
  return counts === "" ? "" : ` · ${counts}`;
};

/** What an unfinished session says above its Continue. */
export const CUT_OFF = "A restart cut this answer off before it ended.";

/** What the live region says of `n` sessions other than the one open that wait on a person. */
export const elsewhereText = (n: number): string =>
  n === 0 ? "" : `${n} other ${n === 1 ? "session waits" : "sessions wait"} on approvals`;

/** The actions a stored item offers in a session whose answer stands at `state`: Fork on each
 * message, and Edit on a person's, enabled only once the answer is done; none on any other item. */
export const itemActions = (item: Item, state: SessionState | undefined): ItemAction[] => {
  if (item.type !== "message") return [];
  const fork: ItemAction = {
    name: "fork",
    label: "Fork",
    accessibleName: "Fork from this message",
    icon: repoForked,
  };
  if (item.role !== "user") return [fork];
  const edit: ItemAction = {
    name: "edit",
    label: "Edit",
    accessibleName: "Edit this message",
    disabled: state !== "done",
    icon: pencil,
  };
  return [edit, fork];
};

const messageText = (item: Item): string =>
  item.type === "message"
    ? item.content.flatMap((part) => (part.type === "input_text" ? [part.text] : [])).join("\n\n")
    : "";

const mediaCounts = (item: Item): Required<MediaCounts> => {
  let parts: readonly { type: string }[] = [];
  if (item.type === "message") parts = item.content;
  else if (item.type === "function_call_output" && typeof item.output !== "string") {
    parts = item.output;
  }
  const count = (type: string) => parts.filter((part) => part.type === type).length;
  return { images: count("input_image"), clips: count("go-ai:input_audio") };
};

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

const usageLabel = (text: string): HTMLElement => {
  const label = element("span", "chat-usage-label");
  label.textContent = text;
  return label;
};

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
    const fresh = element("button", "sessions-new glyph-button");
    fresh.type = "button";
    fresh.setAttribute("aria-label", "New session");
    fresh.innerHTML = plus;
    const deleter = element("lab-delete-session", "sessions-delete");
    const actions = element("div", "sessions-actions");
    actions.append(fresh, deleter);
    const list = element("lab-session-list", "sessions-list scroll-frame");
    const pane = element("div", "sessions-pane fixed-rows");
    pane.append(actions, list);
    drawer.append(pane);

    const group = element("lab-session-settings", "chat-toolbar-end session-settings");
    group.settings = chat.settings;
    const branches = element("lab-branches", "branches");
    const artifacts = element("lab-artifacts", "artifacts");
    group.append(branches, artifacts);
    const viewer = element("lab-artifact-viewer", "artifact-viewer");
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
    const usageDrawn = element("span", "chat-usage-drawn");
    usageDrawn.setAttribute("aria-hidden", "true");
    const usageWords = element("span", "visually-hidden chat-usage-words");
    usage.append(usageDrawn, usageWords);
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
    const editingNote = element("p", "chat-editing-note");
    editingNote.textContent = EDITING;
    const editingCancel = element("button", "chat-editing-cancel");
    editingCancel.type = "button";
    editingCancel.textContent = "Cancel";
    const editingStrip = element("div", "chat-editing");
    editingStrip.setAttribute("aria-label", EDITING);
    editingStrip.setAttribute("role", "group");
    editingStrip.hidden = true;
    editingStrip.append(editingNote, editingCancel);
    const composer = element("sl-composer", "chat-composer");
    composer.label = "Message";
    composer.placeholder = PLACEHOLDER;
    composer.description = KEYS_DESCRIPTION;
    composer.accept = MEDIA_TYPES;
    composer.maxFiles = MAX_MEDIA;
    composer.maxFileSize = MAX_IMAGE_SIZE;
    composer.maxFileSizes = MAX_FILE_SIZES;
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
    work.append(toolbar, thread, bar, problem, queued, editingStrip, composer);

    const panes = element("div", "chat-panes");
    panes.append(drawer, work);
    this.classList.add("fixed-rows", "chat-view");
    this.replaceChildren(panes, viewer);

    const sessionsButton = document.querySelector<HTMLButtonElement>("#sessions-button");
    const count = sessionsButton?.querySelector<HTMLElement>(".sessions-count");

    const restored = new Map<string, string>();
    const unread = new Map<string, Summary | undefined>();
    let shownCalls = "";
    let shownActions = "";
    let shownCaptions = "";
    let refused = "";
    let failed = "";
    let failedSinceRefused = false;
    let editing:
      | { session: string; entry: string; before: { value: string; files: readonly File[] } }
      | undefined;
    const endEdit = () => {
      if (!editing) return;
      composer.accept = MEDIA_TYPES;
      composer.value = editing.before.value;
      composer.files = editing.before.files;
      editing = undefined;
      editingStrip.hidden = true;
    };
    const restore = async (id: string, key: string) => {
      const unsent = await chat.unsent(id);
      if (restored.get(id) !== key) return;
      if (chat.model.open !== id) {
        restored.delete(id);
        return;
      }
      if (unsent === undefined) {
        unread.set(id, chat.model.current);
        return;
      }
      if (!unsent.length) return;
      const draft = editing?.before ?? composer;
      draft.value = [draft.value, ...unsent.map(({ text }) => text)]
        .filter((t) => t.trim() !== "")
        .join("\n\n");
      draft.files = [...draft.files, ...mediaFiles(unsent)];
    };
    const render = () => {
      const { model } = chat;
      list.sessions = model.sessions;
      list.current = model.open;
      thread.items = model.thread;
      const current = model.current;
      if (editing && editing.session !== model.open) endEdit();
      const actions = new Map(
        model.items.map((item) => [item.id, itemActions(item, current?.state)]),
      );
      const actionsKey = JSON.stringify([...actions]);
      if (actionsKey !== shownActions) {
        shownActions = actionsKey;
        thread.actions = actions;
      }
      const captioned = (kind: MediaKind, counted: keyof MediaCounts) => {
        const caption = mediaCaption(kind, chat.settings, chat.values, chat.context);
        return new Map(
          caption === undefined
            ? []
            : model.items
                .filter((item) => mediaCounts(item)[counted] > 0)
                .map((item) => [item.id, caption]),
        );
      };
      const captions = captioned("images", "images");
      const clipCaptions = captioned("audio", "clips");
      const captionsKey = JSON.stringify([[...captions], [...clipCaptions]]);
      if (captionsKey !== shownCaptions) {
        shownCaptions = captionsKey;
        thread.captions = captions;
        thread.clipCaptions = clipCaptions;
      }
      const running = current?.state === "running";
      deleter.target = current && { id: current.id, title: current.title || UNTITLED };
      deleter.disabled = current === undefined || running;
      const text = chat.converting
        ? convertingText(chat.converting)
        : statusText(current, model.connection, chat.settings);
      if (stateText.textContent !== text) stateText.textContent = text;
      const used = usageText(current?.usage);
      if (usageWords.textContent !== (used?.words ?? "")) {
        usageWords.textContent = used?.words ?? "";
        usageDrawn.replaceChildren(
          ...(used?.context ? [usageLabel("Context "), `${used.context} · `] : []),
          ...(used ? [used.tokens, usageLabel(" tokens")] : []),
        );
      }
      const failure = current?.failure ? `The answer failed: ${current.failure}` : "";
      if (chat.problem !== refused) {
        refused = chat.problem;
        failedSinceRefused = false;
      } else if (failure && failure !== failed) failedSinceRefused = true;
      failed = failure;
      const alert = refused && !failedSinceRefused ? refused : failure;
      if (problem.textContent !== alert) problem.textContent = alert;
      resume.hidden = current?.state !== "unfinished";
      const calls = current?.state === "waiting" ? (current.pending ?? []) : [];
      const values = chat.values;
      const callsKey = JSON.stringify([calls, values]);
      if (callsKey !== shownCalls) {
        shownCalls = callsKey;
        decisions.calls = calls.map((call) => pendingCall(chat.settings, values, call));
      }
      decisions.choices = chat.choices;
      decisions.busy = chat.deciding;
      composer.disabled = current?.state === "unfinished" || current?.state === "waiting";
      composer.busy = running || chat.carrying;
      const held = running ? (current?.queued ?? []) : [];
      queued.hidden = held.length === 0;
      if (
        queuedList.children.length !== held.length ||
        held.some((m, i) => queuedList.children[i]?.textContent !== m.text + queuedMedia(m))
      ) {
        queuedList.replaceChildren(
          ...held.map((m) => {
            const item = element("li", "chat-queued-item");
            const media = element("span", "text-nowrap");
            media.textContent = queuedMedia(m);
            item.append(m.text, media);
            return item;
          }),
        );
      }
      const unsent = current?.unsent ?? [];
      const key = JSON.stringify(
        unsent.map(({ text, images = 0, clips = 0 }) => [text, images, clips]),
      );
      if (current && unread.has(current.id) && unread.get(current.id) !== current) {
        unread.delete(current.id);
        restored.delete(current.id);
      }
      if (current && unsent.length === 0) restored.delete(current.id);
      if (current && unsent.length && restored.get(current.id) !== key) {
        restored.set(current.id, key);
        void restore(current.id, key);
      }
      group.context = chat.context;
      group.values = values;
      group.disabled = chat.locked;
      group.rules = chat.rules;
      branches.count = current?.branches ?? 0;
      branches.branches = chat.branches;
      branches.disabled = current?.state !== "done";
      artifacts.count = current?.artifacts ?? 0;
      artifacts.artifacts = chat.artifacts;
      viewer.session = model.open;
      viewer.artifacts = chat.artifacts;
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

    group.addEventListener(
      "dialog",
      (event) => chat.watchRules((event as CustomEvent<DialogDetail>).detail.open),
      { signal },
    );
    group.addEventListener(
      "revoke",
      (event) => void chat.revoke((event as CustomEvent<RevokeDetail>).detail.rule),
      { signal },
    );
    signal.addEventListener("abort", () => chat.watchRules(false), { once: true });

    branches.addEventListener(
      "move",
      (event) => {
        endEdit();
        void chat.move((event as CustomEvent<MoveDetail>).detail.entry);
      },
      { signal },
    );

    chat.addEventListener("move", () => viewer.restart(), { signal });
    artifacts.addEventListener(
      "open",
      (event) => viewer.show((event as CustomEvent<OpenDetail>).detail.artifact),
      { signal },
    );
    thread.addEventListener(
      "artifact",
      (event) => {
        const { id: entry, name, version } = (event as CustomEvent<ArtifactDetail>).detail;
        const item = chat.model.items.find((i) => i.id === entry);
        if (item?.type !== "function_call_output") return;
        const link = item.artifacts?.find((a) => a.name === name && a.version === version);
        if (!link) return;
        event.preventDefault();
        viewer.show({ name, version, url: link.href });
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
    deleter.addEventListener(
      "delete",
      (event) => {
        drawer.close();
        void chat.remove((event as CustomEvent<DeleteDetail>).detail.id).then((removed) => {
          if (removed) composer.focus();
        });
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
    const send = (text: string, files: File[]) => {
      const edit = editing;
      const sending = edit ? chat.edit(edit.entry, text) : chat.send(text, files);
      void sending.then((sent) => {
        if (!sent) {
          const draft = editing && editing !== edit ? editing.before : composer;
          draft.value = [text, draft.value].filter((t) => t !== "").join("\n\n");
          draft.files = [...files, ...draft.files];
          return;
        }
        if (edit && editing === edit) endEdit();
      });
    };
    const stop = () => {
      if (chat.model.current?.state !== "running" && !chat.carrying) return false;
      void chat.stop();
      return true;
    };
    const cancel = () => {
      if (!editing) return stop();
      endEdit();
      return true;
    };
    thread.addEventListener(
      "action",
      (event) => {
        const { id: entry, name } = (event as CustomEvent<ActionDetail>).detail;
        const item = chat.model.items.find((i) => i.id === entry);
        const open = chat.model.open;
        if (!item || open === undefined) return;
        if (name === "fork") {
          endEdit();
          void chat.fork(entry);
          return;
        }
        if (name !== "edit" || chat.model.current?.state !== "done") return;
        const before = editing?.before ?? { value: composer.value, files: composer.files };
        editing = { session: open, entry, before };
        composer.accept = "";
        composer.files = [];
        composer.value = messageText(item);
        editingNote.textContent = editingText(mediaCounts(item));
        editingStrip.hidden = false;
        composer.focus();
      },
      { signal },
    );
    editingCancel.addEventListener(
      "click",
      () => {
        endEdit();
        composer.focus();
      },
      { signal },
    );
    composer.addEventListener(
      "send",
      (event) => {
        const { text, files } = (event as CustomEvent<SendDetail>).detail;
        send(text, files);
      },
      { signal },
    );
    composer.addEventListener("stop", () => void stop(), { signal });
    bindComposer(composer, { queue: send, cancel }, signal);
    bindCancel(cancel, signal);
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
