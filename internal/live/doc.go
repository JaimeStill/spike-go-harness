// Package live holds the live tests to their limits and measures what they send. A [Session] wraps
// the transport of each client a run builds: it counts every request to the frontier alias in a
// ledger on disk before sending it, refuses what would pass a limit, stops a run's requests to every
// alias once the agent, vision, or audio alias overflows to Azure, and records how long each reply was
// silent.
//
// The package imports the standard library and go-ai's format and protocol.
//
// Its exported identifiers:
//
//   - [Alias] is a gateway's name for a model: [Agent], [Vision], [Audio], or [Frontier];
//     [Alias.Variable] names the environment variable of its base URL, and [Alias.IdleTimeout] returns
//     its stream idle timeout.
//   - [AgentIdleTimeout] and [FrontierIdleTimeout] are those timeouts.
//   - [MaxOutputTokens] is the highest output limit a request may set.
//   - [MaxFrontierRequests] is the most requests ever sent to the frontier alias.
//   - [TokenVariable] names the environment variable of the gateway's key.
//   - [Session] is one run of the live tests; [NewSession] returns one that keeps its files in a
//     directory.
//   - [Session.Transport] returns a transport that limits and records a [Call]'s requests.
//   - [Session.Records] reads the results file, and [Session.FrontierRequests] counts the ledger.
//   - [Session.Err] returns the failures to record a reply.
//   - [Call] says what a transport's requests belong to.
//   - [Record] is one request's line in the results file, and [Tokens] its reply's token counts.
//   - [Summary] is what an alias's records show; [Summarize] computes each alias's, and
//     [Summary.String] prints one.
//   - [ConfirmTimeout] returns the idle timeout to keep or raise to, given the longest silence.
//   - [ErrCap] is the error of a request past MaxFrontierRequests.
//   - [ErrLedger] is the error of a request the ledger can't count.
//   - [ErrOutputLimit] is the error of a request with no output limit, which Vision and Audio
//     alone may leave out, or one above MaxOutputTokens.
//   - [ErrAddress] is the error of a request to any alias but Frontier addressed to another.
//   - [ErrOverflow] is the error of every request to any alias, Frontier included, once a reply on
//     any alias but Frontier has come from Azure.
package live
