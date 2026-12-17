// A version newer than the one a person's edit began from, in the viewer's editor, behind a
// fixture of the lab's API (support/api.ts): it shows from the branch's artifacts and from a
// refused save, with Save as newest, Merge, and the list of what it changed, the field keeping its
// focus, its caret, the line typed on, and the browser's undo; Merge fills the field and saves
// nothing, a conflict's markers hold Save off until all are gone, whole or in part, and lines like
// them in the file hold nothing; Undo merge gives back the text and its version, asking first once
// the merged text has changed; a still newer version merges in turn; the bytes saved keep the
// endings of the lines kept; 40,000 lines, half blank, merge; a text too long, or too alike, is refused by Merge alone, and a newer
// version that isn't text, is too large, or can't be read turns Merge off, Save as newest working
// on; a move to a branch whose newest is no successor says so; a version that changes too much, or
// only its endings, is said in the list's place, and one whose read failed is read again; and
// 1,000 changed lines scroll in their own region, nothing sideways, at 390px and 1280px.

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import { launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { FixtureAPI, Stored } from "./support/api.ts";
import { clickOn, press, type } from "./support/app.ts";
import { save, versionsOf } from "./support/artifacts.ts";
import { id, summary } from "./support/chat.ts";
import type { Fixture, Place } from "./support/chat.ts";
import {
  DISCARD,
  FIELD,
  KEPT,
  LIMIT,
  SAVE,
  VIEWER,
  answer,
  close,
  edit,
  fits,
  gate,
  held,
  oneFile,
  openArtifacts,
  saves,
  says,
  utf8,
  view,
  write,
} from "./support/editor.ts";

let browser: Browser;

before(async () => {
  browser = await launch();
});
after(async () => {
  await browser?.close();
});

const MERGE = `document.querySelector(".artifact-merge")`;
const UNDO = `document.querySelector(".artifact-undo-merge")`;
const VIEWS = `document.querySelector(".artifact-views")`;
const CHANGES = `document.querySelector(".artifact-changes")`;
const FOCUSED = `document.activeElement === ${FIELD}`;
const FILE = "one\ntwo\nthree\nfour\nfive\n";
const MERGED = (n: number) => `Version ${n} is merged in. Nothing is saved yet.`;

const open = (
  t: { after(fn: () => Promise<void>): void },
  setup: (api: FixtureAPI) => void,
  place?: Place,
): Promise<Fixture> => openArtifacts(browser, t, setup, place);

const saveNewer = (api: FixtureAPI, body: string | Uint8Array<ArrayBuffer>): void => {
  const newest = api.artifacts.get(id(1))?.[0]?.versions[0];
  const now = api.sessions[0];
  assert.ok(newest && now);
  api.saveVersion(now, newest, typeof body === "string" ? new Uint8Array(Buffer.from(body)) : body);
};

const merge = async (page: Page): Promise<void> => {
  await until(page, `${MERGE}.checkVisibility() && !${MERGE}.disabled`);
  await clickOn(page, MERGE);
};

const listed = (page: Page): Promise<string[]> =>
  page.evaluate(`[...${CHANGES}.querySelectorAll(".artifact-change-line")].map((el) =>
    el.localName + " " + [...el.children].map((part) => part.textContent).join(" "))`);

const choose = (page: Page, n: 0 | 1): Promise<void> =>
  clickOn(page, `${VIEWS}.querySelectorAll("input")[${n}]`);

const newerShows = async (page: Page, n: number): Promise<void> => {
  await says(page, `Version ${n} is newer.`);
  assert.equal(await page.evaluate(`${SAVE}.innerText`), "Save as newest");
  assert.equal(
    await page.evaluate(`${VIEWS}.innerText.replace(/\\s+/g, " ").trim()`),
    `Your text Changes in version ${n}`,
  );
};

test("a newer version shows while a person types, the focus, the caret, and the line typed on where they were, and lists what it changed", async (t) => {
  const lines = Array.from({ length: 200 }, (_, i) => `line ${i + 1}`);
  const { api, page } = await open(t, oneFile(lines.join("\n")));
  await edit(page);
  await page.evaluate(
    `(() => { ${FIELD}.setSelectionRange(900, 900); ${FIELD}.blur(); ${FIELD}.focus(); })()`,
  );
  await type(page, "x");
  const line = `Math.round(${FIELD}.getBoundingClientRect().top - ${FIELD}.scrollTop)`;
  const discard = `${DISCARD}.getBoundingClientRect().x`;
  const before = await page.evaluate(`[${line}, ${discard}, ${FIELD}.selectionStart]`);
  assert.ok(await page.evaluate(`${FIELD}.scrollTop > 0`));
  saveNewer(api, lines.with(12, "thirteen").toSpliced(20, 1).concat("last").join("\n"));
  await newerShows(page, 2);
  assert.deepEqual(await page.evaluate(`[${line}, ${discard}, ${FIELD}.selectionStart]`), before);
  assert.equal(await page.evaluate(FOCUSED), true);
  await type(page, "y");
  assert.ok((await held(page)).includes("xy"));

  const scroll: number = await page.evaluate(`${FIELD}.scrollTop`);
  await choose(page, 1);
  await until(page, `!!${CHANGES}.querySelector("ins")`);
  assert.deepEqual(await listed(page), [
    "del -13 line 13",
    "ins +13 thirteen",
    "del -21 line 21",
    "ins +200 last",
  ]);
  assert.deepEqual(
    await page.evaluate(`[${FIELD}.checkVisibility(), ${CHANGES}.ariaLabel, ${CHANGES}.tabIndex]`),
    [false, "Changes in version 2", 0],
  );
  await page.evaluate(`document.activeElement.blur()`);
  await choose(page, 0);
  assert.deepEqual(await page.evaluate(`[${FIELD}.scrollTop, ${FIELD}.selectionStart]`), [
    scroll,
    902,
  ]);
  await page.evaluate(`${FIELD}.focus()`);
  await page.evaluate(`document.execCommand("undo")`);
  assert.ok(!(await held(page)).includes("xy"), "the browser's undo still works");
});

test("the switch takes the keyboard, and its radios change the view", async (t) => {
  const { api, page } = await open(t, oneFile(FILE));
  await edit(page);
  await type(page, "x");
  saveNewer(api, "one\n");
  await newerShows(page, 2);
  await page.evaluate(`${VIEWS}.querySelector("input").focus()`);
  for (const [key, code] of [
    ["ArrowRight", 39],
    ["ArrowLeft", 37],
  ] as const) {
    await page.cdp("Input.dispatchKeyEvent", {
      type: "rawKeyDown",
      key,
      code: key,
      windowsVirtualKeyCode: code,
    });
    await page.cdp("Input.dispatchKeyEvent", { type: "keyUp", key, code: key });
    await until(page, `${CHANGES}.checkVisibility() === ${key === "ArrowRight"}`);
  }
});

test("a save refused as stale shows the newer version the refusal names, and Save as newest saves the person's text over it", async (t) => {
  const { api, page } = await open(t, oneFile("a\r\nb\nc\r\n"));
  await edit(page);
  await write(page, "a\nb\nmine\nc\n");
  const slow = gate();
  api.holdArtifacts = slow.hold;
  saveNewer(api, "theirs\n");
  await clickOn(page, SAVE);
  await says(page, `Version 2 is newer. Your edit wasn't saved. ${KEPT}`);
  assert.equal(await held(page), "a\nb\nmine\nc\n");
  assert.equal(await page.evaluate(FOCUSED), true);
  api.holdArtifacts = undefined;
  slow.release();

  answer(api, "running");
  await says(page, `Version 2 is newer. Waiting for the answer to end. ${KEPT}`);
  assert.equal(await saves(page), false);
  answer(api, "done");
  await until(page, `!${SAVE}.disabled`);
  await clickOn(page, SAVE);
  await until(page, `!${FIELD}`);
  assert.equal(utf8(api.edits.at(-1)), "a\r\nb\nmine\r\nc\r\n");
  assert.equal(api.artifacts.get(id(1))?.[0]?.versions[0]?.version, 3);
});

test("a clean merge holds both sides' changes, saves nothing, and its save goes over the version merged, every line's ending kept", async (t) => {
  const { api, page } = await open(t, oneFile("﻿one\r\ntwo\nthree\r\nfour\r\nfive\n"));
  await edit(page);
  await write(page, "mine\none\ntwo\nthree\nfour\nfive\n");
  saveNewer(api, "﻿one\r\ntwo\nthree\r\nfour\r\nfive\ntheirs\nsix\r\n");
  await newerShows(page, 2);
  await choose(page, 1);
  await merge(page);
  await says(page, MERGED(2));
  assert.equal(await held(page), "mine\none\ntwo\nthree\nfour\nfive\ntheirs\nsix\n");
  assert.deepEqual(
    await page.evaluate(`[${FOCUSED}, ${MERGE}.checkVisibility(), ${UNDO}.checkVisibility(),
      document.querySelector(".artifact-editing-from").textContent, ${SAVE}.innerText]`),
    [true, false, true, "Editing version 2", "Save"],
  );
  assert.equal(api.edits.length, 0);
  await choose(page, 1);
  await until(page, `!!${CHANGES}.querySelector("ins")`);
  assert.deepEqual(await listed(page), ["ins +6 theirs", "ins +7 six"]);
  await clickOn(page, SAVE);
  await until(page, `!${FIELD}`);
  assert.equal(utf8(api.edits[0]), "﻿mine\r\none\r\ntwo\nthree\r\nfour\r\nfive\ntheirs\nsix\r\n");
  const posted = api.log.find(({ method }) => method === "POST");
  assert.equal(posted?.path, `sessions/${id(1)}/entries/entry-edit-1/artifacts/0/edits`);
});

test("a conflict stands between labelled markers, the caret at its first, and Save is off until the last marker is gone", async (t) => {
  const { api, page } = await open(t, oneFile(FILE));
  await edit(page);
  await write(page, "ONE\ntwo\nthree\nfour\nFIVE\n");
  saveNewer(api, "1\ntwo\nthree\nfour\n5\n");
  await newerShows(page, 2);
  await merge(page);
  await says(page, "2 conflicts are left.");
  const [yours, between, newer] = [
    "<<<<<<< Your text",
    "======= Your text above, version 2 below",
    ">>>>>>> Version 2",
  ];
  const conflict = (a: string, b: string) => [yours, a, between, b, newer].join("\n");
  const merged = `${conflict("ONE", "1")}\ntwo\nthree\nfour\n${conflict("FIVE", "5")}\n`;
  assert.equal(await held(page), merged);
  assert.deepEqual(await page.evaluate(`[${FOCUSED}, ${FIELD}.selectionStart]`), [true, 0]);
  assert.equal(await saves(page), false);
  await write(page, merged.replace(conflict("ONE", "1"), "ONE"));
  await says(page, "1 conflict is left.");
  await write(page, `ONE\ntwo\nthree\nfour\nFIVE\n${between}\n5\n${newer}\n`);
  await says(page, `2 marker lines are left, the first: ${between}.`);
  assert.equal(await saves(page), false);
  await write(page, `ONE\ntwo\nthree\nfour\nFIVE\n${newer}\n`);
  await says(page, `A marker line is left: ${newer}.`);
  assert.equal(await saves(page), false);
  await write(page, "ONE\ntwo\nthree\nfour\nFIVE\n");
  await says(page, MERGED(2));
  await clickOn(page, SAVE);
  await until(page, `!${FIELD}`);
  assert.equal(utf8(api.edits[0]), "ONE\ntwo\nthree\nfour\nFIVE\n");
});

test("marker-like lines the file already holds neither hold Save off nor count", async (t) => {
  const tutorial =
    "Heading\n=======\n<<<<<<< HEAD\nmine\n=======\ntheirs\n>>>>>>> topic\n<<<<<<< Your text\nend\n";
  const { api, page } = await open(t, oneFile(tutorial));
  await edit(page);
  await write(page, tutorial.replace("end", "END"));
  saveNewer(api, tutorial.replace("Heading", "Title"));
  await newerShows(page, 2);
  await merge(page);
  await says(page, MERGED(2));
  assert.equal(await saves(page), true);

  saveNewer(api, tutorial.replace("Heading", "Title").replace("end", "fin"));
  await says(page, "Version 3 is newer.");
  await merge(page);
  await says(page, "1 conflict is left.");
  const text = await held(page);
  assert.ok(
    text.includes("\n<<<<<<<< Your text\nEND\n======== Your text above, version 3 below\n"),
  );
  await write(page, tutorial.replace("Heading", "Title").replace("end", "END"));
  await says(page, MERGED(3));
  assert.equal(await saves(page), true);
});

test("Undo merge gives back the text and its version, and asks first once the merged text has changed", async (t) => {
  const { api, page } = await open(t, oneFile(FILE));
  await edit(page);
  await write(page, `mine\n${FILE}`);
  saveNewer(api, `${FILE}theirs\n`);
  await newerShows(page, 2);
  await merge(page);
  await says(page, MERGED(2));
  await clickOn(page, UNDO);
  await newerShows(page, 2);
  assert.equal(await held(page), `mine\n${FILE}`);
  assert.equal(await page.evaluate(FOCUSED), true);

  await merge(page);
  await says(page, MERGED(2));
  await type(page, "more ");
  const asks = "Undo merge also drops what you changed since the merge. Press it again to undo.";
  await clickOn(page, UNDO);
  await says(page, asks);
  const typed = `more mine\n${FILE}theirs\n`;
  assert.equal(await held(page), typed);
  await page.evaluate(`${FIELD}.focus()`);
  await says(page, MERGED(2));
  await clickOn(page, UNDO);
  await says(page, asks);
  await page.evaluate(`${UNDO}.dispatchEvent(new MouseEvent("click", { detail: 2 }))`);
  assert.equal(await held(page), typed, "a double press is one");
  await clickOn(page, UNDO);
  await newerShows(page, 2);
  assert.equal(await held(page), `mine\n${FILE}`);

  await merge(page);
  await write(page, `${FILE}theirs\n`);
  await says(page, "Your text is the same as version 2.");
  await close(page);
  await view(page);
  await clickOn(page, UNDO);
  await says(page, asks);
  await clickOn(page, UNDO);
  await newerShows(page, 2);
  assert.equal(await held(page), `mine\n${FILE}`, "closing the viewer keeps the undo");
});

test("a version newer than the one merged waits for the conflicts, then merges in turn, and each merge is undone in turn", async (t) => {
  const { api, page } = await open(t, oneFile(FILE));
  await edit(page);
  await write(page, FILE.replace("one", "ONE"));
  saveNewer(api, FILE.replace("one", "1"));
  await newerShows(page, 2);
  await merge(page);
  await says(page, "1 conflict is left.");
  saveNewer(api, `${FILE.replace("one", "1")}six\n`);
  await says(page, "1 conflict is left. Version 3 is newer.");
  assert.deepEqual(await page.evaluate(`[${MERGE}.disabled, ${SAVE}.disabled]`), [true, true]);
  await write(page, FILE.replace("one", "ONE"));
  await merge(page);
  await says(page, MERGED(3));
  assert.equal(await held(page), `${FILE.replace("one", "ONE")}six\n`);

  await close(page);
  await view(page);
  await says(page, MERGED(3));
  await clickOn(page, UNDO);
  await newerShows(page, 3);
  assert.equal(await held(page), FILE.replace("one", "ONE"));
  await clickOn(page, UNDO);
  await clickOn(page, UNDO);
  await until(
    page,
    `document.querySelector(".artifact-editing-from").textContent === "Editing version 1"`,
  );
  await newerShows(page, 3);
});

test("a text over 40,000 lines, or too alike, Merge refuses, and Save as newest saves it", async (t) => {
  for (const [lines, refused] of [
    [Array.from({ length: 40_001 }, (_, i) => `${i}`), "Merge can't take over 40,000 lines."],
    [
      Array.from({ length: 5000 }, (_, i) => (i % 2 ? "a" : "b")),
      "Merge can't take this many repeated lines.",
    ],
  ] as const) {
    const text = lines.join("\n");
    const { api, page } = await open(t, oneFile(text));
    await edit(page);
    await write(page, `mine\n${text}\nmine`);
    saveNewer(api, `theirs\n${text}\ntheirs`);
    await newerShows(page, 2);
    await merge(page);
    await says(page, `Version 2 is newer. ${refused} Save as newest still works.`);
    assert.equal(await held(page), `mine\n${text}\nmine`);
    await page.evaluate(`${FIELD}.focus()`);
    await type(page, "x");
    await says(page, "Version 2 is newer.");
    await clickOn(page, SAVE);
    await until(page, `!${FIELD}`);
    assert.equal(utf8(api.edits[0]), `mine\n${text}\nminex`);
  }
});

test("40,000 lines, half of them blank, changed at both ends by both, merge and list their changes", async (t) => {
  const original = Array.from({ length: 40_000 }, (_, i) => (i % 2 ? "" : `${i}`));
  const { api, page } = await open(t, oneFile(original.join("\n")));
  await edit(page);
  const mine = original.with(0, "my first").with(-4, "my last");
  await write(page, mine.join("\n"));
  saveNewer(api, original.with(2, "their first").with(-2, "their last").join("\n"));
  await newerShows(page, 2);
  await choose(page, 1);
  await until(page, `!!${CHANGES}.querySelector("ins")`);
  assert.deepEqual(await listed(page), [
    "del -3 2",
    "ins +3 their first",
    "del -39999 39998",
    "ins +39999 their last",
  ]);
  await merge(page);
  await says(page, MERGED(2));
  assert.equal(await held(page), mine.with(2, "their first").with(-2, "their last").join("\n"));
});

test("a newer version that isn't text, is over 500 kB, or can't be read says so, with Merge off and Save as newest on", async (t) => {
  const cases: [Stored["body"], string, string?][] = [
    [new Uint8Array([0x63, 0xe9]), "isn't text"],
    ["y".repeat(LIMIT + 1), "is over 500 kB"],
    ["gone", "couldn't be read (The file is missing)", "The file is missing."],
  ];
  for (const [body, why, missing] of cases) {
    const { api, page } = await open(t, oneFile("One"));
    await edit(page);
    await type(page, "x");
    if (missing) {
      const path = `sessions/${id(1)}/entries/entry-edit-1/artifacts/0`;
      const set = api.files.set.bind(api.files);
      api.files.set = (at, file) => set(at, at === path ? { ...file, missing } : file);
    }
    saveNewer(api, typeof body === "string" ? body : new Uint8Array(body));
    await says(page, `Version 2 is newer. It ${why}, so Merge is off. Save as newest still works.`);
    assert.equal(await page.evaluate(`${MERGE}.disabled`), true);
    await choose(page, 1);
    await until(
      page,
      `${CHANGES}.textContent === ${JSON.stringify(`Version 2 ${why}, so its changes can't be shown.`)}`,
    );
    await clickOn(page, SAVE);
    await until(page, `!${FIELD}`);
    assert.equal(utf8(api.edits[0]), "xOne");
  }
});

test("the list says so when a newer version changes too many lines, or only how they end", async (t) => {
  const many = (word: string) => Array.from({ length: 5001 }, (_, i) => `${word} ${i}`).join("\n");
  for (const [from, to, said] of [
    [many("a"), many("b"), "Version 2 changes too much to list here."],
    ["a\nb\n", "a\r\nb\n", "Version 2 changes only how its lines end, or its byte order mark."],
  ] as const) {
    const { api, page } = await open(t, oneFile(from));
    await edit(page);
    await write(page, `mine\n${from}`);
    saveNewer(api, to);
    await newerShows(page, 2);
    await choose(page, 1);
    await until(page, `${CHANGES}.textContent === ${JSON.stringify(said)}`);
  }
});

test("a newer version whose read failed is read again as the branch's artifacts next change", async (t) => {
  const { api, page } = await open(t, oneFile(FILE));
  await edit(page);
  await write(page, `mine\n${FILE}`);
  const path = `sessions/${id(1)}/entries/entry-edit-1/artifacts/0`;
  const set = api.files.set.bind(api.files);
  api.files.set = (at, file) => set(at, at === path ? { ...file, missing: "Gone." } : file);
  saveNewer(api, `${FILE}theirs\n`);
  await until(page, `${MERGE}.checkVisibility() && ${MERGE}.disabled`);
  await says(
    page,
    "Version 2 is newer. It couldn't be read (Gone), so Merge is off. Save as newest still works.",
  );
  set(path, { type: "text/markdown", body: `${FILE}theirs\n` });
  answer(api, "done");
  await newerShows(page, 2);
  await merge(page);
  await says(page, MERGED(2));
});

test("on a branch whose newest isn't a successor the status says what it is, and a merge and a move back work", async (t) => {
  const lists = new Map<string, ReturnType<typeof versionsOf>>();
  const { api, page } = await open(t, (api) => {
    const at = (n: number, entry: string, body: string) =>
      save(api, id(1), entry, "tides.md", n, { type: "text/markdown", body });
    const one = at(1, "entry-1", FILE);
    lists.set("left", versionsOf(at(2, "entry-2", `${FILE}left\n`), one));
    lists.set("right", versionsOf(at(2, "entry-3", `right\n${FILE}`), one));
    lists.set("root", versionsOf(one));
    api.sessions = [summary(1, { artifacts: 1 })];
    api.artifacts.set(id(1), [lists.get("left") ?? versionsOf(one)]);
  });
  const move = (name: string) => {
    const list = lists.get(name);
    assert.ok(list);
    api.artifacts.set(id(1), [list]);
    api.update(summary(1, { artifacts: 1, last: `entry-${name}` }));
  };
  await edit(page);
  await write(page, `${FILE.replace("three", "mine")}left\n`);
  move("root");
  await says(page, "The current branch's newest is version 1.");
  move("right");
  await says(page, "The current branch has another version 2.");
  await merge(page);
  await says(page, MERGED(2));
  assert.equal(await held(page), `right\n${FILE.replace("three", "mine")}`);
  move("left");
  await says(page, "The current branch has another version 2.");
  await clickOn(page, UNDO);
  await says(page, "");
  assert.equal(await held(page), `${FILE.replace("three", "mine")}left\n`);
  assert.equal(await page.evaluate(`${VIEWS}.checkVisibility()`), false);
});

for (const width of [1280, 390]) {
  test(`at ${width}px 1,000 changed lines scroll in their region alone, a merge of 40 conflicts in the field, nothing sideways, and no short status moves anything`, async (t) => {
    const place = { width, height: width === 390 ? 844 : 800 };
    const lines = (word: string) =>
      Array.from({ length: 1500 }, (_, i) =>
        i % 3 ? `${word} ${i} ${"w".repeat(i % 90)}` : `${i}`,
      );
    const { api, page } = await open(t, oneFile(lines("old").join("\n")), place);
    await edit(page);
    const mine = lines("old").map((l, i) => (i % 3 && i < 120 ? `mine ${i}` : l));
    await write(page, mine.join("\n"));
    saveNewer(api, lines("new").join("\n"));
    await newerShows(page, 2);
    const alone = { inView: true, sideways: [] };
    assert.deepEqual(await fits(page), { ...alone, scrolls: ["artifact-field"] });
    await until(page, `!${MERGE}.disabled`);
    await page.evaluate(`${DISCARD}.focus()`);
    const tabbed: string[] = [];
    for (let i = 0; i < 2; i += 1) {
      await press(page, "Tab");
      tabbed.push(await page.evaluate(`document.activeElement.className`));
    }
    const drawn = ["artifact-save", "artifact-merge"];
    assert.deepEqual(tabbed, width === 390 ? drawn.toReversed() : drawn, "the order drawn");
    const top = `${FIELD}.getBoundingClientRect().top`;
    const at = await page.evaluate(top);
    for (const state of ["running", "waiting", "unfinished", "done"] as const) {
      answer(api, state);
      await until(page, `${SAVE}.disabled === ${state !== "done"}`);
      assert.equal(await page.evaluate(top), at, state);
    }
    await choose(page, 1);
    await until(page, `${CHANGES}.querySelectorAll("ins").length === 1000`);
    assert.deepEqual(await fits(page), { ...alone, scrolls: ["artifact-changes"] });
    await merge(page);
    await says(page, "40 conflicts are left.");
    assert.deepEqual(await fits(page), { ...alone, scrolls: ["artifact-field"] });
    await page.evaluate(`document.documentElement.dataset.codeLines = "scroll"`);
    await choose(page, 1);
    assert.equal(
      await page.evaluate(`document.documentElement.scrollWidth <= innerWidth &&
        ${VIEWER}.scrollWidth <= ${VIEWER}.clientWidth`),
      true,
    );
  });
}
