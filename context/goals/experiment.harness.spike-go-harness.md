# goal · experiment.harness.spike-go-harness

- **State:** building
- **Task:** requests
- **Branch:** requests

## Tasks

1. [x] design
2. [x] foundation
3. [ ] requests
4. [ ] sessions
5. [ ] durability
6. [ ] lab-shell
7. [ ] store-blob
8. [ ] store-postgres
9. [ ] store-measurement
10. [ ] hooks
11. [ ] tools
12. [ ] artifacts
13. [ ] compaction
14. [ ] skills
15. [ ] background-tasks
16. [ ] subagents
17. [ ] mcp
18. [ ] mcp-extensions
19. [ ] toolkit
20. [ ] compaction-measurement
21. [ ] answer

## Task brief · requests

**Problem**

The harness sends every model call with the endpoint's defaults. It can't require an answer to end
in a tool call, and any broken stream or server parse error fails the whole answer. Nothing has run
against a live model. Later tasks build on both the controls and the live tests.

**Behaviors**

*Request controls*
1. An agent sets reasoning effort and summary, max output tokens, and parallel tool calls for every
   model call. Unset, each is left to the endpoint.
2. Reasoning goes back unchanged with the calls it led to, in each wire format.
3. A reply cut off at its output limit fails the answer with a typed error.
4. A tool result of only empty text is sent as an empty string in every format.

*The final tool*

5. A host may name one final tool. Without one, every call stays on `auto`. With one, every model
   call sends `required`.
6. The answer ends once a call of the final tool succeeds: its run returns no error and its result
   can be sent. The answer's result holds that call and its output. A failed or denied call goes
   back to the model.
7. The reply's other calls still run. If any call is pending or suspended, the answer stops as it
   does today, and resuming goes on to another forced model call.
8. A final call that policy asks about stops the answer. Approved on resume, it ends the answer with
   no model call, unless another call is suspended.
9. Background tasks still running at the end finish first. Their undelivered items come with the
   result, and no model call follows.
10. A final tool that no source offers fails the answer before any model call or resumed tool runs.
11. Waiting on background work follows the same rules. If that work ends with nothing to deliver,
    the answer still ends with no model call.
12. A completed reply with no call, under `required`, fails the answer at once.
13. A known refusal of forcing ends the answer with one exported error that wraps the original:
    go-ai's declared refusal, or the code `UnsupportedToolUse`. It is never resent under `auto`.

*Failure handling*

14. A dropped or silent stream is resent, up to a host-set limit per model call. Zero, the default,
    means none. Repeats don't count toward the model-call limit.
15. Before each repeat, an event tells the host to discard the partial reply, and why.
16. A parse error, as a 500 or inside a stream, is repeated under the same limit with a short
    message saying the reply couldn't be parsed. The tool choice is unchanged, and the message never
    enters the session.
17. A reply cut off by the HTTP client's total timeout fails with an error that names that timeout
    and points to the stream idle timeout. The caller's own deadline or cancellation is never
    repeated.

*Live evidence*

18. Live tests cover `agent` on Chat Completions, Responses, and Messages, and `frontier` on
    Responses and Chat Completions, five runs per scenario. They run only by hand, never in the
    check, which only vets and lints them.
19. `frontier` gets at most 100 requests in the whole task, every resend counted, each limited to
    1,024 output tokens. The tests refuse to go past it.
20. Live clients set no total timeout. They start with an idle timeout of 5 minutes on `agent` and
    10 on `frontier`.
21. Each live request records its wait for headers, its longest silence, and its token counts. A
    value stays if it is at least twice the longest silence seen; otherwise it rises to twice that,
    rounded up to a minute. These runs never lower it.
22. An evidence page reports the results and their limits:
    - Parse errors were replayed, not met live.
    - On `agent`, a parse failure can arrive as ordinary text holding raw markup.
    - 1,024 output tokens can't show a long reasoning silence.
    - The runs don't repeat `agent` at full load.

**Test seams**
- The agent's exported API against go-ai's scripted test server.
- The same API against Torii, for the live tests.

**Slices**
1. Request controls, reasoning sent back, the output-limit error, and empty results.
2. The final tool through run, resume, and wait, with its failures and the refusal error.
3. Broken streams resent, the discard event, and the total-timeout error.
4. Parse errors answered with the corrected request.
5. The encrypted-secrets setup and the live tests, with their request cap and silence measurement
   proven offline.
6. The key, a planned pause. The session puts ai-hosting on branch `requests`, then stops for the
   architect:
   1. The architect, on the laptop, in ai-hosting:
      ```sh
      hosting key issue spike-go-harness interactive ~/experiments/spike-go-harness \
        --variable AI_GATEWAY_TOKEN --aliases agent,frontier
      ```
   2. The session checks and commits the encrypted key and its hash, and pushes ai-hosting's branch.
   3. The architect, on gb10-2, in `~/ai-hosting`:
      ```sh
      git fetch && git switch requests && hosting gateway render
      ```
   4. The architect, on gb10-2, after the merge:
      ```sh
      git switch main && git pull --ff-only && hosting gateway render
      ```
7. Live runs on `agent`, including one long prompt sent alone, then on `frontier`. The timeouts are
   confirmed or raised, and the evidence page and architecture are updated.

