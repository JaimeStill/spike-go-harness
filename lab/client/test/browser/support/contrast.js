// The contrast of a page as it is drawn, run in the page. It finds each text, each edge, and each
// border of a colored box, and what the browser paints under and over a point of it, from its own hit
// test, so a translucent box counts wherever it lies over or under the mark without holding it. The
// places are found once; the colors are read again at each measure, so a theme may change between.
// The contrast is WCAG 2's: https://www.w3.org/TR/WCAG22/#dfn-contrast-ratio

(() => {
  const brush = new OffscreenCanvas(1, 1).getContext("2d", { willReadFrequently: true });
  const pixels = new Map();

  function pixel(color) {
    if (!pixels.has(color)) {
      const alpha = Number(/(?:\/ |^rgba\(.*, )([\d.]+)\)$/.exec(color)?.[1] ?? 1);
      const opaque = alpha === 0 ? "black" : `rgb(from ${color} r g b / 1)`;
      if (!CSS.supports("color", opaque)) throw new Error(`no color: ${color}`);
      brush.fillStyle = opaque;
      brush.fillRect(0, 0, 1, 1);
      pixels.set(color, { channels: [...brush.getImageData(0, 0, 1, 1).data].slice(0, 3), alpha });
    }
    return pixels.get(color);
  }

  function flatten(colors) {
    let under = [0, 0, 0];
    for (const color of colors) {
      const { channels, alpha } = pixel(color);
      under = under.map((channel, i) => channels[i] * alpha + channel * (1 - alpha));
    }
    return under;
  }

  function luminance(channels) {
    const [r, g, b] = channels.map((channel) => {
      const c = channel / 255;
      return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
    });
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  }

  function contrast(one, other) {
    const [dark, light] = [luminance(one), luminance(other)].sort((a, b) => a - b);
    return (light + 0.05) / (dark + 0.05);
  }

  const boxesAt = (x, y) =>
    document
      .elementsFromPoint(x, y)
      .reverse()
      .filter((element) => element instanceof HTMLElement);

  const opaque = (element) => pixel(getComputedStyle(element).backgroundColor).alpha === 1;

  function nameOf(element, text) {
    const names = [];
    for (let at = element; at && at !== document.body; at = at.parentElement) {
      names.unshift([at.localName, ...at.classList].join("."));
      if (at.matches(".node, .content, li, g")) break;
    }
    return `${names.join(" > ")} "${text.trim().slice(0, 30)}"`;
  }

  let marks;
  let counts;

  function add(kind, element, property, text, places) {
    if (places.length === 0) throw new Error(`${nameOf(element, text)} is out of sight`);
    counts[kind] = (counts[kind] ?? 0) + 1;
    const seen = new Set();
    for (const { under, over, beside } of places) {
      const key = [under, over, ...beside].map((boxes) => boxes.map(idOf).join()).join("|");
      if (seen.has(key)) continue;
      seen.add(key);
      const free = [element, ...under, ...over, ...beside.flat()].some((at) =>
        at.closest('[style*="--hex"]'),
      );
      const name = nameOf(element, text);
      marks.push({ kind, element, property, name, under, over, beside, free });
    }
  }

  const ids = new Map();
  const idOf = (element) => ids.get(element) ?? ids.set(element, ids.size).get(element);

  function findTexts() {
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    while (walker.nextNode()) {
      const text = walker.currentNode;
      const element = text.parentElement;
      if (text.data.trim() === "" || element.matches(".edges span")) continue;
      const range = document.createRange();
      range.selectNodeContents(text);
      const places = [];
      for (const { left, top, width, height } of range.getClientRects()) {
        const boxes = boxesAt(left + width / 2, top + height / 2);
        const at = boxes.indexOf(element) + 1;
        if (at === 0) continue;
        places.push({ under: boxes.slice(0, at), over: boxes.slice(at), beside: [boxes] });
      }
      add("text", element, "color", text.data, places);
    }
  }

  function findBorders() {
    for (const element of document.querySelectorAll("main .hue:not(g), .edges b")) {
      const { left, top, right, bottom } = element.getBoundingClientRect();
      const [x, y] = [(left + right) / 2, (top + bottom) / 2];
      const places = [];
      for (const [px, py, dx, dy] of [
        [left, y, 1, 0],
        [right, y, -1, 0],
        [x, top, 0, 1],
        [x, bottom, 0, -1],
      ]) {
        const boxes = boxesAt(px + dx * 0.5, py + dy * 0.5);
        const at = boxes.indexOf(element) + 1;
        if (at === 0) continue;
        const beside = [1.5, -1.5].map((away) => boxesAt(px + dx * away, py + dy * away));
        places.push({ under: boxes.slice(0, at), over: boxes.slice(at), beside });
      }
      const kind = element.matches(".node") ? "border" : "label border";
      add(kind, element, "borderTopColor", element.textContent, places);
    }
  }

  function findEdges() {
    const drawing = document.querySelector("svg");
    for (const path of document.querySelectorAll("svg path")) {
      const tip = path.matches(".tip");
      const toPage = path.getScreenCTM();
      const length = path.getTotalLength();
      const places = [];
      for (let along = 0.02; along < 1; along += 0.04) {
        const { x, y } = path.getPointAtLength(length * along).matrixTransform(toPage);
        const boxes = boxesAt(x, y);
        const main = boxes.findIndex((box) => box.contains(drawing) && box.matches("main")) + 1;
        const [under, over] = [boxes.slice(0, main), boxes.slice(main)];
        if (main > 0 && !over.some(opaque)) places.push({ under, over, beside: [boxes] });
      }
      add(tip ? "tip" : "edge", path, tip ? "fill" : "stroke", "", places);
    }
  }

  globalThis.contrast = {
    find() {
      const style = document.createElement("style");
      style.textContent = "* { pointer-events: auto !important }";
      document.head.append(style);
      for (const element of document.querySelectorAll("*")) {
        const { opacity, filter, mixBlendMode } = getComputedStyle(element);
        if (opacity !== "1" || filter !== "none" || mixBlendMode !== "normal")
          throw new Error(`${nameOf(element, "")} has an effect that this doesn't measure`);
      }
      marks = [];
      counts = {};
      findTexts();
      findBorders();
      findEdges();
      style.remove();
      return counts;
    },

    measure(freeOnly = false) {
      const fills = new Map();
      const fill = (box) =>
        fills.get(box) ?? fills.set(box, getComputedStyle(box).backgroundColor).get(box);
      const base = fill(document.body);
      const flat = new Map();
      const flattened = (colors) => {
        const key = colors.join();
        return flat.get(key) ?? flat.set(key, flatten(colors)).get(key);
      };
      const worst = {};
      for (const { kind, element, property, name, under, over, beside, free } of marks) {
        if (freeOnly && !free) continue;
        const mark = getComputedStyle(element)[property];
        const drawn = flattened([base, ...under.map(fill), mark, ...over.map(fill)]);
        for (const boxes of beside) {
          const ratio = contrast(drawn, flattened([base, ...boxes.map(fill)]));
          if (!(ratio >= worst[kind]?.ratio)) worst[kind] = { ratio, name };
        }
      }
      return worst;
    },
  };
})();
