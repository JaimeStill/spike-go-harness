// How the page names a skill, marks who may run it, and phrases why a message came back: the
// composer's command from a full name, the ones a person may run alone, and each distinct reason
// once, in words, without the service's own prefix.

import assert from "node:assert/strict";
import { test } from "node:test";

import {
  returnedText,
  skillCommand,
  skillCommands,
  skillLabel,
  skillMark,
} from "../../src/skills.ts";

const skill = (people_only: boolean, model_only: boolean) => ({
  name: "kitchen:bread",
  description: "Bakes bread",
  people_only,
  model_only,
});

test("a command has the full name as its id, the skill's own name, and its source", () => {
  assert.deepEqual(skillCommand("kitchen:bread"), {
    id: "kitchen:bread",
    name: "bread",
    source: "kitchen",
  });
  assert.deepEqual(skillCommand("bread"), { id: "bread", name: "bread" });
  assert.equal(skillLabel("kitchen:bread"), "/bread");
});

test("only the skills a person may run are offered, and each mark says who may", () => {
  const all = [skill(false, false), skill(true, false), skill(false, true), skill(true, true)];
  assert.equal(skillCommands(all).length, 2);
  assert.deepEqual(all.map(skillMark), ["", "People only", "Model only", "Offered to nobody"]);
});

test("a returned message's reason is given without the service's prefix, each distinct one once, and a stopped one's isn't", () => {
  assert.equal(returnedText([{ skills: ["a:b"] }, {}]), "");
  const reason = `skill: choose "a:b": the skill is unavailable now: it took longer than 1m0s`;
  const none = { skills: ["c:d"], reason: "chat: the lab has no skills" };
  assert.equal(
    returnedText([{ skills: ["a:b"], reason }, { skills: ["a:b"], reason }, none]),
    "Messages came back, since their skills couldn't be loaded. /b: the skill is unavailable now: it took longer than 1m0s; /d: the lab has no skills. Send them again, or change or remove the skill.",
  );
});
