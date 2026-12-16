// A copy of an older version: which version is one to copy, and which to edit; the name suggested for it, the version ahead of the name's first dot,
// whole characters dropped to stay in 255 bytes, and never one the branch has; and whether it can be
// made, with what the status line says, a refusal of a name gone as the name changes.

import assert from "node:assert/strict";
import { test } from "node:test";

import {
  COPY_LIMIT,
  CREATING,
  NAMELESS,
  NAME_LIMIT,
  actionOn,
  copyStatus,
  nameOf,
  renameCopy,
  settleCopy,
  suggestedName,
} from "../../src/copies.ts";
import type { Copy } from "../../src/copies.ts";
import { SAVE_BUSY, SAVE_NAME, SAVE_NAME_TAKEN } from "../../src/services/api.ts";

test("the newest version is one to edit once its text is readable, an older one to copy up to the limit", () => {
  const versions = [
    { url: "/3", size: COPY_LIMIT + 1 },
    { url: "/2", size: COPY_LIMIT },
    { url: "/1", size: COPY_LIMIT + 1 },
  ];
  for (const [url, readable, action] of [
    ["/3", true, "edit"],
    ["/3", false, undefined],
    ["/2", true, "copy"],
    ["/2", false, "copy"],
    ["/1", true, undefined],
    ["/elsewhere", true, undefined],
    [undefined, true, undefined],
  ] as const) {
    assert.equal(actionOn(versions, url, readable), action, `${url}, ${readable}`);
  }
  assert.equal(actionOn([], "/1", true), undefined);
});

const suggested = (name: string, taken: string[] = [name], version = 1) =>
  suggestedName({ name, version }, taken);

test("the version goes before the first dot, dots that start a name and a name with none aside", () => {
  for (const [name, stem, whole] of [
    ["tides.md", "tides-v1", "tides-v1.md"],
    ["talk.slides.md", "talk-v1", "talk-v1.slides.md"],
    ["Makefile", "Makefile-v1", "Makefile-v1"],
    [".env", ".env-v1", ".env-v1"],
    [".eslintrc.json", ".eslintrc-v1", ".eslintrc-v1.json"],
    ["..odd.txt", "..odd-v1", "..odd-v1.txt"],
    ["...", "...-v1", "...-v1"],
    ["end.", "end-v1", "end-v1."],
    ["tides-v1.md", "tides-v1-v1", "tides-v1-v1.md"],
  ] as const) {
    assert.deepEqual(suggested(name), { name: whole, stem }, name);
  }
  assert.equal(suggested("tides.md", [], 12).name, "tides-v12.md");
});

test("a suggestion the branch has takes a number from 2", () => {
  assert.equal(suggested("tides.md", ["tides.md", "tides-v1.md"]).name, "tides-v1-2.md");
  assert.deepEqual(suggested("a.b", ["a-v1.b", "a-v1-2.b", "a-v1-3.b"]), {
    name: "a-v1-4.b",
    stem: "a-v1-4",
  });
});

test("a suggestion past 255 bytes loses whole characters of its stem, its suffix kept", () => {
  const size = (text: string) => Buffer.byteLength(text);
  const plain = suggested(`${"x".repeat(246)}.slides.md`).name;
  assert.equal(plain, `${"x".repeat(242)}-v1.slides.md`);
  assert.equal(size(plain), NAME_LIMIT);
  assert.equal(suggested("x".repeat(255)).name, `${"x".repeat(252)}-v1`);
  assert.equal(suggested(`${"x".repeat(249)}.md`).name, `${"x".repeat(249)}-v1.md`);

  const family = "👩‍👩‍👧";
  const wide = suggested(`${family.repeat(14)}.md`).name;
  assert.equal(wide, `${family.repeat(13)}-v1.md`);

  const long = `${"x".repeat(246)}.slides.md`;
  const second = suggested(long, [long, plain]).name;
  assert.equal(second, `${"x".repeat(240)}-v1-2.slides.md`);
});

test("a suffix that leaves the stem no room gives way up to a later dot", () => {
  const name = `a.${"b".repeat(240)}.slides.md`;
  assert.equal(Buffer.byteLength(name), 252);
  assert.equal(suggested(name).name, `a-v1.${"b".repeat(240)}.slides.md`);
  const full = `a.${"b".repeat(243)}.slides.md`;
  assert.deepEqual(suggested(full), {
    name: `a.${"b".repeat(240)}-v1.slides.md`,
    stem: `a.${"b".repeat(240)}-v1`,
  });
  assert.equal(suggested(`a.${"b".repeat(253)}`).name, `a.${"b".repeat(250)}-v1`);
});

const from: Copy["from"] = {
  entry: "entry-1",
  index: 0,
  name: "tides.md",
  version: 1,
  media_type: "text/markdown",
  size: 5,
  saved_by: "assistant",
  url: "/api/1",
};
const copying = (fields: Partial<Copy> = {}): Copy => ({
  session: "s1",
  from,
  name: "new.md",
  saving: false,
  ...fields,
});
const refusal = (type: string, detail?: string) => ({
  type,
  status: 409,
  title: "Refused",
  detail,
});

test("a copy waits for the answer and a name, and its status says which, ahead of its last refusal", () => {
  const refused = refusal("about:blank", "No title");
  for (const [copy, state, creates, text] of [
    [copying(), "done", true, ""],
    [copying(), undefined, true, ""],
    [copying({ saving: true }), "done", false, CREATING],
    [copying(), "running", false, "Waiting for the answer to end."],
    [copying(), "waiting", false, "Waiting on your decisions."],
    [copying({ name: "" }), "unfinished", false, "Continue the unfinished answer first."],
    [copying({ name: "  " }), "done", false, NAMELESS],
    [copying({ name: "", refusal: refused }), "done", false, NAMELESS],
    [copying({ refusal: refused }), "done", true, "No title."],
    [
      copying({ refusal: refusal("about:blank") }),
      "done",
      true,
      "Refused. The copy may not have gone through.",
    ],
  ] as const) {
    assert.deepEqual(copyStatus(copy, state), { creates, text });
  }
  assert.equal(nameOf(copying({ name: " a b.md " })), "a b.md");
});

test("a refusal of the name goes as it changes, one for a busy session as the answer shows, any other stays", () => {
  const kept = (type: string, change: (copy: Copy) => void) => {
    const copy = copying({ refusal: refusal(type, "No.") });
    change(copy);
    return copy.refusal !== undefined;
  };
  const rename = (copy: Copy) => renameCopy(copy, "other.md");
  assert.deepEqual(
    [SAVE_NAME_TAKEN, SAVE_NAME, SAVE_BUSY].map((type) => kept(type, rename)),
    [false, false, true],
  );
  assert.deepEqual(
    [SAVE_NAME_TAKEN, SAVE_BUSY].map((type) => kept(type, settleCopy)),
    [true, false],
  );
});
