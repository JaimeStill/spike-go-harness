# Architecture

The harness is an agent harness embedded in any Go binary, on go-ai as its model interface. Its
host program configures it, and its environment constrains it: the harness reaches the tools, MCP
servers, and skills that the program and its container let it reach. It is a library the host
opens over its own storage, not an application of its own.

This page is the starting point for each layer's design. The task that builds a layer designs its
API with the architect in its plan rounds, from the layer's section here, and updates the section
when it settles what the section leaves open.

## Across all layers

### Constraints

These bind every layer.

- The base module imports only the standard library and go-ai. `blob`, `postgres`, `mcp`, `toolkit`,
  `media`, `skill`, `documents`, and `lab` are nested modules above it.
- The task that builds a layer sets its imports and depguard fence, and updates the layer's
  section.
- Hooks never get past policy.
- When a task needs a change in a lower-level library, it makes the change itself: the library
  joins the task's repositories, and the task releases it. The harness takes published versions
  only, never a `replace`.
- Process isolation belongs to the environment (the container), not to the base module. `toolkit`
  confines the commands it runs, and only those: the host still runs unconfined.

### Package map

`store`, `tool`, `policy`, `task`, `session`, `compact`, `agent`, `hook`, and `artifact` in the base
module, and the nested modules `toolkit`, `media`, `skill`, `documents`, `lab`, `blob`, and
`postgres`, are built, and their package documentation gives their APIs. Every other package is
planned, as is any part of the built ones that a section marks planned.

The base module:

