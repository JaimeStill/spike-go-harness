// The reader's theme on a page the service makes: the palette's 16 colors and the fonts of text,
// headings, and code, as the root element has them now, and the light or dark in force, the
// reader's choice or, with none, the system's. The page is drawn in a sealed frame, which inherits
// none of them, so they go to it as a style element. Each is read as the browser computes it on a
// probe, an element of its own: a color's custom property holds a light-dark() pair where the
// sheets are as written, and one color where the build has rewritten them, and the probe's is the
// color in force under both. A followed theme is the root's attributes, which web-foundation's
// preferences set in this tab and on another's save, and the system's light or dark.

import { ATTRIBUTES } from "@standards-lab/web-foundation/preferences.js";

const COLORS =
  "bg bg-1 bg-2 border border-2 fg fg-2 fg-3 red orange yellow green cyan blue purple magenta";
const FONTS = "font-heading font-body font-code";

const FOLLOWED = [ATTRIBUTES.scheme, ATTRIBUTES.color, ATTRIBUTES.type];

/** Gives `draw` the reader's theme as a style element's markup, for the start of a page's, now and
 * each time one of its values changes, until `signal` aborts. Its rule is in no cascade layer, so it
 * wins over a page's layers. It holds only values the browser has parsed, and no "<" that could end
 * the element; a value that is no color, or no list of fonts, is left out. */
export function followTheme(draw: (style: string) => void, signal: AbortSignal): void {
  let drawn = "";
  const follow = () => {
    const style = themeStyle();
    if (style !== drawn) draw((drawn = style));
  };
  follow();
  const observer = new MutationObserver(follow);
  observer.observe(document.documentElement, { attributeFilter: FOLLOWED });
  signal.addEventListener("abort", () => observer.disconnect(), { once: true });
  matchMedia("(prefers-color-scheme: dark)").addEventListener("change", follow, { signal });
}

function themeStyle(): string {
  const probe = document.createElement("span");
  document.documentElement.append(probe);
  const computed = getComputedStyle(probe);
  const compute = (property: "color" | "font-family", value: string): string => {
    probe.style.setProperty(property, value);
    return computed.getPropertyValue(property);
  };
  const read = (property: "color" | "font-family", names: string): string[] =>
    names.split(" ").flatMap((name) => {
      const value = computed.getPropertyValue(`--${name}`);
      return CSS.supports(property, value) ? `--${name}:${compute(property, value)}` : [];
    });
  const dark = compute("color", "light-dark(white, black)") === compute("color", "black");
  const values = [
    `color-scheme:${dark ? "dark" : "light"}`,
    ...read("color", COLORS),
    ...read("font-family", FONTS),
  ];
  probe.remove();
  return `<style>:root{${values.join(";").replaceAll("<", "\\3c ")}}</style>`;
}
