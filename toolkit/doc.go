// Package toolkit is the standard tools a host can give an agent, held to one set of permissions. It is
// a module of its own, above the harness.
//
// The package imports the standard library, go-ai's protocol, for the image parts of fs_view's result, the
// harness's artifact, task, tool, and internal/filetext, and its own internal/sandbox, which runs a
// command that the kernel holds to the permissions, and imports golang.org/x/sys/unix on Linux.
//
// Its exported identifiers:
//
//   - [Permissions] say what the tools may reach.
//   - [New] returns the [Toolkit] that permissions govern.
//   - [Toolkit] is the standard tools under one Permissions; [Toolkit.Files] returns its file tools,
//     [Toolkit.View] its image tool, fs_view, [Toolkit.Artifacts] its artifact tools for the types of artifact a
//     host registers, and [Toolkit.Command] its command tool, or the reason there can't be one.
//   - [Credentials] returns the credential locations that are always restricted.
package toolkit
