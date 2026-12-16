// Saved artifacts behind a fixture of the lab's API (support/api.ts): a plain press of a saved
// artifact's link opens the viewer on it, and a modified one is the browser's; the viewer shows its
// name, type, and size, its versions the newest first, and Download to the version shown, at most
// 56rem wide, its header and controls staying put as its content scrolls; text, JSON, and Markdown,
// an image, and a clip show, HTML as a page and SVG as an image, each with its source, any other
// type and text past the limit, a page's included, as a note with the download, and a missing file
// as the service's own message; a version the branch lacks opens from its link; a late answer never
// fills another view, and closing aborts the read; a page's scripts, and a library from a listed
// site, run only once Run scripts is pressed, and a running page ends as another version is chosen,
// as the viewer closes, as the branch moves, and as another session opens; Escape in a page's frame
// is the page's, and Close still closes; a page fills the body, and nothing moves as a version
// loads or its scripts start; the Artifacts button carries its count over its corner, A opens the
// list on its search field, one row per name, the last saved first, and the count and the open list
// follow a save, a move, and another session; an empty list says how an artifact comes to be, with
// no field; typing keeps the names and the types that match, says so once it pauses, and fires no
// key of the app's; past 12 the list pages; only its rows move, whatever is typed or turned to; a
// save and a move keep the search, the page while it exists, and the focus; Escape closes one layer
// at a time, the field's included, focus going back to what opened each, and closing the list
// starts it over; a version the service makes a page of opens on that page, or on why there is none,
// with its text under Source, read and aborted together with it, and shows by its media type without
// one; and fifty artifacts and 200-character names scroll nothing sideways.

import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { after, before, test } from "node:test";

import { launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { Artifact, Item } from "../../src/services/api.ts";
import type { FixtureAPI, MadePage, Stored } from "./support/api.ts";
import { click, clickOn, press, type } from "./support/app.ts";
import { save, saving, versionsOf } from "./support/artifacts.ts";
import { id, openChat, summary, waitFor } from "./support/chat.ts";
import type { Fixture, Place } from "./support/chat.ts";
import { CONFIG } from "./support/build.ts";
import { clip } from "./support/clips.ts";
import { pngURL } from "./support/images.ts";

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
const SEARCH = `document.querySelector(".artifacts-search")`;
const PAGES = `document.querySelector(".artifacts-pages")`;
const SELECT = `document.querySelector(".artifact-version-field")`;

const SKILL = readFileSync("../skills/artifact-page/SKILL.md", "utf8");
const LIMIT = Number(/over ([0-9,]+) bytes/.exec(SKILL)?.[1]?.replaceAll(",", ""));

const text = (body: string): Stored => ({ type: "text/plain", body });

async function open(
  t: { after(fn: () => Promise<void>): void },
  setup: (api: FixtureAPI) => void,
  place: Place = {},
): Promise<Fixture> {
  const fixture = await openChat(browser, t, setup, { path: `?session=${id(1)}`, ...place });
  await waitFor(() => fixture.api.streams > 0, "the event stream");
  await until(
    fixture.page,
    `document.querySelector(".artifacts-button")?.hasAttribute("aria-keyshortcuts")`,
  );
  return fixture;
}

function hold(api: FixtureAPI, ...lists: [Artifact, ...Artifact[]][]): void {
  api.sessions = [
    ...api.sessions.filter((s) => s.id !== id(1)),
    summary(1, { artifacts: lists.length }),
  ];
  api.artifacts.set(
    id(1),
    lists.map((l) => versionsOf(...l)),
  );
  api.threads.set(
    id(1),
    lists.flat().flatMap((a) => saving(a.entry, a)),
  );
}

const link = (label: string): string =>
  `[...${THREAD}.querySelectorAll(".artifacts a")].find((a) => a.textContent.replace(/\\s+/g, " ").trim() === ${JSON.stringify(label)})`;

async function follow(page: Page, label: string, modifiers = 0): Promise<void> {
  await until(page, `!!${link(label)}`);
  await page.evaluate(`${link(label)}.scrollIntoView({ block: "center" })`);
  await clickOn(page, link(label), modifiers);
}

const row = (name: string): string =>
  `document.querySelector('.artifact-row[data-name=${JSON.stringify(name)}]')`;

const settled = (page: Page): Promise<unknown> =>
  until(
    page,
    `${VIEWER}.open && (!!document.querySelector(".artifact-note") ||
      ["ready", "error"].includes(document.querySelector(".artifact-content")?.state))`,
  );

const drawn = (page: Page): Promise<string> =>
  page.evaluate(`(async () => {
    const viewer = document.querySelector(".artifact-content");
    await viewer?.updateComplete;
    return (document.querySelector(".artifact-note") ?? viewer?.shadowRoot)?.textContent.trim() ?? "";
  })()`);

const choose = (page: Page, url: string): Promise<void> =>
  page.evaluate(`(() => {
    const select = ${SELECT};
    select.value = ${JSON.stringify(url)};
    select.dispatchEvent(new Event("change", { bubbles: true }));
  })()`);

const versions = (page: Page): Promise<{ options: string[]; chosen: string; apart: string[] }> =>
  page.evaluate(`({
    options: [...${SELECT}.options].map((o) => o.textContent),
    chosen: ${SELECT}.selectedOptions[0]?.textContent ?? "",
    apart: [...${SELECT}.querySelectorAll("optgroup")].map((g) => g.label),
  })`);

const listed = (page: Page): Promise<string[]> =>
  page.evaluate(
    `[...document.querySelectorAll(".artifact-row")].map((r) => [r.querySelector(".artifact-name"), r.querySelector(".artifact-meta")].map((el) => el.textContent).join(" | "))`,
  );

const gate = (): { hold: Promise<void>; release: () => void } => {
  let release = () => {};
  const hold = new Promise<void>((resolve) => (release = resolve));
  return { hold, release };
};

const settle = () => new Promise((done) => setTimeout(done, 300));

const png = Buffer.from(pngURL(400, 300).split(",")[1] ?? "", "base64");

test("a press of a saved artifact's link opens the viewer on its version: name, type, size, the versions newest first, and Download to it", async (t) => {
  let made: Artifact[] = [];
  const { page } = await open(t, (api) => {
    const [v1, v2, v3] = [1, 2, 3].map((v) =>
      save(api, id(1), `entry-o${v}`, "report.txt", v, text(`Draft ${v}`)),
    ) as [Artifact, Artifact, Artifact];
    made = [v1, v2, v3];
    hold(api, [v3, v2, v1]);
  });
  await until(page, `document.querySelectorAll(".artifact-row").length === 1`);
  await follow(page, "report.txt v2");
  await settled(page);
  const head = () =>
    page.evaluate(`({
      modal: ${VIEWER}.matches(":modal"),
      name: document.querySelector("#artifact-title").textContent,
      type: ${VIEWER}.querySelector(".artifact-type").textContent,
      size: ${VIEWER}.querySelector(".artifact-size").textContent,
      href: ${VIEWER}.querySelector(".artifact-download").getAttribute("href"),
      download: ${VIEWER}.querySelector(".artifact-download").download,
      focus: document.activeElement === ${SELECT},
      path: location.pathname,
    })`);
  const shown = {
    modal: true,
    name: "report.txt",
    type: "text/plain",
    size: "7 bytes",
    href: made[1]?.url,
    download: "report.txt",
    focus: true,
    path: "/app/",
  };
  assert.deepEqual(await head(), shown);
  assert.deepEqual(await versions(page), { options: ["3", "2", "1"], chosen: "2", apart: [] });
  assert.equal(await drawn(page), "Draft 2");

  await choose(page, made[0]?.url ?? "");
  await until(page, `${CONTENT}?.textContent.includes("Draft 1")`);
  assert.deepEqual(await head(), { ...shown, href: made[0]?.url });
});

test("a press with Ctrl held is the browser's: no viewer opens", async (t) => {
  const { page } = await open(t, (api) =>
    hold(api, [save(api, id(1), "entry-o1", "report.txt", 1, text("Draft"))]),
  );
  await until(page, `!!${link("report.txt v1")}`);
  await page.evaluate(`${THREAD}.addEventListener("click", (event) => {
    window.left = event.defaultPrevented;
    event.preventDefault();
  })`);
  await follow(page, "report.txt v1", 2);
  await settle();
  assert.equal(await page.evaluate("window.left"), false, "the app leaves the press alone");
  assert.equal(await page.evaluate(`${VIEWER}.open`), false);
  await follow(page, "report.txt v1");
  await until(page, `${VIEWER}.open`);
});

test("the viewer shows Markdown, JSON, an image, and a clip that plays, stopping as it closes, and HTML as a page and SVG as an image, each with its source", async (t) => {
  const page_ = `<!doctype html><script>window.ran = true</script><h1>Title</h1>`;
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" onload="window.ran = true"><circle r="4"/></svg>`;
  const { page } = await open(t, (api) =>
    hold(
      api,
      [save(api, id(1), "entry-1", "a.md", 1, { type: "text/markdown", body: "# Title" })],
      [save(api, id(1), "entry-2", "a.json", 1, { type: "application/json", body: `{"a":1}` })],
      [save(api, id(1), "entry-3", "a.png", 1, { type: "image/png", body: png })],
      [save(api, id(1), "entry-4", "a.html", 1, { type: "text/html; charset=utf-8", body: page_ })],
      [save(api, id(1), "entry-5", "a.svg", 1, { type: "image/svg+xml", body: svg })],
      [save(api, id(1), "entry-6", "a.wav", 1, { type: "audio/wav", body: clip(5) })],
    ),
  );
  const view = async (name: string): Promise<string> => {
    await follow(page, `${name} v1`);
    await settled(page);
    return drawn(page);
  };
  const close = async () => {
    await press(page, "Escape");
    await until(page, `!${VIEWER}.open`);
  };
  assert.equal(await view("a.md"), "Title");
  assert.equal(await page.evaluate(`!!${CONTENT}.querySelector("h1")`), true, "Markdown renders");
  await close();
  assert.equal(await view("a.json"), `{\n  "a": 1\n}`);
  await close();
  await view("a.png");
  await until(page, `${CONTENT}.querySelector("img")?.naturalWidth === 400`);
  await close();
  for (const [name, source, shown] of [
    ["a.html", page_, "iframe.page"],
    ["a.svg", svg, "img.svg"],
  ] as const) {
    await view(name);
    await until(page, `!!${CONTENT}.querySelector(${JSON.stringify(shown)})`);
    assert.deepEqual(
      await page.evaluate(`({
        views: [...${CONTENT}.querySelectorAll('[role="radiogroup"] label')].map((l) => l.textContent.trim()),
        frames: ${CONTENT}.querySelectorAll("iframe").length,
        ran: window.ran === true,
        scripts: !!${CONTENT}.querySelector(".scripts"),
      })`),
      {
        views: ["Preview", "Source"],
        frames: name === "a.html" ? 1 : 0,
        ran: false,
        scripts: name === "a.html",
      },
      `${name} renders, running nothing`,
    );
    await clickOn(page, `${CONTENT}.querySelectorAll('input[name="view"]')[1]`);
    await until(page, `${CONTENT}.querySelector("pre")?.textContent === ${JSON.stringify(source)}`);
    assert.equal(
      await page.evaluate(`${CONTENT}.querySelectorAll("iframe, img").length`),
      0,
      `${name}'s source`,
    );
    await close();
  }
  await view("a.wav");
  await until(page, `${CONTENT}.querySelector("audio")?.duration > 4.9`);
  await page.evaluate(`(() => {
    window.clip = ${CONTENT}.querySelector("audio");
    window.clip.muted = true;
    return window.clip.play();
  })()`);
  assert.equal(await page.evaluate("window.clip.paused"), false);
  await close();
  await until(page, `window.clip.paused`);
});

test("a type the viewer can't show, and text past 500 kB, a page's included, say so beside the download, unread; text at the limit that the lab's skill gives shows", async (t) => {
  const { page } = await open(t, (api) =>
    hold(
      api,
      [save(api, id(1), "entry-1", "a.pdf", 1, { type: "application/pdf", body: "%PDF-1.7" })],
      [save(api, id(1), "entry-2", "a.zip", 1, { type: "application/zip", body: "PK" })],
      [save(api, id(1), "entry-3", "big.log", 1, text("x".repeat(LIMIT + 1)))],
      [save(api, id(1), "entry-4", "fits.log", 1, text("y".repeat(LIMIT)))],
      [
        save(api, id(1), "entry-5", "big.html", 1, {
          type: "text/html",
          body: `<!doctype html><p>${"z".repeat(LIMIT)}`,
        }),
      ],
    ),
  );
  await page.evaluate(`(() => {
    window.bodies = 0;
    for (const name of ["text", "blob", "arrayBuffer"]) {
      const read = Response.prototype[name];
      Response.prototype[name] = function () { window.bodies += 1; return read.call(this); };
    }
  })()`);
  const cant = "This type can't be shown here. Download it to open it.";
  for (const [name, note] of [
    ["a.pdf", cant],
    ["a.zip", cant],
    ["big.log", "Text over 500 kB isn't shown here. Download it to read it."],
    ["big.html", "Text over 500 kB isn't shown here. Download it to read it."],
  ] as const) {
    await page.evaluate("window.bodies = 0");
    await follow(page, `${name} v1`);
    await settled(page);
    assert.equal(await drawn(page), note, name);
    assert.deepEqual(
      await page.evaluate(`({
        download: ${VIEWER}.querySelector(".artifact-download").checkVisibility({ visibilityProperty: true }),
        content: !!document.querySelector(".artifact-content"),
        bodies: window.bodies,
      })`),
      { download: true, content: false, bodies: 0 },
    );
    await press(page, "Escape");
    await until(page, `!${VIEWER}.open`);
  }
  await follow(page, "fits.log v1");
  await settled(page);
  assert.equal((await drawn(page)).length, LIMIT);
});

test("a missing file shows the service's own message, with no download, and another version still shows", async (t) => {
  const missing = `chat: a stored file is missing: artifact "report.txt"`;
  let kept: Artifact | undefined;
  const { page } = await open(t, (api) => {
    const v1 = save(api, id(1), "entry-o1", "report.txt", 1, text("Draft 1"));
    const v2 = save(api, id(1), "entry-o2", "report.txt", 2, { ...text("Draft 2"), missing });
    kept = v1;
    hold(api, [v2, v1]);
  });
  await follow(page, "report.txt v2");
  await settled(page);
  const download = `${VIEWER}.querySelector(".artifact-download")`;
  const place = `${download}.getBoundingClientRect().toJSON()`;
  assert.ok((await drawn(page)).includes(missing));
  assert.equal(
    await page.evaluate(`${download}.checkVisibility({ visibilityProperty: true })`),
    false,
  );
  const before = await page.evaluate(place);
  await choose(page, kept?.url ?? "");
  await until(page, `${CONTENT}?.textContent.includes("Draft 1")`);
  assert.equal(
    await page.evaluate(`${download}.checkVisibility({ visibilityProperty: true })`),
    true,
  );
  assert.deepEqual(await page.evaluate(place), before, "the download keeps its place");
});

test("a version the branch lacks opens from its link, its type and size from the service, chosen under Not on this branch", async (t) => {
  let other: Artifact | undefined;
  const { api, page } = await open(t, (api) => {
    other = save(api, id(1), "entry-x2", "report.txt", 2, text("The other way"));
    const v1 = save(api, id(1), "entry-o1", "report.txt", 1, text("Draft 1"));
    const v2 = save(api, id(1), "entry-o2", "report.txt", 2, text("This way"));
    hold(api, [v2, v1]);
    api.threads.set(id(1), saving("entry-x2", other));
  });
  await until(page, `document.querySelectorAll(".artifact-row").length === 1`);
  await follow(page, "report.txt v2");
  await settled(page);
  assert.equal(await drawn(page), "The other way");
  assert.deepEqual(await versions(page), {
    options: ["2", "1", "2"],
    chosen: "2",
    apart: ["Not on this branch"],
  });
  assert.deepEqual(
    await page.evaluate(`({
      url: ${SELECT}.value,
      type: ${VIEWER}.querySelector(".artifact-type").textContent,
      size: ${VIEWER}.querySelector(".artifact-size").textContent,
    })`),
    { url: other?.url, type: "text/plain", size: "13 bytes" },
  );

  const [held] = api.artifacts.get(id(1)) ?? [];
  assert.ok(held && other);
  api.artifacts.set(id(1), [{ ...held, versions: [other, ...held.versions.slice(1)] }]);
  api.update(summary(1, { artifacts: 1, last: "entry-x2" }));
  await until(page, `${SELECT}.options.length === 2`);
  assert.deepEqual(await versions(page), { options: ["2", "1"], chosen: "2", apart: [] });
  assert.equal(await drawn(page), "The other way", "the version shown stays");
});

test("a version still being read never fills another's view, and closing aborts its read", async (t) => {
  const [slow, fast] = [gate(), gate()];
  let [first, last]: Artifact[] = [];
  const { page } = await open(t, (api) => {
    const v1 = save(api, id(1), "entry-o1", "report.txt", 1, {
      ...text("Slow"),
      hold: slow.hold,
    });
    const v2 = save(api, id(1), "entry-o2", "report.txt", 2, {
      ...text("Fast"),
      hold: fast.hold,
    });
    [first, last] = [v1, v2];
    hold(api, [v2, v1]);
  });
  await page.evaluate(`(() => {
    const read = window.fetch;
    window.signals = [];
    window.fetch = (url, init) => {
      if (String(url).includes("/entries/")) window.signals.push(init.signal);
      return read(url, init);
    };
  })()`);
  const aborted = (): Promise<boolean[]> =>
    page.evaluate("window.signals.map((signal) => signal.aborted)");
  await follow(page, "report.txt v1");
  await until(page, `${CONTENT}?.textContent.includes("Loading")`);
  await choose(page, last?.url ?? "");
  await settle();
  assert.match(await drawn(page), /^Loading/, "the read aborted shows nothing in its place");
  fast.release();
  await until(page, `${CONTENT}?.textContent.includes("Fast")`);
  assert.deepEqual(await aborted(), [true, false]);

  await choose(page, first?.url ?? "");
  await until(page, `${CONTENT}?.textContent.includes("Loading")`);
  await press(page, "Escape");
  await until(page, `!${VIEWER}.open && window.signals.every((signal) => signal.aborted)`);
  await follow(page, "report.txt v2");
  await settled(page);
  slow.release();
  await settle();
  assert.equal(await drawn(page), "Fast");
  assert.equal((await versions(page)).chosen, "2");
});

test("another session opening closes the viewer, and the late answer fills nothing", async (t) => {
  const slow = gate();
  const { api, page } = await open(t, (api) =>
    hold(api, [
      save(api, id(1), "entry-o1", "report.txt", 1, { ...text("Session 1's"), hold: slow.hold }),
    ]),
  );
  await follow(page, "report.txt v1");
  await until(page, `${CONTENT}?.textContent.includes("Loading")`);
  api.publish("lab.session.deleted", id(1), { id: id(1) });
  await until(page, `!${VIEWER}.open`);
  slow.release();
  await settle();
  assert.deepEqual(
    await page.evaluate(
      `[${VIEWER}.open, ${VIEWER}.querySelector(".artifact-body").childElementCount]`,
    ),
    [false, 0],
  );
});

test("the Artifacts button carries its count over its corner, moving nothing, and A opens the list, one row per name, the last saved first", async (t) => {
  const { api, page } = await open(t, (api) => {
    api.sessions = [summary(1)];
  });
  const button = `document.querySelector(".artifacts-button")`;
  const state = (): Promise<unknown> =>
    page.evaluate(`(() => {
      const count = document.querySelector(".artifacts-count");
      return {
        count: count.checkVisibility() ? count.textContent : null,
        said: ${button}.getAttribute("aria-description"),
        keys: ${button}.getAttribute("aria-keyshortcuts"),
        disabled: ${button}.disabled,
        between: document.querySelector("lab-artifacts").previousElementSibling.matches("lab-branches") &&
          document.querySelector("lab-artifacts").nextElementSibling.matches(".session-settings-button"),
      };
    })()`);
  const place = `[".branches-button", ".artifacts-button", ".session-settings-button"].map((s) =>
    document.querySelector(s).getBoundingClientRect().toJSON())`;
  const none = { count: null, said: "", keys: "A", disabled: false, between: true };
  assert.deepEqual(await state(), none);
  const before = await page.evaluate(place);

  const a1 = save(api, id(1), "entry-o1", "a.md", 1, { type: "text/markdown", body: "# One" });
  const b1 = save(api, id(1), "entry-o2", "b.txt", 1, text("b"));
  const a2 = save(api, id(1), "entry-o3", "a.md", 2, { type: "text/markdown", body: "# Two" });
  api.artifacts.set(id(1), [versionsOf(a2, a1), versionsOf(b1)]);
  api.update(summary(1, { artifacts: 2 }));
  await until(page, `document.querySelectorAll(".artifact-row").length === 2`);
  assert.deepEqual(await state(), { ...none, count: "2", said: "2 artifacts" });
  assert.deepEqual(await page.evaluate(place), before, "the count moves nothing");
  assert.equal(
    await page.evaluate(`(() => {
      const at = ${button}.getBoundingClientRect();
      const count = document.querySelector(".artifacts-count").getBoundingClientRect();
      return count.right > at.right - count.width && count.top < at.top + count.height;
    })()`),
    true,
    "the count sits over the button's top end corner",
  );

  await page.evaluate(`${button}.focus()`);
  await press(page, "a");
  await until(page, `${LIST}.matches(":modal")`);
  assert.deepEqual(await listed(page), [
    "a.md | v2 · Assistant · text/markdown · 5 bytes",
    "b.txt | v1 · Assistant · text/plain · 1 byte",
  ]);
  assert.equal(await page.evaluate(`document.activeElement === ${SEARCH}`), true);
  await press(page, "Tab");
  assert.equal(await page.evaluate("document.activeElement.dataset.name"), "a.md");
  await press(page, "Enter");
  await settled(page);
  assert.equal(await drawn(page), "Two", "a row opens its latest version");
  assert.deepEqual(await versions(page), { options: ["2", "1"], chosen: "2", apart: [] });
});

test("Escape closes the viewer, then the list, focus going back to the row and then the button, and from the thread to the link", async (t) => {
  const { page } = await open(t, (api) =>
    hold(
      api,
      [save(api, id(1), "entry-o1", "a.txt", 1, text("a"))],
      [save(api, id(1), "entry-o2", "b.txt", 1, text("b"))],
    ),
  );
  await until(page, `document.querySelectorAll(".artifact-row").length === 2`);
  await click(page, ".artifacts-button");
  await until(page, `${LIST}.open`);
  await clickOn(page, row("b.txt"));
  await settled(page);
  await press(page, "Escape");
  await until(page, `!${VIEWER}.open`);
  assert.equal(await page.evaluate(`${LIST}.open`), true, "the list stays open");
  assert.equal(await page.evaluate("document.activeElement.dataset.name"), "b.txt");
  await press(page, "Escape");
  await until(page, `!${LIST}.open`);
  assert.equal(
    await page.evaluate(`document.activeElement.matches(".artifacts-button")`),
    true,
    "focus goes back to the button",
  );
  await follow(page, "a.txt v1");
  await settled(page);
  await press(page, "Escape");
  await until(page, `!${VIEWER}.open`);
  assert.equal(await page.evaluate(`${THREAD}.activeElement === ${link("a.txt v1")}`), true);
});

test("A does nothing while typing or in a dialog", async (t) => {
  const { page } = await open(t, (api) =>
    hold(api, [save(api, id(1), "entry-o1", "a.txt", 1, text("a"))]),
  );
  await page.evaluate(
    `document.querySelector("sl-composer").shadowRoot.querySelector("textarea").focus()`,
  );
  await press(page, "a");
  await settle();
  assert.equal(await page.evaluate(`document.querySelector("sl-composer").value`), "a");
  assert.equal(await page.evaluate(`${LIST}.open`), false, "typing");
  await follow(page, "a.txt v1");
  await settled(page);
  for (const focus of [SELECT, `${VIEWER}.querySelector(".artifact-download")`]) {
    await page.evaluate(`${focus}.focus()`);
    await press(page, "a");
    await settle();
    assert.equal(await page.evaluate(`${LIST}.open`), false, "in the viewer");
  }
  await press(page, "Escape");
  await until(page, `!${VIEWER}.open`);
  await press(page, "a");
  await until(page, `${LIST}.open`);
});

test("the count and the open list follow a save, a move to another branch, and another session; an empty list says how one is made", async (t) => {
  const { api, page } = await open(t, (api) => {
    api.sessions = [summary(1), summary(2, { artifacts: 1 })];
    api.artifacts.set(id(2), [
      versionsOf(save(api, id(2), "entry-z1", "z.txt", 1, text("Session 2's"))),
    ]);
  });
  await page.evaluate("document.activeElement.blur()");
  await press(page, "a");
  await until(page, `${LIST}.open`);
  const none = `document.querySelector(".artifacts-none")`;
  const names = `[...document.querySelectorAll(".artifact-name")].map((el) => el.textContent).join()`;
  const count = `(document.querySelector(".artifacts-count").checkVisibility() ? document.querySelector(".artifacts-count").textContent : "")`;
  const shows = (list: string, n: string) =>
    until(page, `${names} === ${JSON.stringify(list)} && ${count} === ${JSON.stringify(n)}`);
  assert.equal(
    await page.evaluate(`${none}.checkVisibility() && ${none}.textContent`),
    "No artifacts yet. Ask the agent to save a file as an artifact.",
  );
  assert.equal(await page.evaluate("document.activeElement.id"), "artifacts-title");
  assert.equal(await page.evaluate(`${SEARCH}.checkVisibility()`), false, "nothing to search");

  const a1 = save(api, id(1), "entry-o1", "a.txt", 1, text("a"));
  const b1 = save(api, id(1), "entry-o2", "b.txt", 1, text("b"));
  const c1 = save(api, id(1), "entry-o3", "c.txt", 1, text("c"));
  const append = (items: Item[]) => api.publish("lab.items.appended", id(1), { items });
  append(saving("entry-o1", a1));
  api.artifacts.set(id(1), [versionsOf(a1)]);
  api.update(summary(1, { state: "running", artifacts: 1 }));
  await shows("a.txt", "1");
  assert.equal(await page.evaluate(`${none}.checkVisibility()`), false);
  append(saving("entry-o2", b1));
  api.artifacts.set(id(1), [versionsOf(b1), versionsOf(a1)]);
  api.update(summary(1, { artifacts: 2 }));
  await shows("b.txt,a.txt", "2");

  api.threads.set(id(1), saving("entry-o3", c1));
  api.artifacts.set(id(1), [versionsOf(c1)]);
  api.update(summary(1, { artifacts: 1, last: "entry-o3" }));
  await shows("c.txt", "1");
  assert.equal(await page.evaluate(`${LIST}.open`), true);

  const slow = gate();
  api.holdArtifacts = slow.hold;
  await page.evaluate(`document.querySelector("lab-session-list").dispatchEvent(
    new CustomEvent("select", { detail: { id: "${id(2)}" } }))`);
  await until(page, `${names} === ""`);
  assert.deepEqual(
    await page.evaluate(
      `[${none}.checkVisibility(), ${LIST}.querySelector(".dialog-body").ariaBusy]`,
    ),
    [false, "true"],
    "nothing of session 1's, and no claim that there are none, while session 2's are read",
  );
  slow.release();
  await shows("z.txt", "1");
});

const filed = (api: FixtureAPI, count: number, from = 1): [Artifact][] =>
  Array.from({ length: count }, (_, i) => {
    const n = count + from - 1 - i;
    return [
      save(api, id(1), `entry-n${n}`, `note-${String(n).padStart(2, "0")}.txt`, 1, text(`${n}`)),
    ];
  });

const shown = (page: Page): Promise<string[]> =>
  page.evaluate(`[...document.querySelectorAll(".artifact-name")].map((el) => el.textContent)`);

const openList = async (page: Page, rows: number): Promise<void> => {
  await until(page, `document.querySelectorAll(".artifact-row").length === ${rows}`);
  await click(page, ".artifacts-button");
  await until(page, `${LIST}.open`);
};

const searchFor = (page: Page, query: string): Promise<void> =>
  page.evaluate(`(() => {
    ${SEARCH}.value = ${JSON.stringify(query)};
    ${SEARCH}.dispatchEvent(new InputEvent("input", { bubbles: true }));
  })()`);

const control = (selector: string) =>
  `${PAGES}.shadowRoot.querySelector(${JSON.stringify(selector)})`;
const NEXT = control('[aria-label="Next page"]');

const paging = (page: Page): Promise<unknown> =>
  page.evaluate(`(async () => {
    await ${PAGES}.updateComplete;
    if (!${PAGES}.checkVisibility()) return null;
    return {
      summary: ${control(".summary")}.textContent,
      page: ${control(".page-input")}.value,
      size: ${control("select")}.value,
    };
  })()`);

const boxes = (page: Page, ...elements: string[]): Promise<number[][]> =>
  page.evaluate(`Promise.resolve(${PAGES}.updateComplete).then(() => [${elements.join()}].map((el) => {
    const box = el.getBoundingClientRect();
    return [box.x, box.y, box.width, box.height].map(Math.round);
  }))`);

test("typing keeps the artifacts whose name or type matches, whatever the case, the last saved first, and fires none of the app's keys", async (t) => {
  const { page } = await open(t, (api) =>
    hold(
      api,
      [save(api, id(1), "entry-4", "Tabs.TXT", 1, text("a"))],
      [save(api, id(1), "entry-3", "page.html", 1, { type: "text/plain", body: "b" })],
      [save(api, id(1), "entry-2", "chart.png", 1, { type: "image/png", body: png })],
      [save(api, id(1), "entry-1", "start", 1, { type: "text/HTML; charset=utf-8", body: "c" })],
    ),
  );
  await openList(page, 4);
  const opened = `[...document.querySelectorAll("dialog:modal")].map((el) => el.id).join()`;
  await type(page, "tabs?");
  assert.equal(await page.evaluate(`${SEARCH}.value`), "tabs?", "each key is the field's");
  assert.equal(await page.evaluate(opened), "artifacts");
  assert.deepEqual(await shown(page), []);
  await searchFor(page, "");
  assert.equal((await shown(page)).length, 4);
  await type(page, "tab");
  assert.deepEqual(await shown(page), ["Tabs.TXT"]);
  await searchFor(page, " HTML ");
  assert.deepEqual(await shown(page), ["page.html", "start"]);
  await searchFor(page, "image/");
  assert.deepEqual(await shown(page), ["chart.png"]);
  await searchFor(page, "a");
  assert.deepEqual(await shown(page), ["Tabs.TXT", "page.html", "chart.png", "start"]);
});

test("a search with no match says so, naming it, and how many match is announced once, after the typing pauses", async (t) => {
  const { page } = await open(t, (api) => hold(api, ...filed(api, 12)));
  await openList(page, 12);
  await page.evaluate(`(() => {
    window.said = [];
    const status = ${LIST}.querySelector('[role="status"]');
    new MutationObserver(() => window.said.push(status.textContent)).observe(status, { childList: true });
  })()`);
  await type(page, "note");
  await until(page, "window.said.length > 0");
  for (const key of "-02") {
    await type(page, key);
    await new Promise((done) => setTimeout(done, 50));
  }
  await until(page, "window.said.length > 1");
  await type(page, "<b>");
  const none = "No artifacts match “note-02<b>”.";
  assert.equal(
    await page.evaluate(
      `document.querySelector(".artifacts-none").checkVisibility() && document.querySelector(".artifacts-none").textContent`,
    ),
    none,
  );
  await until(page, "window.said.length > 2");
  assert.deepEqual(await page.evaluate("window.said"), [
    "12 artifacts match",
    "1 artifact matches",
    none,
  ]);
});

test("twelve artifacts have no page controls; thirteen page by 12, a size chosen lasts while the page is open, and typing returns to page 1", async (t) => {
  const { api, page } = await open(t, (api) => hold(api, ...filed(api, 12)));
  await openList(page, 12);
  assert.equal(await paging(page), null);

  hold(api, ...filed(api, 13));
  api.update(summary(1, { artifacts: 13 }));
  await until(page, `${PAGES}.checkVisibility()`);
  const first = { summary: "Showing 1–12 of 13", page: "1", size: "12" };
  assert.deepEqual(await paging(page), first);
  await clickOn(page, NEXT);
  assert.deepEqual(await paging(page), { ...first, summary: "Showing 13–13 of 13", page: "2" });
  assert.deepEqual(await shown(page), ["note-01.txt"]);

  await page.evaluate(`${SEARCH}.focus()`);
  await type(page, "n");
  assert.deepEqual(await paging(page), first);
  assert.equal((await shown(page))[0], "note-13.txt");
  await type(page, "ote-1");
  assert.equal(await paging(page), null);
  await searchFor(page, "");
  assert.deepEqual(await paging(page), first);

  await page.evaluate(`(() => {
    const select = ${control("select")};
    select.value = "24";
    select.dispatchEvent(new Event("change", { bubbles: true }));
  })()`);
  const all = { summary: "Showing 1–13 of 13", page: "1", size: "24" };
  assert.deepEqual(await paging(page), all);
  await press(page, "Escape");
  await until(page, `!${LIST}.open`);
  await openList(page, 13);
  assert.deepEqual(await paging(page), all);
});

test("only the rows move: the dialog, its header, its field, and its controls stay put as they scroll, as pages turn, and as a search narrows to none", async (t) => {
  const { page } = await open(t, (api) => hold(api, ...filed(api, 50)), { height: 1200 });
  const controls = control(".pagination");
  const fixed = [LIST, `${LIST}.querySelector("header")`, SEARCH];
  for (const height of [1200, 600]) {
    await page.cdp("Emulation.setDeviceMetricsOverride", {
      width: 1280,
      height,
      deviceScaleFactor: 1,
      mobile: false,
    });
    await openList(page, 12);
    const before = await boxes(page, ...fixed, controls);
    const region = control(".page");
    await page.evaluate(`${region}.scrollTo(0, 10_000)`);
    assert.equal(await page.evaluate(`${region}.scrollTop > 0`), height === 600);
    assert.deepEqual(await boxes(page, ...fixed, controls), before, "scrolled");
    for (let n = 2; n <= 5; n += 1) {
      await clickOn(page, NEXT);
      assert.deepEqual(await boxes(page, ...fixed, controls), before, `page ${n}`);
      assert.equal(await page.evaluate(`${region}.scrollTop`), 0, "a page starts at its top");
    }
    assert.equal((await shown(page)).length, 2);
    for (const query of ["n", "note-1", "note-11", "none such", ""]) {
      await searchFor(page, query);
      assert.deepEqual(await boxes(page, ...fixed), before.slice(0, 3), `typed ${query}`);
    }
    assert.deepEqual(await boxes(page, ...fixed, controls), before, "cleared");
    await press(page, "Escape");
    await until(page, `!${LIST}.open`);
  }
});

test("a save keeps the search, the page, and the focus; a move to a shorter branch keeps the search and goes to the last page there is", async (t) => {
  const { api, page } = await open(t, (api) => hold(api, ...filed(api, 30)));
  const now = async (lists: [Artifact][]): Promise<void> => {
    hold(api, ...lists);
    api.update(summary(1, { artifacts: lists.length }));
    await until(
      page,
      `document.querySelector(".artifacts-count").textContent === "${lists.length}" &&
        ${PAGES}.total === ${lists.length}`,
    );
  };
  const focus = (): Promise<string> =>
    page.evaluate(`document.activeElement.dataset.name ?? document.activeElement.className`);
  await openList(page, 12);
  await type(page, "note");
  await clickOn(page, NEXT);
  assert.equal((await shown(page))[0], "note-18.txt");
  await page.evaluate(`${row("note-17.txt")}.focus()`);

  await now(filed(api, 31));
  assert.equal((await shown(page))[0], "note-19.txt", "page 2 still");
  assert.equal(await focus(), "note-17.txt");
  assert.equal(await page.evaluate(`${SEARCH}.value`), "note");

  const resaved = filed(api, 31);
  resaved.splice(13, 0, ...resaved.splice(14, 1));
  await now(resaved);
  assert.equal(await focus(), "note-17.txt", "a row that moves keeps the focus");

  await page.evaluate(`${row("note-08.txt")}.focus()`);
  await now(filed(api, 32));
  assert.equal(await focus(), "note-09.txt", "the row in the place of one gone to the next page");

  await page.evaluate(`${SEARCH}.focus()`);
  await now(filed(api, 14));
  assert.deepEqual(await shown(page), ["note-02.txt", "note-01.txt"]);
  assert.equal(await focus(), "artifacts-search");

  await page.evaluate(`${row("note-01.txt")}.focus()`);
  await now(filed(api, 5));
  assert.equal(await paging(page), null);
  assert.equal(await focus(), "note-01.txt", "the list leaving its pages keeps the focus");
  await now(filed(api, 13));
  assert.equal(await focus(), "note-09.txt", "the fifth row, on the page there still is");
  await page.evaluate(`${control("select")}.focus()`);
  await now(filed(api, 3));
  assert.equal(await focus(), "artifacts-search", "the controls gone, the field takes it");
  await now([]);
  assert.equal(await page.evaluate("document.activeElement.id"), "artifacts-title");
  await now(filed(api, 3));
  assert.equal(await page.evaluate(`${SEARCH}.value`), "note");
});

test("the viewer closes to the same search, page, and row; Escape in the field closes the list, and it opens again unsearched, on page 1, at its top", async (t) => {
  const { page } = await open(t, (api) => hold(api, ...filed(api, 50)), { height: 600 });
  await openList(page, 12);
  await type(page, "note");
  await clickOn(page, NEXT);
  const scrolled = `${control(".page")}.scrollTop`;
  await page.evaluate(`${row("note-28.txt")}.scrollIntoView()`);
  const at = await page.evaluate(scrolled);
  const place = async () => [await paging(page), await shown(page), await page.evaluate(scrolled)];
  const before = await place();
  assert.ok(at > 0);
  await clickOn(page, row("note-28.txt"));
  await settled(page);
  await press(page, "Escape");
  await until(page, `!${VIEWER}.open`);
  assert.deepEqual(await place(), before);
  assert.equal(await page.evaluate("document.activeElement.dataset.name"), "note-28.txt");

  await page.evaluate(`${SEARCH}.focus()`);
  await press(page, "Escape");
  await until(page, `!${LIST}.open`);
  assert.equal(await page.evaluate(`document.activeElement.matches(".artifacts-button")`), true);
  await openList(page, 12);
  assert.equal(await page.evaluate(`${SEARCH}.value`), "");
  assert.deepEqual(await paging(page), { summary: "Showing 1–12 of 50", page: "1", size: "12" });
  assert.equal(await page.evaluate(scrolled), 0);
});

const LISTED = "https://library.test/ajax/";

const scripted = (n: number): Stored => ({
  type: "text/html",
  body: `<!doctype html><script src="${LISTED}lib.js"></script><script>parent.postMessage("inline ${n}", "*")</script><p>Page ${n}`,
});

async function serveLibrary(page: Page): Promise<string[]> {
  const asked: string[] = [];
  page.on("Fetch.requestPaused", ({ requestId, request }) => {
    asked.push(request.url);
    page
      .cdp("Fetch.fulfillRequest", {
        requestId,
        responseCode: 200,
        responseHeaders: [
          { name: "content-type", value: "text/javascript" },
          { name: "access-control-allow-origin", value: "*" },
        ],
        body: Buffer.from(`parent.postMessage("library", "*")`).toString("base64"),
      })
      .catch(() => undefined);
  });
  await page.cdp("Fetch.enable", { patterns: [{ urlPattern: "https://*" }] });
  await page.evaluate(`(() => {
    window.told = [];
    addEventListener("message", ({ data }) => window.told.push(data));
  })()`);
  return asked;
}

const PAGE_FRAME = `${CONTENT}?.querySelector("iframe.page")`;
const SCRIPTS = `${CONTENT}?.querySelector(".scripts")`;

const scriptsLabel = (page: Page): Promise<string> =>
  page.evaluate(`${SCRIPTS}.querySelector('[aria-hidden="false"]').textContent.trim()`);

async function runScripts(page: Page, n: number): Promise<void> {
  await until(page, `!!${PAGE_FRAME} && !!${SCRIPTS}`);
  await page.evaluate("window.told.length = 0");
  await clickOn(page, SCRIPTS);
  await until(page, `window.told.includes("library") && window.told.includes("inline ${n}")`);
  assert.equal(await scriptsLabel(page), "Stop scripts");
  await page.evaluate(`window.running = ${PAGE_FRAME}; window.told.length = 0`);
}

test("a page's scripts, and a library from a listed site, run only once Run scripts is pressed", async (t) => {
  const { page } = await open(
    t,
    (api) => hold(api, [save(api, id(1), "entry-o1", "page.html", 1, scripted(1))]),
    { config: { ...CONFIG, libraries: [LISTED] } },
  );
  const asked = await serveLibrary(page);
  await follow(page, "page.html v1");
  await until(page, `!!${PAGE_FRAME} && !!${SCRIPTS}`);
  await settle();
  assert.deepEqual(await page.evaluate("window.told"), [], "nothing runs");
  assert.deepEqual(asked, [], "nothing is asked for");
  assert.equal(await scriptsLabel(page), "Run scripts");
  await runScripts(page, 1);
  assert.deepEqual(asked, [`${LISTED}lib.js`]);
});

test("a running page ends as another version is chosen, as the viewer closes, as the branch moves, and as another session opens", async (t) => {
  let [first, second]: Artifact[] = [];
  const { api, page } = await open(
    t,
    (api) => {
      first = save(api, id(1), "entry-o1", "page.html", 1, scripted(1));
      second = save(api, id(1), "entry-o2", "page.html", 2, scripted(2));
      api.sessions = [summary(2)];
      hold(api, [second, first]);
    },
    { config: { ...CONFIG, libraries: [LISTED] } },
  );
  await serveLibrary(page);
  const ended = async (what: string, shown: boolean) => {
    await until(page, `!window.running.isConnected && ${VIEWER}.open === ${shown}`);
    if (shown) {
      await until(page, `!!${PAGE_FRAME} && !!${SCRIPTS}`);
      await settle();
      assert.equal(await scriptsLabel(page), "Run scripts", what);
      assert.deepEqual(await page.evaluate("window.told"), [], `${what}: nothing runs again`);
    } else {
      assert.equal(await page.evaluate(`!!${PAGE_FRAME}`), false, what);
    }
  };
  await follow(page, "page.html v2");
  await runScripts(page, 2);
  await choose(page, first?.url ?? "");
  await ended("another version", true);

  await runScripts(page, 1);
  await clickOn(page, `${VIEWER}.querySelector('[aria-label="Close"]')`);
  await ended("closing", false);

  await follow(page, "page.html v2");
  await runScripts(page, 2);
  api.update(summary(1, { artifacts: 1, last: "entry-o2" }));
  await ended("a move of the branch", true);
  assert.equal((await versions(page)).chosen, "2");

  await runScripts(page, 2);
  await page.evaluate(`document.querySelector("lab-session-list").dispatchEvent(
    new CustomEvent("select", { detail: { id: "${id(2)}" } }))`);
  await ended("another session", false);
});

test("Escape in a page's frame closes nothing, Close does, and Escape does again once the focus leaves the frame", async (t) => {
  const { page } = await open(t, (api) =>
    hold(api, [
      save(api, id(1), "entry-o1", "page.html", 1, {
        type: "text/html",
        body: "<!doctype html><p>A page with no link",
      }),
    ]),
  );
  const inFrame = `document.activeElement === document.querySelector(".artifact-content") &&
    ${CONTENT}.activeElement === ${PAGE_FRAME}`;
  await follow(page, "page.html v1");
  await until(page, `!!${PAGE_FRAME}`);
  await clickOn(page, PAGE_FRAME);
  await until(page, inFrame);
  await press(page, "Escape");
  await settle();
  assert.equal(await page.evaluate(`${VIEWER}.open`), true, "Escape is the page's");
  await clickOn(page, `${VIEWER}.querySelector('[aria-label="Close"]')`);
  await until(page, `!${VIEWER}.open`);

  await follow(page, "page.html v1");
  await until(page, `!!${PAGE_FRAME}`);
  await clickOn(page, PAGE_FRAME);
  await until(page, inFrame);
  await press(page, "Tab");
  await until(page, `!(${inFrame})`);
  await press(page, "Escape");
  await until(page, `!${VIEWER}.open`);
});

for (const width of [1280, 390]) {
  test(`at ${width}px a page fills the body, and nothing moves as a version loads or its scripts start`, async (t) => {
    const [slow, opening] = [gate(), gate()];
    let first: Artifact | undefined;
    const { page } = await open(
      t,
      (api) => {
        first = save(api, id(1), "entry-o1", "page.html", 1, { ...scripted(1), hold: slow.hold });
        const second = { ...scripted(2), hold: opening.hold };
        hold(api, [save(api, id(1), "entry-o2", "page.html", 2, second), first]);
      },
      { width, height: width === 390 ? 844 : 800, config: { ...CONFIG, libraries: [LISTED] } },
    );
    await serveLibrary(page);
    const places = () =>
      page.evaluate(`[
        ${VIEWER}.querySelector(".artifact-controls"),
        ${VIEWER}.querySelector(".artifact-download"),
        ${CONTENT}.querySelector(".controls"),
        ${CONTENT}.querySelector(".frame"),
      ].map((el) => {
        const box = el.getBoundingClientRect();
        return [box.x, box.y, box.width, box.height].map(Math.round);
      })`);
    const tops = async () => ((await places()) as number[][]).map(([x, y]) => [x, y]);
    await follow(page, "page.html v2");
    await until(page, `${CONTENT}?.textContent.includes("Loading")`);
    const loading = await tops();
    opening.release();
    await until(page, `!!${PAGE_FRAME} && !!${SCRIPTS}`);
    assert.deepEqual(await tops(), loading, "as the first version arrives");
    const before = await places();
    assert.deepEqual(
      await page.evaluate(`(() => {
        const body = ${VIEWER}.querySelector(".artifact-body");
        const inner = body.getBoundingClientRect();
        const style = getComputedStyle(body);
        const frame = ${CONTENT}.querySelector(".frame").getBoundingClientRect();
        return {
          fills: Math.abs(inner.bottom - parseFloat(style.paddingBottom) - frame.bottom) < 1,
          sideways: [body, document.documentElement].some((el) => el.scrollWidth > el.clientWidth),
          scrolls: body.scrollHeight > body.clientHeight,
        };
      })()`),
      { fills: true, sideways: false, scrolls: false },
    );
    await choose(page, first?.url ?? "");
    await until(page, `${CONTENT}?.textContent.includes("Loading")`);
    assert.deepEqual(await places(), before, "while another version loads");
    slow.release();
    await until(page, `!!${PAGE_FRAME} && !!${SCRIPTS}`);
    assert.deepEqual(await places(), before, "once it has loaded");
    await runScripts(page, 1);
    assert.deepEqual(await places(), before, "once its scripts run");
  });
}

const DECK = "text/markdown; variant=slides";
const BOARD = "application/vnd.jsoncanvas+json";

const deck = (body: string, page: MadePage): Stored => ({ type: DECK, body, page });

const PREVIEWED = `!!${CONTENT}?.querySelector("iframe.page, .notice > .unpaged")`;

const viewed = (page: Page): Promise<{ chosen: string; frame: string | null; text: string }> =>
  page.evaluate(`(async () => {
    const viewer = document.querySelector(".artifact-content");
    await viewer.updateComplete;
    const root = viewer.shadowRoot;
    return {
      chosen: root.querySelector('input[name="view"]:checked')?.closest("label").textContent.trim() ?? "",
      frame: root.querySelector("iframe.page")?.srcdoc.replace(/^.*(?=<p>)/s, "") ?? null,
      text: root.querySelector(".frame")?.textContent.trim() ?? "",
    };
  })()`);

const toSource = (page: Page): Promise<void> =>
  clickOn(page, `${CONTENT}.querySelectorAll('input[name="view"]')[1]`);

test("a deck opens on the page the service makes of it, from its link, from the list, and for a version the branch lacks, with its exact text under Source and the file itself to download", async (t) => {
  let other: Artifact | undefined;
  let here: Artifact | undefined;
  const { api, page } = await open(t, (api) => {
    other = save(api, id(1), "entry-x2", "talk.slides.md", 2, deck("# Left", { html: "<p>Left" }));
    here = save(api, id(1), "entry-o1", "talk.slides.md", 1, deck("# *One*", { html: "<p>One" }));
    hold(api, [here]);
    api.threads.set(id(1), [...saving("entry-o1", here), ...saving("entry-x2", other)]);
  });
  const shows = async (version: Artifact | undefined, frame: string, source: string) => {
    await until(page, PREVIEWED);
    assert.deepEqual(await viewed(page), { chosen: "Preview", frame, text: "" });
    const download = `${VIEWER}.querySelector(".artifact-download")`;
    assert.deepEqual(
      await page.evaluate(`[${download}.getAttribute("href"), ${download}.download]`),
      [version?.url, "talk.slides.md"],
    );
    await toSource(page);
    assert.deepEqual(await viewed(page), { chosen: "Source", frame: null, text: source });
    await press(page, "Escape");
    await until(page, `!${VIEWER}.open`);
  };
  await until(page, `document.querySelectorAll(".artifact-row").length === 1`);
  await follow(page, "talk.slides.md v1");
  await shows(here, "<p>One", "# *One*");
  await click(page, ".artifacts-button");
  await until(page, `${LIST}.open`);
  await clickOn(page, row("talk.slides.md"));
  await shows(here, "<p>One", "# *One*");
  await page.evaluate(`${LIST}.close()`);
  await follow(page, "talk.slides.md v2");
  await until(page, PREVIEWED);
  assert.deepEqual((await versions(page)).apart, ["Not on this branch"]);
  await shows(other, "<p>Left", "# Left");
  const asked = api.log.filter(({ path }) => path.endsWith("/page")).map(({ path }) => path);
  assert.deepEqual(
    asked.map((path) => `/api/${path}`),
    [here?.page, here?.page, other?.page],
    "each opening asks for the page again",
  );
});

test("a page that can't be made says why under Preview, and Source still shows the file", async (t) => {
  const refused = "The board isn't valid JSON: a comma is missing.";
  const { page } = await open(t, (api) =>
    hold(api, [
      save(api, id(1), "entry-o1", "plan.canvas", 1, { type: BOARD, body: "{", page: { refused } }),
    ]),
  );
  await follow(page, "plan.canvas v1");
  await until(page, PREVIEWED);
  const { chosen, frame, text: said } = await viewed(page);
  assert.deepEqual([chosen, frame], ["Preview", null]);
  assert.equal(said.replace(/\s+/g, " "), `This artifact has no preview. ${refused}`);
  await toSource(page);
  assert.deepEqual(await viewed(page), { chosen: "Source", frame: null, text: "{" });
});

test("a deck and a board with no page show by their media types, as Markdown and JSON", async (t) => {
  const { page } = await open(t, (api) =>
    hold(
      api,
      [save(api, id(1), "entry-1", "talk.slides.md", 1, { type: DECK, body: "# Title" })],
      [save(api, id(1), "entry-2", "plan.canvas", 1, { type: BOARD, body: `{"nodes":[]}` })],
    ),
  );
  await follow(page, "talk.slides.md v1");
  await settled(page);
  assert.deepEqual(await viewed(page), { chosen: "", frame: null, text: "Title" });
  assert.equal(await page.evaluate(`!!${CONTENT}.querySelector("h1")`), true);
  await press(page, "Escape");
  await until(page, `!${VIEWER}.open`);
  await follow(page, "plan.canvas v1");
  await settled(page);
  assert.deepEqual(await viewed(page), { chosen: "", frame: null, text: `{\n  "nodes": []\n}` });
});

test("Source can be read while the page is still made, and stays chosen as it comes; another version starts on Preview, with the same text or none", async (t) => {
  const slow = gate();
  let made: Artifact[] = [];
  const { page } = await open(t, (api) => {
    made = [
      save(api, id(1), "entry-1", "a.slides.md", 1, deck("# A", { html: "<p>1", hold: slow.hold })),
      save(api, id(1), "entry-2", "a.slides.md", 2, deck("# A", { html: "<p>2" })),
      save(api, id(1), "entry-3", "a.slides.md", 3, deck("", { refused: "Empty 3." })),
      save(api, id(1), "entry-4", "a.slides.md", 4, deck("", { refused: "Empty 4." })),
    ];
    hold(api, made.toReversed() as [Artifact, ...Artifact[]]);
  });
  await until(page, `document.querySelectorAll(".artifact-row").length === 1`);
  await follow(page, "a.slides.md v1");
  await settled(page);
  assert.match((await viewed(page)).text, /^Loading/);
  await toSource(page);
  assert.equal((await viewed(page)).text, "# A");
  slow.release();
  await until(page, `document.querySelector(".artifact-content").page !== "loading"`);
  assert.equal((await viewed(page)).chosen, "Source");
  for (const [n, shown] of [
    [2, "<p>2"],
    [3, "Empty 3."],
    [4, "Empty 4."],
  ] as const) {
    await choose(page, made[n - 1]?.url ?? "");
    await until(page, PREVIEWED);
    const now = await viewed(page);
    assert.equal(now.chosen, "Preview", `version ${n}`);
    assert.ok((now.frame ?? now.text).endsWith(shown), `version ${n} shows its own page`);
    await toSource(page);
    assert.equal((await viewed(page)).chosen, "Source");
  }
});

test("a file and its page are read and aborted together: a late page fills no other view, and a file that is missing or too long shows its own note", async (t) => {
  const slow = gate();
  const missing = `chat: a stored file is missing: artifact "a.slides.md"`;
  let made: Artifact[] = [];
  const { api, page } = await open(t, (api) => {
    const late = { html: "<p>Late", hold: slow.hold };
    made = [
      save(api, id(1), "entry-1", "a.slides.md", 1, deck("# A", late)),
      save(api, id(1), "entry-2", "a.slides.md", 2, text("Plain")),
      save(api, id(1), "entry-3", "a.slides.md", 3, { ...deck("# C", late), missing }),
      save(api, id(1), "entry-4", "a.slides.md", 4, deck("x".repeat(LIMIT + 1), late)),
      save(api, id(1), "entry-5", "a.slides.md", 5, deck("# E", { html: "<p>E" })),
    ];
    hold(api, made.toReversed() as [Artifact, ...Artifact[]]);
  });
  await until(page, `document.querySelectorAll(".artifact-row").length === 1`);
  await page.evaluate(`(() => {
    const read = window.fetch;
    window.pages = [];
    window.fetch = (url, init) => {
      if (String(url).endsWith("/page")) window.pages.push(init.signal);
      return read(url, init);
    };
  })()`);
  const aborted = `window.pages.map((signal) => signal.aborted).join()`;
  await follow(page, "a.slides.md v1");
  await settled(page);
  await choose(page, made[1]?.url ?? "");
  await settled(page);
  assert.equal(await page.evaluate(aborted), "true");
  assert.deepEqual(await viewed(page), { chosen: "", frame: null, text: "Plain" });
  await choose(page, made[2]?.url ?? "");
  await settled(page);
  assert.ok((await drawn(page)).includes(missing));
  assert.equal(await page.evaluate(aborted), "true,true");
  await choose(page, made[3]?.url ?? "");
  await settled(page);
  assert.equal(await drawn(page), "Text over 500 kB isn't shown here. Download it to read it.");
  assert.equal(await page.evaluate(aborted), "true,true,true");
  await choose(page, made[4]?.url ?? "");
  await until(page, PREVIEWED);
  slow.release();
  await settle();
  assert.equal((await viewed(page)).frame, "<p>E");

  await page.evaluate(`window.frame = ${PAGE_FRAME}`);
  api.update(summary(1, { artifacts: 1, last: "entry-5" }));
  await until(page, `!window.frame.isConnected && ${PREVIEWED}`);
  assert.equal((await viewed(page)).frame, "<p>E", "a move of the branch reads the page again");
});

for (const width of [1280, 390]) {
  test(`at ${width}px nothing moves as a page or the reason there is none arrives, and neither a wide page nor a long reason scrolls the dialog sideways`, async (t) => {
    const reason = `Node "${"node-with-a-long-id-".repeat(30)}" ${"can't be drawn, ".repeat(200)}`;
    const wide = `<!doctype html><p style="width: 5000px">${"wide ".repeat(2000)}`;
    const gates = [gate(), gate()];
    const { page } = await open(
      t,
      (api) =>
        hold(
          api,
          [
            save(api, id(1), "entry-1", "wide.canvas", 1, {
              type: BOARD,
              body: "{}",
              page: { html: wide, hold: gates[0]?.hold },
            }),
          ],
          [
            save(api, id(1), "entry-2", "bad.canvas", 1, {
              type: BOARD,
              body: "{}",
              page: { refused: reason, hold: gates[1]?.hold },
            }),
          ],
        ),
      { width, height: width === 390 ? 844 : 800 },
    );
    await until(page, `document.querySelectorAll(".artifact-row").length === 2`);
    const places = () =>
      page.evaluate(`[
        ${VIEWER},
        ${VIEWER}.querySelector(".artifact-controls"),
        ${CONTENT}.querySelector(".controls"),
        ${CONTENT}.querySelector(".frame"),
      ].map((el) => {
        const box = el.getBoundingClientRect();
        return [box.x, box.y, box.width, box.height].map(Math.round);
      })`);
    for (const [index, name] of ["wide.canvas", "bad.canvas"].entries()) {
      await page.evaluate(`${row(name)}.click()`);
      await settled(page);
      assert.match((await viewed(page)).text, /^Loading/);
      const before = await places();
      gates[index]?.release();
      await until(page, PREVIEWED);
      assert.deepEqual(await places(), before, name);
      assert.deepEqual(
        await page.evaluate(`[
          document.documentElement, ${VIEWER}, ${VIEWER}.querySelector(".artifact-body"),
          ...${CONTENT}.querySelectorAll(".frame, .scroll-frame"),
        ].filter((el) => el.scrollWidth > el.clientWidth).length`),
        0,
        `${name} scrolls nothing of the dialog sideways`,
      );
      await press(page, "Escape");
      await until(page, `!${VIEWER}.open`);
    }
  });
}

const longName = `${"quarterly-revenue-by-region-".repeat(8)}`.slice(0, 197) + ".md";

for (const width of [1280, 390]) {
  test(`at ${width}px fifty artifacts and a 200-character name scroll inside the list, and the viewer's header and controls stay put as its content scrolls, its long lines wrapped, nothing sideways`, async (t) => {
    assert.equal(longName.length, 200);
    const lines = Array.from({ length: 200 }, () => "a long source line ".repeat(30)).join("\n");
    const { page } = await open(
      t,
      (api) => {
        const twenty = Array.from({ length: 20 }, (_, i) =>
          save(api, id(1), `entry-v${i}`, longName, 20 - i, text(lines)),
        ) as [Artifact, ...Artifact[]];
        const rest = Array.from({ length: 49 }, (_, i): [Artifact] => [
          save(api, id(1), `entry-o${i}`, `notes-${i}.txt`, 1, {
            type: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
            body: "x",
          }),
        ]);
        hold(api, twenty, ...rest);
      },
      { width, height: width === 390 ? 844 : 800 },
    );
    await until(page, `document.querySelectorAll(".artifact-row").length === 12`);
    await click(page, ".artifacts-button");
    await until(page, `${LIST}.open`);
    const fits = (dialog: string) => `(() => {
      const dialog = ${dialog};
      const box = dialog.getBoundingClientRect();
      const body = dialog.querySelector(".dialog-body");
      const page = ${PAGES}.shadowRoot.querySelector(".page");
      return {
        inView: box.top >= 0 && box.bottom <= innerHeight && box.left >= 0 && box.right <= innerWidth,
        capped: box.width <= 56 * 16,
        sideways: [dialog, body, page, document.documentElement].some((el) => el.scrollWidth > el.clientWidth),
      };
    })()`;
    const fit = { inView: true, capped: true, sideways: false };
    assert.deepEqual(await page.evaluate(fits(LIST)), fit);
    assert.deepEqual(
      await page.evaluate(`(() => {
        const body = ${PAGES}.shadowRoot.querySelector(".page");
        const row = ${LIST}.querySelector(".artifact-row");
        const heights = new Set([...${LIST}.querySelectorAll(".artifact-row")].map((r) => Math.round(r.getBoundingClientRect().height)));
        return {
          scrolls: body.scrollHeight > body.clientHeight,
          cut: row.firstElementChild.scrollWidth > row.firstElementChild.clientWidth,
          titled: row.title.length,
          even: heights.size,
        };
      })()`),
      { scrolls: true, cut: true, titled: 200, even: 1 },
    );
    await clickOn(page, row(longName));
    await settled(page);
    await drawn(page);
    assert.deepEqual(await page.evaluate(fits(VIEWER)), fit);
    assert.deepEqual(
      await page.evaluate(`(() => {
        const at = () => [".dialog-header", ".artifact-controls"].map((s) => ${VIEWER}.querySelector(s).getBoundingClientRect().top);
        const region = ${CONTENT}.querySelector(".scroll-frame");
        const before = at();
        region.scrollTo(200, 1000);
        const title = document.querySelector("#artifact-title");
        return {
          scrolled: [region.scrollLeft, region.scrollTop],
          still: JSON.stringify(at()) === JSON.stringify(before),
          dialog: [${VIEWER}.scrollTop, ${VIEWER}.querySelector(".dialog-body").scrollTop],
          whole: title.scrollWidth <= title.clientWidth,
          versions: ${SELECT}.options.length,
        };
      })()`),
      { scrolled: [0, 1000], still: true, dialog: [0, 0], whole: true, versions: 20 },
    );
  });
}
