// The chat's state and the status line: each session's streamed reply is provisional, kept per
// session whichever is open, and dropped when its call is committed or discarded, or marked
// incomplete; committed items are added once, those committed while a read was on its way kept
// after it, or, once a summary moved the branch, only those appended since the move; a reread drops
// every provisional reply, which the stream delivers again; and the status line names each state,
// the model answering, and what a handoff asks; the counts in words; and the media's captions by
// whether an alias takes each kind or has it covered; and each session that leaves the list is told
// of.

import assert from "node:assert/strict";
import { test } from "node:test";

import type { CloudEvent } from "@standards-lab/web-app-sdk/events.js";

import type { Item, Summary } from "../../src/services/api.ts";
import type { Cursor } from "@standards-lab/web-app-sdk/events.js";
import { ChatModel, EVENT } from "../../src/services/model.ts";
import {
  FAILED,
  RECONNECTING,
  UNFINISHED,
  convertingText,
  statusText,
} from "../../src/services/status.ts";
import { mediaText } from "../../src/counts.ts";
import { SESSION_SETTINGS, mediaCaption } from "../../src/session-settings.ts";

const A = "01a25b41-0000-7000-8000-00000000000a";
const B = "01a25b41-0000-7000-8000-00000000000b";

const summary = (id: string, fields: Partial<Summary> = {}): Summary => ({
  id,
  title: "",
  state: "done",
  activity: "2026-12-09T09:00:00Z",
  waiting: 0,
  settings: { model: "agent", network: false },
  branches: 1,
  artifacts: 0,
  ...fields,
});

const event = (type: string, subject: string, data: unknown): CloudEvent => ({
  specversion: "1.0",
  id: "1",
  source: "/harness-lab",
  type,
  subject,
  data,
});

const text = (call: number, delta: string) => ({ call, index: 0, kind: "text", text: delta });

const said = (id: string, words: string): Item => ({
  type: "message",
  id,
  role: "assistant",
  status: "completed",
  content: [{ type: "output_text", text: words }],
});

const texts = (model: ChatModel) =>
  model.thread.map((item) =>
    item.type === "message"
      ? `${item.status ?? "-"}: ${item.content.map((p) => ("text" in p ? p.text : "")).join("")}`
      : item.type,
  );

test("a streamed reply shows in progress until the append that commits its call", () => {
  const model = new ChatModel();
  model.replace({ sessions: [summary(A)], cursor: "c" as Cursor });
  model.select(A);
  model.apply(event(EVENT.streamed, A, text(1, "Hel")));
  model.apply(event(EVENT.streamed, A, text(1, "lo")));
  assert.deepEqual(texts(model), ["in_progress: Hello"]);
  assert.equal(model.streaming, true);

  model.apply(event(EVENT.appended, A, { items: [said("e1", "Hello.")], committed: 1 }));
  assert.deepEqual(texts(model), ["completed: Hello."]);
  assert.equal(model.streaming, false);
  model.apply(event(EVENT.appended, A, { items: [said("e1", "Hello.")] }));
  assert.deepEqual(texts(model), ["completed: Hello."], "an item is added once");
});

test("a discarded call's text is dropped, and a cancelled one is incomplete", () => {
  const model = new ChatModel();
  model.select(A);
  model.apply(event(EVENT.streamed, A, text(1, "Broken")));
  model.apply(event(EVENT.discarded, A, { call: 1 }));
  assert.deepEqual(texts(model), []);
  model.apply(event(EVENT.streamed, A, text(1, "Half")));
  model.apply(event(EVENT.incomplete, A, { call: 1 }));
  assert.deepEqual(texts(model), ["incomplete: Half"]);
  assert.equal(model.streaming, false);
});

test("each session keeps its own streaming reply, and a reread drops them all", () => {
  const model = new ChatModel();
  model.select(A);
  model.apply(event(EVENT.streamed, B, text(1, "Elsewhere")));
  assert.deepEqual(texts(model), []);
  model.select(B);
  assert.deepEqual(texts(model), ["in_progress: Elsewhere"]);
  model.replace({ sessions: [summary(B)], cursor: "c" as Cursor });
  assert.deepEqual(texts(model), []);
});

