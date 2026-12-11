// Package media hands what an agent's model can't take to a model that can: ahead of each model call,
// it describes the images that a text-only model can't see, and stores each as a tool call and its
// output, which every model reads. It is a module of its own, above the harness.
//
// The package imports the standard library, go-ai and its protocol, and the harness's hook, session, and
// tool.
//
// Its exported identifiers:
//
//   - [Models] are the models that media is handed to; [Models.Answer] returns the hook and the tools
//     for one answer.
//   - [Model] is one of them: its client and its name.
//   - [Options] are an answer's optional inputs: what its model takes, and a function told of each
//     handoff.
//   - [Handoff] is what a handoff under way asks about.
package media
