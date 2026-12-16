package markdown

// Head starts the page that shows what is drawn, up to the text of its title. The policy in it lets the page load
// nothing but data: images, and run no script.
const Head = `<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>`

// Style is the CSS of what Split draws, for a page on white. A wide table and long lines of code scroll inside
// their own box, and a long word breaks.
const Style = `
:root { color-scheme: light; }
* { box-sizing: border-box; }
body { margin: 0; background: #fff; color: #1f2328; font: 1rem/1.5 system-ui, sans-serif; overflow-wrap: anywhere; }
h1, h2, h3, h4, h5, h6 { margin: 1.25em 0 .5em; line-height: 1.25; text-wrap: balance; }
h1 { font-size: 2em; }
h2 { font-size: 1.5em; }
h3 { font-size: 1.25em; }
h4, h5, h6 { font-size: 1em; }
p, ul, ol, blockquote, pre, .table { margin: 0 0 1em; }
ul, ol { padding-inline-start: 1.5em; }
li > ul, li > ol { margin-block-end: 0; }
li:has(> input, > p:first-child > input) { list-style: none; }
li > input, li > p:first-child > input { margin: 0 .35em 0 -1.35em; }
blockquote { padding-inline-start: 1em; border-inline-start: .25em solid #d1d9e0; color: #59636e; }
a { color: #0969da; }
code { font: .875em/1.5 ui-monospace, monospace; background: #f0f2f4; border-radius: .25em; padding: .125em .25em; }
pre { overflow-x: auto; padding: .75em 1em; background: #f6f8fa; border: 1px solid #d1d9e0; border-radius: .375em; overflow-wrap: normal; }
pre code { padding: 0; background: none; }
.table { overflow-x: auto; overflow-wrap: normal; }
table { border-collapse: collapse; }
th, td { padding: .375em .75em; border: 1px solid #d1d9e0; text-align: start; vertical-align: top; }
th { background: #f6f8fa; }
img { max-inline-size: 100%; block-size: auto; vertical-align: middle; }
hr { margin: 1.5em 0; border: 0; border-block-start: 1px solid #d1d9e0; }
.html { white-space: pre-wrap; font: .875em/1.5 ui-monospace, monospace; }
.missing { padding: .125em .5em; border: 1px dashed #818b98; border-radius: .25em; color: #59636e; }
`
