// A skill as the page names it. A skill's full name is its source's and its own, such as
// harness-lab:artifact-page, which a message is sent with, Settings lists, and a draft made of
// several messages spells out. The composer's list shows its own name with its source at the row's
// end, and its chip, the strip of waiting messages, and a message's label in the thread show
// /artifact-page, its own name alone, since the thread's folded load says the rest. It also phrases
// why a message whose skill couldn't be loaded came back.

import type { Command } from "@standards-lab/web-components/composer.js";

import type { Queued, Skill } from "./services/api.ts";

/** The composer's command for the skill with the full name `name`. */
export const skillCommand = (name: string, description?: string): Command => {
  const at = name.indexOf(":");
  return {
    id: name,
    name: name.slice(at + 1),
    ...(at > 0 ? { source: name.slice(0, at) } : {}),
    ...(description === undefined ? {} : { description }),
  };
};

/** The commands for those of `skills` a person may run, in order. */
export const skillCommands = (skills: readonly Skill[]): Command[] =>
  skills
    .filter((skill) => !skill.model_only)
    .map(({ name, description }) => skillCommand(name, description));

/** What a message sent with the skill named `name` is labelled, such as "/artifact-page". */
export const skillLabel = (name: string): string => `/${skillCommand(name).name}`;

/** Who may run `skill`, as Settings marks it; empty for one the model and people both may. */
export const skillMark = ({ people_only, model_only }: Skill): string => {
  if (people_only && model_only) return "Offered to nobody";
  if (people_only) return "People only";
  return model_only ? "Model only" : "";
};

const cause = (reason: string): string =>
  reason.replace(/^(?:skill: choose "(?:[^"\\]|\\.)*": |chat: )/, "");

/** Why those of `messages` that have a reason came back, and what to do, empty when none has. */
export const returnedText = (messages: readonly Pick<Queued, "skills" | "reason">[]): string => {
  const reasons = new Set(
    messages.flatMap(({ skills: [name = ""] = [], reason }) =>
      reason ? [`${skillLabel(name)}: ${cause(reason)}`] : [],
    ),
  );
  if (reasons.size === 0) return "";
  const many = messages.filter(({ reason }) => reason).length > 1;
  return many
    ? `Messages came back, since their skills couldn't be loaded. ${[...reasons].join("; ")}. Send them again, or change or remove the skill.`
    : `The message came back, since its skill couldn't be loaded. ${[...reasons].join("; ")}. Send it again, or change or remove the skill.`;
};
