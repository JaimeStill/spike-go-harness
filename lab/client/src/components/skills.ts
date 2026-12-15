// Settings' Skills section: a read-only list of the skills, whoever may run them, in the order the
// API gives them, each its full name, then People only, Model only, or, with both marks, Offered to
// nobody, at the line's end, over its description and a note for each fault it is listed with; then,
// only when there are any, under Not available, the faults of skills that aren't listed and of
// whole sources, each its name over the reason. It shows the skills' service's list
// (services/skills.ts), read again each time the dialog that holds it opens, the last one staying
// meanwhile. It reads No skills. when there are none, Reading the skills… until the first read
// ends, and, when a read fails, why, above what it last had. Every text wraps. It renders into
// light DOM, so the page's sheet styles it.

import type { Skill, SkillFault } from "../services/api.ts";
import type { Skills } from "../services/skills.ts";
import { skillMark } from "../skills.ts";
import { make } from "./dom.ts";

/** The tag the element defines. */
export const skillsTag = "lab-skills";

/** What the section reads while there are no skills. */
export const NO_SKILLS = "No skills.";

/** What the section reads until the first read ends. */
export const READING = "Reading the skills…";

const texted = <K extends keyof HTMLElementTagNameMap>(tag: K, className: string, text: string) => {
  const made = make(tag, className);
  made.textContent = text;
  return made;
};

class SkillsSection extends HTMLElement {
  readonly #note = make("p", "skills-note");
  readonly #list = make("ul", "skills-list list-bare");
  readonly #faultsTitle = texted("h4", "skills-title", "Not available");
  readonly #faults = make("ul", "skills-list skills-faults list-bare");
  #service: Skills | undefined;

  connectedCallback(): void {
    const title = texted("h3", "skills-title", "Skills");
    title.id = "skills-title";
    this.#faultsTitle.id = "skills-faults-title";
    this.#list.setAttribute("aria-labelledby", title.id);
    this.#faults.setAttribute("aria-labelledby", this.#faultsTitle.id);
    this.replaceChildren(title, this.#note, this.#list, this.#faultsTitle, this.#faults);
    this.closest("dialog")?.addEventListener("toggle", (event) => {
      if ((event as ToggleEvent).newState === "open") void this.#service?.read();
    });
    this.#render();
  }

  /** The skills' service the section shows. */
  set service(service: Skills) {
    this.#service = service;
    service.addEventListener("change", () => this.#render());
    this.#render();
  }

  #render(): void {
    const { list, problem = "" } = this.#service ?? {};
    const { skills = [], faults = [] } = list ?? {};
    this.#note.textContent =
      (problem && `The skills can't be read: ${problem}`) ||
      (list ? (skills.length ? "" : NO_SKILLS) : READING);
    const listed = new Set(skills.map(({ name }) => name));
    const away = faults.filter((fault) => !listed.has(faultName(fault)));
    this.#list.replaceChildren(
      ...skills.map((skill) =>
        skillRow(
          skill,
          faults.filter((fault) => faultName(fault) === skill.name),
        ),
      ),
    );
    this.#list.hidden = skills.length === 0;
    this.#faults.replaceChildren(...away.map(faultRow));
    this.#faultsTitle.hidden = this.#faults.hidden = away.length === 0;
  }
}

function row(name: string, mark: string, text: string): HTMLLIElement {
  const head = make("span", "head-row");
  head.append(texted("span", "head-name skills-name", name));
  if (mark) head.append(texted("span", "head-end text-nowrap text-quiet-s", mark));
  const made = make("li", "skills-row");
  made.append(head, texted("span", "text-quiet-s", text));
  return made;
}

const faultName = ({ source, skill }: SkillFault): string =>
  skill ? `${source}:${skill}` : source;

const skillRow = (skill: Skill, faults: readonly SkillFault[]): HTMLLIElement => {
  const made = row(skill.name, skillMark(skill), skill.description);
  made.append(...faults.map(({ reason }) => texted("span", "skills-fault", `Note: ${reason}`)));
  return made;
};

const faultRow = (fault: SkillFault) => row(faultName(fault), "", fault.reason);

customElements.define(skillsTag, SkillsSection);

declare global {
  interface HTMLElementTagNameMap {
    [skillsTag]: SkillsSection;
  }
}
