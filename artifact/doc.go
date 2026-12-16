// Package artifact holds the artifact types a host registers: how a file of each is recognized, what a model
// is told of it, how it is checked as it is saved, and how it is shown. The toolkit's save_artifact saves by
// them, and a host uses the same list wherever it checks or shows a file itself.
//
// The package imports the standard library and this module's internal/filetext.
//
// Its exported identifiers:
//
//   - [Type] is one type.
//   - [NewTypes] builds [Types], the list a host registers: [Types.MediaType] settles the media type a file is
//     saved with, [Types.Match] finds the type of a media type, and [Types.All] returns every type.
//   - [HTML], [XHTML], and [SVG] return the types of a web page and a drawing, whose check notes what they
//     would load from outside their file.
package artifact
