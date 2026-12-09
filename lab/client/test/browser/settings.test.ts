// The Session settings dialog and the reader's code-lines preference, behind a fixture of the lab's
// API (support/api.ts): M opens the dialog from anywhere but the composer's field and another
// dialog, on its first control, worked by keyboard, and Escape closes it, focus back on its button;
// and at 390px a long unbroken line in an output and in arguments wraps with
// nothing scrolling sideways, until Code lines is set to scroll in Settings, when each block
// scrolls in its own box.

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import { launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { Item, Pending } from "../../src/services/api.ts";
import type { FixtureAPI } from "./support/api.ts";
import { press } from "./support/app.ts";
import { SETTINGS_BUTTON, id, openChat, summary, waitFor } from "./support/chat.ts";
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

const puts = (api: FixtureAPI) =>
  api.log.filter((r) => r.method === "PUT" && r.path.endsWith("/settings"));

const focused = (page: Page): Promise<string> =>
  page.evaluate(
    `document.activeElement === document.querySelector("${SETTINGS_BUTTON}") ? "button" : document.activeElement?.id || document.activeElement?.localName || ""`,
  );

const isOpen = (page: Page): Promise<boolean> =>
  page.evaluate(`document.querySelector("#session-settings").open`);

const field = `document.querySelector("sl-composer").shadowRoot.querySelector("textarea")`;

test("M opens Session settings on its first control, worked by keyboard; Escape closes it, focus back on the button", async (t) => {
  const fixture = await open(
    t,
    (api) => {
      api.sessions = [summary(1)];
    },
    { path: `?session=${id(1)}`, width: 390, height: 844 },
  );
  const { api, page } = fixture;
  await waitFor(() => api.streams > 0, "the event stream");
  await until(page, `document.querySelector("#setting-model").options.length === 2`);
  assert.equal(
    await page.evaluate(
      `document.querySelector("${SETTINGS_BUTTON}").getAttribute("aria-keyshortcuts")`,
    ),
    "M",
    "the button declares its key",
  );
  assert.equal(
    await page.evaluate(`document.querySelector("${SETTINGS_BUTTON} kbd").textContent`),
    "M",
    "the button shows its key",
  );
  await page.evaluate(`document.body.focus()`);
  await press(page, "m");
  await until(page, `document.querySelector("#session-settings").matches(":modal")`);
  assert.equal(await focused(page), "setting-model", "the dialog opens on its first control");
  await press(page, "Tab");
  assert.equal(await focused(page), "setting-network");
  await press(page, "Enter");
  await until(
    page,
    `document.querySelector("#setting-network").getAttribute("aria-pressed") === "true"`,
  );
  await waitFor(() => puts(api).length === 1, "the network's PUT");
  await press(page, "Escape");
  await until(page, `!document.querySelector("#session-settings").open`);
  await page.evaluate(`new Promise((done) => setTimeout(done, 100))`);
  assert.equal(await focused(page), "button", "focus returns to the button");
});

test("M types into the composer's field, and does nothing while another dialog is open", async (t) => {
  const { page } = await open(t, () => {});
  await until(page, `document.querySelector("#setting-model").options.length === 2`);
  await page.evaluate(`${field}.focus()`);
  await press(page, "m");
  await until(page, `${field}.value === "m"`);
  assert.equal(await isOpen(page), false, "typing M in the field opens nothing");

  await page.evaluate(`document.querySelector('[commandfor="help"]').click()`);
  await until(page, `document.querySelector("#help").matches(":modal")`);
  await press(page, "m");
  await new Promise((done) => setTimeout(done, 300));
  assert.equal(await isOpen(page), false, "M does nothing over Help");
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
