// Package toolkit is the standard tools a host can give an agent, held to one set of permissions. It is
// a module of its own, above the harness.
//
// The package imports the standard library and the harness's tool.
//
// Its exported identifiers:
//
//   - [Permissions] say which places the tools may reach.
//   - [New] returns the [Toolkit] that permissions govern.
//   - [Toolkit] is the standard tools under one Permissions; [Toolkit.Files] returns its file tools.
//   - [Credentials] returns the credential locations that are always restricted.
package toolkit
