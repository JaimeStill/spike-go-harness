// Package integration is the service's integration tier: the harness that
// runs the composed service as the binary and drives it through its
// production seams, and, under the integration build tag, the suite that
// asserts the service's behavior through its API. The harness is built on
// the SDKs' test toolkits, go-core's processtest and go-web-sdk's webtest;
// nothing in the runtime exists for the tests' sake.
//
//   - [Main] is the suite's TestMain: it builds cmd/harness-lab once per run.
//   - [Options] holds the LAB_* overrides one service process adds.
//   - [Start] runs the service on a reserved port and returns once it is
//     live; [Launch] returns without waiting, and [Service.Ready] waits.
//   - [Run] runs the service once to its exit and returns its stdout,
//     stderr, and exit code apart, for a case whose service exits on its
//     own.
//   - [Service] is one running process: [Service.Addr], [Service.URL], and
//     [Service.Client] reach it, and the embedded processtest.Process
//     stops it and reads its output and exit code.
//
// The harness is untagged, so the unit tier type-checks it on every pull
// request; the suite files carry the integration tag.
package integration
