// Package tool is what a tool is to the harness: the name, description, and schema the model
// reads, the facts it declares about its calls, the call it receives, the result it returns, and
// the sources that bring tools to an agent. A tool declares facts and never an effect: whether a
// call is allowed, denied, or asked is a policy's to decide.
//
// The package imports the standard library and go-ai alone.
//
// Its exported identifiers:
//
//   - [Tool] is a function the model may call.
//   - [Facts] are what a tool declares about its calls.
//   - [Call] is one call of a tool: its id, its arguments, its run key, its session's
//     scratch directory, and its session's artifacts.
//   - [Artifacts] lists a session's artifacts, each an [ArtifactVersion], and opens one's bytes.
//   - [Result] is what a call returns: content parts, text and images, files to save, each an
//     [Artifact], and the [Pin] of its output, if it has one; [Text] returns a result of one text part.
//   - [Source] brings tools to an agent.
//   - [List] is a fixed list of tools that is a Source; [List.Tools] returns them.
//   - [ErrSuspend] is the error a tool's run returns to suspend its call.
//   - [ErrInterrupted] is the error a tool's collect returns when it has no result.
//   - [ErrMissingBytes] is the error opening an artifact whose bytes are gone matches.
package tool
