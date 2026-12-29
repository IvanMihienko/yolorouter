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

Additional controls are not counted as bugs. `TestRefreshSkipIncompatibleMapping` checks a single dispatch to the second mapping. `TestRefreshCancelWithMedia` uses client cancellation before headers and on the first visible delta, verifies mock cancellation, one attempt, persisted 499 and the absence of the synthetic media marker from request bodies. The public lab observer also verifies Messages PDF and both Responses input audio dialects converted to Chat; these inbound conversions already worked on the baseline. This is independent of the G01 outbound format fix.
