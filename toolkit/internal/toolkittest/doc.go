// Package toolkittest holds what the toolkit's two test packages share: the tests in toolkit's own
// directory, which use its export_test.go hooks, and those in toolkit/test.
//
// Its exported identifiers:
//
//   - [Patience] bounds every wait, and [Eventually] polls a condition within it.
//   - [Home] makes a temporary home directory for a test.
//   - [Put], [Holds], [Gone], and [Only] write a file and check files and directories.
//   - [Process] finds the process whose pid a command wrote, and [Alive] says whether it runs.
//   - [Records] and [OwnRecords] are where the toolkit records a space's commands.
//   - [LogNamed] matches a command's log, as a result names it.
//   - [UntilGo], [Counted], and [Interrupted] are a command that waits for a file named go, the start
//     that counts a command's runs, and the output of a call that was cut off.
//   - [Frame] is one frame of a scripted model's reply.
//   - [Call] is a call the scripted model makes, and [RunCommand] one that runs a command.
//   - [Harness] is how a harness in a process of its own runs, [RunHarness] runs it, and the At
//     constants name where it kills itself.
//   - [Crash] is a session whose answers harnesses give, each in a process of its own, and [Crashing]
//     makes one.
//   - [Instance] is a harness's process.
package toolkittest
