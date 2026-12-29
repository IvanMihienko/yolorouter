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
