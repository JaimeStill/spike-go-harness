// Package markdown draws a file's Markdown as HTML that is safe to show, whoever wrote it, for the packages of
// documents. It is the one package that imports goldmark.
//
// The package imports the standard library, goldmark, and the base module's internal/filetext.
//
// Its exported identifiers:
//
//   - [Split] draws a text as a [Drawing], in parts cut at each line of dashes.
//   - [Page], which [NewPage] returns, draws many texts for one page, each whole.
//   - [Link] draws a bare address.
//   - [ImageNote] is the check's note on the images that won't show.
//   - [Quote] names something a file holds in a message, and [List] the first few of many.
//   - [Head] starts a page, with the policy that seals it, and [Style] is the CSS of what is drawn.
package markdown
