// The calls a session waits on, behind a fixture of the lab's API (support/api.ts): the decisions
// card at the thread's end, a command's description over its command, marked Network on when its
// answer has the network, Always allow only where the call gives its label; Send decisions held
// until every call is chosen, then one decision on each call posted; each output's line carrying
// its outcome; Waiting on n approvals in the status line; a session waiting elsewhere counted on
// the Sessions button and said in a polite live region; a long command wrapped at 390px, nothing
// scrolling sideways; overflowing content, forty sessions, a 300-line output, and several waiting
// calls, scrolling inside the thread at 390px and 1280px, nothing sideways or on the page; and a
// reload reading the waiting calls again, the choices lost.

import assert from "node:assert/strict";
import { after, before, test } from "node:test";

import { launch, until } from "@standards-lab/web-tooling/browser.js";
import type { Browser, Page } from "@standards-lab/web-tooling/browser.js";

import type { Item, Pending, Summary } from "../../src/services/api.ts";
import { FixtureAPI } from "./support/api.ts";
import { mounted, reload } from "./support/app.ts";
import { serveBuild } from "./support/build.ts";

let browser: Browser;

before(async () => {
  browser = await launch();
});
after(async () => {
  await browser?.close();
});

const id = (n: number) => `01a25b41-0000-7000-8000-${String(n).padStart(12, "0")}`;

const summary = (n: number, fields: Partial<Summary> = {}): Summary => ({
  id: id(n),
  title: `Session ${n}`,
  state: "done",
  activity: new Date(Date.UTC(2026, 11, 9, 9, n)).toISOString(),
  waiting: 0,
  ...fields,
});

const command: Pending = {
  entry: "entry-c1",
  tool: "run_command",
  arguments: "ls -la",
  summary: "Lists the space",
  always: "Always allow ls -la",
  network: true,
};

const write: Pending = {
  entry: "entry-c2",
  tool: "fs_write",
  arguments: '{"path":"a.txt","content":"a"}',
};

const waiting = (n: number, pending: Pending[] = [command, write]): Summary =>
  summary(n, { state: "waiting", waiting: pending.length, pending });

const items = (pending: Pending[]): Item[] => [
  { type: "message", id: "entry-u1", role: "user", content: [{ type: "input_text", text: "Go" }] },
  ...pending.map((p, i): Item => ({
    type: "function_call",
    id: p.entry,
    status: "completed",
    call_id: `call-${i}`,
    name: p.tool,
    arguments: p.arguments,
  })),
];

async function open(
  t: { after(fn: () => Promise<void>): void },
  setup: (api: FixtureAPI) => void,
  options: { path?: string; width?: number; height?: number } = {},
): Promise<{ api: FixtureAPI; page: Page }> {
  const api = new FixtureAPI();
  setup(api);
  const served = await serveBuild({ api: api.handler });
  const page = await browser.open("about:blank");
  t.after(async () => {
    await page.close();
    await served.stop();
  });
  const { width = 1280, height = 800 } = options;
  await page.cdp("Emulation.setDeviceMetricsOverride", {
    width,
    height,
    deviceScaleFactor: 1,
    mobile: false,
  });
  await page.goto(`${served.origin}${served.base}${options.path ?? ""}`);
  await mounted(page, "app-chat");
  await until(
    page,
    `customElements.get("sl-chat-thread") && customElements.get("sl-call-decisions")`,
  );
  return { api, page };
}

const card = `document.querySelector(".chat-decisions").shadowRoot`;

/** Clicks the choice `option` (once, always, or deny) of the call at `entry`. */
const choose = (page: Page, entry: string, option: string): Promise<unknown> =>
  page.evaluate(`${card}.querySelector('li[data-call="${entry}"] input.${option}').click()`);

const calls = (
  page: Page,
): Promise<
  { id: string; tool: string; owner?: string; summary?: string; args: string; options: string[] }[]
