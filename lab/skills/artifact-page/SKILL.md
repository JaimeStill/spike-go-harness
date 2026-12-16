---
name: artifact-page
description: Writes an HTML page or an SVG that the lab's artifact viewer can show, and lists the outside files it loads before it is saved. Use when asked for a web page, a dashboard, a report with charts, a diagram, a game, or any other HTML or SVG artifact, and when a saved page shows blank, as source, or without its images, styles, or scripts.
---

# Artifact page

The viewer shows an HTML page in a sandboxed frame, with its scripts off until the person presses
Run scripts, and shows an SVG as an image. So a page that works in a browser tab can still fail
there.

## Steps

1. Write one `.html` file in your space, or one `.svg` file for a picture that needs no script.
2. List what it loads from outside the file: run `scripts/outside-files.sh`, by its full path, with
   the page's path.
3. Judge each file listed. An HTML page may take scripts, stylesheets, and fonts from the sites that
   `save_artifact` names, and an SVG may take nothing. Move anything else into the file, and run the
   script again until all that is left is allowed.
4. Save the file with `save_artifact`.
5. When the page needs its scripts, tell the person to open it and press Run scripts.

With no way to run a command, read the file through for the same references.

## Gotchas

- **Type.** Of pages and pictures written as text, only `text/html` and `image/svg+xml` render. An
  `.xhtml` page shows as its source.
- **Size.** A page or an SVG over 500,000 bytes isn't shown at all, and `data:` URLs count. Shrink
  images before you put them in.
- **Look.** The page shows on white, whatever the lab's theme, in a frame from a phone's width to
  about 56rem. Set the page's own colors, and let it reflow.
- **Network.** A running page can't fetch data, even from the allowed sites: `fetch`, WebSockets,
  and workers all fail. Write its data into a script.
- **Storage.** `localStorage`, `sessionStorage`, and cookies throw an error. Keep state in variables.
  It is lost when the page is closed.
- **Windows.** `alert`, `confirm`, `prompt`, pop-ups, and downloads do nothing. Show messages in the
  page.
- **Forms.** No form submits. Handle the `submit` event in a script.
- **Scripts.** Write each one inline. One from a `data:` or `blob:` URL never runs.

## Loading a library

Read [references/libraries.md](references/libraries.md) before you load a library, such as one for
charts, maps, or 3D.
