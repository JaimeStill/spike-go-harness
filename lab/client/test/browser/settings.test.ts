// The answer settings and the reader's code-lines preference, behind a fixture of the lab's API
// (support/api.ts): a stub third and fourth setting, set on the chat view beside the registry's
// model and network, are sent with each message, phrased on the status line, and shown as a waiting
// call's conditions; at 390px the toolbar stays one row, the stubs in the Answer settings dialog,
// which opens on its first control, shows no hint over its rows, is worked by keyboard, closes on
// Escape, and returns focus to its button; at 1280px the four sit inline with no disclosure; and at
// 390px a long unbroken line in an output and in arguments wraps with nothing scrolling sideways,
// until Code lines is set to scroll in Settings, when each block scrolls in its own box.

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import { launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { Item, Pending, Summary } from "../../src/services/api.ts";
import type { FixtureAPI } from "./support/api.ts";
import { click, press } from "./support/app.ts";
import { id, openChat, summary, waitFor } from "./support/chat.ts";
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

const stubs = (page: Page): Promise<unknown> =>
  page.evaluate(`(() => {
    const view = document.querySelector("app-chat");
    const network = view.settings.find((s) => s.key === "network");
    view.settings = [
      ...view.settings,
      {
        ...network,
        key: "stub3",
        label: "Stub three",
        reset: "load",
        status: (v) => (v === true ? "stub three" : ""),
        condition: (v) => (v === true ? "Stub three" : undefined),
      },
      { ...network, key: "stub4", label: "Stub four", reset: "load", status: undefined, condition: undefined },
    ];
  })()`);

const posts = (api: FixtureAPI, suffix: string) =>
  api.log.filter((r) => r.method === "POST" && r.path.endsWith(suffix));

interface Toolbar {
  inline: string[];
  overflowed: string[];
  more: boolean;
  oneRow: boolean;
  sideways: number;
}

const toolbar = (page: Page): Promise<Toolbar> =>
  page.evaluate(`(() => {
    const bar = document.querySelector(".chat-toolbar");
    const ids = (root) => [...root.querySelectorAll("[data-setting]")].map((c) => c.id);
    const more = bar.querySelector(".answer-settings-more");
    const boxes = [...bar.querySelectorAll(".answer-settings-inline [data-setting], .answer-settings-more")]
      .filter((el) => el.getClientRects().length > 0)
      .map((el) => el.getBoundingClientRect());
    return {
      inline: ids(bar.querySelector(".answer-settings-inline")),
      overflowed: ids(document.querySelector(".answer-settings-dialog")),
      more: more.getClientRects().length > 0,
      oneRow: boxes.every((a) => boxes.every((b) => a.top < b.bottom && a.bottom > b.top)),
      sideways: document.documentElement.scrollWidth - document.documentElement.clientWidth,
    };
  })()`);

const focused = (page: Page): Promise<string> =>
  page.evaluate(
    `document.activeElement?.id || document.activeElement?.getAttribute("aria-label") || ""`,
  );

const hints = (page: Page): Promise<string[]> =>
  page.evaluate(
    `[...document.querySelectorAll(".glyph-hint")].filter((h) => h.matches(":popover-open")).map((h) => h.textContent)`,
  );

test("stub settings set beside the registry's are sent with the message, phrased on the status line, and shown as a call's conditions", async (t) => {
  const command = {
    entry: "entry-c1",
    tool: "run_command",
    arguments: "ls",
    network: true,
    stub3: true,
  } as Pending;
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1)];
    },
    { path: `?session=${id(1)}` },
  );
  const { api, page } = fixture;
  await waitFor(() => api.streams > 0, "the event stream");
  await until(page, `document.querySelector("#setting-model").options.length === 2`);
  await stubs(page);
  await until(page, `document.querySelector("#setting-stub4") !== null`);
  await click(page, "#setting-stub3");
  await until(
    page,
    `document.querySelector("#setting-stub3").getAttribute("aria-pressed") === "true"`,
  );
  await page.evaluate(
    `document.querySelector("sl-composer").shadowRoot.querySelector("textarea").focus()`,
  );
  await page.cdp("Input.insertText", { text: "Go" });
  await press(page, "Enter");
  await waitFor(() => posts(api, "/messages").length === 1, "the message's POST");
  assert.deepEqual(posts(api, "/messages")[0]?.body, {
    text: "Go",
    model: "agent",
    network: false,
    stub3: true,
    stub4: false,
  });

  api.update(summary(1, { state: "running", model: "agent", stub3: true } as Partial<Summary>));
  await until(
    page,
    `document.querySelector(".chat-status").textContent === "Answering on agent · stub three"`,
  );
  api.update(summary(1, { state: "waiting", waiting: 1, pending: [command] }));
  const card = `document.querySelector(".chat-decisions").shadowRoot`;
  await until(page, `${card}?.querySelectorAll("li[data-call]").length === 1`);
  assert.deepEqual(
    await page.evaluate(
      `[...${card}.querySelectorAll(".condition")].map((c) => c.textContent.trim())`,
    ),
    ["Network on", "Stub three"],
  );
});