> =>
  page.evaluate(`[...${card}.querySelectorAll("li[data-call]")].map((li) => ({
    id: li.dataset.call,
    tool: li.querySelector(".tool").textContent.trim(),
    owner: li.querySelector(".owner")?.textContent.trim(),
    summary: li.querySelector(".summary")?.textContent.trim(),
    args: li.querySelector(".arguments")?.textContent ?? "",
    options: [...li.querySelectorAll(".option")].map((o) => o.textContent.trim()),
  }))`);

test("a waiting session's calls show at the thread's end: a command's description over its command, marked when it has the network; Always allow only with its label", async (t) => {
  const { page } = await open(
    t,
    (api) => {
      api.sessions = [waiting(1)];
      api.threads.set(id(1), items([command, write]));
    },
    { path: `?session=${id(1)}` },
  );
  await until(page, `${card}?.querySelectorAll("li[data-call]").length === 2`);
  const shown = await calls(page);
  assert.deepEqual(shown[0], {
    id: "entry-c1",
    tool: "run_command",
    owner: "Network on",
    summary: "Lists the space",
    args: "ls -la",
    options: ["Allow once", "Always allow ls -la", "Deny"],
  });
  assert.equal(shown[1]?.owner, undefined, "a file call has no network marker");
  assert.equal(shown[1]?.summary, undefined);
  assert.match(
    shown[1]?.args ?? "",
    /"path": "a\.txt"/,
    "a file call shows its arguments formatted",
  );
  assert.deepEqual(shown[1]?.options, ["Allow once", "Deny"], "no Always allow without a label");

  const place: { slot: string | undefined; below: boolean } = await page.evaluate(`(() => {
    const decisions = document.querySelector(".chat-decisions");
    const items = document.querySelector("sl-chat-thread").shadowRoot.querySelectorAll(".thread > li");
    return {
      slot: decisions.assignedSlot?.name,
      below: decisions.getBoundingClientRect().top >= items[items.length - 1].getBoundingClientRect().bottom,
    };
  })()`);
  assert.deepEqual(place, { slot: "after", below: true }, "the card sits after the thread's items");
  assert.equal(
    await page.evaluate(`document.querySelector(".chat-status").textContent`),
    "Waiting on 2 approvals",
  );
  assert.equal(await page.evaluate(`document.querySelector(".chat-continue").hidden`), true);
  assert.equal(await page.evaluate(`document.querySelector("sl-composer").disabled`), true);
});

test("Send decisions waits for a choice on every call, then posts one decision on each", async (t) => {
  const { api, page } = await open(
    t,
    (api) => {
      api.sessions = [waiting(1)];
      api.threads.set(id(1), items([command, write]));
    },
    { path: `?session=${id(1)}` },
  );
  await until(page, `${card}?.querySelectorAll("li[data-call]").length === 2`);
  const sendDisabled = () => page.evaluate(`${card}.querySelector("button.send").disabled`);
  assert.equal(await sendDisabled(), true);
  await choose(page, "entry-c1", "always");
  await until(page, `${card}.querySelector('li[data-call="entry-c1"] input.always').checked`);
  assert.equal(await sendDisabled(), true, "one call is still unchosen");
  await choose(page, "entry-c2", "deny");
  await until(page, `${card}.querySelector('li[data-call="entry-c2"] textarea')`);
  await page.evaluate(`(() => {
    const note = ${card}.querySelector('li[data-call="entry-c2"] textarea');
    note.value = "Not there.";
    note.dispatchEvent(new Event("input", { bubbles: true, composed: true }));
  })()`);
  await until(page, `!${card}.querySelector("button.send").disabled`);
  await page.evaluate(`${card}.querySelector("button.send").click()`);
  const deadline = Date.now() + 5000;
  while (!api.log.some((l) => l.path.endsWith("/decisions"))) {
    if (Date.now() > deadline) throw new Error("no decisions were posted");
    await new Promise((resolve) => setTimeout(resolve, 20));
  }
  const posted = api.log.find((l) => l.path.endsWith("/decisions"));
  assert.equal(posted?.method, "POST");
  assert.equal(posted?.path, `sessions/${id(1)}/decisions`);
  assert.deepEqual(posted?.body, {
    decisions: [
      { entry: "entry-c1", approve: true, always: true },
      { entry: "entry-c2", approve: false, note: "Not there." },
    ],
  });
});

