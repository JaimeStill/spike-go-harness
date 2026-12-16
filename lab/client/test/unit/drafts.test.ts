// The page's drafts: one for each session and name, kept apart, dropped once saved, discarded, or
// its session deleted; whether any has changed; and what the status line says of one, why it can't
// be saved yet ahead of why its last save failed, a refusal for a busy session gone once the page
// sees the answer.

import assert from "node:assert/strict";
import { test } from "node:test";

import { Drafts, KEPT, SAVING, UNCHANGED, draftStatus, refusalText } from "../../src/drafts.ts";
import { readText } from "../../src/lines.ts";
import type { TextFile } from "../../src/lines.ts";
import { SAVE_BUSY } from "../../src/services/api.ts";
import type { Artifact } from "../../src/services/api.ts";

const version = (name: string): Artifact => ({
  entry: "entry-1",
  index: 0,
  name,
  version: 3,
  media_type: "text/plain",
  size: 5,
  saved_by: "assistant",
  url: `/api/${name}`,
});

const original = readText(new TextEncoder().encode("a\r\nb")) as TextFile;

test("a draft belongs to its session and name, and keeps the version and the text it began from", () => {
  const drafts = new Drafts();
  const draft = drafts.begin("s1", version("a"), original);
  const other = drafts.begin("s2", version("a"), original);
  drafts.begin("s1", version("b"), original);
  draft.text = "mine";
  assert.equal(drafts.of("s1", "a"), draft);
  assert.equal(drafts.of("s2", "a"), other);
  assert.equal(other.text, "a\nb");
  assert.deepEqual([draft.from.version, draft.original.text], [3, "a\nb"]);
  drafts.drop(draft);
  assert.equal(drafts.of("s1", "a"), undefined);
  assert.ok(drafts.of("s1", "b"));
  drafts.forget("s1");
  assert.equal(drafts.of("s1", "b"), undefined);
  assert.equal(drafts.of("s2", "a"), other);
});

test("the drafts have changed while any one's text differs from its version's", () => {
  const drafts = new Drafts();
  assert.equal(drafts.changed, false);
  const draft = drafts.begin("s1", version("a"), original);
  drafts.begin("s1", version("b"), original);
  assert.equal(drafts.changed, false);
  draft.text = "mine";
  assert.equal(drafts.changed, true);
  draft.text = "a\nb";
  assert.equal(drafts.changed, false);
});

test("a changed draft saves once the answer is done, and the status line says why one can't", () => {
  const draft = new Drafts().begin("s1", version("a"), original);
  assert.deepEqual(draftStatus(draft, "done"), { saves: false, text: UNCHANGED });
  draft.text = "mine";
  assert.deepEqual(draftStatus(draft, "done"), { saves: true, text: "" });
  for (const [state, why] of [
    ["running", "Waiting for the answer to end."],
    ["waiting", "Waiting on your decisions."],
    ["unfinished", "Continue the unfinished answer first."],
  ] as const) {
    assert.deepEqual(draftStatus(draft, state), { saves: false, text: `${why} ${KEPT}` });
  }
  draft.saving = true;
  assert.deepEqual(draftStatus(draft, "done"), { saves: false, text: SAVING });
});

test("a refusal shows, and the text can be saved again; one for a busy session goes once it isn't done", () => {
  const drafts = new Drafts();
  const draft = drafts.begin("s1", version("a"), original);
  draft.text = "mine";
  const problem = { status: 422, title: "Refused" };
  draft.refusal = { ...problem, type: "urn:x", detail: "Line 2 has no comma." };
  drafts.settle("s1");
  assert.deepEqual(draftStatus(draft, "done"), {
    saves: true,
    text: `Line 2 has no comma. ${KEPT}`,
  });
  draft.refusal = { ...problem, type: SAVE_BUSY, detail: "An answer is running." };
  drafts.settle("s2");
  assert.equal(draftStatus(draft, "done").text, `An answer is running. ${KEPT}`);
  drafts.settle("s1");
  assert.equal(draftStatus(draft, "done").text, "");
});

test("a failure with no reason of the service's says that the save may not have gone through", () => {
  const unsure = "The save may not have gone through.";
  const type = "about:blank";
  assert.equal(
    refusalText({ type, status: 0, title: "Network error", detail: "Failed to fetch" }),
    `Network error. ${unsure}`,
  );
  assert.equal(
    refusalText({ type, status: 500, title: "Internal Server Error" }),
    `Internal Server Error. ${unsure}`,
  );
  assert.equal(
    refusalText({ type, status: 404, title: "Not Found", detail: "chat: no artifact" }),
    "chat: no artifact.",
  );
});
