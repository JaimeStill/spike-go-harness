// Texts for the unit tests that compare and merge lines: one half of blank lines, and generated
// ones, the same from the same seed, of lines of text that stand once, blank ones, and braces, with
// the edits a person makes of them.

/** A source of generated texts. */
export interface Random {
  /** A whole number from 0 up to `limit`, less than it. */
  below(limit: number): number;
  /** A text of `count` lines. */
  text(count: number): string[];
}

/** The source that `seed` begins. */
export function generated(seed: number): Random {
  let state = seed;
  let texts = 0;
  const below = (limit: number) => {
    state = (state * 48271) % 2147483647;
    return Math.floor((state / 2147483647) * limit);
  };
  const line = () => {
    if (below(2) === 0) return "";
    return below(8) === 0 ? "}" : `text ${(texts += 1)}`;
  };
  return { below, text: (count) => Array.from({ length: count }, line) };
}

/** `text` with up to six edits: lines put in, taken away, or changed, and moved when `moves`. */
export function edited(
  random: Random,
  text: readonly string[],
  { moves = false }: { moves?: boolean } = {},
): string[] {
  let lines = [...text];
  for (let left = 1 + random.below(6); left > 0; left -= 1) {
    const at = random.below(lines.length);
    const count = 1 + random.below(3);
    const kind = random.below(moves ? 4 : 3);
    const taken = kind === 0 ? 0 : count;
    const put = kind === 0 || kind === 2 ? random.text(count) : [];
    const moved = lines.slice(at, at + taken);
    lines = lines.toSpliced(at, taken, ...put);
    if (kind === 3) lines = lines.toSpliced(random.below(lines.length + 1), 0, ...moved);
  }
  return lines;
}

/** `count` lines, an even number, every other one blank, the rest each its own. */
export const halfBlank = (count: number): string[] =>
  Array.from({ length: count }, (_, i) => (i % 2 ? "" : `Paragraph ${i / 2 + 1}.`));