test("at 390px the stub settings overflow into Answer settings, which keys work, Escape closes, and focus returns from; the toolbar stays one row", async (t) => {
  const { page } = await open(t, () => {}, { width: 390, height: 844 });
  await until(page, `document.querySelector("#setting-model").options.length === 2`);
  assert.deepEqual(
    await toolbar(page),
    {
      inline: ["setting-model", "setting-network"],
      overflowed: [],
      more: false,
      oneRow: true,
      sideways: 0,
    },
    "with two settings nothing overflows",
  );

  await stubs(page);
  await until(page, `document.querySelector("#setting-stub4") !== null`);
  assert.deepEqual(await toolbar(page), {
    inline: ["setting-model", "setting-network"],
    overflowed: ["setting-stub3", "setting-stub4"],
    more: true,
    oneRow: true,
    sideways: 0,
  });
  assert.equal(
    await page.evaluate(
      `document.querySelector(".answer-settings-more").getAttribute("aria-label")`,
    ),
    "Answer settings",
  );

  await page.evaluate(`document.querySelector("#setting-network").focus()`);
  await until(page, `document.querySelector("#setting-network-hint").matches(":popover-open")`);
  assert.deepEqual(await hints(page), ["Network"], "a toolbar toggle shows its label as its hint");

  await page.evaluate(`document.querySelector(".answer-settings-more").focus()`);
  await press(page, "Enter");
  await until(page, `document.querySelector(".answer-settings-dialog").matches(":modal")`);
  assert.equal(await focused(page), "setting-stub3", "the dialog opens on its first control");
  await new Promise((done) => setTimeout(done, 1000));
  assert.deepEqual(await hints(page), [], "beside its visible label, a toggle shows no hint");
  await press(page, "Enter");
  await until(
    page,
    `document.querySelector("#setting-stub3").getAttribute("aria-pressed") === "true"`,
  );
  await press(page, "Tab");
  assert.equal(await focused(page), "setting-stub4");
  await press(page, "Enter");
  await until(
    page,
    `document.querySelector("#setting-stub4").getAttribute("aria-pressed") === "true"`,
  );
  await press(page, "Escape");
  await until(page, `!document.querySelector(".answer-settings-dialog").open`);
  assert.equal(await focused(page), "Answer settings", "focus returns");
  assert.equal(
    await page.evaluate(`document.querySelector(".chat-status").textContent`),
    "",
    "Escape stopped nothing",
  );
});

test("at 390px while an answer runs, Answer settings opens on its heading, its controls disabled", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1, { state: "running", model: "agent" })];
    },
    { path: `?session=${id(1)}`, width: 390, height: 844 },
  );
  const { page } = fixture;
  await until(page, `document.querySelector("#setting-model").options.length === 2`);
  await stubs(page);
  await until(page, `document.querySelector("#setting-stub4")?.disabled === true`);
  await page.evaluate(`document.querySelector(".answer-settings-more").focus()`);
  await press(page, "Enter");
  await until(page, `document.querySelector(".answer-settings-dialog").matches(":modal")`);
  assert.equal(await focused(page), "answer-settings-title", "not on Close");
});

