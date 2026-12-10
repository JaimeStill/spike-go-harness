// The Session settings dialog's Rules section behind a fixture of the lab's API (support/api.ts):
// after the settings, under its heading Rules, it lists the open session's own rules in the API's
// order, each its text as given, then Revoke named Revoke <tool> rule; it reads No rules. with
// none, and in a new session with no id; Revoke stays enabled while the answer runs or waits, the
// Model and Network controls disabled; Revoke sends the DELETE and drops the row, a 404 reads the
// list again, and any other refusal shows as the alert; the list reads again as the dialog opens
// and on the stream's update of the open session while it is open; the dialog's header, settings,
// and Rules heading hold their places as the first read arrives after it opens, its height kept for
// No rules.; and 30 rules with long values, one an unbroken 200 characters, scroll inside the
// dialog's body at 390px and 1280px, nothing sideways.

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import { launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { Rule } from "../../src/services/api.ts";
import type { FixtureAPI } from "./support/api.ts";
import { click } from "./support/app.ts";
import {
  closeSettings,
  id,
  openChat,
  openSettings,
  SETTINGS_BUTTON,
  summary,
  waitFor,
} from "./support/chat.ts";
import type { Fixture, Place } from "./support/chat.ts";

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
): Promise<Fixture> => openChat(browser, t, setup, place);

const rule = (n: number, tool: string, values: string[]): Rule => ({
  id: `rule-${n}`,
  tool,
  effect: "allow",
  values,
  text: `${tool}: ${values.length ? values.join(", ") : "every call"}`,
});

const RULES = [
  rule(1, "run_command", ["git status"]),
  rule(2, "read_file", []),
  rule(3, "write_file", ["notes.md", "todo.md"]),
];

const reads = (api: FixtureAPI) =>
  api.log.filter((r) => r.method === "GET" && r.path.endsWith("/rules"));

const revokes = (api: FixtureAPI) =>
  api.log.filter((r) => r.method === "DELETE" && r.path.includes("/rules/"));

const settle = () => new Promise((done) => setTimeout(done, 300));

interface Section {
  heading: string;
  afterRows: boolean;
  rows: { text: string; name: string; label: string; disabled: boolean }[];
  none: string | null;
}

const section = (page: Page): Promise<Section> =>
  page.evaluate(`(() => {
    const dialog = document.querySelector("#session-settings");
    const rules = dialog.querySelector(".session-rules");
    const none = rules.querySelector(".session-rules-none");
    return {
      heading: rules.querySelector("h3").textContent,
      afterRows: dialog.querySelector(".session-settings-rows").compareDocumentPosition(rules) === Node.DOCUMENT_POSITION_FOLLOWING,
      rows: [...rules.querySelectorAll(".session-rule")].map((row) => {
        const button = row.querySelector("button");
        return {
          text: row.querySelector(".session-rule-text").textContent,
          name: button.getAttribute("aria-label"),
          label: button.textContent,
          disabled: button.disabled,
        };
      }),
      none: none.hidden ? null : none.textContent,
    };
  })()`);

const shownTexts = (page: Page, texts: string[]): Promise<unknown> =>
  until(
    page,
    `JSON.stringify([...document.querySelectorAll("#session-settings .session-rule-text")].map((t) => t.textContent)) === ${JSON.stringify(JSON.stringify(texts))}`,
  );

const opened = async (
  t: { after(fn: () => Promise<void>): void },
  fields: Parameters<typeof summary>[1] = {},
  rules: Rule[] = RULES,
  place: Place = {},
): Promise<Fixture> => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1, fields), summary(2)];
      api.rules.set(id(1), rules);
      api.rules.set(id(2), [rule(9, "fetch_url", ["example.com"])]);
    },
    { path: `?session=${id(1)}`, ...place },
  );
  await waitFor(() => fixture.api.streams > 0, "the event stream");
  return fixture;
};

test("after the settings, Rules lists the session's own rules in order, each its text then Revoke named Revoke <tool> rule", async (t) => {
  const { api, page } = await opened(t);
  assert.equal(reads(api).length, 0, "nothing is read before the dialog opens");
  await openSettings(page);
  await shownTexts(
    page,
    RULES.map((r) => r.text),
  );
  assert.deepEqual(await section(page), {
    heading: "Rules",
    afterRows: true,
    rows: [
      {
        text: "run_command: git status",
        name: "Revoke run_command rule",
        label: "Revoke",
        disabled: false,
      },
      {
        text: "read_file: every call",
        name: "Revoke read_file rule",
        label: "Revoke",
        disabled: false,
      },
      {
        text: "write_file: notes.md, todo.md",
        name: "Revoke write_file rule",
        label: "Revoke",
        disabled: false,
      },
    ],
    none: null,
  });
  assert.deepEqual(
    reads(api).map(({ path }) => path),
    [`sessions/${id(1)}/rules`],
    "the open session's rules alone are read",
  );
  assert.equal(
    await page.evaluate(
      `document.querySelectorAll("#session-settings form, #session-settings input").length`,
    ),
    0,
    "there is no form to add a rule",
  );
});

