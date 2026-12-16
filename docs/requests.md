# Requests

This page is the evidence for the `agent` package's request controls and failure handling: what live
runs against Torii, the model gateway, showed, and what was tested only against a scripted server.
[agent/doc.go](../agent/doc.go) gives the API, and [Architecture](architecture.md#agent) the design.

Below, `agent` and `frontier` are Torii's aliases, its names for two models, and "the agent" is the
harness's. The live runs were made on 2026-12-07 with go-ai v0.7.0:

| Alias | Model | Formats | Requests | Output tokens |
|---|---|---|---|---|
| `agent` | gpt-oss-120b on vLLM 0.34.0 | Chat Completions, Responses, Messages | 136 | 12,696 |
| `frontier` | gpt-5.2 on Azure | Responses, Chat Completions | 45 | 2,296 |

Every request in the table was answered with a 200, and no reply broke. No `agent` request overflowed
to Azure, where Torii sends them while the alias's own server is down or refusing.

## Request controls

| Scenario | Result on `agent`, each format | Result on `frontier` |
|---|---|---|
| A forced answer calls a tool, then ends through the final tool | 5 of 5 | 5 of 5, both formats |
| Reasoning comes back with a call and is sent back | 5 of 5 | 5 of 5, Responses |
| A 16-token output limit ends in `ErrMaxOutputTokens` | 5 of 5 | 5 of 5, Responses |
| Several calls in one reply, parallel calls on | 0 of 5 | 5 of 5, Chat Completions |
| Several calls in one reply, parallel calls off | 0 of 5 | 0 of 5, Chat Completions |
| The next model call accepts an empty tool result | 5 of 5 | not run |

- **Forcing.** An answer is forced when the host names a final tool, the tool whose successful call
  ends it. Every request of a forced answer sent `tool_choice` `required`, and no forced answer ended
  in text.
- **Reasoning.** `agent` returns reasoning as text, and `frontier` returns it encrypted at `medium`
  effort. Both accepted it back.
- **Parallel calls.** Both parallel scenarios are forced. `frontier` follows the control. On `agent`,
  gpt-oss made one call per forced reply with the control on or off, so these runs show no effect of
  it there.

### A text result is sent as one string

The agent sends a tool result made only of text as one string, in every format, because vLLM 0.34.0
refuses a list of content parts over Responses. vLLM takes a `function_call_output`'s `output` only
as a string, though the Responses API also allows a list. A turn still holds the result's parts. A
result with images is also sent as one string, and its images follow in a user message after the
turn's outputs ([Images](images.md#how-an-image-reaches-the-model)).

The first live run showed this. The agent sent a list, and the second model call of all 5 forced
answers on `agent` over Responses got a 400. Every figure on this page is from the full run after the
change to one string, and none counts the 33 requests made before it.

## Failure handling

These behaviors were tested against a scripted server. The full live run met none of the failures:

| What fails | What the agent does |
|---|---|
| A stream drops, ends early, or goes silent past go-ai's `StreamIdleTimeout` | Sends the same request again |
| The server can't parse the model's output, as a 500 or inside a stream | Sends the request again with a message that says so |
| The HTTP client's total timeout cuts off the reply | Ends the answer, with an error that points to `StreamIdleTimeout` |
| The endpoint refuses a forced call, in one of the two known forms | Ends the answer with `ErrForcingRefused` |
| A request fails before its stream starts | Leaves it to go-ai's `Options.Retry`, on the host's client |

`Agent.MaxRepeats` limits the first two together, per model call. Before each repeat, a `Repeat`
event tells the host to discard the partial reply.

## The idle timeout

A host sets go-ai's `StreamIdleTimeout` and leaves `http.Client.Timeout` unset. The client's timeout
covers a whole reply, so it cuts off a long one that is still streaming, while the idle timeout ends
only a stream that has gone silent. The idle timeout must outlast the longest silence of a healthy
stream, which is usually the wait for the first token.

| Alias | Longest silence | When | Idle timeout |
|---|---|---|---|
| `agent` | 20.0 s | before the first token of a 60,085-token prompt sent alone | 5 minutes |
| `agent` | 0.4 s | every other request | 5 minutes |
| `frontier` | 3.2 s | reasoning at `medium` effort | 10 minutes |

The rule was to keep a starting value that is at least twice the longest silence seen, and otherwise
to raise it. Both starting values stayed.

## What the runs don't show

- **A model recovering from a parse error.** The parse errors were replayed from hand-written bodies.
  The tests prove that the corrected request is sent, not that a model then answers well.
- **Parse failures on `agent`.** By its source, vLLM 0.34.0 returns gpt-oss output it can't parse as
  text. Such a failure can reach the host as an ordinary answer holding raw markup, which the agent
  can't detect on `auto`.
- **A long reasoning silence.** Each `frontier` request was limited to 1,024 output tokens, and the
  longest reply was 249. The 10 minutes is an estimate for longer reasoning.
- **`agent` under load.** Each request ran alone. ai-hosting recorded a median first token of 98 s
  with 8 prompts of 65,536 tokens at once (ai-hosting `docs/findings/agent.md`, `agent-capacity`). By
  that run's rate, 12 full prompts of 131,072 tokens would take about 640 s to read, past 5 minutes.
- **A live refusal of forcing.** The test replays the reply go-ai recorded from Azure's gpt-oss.

## Running the live tests

The live tests run by hand, never in the check. There are five tiers, one in each module that sends
live calls:

| Command | What it runs | Its results |
|---|---|---|
| `mise run integration` | The base module's: the request controls, `TestSwitchedReasoning`, and the `TestCompacted` sessions | This page, [Media](media.md#a-session-that-changes-models), and [Compaction](compaction.md#the-live-run) |
| `mise run integration toolkit` | The toolkit's scenarios, and those of `fs_view` | [Toolkit](toolkit.md#the-live-runs), [Images](images.md#the-live-runs) |
| `mise run integration media` | Images and clips handed to a capability model | [Media](media.md#the-live-runs) |
| `mise run integration skill` | Skills that the model chooses, runs, reads on, and keeps, and those that a person chooses, on `agent` alone | [Skills](skills.md#the-live-runs) |
| `mise run integration documents` | Slide decks and whiteboards that a model makes and revises, and decks that it revises after a person's edit, on `agent` alone | Artifacts: [the live run](artifacts.md#the-live-run), and [those with a person's edit](artifacts.md#the-live-runs-with-a-persons-edit) |

They need the base URL of each alias to test, and `AI_GATEWAY_TOKEN`, which `fnox.toml` holds
encrypted and mise gives only to its `integration` and `lab` tasks:

```sh
export AI_AGENT_BASE_URL=http://gb10-2:3000/agent/v1
export AI_FRONTIER_BASE_URL=http://gb10-2:3000/frontier/v1
export AI_VISION_BASE_URL=http://gb10-2:3000/vision/v1
export AI_AUDIO_BASE_URL=http://gb10-2:3000/audio/v1
mise run integration -- -run '/agent'
mise run integration -- -run '/frontier'
mise run integration -- -run '^TestCompacted/agent/completions'
mise run integration media -run '^TestAShortClip$'
```

A test whose alias has no variable set is skipped. The five `TestCompacted` tests run on `agent`
alone, over each format, and each passes a small window that the test sets. Only the media tier uses
`vision` and `audio`. `scripts/integration.sh -standin` rehearses the base module's scenarios
offline, and takes the tier's name first for another, as in `scripts/integration.sh media -standin`.
The aliases and their idle timeouts are in [internal/live/alias.go](../internal/live/alias.go).

`frontier` spends Azure credit that Torii's overflow shares, so the tests refuse its 121st request.
A ledger in `.agent/state/` counts each `frontier` request before it is sent, resends included, and
every tier shares it. It stands at 95: 45 from the runs on this page, 31 from the toolkit's
scenarios, 15 from those of `fs_view` and images, and 4 from `TestSwitchedReasoning`. Of the 25
left, 24 are kept for `toolkit-measurement`. The first reply that comes from Azure on `agent`,
`vision`, or `audio` stops the run's requests to every alias, `frontier` included. A `frontier`
request refused so isn't counted in the ledger.
