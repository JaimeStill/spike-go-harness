// The lab's chat API, through web-app-sdk's client under the config's API base: the model aliases,
// the skills, the sessions, one session's thread, a session's messages left unsent, a session
// created, a session's settings stored, a message sent, an unfinished answer continued, a running
// answer stopped, the decisions on the calls a session waits on, a session's branches, a move to a
// branch, an edit of a person's message, a fork from a message, a session's deletion, the rules in
// force in a session's own scope, a rule's revocation, the artifacts on a session's current branch,
// and a person's edit or copy of one saved. Each call resolves to the SDK's Result, its problem on a
// refusal.
// See ../../../chat/routes.go

import { createClient } from "@standards-lab/web-app-sdk/api.js";
import type { Client, Result } from "@standards-lab/web-app-sdk/api.js";
import type { Cursor } from "@standards-lab/web-app-sdk/events.js";
import type { OutputArtifact, ThreadItem } from "@standards-lab/web-components/chat-thread.js";

import type { SettingValues } from "../session-settings.ts";

/** Where a session's answering stands. */
export type SessionState = "running" | "waiting" | "unfinished" | "done";

/** A session as the list shows it, chat.Summary. */
export interface Summary {
  id: string;
  /** The first message's first line; empty before one. */
  title: string;
  state: SessionState;
  /** When the session last changed, an RFC 3339 time. */
  activity: string;
  /** The calls that wait on a person's decisions. */
  waiting: number;
  /** The session's settings, which its next answer takes: the alias it calls as `model`, and
   * whether it has the network as `network`. */
  settings: SettingValues;
  /** The messages waiting to join the running answer, oldest first, with the one that starts it
   * while its skill loads. */
  queued?: Queued[];
  /** The messages whose skill couldn't be loaded, each from when it came back, also while the
   * answer runs on, then those not stored when the last answer was stopped or failed, each added at
   * the end; the unsent read gives them whole. */
  unsent?: Queued[];
  /** True while a broken model call is sent again. */
  retrying?: boolean;
  /** What the capability models are being asked about; absent while no handoff runs. */
  handoff?: Handoff;
  /** Why the last answer failed. */
  failure?: string;
  /** The calls that wait on a person's decisions, in order. */
  pending?: Pending[];
  /** How many branches the session has. */
  branches: number;
  /** How many artifacts the session's current branch has, by name. */
  artifacts: number;
  /** The id of the current branch's last entry; absent while the branch is empty. */
  last?: string;
  /** The tokens the session's context holds and those it used; absent before its first reply. */
  usage?: Usage;
  /** Where a forked session came from; absent for a session that isn't a fork. */
  origin?: Origin;
}

/** The tokens of a session, chat.Usage. */
export interface Usage {
  /** About how many the next model call on the current branch holds. */
  context: number;
  /** The window of the alias the session's settings name; absent when it compacts nothing. */
  window?: number;
  /** How many the session used, on every branch, whichever model replied. */
  total: number;
  /** How many input tokens the current branch's last answer used; with `output`, zero until its
   * first reply. */
  input: number;
  /** How many output tokens that answer used. */
  output: number;
}

/** Where a forked session came from, chat.Origin: its source session, and the entry it was forked
 * from. */
export interface Origin {
  session: string;
  entry: string;
}

/** A message that waits, chat.Queued, to join the running answer or left unsent: its text, empty
 * for one sent with a skill alone, and how many images and clips it has, each absent for none. */
export interface Queued {
  text: string;
  images?: number;
  clips?: number;
  /** The full names of the skills it was sent with; absent for none. */
  skills?: readonly string[];
  /** Why its skill couldn't be loaded, for one that came back for that. */
  reason?: string;
}

/** What the capability models are being asked about, chat.Handoff: how many images and clips, each
 * absent for none. */
export interface Handoff {
  images?: number;
  clips?: number;
}

/** An edit of a person's message, chat.Edit: the message's entry, the text sent in its text's
 * place, and the skills sent in its skills' place, absent for none; the message's images and clips
 * are sent again. */
export interface Edit {
  entry: string;
  text: string;
  skills?: readonly string[];
}

/** One branch of a session, chat.Branch. */
export interface Branch {
  /** The id of the branch's last entry, which a move names. */
  last: string;
  /** The id of the branch's diverging message, empty when its path holds no person message. */
  entry: string;
  /** The diverging message's text. */
  text: string;
  /** How many of the person's and the model's messages the branch's path holds. */
  messages: number;
  /** When the branch's last entry was appended, an RFC 3339 time. */
  time: string;
  /** True for the session's current branch. */
  current: boolean;
}

/** A session's branches, the most recent activity first, chat.BranchList. */
export interface BranchList {
  branches: Branch[];
}

/** A move to a branch, chat.Move: the branch's last entry. */
export interface Move {
  entry: string;
}

/** A fork from a message, chat.Fork: the entry of the message the fork's path ends at, or, for the
 * current branch's last message, at the last edit or copy a person saved after it. */
export interface Fork {
  entry: string;
}