test("No rules. reads in an empty section, and in a new session with no id", async (t) => {
  const { api, page } = await opened(t, {}, []);
  await openSettings(page);
  await waitFor(() => reads(api).length === 1, "the rules' read");
  await until(page, `!document.querySelector("#session-settings .session-rules-none").hidden`);
  assert.deepEqual(await section(page), {
    heading: "Rules",
    afterRows: true,
    rows: [],
    none: "No rules.",
  });
  await closeSettings(page);

  const fresh = await open(t, (api) => {
    api.sessions = [summary(1)];
    api.rules.set(id(1), RULES);
  });
  await openSettings(fresh.page);
  await until(
    fresh.page,
    `!document.querySelector("#session-settings .session-rules-none").hidden`,
  );
  const shown = await section(fresh.page);
  assert.deepEqual([shown.rows, shown.none], [[], "No rules."]);
  await settle();
  assert.equal(reads(fresh.api).length, 0, "a new session reads no rules");
});

test("Revoke stays enabled while the answer runs and while it waits, the Model and Network controls disabled", async (t) => {
  const { api, page } = await opened(t, { state: "running" });
  const controls = `(() => ({
    model: document.querySelector("#setting-model").disabled,
    network: document.querySelector("#setting-network").disabled,
    revoke: [...document.querySelectorAll("#session-settings .session-rule-revoke")].map((b) => b.disabled),
  }))()`;
  await openSettings(page);
  await shownTexts(
    page,
    RULES.map((r) => r.text),
  );
  assert.deepEqual(await page.evaluate(controls), {
    model: true,
    network: true,
    revoke: [false, false, false],
  });
  assert.equal(
    await page.evaluate(`document.activeElement.id`),
    "session-settings-title",
    "the dialog still opens on its heading",
  );
  await closeSettings(page);

  const pending = { entry: "entry-c1", tool: "run_command", arguments: "ls" };
  api.update(summary(1, { state: "waiting", waiting: 1, pending: [pending] }));
  await until(page, `document.querySelector(".chat-status").textContent.startsWith("Waiting")`);
  await openSettings(page);
  assert.deepEqual(await page.evaluate(controls), {
    model: true,
    network: true,
    revoke: [false, false, false],
  });
  await click(page, '#session-settings .session-rule-revoke[data-rule="rule-2"]');
  await waitFor(() => revokes(api).length === 1, "the DELETE");
  assert.deepEqual(
    revokes(api).map(({ path, status }) => [path, status]),
    [[`sessions/${id(1)}/rules/rule-2`, 204]],
    "a waiting session's rule is revoked",
  );
});

test("Revoke sends the DELETE and drops the row once the API answers, focus on the row in its place", async (t) => {
  const { api, page } = await opened(t);
  await openSettings(page);
  await shownTexts(
    page,
    RULES.map((r) => r.text),
  );
  await page.evaluate(
    `document.querySelector('#session-settings .session-rule-revoke[data-rule="rule-1"]').focus()`,
  );
  await click(page, '#session-settings .session-rule-revoke[data-rule="rule-1"]');
  await waitFor(() => revokes(api).length === 1, "the DELETE");
  assert.deepEqual(
    revokes(api).map(({ path, status }) => [path, status]),
    [[`sessions/${id(1)}/rules/rule-1`, 204]],
  );
  await shownTexts(page, [RULES[1]?.text ?? "", RULES[2]?.text ?? ""]);
  assert.equal(
    await page.evaluate(`document.activeElement.getAttribute("aria-label")`),
    "Revoke read_file rule",
    "focus moves to the row now in its place",
  );
  assert.equal(await page.evaluate(`document.querySelector("#session-settings").open`), true);
});

test("a 404 reads the list again, and any other refusal shows as the alert, the row kept", async (t) => {
  const { api, page } = await opened(t);
  await openSettings(page);
  await shownTexts(
    page,
    RULES.map((r) => r.text),
  );
  api.rules.set(id(1), [RULES[0] as Rule, RULES[2] as Rule]);
  const before = reads(api).length;
  await click(page, '#session-settings .session-rule-revoke[data-rule="rule-2"]');
  await waitFor(() => revokes(api).length === 1, "the DELETE");
  assert.equal(revokes(api)[0]?.status, 404);
  await waitFor(() => reads(api).length === before + 1, "the rules' second read");
  await shownTexts(page, [RULES[0]?.text ?? "", RULES[2]?.text ?? ""]);
  assert.equal(await page.evaluate(`document.querySelector(".chat-problem").textContent`), "");

  api.refuseRevoke = { status: 500, detail: "chat: reading the session's rules: broken" };
  await click(page, '#session-settings .session-rule-revoke[data-rule="rule-3"]');
  await waitFor(() => revokes(api).length === 2, "the second DELETE");
  await until(
    page,
    `document.querySelector(".chat-problem").textContent === "chat: reading the session's rules: broken"`,
  );
  await shownTexts(page, [RULES[0]?.text ?? "", RULES[2]?.text ?? ""]);
});