test("at 1280px the four settings sit inline, with no disclosure", async (t) => {
  const { page } = await open(t, () => {}, { width: 1280, height: 800 });
  await until(page, `document.querySelector("#setting-model").options.length === 2`);
  await stubs(page);
  await until(page, `document.querySelector("#setting-stub4") !== null`);
  assert.deepEqual(await toolbar(page), {
    inline: ["setting-model", "setting-network", "setting-stub3", "setting-stub4"],
    overflowed: [],
    more: false,
    oneRow: true,
    sideways: 0,
  });
});

test("at 390px a long unbroken line in an output and in arguments wraps, nothing sideways, until Code lines in Settings is set to scroll", async (t) => {
  const unbroken = "averyveryverylongunbrokentoken".repeat(6);
  const pending: Pending = {
    entry: "entry-c2",
    tool: "run_command",
    arguments: `echo ${unbroken}`,
  };
  const items: Item[] = [
    { type: "message", id: "u1", role: "user", content: [{ type: "input_text", text: "Go" }] },
    {
      type: "function_call",
      id: "c1",
      status: "completed",
      call_id: "call-1",
      name: "run_command",
      arguments: JSON.stringify({ command: `echo ${unbroken}` }),
    },
    {
      type: "function_call_output",
      id: "o1",
      status: "completed",
      call_id: "call-1",
      output: unbroken,
    },
    {
      type: "function_call",
      id: pending.entry,
      status: "completed",
      call_id: "call-2",
      name: "run_command",
      arguments: pending.arguments,
    },
  ];
  const { page } = await open(
    t,
    (api) => {
      api.sessions = [summary(1, { state: "waiting", waiting: 1, pending: [pending] })];
      api.threads.set(id(1), items);
    },
    { path: `?session=${id(1)}`, width: 390, height: 844 },
  );
  const thread = `document.querySelector("sl-chat-thread").shadowRoot`;
  const card = `document.querySelector(".chat-decisions").shadowRoot`;
  await until(page, `${card}?.querySelectorAll("li[data-call]").length === 1`);
  await page.evaluate(`${thread}.querySelectorAll("details").forEach((d) => (d.open = true))`);
  const blocks = `(() => {
    const pres = [...${thread}.querySelectorAll("pre"), ${card}.querySelector("pre.arguments")];
    return {
      blocks: pres.length,
      sideways: pres.map((p) => p.scrollWidth - p.clientWidth),
      page: document.documentElement.scrollWidth - document.documentElement.clientWidth,
    };
  })()`;
  await until(page, `${thread}.querySelectorAll("pre").length === 3`);
  const wrapped: { blocks: number; sideways: number[]; page: number } = await page.evaluate(blocks);
  assert.deepEqual(
    wrapped,
    { blocks: 4, sideways: [0, 0, 0, 0], page: 0 },
    "each block wraps by default",
  );

  await page.evaluate(`document.body.focus()`);
  await page.evaluate(`document.querySelector('[commandfor="settings"]').click()`);
  await until(page, `document.querySelector("#settings").open`);
  const row = `document.querySelector("sl-settings").shadowRoot.querySelector('[data-section="codeLines"]')`;
  await until(page, `${row} !== null`);
  assert.equal(
    await page.evaluate(`${row}.querySelector("legend").textContent.trim()`),
    "Code lines",
  );
  await page.evaluate(`${row}.querySelector('input[value="scroll"]').click()`);
  await until(page, `document.documentElement.getAttribute("data-code-lines") === "scroll"`);
  await page.evaluate(`document.querySelector("#settings").close()`);
  await until(
    page,
    `${thread}.querySelector("pre").scrollWidth > ${thread}.querySelector("pre").clientWidth`,
  );
  const scrolled: { blocks: number; sideways: number[]; page: number } =
    await page.evaluate(blocks);
  assert.ok(
    scrolled.sideways.every((s) => s > 0),
    `each block scrolls in its own box: ${scrolled.sideways.join(", ")}`,
  );
  assert.equal(scrolled.page, 0, "the page itself never scrolls sideways");
});
