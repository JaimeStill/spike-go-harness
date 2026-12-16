// Package artifact holds the artifact types a host registers: how a file of each is recognized, what a model
// is told of it, how it is checked as it is saved, and how it is shown. The toolkit's save_artifact saves by
// them, and a host uses the same list wherever it checks or shows a file itself. The package also saves a
// person's edit or copy of an artifact in its session.
//
// The package imports the standard library, go-ai's protocol, and this module's session, store, and
// internal/filetext. session doesn't import it, and knows no types.
//
// Its exported identifiers:
//
//   - [Type] is one type.
//   - [NewTypes] builds [Types], the list a host registers: [Types.MediaType] settles the media type a file is
//     saved with, [Types.Match] finds the type of a media type, and [Types.All] returns every type.
//   - [HTML], [XHTML], and [SVG] return the types of a web page and a drawing, whose check notes what they
//     would load from outside their file.
//   - [SaveEdit] saves a person's edit as an artifact's next version, and [SaveCopy] a version's copy under a
//     new name. Each returns a [Saved].
//   - [StaleError] is the error for an edit that didn't begin from the newest version, which it carries,
//     and [RefusedError] the one for a file that its type's check refused, with the check's own error.
//   - [ErrBusy], [ErrNotOnBranch], [ErrInvalidName], and [ErrNameTaken] are what the other refusals match.
package artifact