test("the list reads again as the dialog opens, and on the stream's update of the open session while it is open", async (t) => {
  const { api, page } = await opened(t, {}, [RULES[0] as Rule]);
  await openSettings(page);
  await shownTexts(page, [RULES[0]?.text ?? ""]);

  api.rules.set(id(1), [RULES[0] as Rule, RULES[1] as Rule]);
  api.update(summary(1));
  await shownTexts(page, [RULES[0]?.text ?? "", RULES[1]?.text ?? ""]);

  const before = reads(api).length;
  api.rules.set(id(2), []);
  api.update(summary(2));
  await settle();
  assert.equal(reads(api).length, before, "another session's update reads nothing");
  await closeSettings(page);

  api.rules.set(id(1), RULES);
  api.update(summary(1));
  await settle();
  assert.equal(reads(api).length, before, "nothing is read while the dialog is closed");
  await openSettings(page);
  await shownTexts(
    page,
    RULES.map((r) => r.text),
  );
  assert.equal(reads(api).length, before + 1, "opening the dialog reads the list");
});

const placed = (page: Page): Promise<{ height: number }> =>
  page.evaluate(`(() => {
    const dialog = document.querySelector("#session-settings");
    const at = (el) => {
      const box = el.getBoundingClientRect();
      return [box.left, box.top, box.width];
    };
    return {
      dialog: at(dialog),
      height: dialog.getBoundingClientRect().height,
      header: at(dialog.querySelector(".dialog-header")),
      settings: at(dialog.querySelector(".session-settings-rows")),
      rules: at(dialog.querySelector(".session-rules-title")),
    };
  })()`);

for (const [name, held, grows] of [
  ["no rules", [], false],
  ["three rules", RULES, true],
] as const) {
  for (const width of [1280, 390]) {
    test(`at ${width}px the dialog holds its place as ${name} arrive after it opens, ${grows ? "growing downward" : "its height kept"}`, async (t) => {
      const { api, page } = await opened(t, {}, [...held], { width });
      let release = () => {};
      api.holdRules = new Promise((done) => {
        release = done;
      });
      await click(page, SETTINGS_BUTTON);
      await until(page, `document.querySelector("#session-settings").matches(":modal")`);
      const before = await placed(page);
      release();
      await until(
        page,
        `document.querySelector("#session-settings .session-rule, #session-settings .session-rules-none:not([hidden])")`,
      );
      const after = await placed(page);
      assert.deepEqual({ ...after, height: 0 }, { ...before, height: 0 });
      assert.equal(after.height > before.height, grows, "the dialog grows only to hold rows");
    });
  }
}

for (const width of [1280, 390]) {
  test(`at ${width}px 30 rules with long values, one an unbroken 200 characters, scroll inside the dialog's body, nothing sideways`, async (t) => {
    const unbroken = "x".repeat(200);
    const many = Array.from({ length: 30 }, (_, n) =>
      rule(n + 1, n % 3 ? "run_command" : "write_file", [
        n === 4
          ? unbroken
          : `git log --format=%H --since=2026-01-01 -- lab/client/src/components/session-settings-${n}.ts`,
        "docs/requests.md",
      ]),
    );
    const { page } = await opened(t, {}, many, { width, height: width === 390 ? 844 : 800 });
    await openSettings(page);
    await until(page, `document.querySelectorAll("#session-settings .session-rule").length === 30`);
    assert.deepEqual(
      await page.evaluate(`(() => {
        const dialog = document.querySelector("#session-settings");
        const body = dialog.querySelector(".dialog-body");
        const box = dialog.getBoundingClientRect();
        const header = dialog.querySelector(".dialog-header").getBoundingClientRect();
        const rows = [...dialog.querySelectorAll(".session-rule")];
        const words = [...dialog.querySelectorAll(".session-rule-text > .text-break")];
        const line = parseFloat(getComputedStyle(words[0]).lineHeight);
        const unbroken = words.find((w) => w.textContent.startsWith("x".repeat(200)));
        return {
          bodyScrolls: body.scrollHeight > body.clientHeight,
          dialogInView: box.bottom <= innerHeight && header.top >= 0 && box.left >= 0 && box.right <= innerWidth,
          dialogSideways: dialog.scrollWidth > dialog.clientWidth || body.scrollWidth > body.clientWidth,
          pageSideways: document.documentElement.scrollWidth > innerWidth,
          wraps: rows.some((row) => row.querySelector(".session-rule-text").getBoundingClientRect().height > 1.5 * line),
          wordsWhole: words.every((w) => {
            const box = w.getBoundingClientRect();
            const room = w.parentElement.getBoundingClientRect().width;
            return box.height < 1.5 * line || box.width >= room - 1;
          }),
          unbrokenWraps: unbroken.getBoundingClientRect().height > 1.5 * line,
          revokeInRow: rows.every((row) => {
            const button = row.querySelector("button").getBoundingClientRect();
            return button.right <= row.getBoundingClientRect().right + 0.5;
          }),
        };
      })()`),
      {
        bodyScrolls: true,
        dialogInView: true,
        dialogSideways: false,
        pageSideways: false,
        wraps: true,
        wordsWhole: true,
        unbrokenWraps: true,
        revokeInRow: true,
      },
    );
  });
}
