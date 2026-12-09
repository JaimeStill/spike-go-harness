// The harness-lab binary runs the lab's server. It is the process
// entrypoint and nothing else: main.go traps the termination signals into
// the root context, loads the configuration, hands both, with the
// process's stderr for a Build failure, to the composition root in
// internal/app, and exits with the code Run returns. Extending the service
// never touches this package.
package main
