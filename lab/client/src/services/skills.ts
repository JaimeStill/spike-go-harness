// The skills' service: the skills as the API last gave them, with the faults met, which the
// composer's list and Settings show, whichever session is open, and with none. It reads them as the
// page loads, trying again while that read fails, and again whenever it is asked to, as when either
// list opens, keeping the last list meanwhile, and through a read that fails. One read runs at a
// time. While it has no skill a person may run, the composer has no list to open, so it also reads
// them as the window gets focus back. It dispatches `change` when what it holds changes.
// See ../../../chat/skills.go

import type { Command } from "@standards-lab/web-components/composer.js";

import { skillCommands } from "../skills.ts";
import type { ChatAPI, SkillList } from "./api.ts";
import { DELAY, problemText, sleep } from "./calls.ts";

/** The skills' service over `api`. */
export class Skills extends EventTarget {
  readonly #api: Pick<ChatAPI, "skills">;
  #list: SkillList | undefined;
  #commands: readonly Command[] = [];
  #problem = "";
  #reading: Promise<boolean> | undefined;
  #first: Promise<unknown> | undefined;

  constructor(api: Pick<ChatAPI, "skills">) {
    super();
    this.#api = api;
  }

  /** The skills and the faults, undefined until they are read. */
  get list(): SkillList | undefined {
    return this.#list;
  }

  /** The commands for the skills a person may run; empty until they are read. */
  get commands(): readonly Command[] {
    return this.#commands;
  }

  /** The last read's refusal, empty when it had none. */
  get problem(): string {
    return this.#problem;
  }

  /** Reads the skills, or joins the read that runs. Resolves false, with the refusal as `problem`,
   * when the API refuses. */
  read(): Promise<boolean> {
    this.#reading ??= this.#read().finally(() => (this.#reading = undefined));
    return this.#reading;
  }

  /** Reads the skills, trying again until a read succeeds, and from then on as the window gets
   * focus while there are no commands. */
  async start(): Promise<void> {
    this.#first = this.read();
    while (!(await this.read())) await sleep(DELAY);
    window.addEventListener("focus", () => {
      if (!this.#commands.length) void this.read();
    });
  }

  /** Resolves once the first read ended, whether or not it succeeded, or after `wait`
   * milliseconds. */
  async ready(wait: number): Promise<void> {
    const waited = new AbortController();
    await Promise.race([this.#first, sleep(wait, waited.signal)]);
    waited.abort();
  }

  async #read(): Promise<boolean> {
    const read = await this.#api.skills();
    const problem = read.ok ? "" : problemText(read.problem);
    const list = read.ok ? read.data : this.#list;
    const same = JSON.stringify(list) === JSON.stringify(this.#list);
    if (same && problem === this.#problem) return read.ok;
    if (!same) {
      this.#list = list;
      this.#commands = skillCommands(list?.skills ?? []);
    }
    this.#problem = problem;
    this.dispatchEvent(new Event("change"));
    return read.ok;
  }
}

let current: Skills | undefined;

/** Sets the service the views and Settings read; main calls it before the router starts. */
export function useSkills(skills: Skills): void {
  current = skills;
}

/** The service main set; throws when a view mounts before useSkills was called. */
export function appSkills(): Skills {
  if (!current) throw new Error("useSkills wasn't called before a view mounted");
  return current;
}
