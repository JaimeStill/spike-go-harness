// Saved artifacts for the chat view's cases: one version stored in a fixture as the lab stores it,
// its bytes served at its URL, the output item that links versions, and a branch's list of them.

import type { Artifact, ArtifactLink, Item, Versions } from "../../../src/services/api.ts";
import type { FixtureAPI, Stored } from "./api.ts";

/** Stores one version of the artifact `name` in `api`, saved in the session `session` by the output
 * at `entry`, its bytes and its type `file`'s, and returns it as the artifact list gives it. */
export function save(
  api: FixtureAPI,
  session: string,
  entry: string,
  name: string,
  version: number,
  file: Stored,
): Artifact {
  let index = 0;
  const path = () => `sessions/${session}/entries/${entry}/artifacts/${index}`;
  while (api.files.has(path())) index += 1;
  api.files.set(path(), file);
  return {
    entry,
    index,
    name,
    version,
    media_type: file.type,
    size: Buffer.byteLength(file.body),
    url: `/api/${path()}`,
    ...(file.page ? { page: `/api/${path()}/page` } : {}),
  };
}

/** The versions of one name as the artifact list gives them, from its versions, the newest first. */
export const versionsOf = (...versions: [Artifact, ...Artifact[]]): Versions => ({
  name: versions[0].name,
  versions,
});

/** The call at `entry`-call and its output at `entry`, which links `artifacts`. */
export const saving = (entry: string, ...artifacts: Artifact[]): Item[] => [
  {
    type: "function_call",
    id: `${entry}-call`,
    call_id: `call-${entry}`,
    name: "save_artifact",
    arguments: "{}",
    status: "completed",
  },
  {
    type: "function_call_output",
    id: entry,
    call_id: `call-${entry}`,
    output: "Saved.",
    artifacts: artifacts.map(({ name, version, url, page }): ArtifactLink => ({
      name,
      version,
      href: url,
      page,
    })),
  },
];