/** A call that waits on a person's decision, chat.Pending. */
export interface Pending {
  /** The id of the call's entry, which its decision names. */
  entry: string;
  tool: string;
  /** A command call's command, or any other call's JSON arguments. */
  arguments: string;
  /** A command call's description of what it does. */
  summary?: string;
  /** What approving the call for good allows; absent when it can't be. */
  always?: string;
}

/** A decision on a waiting call, chat.Decision: a denial's note, and whether an approval is for
 * good. */
export interface Decision {
  entry: string;
  approve: boolean;
  note?: string;
  always?: boolean;
}

/** A rule in force in a session's own scope, chat.SessionRule. */
export interface Rule {
  /** The id a revocation names. */
  id: string;
  tool: string;
  /** The effect of a call the rule matches: allow, deny, or ask. */
  effect: string;
  /** The argument values the rule matches; empty when it covers every call of the tool. */
  values: string[];
  /** The rule as the page shows it, such as `run_command: git status` or `read_file: every call`. */
  text: string;
}

/** A session's rules, in the order they were added, chat.RuleList. */
export interface RuleList {
  rules: Rule[];
}

/** Who saved a version of an artifact: a person, by an edit or a copy, or the model. */
export type Saver = "user" | "assistant";

/** One version of an artifact, chat.Artifact. */
export interface Artifact {
  /** The id of the entry that holds the version, its output item's. */
  entry: string;
  /** The version's index among its output's artifacts. */
  index: number;
  name: string;
  /** The version's number among those of its name on the branch, from 1. */
  version: number;
  media_type: string;
  /** How many bytes it has. */
  size: number;
  /** Who saved it. */
  saved_by: Saver;
  /** Where its bytes are served, the href its output item links. */
  url: string;
  /** Where a page the service makes of it is served; absent when its type has none. */
  page?: string;
}

/** An output item's link to an artifact it saved, chat.ArtifactLink, its `page` as Artifact's. */
export type ArtifactLink = OutputArtifact & { page?: string };

/** An artifact of a branch, chat.Versions: its name and its versions, the newest first. */
export interface Versions {
  name: string;
  versions: Artifact[];
}

/** The artifacts on a session's current branch, the last saved first, chat.ArtifactList. */
export interface ArtifactList {
  artifacts: Versions[];
}

/** The version a person's edit or copy made, chat.Saved. */
export interface Saved {
  version: Artifact;
  /** The advice of its type's check on the file, saved all the same; absent for none. */
  note?: string;
}

/** The type of the problem a save is refused with while the session's answer isn't done, or left a
 * call with no output. */
export const SAVE_BUSY = "urn:harness-lab:problem:save-busy";

/** The type of the problem an edit is refused with when the version it names isn't the newest of its
 * name on the current branch; its `newest` is that one, an Artifact. */
export const SAVE_STALE = "urn:harness-lab:problem:save-stale";

/** The type of the problem a copy is refused with when the current branch has an artifact of its
 * name. */
export const SAVE_NAME_TAKEN = "urn:harness-lab:problem:save-name-taken";

/** The type of the problem a copy is refused with when no artifact can have its name. */
export const SAVE_NAME = "urn:harness-lab:problem:save-name";

/** A message as it is sent, chat.Message: its text, empty when it has a skill alone, its images and
 * its clips, each a base64 data URL, a clip's of a WAV in the one form the service takes
 * (clips.ts), and the full names of its skills, at most one. */
export interface Message {
  text: string;
  images?: string[];
  clips?: string[];
  skills?: readonly string[];
}

/** A message left unsent, whole, chat.Unsent, with why its skill couldn't be loaded, absent for one
 * whose answer was stopped or failed. */
export interface Unsent extends Message {
  reason?: string;
}

/** A session's messages left unsent, whole, in the order its summary has them, chat.UnsentList. */
export interface UnsentList {
  messages: Unsent[];
}

/** A skill, chat.Skill. */
export interface Skill {
  /** Its full name, its source's and its own, such as harness-lab:artifact-page. */
  name: string;
  description: string;
  /** True for one the model is never told of. */
  people_only: boolean;
  /** True for one no person may run. */
  model_only: boolean;
}

/** Why a skill, or with no `skill` a whole source, isn't available, or what is wrong with a skill
 * that is, chat.SkillFault. */
export interface SkillFault {
  source: string;
  skill?: string;
  reason: string;
}

/** The skills, whoever may run them, and the faults met, chat.SkillList. */
export interface SkillList {
  skills: Skill[];
  faults: SkillFault[];
}

/** A model alias a session's settings may name, chat.Alias: whether its model takes images and
 * audio, and whether a capability model is asked about each kind in its place. */
export interface Alias {
  name: string;
  images: boolean;
  audio: boolean;
  images_covered: boolean;
  audio_covered: boolean;
}

/** The model aliases a session's settings may name, the preferred first, chat.ModelList. */
export interface ModelList {
  models: Alias[];
}

/** A thread item as the API sends it, with the id of its entry, and, on a person's message, the
 * full names of the skills it was sent with, absent for none. */
