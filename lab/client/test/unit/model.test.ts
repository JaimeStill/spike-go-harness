// The chat's state and the status line: each session's streamed reply is provisional, kept per
// session whichever is open, and dropped when its call is committed or discarded, or marked
// incomplete; committed items are added once, those committed while a read was on its way kept
// after it, or, once a summary moved the branch, only those appended since the move; a reread
// drops every provisional reply, which the stream delivers again; and the status line names each
// state and the model answering.

import assert from "node:assert/strict";
import { test } from "node:test";

import type { CloudEvent } from "@standards-lab/web-app-sdk/events.js";

import type { Item, Summary } from "../../src/services/api.ts";
import type { Cursor } from "@standards-lab/web-app-sdk/events.js";
import { ChatModel, EVENT } from "../../src/services/model.ts";
import { FAILED, RECONNECTING, UNFINISHED, statusText } from "../../src/services/status.ts";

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
