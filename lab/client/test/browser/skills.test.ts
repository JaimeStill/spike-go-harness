// The skills a person runs from the page, behind a fixture of the lab's API (support/api.ts): the
// composer offers those a person may run, also while an answer runs, reading the list again each
// time it opens, the last one staying meanwhile; a chosen skill is sent with no words, and leaves
// the composer; the waiting strip names each message's skill before its text, and shows a message
// that starts an answer only when its skill is slow to load; the thread labels a message with its
// skill. The composer waits unseen, its room kept, for the first read, and shows without the skills
// once that takes long or fails, which is then tried again; with none to offer, the window's focus
// reads them again. A message that comes back brings its skill and the reason, once, after what is
// being typed, others' names leading their texts; an edit brings its message's skill, which it
// sends again unless it is removed. Settings lists every skill, who may run it, and what is wrong
// with it, then, apart, the faults of what isn't listed; and a hundred skills and thirty faults
// scroll nothing sideways at 390px and 1280px.

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import { launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { Item, Skill, SkillFault, Unsent } from "../../src/services/api.ts";
import { skill } from "./support/api.ts";
import type { FixtureAPI } from "./support/api.ts";
import { clickOn, press, type } from "./support/app.ts";
import { id, openChat, summary, waitFor } from "./support/chat.ts";
import type { Fixture, Place } from "./support/chat.ts";

let browser: Browser;

before(async () => {
  browser = await launch();
});
after(async () => {
  await browser?.close();
});

const PAGE = "harness-lab:artifact-page";

const SKILLS: Skill[] = [
  skill(PAGE, "Writes a page"),
  skill("kitchen:bread", "Bakes bread", { people_only: true }),
  skill("kitchen:stock", "Keeps stock", { model_only: true }),
  skill("kitchen:both", "Is no one's", { people_only: true, model_only: true }),
];

const user = (n: number, text: string, skills?: string[]): Item => ({
  type: "message",
  id: `entry-u${n}`,
  role: "user",
  content: [{ type: "input_text", text }],
  ...(skills ? { skills } : {}),
});

const COMPOSER = `document.querySelector("sl-composer")`;
const IN = `${COMPOSER}.shadowRoot`;
const FIELD = `${IN}.querySelector("textarea")`;
const OFFER = `${IN}.querySelector(".offer")`;
const THREAD = `document.querySelector("sl-chat-thread").shadowRoot`;
const ALERT = `document.querySelector(".chat-problem").textContent`;
const STRIP = `document.querySelector(".chat-queued")`;

interface Held {
  text: string;
  chip: string;
}

const held = (page: Page): Promise<Held> =>
  page.evaluate(`(() => ({
    text: ${FIELD}.value,
    chip: ${IN}.querySelector(".command > .name")?.textContent ?? "",
  }))()`);

const holds = (page: Page, text: string, chip: string): Promise<void> =>
  until(
    page,
    `${FIELD}.value === ${JSON.stringify(text)} &&
      (${IN}.querySelector(".command > .name")?.textContent ?? "") === ${JSON.stringify(chip)}`,
  ).catch(async () => assert.deepEqual(await held(page), { text, chip }));

const rows = (page: Page): Promise<string[]> =>
  page.evaluate(`[...${IN}.querySelectorAll(".row")].map((row) =>
    [...row.querySelectorAll(".name, .source")].map((el) => el.textContent).join(" "))`);

const posts = (api: FixtureAPI, suffix: string) =>
  api.log.filter(({ method, path }) => method === "POST" && path.endsWith(suffix));

const reads = (api: FixtureAPI) => api.log.filter(({ path }) => path === "skills").length;

const opened = async (
  t: { after(fn: () => Promise<void>): void },
  setup: (api: FixtureAPI) => void = () => {},
  place: Place = {},
): Promise<Fixture> => {
  const fixture = await openChat(
    browser,
    t,
    (api) => {
      api.skills = { skills: SKILLS, faults: [] };
      api.sessions = [summary(1)];
      api.threads.set(id(1), [user(1, "First")]);
      setup(api);
    },
    { path: `?session=${id(1)}`, ...place },
  );
  await waitFor(() => fixture.api.streams > 0, "the event stream");
  return fixture;
};

const pick = async (page: Page, name: string): Promise<void> => {
  await page.evaluate(`${FIELD}.focus()`);
  await type(page, `/${name}`);
  await until(page, `${IN}.querySelectorAll(".row").length === 1`);
  await press(page, "Enter");
  await until(page, `${IN}.querySelector(".command")`);
};

const holding = (): { hold: Promise<void>; release: () => void } => {
  let release = () => {};
  const hold = new Promise<void>((resolve) => (release = resolve));
  return { hold, release };
};

test("/ offers the skills a person may run, each its name and its source, and the one picked is sent with no words, its chip then gone", async (t) => {
  const { api, page } = await opened(t);
  await page.evaluate(`${FIELD}.focus()`);
  await type(page, "/");
  await until(page, `${IN}.querySelector(".row")`);
  assert.deepEqual(await rows(page), ["artifact-page harness-lab", "bread kitchen"]);
  await type(page, "art");
  await press(page, "Enter");
  await holds(page, "", "/artifact-page");
  assert.equal(posts(api, "/messages").length, 0, "the Enter that picks sends nothing");
  await press(page, "Enter");
  await waitFor(() => posts(api, "/messages").length === 1, "the message's POST");
  assert.deepEqual(posts(api, "/messages")[0]?.body, { text: "", skills: [PAGE] });
  await holds(page, "", "");
});

test("while an answer runs a skill is picked and queued, alone or with words, and the strip names each message's skill before its text", async (t) => {
  const { api, page } = await opened(t, (api) => {
    api.sessions = [summary(1, { state: "running" })];
  });
  await until(page, `${COMPOSER}.busy`);
  await pick(page, "bread");
  await press(page, "Enter");
  await waitFor(() => posts(api, "/messages").length === 1, "the first POST");
  assert.deepEqual(posts(api, "/messages")[0]?.body, { text: "", skills: ["kitchen:bread"] });
  await holds(page, "", "");
  await press(page, "Enter");
  await pick(page, "art");
  await type(page, "Go");
  await press(page, "Enter");
  await waitFor(() => posts(api, "/messages").length === 2, "the second POST");
  assert.deepEqual(posts(api, "/messages")[1]?.body, { text: "Go", skills: [PAGE] });

  api.update(
    summary(1, {
      state: "running",
      queued: [
        { text: "", skills: ["kitchen:bread"] },
        { text: "Go", skills: [PAGE], images: 1 },
        { text: "Plain" },
      ],
    }),
  );
  await until(page, `!${STRIP}.hidden`);
  assert.deepEqual(
    await page.evaluate(`[...${STRIP}.querySelectorAll("li")].map((li) => li.textContent)`),
    ["/bread", "/artifact-page Go · 1 image", "Plain"],
  );
});

test("each opening of the list reads the skills again, the last ones staying until it ends", async (t) => {
  const { api, page } = await opened(t);
  const before = reads(api);
  const { hold, release } = holding();
  api.holdSkills = hold;
  api.skills = { skills: [...SKILLS, skill("kitchen:soup", "Makes soup")], faults: [] };
  await clickOn(page, OFFER);
  await until(page, `${IN}.querySelectorAll(".row").length === 2`);
  release();
  await until(page, `${IN}.querySelectorAll(".row").length === 3`);
  assert.equal(reads(api), before + 1);
  await press(page, "Escape");
  await clickOn(page, OFFER);
  await waitFor(() => reads(api) === before + 2, "the second opening's read");
});

const place = (page: Page): Promise<{ seen: string; offers: boolean; thread: number }> =>
  page.evaluate(`(() => ({
    seen: getComputedStyle(${COMPOSER}).visibility,
    offers: ${OFFER} !== null,
    thread: document.querySelector("sl-chat-thread").getBoundingClientRect().height,
  }))()`);

test("the composer waits unseen for the first read, the thread shown and its room kept, and shows with the skills' control", async (t) => {
  const { hold, release } = holding();
  const { page } = await opened(t, (api) => (api.holdSkills = hold), { width: 390, height: 844 });
  await until(page, `${THREAD}.textContent.includes("First")`);
  const waiting = await place(page);
  release();
  await until(page, `getComputedStyle(${COMPOSER}).visibility === "visible"`);
  assert.deepEqual([waiting.seen, waiting.offers], ["hidden", false]);
  assert.deepEqual(await place(page), { seen: "visible", offers: true, thread: waiting.thread });
});

test("a first read that takes long doesn't keep the composer, whose control comes once it ends, the field as tall", async (t) => {
  const { hold, release } = holding();
  const { page } = await opened(t, (api) => (api.holdSkills = hold), { width: 390, height: 844 });
  await until(page, `getComputedStyle(${COMPOSER}).visibility === "visible"`);
  const without = await place(page);
  assert.equal(without.offers, false, "shown without the skills");
  release();
  await until(page, OFFER);
  assert.deepEqual(await place(page), { ...without, offers: true });
});

test("a first read that fails shows the composer, and is tried again until the skills come", async (t) => {
  const { api, page } = await opened(t, (api) => {
    api.refuseSkills = { status: 503, detail: "the skills can't be listed" };
  });
  assert.equal(await page.evaluate(`${OFFER} === null`), true);
  assert.equal(await page.evaluate(ALERT), "", "no alert over the composer");
  api.refuseSkills = undefined;
  await until(page, OFFER);
});

test("with no skill to offer, the window's focus reads them again, and with one it doesn't", async (t) => {
  const { api, page } = await opened(t, (api) => {
    api.skills = { skills: [], faults: [] };
  });
  assert.equal(await page.evaluate(`${OFFER} === null`), true);
  const before = reads(api);
  api.skills = { skills: SKILLS, faults: [] };
  await page.evaluate(`window.dispatchEvent(new Event("focus"))`);
  await until(page, OFFER);
  await page.evaluate(`window.dispatchEvent(new Event("focus"))`);
  await press(page, "s");
  await waitFor(() => reads(api) > before + 1, "Settings' read");
  assert.equal(reads(api), before + 2, "the focus read once, and Settings once");
});

const gone = (text: string): Unsent => ({
  text,
  skills: ["kitchen:gone"],
  reason: `skill: choose "kitchen:gone": no skill is named "kitchen:gone"`,
});

test("a message returned while the answer runs goes after what is being typed, its skill chosen and its reason in the alert, and each comes back once", async (t) => {
  const { api, page } = await opened(t, (api) => {
    api.sessions = [summary(1, { state: "running" })];
  });
  await until(page, `${COMPOSER}.busy`);
  await page.evaluate(`${FIELD}.focus()`);
  await type(page, "Typing");
  const running = summary(1, { state: "running" });
  api.leave(running, [gone("Cook")]);
  await holds(page, "Typing\n\nCook", "/gone");
  assert.equal(
    await page.evaluate(ALERT),
    `The message came back, since its skill couldn't be loaded. /gone: no skill is named "kitchen:gone". Send it again, or change or remove the skill.`,
  );

  api.leave(running, [gone("Cook"), { text: "Then", skills: [PAGE] }]);
  await holds(page, `Typing\n\nCook\n\n/${PAGE} Then`, "/gone");
  api.leave(summary(1), [gone("Cook"), { text: "Then", skills: [PAGE] }, { text: "Last" }]);
  await holds(page, `Typing\n\nCook\n\n/${PAGE} Then\n\nLast`, "/gone");
});

test("messages returned together make one draft, the first's skill its chip and each other's full name before its text; one with no words leaves the field empty", async (t) => {
  const { api, page } = await opened(t, (api) => {
    api.sessions = [summary(1), summary(2)];
    api.leave(summary(1), [{ text: "", skills: [PAGE] }]);
  });
  await holds(page, "", "/artifact-page");
  await press(page, "Escape");
  await clickOn(page, `${IN}.querySelector(".command .remove")`);
  await holds(page, "", "");
  api.leave(summary(1), []);
  await until(page, `document.querySelector(".session-row")`);
  api.leave(summary(1), [
    { text: "One", skills: ["kitchen:bread"] },
    { text: "Two", skills: [PAGE] },
    { text: "", skills: ["kitchen:bread"] },
  ]);
  await holds(page, `One\n\n/${PAGE} Two\n\n/kitchen:bread`, "/bread");
});

test("a message the service refuses gives its skill back", async (t) => {
  const { api, page } = await opened(t);
  await pick(page, "bread");
  await type(page, "Now");
  api.refuse = { status: 409, detail: "Not now." };
  await press(page, "Enter");
  await until(page, `${ALERT} === "Not now."`);
  await holds(page, "Now", "/bread");
});

const edit = (n: number) => `${THREAD}.querySelectorAll('[aria-label="Edit this message"]')[${n}]`;

test("Edit brings the message's skill as the chip, with an empty field when it had no words; Send sends it again, or none once it is removed, and Cancel gives back the draft's", async (t) => {
  const { api, page } = await opened(t, (api) => {
    api.threads.set(id(1), [user(1, `/${PAGE}`, [PAGE]), user(2, "Bake", ["kitchen:bread"])]);
  });
  await until(page, edit(1));
  await pick(page, "bread");
  await type(page, "Draft");
  await clickOn(page, edit(0));
  await holds(page, "", "/artifact-page");
  await press(page, "Escape");
  await holds(page, "Draft", "/bread");

  await clickOn(page, edit(0));
  await holds(page, "", "/artifact-page");
  await page.evaluate(`${FIELD}.focus()`);
  await press(page, "Enter");
  await waitFor(() => posts(api, "/edits").length === 1, "the first edit's POST");
  assert.deepEqual(posts(api, "/edits")[0]?.body, { entry: "entry-u1", text: "", skills: [PAGE] });
  await holds(page, "Draft", "/bread");

  await clickOn(page, edit(1));
  await holds(page, "Bake", "/bread");
  await clickOn(page, `${IN}.querySelector(".command .remove")`);
  await holds(page, "Bake", "");
  await press(page, "Enter");
  await waitFor(() => posts(api, "/edits").length === 2, "the second edit's POST");
  assert.deepEqual(posts(api, "/edits")[1]?.body, { entry: "entry-u2", text: "Bake" });
});

test("a person's message sent with a skill is labelled with its name beside User, and one without isn't", async (t) => {
  const { page } = await opened(t, (api) => {
    api.threads.set(id(1), [user(1, "Make one", [PAGE]), user(2, "Plain")]);
  });
  await until(page, `${THREAD}.querySelectorAll(".message").length === 2`);
  assert.deepEqual(
    await page.evaluate(`[...${THREAD}.querySelectorAll(".message")].map((message) =>
      [...message.querySelectorAll(".role, .label")].map((el) => el.textContent.trim()))`),
    [["User", "/artifact-page"], ["User"]],
  );
});

test("a message that starts an answer never shows in the strip when its skill loads at once, and does when it loads slowly", async (t) => {
  const { api, page } = await opened(t);
  await page.evaluate(`(() => {
    window.shown = [];
    new MutationObserver(() => ${STRIP}.hidden || window.shown.push(${STRIP}.textContent))
      .observe(${STRIP}, { attributes: true, attributeFilter: ["hidden"] });
  })()`);
  const queued = [{ text: "Go", skills: [PAGE] }];
  api.update(summary(1, { state: "running", queued }));
  await until(page, `${COMPOSER}.busy`);
  api.publish("lab.items.appended", id(1), { items: [user(2, "Go", [PAGE])] });
  api.update(summary(1, { state: "running", last: "entry-u2" }));
  await until(page, `${THREAD}.textContent.includes("Go")`);
  api.update(summary(1, { last: "entry-u2" }));
  await until(page, `!${COMPOSER}.busy`);
  assert.deepEqual(await page.evaluate(`window.shown`), [], "never shown for the fast one");

  api.update(summary(1, { state: "running", last: "entry-u2", queued }));
  await until(page, `!${STRIP}.hidden`);
});

const section = (page: Page): Promise<string[]> =>
  page.evaluate(`[...document.querySelectorAll("lab-skills > *")]
    .filter((el) => el.checkVisibility())
    .flatMap((el) => el.matches("ul")
      ? [...el.children].map((li) => [...li.querySelectorAll("span:not(:has(span))")]
          .map((part) => part.textContent).join(" | "))
      : [el.textContent])`);

const openSettings = async (page: Page): Promise<void> => {
  await page.evaluate(`document.activeElement?.blur()`);
  await press(page, "s");
  await until(page, `document.querySelector("#settings").matches(":modal")`);
};

const MISNAMED = `the skill names itself "loaf", unlike its directory, "bread", which it is known by`;
const LONG = "the description has 1030 characters, more than 1024";

test("Settings lists each skill's full name, who may run it, its description, and a note for each fault it is listed with, then, only when there are any, the faults of what isn't listed under Not available, read again as it opens, with no control", async (t) => {
  const { api, page } = await opened(t);
  const faults: SkillFault[] = [
    { source: "kitchen", skill: "bread", reason: MISNAMED },
    { source: "kitchen", skill: "bread", reason: LONG },
    { source: "kitchen", skill: "knife", reason: "the skill has no description" },
    { source: "garage", reason: "the source can't be read" },
  ];
  api.skills = { skills: SKILLS, faults };
  await openSettings(page);
  await until(page, `document.querySelectorAll("lab-skills .skills-faults li").length === 2`);
  assert.deepEqual(await section(page), [
    "Skills",
    `${PAGE} | Writes a page`,
    `kitchen:bread | People only | Bakes bread | Note: ${MISNAMED} | Note: ${LONG}`,
    "kitchen:stock | Model only | Keeps stock",
    "kitchen:both | Offered to nobody | Is no one's",
    "Not available",
    "kitchen:knife | the skill has no description",
    "garage | the source can't be read",
  ]);
  const read: { after: boolean; controls: boolean } = await page.evaluate(`(() => {
    const section = document.querySelector("lab-skills");
    return {
      after: section.previousElementSibling.matches(".settings-store-row"),
      controls: section.querySelector("button, a, input, select, [tabindex]") !== null,
    };
  })()`);
  assert.deepEqual(read, { after: true, controls: false });

  await press(page, "Escape");
  api.skills = { skills: SKILLS, faults: faults.slice(0, 1) };
  await openSettings(page);
  await until(page, `document.querySelectorAll("lab-skills .skills-faults li").length === 0`);
  assert.deepEqual(await section(page), [
    "Skills",
    `${PAGE} | Writes a page`,
    `kitchen:bread | People only | Bakes bread | Note: ${MISNAMED}`,
    "kitchen:stock | Model only | Keeps stock",
    "kitchen:both | Offered to nobody | Is no one's",
  ]);

  await press(page, "Escape");
  api.refuseSkills = { status: 503, detail: "the skills can't be listed" };
  await openSettings(page);
  await until(page, `document.querySelector(".skills-note").textContent !== ""`);
  const failed = await section(page);
  assert.deepEqual(failed.slice(0, 3), [
    "Skills",
    "The skills can't be read: the skills can't be listed",
    `${PAGE} | Writes a page`,
  ]);
});

test("Settings says the skills are being read, then that there are none, its top in its place", async (t) => {
  const { hold, release } = holding();
  const { page } = await opened(t, (api) => {
    api.skills = { skills: [], faults: [] };
    api.holdSkills = hold;
  });
  await openSettings(page);
  const top = `document.querySelector("#settings").getBoundingClientRect().top`;
  const at = await page.evaluate(top);
  assert.deepEqual(await section(page), ["Skills", "Reading the skills…"]);
  release();
  await until(page, `document.querySelector(".skills-note").textContent === "No skills."`);
  assert.equal(await page.evaluate(top), at);
});

const name = (n: number) => `${"long-name-".repeat(6)}${String(n).padStart(4, "0")}`;

for (const width of [390, 1280]) {
  test(`at ${width}px a hundred skills with the longest names and descriptions, thirty faults, and four waiting messages scroll nothing sideways`, async (t) => {
    const source = "s".repeat(64);
    const skills = Array.from({ length: 100 }, (_, n) =>
      skill(`${source}:${name(n)}`, "word ".repeat(204), { people_only: n % 2 === 0 }),
    );
    const { page } = await opened(
      t,
      (api) => {
        api.skills = {
          skills,
          faults: Array.from({ length: 30 }, (_, n) => ({
            source,
            skill: name(n + 85),
            reason:
              n < 15
                ? `the skill names itself "${"a".repeat(300)}", unlike its directory, "${name(n + 85)}", which it is known by`
                : `open /${"a".repeat(300)}: permission denied`,
          })),
        };
        api.sessions = [
          summary(1, {
            state: "running",
            queued: Array.from({ length: 4 }, (_, n) => ({
              text: n % 2 ? "" : "Go on",
              skills: [`${source}:${name(n)}`],
            })),
          }),
        ];
        api.threads.set(id(1), [user(1, "Go", [`${source}:${name(1)}`])]);
      },
      { width, height: 844 },
    );
    const sideways = (selectors: string[]): Promise<string[]> =>
      page.evaluate(`[["page", document.documentElement],
        ...${JSON.stringify(selectors)}.map((s) => [s, document.querySelector(s)])]
        .filter(([, el]) => el.scrollWidth > el.clientWidth).map(([name]) => name)`);
    await until(page, `!${STRIP}.hidden`);
    await pick(page, name(7));
    await clickOn(page, OFFER);
    await until(page, `${IN}.querySelectorAll(".row").length === 100`);
    assert.deepEqual(await sideways([".chat-queued", ".chat-work"]), []);
    const list: { sideways: boolean; scrolls: boolean; above: boolean } =
      await page.evaluate(`(() => {
        const list = ${IN}.querySelector(".commands");
        return {
          sideways: list.scrollWidth > list.clientWidth,
          scrolls: list.scrollHeight > list.clientHeight,
          above: list.getBoundingClientRect().top >= 0,
        };
      })()`);
    assert.deepEqual(list, { sideways: false, scrolls: true, above: true });
    await press(page, "Escape");
    await openSettings(page);
    await until(page, `document.querySelectorAll("lab-skills li").length === 115`);
    assert.deepEqual(await sideways(["#settings", "#settings .dialog-body"]), []);
  });
}
