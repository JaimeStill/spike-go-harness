// A person's copy of an older version of an artifact, in the viewer, behind a fixture of the lab's
// API (support/api.ts): Copy shows in Edit's place on an older version of any type up to 32 MiB,
// on the current branch alone; it opens the name row with a suggestion the branch doesn't have, its
// part ahead of the suffix selected; Create, or Enter, shows the copy as version 1, under the check's
// note, with the focus on the select and Edit when its type allows; a refusal and a failure keep the
// name and say why; Create is off while the name is empty, while an answer runs, waits, or is
// unfinished, and while the copy is made, the status line saying which; Cancel and Escape close the
// row alone; another version, a move of the branch, another session, and closing the viewer drop the
// row, and a copy that ends after shows nothing; a button that takes the other's place takes no
// press at first; a draft of the copy's name is kept; no key of the app's fires from the field; and
// the row, a 200-character name, and a long refusal fit at 390px and 1280px, nothing sideways, the
// rows above the status still.

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import { launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { Artifact } from "../../src/services/api.ts";
import type { FixtureAPI } from "./support/api.ts";
import { clickOn, press, type } from "./support/app.ts";
import { save, saving } from "./support/artifacts.ts";
import { id, summary, waitFor } from "./support/chat.ts";
import type { Fixture, Place } from "./support/chat.ts";
import {
  CONTENT,
  DISCARD,
  EDIT,
  FIELD,
  SAVE,
  SELECT,
  THREAD,
  VIEWER,
  answer,
  close,
  editable,
  fits,
  gate,
  held,
  hold,
  openArtifacts,
  row,
  settled,
  text,
  utf8,
  view,
} from "./support/editor.ts";

let browser: Browser;

before(async () => {
  browser = await launch();
});
after(async () => {
  await browser?.close();
});

const open = (
  t: { after(fn: () => Promise<void>): void },
  setup: (api: FixtureAPI) => void,
  place?: Place,
): Promise<Fixture> => openArtifacts(browser, t, setup, place);

const COPY = `document.querySelector(".artifact-copy")`;
const COPIER = `document.querySelector(".artifact-copier")`;
const NAME = `document.querySelector(".artifact-copy-name")`;
const CREATE = `document.querySelector(".artifact-copy-create")`;
const CANCEL = `document.querySelector(".artifact-copy-cancel")`;
const SAID = `document.querySelector(".artifact-copy-status")`;

const PNG = new Uint8Array(
  Buffer.from(
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
    "base64",
  ),
);

const copyable = `!${COPY}.hidden && ${COPY}.checkVisibility({ visibilityProperty: true })`;

const twoVersions =
  (name = "tides.md") =>
  (api: FixtureAPI) =>
    hold(api, 1, [
      save(api, id(1), "entry-2", name, 2, text("Two", "text/markdown")),
      save(api, id(1), "entry-1", name, 1, text("One", "text/markdown")),
    ]);

const choose = async (page: Page, version: number): Promise<void> => {
  await page.evaluate(`(() => {
    const select = ${SELECT};
    select.value = [...select.options].find((o) => o.text === "${version}").value;
    select.dispatchEvent(new Event("change", { bubbles: true }));
  })()`);
  await until(page, settled);
};

const copy = async (page: Page, name = "tides.md"): Promise<void> => {
  await view(page, name);
  await choose(page, 1);
  await until(page, copyable);
  await clickOn(page, COPY);
  await until(page, `document.activeElement === ${NAME}`);
};

const rename = (page: Page, name: string): Promise<void> =>
  page.evaluate(`(() => {
    ${NAME}.value = ${JSON.stringify(name)};
    ${NAME}.dispatchEvent(new InputEvent("input", { bubbles: true }));
  })()`);

const says = (page: Page, said: string): Promise<unknown> =>
  until(page, `${SAID}.textContent === ${JSON.stringify(said)}`);

const named = (page: Page): Promise<string> => page.evaluate(`${NAME}.value`);

const creates = (page: Page): Promise<boolean> => page.evaluate(`!${CREATE}.disabled`);

const copies = (api: FixtureAPI): unknown[] =>
  api.log.filter(({ path }) => path.endsWith("/copies")).map(({ path, body }) => [path, body]);

const focused = (page: Page, element: string): Promise<boolean> =>
  page.evaluate(`document.activeElement === ${element}`);

const shown = (page: Page): Promise<unknown> =>
  page.evaluate(`({
    title: document.querySelector("#artifact-title").textContent,
    versions: [...${SELECT}.options].map((o) => o.text),
    saver: ${VIEWER}.querySelector(".artifact-saver").textContent,
    saved: ${VIEWER}.querySelector(".artifact-saved").textContent,
    row: ${COPIER}.checkVisibility(),
    focus: document.activeElement === ${SELECT},
  })`);

test("Copy shows in Edit's place on an older version of any type up to 32 MiB, on the current branch alone", async (t) => {
  const { page } = await open(t, (api) => {
    const pair = (n: number, name: string, type: string, size?: number): [Artifact, Artifact] => {
      const one = save(api, id(1), `entry-${n}-1`, name, 1, text("PK", type));
      return [
        save(api, id(1), `entry-${n}-2`, name, 2, text("PK", type)),
        { ...one, size: size ?? one.size },
      ];
    };
    const gone = pair(5, "gone.md", "text/markdown");
    const left = save(api, id(1), "entry-left", "left.md", 1, text("Left"));
    hold(
      api,
      1,
      pair(1, "tides.md", "text/markdown"),
      pair(2, "a.zip", "application/zip"),
      pair(3, "fits.bin", "application/octet-stream", 33_554_432),
      pair(4, "big.bin", "application/octet-stream", 33_554_433),
      gone,
    );
    const path = gone[1].url.slice("/api/".length);
    api.files.set(path, { ...text(""), missing: "The file is missing." });
    api.threads.get(id(1))?.push(...saving("entry-left", left));
  });
  for (const [name, has] of [
    ["tides.md", true],
    ["a.zip", true],
    ["fits.bin", true],
    ["big.bin", false],
    ["gone.md", true],
  ] as const) {
    await view(page, name);
    assert.equal(await page.evaluate(copyable), false, `${name}'s newest`);
    await choose(page, 1);
    assert.equal(await page.evaluate(copyable), has, name);
    assert.equal(await page.evaluate(editable), false, name);
    await close(page);
  }
  await until(page, `${THREAD}.querySelectorAll(".artifacts a").length === 11`);
  await page.evaluate(`[...${THREAD}.querySelectorAll(".artifacts a")].at(-1).click()`);
  await until(page, settled);
  assert.equal(await page.evaluate(`!!${SELECT}.querySelector("optgroup")`), true);
  assert.deepEqual([await page.evaluate(copyable), await page.evaluate(editable)], [false, false]);
  await close(page);

  await view(page);
  await until(page, editable);
  const place = (element: string) =>
    page.evaluate(`(() => {
      const { x, y, width } = ${element}.getBoundingClientRect();
      return [x, y, width];
    })()`);
  const download = `${VIEWER}.querySelector(".artifact-download")`;
  const before = [await place(EDIT), await place(download)];
  await choose(page, 1);
  assert.deepEqual([await place(COPY), await place(download)], before);
});

test("Copy opens a suggested name, and Create shows the copy as version 1, with the check's note, to edit", async (t) => {
  const { api, page } = await open(t, (api) =>
    hold(
      api,
      1,
      [
        save(api, id(1), "entry-2", "talk.slides.md", 2, text("Two", "text/markdown")),
        save(api, id(1), "entry-1", "talk.slides.md", 1, text("One", "text/markdown")),
      ],
      [save(api, id(1), "entry-3", "talk-v1.slides.md", 1, text("Taken", "text/markdown"))],
    ),
  );
  await copy(page, "talk.slides.md");
  assert.equal(await named(page), "talk-v1-2.slides.md");
  assert.deepEqual(await page.evaluate(`[${NAME}.selectionStart, ${NAME}.selectionEnd]`), [
    0,
    "talk-v1-2".length,
  ]);
  assert.equal(await page.evaluate(`${NAME}.labels[0].textContent`), "New name");
  assert.deepEqual([await creates(page), await page.evaluate(`${SAID}.textContent`)], [true, ""]);
  await clickOn(page, COPY);
  assert.equal(await focused(page, NAME), true, "pressed again");
  await page.evaluate(`${NAME}.setSelectionRange(0, 9)`);
  await type(page, "abms?t/");
  assert.equal(await named(page), "abms?t/.slides.md", "no key of the app's fires");
  assert.deepEqual(
    await page.evaluate(`[...document.querySelectorAll("dialog:modal")].map((d) => d.id)`),
    ["artifact"],
  );
  await rename(page, " mine.md ");
  api.saveNote = "The file has no title.";
  await press(page, "Enter");
  await until(page, `document.querySelector("#artifact-title").textContent === "mine.md"`);
  await until(page, editable);
  assert.deepEqual(copies(api), [
    [`sessions/${id(1)}/entries/entry-1/artifacts/0/copies`, { name: "mine.md" }],
  ]);
  assert.deepEqual(await shown(page), {
    title: "mine.md",
    versions: ["1"],
    saver: "User",
    saved: "Saved as version 1. The file has no title.",
    row: false,
    focus: true,
  });
  assert.equal(await page.evaluate(`${CONTENT}.querySelector(".frame").textContent.trim()`), "One");
  await until(page, `${row("mine.md")}.textContent.includes("v1 · User")`);

  await clickOn(page, EDIT);
  await type(page, "x");
  api.saveNote = undefined;
  await clickOn(page, SAVE);
  await until(page, `!${FIELD}`);
  assert.equal(utf8(api.edits[0]), "xOne");
  await until(page, `${row("mine.md")}.textContent.includes("v2 · User")`);
});

test("an image copies, with no Edit", async (t) => {
  const { page } = await open(t, (api) =>
    hold(api, 1, [
      save(api, id(1), "entry-2", "a.png", 2, text(PNG, "image/png")),
      save(api, id(1), "entry-1", "a.png", 1, text(PNG, "image/png")),
    ]),
  );
  await copy(page, "a.png");
  await clickOn(page, CREATE);
  await until(page, `document.querySelector("#artifact-title").textContent === "a-v1.png"`);
  await until(page, settled);
  assert.deepEqual(await shown(page), {
    title: "a-v1.png",
    versions: ["1"],
    saver: "User",
    saved: "Saved as version 1.",
    row: false,
    focus: true,
  });
  assert.equal(
    await page.evaluate(`document.querySelector(".artifact-content").contentType`),
    "image/png",
  );
  assert.deepEqual([await page.evaluate(copyable), await page.evaluate(editable)], [false, false]);
});

test("a refusal keeps the name and says why: a name's goes as the name changes, any other at the next try", async (t) => {
  const { api, page } = await open(t, (api) => {
    twoVersions()(api);
    const lists = api.artifacts.get(id(1)) ?? [];
    const other = save(api, id(1), "entry-3", "b.txt", 1, text("B"));
    api.artifacts.set(id(1), [...lists, { name: "b.txt", versions: [other] }]);
  });
  await copy(page);
  const refused = async (name: string, said: string, refuse?: FixtureAPI["refuseSave"]) => {
    api.refuseSave = refuse;
    await rename(page, name);
    await clickOn(page, CREATE);
    await says(page, said);
    assert.deepEqual([await named(page), await creates(page)], [name, true]);
    assert.equal(await focused(page, NAME), true);
  };
  await refused("b.txt", "An artifact here already has that name. Choose another.");
  await type(page, "x");
  await says(page, "");
  await refused("a/b", "That name can't be used.");
  await type(page, "x");
  await says(page, "");
  for (const [status, type, detail] of [
    [422, "refused", "Slide 2 has no title."],
    [404, "missing", "The version's file is missing, so it can't be copied."],
    [413, "too-large", "The version is too large to copy."],
    [409, "not-on-branch", "The session's current branch doesn't have this version."],
  ] as const) {
    await refused("new.md", detail, { status, type, detail });
  }
  await refused("new.md", "Refused. The copy may not have gone through.", { status: 500 });
  await type(page, "x");
  await says(page, "Refused. The copy may not have gone through.");
  const busy = "An answer is running. Save once it ends.";
  await refused("new.md", busy, { status: 409, type: "busy", detail: busy });
  answer(api, "running");
  await says(page, "Waiting for the answer to end.");
  answer(api, "done");
  await says(page, "");
  api.refuseSave = undefined;
  await clickOn(page, CREATE);
  await until(page, `document.querySelector("#artifact-title").textContent === "new.md"`);
});

test("Create is off until the answer is done, while the name is empty, and while the copy is made, and the status line says which", async (t) => {
  const { api, page } = await open(t, twoVersions());
  await copy(page);
  for (const [state, why] of [
    ["running", "Waiting for the answer to end."],
    ["waiting", "Waiting on your decisions."],
    ["unfinished", "Continue the unfinished answer first."],
  ] as const) {
    answer(api, state);
    await says(page, why);
    assert.equal(await creates(page), false, state);
  }
  await press(page, "Enter");
  answer(api, "done");
  await says(page, "");
  await page.evaluate(`${CREATE}.focus()`);
  answer(api, "running");
  await says(page, "Waiting for the answer to end.");
  assert.equal(await focused(page, NAME), true);
  answer(api, "done");
  await says(page, "");

  for (const empty of ["", "  "]) {
    await rename(page, empty);
    await says(page, "Type a name for the copy.");
    assert.equal(await creates(page), false);
    await press(page, "Enter");
  }
  assert.deepEqual(copies(api), []);

  await rename(page, "new.md");
  const slow = gate();
  api.holdSave = slow.hold;
  await press(page, "Enter");
  await says(page, "Creating…");
  await press(page, "Enter");
  await press(page, "Escape");
  assert.deepEqual(
    await page.evaluate(
      `[${CREATE}.disabled, ${CANCEL}.disabled, ${NAME}.readOnly, ${COPIER}.hidden, ${VIEWER}.open]`,
    ),
    [true, true, true, false, true],
  );
  slow.release();
  await until(page, `${COPIER}.hidden`);
  assert.equal(copies(api).length, 1);
});

test("Cancel and Escape close the name row alone, the focus on Copy, and the next Copy suggests anew", async (t) => {
  const { api, page } = await open(t, twoVersions());
  await copy(page);
  for (const leave of [() => clickOn(page, CANCEL), () => press(page, "Escape")]) {
    await rename(page, "mine.md");
    await leave();
    await until(page, `${COPIER}.hidden`);
    assert.deepEqual(
      [await page.evaluate(`${VIEWER}.open`), await focused(page, COPY)],
      [true, true],
    );
    await press(page, "Enter");
    await until(page, `document.activeElement === ${NAME}`);
    assert.equal(await named(page), "tides-v1.md");
  }
  await page.evaluate(`${CREATE}.focus()`);
  await press(page, "Escape");
  await until(page, `${COPIER}.hidden`);
  await close(page);
  assert.deepEqual(copies(api), []);
});

test("another version, a move of the branch, closing, and another session each drop the name row", async (t) => {
  const { api, page } = await open(t, (api) => {
    twoVersions()(api);
    hold(api, 2, [save(api, id(2), "entry-1", "other.md", 1, text("Other"))]);
  });
  await copy(page);
  await choose(page, 2);
  assert.equal(await page.evaluate(`${COPIER}.hidden`), true, "another version");
  await choose(page, 1);
  assert.equal(await page.evaluate(`${COPIER}.hidden`), true, "the version again");

  await clickOn(page, COPY);
  await until(page, `document.activeElement === ${NAME}`);
  const one = api.artifacts.get(id(1))?.[0]?.versions[1];
  assert.ok(one);
  api.artifacts.set(id(1), [{ name: "tides.md", versions: [one] }]);
  api.update(summary(1, { artifacts: 1, last: "entry-1" }));
  await until(page, `${COPIER}.hidden && ${SELECT}.options.length === 1`);
  assert.equal(await focused(page, SELECT), true, "the branch moved");
  await close(page);

  api.artifacts.set(id(1), []);
  twoVersions("again.md")(api);
  api.update(summary(1, { artifacts: 1, last: "entry-2" }));
  await until(page, `!!${row("again.md")}`);
  await copy(page, "again.md");
  await clickOn(page, `${VIEWER}.querySelector(".dialog-header button")`);
  await until(page, `!${VIEWER}.open`);
  await view(page, "again.md");
  assert.equal(await page.evaluate(`${COPIER}.hidden`), true, "closed");
  await close(page);

  await copy(page, "again.md");
  await page.evaluate(`document.querySelector("lab-session-list").dispatchEvent(
    new CustomEvent("select", { detail: { id: "${id(2)}" } }))`);
  await until(page, `!${VIEWER}.open && !!${row("other.md")}`);
  await view(page, "other.md");
  assert.equal(await page.evaluate(`${COPIER}.hidden`), true, "another session");
  assert.deepEqual(copies(api), []);
});

test("a copy that ends once its row is gone changes nothing shown", async (t) => {
  const { api, page } = await open(t, twoVersions());
  await copy(page);
  const slow = gate();
  api.holdSave = slow.hold;
  await press(page, "Enter");
  await says(page, "Creating…");
  await choose(page, 2);
  await choose(page, 1);
  await clickOn(page, COPY);
  await until(page, `document.activeElement === ${NAME}`);
  await rename(page, "second.md");
  assert.equal(await creates(page), true);
  slow.release();
  await until(page, `!!${row("tides-v1.md")}`);
  assert.deepEqual(
    [await named(page), await page.evaluate(`${COPIER}.hidden`)],
    ["second.md", false],
  );
  assert.equal(
    await page.evaluate(`document.querySelector("#artifact-title").textContent`),
    "tides.md",
  );
});

test("a button that takes the other's place as the branch changes takes no press at first", async (t) => {
  const { api, page } = await open(t, (api) =>
    hold(api, 1, [save(api, id(1), "entry-1", "tides.md", 1, text("One"))]),
  );
  await view(page);
  await until(page, editable);
  await page.evaluate(`${EDIT}.focus()`);
  const newest = api.artifacts.get(id(1))?.[0]?.versions[0];
  const now = api.sessions[0];
  assert.ok(newest && now);
  await page.evaluate(`(() => {
    const copy = ${COPY};
    window.pressed = new Promise((resolve) => new MutationObserver(() => {
      const disabled = copy.disabled;
      copy.click();
      resolve([disabled, ${COPIER}.hidden]);
    }).observe(copy, { attributeFilter: ["hidden"] }));
  })()`);
  api.saveVersion(now, newest, new Uint8Array(Buffer.from("Two")));
  assert.deepEqual(await page.evaluate("window.pressed"), [true, true]);
  assert.equal(await focused(page, SELECT), true);
  await until(page, `!${COPY}.disabled`);
  await clickOn(page, COPY);
  await until(page, `document.activeElement === ${NAME}`);

  await page.evaluate(`(() => {
    const edit = ${EDIT};
    window.pressed = new Promise((resolve) => new MutationObserver(() => {
      if (edit.hidden) return;
      const disabled = edit.disabled;
      edit.click();
      resolve([disabled, !!${FIELD}]);
    }).observe(edit, { attributeFilter: ["hidden"] }));
  })()`);
  api.artifacts.set(id(1), [{ name: "tides.md", versions: [newest] }]);
  api.update(summary(1, { artifacts: 1, last: "entry-1" }));
  assert.deepEqual(await page.evaluate("window.pressed"), [true, false]);
  await until(page, `!${EDIT}.disabled`);
  await clickOn(page, EDIT);
  await until(page, `!!${FIELD}`);
});

test("Edit on a copy opens the draft its name has from another branch", async (t) => {
  const { api, page } = await open(t, (api) =>
    hold(api, 1, [save(api, id(1), "entry-9", "mine.md", 1, text("Mine"))]),
  );
  await view(page, "mine.md");
  await until(page, editable);
  await clickOn(page, EDIT);
  await type(page, "x");
  await close(page);
  twoVersions()(api);
  api.update(summary(1, { artifacts: 1, last: "entry-2" }));
  await until(page, `!!${row("tides.md")} && !${row("mine.md")}`);
  await copy(page);
  await rename(page, "mine.md");
  await press(page, "Enter");
  await until(page, `document.querySelector("#artifact-title").textContent === "mine.md"`);
  await until(page, editable);
  await clickOn(page, EDIT);
  assert.equal(await held(page), "xMine");
  await clickOn(page, DISCARD);
  await until(page, `!${FIELD}`);
});

const longName = `${"quarterly-revenue-by-region-".repeat(8)}`.slice(0, 197) + ".md";

for (const width of [1280, 390]) {
  const place = { width, height: width === 390 ? 844 : 800 };

  test(`at ${width}px the name row fits under a 200-character name, and neither a short status nor a long refusal moves the rows above it`, async (t) => {
    const pair = (api: FixtureAPI, n: number, name: string): [Artifact, Artifact] => [
      save(api, id(1), `entry-${n}-2`, name, 2, text("Two\n\n".repeat(200), "text/markdown")),
      save(api, id(1), `entry-${n}-1`, name, 1, text("One\n\n".repeat(200), "text/markdown")),
    ];
    const { api, page } = await open(
      t,
      (api) => hold(api, 1, pair(api, 1, longName), pair(api, 2, "tides.md")),
      place,
    );
    await copy(page, longName);
    const sideways = async () => {
      const { inView, sideways } = (await fits(page)) as { inView: boolean; sideways: string[] };
      return [inView, sideways.filter((name) => name !== "artifact-copy-name")];
    };
    const places = () =>
      page.evaluate(`[${VIEWER}, ...${VIEWER}.querySelectorAll(
        ".dialog-header, .artifact-controls, .artifact-copy-name, .artifact-copy-cancel, .artifact-copy-create",
      )].map((el) => {
        const { x, y, width, height } = el.getBoundingClientRect();
        return [x, y, width, height];
      })`);
    const body = () =>
      page.evaluate(`document.querySelector(".artifact-body").getBoundingClientRect().y`);
    assert.deepEqual(await sideways(), [true, []]);
    const before = [await places(), await body()];
    for (const state of ["running", "waiting", "unfinished", "done"] as const) {
      answer(api, state);
      await until(page, `${CREATE}.disabled === ${state !== "done"}`);
      assert.deepEqual([await places(), await body()], before, state);
    }
    api.refuseSave = {
      status: 422,
      type: "refused",
      detail: `Node "${"unbroken".repeat(20)}" ${"has no text, ".repeat(20)}and can't be drawn.`,
    };
    const refused = async () => {
      const rows = await places();
      await clickOn(page, CREATE);
      await until(page, `${SAID}.textContent.startsWith("Node")`);
      assert.deepEqual(await sideways(), [true, []]);
      assert.deepEqual(await places(), rows);
    };
    await refused();
    await press(page, "Escape");
    await until(page, `${COPIER}.hidden`);
    await close(page);
    await copy(page);
    await refused();
    assert.ok(await page.evaluate(`document.querySelector(".artifact-body").clientHeight > 100`));
  });
}

test("a copy whose file went missing is refused in the row", async (t) => {
  const { api, page } = await open(t, twoVersions());
  await copy(page);
  const path = `sessions/${id(1)}/entries/entry-1/artifacts/0`;
  api.files.set(path, { ...text(""), missing: "The file is missing." });
  await press(page, "Enter");
  await says(page, "The version's file is missing, so it can't be copied.");
  await waitFor(() => copies(api).length === 1, "the copy");
});
