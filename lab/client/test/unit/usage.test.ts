// The usage slot's text: the context's share of its window, rounded and past 100% as it is, the
// session's tokens in the compact form the thread's markers have, and both in words, with the last
// answer's; none before the first reply, and no share with compaction off.

import assert from "node:assert/strict";
import { test } from "node:test";

import { compactTokens, usageText } from "../../src/usage.ts";

const usage = { context: 81_265, window: 131_072, total: 48_000, input: 12_000, output: 1_200 };

test("tokens are counted in the compact form, K written k", () => {
  assert.deepEqual([0, 950, 1_234, 48_000, 999_400, 1_200_000].map(compactTokens), [
    "0",
    "950",
    "1.2k",
    "48k",
    "999k",
    "1.2M",
  ]);
});

test("the slot says the context's share and the session's tokens, and the same in words", () => {
  assert.equal(usageText(undefined), undefined);
  assert.deepEqual(usageText(usage), {
    context: "62%",
    tokens: "48k",
    words:
      "Context about 62% of its window: 81,265 of 131,072 tokens. Session total: 48,000 tokens. Last answer: 12,000 tokens in, 1,200 out.",
  });
  assert.equal(usageText({ ...usage, context: 136_315 })?.context, "104%");
});

test("with compaction off the share goes, and the words say so", () => {
  assert.deepEqual(usageText({ ...usage, window: undefined, input: 0, output: 0 }), {
    context: "",
    tokens: "48k",
    words: "Compaction off. Context about 81,265 tokens. Session total: 48,000 tokens.",
  });
});
