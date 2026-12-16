// Who saved a version of an artifact: as the viewer and the artifacts list label it, and as the
// outcome of the output that came with it says. It touches no DOM, so the unit tier drives it.
// See ../../chat/items.go

import type { Saver } from "./services/api.ts";

/** The label of a version `saver` saved. */
export const saverText = (saver: Saver): string => (saver === "user" ? "User" : "Assistant");

/** Who saved the artifacts of an output whose outcome is `outcome`: a person's save says User, with
 * whether it is cleared after it. */
export const saverOf = (outcome = ""): Saver => (/^User\b/.test(outcome) ? "user" : "assistant");
