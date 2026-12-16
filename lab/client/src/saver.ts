// Who saved a version of an artifact, as the viewer and the artifacts list label it.

import type { Saver } from "./services/api.ts";

/** The label of a version `saver` saved. */
export const saverText = (saver: Saver): string => (saver === "user" ? "User" : "Assistant");
