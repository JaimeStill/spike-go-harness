// Package skill gives an agent skills: instructions for one kind of work, each a directory in the Agent Skills
// format, https://agentskills.io/specification, that come from sources the host names. Each answer lists the
// sources again, and the model is sent the name and description of each skill but those for people only, which
// a person chooses. A loaded skill that changed is loaded again after the next message a person sends.
//
// The package imports the standard library, go-ai's protocol package, go.yaml.in/yaml/v4, its own frontmatter
// package, and the base module's hook, policy, session, tool, and internal/filetext.
//
// Its exported identifiers:
//
//   - [Source] lists skills and opens one; [FS] and [Dir] return the sources of a file system and of a
//     directory on disk.
//   - [Listed] is one skill as a source lists it, and [Meta] its frontmatter.
//   - [Named] is a source under the name the host gives it.
//   - [Library] is a host's sources, which [New] makes with its [Options].
//   - [Library.List] gives each skill as a [Summary], which says who may run it, with no session.
//   - [Library.Answer] lists the sources for one answer, and [Answer] is what the host gives that answer's
//     agent, with a [Report] of each fault.
//   - [Answer.Choose] loads the skill that a person chose for a message, or fails with an error that matches
//     [ErrUnknown], [ErrModelOnly], [ErrDenied], or [ErrUnavailable].
package skill
