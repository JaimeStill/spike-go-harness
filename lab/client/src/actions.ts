// The two versions of the app's actions, built for the architect to compare: Words, the default,
// draws each action as its text, and Glyphs, while the page's URL has ?actions=glyphs, draws each
// as its web-icons glyph alone, named by its accessible name, with no hint. The router keeps the
// parameter as the view sets its others, so it survives switching sessions and opening a fork.

/** The query parameter that picks the actions' version. */
export const ACTIONS_PARAM = "actions";

/** A version of the app's actions. */
export type ActionsVersion = "words" | "glyphs";

/** The version the page's URL picks: glyphs when its actions parameter is `glyphs`, words
 * otherwise. */
export const actionsVersion = (): ActionsVersion =>
  new URLSearchParams(location.search).get(ACTIONS_PARAM) === "glyphs" ? "glyphs" : "words";

/** `icon` in the glyphs version, undefined in words. */
export const glyph = (icon: string): string | undefined =>
  actionsVersion() === "glyphs" ? icon : undefined;