**Out of scope**
- Forcing a single model call, or exposing go-ai's raw tool choice.
- Sampling settings and structured text output.
- Changes to go-ai, Mikoshi, or Torii beyond the key list.
- A live llama.cpp server, and load tests on `agent`.
- Sessions, durability, hooks, and the lab.

**Door**

One-way in part. The code and the key-list entry can be reverted, and the key revoked. These can't
be undone:
- **Azure spend:** up to $1.43 of `frontier` output, plus input, from the $50 monthly credit that
  Torii's overflow shares. If `agent`'s row is down, its tests spend from that credit too.
- **The encrypted key:** it stays in the repository's history, so undoing it means revoking the key.

The render also changes a gateway other projects are using.

## Progress

slices 7/7 committed · standards ✔ · spec ✔ · editor —
- slice 7: the first live run failed on `agent` over Responses, where vLLM refuses a tool result sent as a list of parts; fixed in `agent`, then every scenario passed on both aliases, with 45 of `frontier`'s 100 requests used.
- gb10-2 stays on ai-hosting's `requests` until the merge; then the architect switches it to `main` and renders.

## Decisions

- setup: built on Mikoshi's `sdk/agent` (capstone-mikoshi `5d2e275`), copied and restructured; rejected ADK-Go, eino, langchaingo, and Genkit, each its own model client.
- foundation: the host stores each turn in its loop body until `sessions`; no interim `Store`.
- foundation: `Answer.Before` is interim; `hooks` replaces it with an interceptor.
- foundation: the host opens scratch; `sessions` moves its creation into `agent`.
- foundation: the host adds an "always" rule itself; `sessions` moves rules onto the store.
- foundation: a tool name two sources offer is an error, which `mcp` relies on; rejected a prefix per source, since rules match on tool names.
- foundation: a cancelled, failed, or abandoned answer yields no task end from its shutdown; `background-tasks` settles what is recorded.
- requests: controls sit on `Agent` alone, in go-ai's types; rejected overrides on `Answer`, since a host copies its `Agent`.
- requests: only a named final tool forces calls; rejected forcing one marked model call, since a host that knows the tool runs it itself.
- requests: a refusal of forcing is matched only by go-ai's declared refusal and the code `UnsupportedToolUse`; rejected reading every 400 as one.
- requests: retry before a stream starts stays go-ai's, on the host's client; `agent` repeats only broken streams and parse errors, one limit per model call.
- requests: a parse error is answered with an added message, never stored, the tool choice unchanged; rejected forcing the call, since a text answer may be valid.
- requests: ai-hosting joins this task for its Torii key list alone.
- requests: a tool result made only of text is sent as one string, several parts joined with a newline, in every format, since vLLM's Responses refuses a list; turns keep their parts. `tools` keeps this when it adds image parts.
- requests: left for `sessions`, outside the brief: a stored call whose arguments aren't a JSON object goes out in Messages with an `input` that isn't an object, which a strict endpoint may refuse on every later call. The proposed fix wraps them in an object on a copy of the input as the request is built, never in `quoteArguments`, whose result the policy check reads.

## Pending edits

- go-ai · a typed error for a token source's failure, or a way to tell that a stream had started: `agent/repeat.go` matches the error text `ai: generate stream: token: ` for want of one.
- coordinator · roadmap/experiment.harness.spike-go-harness.toml: `frontier` exists, so `requests` and `compaction-measurement` drop "once that alias exists" and "once it exists".
- coordinator · roadmap/experiment.harness.spike-go-harness.toml, `compaction`: the ai-hosting session reports that Torii serves tokenize only on `embedding`, so go-ai's `Tokenize` gets 404 on `agent` and `frontier`. Its plan chooses between reported usage alone and asking ai-hosting for a tokenize route on `agent`; a row's tokenizer wouldn't count for gpt-5.2.
- capstone-mikoshi · `internal/app/infrastructure.go`: replace the model client's `http.Client.Timeout` (2 minutes in `config.json`), which cuts off a reply still streaming, with go-ai's `StreamIdleTimeout`.
- claude-plugins · marathon (retro candidate): a spike's `repos` may take a lower-level library a task changes (manifest.md says the spike's own repository only).
- capstone-mikoshi · `sdk/agent`: fix four flaws, read in the source at `5d2e275` and not reproduced there:
  - `agent.go` `check` tests only that what `Normalize` returns starts as a JSON object. Truncated JSON, or an object that repeats a name, matches no rule on an argument's value, so it slips past a deny on that value when a whole-tool allow matches.
  - `agent.go` `output` takes a tool result that isn't valid UTF-8. go-ai can't encode it, so the next model call fails and ends the answer. `OnTurn` has the turn by then, so a store that keeps the bytes unchanged holds a session that can't be sent again. Mikoshi's app encodes turns with `encoding/json`, which replaces the invalid bytes.
  - `task.go` `start` counts a task that calls `runtime.Goexit` as running for good, so an answer that waits on it goes on only at a wake, another task's items, or a cancel.
  - `task.go` `settle` waits on a `sync.WaitGroup`, so a `Start` as the last task ends, while a stopping answer waits, can panic.
- go-storage · `scripts/currency.sh`: compare each `mise.toml` pin with `mise latest`, and fail when it returns nothing, as this spike's `scripts/currency.sh` does. The script reads `mise outdated`, which exits 0 with nothing to report when its version lookups fail, so currency can pass with the mise tools unchecked.
