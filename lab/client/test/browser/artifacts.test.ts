// Saved artifacts behind a fixture of the lab's API (support/api.ts): a plain press of a saved
// artifact's link opens the viewer on it, and a modified one is the browser's; the viewer shows its
// name, type, and size, its versions the newest first, and Download to the version shown, at most
// 56rem wide, its header and controls staying put as its content scrolls; text, JSON, and Markdown,
// an image, and a clip show, HTML and SVG as their source, any other type and text past the limit as
// a note with the download, and a missing file as the service's own message; a version the branch
// lacks opens from its link; a late answer never fills another view, and closing aborts the read;
// the Artifacts button carries its count over its corner, A opens the list, one row per name, the
// last saved first, and the count and the open list follow a save, a move, and another session; an
// empty list says how an artifact comes to be; Escape closes one layer at a time, focus going back
// to what opened each; and fifty artifacts and 200-character names scroll nothing sideways.

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import { launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { Artifact, Item } from "../../src/services/api.ts";
import type { FixtureAPI, Stored } from "./support/api.ts";
import { click, clickOn, press } from "./support/app.ts";
import { save, saving, versionsOf } from "./support/artifacts.ts";
import { id, openChat, summary, waitFor } from "./support/chat.ts";
import type { Fixture, Place } from "./support/chat.ts";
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
const SELECT = `document.querySelector(".artifact-version-field")`;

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

test("the viewer shows Markdown, JSON, an image, and a clip that plays, stopping as it closes, and HTML and SVG as their source", async (t) => {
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
  for (const [name, source] of [
    ["a.html", page_],
    ["a.svg", svg],
  ] as const) {
    assert.equal(await view(name), source, `${name} as its source`);
    assert.deepEqual(
      await page.evaluate(`({
        rendered: ${CONTENT}.querySelectorAll("iframe, object, embed, img, svg, h1, script").length,
        frames: window.frames.length,
        ran: window.ran === true,
      })`),
      { rendered: 0, frames: 0, ran: false },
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

test("a type the viewer can't show, and text past 500 kB, say so beside the download, unread; text at the limit shows", async (t) => {
  const { page } = await open(t, (api) =>
    hold(
      api,
      [save(api, id(1), "entry-1", "a.pdf", 1, { type: "application/pdf", body: "%PDF-1.7" })],
      [save(api, id(1), "entry-2", "a.zip", 1, { type: "application/zip", body: "PK" })],
      [save(api, id(1), "entry-3", "big.log", 1, text("x".repeat(500_001)))],
      [save(api, id(1), "entry-4", "fits.log", 1, text("y".repeat(500_000)))],
    ),
  );
  await page.evaluate(`(() => {
    window.bodies = 0;
    for (const name of ["text", "blob"]) {
      const read = Response.prototype[name];
      Response.prototype[name] = function () { window.bodies += 1; return read.call(this); };
    }
  })()`);
  const cant = "This type can't be shown here. Download it to open it.";
  for (const [name, note] of [
    ["a.pdf", cant],
    ["a.zip", cant],
    ["big.log", "Text over 500 kB isn't shown here. Download it to read it."],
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
  assert.equal((await drawn(page)).length, 500_000);
});

test("a missing file shows the service's own message, with no download, and another version still shows", async (t) => {
  const missing = `chat: a stored file is missing: that of the artifact "report.txt"`;
  let [gone, kept]: Artifact[] = [];
  const { page } = await open(t, (api) => {
    const v1 = save(api, id(1), "entry-o1", "report.txt", 1, text("Draft 1"));
    const v2 = save(api, id(1), "entry-o2", "report.txt", 2, { ...text("Draft 2"), missing });
    [kept, gone] = [v1, v2];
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
  assert.ok(gone);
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
    "a.md | v2 · text/markdown · 5 bytes",
    "b.txt | v1 · text/plain · 1 byte",
  ]);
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

const longName = `${"quarterly-revenue-by-region-".repeat(8)}`.slice(0, 197) + ".md";

for (const width of [1280, 390]) {
  test(`at ${width}px fifty artifacts and a 200-character name scroll inside the list, and the viewer's header and controls stay put as its content scrolls, nothing sideways`, async (t) => {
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
    await until(page, `document.querySelectorAll(".artifact-row").length === 50`);
    await click(page, ".artifacts-button");
    await until(page, `${LIST}.open`);
    const fits = (dialog: string) => `(() => {
      const dialog = ${dialog};
      const box = dialog.getBoundingClientRect();
      const body = dialog.querySelector(".dialog-body");
      return {
        inView: box.top >= 0 && box.bottom <= innerHeight && box.left >= 0 && box.right <= innerWidth,
        capped: box.width <= 56 * 16,
        sideways: [dialog, body, document.documentElement].some((el) => el.scrollWidth > el.clientWidth),
      };
    })()`;
    const fit = { inView: true, capped: true, sideways: false };
    assert.deepEqual(await page.evaluate(fits(LIST)), fit);
    assert.deepEqual(
      await page.evaluate(`(() => {
        const body = ${LIST}.querySelector(".dialog-body");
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
      { scrolled: [200, 1000], still: true, dialog: [0, 0], whole: true, versions: 20 },
    );
  });
}
