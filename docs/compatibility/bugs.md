# Reproducible protocol regressions

Base: `db5166b`. The minimal requests and independent negative controls are in `internal/gateway/refresh*_test.go`. Run `go test -count=1 ./internal/gateway -run 'TestRefresh|TestNativeInput'`. To reproduce, use the base tree with the corresponding failing test, not the later configuration-specific assertions. These checks use synthetic content only.

| ID | Priority | Input and expected result | First divergence on base | Regression and change |
|---|---|---|---|---|
| G01 | P1 | Chat MP3 → Responses inline data URI | `internal/protocols/native_input.go:277` emitted nested Chat audio | `TestRefreshResponsesAudio`, `9488dac`; explicit legacy mapping available |
| G02 | P1 | Responses client video reference retained natively | `internal/gateway/native_input.go` content whitelist refused client references | `TestRefreshVideo`, `9488dac` |
| G03 | P0 | A Responses video read result must remain intact and be excluded from body capture | `scanInput` walked ordinary content, but not the frame/audio members of a read result; the manifest was empty | `TestRefreshVideoIntegrity`, `9488dac`; altered sample, timestamp, call, invalid encoding and over-limit control |
| G04 | P0 | Keep the attachment role and original filename where representable | `inputManifest.matches` compared payload and MIME but accepted a changed role and renamed PDF | `TestRefreshMetadata`, `9488dac` |
| G05 | P1 | A pending Messages tool is not a completed Chat tool | `textPayload.Supports` admitted an incompatible translation | `TestRefreshRunningTool`, `9488dac`; only the native request is accepted |
| G06 | P1 | Finish Chat after usage and a complete sentinel without waiting for TCP EOF | `pumpSameProtocol` performed another read; synthetic read error produced a second sentinel | `TestRefreshTerminalWithoutEOF/single`, `d2833bb` |
| G07 | P1 | Rewrite the public model in a JSON event split over two data fields | `newStreamScanner` passed partial JSON into line-by-line rewriting, leaving the provider model unchanged | `TestRefreshTerminalWithoutEOF/multiline`, `d2833bb` |
| G08 | P1 | Stable Google generation should reach the same admission checks as beta | The stable POST returned 405; the parser also rejected both stable actions | `TestGeminiStableActions`, official SDK and `35a0ac9` |
| G09 | P1 | Keep an explicit native Messages version | The mock observed `2023-06-01` for a `2026-10-21` caller | `TestRefreshMessagesVersion`, `438f319` |

Codec changes in `babe2d2` are tracked separately from G01–G09: `TestAgentRefreshR01*` covers rounding, duplicate calls, misplaced argument fragments and terminal outputs; `TestAgentRefreshR05*` covers signature placement and nonportable state; `TestAgentRefreshR06*` covers schema loss and incompatible controls. The earlier red run failed history, response, stream, signature, bound-state, schema, control and stream-signature tests. See `internal/protocols/agent_refresh_test.go` for minimal reproductions.

Additional controls are not counted as bugs. `TestRefreshSkipIncompatibleMapping` checks a single dispatch to the second mapping. `TestRefreshCancelWithMedia` uses client cancellation before headers and on the first visible delta, verifies mock cancellation, one attempt, persisted 499 and the absence of the synthetic media marker from request bodies. The public lab observer also verifies Messages PDF and both Responses input audio dialects converted to Chat; the matrix makes no separate baseline delivery claim for these attachments. This is independent of the G01 outbound format fix.

## Review follow-up

- `a2c926c`: Responses `include` and `store` were dropped without hosted items. An argument snapshot after a partial delta was also ignored. `TestAgentRefreshR05Storage` and `TestAgentRefreshR01PartialArguments` now check preservation, exact suffixes, duplicates and conflicts.
- `6b758cc`: the synthetic two-provider control sent unbound Responses and Gemini state twice per case. `TestRefreshUnboundState` now requires zero dispatches. `TestRefreshLocalConversion` checks a local 400 instead of a false 502; `TestRefreshSkipIncompatibleMapping` checks persisted dispatches separately from skip details. `TestRefreshMessagesVersion` now includes forced sampling defaults. `TestRefreshVideoIntegrity` checks combined decoded sizes. `TestRefreshRepairContract` prevents a repair from injecting state or changing media or storage controls.
- `6b758cc`: ambiguous transport failures and unusable successful media responses could cause a second create. The two-candidate tests in `modality_create_test.go` verify one submission in these cases, with explicit HTTP error controls. This protects one gateway request, not a new submission by the caller.
- `7a08289` and `9ee200e`: definitive wire terminals no longer depend on EOF or usage; multiline JSON also reaches translated clients. `TestAgentRefreshMessagesStart` verifies start ordering when the first event is text, thinking or a tool. The stricter public grid checks streamed deltas against final output, including the four reference failures listed in [verification](verification.md).

## R04 follow-up against `97f0eea`

Run `go test -count=1 ./internal/gateway -run '^TestRefreshR04'` with [the receiver tests](../../internal/gateway/refresh_revisions_test.go). On `97f0eea` plus these tests, each affected translation dispatched once and returned a plausible 200. The mock recorded the first divergence on the wire:

