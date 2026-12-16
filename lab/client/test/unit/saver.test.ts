// Who saved an output's artifacts, told from its outcome as the lab gives it: a person's save says
// User, cleared or not, and any other outcome, or none, is the model's.

import assert from "node:assert/strict";
import { test } from "node:test";

import { saverOf } from "../../src/saver.ts";

test("an outcome of User is a person's save, cleared or not, and any other the model's", () => {
  for (const outcome of ["User", "User · cleared"]) assert.equal(saverOf(outcome), "user");
  for (const outcome of ["Ran", "Ran · cleared", "Cleared", "", undefined]) {
    assert.equal(saverOf(outcome), "assistant");
  }
});