- [`store`](#store): append-only named streams and immutable blobs, the one storage every layer
  plugs into. Its backends `store/memory` and `store/jsonl`, and `storetest`, the suite that proves
  a backend, are packages of their own.
- [`tool`](#tool): what a tool declares, its sources, its results of content parts and artifacts,
  and the call it receives.
- [`policy`](#policy): allow, deny, and ask, decided by the host's rules, in code or in the store,
  and by what a tool declares.
- [`task`](#task): background tasks that last one answer.
- [`agent`](#agent): the turn cycle, the event stream, request controls, failure handling,
  storing each answer in its session, durability, usage, and child agents.
- [`session`](#session): the item-level entry tree, its branches, forks, and children, rebuilt into
  the model's context, its images, clips, and artifacts in store blobs, their numbering, and each
  session's scratch.
- [`compact`](#compact): the estimate of a context's tokens, what to clear and to summarize once it
  outgrows its model's window, and usage totals.
- [`hook`](#hook): the model-call, tool-call, and compaction interceptors an answer calls, which
  never get a call past policy.
- [`artifact`](#artifact): the types of artifact a host registers, each with how its files are
  found, checked, and shown, and the two calls that save a person's edit or copy. It holds the types
  of HTML, XHTML, and SVG.

The nested modules:

- [`blob`](#blob): store blobs on go-storage.
- [`postgres`](#postgres): store streams in PostgreSQL, through a sqlate session.
- [`mcp`](#mcp): the MCP client and its extension seam, on modelcontextprotocol/go-sdk.
- [`toolkit`](#toolkit): the standard tools, six file tools, an image tool, two artifact tools, and
  a command tool held to one set of permissions.
- [`media`](#media): images and audio clips handed to a model that takes them, for an agent whose
  model doesn't.
- [`skill`](#skill): skills in the Agent Skills format, from the sources a host names: their
  catalog, who may run each, the tools that load and read them, loading one again when it changes,
  and the cache its scripts run from.
- [`documents`](#documents): the artifact types of a slide deck and a whiteboard, and their look.
- [`lab`](#lab): the web client that exercises every feature.

There is no `subagent` package: `agent` is recursive, and a child agent is an agent. The `artifact`
package holds the types, and saves what a person edits or copies. `tool`, `session`, and `agent`
each hold a part of the artifacts themselves, and the section [`artifact`](#artifact) describes them
together.

Each layer gets its own package because it is a domain of its own, with its own responsibility and
contract (architecture `standards/go-elemental/principles/topology-and-naming.md`).

### Section template

Every layer section follows this template, in this order:

1. **Responsibility:** what the layer owns.
2. **Imports:** "set by `<task>`" until the task that builds the layer sets them, then what its
   depguard fence allows. go-ai there means its root package and its `protocol` package.
3. **Concepts and interfaces:** what the layer holds and meets, in prose. No section gives
   exported Go signatures; the layer's task designs those.
4. **Mikoshi origin:** what the layer takes from Mikoshi's `sdk/agent` (capstone-mikoshi
   `5d2e275`) or its app, and what it replaces.
5. **Evidence and task:** the evidence item in [the README](../context/README.md) and the task
   that builds the layer.
6. **Open questions:** what the layer's task, or a later one, settles.

### Scratch

A session's scratch is a directory of its own that its tools may write in, separate from the host's
files. It is opened as Go's `os.Root`, so no path opened through it escapes it.

`session` owns scratch, and makes each session's directory on first use. By default it is
`~/agent/<program>/<session>`, where the host gives the program's name, so a person can find the
work and a reboot doesn't clear it. `/agent` would need root, `~/.local/state` would hide the work,
and `/tmp` is cleared at reboot. The host may set another location instead. With neither, or with
no home directory for the default, opening scratch fails and says what to set. Off Unix there is no
default, and the host sets the location.

The default is closed to other users. `~/agent` may be readable by others, as one the user made
often is, but `<program>` must belong to the current user and be closed to everyone else, and no one
else may be able to replace either. [`Sessions.Program`](../session/sessions.go) gives the exact
rule. A location that breaks it is refused, never repaired.

`agent` opens the session's scratch as an answer starts, gives it to each tool call, and closes it
once the answer, its background tasks, and its cleanups have ended. A host that only looks at a
session's files can open its scratch only if it exists, which makes nothing.

- **One each:** every session has its own directory, a fork and a child included, and none is inside
  another.
- **Writes:** a write in scratch needs no approval: a tool declares the fact "confined", and policy's
  default allows a call that has it.
- **Lifetime:** scratch lasts as long as its session, across restarts and reboots. It is removed
  when its session is deleted, and a host may remove it sooner, such as in an idle sweep of its own.
  It is never removed at compaction or at the end of an answer. Opening it makes it again, empty,
  when it is missing.
- **Durable results:** a file that must outlive a sweep of scratch, or reach a fork, is saved as an
  artifact ([`artifact`](#artifact)).

Claude Code's per-session scratchpad is the precedent.

Open question: whether a child agent also reaches its parent's scratch, which `subagents` settles.

## store

### Responsibility

`store` is the one storage feature every layer plugs into: append-only named streams for records,
and immutable blobs.

### Imports

The standard library alone. `storetest`, `store/memory`, and `store/jsonl` import it and `store`.

### Concepts and interfaces

**Streams.** A stream is append-only and named by a slash-separated path, such as
`sessions/<id>` or `rules/<scope>`.

- An append names the position it expects, and fails with a conflict error when the stream is
  elsewhere. The position is the count of the stream's records, and the same value as the read
  cursor.
- An append's records are stored whole or not at all.
- A read is a lazy sequence of the records after a cursor. It has no page size: a reader that wants
  fewer leaves its loop, and reads on later from the last position it saw.
- Streams can be listed by prefix.
- A whole stream can be deleted. Records in a stream are never deleted or rewritten.

**Blobs.** A blob is immutable: it is put, read, and deleted by key. The caller chooses the key and
puts it once. A backend needn't detect a second put, since go-storage has no conditional write.

**Records.** Each record carries a kind and a schema version. The layer that owns a record kind
upgrades older versions on read, and refuses a kind it doesn't know or a version newer than its own;
stored data is never rewritten. A kind is named for its layer, such as `session/item`. A backend's
physical layout is generic (stream, position, kind, version, payload), and changes only through that
backend module's own migration set.

**Backends.**

- `store/memory` implements streams and blobs, for tests and for a host that needs nothing to
  outlive its process.
- `store/jsonl` implements both as files in one directory, the blobs beside the streams. A stream is
  a file with one line for each append, flushed to disk before the append returns. Several processes
  may write to the directory, with a lock on the stream's file around each append. A torn last line,
  left by an append cut short, is skipped by a read and removed by the next append, so it blocks
  nothing. It needs a system with `flock`, so it doesn't open on Windows.
- `postgres` implements streams in PostgreSQL, with its own migration set. go-database's rule
  applies: a library that ships its own migration set owns it, and the consumer declares it beneath
  its own (go-database `bc057e3` `README.md`).
- `blob` implements blobs on go-storage. go-storage has no append and no conditional write, so it
  can't host streams.

A host may pair backends, such as `postgres` streams with `blob` blobs. `session` keeps its blobs in
files unless the host names another place ([`session`](#session)).

**Conformance.** One conformance suite, `storetest`, covers every backend, including reading old
record versions and the append conflict. It is importable, so a nested module's backend runs it too.

**Retention.** Retention policy is the host's, and the harness ships none. `store` gives the host
stream and blob delete to carry it out.

**Who stores what.**

- `session`: each session is a stream of its entries, and the bytes of its images, clips, and
  artifacts are blobs.
- `policy`: each scope of rules is a stream; a rule is added or revoked by appending a record.
- `agent` (planned): paused children and held results are session records.

[Sessions](sessions.md#the-store) gives the evidence and the JSONL layout.

### Mikoshi origin

`store` replaces Mikoshi's `sdk/agent` `Store`, an interface whose `Items` reads a session's items
and whose `Append` adds a whole turn (capstone-mikoshi `5d2e275` `sdk/agent/agent.go:161-166`).
Mikoshi's loop never calls it. Its app implements it, and saves each turn from the loop's `OnTurn`
callback (`domain/chat/answer.go:517-556`). The app keeps one writer per session with a lease and a
row lock (`domain/chat/doc.go:17-23`, `50-60`); the expected position on an append covers that, and
a host may still add a lease. spike-harness-driver's file store is where the torn last line comes
from: there it blocked the session's resume (spike-harness-driver `8310e71` `docs/findings.md`).

### Evidence and task

Evidence item 6 ([Sessions](sessions.md)). Built by `sessions`, with the memory and JSONL backends;
`blob` by `store-blob` and `postgres` by `store-postgres`, and its streams measured in
`store-measurement` ([Store measurement](store-measurement.md)).

### Open questions

None.

## tool

### Responsibility

`tool` owns what a tool is to the harness: what it declares about its calls, the call it receives,
the result it returns, and the sources that bring tools to an agent.

### Imports

The standard library and go-ai.

### Concepts and interfaces

**A tool.** A tool has a name, a description, and the JSON Schema of its arguments, and it runs a
call. It may name a permission key: the argument whose value names what a call reaches, such as a
target. Policy's rules and an "always" approval match on that value. A tool may also normalize a
call's arguments before policy sees them, such as rewriting a target named by path to its id;
policy and the run both take the normalized arguments.

**Declared facts.** A tool declares facts about its calls, never an effect. Policy turns the facts
into an effect.

- **Read-only:** the call changes nothing.
- **Destructive:** the call may destroy what it can't restore.
- **Replay-safe:** running the call again after a crash does no harm, even when the run that was cut
  off had done its work. `agent` reruns no call without it ([`agent`](#agent)).
- **Confined:** the call writes only where the host permits, such as its session's scratch directory.
  The toolkit's writing tools declare it, and its command tool does while the network is off.
- **Keep output:** compaction never clears the call's output, though it may summarize it. The output
  is stored with the declaration, so it holds where the tool is no longer offered.

What a tool from an untrusted source declares is a hint only: policy allows nothing on a hint, no
call is rerun on one, and no output is kept on one.

**Results.** A result is made of content parts, text and images, as go-ai's
`FunctionCallOutput.OutputParts` holds them. An image is a `protocol.InputImage`: a base64 data URL
of a PNG, JPEG, GIF, or WebP, whose detail may be set to auto, low, or high.

`agent` checks the parts as the tool returns. When a result holds any other part, such as audio, an
image by an `http(s)` URL, an SVG, or text that isn't valid UTF-8, the model reads an error output
in place of the result. The output names the part, and the answer goes on. The check takes an
image's media type from its URL, not its bytes, and sets no limit on its size. The session keeps the
parts as they are, an image's bytes in a blob ([`session`](#session)).

`agent` sends a result as one string, its texts joined with newlines, because vLLM's Responses
endpoint refuses a list of parts ([Requests](requests.md#a-text-result-is-sent-as-one-string)).
go-ai takes no image in a function call's output either (go-ai v0.7.0 `protocol/item.go`,
`FunctionCallOutput`), so `agent` sends a result's images in a user message after the turn's outputs
([`agent`](#agent), "Media").

A result may also hold artifacts, files to save in the session, and the model reads a line about
each ([`artifact`](#artifact)).

A trusted source's result may hold a pin, so compaction leaves its output as it is
([`compact`](#compact)). A pin may have a key and a version, and a later pin with the same key on
the branch takes the place of the earlier one at the next compaction. Pins are a result's and not a
tool's declared fact, since one load of a skill replaces another and a short note needs no pin.

**The call.** Each call carries its call id, its normalized arguments, a run key, its session's
scratch directory ([Scratch](#scratch)), and the artifacts of the session's current branch, to list
and open. The run key is an idempotency key for a tool that calls an outside service. It stays the
same when a crash makes the call run again, and is new for every other run. The call id doesn't
serve, since a model may use one id for several calls.

**Sources.** Tools reach an agent through tool sources. A source is an interface with one
operation, reading its tools, which can fail, as when a server doesn't answer. A fixed list of
tools is a source. These are the kinds of source:

- the host's own tools;
- an MCP server's tools, through the `mcp` module (planned);
- the standard tools, through the `toolkit` module;
- `media`'s tools, for images and clips, through the `media` module;
- the tools that list, load, and read skills, through the `skill` module.

The host chooses an agent's sources when it constructs the agent, by importing each and calling
its constructor. There is no registry and no registration call, and importing a package registers
nothing (architecture `standards/go-elemental/principles/dependencies.md`, "A provider is selected
by construction"). A source that needs a provider lives in a nested module, never in the base.

**Collecting.** A tool may have a second function, `Collect`, that returns the result of a run a crash
cut off, without starting anything. `agent` calls it in place of a rerun, for a trusted source's tool
([`agent`](#agent)). A tool with nothing to collect returns `tool.ErrInterrupted`. The toolkit's command
tool has one.

**Trust.** The host gives an agent its sources in two lists, trusted and untrusted. What a trusted
source's tools declare reaches policy as facts, and what an untrusted source's tools declare
reaches it as hints.

**Reading the sources.** `agent` reads every source once, when an answer starts. A source that
can't be read, or a tool name offered twice, ends the answer with an error before its first model
call. A repeated name gets no prefix to tell its sources apart, because policy's rules match on
tool names.

### Mikoshi origin

Mikoshi's `Tool` (capstone-mikoshi `5d2e275` `sdk/agent/agent.go:53-74`) has a name, a description,
parameters, `Run(ctx, args) (string, error)`, `Key`, `Normalize`, and a `Default` effect. The name,
description, parameters, `Key`, and `Normalize` carry over, `Key` as the permission key. `Default`
is removed: a tool declares facts, and policy owns every effect. `Run`'s string becomes content
parts. Mikoshi passes the call id in `Run`'s context (`agent.go:61-62`); here `Run` takes a call
that holds the id, the arguments, and scratch. Mikoshi has no sources: a `Loop` takes a slice of
tools.

### Evidence and task

Evidence item 9 (tools), and item 15 (images) for image parts. Built by `foundation`; the run key by
`durability`, image parts by `tools` ([Images](images.md)), artifacts by `artifacts`
([Artifacts](artifacts.md)), the fact that keeps an output by `compaction`
([Compaction](compaction.md)), and a result's pin by `skills`, in place of a fact that `compaction`
built.

### Open questions

None.

## policy

### Responsibility

`policy` decides each tool call's effect: allow, deny, or ask a person.

### Imports

The standard library, go-ai, `tool`, and `store`.

### Concepts and interfaces

**Rules.** A rule names a tool and an effect: allow, deny, or ask. To match only some calls, it
also names an argument of the tool and the values that match.

**Decision order.** Of the rules that match a call:

1. a deny wins;
2. otherwise the most specific rules decide, a rule on an argument's values being more specific
   than a rule on the whole tool;
3. among equally specific rules, ask wins over allow.

**The default from facts.** A call no rule matches is allowed when its tool declares it read-only
or confined, and asked otherwise. A tool that declares itself both read-only and destructive
contradicts itself, so its calls are asked. A hint allows nothing: a call whose untrusted source
claims it is read-only is still asked.

**Asks and "always".** An asked call is pending, and `agent` stops the answer at it until a person
decides. Each pending call carries the rule an "always" approval adds: an allow on the tool's
permission key and the call's value of it, or on the whole tool when the tool declares no key. A
call that omits its tool's key carries no such rule, because no value names what the call reaches.

The host adds the rule to its own rules, in code or in a stored scope, before it resumes the answer.
The decision order applies to it as to any rule, so a matching deny still wins, and so does a
matching ask as specific as it in the same rule set or scope. Over stored scopes, any matching ask in
a scope nearer than the rule's wins too.

**Rules in the store.** A host keeps its rules in code, or in the store, where they outlive the
process. Stored rules are kept by scope. A scope is a stream that holds only rules, and the host
names it, such as `rules/project`. A rule is added or revoked by appending a record, and a stored
rule is never changed.

**Scopes.** One decision reads several scopes, which the host lists nearest first:

1. a matching deny in any scope wins;
2. otherwise the nearest scope with a matching rule decides alone, in the order above;
3. a call that no scope's rule matches takes the default from facts.

Every scope is read for every decision, and nothing is cached, so a change made by any process bears
on the next call. A scope that can't be read is an error, which ends the answer: a rule is never
skipped.

Hooks never get past policy ([Constraints](#constraints)): no hook returns an effect, and none runs
between the decision and the tool's run ([`hook`](#hook)).

### Mikoshi origin

The decision order is Mikoshi's `Rules.Decide` (capstone-mikoshi `5d2e275`
`sdk/agent/policy.go:90-137`). Its fallback to the tool's `Default` is replaced by the default from
facts. The rest comes from Mikoshi's app:

- its rules are never updated, only added and removed (`domain/chat/doc.go:374-387`), which becomes
  a stream of appended records;
- an "always" approval writes an allow rule on the permission key and value, or on the whole tool
  (`domain/chat/doc.go:211-236`);
- a decision walks the session's context path to the root, the nearest context with a matching
  rule deciding (`domain/chat/doc.go:388-393`); here the host lists the scopes, and a deny in a
  farther one wins too.

### Evidence and task

Evidence item 14 (policy and approvals). Built by `foundation`; rules in the store by `sessions`
([Sessions](sessions.md#stored-rules)).

### Open questions

None.

## task

### Responsibility

`task` runs background work an answer starts, and delivers its results to the model.

### Imports

The standard library and go-ai.

### Concepts and interfaces

**Starting a task.** A tool starts a background task from its call's context, so the call's output
can answer before the work ends. The caller gives the task an id, which the event of the task's end
carries. A task can't start another from its own context.

**One answer.** A task lasts one answer, and the host gets control back only once every task has
ended.

- When the answer stops for a decision or ends at its final tool ([`agent`](#agent)), it waits for
  its running tasks to end, and its result holds their undelivered items.
- When the answer fails or is cancelled, or the host leaves its loop over the events, the answer
  cancels its tasks. It yields no event for a task that this shutdown ends.

**Delivery.** A task's items are delivered ahead of the answer's next model call, the items of
every task that ended since the last call together.

**Limit and wake.** Tasks run under a limit, and a start beyond it is refused. When the model
answers with no tool calls while tasks run, the answer waits for a task to end with items or for a
wake from the host, then calls the model again. If every task ends with no items first, the answer
ends. In an answer with a final tool, a reply with no tool calls fails the answer instead
([`agent`](#agent)).

**Cleanups.** A tool can register a function that the answer runs as it ends, however it ends, for
what a call leaves behind that isn't a task, such as a command still running. Unlike a task, a
cleanup doesn't keep the answer going. Once its tasks have ended, the answer runs all its cleanups
at once, and waits for them before it stores its end. The toolkit's command tool registers one for
each command.

**What outlives the answer** (planned). Whatever must outlive the answer, such as a paused child
agent or a result not yet delivered, is recorded in the session. A later answer picks it up as a new
task.

### Mikoshi origin

From Mikoshi's `sdk/agent` (capstone-mikoshi `5d2e275`):

- `Start` and `ErrTaskLimit` (`sdk/agent/task.go:12-36`), and the `Loop`'s `MaxTasks` and `Wake`
  (`agent.go:190-197`);
- the answer waiting on its tasks at a stop and cancelling them on error (`agent.go:221-238`,
  `task.go:96-143`);
- `Loop.Await`, an answer that waits on background work before calling the model
  (`agent.go:317-325`), the way a later answer picks up recorded work.

Mikoshi names a task by the call that started it (`task.go:18-36`); here the caller gives the id.
`agent`'s event stream replaces `OnTaskEnd` and `OnWait`. The contexts Mikoshi passes to `OnWait`
and `OnTurn` can start tasks (`task.go:18-21`), and a host's loop body, which replaces both, has no
such context. Mikoshi's app holds a sub-agent's undelivered results and delivers them ahead of a
later answer's first model call (`domain/chat/doc.go:316-340`); here they are session records.

### Evidence and task

Evidence item 17 (background tasks). Built by `foundation`; cleanups by `toolkit`; what outlives the
answer by `background-tasks`.

### Open questions

- The record kinds for undelivered results and paused work, and how a later answer finds them.
- What is recorded of a task ended by the shutdown of a cancelled, failed, or abandoned answer,
  which `background-tasks` settles.
- Whether the task limit and the child agents' running limit share slots.

## agent

### Responsibility

`agent` runs an answer over a session: the turn cycle, its event stream, storing what the answer
adds, request controls, failure handling, durability, usage, and child agents.

### Imports

The standard library, go-ai and its `format` package, `tool`, `policy`, `store`, `session`,
`compact`, `task`, and `hook`.

### Concepts and interfaces

**An answer's inputs.** An answer takes a session, which is required, and its new input, such as a
person's message. The agent reads the history from the session's current branch.

**The turn cycle.** For each model call of an answer, the agent:

1. stores the items of the tasks that ended since the last call and, on its first call, the answer's
   new input, compacts the context when it is past its limit, then calls the host's `BeforeModel`
   hooks in turn, storing the items, the pins, and the usage of each before it calls the next;
2. streams the call through go-ai's `GenerateStream`, folded into a response with
   `protocol.Accumulator`, and repeats it when the stream breaks or the server can't parse the reply;
3. quotes a call's arguments that aren't valid JSON as a JSON string;
4. stores the reply, before any of its tools run;
5. carries out the reply's calls one at a time, storing each step: it gives the call to the host's
   `BeforeTool` hooks, checks it against policy, after its tool's normalize step, and runs an
   allowed call or answers a denied one with an error output; the host's `AfterTool` hooks see each
   output before it is stored; an asked call becomes pending, and a tool may suspend its call;
6. yields the turn, and then stops the answer when a call is pending or suspended;
7. ends the answer if a call of its final tool succeeded, once its running tasks end;
8. when the model made no calls, fails the answer if it has a final tool, and otherwise waits on
   running tasks or a wake, or ends the answer when no task is left to wait on.

The hooks are `agent.Agent.Hooks`, shared by every answer the agent runs ([`hook`](#hook)).

A bound on model calls ends an answer that never stops calling tools.

**Storing.** A turn is stored in steps, each an append that is stored whole or not at all:

- ahead of the model call, the ended tasks' items with the answer's new input and its pins, then
  each compaction, a checkpoint with the usage of its summary's requests, and then what each
  `BeforeModel` hook returns, so a call that fails loses none of them;
- once the reply is complete, its items and its usage;
- just before a tool runs, the call's start: the arguments it runs with and its run key;
- once the tool returns, the call's output with its artifacts and its pin, when a trusted tool's
  result has one, or a stop when the tool suspends the call.

A call that doesn't run has only its output, or only a stop when it is asked. Each stop lists every
call that waits by then. A tool runs only if its start was stored. Once an append starts, neither
leaving the loop nor a cancel cuts it off.

Each append ahead of a model call must answer its own calls: one that holds a function call with no
output is refused and fails the answer. What was stored before it stays.

**An answer's begin and end.** An answer's first append starts with a begin, and its last finishes
with an end that says how it went: finished, stopped, failed, or cancelled. The begin is stored
before the first model call is sent, in an append of its own when there is nothing else to store, so
a host can count the restarts that reach a model call. The end shares the last turn's last append
when that append settles how the answer ends, a failure there included, and no background task is
left. A failed or cancelled answer, one ended by a panic included, first closes its open calls: each
gets an output that says whether its tool may have run. A call that waits goes on waiting.

An answer expects to be the only one to change its session. When something else does, the answer's
next append conflicts, and the answer ends with `store`'s conflict error and stores nothing more.

**Resuming.** A stopped answer resumes with one decision for each pending or suspended call, in the
same process or a later one, since the session holds the calls. A decision names its call by entry,
as the events and results do, so calls that share a call id are decided separately. The agent checks
each approved call against policy again, so a deny rule added since the stop wins. The call runs
with the arguments the session stored for it, not with newly normalized ones, so what was approved
is what runs. Of two answers that resume the same call at once, one stores its start and runs it,
and the other conflicts.

**Compaction.** `Agent.Compaction` gives the model's window, and with none the context is sent
whole. Ahead of each model call, a context past its limit is cleared of old outputs, then
summarized, and as a last resort cleared of outputs the model hasn't read. The agent's own client
and model write the summary. One that fails leaves the context as it is, and the next model call
tries again ([`compact`](#compact)).

**What a request holds.** A request holds a copy of the branch's items, as its compactions leave
them ([`session`](#session), "Context"). `agent` changes three things in that copy alone:

- A tool result is sent as one string ([`tool`](#tool)).
- Arguments that aren't a JSON object are sent inside one, as `{"invalid_arguments": ...}`. The
  stored call stays as it is, and the check that refuses the call reads the stored arguments.
- Images and audio clips are moved or withheld, as "Media" below says.

**Media.** `Agent.Images` declares that the model takes images, and `Agent.Audio` that it takes
audio clips. The zero value of each says that it takes none. The session keeps every image and clip
either way, so an answer whose agent takes a kind sends what an earlier one withheld. Each request
loads from the session the bytes it sends, and no others, and the answer holds them for that model
call and its repeats alone.

- **A kind the model takes** is sent as it is in a message. An image in a tool's output can't be
  sent there, so a note replaces it. The turn's images follow its last output in one user message,
  each introduced by its tool's name and call id.
- **A kind the model doesn't take** is withheld. A note such as "[image 2 not sent: this model
  cannot receive images]" or "[clip 1 not sent: this model cannot receive audio]" replaces each one
  on the branch. The number is the image's or the clip's place among its kind there
  ([`session`](#session), "Media").
- **A missing one,** which would be sent but whose bytes the store lacks, is a note too: "[image 2
  not sent: its file is missing]". Any other failure to load one fails the answer.
- **The signal.** Once everything ahead of the model call is stored, and before its first model
  event, the answer yields `MediaWithheld`. It gives the call's place in the answer, and each entry
  that held withheld or missing media with how many images and how many clips, the missing counted
  apart. A repeat yields no other, and a call that sends everything yields none.
- **Clips in outputs.** A tool's result can't hold a clip. One in an output that a host or a hook
  adds is sent as it is, whatever `Audio` says, and isn't reported.
- **Before the hooks.** `agent` moves or withholds the media before `BeforeModel` sees the request,
  and in the items each hook returns, so a hook sees the request as it will be sent. What a hook
  writes into the request itself is sent as written.

An agent whose model takes no images or no clips can still be told what they hold, through the
`media` module's hook ([`media`](#media)).

**The event stream.** One typed event stream is the host's only view of an answer. It is a sequence
of events and errors that the host ranges over, like go-ai's `GenerateStream` (go-ai `679cc53`
`stream.go:52`).

- **What it carries:** the answer's start, the images and clips a model call withholds or misses,
  the model's streamed events, repeats of a model call, tool calls and their results, the artifacts
  saved, the entries each append stored, compactions and summaries that failed, completed turns,
  waits on tasks, and task ends. Pending calls and usage are fields of the turn, not events.
- **Its start:** `AnswerStart` is the first event of every answer that begins. It names the method
  the answer began with, `Run`, `Await`, or `Resume`, and whether the answer goes on from an
  unfinished session. An answer refused for its session or its arguments, such as with `ErrPending`,
  yields its error alone.
- **Its end:** `AnswerEnd` is the last event of every answer that had a start, and carries its
  outcome and its usage. One that finished or stopped carries its result too. One that failed or was
  cancelled has none, and its error follows the event. A host that left the loop, and a panic, get
  no `AnswerEnd`.
- **Order:** events arrive one at a time, on the goroutine that ranges over the stream. The turn
  cycle runs on another goroutine and waits until the host's loop body has handled each of its
  events, so the next model call waits for the body of a turn's event.
- **Stored first:** an event that reports a step comes after the step is stored: a tool call after
  its reply, an artifact after the output it came with, a tool result after its output and
  artifacts, a turn after all of it, and the closing event after the answer's end. An event with the
  stored entries follows each append, unless the answer was cancelled.
- **Provisional events:** the model's streamed events come as they arrive, before their reply is
  stored. If the call fails or the process dies first, the session holds none of that reply. A
  background task's end also comes before its items are stored.
- **Task ends:** a background task's end arrives as soon as the loop body is free, even while a
  model call or a tool runs. The turn cycle doesn't wait for the body to handle it.
- **Leaving the loop:** the host cancels the answer and its tasks by breaking out of the loop.
- **Once:** a sequence is ranged over once. A second range yields an error, and stores nothing.

A host adjusts a request or adds items before a model call with a `BeforeModel` hook, not through
the stream ([`hook`](#hook)). A child agent's events will nest in its parent's stream.

**Request controls.** The agent's configuration sets go-ai's `Reasoning`, `MaxOutputTokens`, and
`ParallelToolCalls` for every model call (go-ai `protocol/request.go:24-38`). A control left unset
is the endpoint's to choose. An answer has no overrides of its own: to change a control for one
answer, a host copies its `Agent` and changes the field. A reply cut off at its output limit fails
the answer with `ErrMaxOutputTokens`.

**The final tool.** A host whose answer must end in a tool call names that tool as the agent's final
tool, since a shape needed every time is constrained, not prompted (architecture
`principles/tool-call-reliability.md`). Every model call is then forced: it sends `tool_choice`
`required`, go-ai's `ToolChoiceRequired`, so the model must call a tool and still chooses which. The
answer ends once a call of the final tool succeeds.

With no final tool, every model call stays on `auto`. The agent never forces a single model call,
since a host that knows which tool it needs can run the tool itself.

**Refused forcing.** When the endpoint refuses a forced call, the answer fails, and the agent never
sends the request under `auto` instead. The error is `ErrForcingRefused` for the two refusals the
agent recognizes:

- go-ai's own, where the deployment's profile declares that it doesn't take `required`, as
  `NoToolChoiceRequired` does for Chat Completions (go-ai `679cc53`
  `format/completions/format.go:23-27`);
- Azure's error code `UnsupportedToolUse`, which Torii's `agent` alias returns while it overflows to
  Azure.

Any other refusal keeps the endpoint's own error, since a 400 can mean something else. Two known
refusals have no recorded reply to match: the newest Claude models refuse a forced `tool_choice`
(go-ai `context/next-minor.md:27-28`), and Anthropic's Messages API refuses one with extended
thinking (spike-harness-driver `8310e71` `docs/findings.md:526-531`).

**Reasoning.** Reasoning items stay in the session and are sent back with the calls they led to.
Encrypted reasoning is sent back unchanged (go-ai `protocol/item.go:183-222`).

**Failure handling.** go-ai's `Options.Retry`, on the host's client, resends a request before its
stream starts (go-ai `stream.go:45-47`). The agent itself repeats a model call for two causes:

- **A broken stream:** the stream dropped, ended early, or went silent. The agent sends the same
  request again.
- **A parse error at the server,** such as llama.cpp's HTTP 500 "does not match the expected
  peg-native format". The agent never resends the same request (spike-model-hosting `aac0764`
  `docs/findings/tool-reliability.md:440-443`). It adds a message saying the reply couldn't be
  parsed, which never enters the session. It doesn't force the call, since a text answer may be
  valid.

`MaxRepeats` limits the repeats of each model call, both causes together, and repeats don't count
toward the bound on model calls. A `Repeat` event comes before each one, so the host discards the
partial reply.

A reply cut off by the HTTP client's total timeout isn't repeated, since the repeat would meet the
same limit. [Requests](requests.md#the-idle-timeout) gives the idle timeout to set instead, and the
evidence for all of this.

**Durability.** An answer whose process died leaves its session unfinished: it holds a begin with no
end. The next answer continues from what is stored.

- **Settling:** the answer first settles each call with no output, ahead of any new input. A call
  whose tool never started is checked against policy as a new one is. While a call waits for a
  decision, only a resume goes on, and it settles the others in the same pass.
- **Collecting:** a call cut off as its tool ran has its result collected, in place of a rerun, when
  the tool's source is trusted and the tool has a `Collect` ([`tool`](#tool)). The rerun limit
  doesn't apply to it.
- **Replay safety:** any other call cut off as its tool ran is rerun only when the tool declares it
  replay-safe, the tool's source is trusted, and policy doesn't deny it now. One that isn't is never
  rerun: its output tells the model that the call was interrupted and may have run, and the model
  decides what to do.
- **The rerun limit:** the host sets the most times one call is rerun. The default is zero, which
  reruns none. It is counted per call from the stored starts, since the call's last stop, so it
  holds across processes. At the limit, the model is told how often the call was interrupted, and
  the answer goes on.
- **Nothing left to do:** when the final tool had succeeded, or the last reply was complete, the
  answer ends without calling the model. New input still reaches the model, unless the answer had
  calls to settle and the final tool had succeeded.

The harness can't tell a running answer from one that died, and it doesn't limit crashes outside a
tool. Both are left to the host. [Durability](durability.md) gives the evidence and the known
limits.

Pi Durable is the precedent: it stores a call's intent before the tool runs, and reruns only a tool
declared safe, up to a limit
([Harness kinds](harness-kinds.md#what-the-embedded-harness-takes-from-each)).

**Usage.** Each turn carries its model call's go-ai `Response.Usage` (`protocol/response.go:23-24`).
It counts the completed reply alone: what a reply discarded by a repeat used is unknown. The session
stores it with the reply. `AnswerEnd` carries the answer's totals by model, over its stops and the
processes that carried it on, its summaries and its hooks' requests included
([Compaction](compaction.md#usage)).

**Scratch.** The agent opens the session's scratch directory for each answer and gives it to each
tool call. [Scratch](#scratch) gives the rules.

**Child agents** (planned). Agents run recursively: a child agent is an agent.

- A child has a definition: its instructions, tools, model, and limits.
- A child is started, relayed to, and stopped.
- Children run under a running limit.
- A child whose call asks pauses alone, and its approvals surface through its parent's answer.
- In Mikoshi, a paused sub-agent holds no slot, and its parent and the other sub-agents go on
  (capstone-mikoshi `5d2e275` `domain/chat/doc.go:256-258`, `287-290`). Whether the harness keeps
  both is open.
- Each child runs on its own session (see [`session`](#session)).

### Mikoshi origin

The agent restructures Mikoshi's `Loop` (capstone-mikoshi `5d2e275` `sdk/agent/agent.go:168-219`)
and its `Run`, `Resume`, and `Await` (`agent.go:221-325`). The turn cycle is `loop`
(`agent.go:369-454`). The event stream replaces its callbacks `OnEvent`, `OnToolCall`,
`OnToolResult`, `OnWait`, `OnTaskEnd`, and `OnTurn` (`agent.go:202-218`). `Before`
(`agent.go:198-201`) became `hook`'s `BeforeModel` ([`hook`](#hook)). [The loop](loop.md) maps every
identifier and lists the behavior that differs.

Child agents come from Mikoshi's app, whose sub-agent tools `start_subagent`, `relay_to_subagent`,
and `stop_subagent` run under `MaxSubagents`, a paused sub-agent's calls surfacing through its
parent (`domain/chat/doc.go:35-38`, `238-372`). There a sub-agent runs fixed tools and starts no
sub-agent of its own; here a child has a definition and is an agent.

### Evidence and task

Evidence items 3 (the loop), 4 (request controls), 5 (failure handling), 7 (durability), 8
(compaction), 15 (images), 16 (sub-agents), and 19 (usage). Built by `foundation`; request controls
and failure handling by `requests`, answering over a stored session by `sessions`
([Sessions](sessions.md)), durability by `durability` ([Durability](durability.md)), naming calls by
entry and collecting a cut-off call's result by `toolkit` ([Toolkit](toolkit.md)), hooks and the
answer's start by `hooks` ([Hooks](hooks.md)), `Images` and the withheld signal by `tools`
([Images](images.md)), `Audio`, and the items of each hook stored before the next runs, by
`media-routing` ([Media](media.md)), loading media for each request, the missing note, and the
artifact event by `artifacts` ([Artifacts](artifacts.md)), compaction and usage totals by
`compaction` ([Compaction](compaction.md)), pins that an answer's input and a hook give by `skills`
([Skills](skills.md)), and child agents by `subagents`.

### Open questions

- Whether the child running limit is per parent or per session tree.
- Whether a paused child holds no slot, and whether its parent and the other children go on while
  it waits, as Mikoshi's do (Mikoshi origin).
- Whether a child also reaches its parent's scratch ([Scratch](#scratch)).
- What a child's definition holds. `skills`' rounds proposed plain data that a file can fill in: a
  name, a description, instructions, limits, and its tools, skills, and model as text, which the
  host resolves. Definitions would come from a source listed as each answer starts, and be named
  `source:agent`. Agent2Agent's task states are worth comparing with how a child starts, relays, and
  stops.

## session

### Responsibility

`session` owns a session's entries: the tree they form, its branches, forks, and child sessions, the
records that outlive an answer, the model's context rebuilt from the tree, the bytes of its images,
clips, and artifacts, and the session's scratch.

### Imports

The standard library, go-ai's `protocol` package, `policy`, `store`, and `store/jsonl`, whose blobs
are the default ones.

### Concepts and interfaces

**Entries.** A session is a store stream of its entries, `sessions/<id>`. An entry holds one of
ten things:

- **an item:** a message, a function call, a call's output, or a reasoning item, the only data the
  model is sent; it says whether it was given as an answer's input, and an output also names the
  entry of the call it answers, and the artifacts it came with, and says whether compaction never
  clears it;
- **a response:** one model call's token usage, the model that answered, and how long it took;
- **a usage:** the tokens of another request made for the answer, such as a summary's or a
  handoff's, and the model that answered;
- **a stop:** calls that wait, pending and suspended, each with its entry, and each pending one with
  its normalized arguments and the rule an "always" approval adds;
- **a begin:** an answer began;
- **a tool start:** a call's tool is about to run, with the call's entry, the arguments it runs
  with, and its run key;
- **an end:** an answer ended, and how;
- **a clearing:** old outputs that the model is sent a note in place of;
- **a checkpoint:** a summary, the first entry kept after it, and the scratch files present;
- **a pin:** an item that compaction leaves as it is, with a key and a version when a later pin may
  take its place.

Each entry has an id and a parent, the entry it follows; the first has none. An append's entries are
stored whole or not at all. `agent` stores each step of a turn in an append of its own
([`agent`](#agent)).

**The current branch.** The current branch is the path from a root to one entry: the last one
appended, unless a later record moves to another. A move is stored, so another process that opens
the session finds the same branch.

**Branch, fork, and child.** Three distinct terms:

- **Branch:** a new entry whose parent is an earlier entry, not the current leaf. A host moves to
  the earlier entry and appends. A branch stays inside its session, and the entries it leaves stay
  stored. Moving before the first entry starts a new root.
- **Fork:** a new session that names a parent session and an entry in it. It starts with a copy of
  the path to that entry and of the path's blobs, so it may be in another store and reads nothing of
  its parent. A copied entry is marked, so usage summed over sessions counts it once.
- **Child:** a new session that starts empty and names the call that started it. It lives under its
  parent's stream path, `sessions/<parent>/<child>`, which is how a parent's children are found, and
  starting one writes nothing to the parent's stream. A child agent's session is a child
  ([Child agents](#agent)).

**Open calls.** A call with no output is open, and the last entry about it on its path says how far
it got: the call alone, and it never started; a tool start, and it was cut off; a stop that lists
it, and it waits. A start, a stop, and an output name their call by entry, so calls that share a
call id, or are alike in everything, are told apart ([Sessions](sessions.md#naming-a-call)). The
model can't be sent a call with no output, so moving to or forking at an entry that would leave one
open and not waiting is refused.

**Unfinished answers.** A session is unfinished when its last answer began and hasn't ended. It is
read from the stream, not from the current branch: a move ends it, and a fork doesn't inherit it. An
answer that still runs and one whose process died read the same.

**Records that outlive an answer** (planned). Paused children and held results, a result not yet
delivered, are kept as records in the session, so a later answer picks them up ([`task`](#task)).

**Context.** The branch is rebuilt by walking up from the current leaf to the root, and holds every
entry whole. `session.Compacted` gives what the model is sent of it: the last checkpoint's summary
as one message in the user's role, then what is pinned from before the first entry it keeps, then
the items from that entry on, with a note in place of each cleared output. `session.Keyed` gives the
pin in force for each key on a branch. `compact` chooses what each of these entries names
([`compact`](#compact)).

**Reading.** A read starts after a `store` position, which each entry carries, so a host or a client
catches up on the entries appended since it last read, on every branch. It is as lazy as `store`'s
read, with no page size. A session also returns its current branch's last entry without copying the
branch.

**One writer at a time.** An open session holds the position it has seen. Once anything else
appends, its own appends fail with `store`'s conflict error, and the host opens the session again.

**Media.** `session.Media` lists the images and audio clips a branch holds, in its order, whether a
message or an output holds them. It numbers each kind from 1, and gives each one's entry and its
place there. It is the one numbering: `agent`'s notes, `media`'s calls, and a person reading the
thread all count the same way. A fork keeps its path's numbers, and another branch counts its own.

**Blobs.** The bytes of images, clips, and artifacts are store blobs, and an entry holds only a
reference to them, so an open session holds no media. An image or a clip is returned whole on
request, and an artifact is opened. `Sessions.Blobs` names the store. Unset, it is the file system,
`.artifacts` beside the scratch directories, whatever store holds the streams, and a host sets a
blob storage service explicitly. Each blob belongs to one entry of one session, so a delete or a
fork never has to ask who else uses it. An append puts its blobs before its records, so a crash
between the two leaves blobs that no entry names. [Sessions](sessions.md#images-clips-and-artifacts)
gives the keys, the errors, and the evidence.

**Artifacts.** An output's entry names the artifacts it came with, and `session.Artifacts` numbers
their versions along a branch ([`artifact`](#artifact)).

**Deleting.** Deleting a session deletes its descendants first, then its own stream, and each one's
scratch and blobs with it. Its forks stay. Repeating a delete that was interrupted finishes it. When
a session is deleted is the host's choice: retention policy is the host's ([`store`](#store)).

**Record kinds.** `session` owns the kinds of its records: a header that opens the stream and names
a fork's or a child's origin, the ten kinds of entry, and the move. A paused child and a held result
are planned. Each is versioned and upgraded on read, and stored data is never rewritten (store's
rule). The item is at version 6, which says which role saved an output's artifacts. Version 5 says
whether an item was an answer's input. Version 4 says whether an output is never cleared. Version 3
keeps the bytes of images and clips in blobs and names an output's artifacts, and before it an item
holds its images and clips inline. The pin is at version 2, which adds its key and version. The item
and the stop name calls by entry from version 2. Version 1 names none, and is read by the rule it was
stored under, which matches a stop's calls by value and an output's by call id.

**Scratch.** `session` makes, opens, and removes each session's scratch ([Scratch](#scratch)).

**Precedent.** Pi's session format keeps one entry per message, linked by `id` and `parentId`
(Pi 1.10.0 `docs/session-format.md:49-60`); a branch is a new child of an earlier entry, and the
leaf is the current position (`docs/session-format.md:209-222`). A fork starts from an entry
(Pi 1.10.0 `docs/rpc-commands.md:610-616`), and the session it makes names its `parentSession`,
though not the entry (`docs/session-format.md:72-76`). Context is built by walking from the
leaf to the root (`docs/session-format.md:224-248`). Pi's `get_entries` takes an entry id as a
`since` cursor (Pi 1.10.0 `docs/rpc-commands.md:689-717`). spike-harness-driver found those entry
ids stable across processes and `since` a working cursor (spike-harness-driver `8310e71`
`docs/findings.md:42-86`), and that reading every entry on each open calls for bounded reads
(`docs/findings.md:500-501`).

### Mikoshi origin

Mikoshi's `sdk/agent` `Store` holds whole turns: `Append` adds a `Turn` and `Items` reads the
session's items (capstone-mikoshi `5d2e275` `sdk/agent/agent.go:161-166`). Only Mikoshi's app
implements it ([`store`](#store)). A `Turn` holds a model call's input, output, tool outputs,
pending and suspended calls, usage, model, and duration (`agent.go:82-105`). `Turn` carries over to
`agent`, but a session stores item-level entries that form a tree. Mikoshi has no branch and no
fork.

Child sessions come from Mikoshi's app: a child session names its parent session, the call, and
the parent's turn holding it, and is deleted with its parent by cascade
(`domain/chat/doc.go:248-251`); the reclaimer never deletes a child session of its own
(`domain/chat/doc.go:21-24`).

### Evidence and task

Evidence items 6 ([Sessions](sessions.md)) and 7 ([Durability](durability.md)). Built by `sessions`;
the begin, tool start, and end entries, the open calls' states, and unfinished answers by
`durability`; the numbering of images and clips by `media-routing` ([Media](media.md)); blobs and
artifacts by `artifacts` ([Artifacts](artifacts.md)); the usage, clearing, checkpoint, and pin
entries by `compaction` ([Compaction](compaction.md)); a pin's key and version, and which items were
input, by `skills` ([Skills](skills.md)); and the role that saved an artifact by `artifact-edits`.

### Open questions

None.

## compact

### Responsibility

`compact` accounts for the tokens a session uses, and decides what to leave out of a context that
outgrows its model's window. It sends nothing and stores nothing itself: `agent` sends the summary's
requests and stores each choice, and `session` owns the entries and what the model is sent of them.

### Imports

The standard library, go-ai's `protocol` package, and `session`. `agent` imports `compact`.

### Concepts and interfaces

**The estimate.** How many tokens the next model call holds comes from the usage the last reply
reported, go-ai's `Response.Usage` (go-ai `679cc53` `protocol/response.go:23-24`, `Usage` at
`79-90`), and an estimate of what was stored since. Text counts as 4 characters a token, and images
and clips have rates of their own. Until a reply reports, and after a compaction, the whole call is
estimated. go-ai's `Tokenize` isn't used: vLLM's route counts one bare text, without the template,
the tools, or the images, and not every endpoint has it (go-ai `doc.go:29-34`, `tokenize.go:42-56`).

**The limit.** The host gives the model's window, how much of it to reserve for the reply, 16,384
tokens unless set, and how many of the newest tokens to keep, 20,000 unless set. A context past the
window less the reserve is compacted.

**Layers.** Compaction is recorded in the tree as entries, never as a rewrite, and each layer is
used only while the context is still past its limit:

1. **Clearing:** one entry names every old output that can be cleared. The model is sent a note in
   place of each, after its call.
2. **Summary checkpoints:** an entry holds a summary of what comes before the first entry it keeps,
   and lists the scratch files present when it was written, so the model can find them. The agent's
   own model writes it, from the history as text, in parts when the history is long.
3. **Clearing as a last resort:** old outputs the model hasn't read yet.

A branch from before either entry has the history whole, and a fork copies the entries on its path.

**Pinned entries.** A host pins an item with an entry in the session, or with an answer's input. A
trusted tool's result may pin its output, and a `BeforeModel` hook the items it adds. Neither layer
touches a pinned item: it follows each summary word for word. Once a later pin with the same key has
taken a pin's place, the next compaction treats the earlier item as any other. That alone doesn't
start one. The model pins nothing.

**Totals.** Usage is added up by model, for an answer or for a session over every branch, from the
response and usage entries. A fork's copies are left out, and so are a session's children.

**Scratch.** Compaction never removes scratch ([Scratch](#scratch)).

**Measurement.** The full history stays in the stream, so compaction can be measured against it:
the same session's context with and without compaction (evidence item 8).

**Precedent.** Pi's compaction entry holds a summary and a required `firstKeptEntryId`, and its
optional `details` list the files read and modified (Pi 1.10.0 `docs/session-format.md:123-137`).
Pi's context-edit entry targets one earlier entry and, with a null replacement, omits it from the
model's context while the raw history keeps it (`docs/session-format.md:139-147`).

[Compaction](compaction.md) gives the rules in full, the live run, and the known limits.

### Mikoshi origin

None. Mikoshi's `sdk/agent` at capstone-mikoshi `5d2e275` has no compaction: a session's items go
to the model whole, and a `Turn` only counts its usage (`sdk/agent/agent.go:99-100`).

### Evidence and task

Evidence items 8 (compaction) and 19 (usage). Built by `compaction` ([Compaction](compaction.md)),
and pins that replace one another by `skills` ([Skills](skills.md#pins-and-a-skill-that-changes));
to be measured in `compaction-measurement`.

### Open questions

None.

## hook

### Responsibility

`hook` holds what a host adds to each answer an agent runs: functions the agent calls at fixed
points of the answer, ahead of each model call and each compaction, and around each tool call. A
hook can add items, change what is sent, skip a compaction or write its summary, rewrite a call's
arguments, and replace a call's output, never past policy.

### Imports

The standard library and go-ai's `protocol` package. Its depguard rule in `.golangci.yml` fails
the check on any other import. `agent` imports `hook`.

### Concepts and interfaces

**Hooks.** `hook.Hooks` is one set of hooks: four function fields, each optional, a nil one doing
nothing. `agent.Agent.Hooks` lists the sets that every answer of the agent calls, `Run`'s,
`Resume`'s, and `Await`'s alike. An answer that needs other hooks runs on a copy of the `Agent`.

**The points.** An answer has four:

- `BeforeModel`, ahead of each model call;
- `BeforeCompact`, ahead of each compaction, and so ahead of that model call's `BeforeModel`;
- `BeforeTool`, ahead of a new function call's tool lookup, its `Normalize`, and the policy's check;
- `AfterTool`, before each output the answer stores for a function call is stored.

**What each may change.**

- `BeforeModel` gets the model call's place in the answer, from 1, and a copy of the request the
  call will send, its images and clips already moved or withheld ([`agent`](#agent)). What comes
  ahead of it is stored when it runs: the items of the tasks that ended, on the first call the
  answer's input, and the items of the sets before it. So it may read the open session, which
  returns every image and clip whole, but must not append to it. It returns a `hook.Added`: items,
  pins of any of them, and the usage of each request it sent to a model itself. They are stored in
  one append before the next set runs. A change it makes to the request, such as its model,
  instructions, or tools, is sent but never stored, and holds for that model call and its repeats
  alone. With a final tool, the agent sets `tool_choice` after the hooks, so the call still requires
  a tool call. No hook sees or changes a reply.
- `BeforeCompact` gets the layer, the items that would leave the context, and the estimate and the
  limit. It may skip the compaction for this model call, or supply the summary's text, for which no
  request is then sent. It must not append to the session either.
- `BeforeTool` gets the call as the model made it and its arguments, which it may rewrite. The
  tool's `Normalize`, the policy, the stored `ToolStart`, and the run take the rewrite, while the
  stored reply keeps the model's own arguments. A call that runs with the arguments its session
  stored, as an approved, rerun, or collected call does, isn't given to it again.
- `AfterTool` gets the call and the output so far, which it may replace: the output of a tool's run
  or collect, or of a call refused, denied, or found interrupted. The replacement is stored, sent,
  and carried by the `ToolResult` event, and the call's success is still the run's. The images in a
  replacement aren't checked again. The output already has the line about each artifact, and the
  artifacts are stored whatever the hook leaves of it. It isn't given the outputs that close an
  answer that fails or is cancelled.

**Order.** At each point the agent calls the field of each set in list order, and each sees what the
set before it changed: the arguments or the output it left, or the request with its edits and items.
A `BeforeModel` that reads the session finds the items of the sets before it there too. An answer
calls its hooks one at a time, on the goroutine that runs it, never two at once.

**Never past policy.** It holds by construction, with no check to make: no hook returns an effect,
and none runs between the policy's decision and the tool's run. A `BeforeTool` rewrite is checked as
the model's own arguments are, so a rewrite the policy denies is denied, and one it asks about waits
and runs as stored once approved. An `AfterTool` replacement changes only the output, and doesn't
run a denied or asked call. A host that tightens an effect, such as turning an allow into an ask,
wraps its `policy.Policy`, with `policy.Func` for instance.

**A hook's own work.** Policy decides the calls a model makes. It doesn't check what a hook does
itself, which is the host's own code. A `BeforeModel` hook can do work and return it as calls with
their outputs, which the model then reads as its own history. Policy isn't asked about them, and no
`ToolStart` is stored. Such a call's id starts `handoff_` from `media` and `reload_` from `skill`,
and `choice_` when `Answer.Choose` made it, and its output's `session.Item.Answers` is empty. The
host opts into that work when it gives the agent the hook. `media` works this way: naming a vision
or an audio model is the host's permission to send it a session's images or clips
([`media`](#media)). `skill`'s hook asks the policy itself before it loads a changed skill again
([`skill`](#skill)).

**Errors.** A hook's error ends the answer as a failure, wrapped with the hook's place in the list,
its point, and the model call's place or the tool's name, and for a compaction its layer too. A
`BeforeModel` that fails, panics, or is cancelled adds none of its own items, pins, or usage, and
everything stored before it ran stays, so the next answer sends it. Returned calls with no output
among the same items fail the answer too, and so does a pin that isn't allowed. A tool-call hook's
error stores no output for its call, and the answer closes the call as it closes any open call when
it fails: failed and maybe run when its tool ran, and not run otherwise. A hook's panic is handled
as a tool's is: the failed end is stored, and the panic is raised again.

**Observers.** The event stream is the observer ([`agent`](#agent)): a host watches an answer by
ranging over its events, and `hook` has no observer of its own. `agent.AnswerStart` is the first
event of every answer that begins. An answer's start, its resume, its stop, its end, and an error
have no interceptor; the events report them.

**Points to come.** `subagents` adds its own, at a child agent's start and end.

### Mikoshi origin

Mikoshi's `Loop` has two callbacks that change an answer: `Before` returns items to add ahead of
each model call, and an error from it or from `OnTurn` ends the answer (capstone-mikoshi `5d2e275`
`sdk/agent/agent.go:198-201`, `216-218`). `Before` became `BeforeModel`, which may also change the
request. `agent`'s event stream replaces `OnTurn` and the observing callbacks ([`agent`](#agent)): a
host ends the answer by leaving its loop.

### Evidence and task

Evidence item 13 (hooks). Built by `hooks` ([Hooks](hooks.md)); storing each hook's items before the
next runs, and reading the open session, by `media-routing` ([Media](media.md)); `BeforeCompact` and
a hook's usage by `compaction` ([Compaction](compaction.md)); a hook's pins by `skills`
([Skills](skills.md)).

## skill

### Responsibility

The `skill` module gives an agent skills, instructions for one kind of work in the Agent Skills
format. It lists them from the sources a host names, gives the model the tools that load and read
them, loads a changed one again, and keeps the copies that scripts run from.
[skill/doc.go](../skill/doc.go) and the doc comments of `Source`, `Meta`, `Named`, `Options`,
`Library.List`, and `Answer` give the exact contracts.

### Imports

The standard library, go-ai's `protocol` package, `go.yaml.in/yaml/v4`, and the base module's
`hook`, `policy`, `session`, `tool`, and `internal/filetext`. Its own package `skill/frontmatter`,
which decodes the YAML at the head of a Markdown file, imports the standard library and
`go.yaml.in/yaml/v4` alone, and `agent-files` is to read agents' profiles with it. The YAML library
is why `skill` is a nested module and not in the base. It takes the base module through `go.work`
while the harness is unpublished.

### Concepts and interfaces

**Format.** A skill is a directory that holds a `SKILL.md`, as Agent Skills specifies. A fault in
one is reported to the host and never stops the others.

**Sources.** A source lists its skills and opens one as an `fs.FS`. `skill.FS` is the source of any
`fs.FS`, such as an embedded tree, and `skill.Dir` of a directory on disk. A host writes others.
spike-harness-driver read skills this way, a database's rows served as an `fs.FS` to its catalog
unchanged (spike-harness-driver `8310e71` `docs/findings.md:507-510`).

**Names.** A host names each source, and a skill's full name is `source:skill`. So sources are never
layered: two skills with one name are both there, and no source hides another's. Pi's own discovery
lets a nearer skill of a name override a farther one, and its `--skills` flag treats a shared name
as an error (`docs/findings.md:511-512`). A source may also have a vendor, for the host's
configuration and the cache's path alone.

**One answer.** A `Library` is a host's sources. `Library.Answer` lists them again for each answer,
and returns instructions that hold the catalog, a tool source, and a hook. A source that fails
leaves the others, and the model is told that its skills are unavailable.

**Who may run a skill.** The skill's own frontmatter says whether only people or only the model may
run it. The model is told nothing of a people-only skill until a person chooses it, though a tool
that can reach its files can still read them. `Library.List` gives every skill with its marks,
outside any answer, for a host to show people.

**The tools.** `skill_list` pages through the catalog, `skill_load` loads a skill's text, and
`skill_read` reads the rest of a long one and its other files. Policy decides each call by the
skill's full name. The module runs no script: a load gives each script's path, for the host's
command tool.

**Pins.** A load pins its output with the skill's name as the key, and its version. So a loaded
skill passes each compaction word for word, and a later load takes the earlier one's place
([`compact`](#compact)).

**A changed skill.** When a loaded skill has changed, the hook loads it again, after a person's next
message and ahead of the answer's first model call. An answer that goes on without a new message
keeps the versions it has. Policy is asked, and a deny stops the load.

**The cache.** A skill that isn't on disk is copied whole when it is first loaded, under its vendor,
source, name, and SHA-256, in the user's cache directory unless the host names another. Each use
checks the copy. The host keeps the cache outside every place that a command may write, as
`toolkit`'s default permissions do, so no command can change what a later one runs.

**Resumed sessions.** A session's history names the directory a skill ran from, so that has to
outlive the process: spike-harness-driver's resumed session re-read its skill at the path in its
history (`docs/findings.md:54-57`). Here the copy of a version stays while sessions use it. A copy
that is gone is made again at the same path if its source still has that version, and otherwise the
model is told to load the skill again.

**A person's choice.** `Answer.Choose` returns a message and the load of the skill chosen for it,
which the host gives as an answer's input, or from its own `BeforeModel` hook for a message that
waited. The host decides how a person chooses. The skill's text is sent as written, and a line says
that `$ARGUMENTS` in it means the message. A host that tells a choice from the model's own call,
as the lab does to label a message, matches the `choice_` that the call's id starts with. `answer`
is to weigh exporting a way to tell.

[Skills](skills.md) gives the rules in full, how to write a skill, how the related standards
compare, the live runs, and the known limits. Skills over MCP are to come as a source, through the
`mcp` module ([`mcp`](#mcp)).

### Mikoshi origin

None. capstone-mikoshi `5d2e275` has no skills.

### Evidence and task

Evidence item 11 ([Skills](skills.md)). `skills` built the module, and `skill-commands` added who
may run a skill, `Library.List`, and the line on `$ARGUMENTS`. `mcp-extensions` is to add Skills
over MCP.

### Open questions

[`mcp`](#mcp) has the question of how a skill from an MCP server is approved. One other is open:

- **Several skills from one message, named anywhere in it.** A message has one skill now, chosen at
  its start. Three surfaces already hold a list: the `skills` of the lab's message, the `chosen` of
  `sl-composer`, and the `labels` of an item in `sl-chat-thread`. The lab and `sl-composer` each
  accept at most one skill in theirs. `Answer.Choose` takes one name, and nothing records where in
  the text a skill was named. The task `skill-mentions` is planned for this.

## artifact

### Responsibility

An artifact is a named file saved in the session, for a person to open or edit, or a later turn to
revise. `tool` holds what a tool saves and reads, `session` stores and numbers it, `agent`
ties the two together, and `toolkit` gives a model the tools. The `artifact` package holds the types
of artifact a host registers, and saves a person's edit or copy.
[artifact/doc.go](../artifact/doc.go) and the doc comments of `Type`, `Types`, `SaveEdit`, and
`SaveCopy` give the exact contracts.

### Imports

The standard library, go-ai's `protocol` package, and the base module's `session`, `store`, and
`internal/filetext`. Saving a person's edit or copy needs `session` and `store`. `toolkit`,
`documents`, and a host import it. `tool`, `session`, and `agent` don't, and know no types.

### Concepts and interfaces

**Creating one.** In an answer, only a tool creates an artifact, in its result: a name, a media
type, and bytes. `agent` stores it in one append with the call's output. The model reads a line that
names the artifact, its version, its type, and its size, and never the bytes.

**A person's edit or copy.** `SaveEdit` checks an edit by its type, refuses one that didn't begin
from the newest version, and stores it as the next. `SaveCopy` stores any version of the current
branch under a new name, so an older version is copied and never edited in place. Each is stored as
a `save_artifact` call and its output, whose text says that the person saved the file and tells the
model to restore it. Both are refused while an answer is unfinished or a call has no output, and the
host keeps them from overlapping a running answer. [Artifacts](artifacts.md#a-persons-edit-or-copy)
gives the rules.

**Types.** An artifact is stored with any valid media type its tool gives. A host can register types,
and each gives one media type its rules: a name suffix, a line that tells a model how to make a file,
a check, and a way to show a file as an HTML page. The host gives the same list to `save_artifact`
and to whatever shows the files. `save_artifact` finds a file's type from the media type the model
gives and the file's name. A file of no registered type is saved unchecked and shown by its media
type alone. [Artifacts](artifacts.md#types) gives the rules, and [Adding a
type](artifacts.md#adding-a-type) shows a host's own.

**Checks.** `save_artifact` runs the type's check on each save. A refusal saves nothing and tells
the model what to fix. A note advises the model about a file that is saved. Another tool's artifact
is stored unchecked.

**Showing.** The type's Go code makes the page, and a viewer shows it in a sealed frame, as it shows
any page a model wrote. A host makes the page at each opening and stores none, so a better drawing
reaches old files.

**Versions.** Saving a name again on a branch makes its next version. The branch is the only record
of the versions, so branches and forks each number their own. A listed version has the role that saved
it, the user's or the assistant's.

**The artifact event.** `ArtifactSaved` follows the append of the output and precedes the call's
result, once per artifact ([`agent`](#agent)).

**Storage.** The bytes are a store blob ([`session`](#session), "Blobs"). An artifact is deleted
with its session, and a fork has its own copies.

**Reading one.** A host lists a branch's artifacts and opens any version. So does any tool, through
its call.

**Rejected:** an id for each artifact, a host call that creates one for anything but a person's edit
or copy, and artifacts kept past their session. For types: types inside `toolkit`, checks on every
tool's artifact, and a renderer that each client registers. For a person's edit: a file on the
person's message, an entry kind of its own, a mark in the call's id in place of the stored role, a
write into scratch, and the changed text in what the model is told.

**Several people can't edit one artifact live.** That would need a merged document beside the
append-only session, with its own storage, deletion, and fork rules, and a known identity for each
person. Go has no tagged library that merges such documents. [Claude's
artifacts](https://claude.com/features/artifacts) were the reference.

### Mikoshi origin

None in `sdk/agent`. Mikoshi's app keeps file bytes in go-storage under content-addressed keys,
with a database row as their authority (capstone-mikoshi `5d2e275`
`domain/items/storage.go:18`, `30-38`).

### Evidence and task

Evidence item 18 ([Artifacts](artifacts.md)). Built by `artifacts`, the types by `artifact-types`,
and a person's edit and copy by `artifact-edits`.

### Open questions

- **Whether `save_artifact` guards a person's edit,** by refusing a save over a person's version
  that the model hasn't restored. Of the two edits lost in [the live
  runs](artifacts.md#the-live-runs-with-a-persons-edit), it would have saved one. In the other the
  model restored the file and still undid the edit. Telling the model to keep what the person
  changed is untried.
- **Whether the whiteboard's check notes a weak layout,** such as nodes that overlap. [The live
  run](artifacts.md#how-the-boards-look) had four weak boards of five.

## mcp

### Responsibility

The `mcp` module is the harness's MCP client: it brings an MCP server's tools, resources, prompts,
and skills to an agent, and carries the extensions the harness adds.

### Imports

Set by `mcp`. The module is built on modelcontextprotocol/go-sdk.

### Concepts and interfaces

**Base packages.** The module builds on `tool`, as a tool source with declared facts; on `policy`,
whose ask answers elicitation; and on `skill`, for Skills over MCP.

**Transports.** The module connects over stdio and streamable HTTP, through go-sdk's command and
streamable client transports (go-sdk v1.9.0 `mcp/cmd.go:20`, `mcp/streamable.go:2158`). A server
started over stdio is a process, and its isolation is the environment's
([Constraints](#constraints)).

**Features.**

- **Tools:** a server's tools are a tool source ([`tool`](#tool)).
- **Resources and prompts:** what a server offers besides tools.
- **Elicitation:** a server's request for input goes through policy's ask, so a person answers it
  ([`policy`](#policy)). go-sdk takes it through a client's elicitation handler
  (`mcp/client.go:123-130`).

**Annotations as hints.** A tool's MCP annotations map to its declared facts as hints:
`readOnlyHint` to read-only, `destructiveHint` to destructive. go-sdk documents every annotation as
a hint, never to base a tool-use decision on when the server isn't trusted (go-sdk v1.9.0
`mcp/protocol.go:2057-2092`). A host gives the source of a server it doesn't trust as untrusted
([`tool`](#tool)), and policy allows nothing on a hint.

**The extension seam.** The module takes MCP extensions through a seam of its own. Two come
through it:

- **Tasks,** polyfilled by the harness. go-sdk lists Tasks as future experimental work
  (`ROADMAP.md:26-28`).
- **Skills over MCP,** served to `skill`'s catalog ([`skill`](#skill)).

**Left out.** The module leaves out MCP Apps, sampling, and roots.

### Mikoshi origin

None. capstone-mikoshi `5d2e275` has no MCP client.

### Evidence and task

Evidence item 12 (MCP). Built by `mcp`; the extension seam, Tasks, and Skills over MCP by
`mcp-extensions`.

### Open questions

- Whether a host that trusts a server needs more than to give the server's source as trusted, which
  makes its annotations facts ([`tool`](#tool)).
- Whether a trusted server's `idempotentHint` maps to replay-safe. An untrusted server's never
  allows a rerun, since `agent` reruns only a trusted source's calls ([`agent`](#agent)).
- How resources and prompts reach the model or the host.
- How the Tasks polyfill relates to `task`'s background tasks.
- What MCP's 2026-07-28 version, and go-sdk v1.9.1 where this section cites v1.9.0, change here. The
  version drops the handshake and protocol sessions, and elicitation is a reply the client answers
  by retrying. Tasks is a final extension in it (SEP-2663), to follow in place of a polyfill.
- How a skill from an MCP server (SEP-2640) is approved. A person approves each skill before any
  command runs while following it, and a change revokes the approval, so such a skill can't be
  reloaded unasked, which may need a setting for each source. The approval could be checked in
  `skill`'s `Library.settle`, where every copy starts. A host supports 512 files and 16 MiB a skill.
  go-sdk v1.9.1 doesn't have the extension yet.
- How a server is called with the identity of the agent's user.

## toolkit

### Responsibility

The `toolkit` module holds the standard tools a host can give an agent: six file tools, an image
tool, two artifact tools, and a command tool, all held to one set of permissions.
[toolkit/doc.go](../toolkit/doc.go) and the doc comments of `Permissions`, `Files`, `View`,
`Artifacts`, and `Command` give the exact contracts.

The toolkit isn't a container. It limits what its own tools reach. The host program itself still runs
unconfined, with every permission its user has.

### Imports

The standard library, go-ai's `protocol` package, for the image in `fs_view`'s result, the base
module's `artifact`, `tool`, `task`, and `internal/filetext`, which pages a text file for `skill`
too, and its own `internal/sandbox`, which imports `golang.org/x/sys/unix`. The module takes the
base module through `go.work` while the harness is unpublished.

### Concepts and interfaces

**Permissions.** A host gives the toolkit one `Permissions` value, which governs the file tools, the
image tool, the artifact tools, and the commands alike:

- **Restrict:** places no tool may read, write, or delete, beyond those always restricted: known
  credential locations (`Credentials`), `~/agent`, and the directory that holds the session's
  scratch beside the other sessions'. Restrict wins over Write.
- **Write:** directories the tools may write and delete in, beyond the session's scratch.
- **Network:** whether a command may open internet sockets. It is off by default.
- **Env:** the names of host variables a command gets beyond a basic environment.

Reads are open everywhere else. The toolkit is a source, so one `Permissions` holds every agent and
session the host gives it to. The kernel can't confine a host's own Go functions, so the permissions
belong to the toolkit, not to the agent.

**The file tools.** `fs_read`, `fs_list`, `fs_search`, `fs_write`, `fs_edit`, and `fs_delete` are
Go code and need no installed program. A relative path is in the session's scratch. A tool walks a
path one name at a time from a directory it holds open, resolves each link itself, and confirms that
what it opened is what it judged. A link therefore can't lead past a permission, even one swapped in
during the call. A restricted place is matched by path and by file identity. The tools run in the
host's process, so they refuse `/proc` and `/dev/fd`. The first three declare that they are
read-only and replay-safe, and the others that they are confined.

**The image tool.** `fs_view` shows the model a PNG, JPEG, GIF, or WebP file, typed by its bytes. It
takes a path as the file tools do, and declares that it is read-only and replay-safe. `Toolkit.View`
returns it apart from `Files`, so a host can give it only to agents that can use an image: their
model takes images, or `media` has them described ([`media`](#media)). A file of at most 5 MiB is
sent unchanged. A larger PNG or JPEG is shrunk to fit, with the standard library alone, and a larger
GIF or WebP is refused. [Images](images.md#fs_view) gives its rules.

**The artifact tools.** `save_artifact` saves a file the permissions let it read, of at most 32 MiB,
as the next version of an artifact. `restore_artifact` writes a version back into the session's
scratch, and nowhere else. `Toolkit.Artifacts` returns both apart from `Files`, and takes the types
the host registers ([`artifact`](#artifact)). `save_artifact`'s description gives the model each
type's line, and a save finds the file's type and runs its check. Both tools are confined, and only
`save_artifact` is replay-safe.
[Artifacts](artifacts.md#revising-an-artifact) gives their rules.

**The command tool.** `run_command` runs a command in bash, or sh, exactly as the model wrote it. The
command starts in the session's scratch, with a basic environment and the variables `Env` names, and
its temporary files and caches go to scratch too. A call waits up to 120 seconds, or as long as the
model asks, up to 600. A command still running then goes on, and the result names its log. Long
output is shortened to its start and end, and the full log is kept. With the network off, the tool
declares that it is confined, so policy's default allows it; with the network on, policy's default
asks.

**How the kernel holds a command.** Landlock limits files, signals, and access to other processes, and a
system-call filter limits sockets and a few other kernel interfaces. Both hold the command and
everything it starts, for good. They need Linux 6.12 or later, on amd64 or arm64. Where the kernel
can't apply them, `Command` fails with the reason, and there is no unconfined fallback.

**The supervisor.** Each command runs under a supervisor, a process forked directly from the host
without running another program. It reaps the command's descendants, stops all of them as the
answer ends, and records the result in a file beside the sessions' scratch directories, where no tool
reaches. It outlives the host, so a command goes on when the host dies. The next answer then collects
its result through the tool's `Collect`, and never starts the command again. [Toolkit](toolkit.md)
gives what this costs and why the other ways were rejected.

**Stopping.** The tool registers a `task.Cleanup` before it starts a command, so every command an answer
started, and everything it started, is stopped before the answer stores its end.

### Mikoshi origin

None carries over. Mikoshi's app tools search, read, extract, and save within its own contexts, bound
to its domain (capstone-mikoshi `5d2e275` `domain/chat/tools.go:112-162`); it has no scratch and no
command tool. spike-harness-driver left the environment open: command tools inherited the service's
whole environment, provider keys included (spike-harness-driver `8310e71` `docs/findings.md:513-514`).

### Evidence and task

Evidence items 10 (the standard toolset), 15 (images), and 18 (artifacts). Built by `toolkit`
([Toolkit](toolkit.md)), `fs_view` by `tools` ([Images](images.md)), the artifact tools by
`artifacts`, and their types by `artifact-types` ([Artifacts](artifacts.md)). The command tool alone
against the full toolkit is measured by `toolkit-measurement`.

### Open questions

- Whether a child agent's toolkit starts with its parent's permissions and can only narrow them, which
  `subagents` settles.
- Memory, CPU, and disk limits, and sandboxes for macOS and Windows, which no task covers yet.

## media

### Responsibility

The `media` module hands what an agent's model can't take to a model that can. Ahead of each model
call, it has a vision model describe the images and an audio model transcribe the clips, and stores
each result as a tool call and its output. [media/doc.go](../media/doc.go) and the doc comment of
`Models.Answer` give the exact contracts.

### Imports

The standard library, go-ai and its `protocol` package, docproc's `audio` package, docinfer's `join`
package, and the base module's `hook`, `session`, and `tool`. docproc and docinfer need Go 1.27.4,
so the module does too. It takes the base module through `go.work` while the harness is unpublished.

### Concepts and interfaces

**A capability model.** A host names a vision model, an audio model, or both, each with its own
go-ai client. Naming one is the host's permission to send it every image, or every clip, of a
session whose own model takes none. Policy isn't asked ([`hook`](#hook), "A hook's own work").

**One answer.** `Models.Answer` takes the answer's session and what its model takes, and returns a
`BeforeModel` hook and a tool source for that answer alone. The host puts the hook after any other
that adds items, so their media is handed over ahead of the same model call.

**The handoff.** The hook reads the session's current branch. It loads and sends each image and clip
that no later call there names to its capability model, and returns the calls and their outputs,
with the usage of each reply, which the session's totals count. An image or a clip that a checkpoint
has summarized isn't handed over, unless a pin in force keeps it, and the model can still ask about
it. The branch is the only record of what was handed over, so a later answer, a fork, and a session
that changes models need no other. The text model reads a tool call and its output, which every
format carries, so it needs no support for media.

**The question.** Vision is asked to describe the image and transcribe its text, with the person's
message as the guide to what matters. The stored call holds the question.

**The tools.** `describe_image` and `transcribe_audio` let the agent's model ask again: its own
question about an image, or a second try at a clip. They declare that they are read-only and
replay-safe and that compaction keeps their outputs, and policy decides their calls as any other's.
The tokens of these calls aren't counted.

**Long clips.** 16 kHz mono PCM longer than 30 seconds is cut into windows at its silences, and the
transcripts of the windows are joined. Any other clip is sent whole, and its transcript says what
may not be covered.

**Limits.** An answer sends at most 4 requests at once, and each has 2 minutes. A request that fails
is the error output of its own call, and a cancel stores nothing of the handoff, which the next
answer repeats.

[Media](media.md) gives the question, the limits, and the errors in full, with their evidence.

### Mikoshi origin

None. Mikoshi's `sdk/agent` (capstone-mikoshi `5d2e275`) has no images and no clips.

### Evidence and task

Evidence item 15 (images). Built by `media-routing` ([Media](media.md)); a handoff's usage, and what
a checkpoint does to it, by `compaction` ([Compaction](compaction.md)).

### Open questions

None.

## blob

### Responsibility

The `blob` module implements store blobs on go-storage, over any go-storage client.
[blob/doc.go](../blob/doc.go) and the doc comments of `New` and `Blobs` give the exact contracts.

### Imports

The module imports the standard library, the base module's `store`, and go-storage's base package.
It imports no provider: the host constructs the client and selects its provider. Its tests add
`storetest`, go-storage's `storagetest`, and its `s3` provider. The module takes the base module
through `go.work` while the harness is unpublished.

### Concepts and interfaces

**Base packages.** The module builds on `store`, implementing its blobs ([`store`](#store)).

**Blobs only.** go-storage's standard tier has five object operations and no conditional writes
(go-storage `6a23062` `doc.go:11-14`): it puts, reads, and deletes immutable blobs, and has no
append to host streams. A host pairs `blob` with a stream backend.

**The constructor.** `blob.New(client storage.Client) *blob.Blobs` returns a `store.Blobs` over the
client: a started `storage.Store`, a provider's client, or `storagetest`'s Fake. The host owns the
client's lifecycle, and `Blobs` never starts or shuts it down. `New` panics on a nil client.

**Keys.** A blob is the object under the key its caller gives, exactly as given, with no prefix. A
caller that wants content-addressed keys, as Mikoshi's are, gives those. Each call checks the key
with `store.ValidateName`, and then its context, before the client sees it. `Put` declares no size
and takes the default content type, and a second `Put` of a key replaces the blob.

**Errors.**

- A key `store` refuses fails with an error matching `store.ErrInvalidName`, and a done context
  with one matching the context's.
- `Open` of a missing blob fails with an error matching both `store.ErrNotFound` and
  `storage.ErrNotFound`.
- Every other error the client returns passes through, still matchable, such as
  `storage.ErrUnavailable` during an outage and `storage.ErrNotReady` from a `storage.Store` not
  yet started.

**Conformance.** The module passes the store conformance suite over go-storage's Fake, bare and in a
started `storage.Store`, in `mise run check`, and over SeaweedFS's S3 gateway in `mise run
acceptance` ([Sessions](sessions.md#the-blob-backend)).

### Mikoshi origin

Mikoshi's app keeps file bytes in go-storage under content-addressed keys (capstone-mikoshi
`5d2e275` `domain/items/storage.go:18`, `30-38`). It stores no session there.

### Evidence and task

Evidence item 6 (sessions). Built by `store-blob` ([Sessions](sessions.md#the-blob-backend)).

### Open questions

None.

## postgres

### Responsibility

The `postgres` module implements store streams in PostgreSQL, through the sqlate session a host
wraps over its pool. [postgres/doc.go](../postgres/doc.go) and the doc comments of `New`, `Streams`,
and `Migrations` give the exact contracts.

### Imports

The module imports the standard library, the base module's `store`, and sqlate's base module with
its `migrate` and `query` packages. It imports no go-database package, dialect, or driver outside
its tests: the host opens the pool, wraps it with `sqlate.Wrap` and its engine's dialect, and owns
its lifecycle. Its tests add `storetest`, sqlate's `sqltest`, its `postgres` dialect and `pgtest`,
and go-database with its `postgres` provider. The module takes the base module through `go.work`
while the harness is unpublished.

### Concepts and interfaces

**Base packages.** The module builds on `store`, implementing its streams ([`store`](#store)). A
host pairs it with a blob backend, such as `blob`.

**The constructor.** `postgres.New(db *sqlate.DB) *postgres.Streams` returns a `store.Streams` over
the session. The session's database must have the module's migration set applied. `New` does no
I/O, and `Streams` never closes the session. `New` panics on a nil session.

**Migrations and schema.** `Migrations` returns the set named `Source`, `"harness"`, recorded in its
own history table, `harness_schema_version`. The host declares it beneath its own set in
`migrate.New` (go-database's rule, in `store`'s Backends). The set creates two tables:

- `harness_stream` holds a row for each stream that holds a record: its name, a `text` primary key
  under `COLLATE "C"`, and its position, the count of its records.
- `harness_record` holds a row for each record, keyed on stream and position, with its kind,
  version, and payload. A foreign key to the stream's row cascades on delete, so deleting a stream's
  row deletes its records.

A payload is `json`, which keeps its text as appended, `\u0000` included, where `jsonb` refuses it.
Names compare in byte order under the `"C"` collation. The database must be UTF-8. Every object the
set creates is prefixed `harness_`, and the tables are created in the session's schema: a host that
wants them apart from its own sets `search_path`.

**Append.** An append of records runs in one transaction, so a batch is stored whole or not at all.
It first claims the expected position on the stream's row. At position 0 it inserts the row, and
otherwise it moves the row's position from the expected one to the new end. A stream at another
position changes no row, and the append fails with a conflict. The append then inserts the records.
An append of no records reads the stream's position and opens no transaction.

**Errors.**

- A name `store` refuses fails with an error matching `store.ErrInvalidName`, an invalid record with
  one matching `store.ErrInvalidRecord`, and a done context with one matching the context's, before
  any query.
- Any unique violation during an append matches `store.ErrConflict` and keeps sqlate's error, so it
  matches `sqlate.ErrUniqueViolation` too. This covers two first appends to one stream that race:
  the second fails on the stream table's key.
- Every other error the session returns passes through, still matchable, such as
  `sqlate.ErrConnectionFailed` when the connection fails or can't be had.
- No call fails because a stream is missing: `Read` of a missing stream yields nothing, and `Delete`
  of one changes nothing.

**Paging.** `Read` fixes the stream's end with one query when its range starts, then reads the
records up to it in pages of 256. `List` reads the names in the byte-order range from the prefix up
to the prefix followed by a byte above the name alphabet, in pages of 256 after the last name read.
A prefix no valid name can start with lists nothing, without a query. A stream deleted and
recreated during a paged `Read` may yield the new stream's records after the old one's, so a host
is safest not reusing a stream's name.

**Connections.** Each query borrows a connection from the host's pool and releases it when the
query ends. A page is read whole and its rows closed before the loop body runs, so a range holds no
connection while its caller works.

**Indexes.** The set creates no index beyond its primary keys: `harness_stream`'s on the name, in
the byte order of `List`'s range, and `harness_record`'s on stream and position, the order `Read`
pages in.

**Conformance.** The module's own tests run over sqlate's scripted driver in `mise run check`. The
store conformance suite runs against PostgreSQL in `mise run acceptance`, over a pool from sqlate's
`pgtest` and over one built through go-database's `postgres` provider
([Sessions](sessions.md#the-postgresql-backend)).

### Mikoshi origin

Mikoshi's app stores turns in PostgreSQL as `sdk/agent`'s `Store` (capstone-mikoshi `5d2e275`
`domain/chat/doc.go:8-10`), one row per turn with a primary key on session and sequence
(`data/migrations/0016_chat_turn.up.sql:6-15`). Here a row is a record, and the key is on stream
and position.

### Evidence and task

Evidence item 6 (sessions). Built by `store-postgres`
([Sessions](sessions.md#the-postgresql-backend)); measured against JSONL in `store-measurement`
([Store measurement](store-measurement.md)).

### Open questions

None.

## documents

### Responsibility

The `documents` module holds the artifact types of two documents a model writes as text: a slide
deck in Markdown, in the package `documents/slides`, and a whiteboard in JSON Canvas 1.0, in
`documents/canvas`. The doc comments of [`slides.Type`](../documents/slides/slides.go) and
[`canvas.Type`](../documents/canvas/canvas.go) give the exact contracts. It also holds the look the
two share, and the palette a host may give them, in `documents/palette`.

### Imports

Set by `artifact-types`. The standard library, goldmark, and the base module's `artifact` and
`internal/filetext`. `documents/palette` imports nothing. Only the module's own `internal/markdown`
imports goldmark, which the base module may not import, so `documents` is a nested module. It takes
the base module through `go.work` while the harness is unpublished.

### Concepts and interfaces

**One function each.** Each type's package exports only `Type`, which takes a palette and returns an
`artifact.Type`, or an error that names a color it can't use. A host registers either, both, or
neither.

**One reading.** A type's `Check` and `Show` read the file with the same code, so a file that passes
the check can be shown.

**Untrusted files.** A model writes them, so HTML in their Markdown shows as text, only web and mail
links work, and only `data:` images show. The page has no script and loads nothing. Limits on the
Markdown bound the time and memory of drawing it.

**The slide deck.** Its slides show one under another. `slides-present` is planned to add one slide
at a time, a presentation mode, and export.

**The whiteboard.** Go computes the whole drawing, so the page needs no script. It has no zoom, and
its edges don't steer around nodes. `whiteboard-editor` is planned to add an editor.

**The look.** Set by `artifact-look`; [Artifacts](artifacts.md#the-look-of-decks-and-whiteboards)
gives the details.

- **Styles are in CSS files, and markup in HTML templates,** in the module's `internal/look` and
  beside each type. Go embeds and fills them, and computes no color.
- **The names are web-foundation's,** for the 16 colors and the fonts, so a viewer built on it gives
  a page its reader's theme by those names alone.
- **Cascade layers decide which color wins.** The defaults, the host's palette, and the stylesheets
  are layers, and a reader's theme, in no layer, wins over them.
- **A host gives each hue as one color for light and one for dark.** CSS mixes the tint, the line,
  and the text color from it, so that each can be read in any palette web-foundation registers.
- **The lab client's browser tests measure the contrast as drawn,** on pages that `Show` made.

[Artifacts](artifacts.md#slide-decks) gives both formats and their limits, and [a live
run](artifacts.md#the-live-run) in which a model made and revised each.

### Mikoshi origin

None.

### Evidence and task

Evidence item 18 ([Artifacts](artifacts.md)). Built by `artifact-types`, and its look by
`artifact-look`.

### Open questions

[`artifact`](#artifact) holds the one on a whiteboard's layout.

## lab

### Responsibility

The `lab` module is the web lab that exercises every feature of the harness.

### Imports

Set by `lab-shell`. The module is built on go-web-sdk and Web Elemental, and `webappgen new
service-app` wrote its service and client.

### Concepts and interfaces

**Base packages.** The lab builds on `agent`, whose event stream it shows; on `session`, whose
sessions it reads; and on `policy`, whose asks it puts to a person. Its answers also take the
`toolkit`, `media`, and `skill` modules, and its artifact types the `documents` module.

**The shell.** Its view holds the session list, opened by the Sessions button on `t`; the streamed
thread, with approvals at its end; the composer; and the session settings, whose Model select picks
among Torii's aliases, `agent` and `frontier`, that the lab's configuration lists.

**Images and clips.** Images set by `tools`, and clips and handoffs by `media-routing`;
[Lab](lab.md#images-and-clips) gives the details. The thread shows the images of messages and of
tool outputs, and plays the clips of messages. A person attaches up to four files to a message in
the composer, images and audio together. The browser converts audio to the one form the service
takes, 16 kHz mono WAV, and the service checks everything again.

The configuration says for each alias whether its model takes images and clips: by default
`frontier`'s takes images, and neither takes clips. That sets `Agent.Images` and `Agent.Audio` for
each answer. It also names the capability models `vision` and `audio`, which aren't aliases a
session can choose. With one set, the media a session's model doesn't take is handed over ahead of
the model call ([`media`](#media)), and the status line says so while it runs. `fs_view` is offered
when the model takes images or `vision` is set. A kind the alias neither takes nor has handed over
is captioned in the thread, such as "Not sent: ‹model› cannot receive images".

The service bounds some of its memory for media, but not the total ([Lab](lab.md#known-limits)). The
event stream keeps its last 4,096 events and at most 64 MiB of them, always keeping its newest. A
thread and an event give each image, clip, and artifact as a URL, which the service answers from the
store, so neither holds its bytes. A session's summary counts the media of its waiting and unsent
messages and carries none of it, a session holds at most four waiting messages, and the Branches
list's cache keeps no media.

**Artifacts.** Set by `artifacts`, and the types by `artifact-types`; [Lab](lab.md#artifacts) gives
the details. Each output links the artifacts it saved, and a link opens a viewer over the page, with
the versions on the current branch and a download. The viewer shows text, images, and clips, and
renders HTML and SVG through web-components' `sl-artifact-viewer`: a page in a sealed frame, its
scripts off until a person runs them, and then free to load libraries from cdnjs alone; an SVG as an
image. A slide deck or a whiteboard shows as the page the service makes of it at each opening, by
its type, in the palette and fonts of the lab's Settings, or as the reason there is none. A page the
model wrote keeps its own look. The tools and those pages use one list of types. Any other type is
offered as a download alone. The Artifacts dialog, on `a`, lists the current branch's by name, with
a search, 12 a page. The service sends anything but an image or a clip as a download, and sandboxes
every file and page, so nothing a tool saved runs on the lab's origin. The page's own policy keeps a
running page in its frame.

**Editing an artifact.** Set by `artifact-edits`; [Lab](lab.md#editing-and-copying) gives the
details. Later screens that edit a file follow these choices:

- **Edit is in the viewer,** on the newest version alone, for UTF-8 text up to 500 kB, in the
  browser's plain field. An older version has Copy in its place. Rejected: CodeMirror.
- **Save waits for the answer,** in the page and in the service. The page keeps the text until then.
- **Drafts live in the page,** one for each name in each session, until Save or Discard.
- **A newer version stops a plain save.** The person is told of it, may list what it changed, and
  chooses Save as newest or Merge. Rejected: a side-by-side merge editor.
- **Merge is three-way, by line, in the browser,** with node-diff3. It fills the field and never
  saves, and Save is off while its markers are left. Rejected: a merge in Go, and jsdiff, which
  removed its own merge.
- **A fork from the last message brings the saves after it.**

**Context and usage.** Set by `compaction`; [Lab](lab.md#context-and-usage) gives the details. The
configuration gives each alias the window its sessions are compacted for, 131,072 tokens by default,
and zero turns compaction off. The status bar's usage slot shows how full the context is and the
session's tokens on every branch. The thread keeps every item, marks where each checkpoint's summary
stands, and says which outputs are cleared. A summary that fails is only logged.

**Skills.** Set by `skills`; [Lab](lab.md#skills) gives the details. Every answer is given the lab's
own skill, `harness-lab:artifact-page`, and those of each directory that the configuration's
`skills` block names. The hook that loads a changed skill again runs after the one that adds waiting
messages and ahead of `media`'s. A directory that can't be read is a warning in the log, and stops
nothing.

**A person's choice of a skill.** Set by `skill-commands`; [Lab](lab.md#choosing-a-skill) gives the
details. The composer offers the skills a person may run, by `/` as a message's first character or
by a button, also while an answer runs. The service stores the message, the skill's load, and its
pin in one append, for a message that starts an answer and for those that waited, in their order. A
message whose skill can't be loaded comes back with the reason, and stops nothing else. The thread
labels a message with its skill, an edit brings the skill back, and a fork takes its load along. The
Settings dialog lists every skill, who may run it, and the faults.

**The Agent select.** Planned for `subagents`: a select of the session's agents at the start of
the session toolbar. It lists the main agent, then each child indented by its depth, with its status
and a mark when it waits on a decision. The agent shown is kept in a query parameter. A finished
sub-agent's line in the thread links to its thread.

**Session settings.** A session's settings, such as its model and whether it has the network,
belong to the session. The lab stores them beside the session, in its data directory, and changes
them only between answers: `PUT /api/sessions/{id}/settings` stores them and publishes the
session's update, and is refused while the session's answer runs or waits. An answer takes them as
they stand when it starts, and nothing records them per answer. A new session's are the first
alias with the network off.

The client declares each setting once, in one registry (`lab/client/src/session-settings.ts`), whose
comment lists what an entry names. The indicators, the dialog, the status line, the card, and the
captions of images and clips read the registry and the open session's settings, so a later task adds
a setting as one entry.

- **Each setting shows in three places.** Its row in the Session settings dialog is where it is
  changed; its indicator in the toolbar shows the value in force; and its condition chip on a
  waiting call's card shows where it applies. The status line also names it while an answer runs,
  and a setting may caption the thread's images and clips, as Model does. It shows nowhere else, and
  never takes another feature's slot: the card's owner label names whose call it is, for
  `subagents`, and never carries a setting.
- **One dialog opens from one button, on `m`.** The Session settings dialog holds every setting, a
  row each, in the registry's order. Its button is the toolbar's last, a menu glyph and its key at
  every width, like the header's buttons. The key `m` presses it, as the header's keys press theirs,
  except while typing in a field or while another dialog is open. The dialog opens on its first
  control; Escape and Close close it, and focus goes back to the button. While the answer runs or
  waits, every control is disabled, and the dialog opens on its heading. A change is stored at once.
- **The indicators show the values in force.** They sit just before the toolbar's buttons, one per
  setting in the registry's order: the model's alias, cut with an ellipsis past 14ch, its full text
  in its title, and the network's cloud glyph with Off or On, On in the warning color. They are
  status, not controls: text with no role, no tab stop, and nothing to click. A screen reader reads
  them, from a visually hidden span, as "Model agent, Network Off". They follow the open session's
  settings, a change in the dialog, and its rollback when refused. The indicators take the room
  before the buttons, so a longer value never moves them, and the toolbar stays one row.
- **Labels are one or two words**, such as "Model", "Network", and the reader preference "Code
  lines"; the values carry the detail.
- **The toolbar's start is reserved** for the Agent select.

A reader's preferences, such as Code lines, are not session settings: they live in the Settings
dialog, stored by web-foundation for every page.

**Session controls.** Set by `lab-sessions`; [Lab](lab.md#branches-and-edits) gives the details.

- **Branches.** A branch starts only with Edit on a person's message, through the composer under an
  "Editing a message" strip, once the answer is done. The Branches dialog, on `b`, its button first
  at the toolbar's end, lists the branches flat, the most recent activity first, each row its
  diverging message, and choosing one moves the session to that branch's last entry. The lab builds
  the list from `Sessions.Read`, so `session`'s surface doesn't change.
- **Forks.** Fork, on any stored message and in any state, copies the path into a new session
  with the source's settings and session rules. The session list marks the fork "Fork".
- **Deletion.** Delete, beside New session, is refused while the answer runs and confirmed in a
  dialog. It removes the session, its children, its rules stream, and its settings, and its forks
  stay.
- **Rules.** The Session settings dialog's Rules section lists the session's own "always" rules,
  each with Revoke, which works in any state. The list belongs to the lab, and it has no form to
  add a rule.
- **Item actions.** web-components' `sl-chat-thread` takes generic actions per item and emits
  `action`. The actions are always visible, and disabled rather than hidden.
- **Glyphs.** Edit, Fork, New session, and Delete are each a glyph alone, named by its accessible
  name, with no hint.
- **Keys.** A keyboard shortcut applies only to what the current view reaches. A thread's items
  take a click or a tap only.

**The store backend.** Set by `store-measurement`; [Lab](lab.md#the-store-backend) gives the
details. The configuration's `store` block chooses one streams backend per process for the sessions
and their rules: JSONL by default, or PostgreSQL, whose migrations the lab applies at startup.
Nothing switches the backend per session, and each session's settings stay in the data directory on
either backend. The Settings dialog shows the backend in a read-only Store row.

**Standard.** Its client follows Web Elemental (architecture `standards/web-elemental/README.md`).

### Mikoshi origin

Mikoshi's chat views show a session's turns in web-components' `sl-chat-thread` with an
`sl-composer`, the agent's decisions in the thread (capstone-mikoshi `5d2e275`
`web/README.md:439-447`).

### Evidence and task

Evidence item 20 (the lab, [Lab](lab.md)). Built by `lab-shell`, which `lab-sessions` gave its
session controls, `tools` its images, `media-routing` its clips and handoffs, `artifacts` its
artifacts and its files by URL, `compaction` its context and usage, `skills` its skills,
`skill-commands` a person's choice of one, `artifact-types` its decks and whiteboards,
`artifact-edits` a person's edits and copies of artifacts, and `artifact-look` the reader's theme on
decks and whiteboards; tasks after them show their features in it.

### Open questions

None.
