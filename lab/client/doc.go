// Package client embeds the web client's Vite build, dist/, for the
// service to serve with go-web-sdk's web.NewClient: [Dist] is the build,
// [Entry] the manifest key of the client's entry, [RenderBlocking] the keys
// of the modules the shell loads render-blocking ahead of it, and [Policy]
// the Content-Security-Policy the service sends with them.
//
// mise run build writes the build; it is never committed. The package
// compiles only once it is built: with no dist/, the embed pattern matches
// nothing, and go build fails naming it.
package client
