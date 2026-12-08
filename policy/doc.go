// Package policy decides each tool call's effect: allow, deny, or ask a person. A host's rules
// decide the calls they match, and what a tool declares about its calls decides the rest.
//
// The package imports the standard library, go-ai, and this module's tool and store.
//
// Its exported identifiers:
//
//   - [Effect] is what a policy decides for a call: [Allow], [Deny], or [Ask]; [Effect.Valid]
//     reports whether it is one of them.
//   - [Call] is a tool call as a policy sees it; [Call.Value] returns one of its arguments.
//   - [Policy] decides each call's effect.
//   - [Func] is a function that is a Policy; [Func.Decide] calls it.
//   - [Rule] sets the effect of a tool's calls; [Rule.Matches] reports whether it applies to one.
//   - [Rules] is a rule set that is a Policy; [Rules.Decide] returns the effect it gives a call.
//   - [StoredRules] is a Policy over rules kept in streams; [StoredRules.Decide] returns the effect
//     they give a call, [StoredRules.Add] adds a rule, [StoredRules.Revoke] ends one, and
//     [StoredRules.InForce] lists the rules a scope holds.
//   - [StoredRule] is a rule in a scope, with its id.
//   - [ErrUnknownRule] is the error revoking a rule its scope never held matches.
//   - [Default] returns the effect of a call that no rule decides.
//   - [Always] returns the rule that allows a call from then on.
package policy
