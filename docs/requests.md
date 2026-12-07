# Requests

What `agent` sends with each model call, what it does when a reply fails, and what live runs
against Torii showed. It is the evidence for request controls and failure handling.
[agent/doc.go](../agent/doc.go) gives the API, and [Architecture](architecture.md#agent) the design.

The live runs were made on 2026-12-07 with go-ai v0.7.0:

| Alias | Model | Formats | Requests | Output tokens |
|---|---|---|---|---|
| `agent` | gpt-oss-120b on vLLM 0.34.0 | Chat Completions, Responses, Messages | 136 | 12,696 |
| `frontier` | gpt-5.2 on Azure | Responses, Chat Completions | 45 | 2,296 |

Every request in the table was answered with a 200. None overflowed from `agent` to Azure, and no
reply broke.

## Request controls

| Scenario | Result on `agent`, each format | Result on `frontier` |
|---|---|---|
| A forced answer calls a tool, then ends through the final tool | 5 of 5 | 5 of 5, both formats |
| Reasoning comes back with a call and is sent back | 5 of 5 | 5 of 5, Responses |
| A 16-token output limit ends in `ErrMaxOutputTokens` | 5 of 5 | 5 of 5, Responses |
| Several calls in one reply, parallel calls on | 0 of 5 | 5 of 5, Chat Completions |
| Several calls in one reply, parallel calls off | 0 of 5 | 0 of 5, Chat Completions |
| The next model call accepts an empty tool result | 5 of 5 | not run |

- **Forcing.** With a final tool, every request sent `tool_choice` `required`, and no forced answer
  ended in text.
- **Reasoning.** `agent` returns reasoning as text, and `frontier` returns it encrypted at `medium`
  effort. Both accepted it back.
- **Parallel calls.** The parallel scenarios force the call. `frontier` follows the control. gpt-oss
  made one call per forced reply with the control on or off, so these runs show no effect of it on
  `agent`.

### A text result is sent as one string

The first live run failed on `agent` over Responses: the second model call of all 5 forced answers
got a 400. vLLM 0.34.0 takes a `function_call_output`'s `output` as a string and refuses a list of
content parts, which the Responses API also allows and the agent then sent. The agent now sends a
result made only of text as one string, in every format, and a turn still holds its parts. The table
above is from the full run after that change, as is every other figure on this page. The 33 requests
made before it are counted in none of them.

## Failure handling

These behaviors were proven against a scripted server, not met live:

| What fails | What the agent does |
|---|---|
| A stream drops, ends early, or goes silent past go-ai's `StreamIdleTimeout` | Sends the same request again |
| The server can't parse the model's output, as a 500 or inside a stream | Sends the request again with a message that says so |
| The HTTP client's total timeout cuts off the reply | Ends the answer, with an error that points to `StreamIdleTimeout` |
| The endpoint refuses a forced call, in one of the two known forms | Ends the answer with `ErrForcingRefused` |
| A request fails before its stream starts | Leaves it to go-ai's `Options.Retry`, on the host's client |

`Agent.MaxRepeats` bounds the first two together, per model call, and a `Repeat` event tells the host
to discard the partial reply.

## The idle timeout

`http.Client.Timeout` covers a whole reply, so it cuts off a long one that is still streaming.
`StreamIdleTimeout` ends only a stream that has gone silent, so a host sets that one and leaves the
other unset. It must outlast the longest silence of a healthy stream, which is usually the wait for
the first token.

| Alias | Longest silence | When | Idle timeout |
|---|---|---|---|
| `agent` | 20.0 s | before the first token of a 60,085-token prompt sent alone | 5 minutes |
| `agent` | 0.4 s | every other request | 5 minutes |
| `frontier` | 3.2 s | reasoning at `medium` effort | 10 minutes |

The rule was to keep a value at least twice the longest silence seen, and otherwise to raise it. Both
starting values stayed.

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

The live tests run by hand, never in the check. They need `AI_GATEWAY_TOKEN`, which `fnox.toml` holds
encrypted and mise gives only to this task, and the base URL of each alias to test:

```sh
export AI_AGENT_BASE_URL=http://gb10-2:3000/agent/v1
export AI_FRONTIER_BASE_URL=http://gb10-2:3000/frontier/v1
mise run integration -- -run '/agent'
mise run integration -- -run '/frontier'
```

An alias whose variable is unset is skipped. `scripts/integration.sh -standin` rehearses every
scenario offline. The idle timeouts are in [internal/live/alias.go](../internal/live/alias.go).

`frontier` spends Azure credit that Torii's overflow shares, so the tests refuse its 101st request. A
ledger in `.agent/state/` counts each one before it is sent, resends included. These runs used 45.
