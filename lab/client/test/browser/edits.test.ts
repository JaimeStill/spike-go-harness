// A person's edit of a saved artifact, in the viewer, behind a fixture of the lab's API
// (support/api.ts): the viewer and the list label each version User or Assistant, one the branch
// lacks included, and a save from another page shows at once; Edit shows on the newest version of
// UTF-8 text up to 500 kB alone, the HTML and SVG that the viewer renders included; it opens the
// field with the focus in it, every line ending an LF; the bytes saved keep the endings of the
// lines kept, the most common for new ones, and a byte order mark; Save is off while nothing has
// changed, while an answer runs, waits, or is unfinished, and while a save is under way, the status
// line saying which; a refusal and a failure keep the text and show why; after a save the viewer
// shows the new version, the check's note, and the focus on the select; a draft outlasts Escape,
// another session, a save begun before closing, and a move of the branch, each session and name its
// own, until Discard; a reload asks first while a draft has changed; no key of the app's fires from
// the field; and 5,000 lines, an unbroken line of 10,000 characters, a 200-character name, and a
// long refusal scroll the field alone, nothing sideways, at 390px and 1280px, the rows above the
// field staying put.

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import { launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { Artifact, SessionState } from "../../src/services/api.ts";
import type { FixtureAPI, Stored } from "./support/api.ts";
import { click, clickOn, press, type } from "./support/app.ts";
import { save, saving, versionsOf } from "./support/artifacts.ts";
import { id, openChat, summary, waitFor } from "./support/chat.ts";
import type { Fixture, Place } from "./support/chat.ts";

let browser: Browser;

before(async () => {
  browser = await launch();
});
after(async () => {
  await browser?.close();
});

const THREAD = `document.querySelector("sl-chat-thread").shadowRoot`;
const LIST = `document.querySelector("#artifacts")`;
const VIEWER = `document.querySelector("#artifact")`;
const CONTENT = `document.querySelector(".artifact-content")?.shadowRoot`;
const FIELD = `document.querySelector(".artifact-field")`;
const SAVE = `document.querySelector(".artifact-save")`;
const DISCARD = `document.querySelector(".artifact-discard")`;
const EDIT = `document.querySelector(".artifact-edit")`;
const STATUS = `document.querySelector(".artifact-status")`;
const SELECT = `document.querySelector(".artifact-version-field")`;

const LIMIT = 500_000;
const KEPT = "Your text is kept.";

const text = (body: string | Uint8Array<ArrayBuffer>, type = "text/plain"): Stored => ({
  type,
  body,
});

function hold(api: FixtureAPI, n: number, ...lists: [Artifact, ...Artifact[]][]): void {
  api.sessions = [
    ...api.sessions.filter((s) => s.id !== id(n)),
    summary(n, { artifacts: lists.length }),
  ];
  api.artifacts.set(
    id(n),
    lists.map((l) => versionsOf(...l)),
  );
  api.threads.set(
    id(n),
    lists.flatMap((l) => l.toReversed()).flatMap((a) => saving(a.entry, a)),
  );
}

async function open(
  t: { after(fn: () => Promise<void>): void },
  setup: (api: FixtureAPI) => void,
  place: Place = {},
): Promise<Fixture> {
  const fixture = await openChat(browser, t, setup, { path: `?session=${id(1)}`, ...place });
  await waitFor(() => fixture.api.streams > 0, "the event stream");
  await until(fixture.page, `document.querySelectorAll(".artifact-row").length > 0`);
  return fixture;
}

const oneFile =
  (body: string | Uint8Array<ArrayBuffer>, name = "tides.md", type = "text/markdown") =>
  (api: FixtureAPI) =>
    hold(api, 1, [save(api, id(1), "entry-1", name, 1, text(body, type))]);

const row = (name: string): string =>
  `document.querySelector('.artifact-row[data-name=${JSON.stringify(name)}]')`;

const settled = `${VIEWER}.open && (!!${FIELD} || !!document.querySelector(".artifact-note") ||
  ["ready", "error"].includes(document.querySelector(".artifact-content")?.state))`;

async function view(page: Page, name = "tides.md"): Promise<void> {
  await page.evaluate(`${row(name)}.click()`);
  await until(page, settled);
}

const editable = `!${EDIT}.hidden && ${EDIT}.checkVisibility({ visibilityProperty: true })`;

async function edit(page: Page, name = "tides.md"): Promise<void> {
  await view(page, name);
  await until(page, editable);
  await clickOn(page, EDIT);
  await until(page, `document.activeElement === ${FIELD}`);
}

const write = (page: Page, value: string): Promise<void> =>
  page.evaluate(`(() => {
    const field = ${FIELD};
    field.value = ${JSON.stringify(value)};
    field.dispatchEvent(new InputEvent("input", { bubbles: true }));
  })()`);

const held = (page: Page): Promise<string> => page.evaluate(`${FIELD}.value`);

const says = (page: Page, said: string): Promise<unknown> =>
  until(page, `${STATUS}.textContent === ${JSON.stringify(said)}`);

const saves = (page: Page): Promise<boolean> => page.evaluate(`!${SAVE}.disabled`);

const close = async (page: Page): Promise<void> => {
  await press(page, "Escape");
  await until(page, `!${VIEWER}.open`);
};

const select = (page: Page, n: number): Promise<void> =>
  page.evaluate(`document.querySelector("lab-session-list").dispatchEvent(
    new CustomEvent("select", { detail: { id: "${id(n)}" } }))`);

const answer = (api: FixtureAPI, state: SessionState): void => {
  const now = api.sessions.find((s) => s.id === id(1));
  assert.ok(now);
  api.update({ ...now, state });
};

const shown = (page: Page): Promise<unknown> =>
  page.evaluate(`({
    version: ${SELECT}.selectedOptions[0]?.textContent,
    apart: !!${SELECT}.querySelector("optgroup"),
    saver: ${VIEWER}.querySelector(".artifact-saver").textContent,
    saved: ${VIEWER}.querySelector(".artifact-saved").textContent,
    focus: document.activeElement === ${SELECT},
    text: ${CONTENT}.querySelector(".frame").textContent.trim(),
  })`);

const gate = (): { hold: Promise<void>; release: () => void } => {
  let release = () => {};
  const hold = new Promise<void>((resolve) => (release = resolve));
  return { hold, release };
};

const utf8 = (bytes: Buffer | undefined): string =>
  new TextDecoder("utf-8", { ignoreBOM: true }).decode(bytes);

test("the viewer, the list, and the thread say who saved each version, and one the branch lacks says so too", async (t) => {
  const { page } = await open(t, (api) => {
    const v1 = save(api, id(1), "entry-1", "tides.md", 1, text("One"));
    const v2 = save(api, id(1), "entry-2", "tides.md", 2, text("Two"), "user");
    const other = save(api, id(1), "entry-3", "left.md", 1, text("Left"), "user");
    hold(api, 1, [v2, v1], [save(api, id(1), "entry-4", "b.txt", 1, text("B"))]);
    api.threads.get(id(1))?.push(...saving("entry-3", other));
  });
  assert.deepEqual(
    await page.evaluate(
      `[...document.querySelectorAll(".artifact-row .artifact-meta")].map((el) => el.textContent)`,
    ),
    ["v2 · User · text/plain · 3 bytes", "v1 · Assistant · text/plain · 1 byte"],
  );
  await until(page, `${THREAD}.querySelectorAll(".artifacts a").length === 4`);
  assert.deepEqual(
    await page.evaluate(`[...${THREAD}.querySelectorAll(".outcome")].map((el) => el.textContent)`),
    ["Ran", "User", "Ran", "User"],
  );
  const saver = `${VIEWER}.querySelector(".artifact-saver").textContent`;
  await view(page);
  assert.equal(await page.evaluate(saver), "User");
  await page.evaluate(`(() => {
    const select = ${SELECT};
    select.selectedIndex = 1;
    select.dispatchEvent(new Event("change", { bubbles: true }));
  })()`);
  await until(page, `${saver} === "Assistant"`);
  await close(page);
  await page.evaluate(`[...${THREAD}.querySelectorAll(".artifacts a")].at(-1).click()`);
  await until(page, settled);
  assert.equal(await page.evaluate(saver), "User");
  assert.equal(await page.evaluate(`!!${SELECT}.querySelector("optgroup")`), true);
});

test("a save from another page shows at once, in the thread, the list, and the open viewer, whose Edit goes", async (t) => {
  const { api, page } = await open(t, oneFile("One"));
  await view(page);
  await until(page, editable);
  const newest = api.artifacts.get(id(1))?.[0]?.versions[0];
  const now = api.sessions[0];
  assert.ok(newest && now);
  api.saveVersion(now, newest, new Uint8Array(Buffer.from("Two")));
  await until(page, `${SELECT}.options.length === 2 && ${EDIT}.hidden`);
  await until(page, `${row("tides.md")}.textContent.includes("v2 · User")`);
  await until(page, `${THREAD}.querySelectorAll(".artifacts a").length === 2`);
  assert.equal(
    await page.evaluate(`[...${THREAD}.querySelectorAll(".outcome")].at(-1).textContent`),
    "User",
  );
  assert.equal(await page.evaluate(`${SELECT}.selectedOptions[0].textContent`), "1");
});

test("Edit shows on the newest version of UTF-8 text up to 500 kB alone, its room kept", async (t) => {
  const svg = `<svg xmlns="http://www.w3.org/2000/svg"/>`;
  const { page } = await open(t, (api) => {
    const one = (entry: string, name: string, file: Stored): [Artifact] => [
      save(api, id(1), entry, name, 1, file),
    ];
    hold(
      api,
      1,
      [
        save(api, id(1), "entry-2", "tides.md", 2, text("Two")),
        save(api, id(1), "entry-1", "tides.md", 1, text("One")),
      ],
      one("entry-a", "a.html", text("<!doctype html><p>A", "text/html")),
      one("entry-b", "b.svg", text(svg, "image/svg+xml")),
      one("entry-c", "c.json", text("{}", "application/json")),
      one("entry-d", "fits.log", text("y".repeat(LIMIT))),
      one("entry-e", "big.log", text("y".repeat(LIMIT + 1))),
      one("entry-f", "latin.txt", text(new Uint8Array([0x63, 0x61, 0x66, 0xe9]))),
      one("entry-g", "a.png", text(new Uint8Array([0x89, 0x50]), "image/png")),
      one("entry-h", "a.zip", text("PK", "application/zip")),
      one("entry-i", "empty.txt", text("")),
    );
  });
  const places = () =>
    page.evaluate(`[".artifact-controls", ".artifact-download", ".artifact-body"].map((s) => {
      const { x, y } = ${VIEWER}.querySelector(s).getBoundingClientRect();
      return [x, y];
    })`);
  for (const [name, has] of [
    ["tides.md", true],
    ["a.html", true],
    ["b.svg", true],
    ["c.json", true],
    ["fits.log", true],
    ["empty.txt", true],
    ["big.log", false],
    ["latin.txt", false],
    ["a.png", false],
    ["a.zip", false],
  ] as const) {
    await view(page, name);
    assert.equal(await page.evaluate(editable), has, name);
    await close(page);
  }
  await view(page);
  const before = await places();
  await page.evaluate(`(() => {
    ${SELECT}.selectedIndex = 1;
    ${SELECT}.dispatchEvent(new Event("change", { bubbles: true }));
  })()`);
  await until(page, `${CONTENT}?.textContent.includes("One")`);
  assert.equal(await page.evaluate(editable), false, "an older version");
  assert.deepEqual(await places(), before);
});

test("Edit opens the field on the text, and Save sends its bytes, the endings of kept lines and the mark kept, then shows the new version", async (t) => {
  const { api, page } = await open(t, oneFile("﻿a\r\nb\nc\r\nd\re\r\n"));
  await edit(page);
  assert.deepEqual(
    await page.evaluate(`({
      text: ${FIELD}.value,
      name: ${FIELD}.ariaLabel,
      caret: [${FIELD}.selectionStart, ${FIELD}.selectionEnd],
      from: document.querySelector(".artifact-editing-from").textContent,
      controls: ${EDIT}.checkVisibility(),
      content: !!document.querySelector(".artifact-content"),
    })`),
    {
      text: "a\nb\nc\nd\ne\n",
      name: "Text of tides.md",
      caret: [0, 0],
      from: "Editing version 1",
      controls: false,
      content: false,
    },
  );
  await says(page, "Nothing has changed yet.");
  assert.equal(await saves(page), false);
  await type(page, "x");
  await says(page, "");
  assert.equal(await saves(page), true);
  await press(page, "Enter");
  api.saveNote = "The file has no title.";
  await clickOn(page, SAVE);
  await until(page, `!${FIELD} && document.querySelector(".artifact-content")?.state === "ready"`);
  assert.equal(utf8(api.edits[0]), "﻿x\r\na\r\nb\nc\r\nd\re\r\n");
  assert.deepEqual(await shown(page), {
    version: "2",
    apart: false,
    saver: "User",
    saved: "Saved as version 2. The file has no title.",
    focus: true,
    text: "x\na\nb\nc\nd\ne",
  });
  const posted = api.log.find(({ method }) => method === "POST");
  assert.equal(posted?.path, `sessions/${id(1)}/entries/entry-1/artifacts/0/edits`);
  await until(page, editable);
  await clickOn(page, EDIT);
  assert.equal(
    await page.evaluate(`document.querySelector(".artifact-editing-from").textContent`),
    "Editing version 2",
  );
  await write(page, "new");
  await clickOn(page, DISCARD);
  await until(page, editable);
  assert.deepEqual(await shown(page), {
    version: "2",
    apart: false,
    saver: "User",
    saved: "",
    focus: true,
    text: "x\na\nb\nc\nd\ne",
  });
});

test("the field holds any character as it is: the text it opens on hasn't changed", async (t) => {
  const body = "nul \0\ttab line para\u0085next \f\v 🌊 é\r\r\n\n";
  const { page } = await open(t, oneFile(body, "odd.txt", "text/plain"));
  await edit(page, "odd.txt");
  await says(page, "Nothing has changed yet.");
  assert.equal(await held(page), body.replace("\r\r\n", "\n\n"));
});

test("Save is off until the answer is done, and while a save is under way, and the status line says which", async (t) => {
  const { api, page } = await open(t, oneFile("One"));
  await edit(page);
  await type(page, "x");
  for (const [state, why] of [
    ["running", "Waiting for the answer to end."],
    ["waiting", "Waiting on your decisions."],
    ["unfinished", "Continue the unfinished answer first."],
  ] as const) {
    answer(api, state);
    await says(page, `${why} ${KEPT}`);
    assert.equal(await saves(page), false, state);
  }
  answer(api, "done");
  await says(page, "");
  assert.equal(await saves(page), true);

  await page.evaluate(`${SAVE}.focus()`);
  answer(api, "running");
  await says(page, `Waiting for the answer to end. ${KEPT}`);
  assert.equal(await page.evaluate(`document.activeElement === ${FIELD}`), true);
  answer(api, "done");
  await says(page, "");

  const slow = gate();
  api.holdSave = slow.hold;
  await clickOn(page, SAVE);
  await says(page, "Saving…");
  assert.deepEqual(
    await page.evaluate(`[${SAVE}.disabled, ${DISCARD}.disabled, ${FIELD}.readOnly]`),
    [true, true, true],
  );
  slow.release();
  await until(page, `!${FIELD}`);
  assert.equal(utf8(api.edits[0]), "xOne");
  assert.equal(api.edits.length, 1);
});

test("a refused save and a failed one keep the text and say why, until it saves", async (t) => {
  const { api, page } = await open(t, oneFile("One"));
  await edit(page);
  await write(page, "Mine\n");
  const refused = async (refuse: FixtureAPI["refuseSave"], said: string) => {
    api.refuseSave = refuse;
    await clickOn(page, SAVE);
    await says(page, `${said} ${KEPT}`);
    assert.deepEqual([await held(page), await saves(page)], ["Mine\n", true]);
    assert.equal(await page.evaluate(`document.activeElement === ${FIELD}`), true);
  };
  await refused(
    { status: 422, type: "refused", detail: "Line 1 has no title." },
    "Line 1 has no title.",
  );
  await refused({ status: 500 }, "Refused. The save may not have gone through.");
  await refused(
    { status: 409, type: "busy", detail: "An answer is running. Save once it ends." },
    "An answer is running. Save once it ends.",
  );
  answer(api, "running");
  await says(page, `Waiting for the answer to end. ${KEPT}`);
  answer(api, "done");
  await says(page, "");
  api.refuseSave = undefined;
  await clickOn(page, SAVE);
  await until(page, `!${FIELD}`);
  assert.equal(utf8(api.edits.at(-1)), "Mine\n");
});

test("a newer version from another page leaves the edit alone, and its save is refused as stale", async (t) => {
  const { api, page } = await open(t, oneFile("One"));
  await edit(page);
  await type(page, "x");
  const newest = api.artifacts.get(id(1))?.[0]?.versions[0];
  const now = api.sessions[0];
  assert.ok(newest && now);
  api.saveVersion(now, newest, new Uint8Array(Buffer.from("Two")));
  await until(page, `${row("tides.md")}.textContent.includes("v2")`);
  assert.equal(await held(page), "xOne");
  assert.equal(await page.evaluate(`document.activeElement === ${FIELD}`), true);
  await clickOn(page, SAVE);
  await says(page, `The edit didn't begin from the newest version, which is version 2. ${KEPT}`);
  assert.equal(await held(page), "xOne");
});

test("a draft outlasts Escape and another session, each session's its own, and Discard shows the version it began from", async (t) => {
  const { page } = await open(t, (api) => {
    hold(
      api,
      1,
      [save(api, id(1), "entry-1", "tides.md", 1, text("One"))],
      [save(api, id(1), "entry-2", "b.txt", 1, text("B"))],
    );
    hold(api, 2, [save(api, id(2), "entry-1", "tides.md", 1, text("Other"))]);
  });
  await edit(page);
  await type(page, "x");
  await close(page);
  await view(page, "b.txt");
  assert.equal(await page.evaluate(`!!${FIELD}`), false, "another artifact reads as ever");
  await close(page);
  await page.evaluate(`${THREAD}.querySelector(".artifacts a").click()`);
  await until(page, `${VIEWER}.open`);
  assert.equal(await held(page), "xOne", "from its link");
  assert.equal(await page.evaluate(`document.activeElement === ${FIELD}`), true);

  await select(page, 2);
  await until(page, `!${VIEWER}.open && ${row("b.txt")} === null && !!${row("tides.md")}`);
  await view(page);
  assert.equal(await page.evaluate(`!!${FIELD}`), false, "another session's has no draft");
  await until(page, editable);
  await clickOn(page, EDIT);
  assert.equal(await held(page), "Other");
  await select(page, 1);
  await until(page, `!${VIEWER}.open && !!${row("b.txt")}`);
  await view(page);
  assert.equal(await held(page), "xOne", "after another session");

  await clickOn(page, DISCARD);
  await until(page, editable);
  assert.equal(await page.evaluate(`${CONTENT}.querySelector(".frame").textContent.trim()`), "One");
  await close(page);
  await view(page);
  assert.equal(await page.evaluate(`!!${FIELD}`), false, "a discarded draft is gone");
});

test("a draft whose text hasn't changed goes as the viewer closes", async (t) => {
  const { page } = await open(t, oneFile("One"));
  await edit(page);
  await close(page);
  await view(page);
  assert.equal(await page.evaluate(`!!${FIELD}`), false);
});

test("a move of the branch leaves the edit and its focus; where its name is missing the save is refused, the text kept", async (t) => {
  const { api, page } = await open(t, oneFile("One"));
  await edit(page);
  await type(page, "x");
  api.artifacts.set(id(1), []);
  api.update(summary(1, { artifacts: 1, last: "entry-left" }));
  await until(page, `document.querySelectorAll(".artifact-row").length === 0`);
  assert.equal(await held(page), "xOne");
  assert.equal(await page.evaluate(`document.activeElement === ${FIELD}`), true);
  await clickOn(page, SAVE);
  await says(
    page,
    `The session's current branch doesn't have this version. Switch to the branch that has it, then save. ${KEPT}`,
  );
  await clickOn(page, DISCARD);
  await until(page, `document.querySelector(".artifact-content")?.state === "ready"`);
  assert.equal(await page.evaluate(`!!${SELECT}.querySelector("optgroup")`), true);
});

test("a save that ends after the viewer closed changes nothing shown: saved it leaves no draft, refused it waits with its reason", async (t) => {
  const { api, page } = await open(t, oneFile("One"));
  await edit(page);
  await type(page, "x");
  const first = gate();
  api.holdSave = first.hold;
  api.refuseSave = { status: 422, type: "refused", detail: "No title." };
  await clickOn(page, SAVE);
  await says(page, "Saving…");
  await close(page);
  first.release();
  await waitFor(() => api.log.some(({ status }) => status === 422), "the refusal");
  await view(page);
  await says(page, `No title. ${KEPT}`);
  assert.equal(await held(page), "xOne");

  const second = gate();
  api.holdSave = second.hold;
  api.refuseSave = undefined;
  await clickOn(page, SAVE);
  await says(page, "Saving…");
  await close(page);
  second.release();
  await until(page, `${row("tides.md")}.textContent.includes("v2 · User")`);
  assert.equal(await page.evaluate(`${VIEWER}.open`), false);
  await view(page);
  assert.equal(await page.evaluate(`!!${FIELD}`), false);
});

test("a session's deletion drops its drafts", async (t) => {
  const { api, page } = await open(t, oneFile("One"));
  await edit(page);
  await type(page, "x");
  api.publish("lab.session.deleted", id(1), { id: id(1) });
  await until(page, `!${VIEWER}.open`);
  assert.equal(
    await page.evaluate(`window.dispatchEvent(new Event("beforeunload", { cancelable: true }))`),
    true,
  );
});

test("a reload asks first while a draft has changed, then loses it", async (t) => {
  const { page } = await open(t, oneFile("One"));
  const asked: string[] = [];
  let accept = false;
  page.on("Page.javascriptDialogOpening", ({ type }) => {
    asked.push(type);
    void page.cdp("Page.handleJavaScriptDialog", { accept });
  });
  await page.cdp("Page.enable");
  await edit(page);
  await type(page, "x");
  await close(page);
  await page.evaluate("window.here = true");
  await page.cdp("Page.reload").catch(() => undefined);
  await waitFor(() => asked.length === 1, "the question");
  assert.equal(await page.evaluate("window.here"), true);
  await view(page);
  assert.equal(await held(page), "xOne");
  accept = true;
  await page.cdp("Page.reload").catch(() => undefined);
  await waitFor(() => asked.length === 2, "the second question");
  await until(page, `window.here === undefined && !!${row("tides.md")}`);
  await view(page);
  assert.equal(await page.evaluate(`!!${FIELD}`), false);
  assert.deepEqual(asked, ["beforeunload", "beforeunload"]);
});

test("no key of the app's fires from the field, and Escape stops no answer", async (t) => {
  const { api, page } = await open(t, oneFile("One"));
  await edit(page);
  await type(page, "abms?t/");
  assert.equal(await held(page), "abms?t/One");
  assert.deepEqual(
    await page.evaluate(`[...document.querySelectorAll("dialog:modal")].map((d) => d.id)`),
    ["artifact"],
  );
  answer(api, "running");
  await says(page, `Waiting for the answer to end. ${KEPT}`);
  await close(page);
  assert.ok(!api.log.some(({ path }) => path.endsWith("/stop")));
});

test("from the list, Escape closes the editor alone, and the focus returns to the row", async (t) => {
  const { page } = await open(t, oneFile("One"));
  await click(page, ".artifacts-button");
  await until(page, `${LIST}.open`);
  await clickOn(page, row("tides.md"));
  await until(page, editable);
  await clickOn(page, EDIT);
  await type(page, "x");
  await close(page);
  assert.deepEqual(
    await page.evaluate(`[${LIST}.open, document.activeElement === ${row("tides.md")}]`),
    [true, true],
  );
});

const longName = `${"quarterly-revenue-by-region-".repeat(8)}`.slice(0, 197) + ".md";

const fits = (page: Page): Promise<unknown> =>
  page.evaluate(`(() => {
    const dialog = ${VIEWER};
    const box = dialog.getBoundingClientRect();
    const all = [document.documentElement, document.body, dialog, ...dialog.querySelectorAll("*")];
    const drawn = all.filter((el) => el.checkVisibility() && !el.closest("svg, select, .glyph-hint"));
    const scrolling = (el) => !["visible", "clip"].includes(getComputedStyle(el).overflowY);
    return {
      inView: box.top >= 0 && box.bottom <= innerHeight && box.left >= 0 && box.right <= innerWidth,
      sideways: drawn.filter((el) => el.scrollWidth > el.clientWidth && el.clientWidth > 0).map((el) => el.className),
      scrolls: drawn.filter((el) => scrolling(el) && el.scrollHeight > el.clientHeight).map((el) => el.classList[0]),
    };
  })()`);

const places = (page: Page): Promise<unknown> =>
  page.evaluate(`[${VIEWER}, ...${VIEWER}.querySelectorAll(
    ".dialog-header, .artifact-editing, .artifact-discard, .artifact-save, .artifact-status, .artifact-field",
  )].map((el) => {
    const { x, y, width, height } = el.getBoundingClientRect();
    return [x, y, width, height];
  })`);

for (const width of [1280, 390]) {
  const place = { width, height: width === 390 ? 844 : 800 };
  const alone = { inView: true, sideways: [], scrolls: ["artifact-field"] };

  test(`at ${width}px the field alone scrolls under a 200-character name, on 5,000 lines and on an unbroken line of 10,000 characters, and no short status moves anything`, async (t) => {
    const lines = Array.from({ length: 5000 }, (_, i) => `Line ${i + 1} of the file`).join("\n");
    const { api, page } = await open(
      t,
      (api) =>
        hold(
          api,
          1,
          [save(api, id(1), "entry-1", longName, 1, text(lines))],
          [save(api, id(1), "entry-2", "wide.txt", 1, text("w".repeat(10_000)))],
          [save(api, id(1), "entry-3", "short.txt", 1, text("One"))],
        ),
      place,
    );
    await edit(page, longName);
    assert.deepEqual(await fits(page), alone);
    const before = await places(page);
    await type(page, "x");
    await says(page, "");
    assert.deepEqual(await places(page), before, "as the status goes");
    for (const state of ["running", "waiting", "unfinished", "done"] as const) {
      answer(api, state);
      await until(page, `${SAVE}.disabled === ${state !== "done"}`);
      assert.deepEqual(await places(page), before, state);
    }
    await close(page);
    await edit(page, "wide.txt");
    assert.deepEqual(await fits(page), alone);
    await close(page);
    await edit(page, "short.txt");
    assert.deepEqual(await fits(page), { ...alone, scrolls: [] });
  });

  test(`at ${width}px a long refusal shows whole, the rows above it still, and the field keeps the rest`, async (t) => {
    const { api, page } = await open(t, oneFile("One\n".repeat(200)), place);
    await edit(page);
    await type(page, "x");
    const before = (await places(page)) as number[][];
    api.refuseSave = {
      status: 422,
      type: "refused",
      detail: `Node "${"unbroken".repeat(20)}" ${"has no text, ".repeat(20)}and can't be drawn.`,
    };
    await clickOn(page, SAVE);
    await until(page, `${STATUS}.textContent.endsWith("${KEPT}") && !${SAVE}.disabled`);
    assert.deepEqual(await fits(page), alone);
    assert.deepEqual(((await places(page)) as number[][]).slice(0, 5), before.slice(0, 5));
    assert.ok(await page.evaluate(`${FIELD}.clientHeight > 100`));
  });
}
