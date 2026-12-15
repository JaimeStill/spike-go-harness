# Loading a library

Use no library when a little HTML, CSS, or inline SVG will do. A bar chart rarely needs one, and an
inline SVG shows before any script runs.

## Where a library comes from

Every library file comes from cdnjs, the one site the viewer allows:

```text
https://cdnjs.cloudflare.com/ajax/libs/<library>/<version>/<file>
```

Nothing loads from any other site, such as unpkg, jsDelivr, esm.sh, or Google Fonts. Give an exact
version, and only a URL you are sure of. With the network on, check it with `curl -sI`.

## How to load one

Load the library with a plain script, show the content without it, and say so when it didn't load:

```html
<p id="note">Press Run scripts to draw the chart. Sales were 12, 19, and 8.</p>
<canvas id="chart"></canvas>
<script src="https://cdnjs.cloudflare.com/ajax/libs/Chart.js/4.4.1/chart.umd.js"></script>
<script>
  const note = document.getElementById("note");
  if (window.Chart) {
    new Chart("chart", {
      type: "bar",
      data: { labels: ["Jan", "Feb", "Mar"], datasets: [{ label: "Sales", data: [12, 19, 8] }] },
    });
    note.textContent = "Sales were 12, 19, and 8.";
  } else {
    note.textContent += " The chart's library didn't load.";
  }
</script>
```

## Gotchas

- A library that fetches its own files fails: map tiles, WebAssembly, fonts, or data by URL. Choose a
  build that needs one file, and give it its data in the page.
- A stylesheet's link has `rel="stylesheet"` alone. The viewer removes every other link, a preload
  among them.
- A page that takes stylesheets but has no script shows Load styles in place of Run scripts. Until
  then it has only its own styles.
- Leave out `integrity` unless you computed the hash. A wrong one blocks the file.