test("each call's output line carries its outcome", async (t) => {
  const { page } = await open(
    t,
    (api) => {
      api.sessions = [summary(1)];
      const out = (n: number, outcome: string): Item => ({
        type: "function_call_output",
        id: `entry-o${n}`,
        call_id: `call-${n}`,
        output: "{}",
        outcome,
      });
      api.threads.set(id(1), [
        ...items([command, write, { ...write, entry: "entry-c3" }]),
        out(0, "Ran"),
        out(1, "Refused"),
        out(2, "Denied"),
      ]);
    },
    { path: `?session=${id(1)}` },
  );
  const outcomes = `[...document.querySelector("sl-chat-thread").shadowRoot.querySelectorAll(".outcome")].map((o) => o.textContent.trim())`;
  await until(page, `${outcomes}.length === 3`);
  assert.deepEqual(await page.evaluate(outcomes), ["Ran", "Refused", "Denied"]);
});

test("a session waiting elsewhere is counted on the Sessions button and said in a polite live region, with no toast", async (t) => {
  const { api, page } = await open(
    t,
    (api) => {
      api.sessions = [summary(1), summary(2)];
    },
    { path: `?session=${id(1)}` },
  );
  await until(page, `document.querySelectorAll(".session-row").length === 2`);
  const region = `document.querySelector(".chat-elsewhere")`;
  assert.equal(await page.evaluate(`${region}.textContent`), "");
  const nodes: number = await page.evaluate(`document.querySelectorAll("body *").length`);

  api.update(waiting(2));
  await until(page, `${region}.textContent === "1 other session waits on approvals"`);
  const shown: { live: boolean; room: number; status: string; count: string; hidden: boolean } =
    await page.evaluate(`(() => {
      const r = ${region}.getBoundingClientRect();
      const count = document.querySelector(".sessions-count");
      return {
        live: ${region}.closest('[role="status"]') === document.querySelector(".chat-status"),
        room: r.width * r.height,
        status: document.querySelector(".chat-status-text").textContent,
        count: count.textContent,
        hidden: count.hidden,
      };
    })()`);
  assert.deepEqual(shown, { live: true, room: 1, status: "", count: "1", hidden: false });
  assert.equal(
    await page.evaluate(`document.querySelectorAll('[role="status"]').length`),
    1,
    "the status line is the page's one polite live region",
  );
  assert.equal(
    await page.evaluate(`document.querySelectorAll("body *").length`),
    nodes,
    "no toast was added",
  );

  api.update(waiting(1, [command]));
  await until(page, `${region}.textContent === "1 other session waits on approvals"`);
  await until(page, `document.querySelector(".sessions-count").textContent === "2"`);
});

test("at 390px a long command wraps in the card and nothing scrolls sideways", async (t) => {
  const long = {
    ...command,
    arguments: `find / -name ${"averyveryverylongname".repeat(12)} -print`,
  };
  const { page } = await open(
    t,
    (api) => {
      api.sessions = [waiting(1, [long, write])];
      api.threads.set(id(1), items([long, write]));
    },
    { path: `?session=${id(1)}`, width: 390, height: 700 },
  );
  await until(page, `${card}?.querySelectorAll("li[data-call]").length === 2`);
  const widths: { sideways: number; thread: number; card: number; args: number } =
    await page.evaluate(`(() => {
      const thread = document.querySelector("sl-chat-thread");
      const args = ${card}.querySelector(".arguments");
      return {
        sideways: document.documentElement.scrollWidth - document.documentElement.clientWidth,
        thread: thread.getBoundingClientRect().right,
        card: document.querySelector(".chat-decisions").getBoundingClientRect().right,
        args: args.scrollWidth - args.clientWidth,
      };
    })()`);
  assert.equal(widths.sideways, 0, "the page doesn't scroll sideways");
  assert.ok(widths.card <= widths.thread, "the card stays inside the thread");
  assert.equal(widths.args, 0, "the command wraps");
});