test("a thread's read keeps the items committed while it was on its way", () => {
  const model = new ChatModel();
  model.select(A);
  model.apply(event(EVENT.appended, A, { items: [said("e2", "Later.")] }));
  model.read({ session: summary(A), items: [said("e1", "First.")], cursor: "c" as Cursor });
  assert.deepEqual(texts(model), ["completed: First.", "completed: Later."]);
  model.read({ session: summary(B), items: [said("e9", "Other.")], cursor: "c" as Cursor });
  assert.deepEqual(
    texts(model),
    ["completed: First.", "completed: Later."],
    "another session's read",
  );
});

test("a summary whose last entry moved with no append moves the branch, and the next read replaces the items, keeping those appended since", () => {
  const model = new ChatModel();
  model.select(A);
  model.read({
    session: summary(A, { last: "e2" }),
    items: [said("e1", "First."), said("e2", "Second.")],
    cursor: "c" as Cursor,
  });
  model.apply(event(EVENT.appended, A, { items: [said("e3", "Third.")] }));
  assert.equal(model.apply(event(EVENT.updated, A, summary(A, { last: "e3" }))), false, "append");
  assert.equal(model.apply(event(EVENT.updated, A, summary(A, { last: "e3" }))), false, "same");
  assert.equal(model.apply(event(EVENT.updated, B, summary(B, { last: "x" }))), false, "other");
  assert.equal(model.apply(event(EVENT.updated, A, summary(A, { last: "e1" }))), true, "move");
  model.apply(event(EVENT.appended, A, { items: [said("e4", "Edited.")] }));
  model.read({
    session: summary(A, { last: "e1" }),
    items: [said("e1", "First.")],
    cursor: "c" as Cursor,
  });
  assert.deepEqual(texts(model), ["completed: First.", "completed: Edited."]);
});

test("the sessions are newest first, and the count is of those waiting", () => {
  const model = new ChatModel();
  model.apply(event(EVENT.updated, A, summary(A, { state: "waiting", waiting: 2 })));
  model.apply(event(EVENT.updated, B, summary(B)));
  assert.deepEqual(
    model.sessions.map(({ id }) => id),
    [B, A],
  );
  assert.equal(model.waiting, 1);
});

test("the status line names each state, and the running session's model and network", () => {
  assert.equal(statusText(undefined, "live"), "");
  assert.equal(statusText(summary(A, { state: "running" }), "live"), "Answering on agent");
  assert.equal(
    statusText(
      summary(A, { state: "running", settings: { model: "agent", network: true } }),
      "live",
    ),
    "Answering on agent · network on",
  );
  assert.equal(
    statusText(
      summary(A, {
        state: "running",
        settings: { model: "frontier", network: false },
        retrying: true,
      }),
      "live",
    ),
    "Retrying on frontier",
  );
  assert.equal(
    statusText(summary(A, { state: "waiting", waiting: 1 }), "live"),
    "Waiting on 1 approval",
  );
  assert.equal(
    statusText(summary(A, { state: "waiting", waiting: 3 }), "live"),
    "Waiting on 3 approvals",
  );
  assert.equal(statusText(summary(A, { state: "unfinished" }), "live"), UNFINISHED);
  assert.equal(statusText(summary(A, { failure: "the model refused" }), "live"), FAILED);
  assert.equal(statusText(summary(A), "live"), "");
  assert.equal(statusText(summary(A, { state: "running" }), "reconnecting"), RECONNECTING);
});