export type Item = ThreadItem & { id: string; skills?: readonly string[] };

/** What one append changed in a session's thread, chat.Appended. */
export interface Appended {
  /** The items it stored. */
  items: Item[];
  /** The model call whose reply it commits; absent when it commits none. */
  committed?: number;
  /** The outcomes it gave to outputs stored before it, by each one's id. */
  outcomes?: Record<string, string>;
  /** The markers it put among the items before it, in order. */
  markers?: Marker[];
}

/** A compaction's item and its place, chat.Marker: the id of the item it goes just before, absent
 * for the thread's end. */
export interface Marker {
  before?: string;
  item: Item;
}

/** The sessions, newest first, and the cursor the stream resumes after. */
export interface Listing {
  sessions: Summary[];
  cursor: Cursor;
}

/** A session's items, oldest first, and the cursor the stream resumes after. */
export interface Thread {
  session: Summary;
  items: Item[];
  cursor: Cursor;
}

/** The chat API's calls. */
export interface ChatAPI {
  client: Client;
  models(signal?: AbortSignal): Promise<Result<ModelList>>;
  skills(signal?: AbortSignal): Promise<Result<SkillList>>;
  list(signal?: AbortSignal): Promise<Result<Listing>>;
  read(id: string, signal?: AbortSignal): Promise<Result<Thread>>;
  unsent(id: string, signal?: AbortSignal): Promise<Result<UnsentList>>;
  create(): Promise<Result<Summary>>;
  settings(id: string, settings: SettingValues): Promise<Result<Summary>>;
  send(id: string, message: Message): Promise<Result<Summary>>;
  resume(id: string): Promise<Result<Summary>>;
  stop(id: string): Promise<Result<Summary>>;
  decide(id: string, decisions: Decision[]): Promise<Result<Summary>>;
  branches(id: string, signal?: AbortSignal): Promise<Result<BranchList>>;
  move(id: string, move: Move): Promise<Result<Summary>>;
  edit(id: string, edit: Edit): Promise<Result<Summary>>;
  fork(id: string, fork: Fork): Promise<Result<Summary>>;
  remove(id: string): Promise<Result<undefined>>;
  rules(id: string, signal?: AbortSignal): Promise<Result<RuleList>>;
  revoke(id: string, rule: string): Promise<Result<undefined>>;
  artifacts(id: string, signal?: AbortSignal): Promise<Result<ArtifactList>>;
  /** Saves `file`, the bytes of an edit of the version `from`, as its name's next version. */
  saveEdit(id: string, from: Artifact, file: Blob): Promise<Result<Saved>>;
  /** Saves a copy of the version `from` as version 1 of a new artifact, `name`. */
  saveCopy(id: string, from: Artifact, name: string): Promise<Result<Saved>>;
}

/** The chat API under `base`. */
export function chatAPI(base: string): ChatAPI {
  const client = createClient({ base });
  const at = (id: string) => `sessions/${encodeURIComponent(id)}`;
  const versionAt = (id: string, { entry, index }: Artifact) =>
    `${at(id)}/entries/${encodeURIComponent(entry)}/artifacts/${index}`;
  return {
    client,
    models: (signal) => client.get<ModelList>("models", { signal }),
    skills: (signal) => client.get<SkillList>("skills", { signal }),
    list: (signal) => client.get<Listing>("sessions", { signal }),
    read: (id, signal) => client.get<Thread>(at(id), { signal }),
    unsent: (id, signal) => client.get<UnsentList>(`${at(id)}/unsent`, { signal }),
    create: () => client.post<Summary>("sessions"),
    settings: (id, settings) => client.put<Summary>(`${at(id)}/settings`, settings),
    send: (id, message) => client.post<Summary>(`${at(id)}/messages`, message),
    resume: (id) => client.post<Summary>(`${at(id)}/continue`),
    stop: (id) => client.post<Summary>(`${at(id)}/stop`),
    decide: (id, decisions) => client.post<Summary>(`${at(id)}/decisions`, { decisions }),
    branches: (id, signal) => client.get<BranchList>(`${at(id)}/branches`, { signal }),
    move: (id, move) => client.post<Summary>(`${at(id)}/move`, move),
    edit: (id, edit) => client.post<Summary>(`${at(id)}/edits`, edit),
    fork: (id, fork) => client.post<Summary>(`${at(id)}/forks`, fork),
    remove: (id) => client.delete<undefined>(at(id)),
    rules: (id, signal) => client.get<RuleList>(`${at(id)}/rules`, { signal }),
    revoke: (id, rule) => client.delete<undefined>(`${at(id)}/rules/${encodeURIComponent(rule)}`),
    artifacts: (id, signal) => client.get<ArtifactList>(`${at(id)}/artifacts`, { signal }),
    saveEdit: (id, from, file) => client.post<Saved>(`${versionAt(id, from)}/edits`, file),
    saveCopy: (id, from, name) => client.post<Saved>(`${versionAt(id, from)}/copies`, { name }),
  };
}