| Request | Before | Guard and expected result |
|---|---|---|
| Chat `provider.require_parameters: true` with either token ceiling | The re-encoded request had the limit but no routing object. | Keep the provider object on Chat; refuse the three other dialects. |
| Responses `storage_routing.routing_key` without `store` | The key disappeared. The SDK-shaped `store: false` case alone already refused translation and hid the bug. | Require native Responses independently of `store`. |
| Messages `speed: standard` | Translation omitted the selected speed. | Native only; preserve the older temperature form separately. |
| Gemini `ANY` with two allowed names and another excluded declaration | Snake-case config keys at the outer, middle or inner level lost the list. The receiver saw all declarations with no restriction or unrestricted required choice. | Preserve the original native configuration or refuse translation. |

After the guards, each incompatible route returns 400 without a POST. `TestRefreshR04Repair` also reproduced a second POST after a replacement dropped, changed or introduced either routing object. Only the unchanged-control repair now retries. Native unknown-event delivery and compatible ceiling translation are retained controls, not additional fixes. These results concern synthetic wire traffic, not backend enforcement.

## Integration review after `97f0eea`

- R01: a deferred Chat tool could appear after following text. Buffer subsequent visible deltas in order and retain exact argument fragments. Late metadata cannot silently replace previously emitted fields. See `internal/protocols/stream_block_order_test.go`.
- R05: signed replay could follow normal candidate or account rotation. `TestRefreshR05SignatureSameOwner` verifies the issuing route; `TestRefreshR05SignatureUnknown`, `TestRefreshR05SignatureFailover`, `TestRefreshR05SignatureTwoAccounts` and `TestRefreshR05SignatureOtherCaller` require zero unauthorized sends. The registry is local to a gateway instance, not a durable ownership service.
- R08: EOF after a stop reason and usage could trigger a synthesized success. A translated Responses error could commit a raw event and trigger another error. Malformed data could also leave an unrelated event name on a recovery frame. See `internal/gateway/r08_text_stream_test.go` for affirmative and negative controls.

## Pending review contracts

These cases supplement G01–G09. The [focused command and fixtures](verification.md#pending-review-cases) describe how to reproduce them; earlier integration results do not cover them.

### R05 — rejected request bodies

A rejection can occur before admission applies its normal capture policy. `TestRejectedInputBodyPrivacy` requires both raw and compressed request buffers to omit signed history, redacted thinking, truncated signatures and media, while retaining ordinary text. `TestAuthRejectionBodyPrivacy` checks the missing-key path separately: keep the 401 audit metadata, headers and local response, but no sensitive request sample, including escaped markers.

**Retention limit:** a marker can occur after a seemingly safe prefix. Read at most 16 KiB plus one byte for the auth-rejection check. At exactly 16 KiB, permitted text can still be retained. Above that, drop the **entire request sample**, even for benign text; do not store a truncated prefix. This limits audit detail, not the size of accepted requests.

### R01 — empty tools and Responses item order

- `TestStreamItemOrderMessagesGemini` and `TestStreamItemOrderMessagesResponses`: a Messages `tool_use` starting with `input: {}` and no argument bytes must produce one `{}` call before subsequent text. Use the start object at the matching `content_block_stop` only if no nonempty fragments arrived. Never prepend `{}` to fragments or invent a call from a bare header at stream end.
- `TestStreamItemOrderLateArguments`, `TestStreamItemOrderUnfinishedTool` and `TestStreamItemOrderTruncated`: late arguments, reused block indices and incomplete JSON must not yield a successful call sequence. A Gemini `MAX_TOKENS` finish may report usage without inventing an unfinished call. A missing `message_stop` must not produce a successful terminal.
- `TestStreamItemOrderResponses`: reasoning followed by text must not reuse an output slot. Close the summary text, part and reasoning item before opening the message. Assign consecutive zero-based `output_index` values on addition, keep each ID stable, and preserve accumulated summary text. In `response.completed`, order `response.output` by addition, not by the order in which parallel calls finish.

### R08 — native Responses recovery

`TestR08NativeResponsesRecovery` distinguishes an unfinished tool from a failure already delivered by the provider:

- Before commitment, malformed JSON or an invalid first completion must leave the client and capture empty and allow the next candidate. Retain reported usage even when rejecting an invalid completion.
- After a partial argument delta, malformed JSON, unexpected EOF, a read deadline or an invalid completion must leave delivery incomplete. Preserve valid frames and append exactly one separate, sanitized `data:` record of type `error`, with no inherited `event:` name or false success. Supply the missing blank line if needed.
- Clean EOF without a terminal and client cancellation leave the partial bytes alone; neither warrants a synthetic success or error. Forward a provider `error`, `response.failed` or `response.incomplete` once and stop. The first two signal failure; `response.incomplete` ends delivery without claiming a completed response. Preserve usage when supplied.

## Review of the clean integration build

The Chat layout omitted ordinary reasoning next to signed tool calls, and one finished Gemini candidate could qualify a different unfinished candidate. Both were reproduced with synthetic observations. The registry now includes the recognized thinking block and requires each observed Gemini candidate to finish independently. See the [continuation controls](verification.md#final-continuation-and-framing-controls).

A normal Messages stop could previously complete a call with partial JSON or no block closure. Native Chat could join a one-line terminator and a timeout error into invalid SSE, then append a second terminator. These are separate from the earlier late-argument and Responses timeout cases. The decoder now validates the argument object and closure; the Chat pump withholds an unverified terminator on hard failure.