test("the status line names what a handoff asks of each capability model while the answer runs, and the clips being converted", () => {
  const says = (fields: Partial<Summary>) => statusText(summary(A, fields), "live");
  const running = { state: "running" } as const;
  assert.equal(says({ ...running, handoff: { images: 2 } }), "Asking vision about 2 images");
  assert.equal(says({ ...running, handoff: { clips: 1 } }), "Asking audio about 1 clip");
  assert.equal(
    says({ ...running, retrying: true, handoff: { images: 1, clips: 3 } }),
    "Asking vision about 1 image, audio 3 clips",
  );
  assert.equal(says({ handoff: { images: 2 } }), "", "an answer that ended asks nothing");
  assert.equal(
    statusText(summary(A, { ...running, handoff: { images: 2 } }), "reconnecting"),
    RECONNECTING,
  );
  assert.deepEqual([1, 2].map(convertingText), ["Converting 1 clip", "Converting 2 clips"]);
});

test("a message's images and clips are counted in words", () => {
  assert.deepEqual([{}, { images: 1 }, { clips: 2 }, { images: 2, clips: 1 }].map(mediaText), [
    "",
    "1 image",
    "2 clips",
    "2 images and 1 clip",
  ]);
});

test("a kind of media is captioned only for a listed alias that neither takes it nor has it covered", () => {
  const aliases = [
    { name: "text", images: false, audio: false, images_covered: false, audio_covered: true },
    { name: "eyes", images: true, audio: false, images_covered: false, audio_covered: false },
  ];
  const captions = (model: string) =>
    (["images", "audio"] as const).map((kind) =>
      mediaCaption(kind, SESSION_SETTINGS, { model, network: false }, { aliases }),
    );
  assert.deepEqual(captions("text"), ["Not sent: text cannot receive images", undefined]);
  assert.deepEqual(captions("eyes"), [undefined, "Not sent: eyes cannot receive audio"]);
  assert.deepEqual(captions("gone"), [undefined, undefined]);
});

const output = (id: string, outcome: string): Item => ({
  type: "function_call_output",
  id,
  call_id: "c",
  output: "whole",
  outcome,
});

const marker = (id: string): Item => ({ type: "compaction", id, summary: "S" });

const line = (model: ChatModel): string[] =>
  model.items.map((item) =>
    item.type === "function_call_output" ? `${item.id} ${item.outcome}` : item.id,
  );

test("what an append changes in the items before it outlives a read that was on its way, and not a move", () => {
  const model = new ChatModel();
  model.update(summary(A, { last: "3" }));
  model.select(A);
  const early = {
    session: summary(A, { last: "3" }),
    items: [said("1", "one"), output("2", "Ran"), said("3", "three")],
    cursor: "1.1" as Cursor,
  };
  model.apply(
    event(EVENT.appended, A, {
      items: [],
      outcomes: { 2: "Ran · cleared" },
      markers: [
        { before: "3", item: marker("4") },
        { before: "3", item: marker("5") },
        { item: marker("6") },
      ],
    }),
  );
  model.apply(event(EVENT.updated, A, summary(A, { last: "5" })));
  model.read(early);
  const compacted = ["1", "2 Ran · cleared", "4", "5", "3", "6"];
  assert.deepEqual(line(model), compacted);
  model.read({ ...early, session: summary(A, { last: "5" }), items: [...model.items] });
  assert.deepEqual(line(model), compacted, "a read that has them already adds none again");

  assert.equal(model.apply(event(EVENT.updated, A, summary(A, { last: "3" }))), true);
  model.read(early);
  assert.deepEqual(line(model), ["1", "2 Ran", "3"], "another branch has none of them");
});

test("each session that leaves the list is told of once, by its deletion or by a reread that lacks it", () => {
  const model = new ChatModel();
  const gone: string[] = [];
  model.addEventListener("remove", (event) => {
    gone.push((event as CustomEvent<{ id: string }>).detail.id);
  });
  const cursor = "1.0" as Cursor;
  model.replace({ sessions: [summary(A), summary(B)], cursor });
  model.apply(event(EVENT.deleted, A, { id: A }));
  model.remove(A);
  assert.deepEqual(gone, [A]);
  model.replace({ sessions: [], cursor });
  assert.deepEqual(gone, [A, B]);
});