test("overflowing content scrolls inside the thread at 390px and 1280px: a 300-line output, a long command wrapped, several waiting calls, and nothing sideways or on the page", async (t) => {
  const long = {
    ...command,
    arguments: `find / -name ${"averyveryverylongname".repeat(12)} -print`,
    summary: "Finds the file by a name long enough to run past the card many times over, ".repeat(
      3,
    ),
  };
  const others: Pending[] = [2, 3, 4].map((n) => ({ ...write, entry: `entry-c${n + 1}` }));
  const pending = [long, ...others];
  const output = Array.from({ length: 300 }, (_, n) => `line ${n + 1} of the output`).join("\n");
  const thread: Item[] = [
    ...items(pending),
    {
      type: "function_call_output",
      id: "entry-o1",
      status: "completed",
      call_id: "call-0",
      output,
      outcome: "Ran",
    },
  ];
  const sessions = Array.from({ length: 40 }, (_, n) =>
    n === 0 ? waiting(1, pending) : summary(n + 1),
  );
  for (const width of [390, 1280]) {
    const { page } = await open(
      t,
      (api) => {
        api.sessions = sessions;
        api.threads.set(id(1), thread);
      },
      { path: `?session=${id(1)}`, width, height: 700 },
    );
    await until(page, `${card}?.querySelectorAll("li[data-call]").length === 4`);
    const layout: Record<string, number | boolean> = await page.evaluate(`(() => {
      const root = document.documentElement;
      const shadow = document.querySelector("sl-chat-thread").shadowRoot;
      const frame = shadow.querySelector(".frame");
      const output = shadow.querySelector("details.function_call_output");
      output.open = true;
      const args = ${card}.querySelector(".arguments");
      window.scrollTo(0, 1000);
      frame.scrollTop = 0;
      const before = frame.scrollTop;
      frame.scrollTop = frame.scrollHeight;
      return {
        sideways: root.scrollWidth - root.clientWidth,
        pageScroll: window.scrollY,
        pageTall: document.body.scrollHeight - innerHeight,
        threadScrolls: frame.scrollTop > before,
        threadSideways: frame.scrollWidth - frame.clientWidth,
        outputTall: output.getBoundingClientRect().height > frame.clientHeight,
        args: args.scrollWidth - args.clientWidth,
        send: ${card}.querySelector("button.send").getBoundingClientRect().right <= frame.getBoundingClientRect().right,
      };
    })()`);
    assert.equal(layout.sideways, 0, `${width}px: nothing scrolls sideways`);
    assert.equal(layout.pageScroll, 0, `${width}px: the page doesn't scroll`);
    assert.ok(Number(layout.pageTall) <= 0, `${width}px: the page is no taller than the viewport`);
    assert.equal(layout.outputTall, true, `${width}px: the output is taller than the thread`);
    assert.equal(layout.threadScrolls, true, `${width}px: the thread scrolls to its end`);
    assert.equal(layout.threadSideways, 0, `${width}px: the thread doesn't scroll sideways`);
    assert.equal(layout.args, 0, `${width}px: the command wraps`);
    assert.equal(layout.send, true, `${width}px: Send decisions stays inside the thread`);
  }
});

test("a reload reads the waiting calls again, and the choices made are lost", async (t) => {
  const { page } = await open(
    t,
    (api) => {
      api.sessions = [waiting(1)];
      api.threads.set(id(1), items([command, write]));
    },
    { path: `?session=${id(1)}` },
  );
  await until(page, `${card}?.querySelectorAll("li[data-call]").length === 2`);
  await choose(page, "entry-c1", "once");
  await until(page, `${card}.querySelector(".count").textContent.trim() === "1 of 2 chosen"`);

  await reload(page);
  await mounted(page, "app-chat");
  await until(page, `${card}?.querySelectorAll("li[data-call]").length === 2`);
  assert.equal(
    await page.evaluate(`${card}.querySelector(".count").textContent.trim()`),
    "0 of 2 chosen",
  );
});
