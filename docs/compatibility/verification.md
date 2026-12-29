# Verification and limits

## Scope of proof

The reference router was built at `db5166b` in an isolated worktree with a separate SQLite store. The same synthetic receiver and three-turn grid ran against it and the revised dev router. The original checks passed 32/32 on both routers but missed invalid client event sequences. With the stricter parser and the same mock, the reference passed **28/32**. Three Responses client streams (Chat, Messages and Gemini upstreams) had missing terminal message output. A Messages client receiving Responses upstream text saw a content block before `message_start`. The revised gateway and fixtures at `9ee200e` and again at `fd1cbb8` passed **32/32** in both dev and Linux ARM64 staging, with **49/49** Playwright tests per environment including parser controls and two additional stable Gemini actions. These are four corrected stream contracts and 28 retained cases, not 32 new models. The receiver checks path, mapped model, ordered roles and mode before returning its marker. The client checks the marker, terminal and usage, including the late Chat usage chunk.

Both environments passed the isolated SDK suite and the full Hermes run separately. A successful negative control in R12 means a real client limitation was reproduced, not that the attachment arrived. No provider account, billing claim or live model evaluation is involved. The inventory is deliberately larger than the set of measured outcomes. A unit test is not promoted to a positive gateway observation.

At `97f0eea`, dev again passed **49/49**, including the strict **32/32** grid, plus SDK and isolated Hermes runs. ARM64 staging still ran `lab-fd1cbb8`; the successful push and PR CI runs for `124d10b` also predate `97f0eea`. None of these runs covers the later R04 guards below.

A later clean dev build with the R04 guards passed **49/49** Playwright tests, including **32 distinct routes and modes** (16 JSON, 16 streams). SDK and isolated Hermes checks passed sequentially after Playwright. Push and pull-request CI each passed five jobs for that earlier head. CI built both Linux architectures but ran the image tests on **AMD64**. Neither those runs nor the older ARM64 stage verifies the [pending review cases](#pending-review-cases).

## Regression map

| Group | Where to reproduce | What was checked |
|---|---|---|
| R01 | `TestRefreshR01Tools`, `internal/protocols/agent_refresh_test.go`, `lab/sdk/hermes_smoke.py` | All 16 pairs: two same-name calls, exact numbers, fragments where supported and reversed results on the second HTTP request. Separate real agent cycle with one tool. |
| R02 | `TestRefreshMedia`, `lab/e2e/native-input.spec.mjs` | 50 JSON/SSE cases across 16 protocol pairs and the additional Responses audio dialect. Ordered hashes, metadata, invalid base64 and unsupported input controls. Messages uses the common image/document subset. |
| R03 | `TestRefreshSkipIncompatibleMapping`, `native-input.spec.mjs` | Skip text-only candidate, count dispatches and verify a local refusal. |
| R04 | `TestRefreshR04Revisions`, `TestRefreshR04NativeEvents`, `TestRefreshR04Repair`, `TestRefreshR04SchemaNames` | HTTP captures, refusal counters, native event order and repair checks below. `TestRefreshMessagesVersion` covers forced defaults; `TestGeminiStableActions` checks stable ingress separately from the SDK path. |
| R05 | `TestRefreshR05ClientVideo`, `TestRefreshR05SignedHistory`, `TestRefreshR05AsyncTool`, `TestRefreshUnboundState` | Native HTTP continuations and incompatible route controls at `97f0eea`; see below. `TestAgentRefreshR05*` is separate codec evidence. |
| R06 | `TestRefreshR06StrictSchema`, `TestAgentRefreshR06*` | Nested strict schema to Responses and Gemini, independent HTTP receiver and reverse validation; incompatible constraints refused with zero sends. This is not proof of generated content conforming on a provider. |
| R07 | `TestRefreshCancelWithMedia` | Upstream cancellation before headers and after a visible delta; one attempt, persisted cancellation, no synthetic attachment in request body capture. |
| R08 | `TestRefreshTerminalWithoutEOF`, `TestSSEGatewayDataFields`, `TestSSEGatewayHeartbeatBudget`, `TestGeminiSettlementRelay`, `TestGeminiSettlementGateway` | Open connections, multiline and invalid frames, absolute attempt budget, malformed tool arguments and persisted outcomes. |
| R09 | `internal/gateway/native_input_retry_test.go`, `TestRefreshLimits`, `TestRefreshRepairContract` | Repair integrity, URL policy, count and aggregate limits. |
| R10 | `internal/gateway/modality_create_test.go`, `internal/gateway/modality_video_e2e_test.go`, image and speech suites listed in the matrix | Existing synthetic image, speech and video dialect tests, settlement and job lifecycle. No external jobs. |
| R11 | `TestRefreshR11AliasSettlement`, `lab/e2e/probes.spec.mjs` and model administration suites | Five shared-alias cases cover routing, error handling, cache, price snapshots and budget deductions. Single Probe progress and failures, discovery and pricing controls. Not a blanket statement about production providers. |
| R12 | `lab/sdk` | SDK receiver controls and installed Hermes serializer versus the original fixture; see [clients](clients.md). |

The additional receiver tests use `Service.Handle`, temporary SQLite and local
HTTP servers. They supplement, rather than inflate, the public 32-case grid.
The 130-row provider matrix is not a count of these subtests. See the
[performance comparison](performance.md) for timing and allocation limits.

## Receiver evidence and boundaries

**R04 — wire revisions.** The [SDK snapshots](clients.md#reproduce-the-request-captures) record direct client-to-fixture JSON, not traffic through the router. The later [Go tests](../../internal/gateway/refresh_revisions_test.go) independently send the selected fields through `Service.Handle`. They compare native JSON after model mapping, parse the client reply and first prove each negative route can dispatch a control. With only an incompatible egress, the following guarded requests return a local 400 with zero receiver calls:

- Both Chat ceiling spellings survive native forwarding and translate to Responses `max_output_tokens: 64` with `store: false`. The separate intermediary cases add `provider.require_parameters: true` to each spelling and require native forwarding instead.
- Both Responses revisions send `store: false`; the newer one adds `storage_routing.routing_key`. A third case removes `store` to isolate routing. For both routing objects, repairs that change, remove or inject the object stop after the original 400. A temperature-only repair makes a second POST.
- Native Messages SSE checks `2023-06-01` with temperature and `2026-10-21` with `speed`, a synthetic unknown request field and one unknown JSON event before the content block. Both deliver the public alias, text and one `message_stop`. The separate speed-only control rejects translation. This is not a vendor event catalogue or an SDK stream test.
- Gemini `ANY` restricts three declarations to two names. Snake case at all levels or at any one level remains native; the same declarations without the restriction can cross protocols. Matching property names inside a Chat tool schema still reach Messages.

**R05 and request guards at `97f0eea`.** [Continuation tests](../../internal/gateway/refresh_continuation_test.go) replay the mock's Responses video read with matching call ID, JPEG/PNG timestamps, audio start and decoded sample hashes; Gemini signed content with two same-name calls and their results; and Messages thinking, running then completed tool results. The incompatible targets are Chat, Messages and Chat respectively. These observations establish replay on a single fixture, not ownership across accounts, signature authenticity, remote storage or actual tool execution. `TestRefreshUnboundState` separately checks unbound references against two eligible providers. `TestRefreshRequestControls` checks Chat `store: false` → Responses, explicit `strict: false` versus omitted Responses function strictness → Chat, and the camel-case Gemini allowlist. The later `TestAgentRefreshR05Storage/storage_only` control removes tools entirely so omitted strictness cannot explain a refusal.

**R08 at `97f0eea`.** A synthetic transport and virtual clock in [sse_delivery_test.go](../../internal/gateway/sse_delivery_test.go) distinguish comment-only timeout (502) from timeout after visible data (HTTP 200, `stream_partial`). Heartbeats cannot extend the 5.5-second attempt; a terminal at four seconds succeeds without EOF. All three log one attempt and no token cost. The [Messages receiver](../../internal/gateway/gemini_settlement_test.go) supplies tool argument fragments to a Gemini client: valid completion emits one `STOP`; malformed arguments before commitment produce 502, while late junk after commitment produces an in-stream error and `stream_partial`, with reported usage retained. Neither failure emits a successful finish. These are synthetic log and delivery checks, not provider billing measurements.

## Pending review cases

These are test expectations, not results from the earlier dev or CI runs. Run them with the offline fixtures before repeating the integration checks:

```bash
go test -count=1 ./internal/gateway ./internal/middleware ./internal/protocols \
  -run '^(TestRejectedInputBodyPrivacy|TestAuthRejectionBodyPrivacy|TestStreamItemOrder.*|TestR08NativeResponsesRecovery)$'
```

| Group | Test and fixture | What to compare |
|---|---|---|
| R05 | [TestRejectedInputBodyPrivacy](../../internal/gateway/native_input_privacy_test.go) and [TestAuthRejectionBodyPrivacy](../../internal/middleware/api_key_auth_privacy_test.go) | Check both gateway request buffers before admission, then the persisted 401 audit row. Compare signed, redacted, escaped and media cases with ordinary text, text at 16 KiB and a marker beyond the cap. |
| R01 | [TestStreamItemOrderMessagesGemini and TestStreamItemOrderMessagesResponses](../../internal/protocols/stream_item_order_test.go) | Compare the position and arguments of a closed empty tool with a start object and fragmented input. Include same-name calls finishing in reverse order on Gemini. Check `TestStreamItemOrderLateArguments`, `TestStreamItemOrderUnfinishedTool` and `TestStreamItemOrderTruncated` separately. |
| R01 | [TestStreamItemOrderResponses](../../internal/protocols/stream_item_order_test.go) | Reconstruct alternating reasoning, text and parallel calls from public SSE events. Match IDs and deltas to `output_index` and compare each finished item with the same slot in `response.completed`. |
| R08 | [TestR08NativeResponsesRecovery](../../internal/gateway/responses_recovery_test.go) | Parse native Responses frames independently and compare client bytes with capture. Check the commitment boundary, partial arguments, missing separator, read errors, usage and provider terminals. |

See the [defect register](bugs.md#pending-review-contracts) for the expected outcomes and limits. These privacy tests do not establish signed-turn layout or issuer binding.

## Reproduce locally

Use only the [isolated lab](../../lab/README.md). Run `bash lab/lab.sh install` for a fresh checkout. Use the pinned bank from lab preparation. Before staging check disk space in the Docker VM and verify the target architecture. Do not run the SDK suite concurrently with Playwright on the same environment.

```bash
export YOLOROUTER_FINGERPRINT_BANK="$PWD/.scratch/lab/data.bin"
go test -count=1 -p 4 ./...
go vet ./...
golangci-lint run --timeout 5m ./...
go test -race -count=1 -p 3 ./internal/protocols/... ./internal/gateway/... ./internal/middleware ./internal/router ./internal/service/safehttp
(cd frontend && npx --no-install vue-tsc -b && npx --no-install vitest run --maxWorkers=3 && npx --no-install vite build)
python3 docs/compatibility/check.py --self-test
python3 docs/compatibility/check.py --registrations
bash lab/lab.sh test dev
bash lab/sdk/smoke.sh dev
bash lab/lab.sh compile arm64
docker build --platform linux/arm64 --pull=false -f lab/Dockerfile -t yolorouter-lab:stage .scratch/lab/image
bash lab/lab.sh stage --prebuilt
bash lab/lab.sh test stage
bash lab/sdk/smoke.sh stage
```

Start dev separately with `bash lab/lab.sh dev`. SDK setup and read-only source paths are in [clients](clients.md). On `fd1cbb8`: 68 Go packages passed, vet and lint passed, 17 packages passed the selected race run. Frontend type check, build and 1,097 Vitest cases passed. CI checks the derived inventory and SDK suite against the built lab image; it does not install Hermes. Check the PR for the final head SHA, actual CI conclusions and independent review status.

## Post-review integration checks

Run `go test -count=1 ./internal/gateway ./internal/protocols -run 'TestRefreshR01Tools|TestRefreshR04|TestRefreshR05|TestTurnLayout.*|TestR08|TestTheModalityStreamsWhatItPromises|TestStreamTools|TestStreamBlock'` with the offline lab configuration. Run the full protocol suite too: the targeted selector is not the entire regression set.

The two-provider R05 controls exercise multiple synthetic accounts. The expected result for a missing owner is no foreign request, not an automatic fallback. R08 distinguishes a terminal without a trailing blank line from an absent terminal. Report the image ID, actual binary version and revision separately; passing a dev run or mounting a binary into a previous container does not verify a newly built staging image.

`TestTurnLayoutIndependentRepresentations` checks complete message groups on
both wires rather than comparing a request with itself. `TestTurnLayoutOrder`
checks positions relative to ordinary parts. `TestTurnLayoutGeminiInstructionScope`
checks both system instruction spellings, with and without signed history.
Use the HTTP continuation tests alongside these in-memory layout checks.

## Final continuation and framing controls

`go test -mod=readonly -count=1 ./internal/gateway ./internal/protocols/...` exercises the following additional receiver and decoder fixtures. Run the same command with `-race` for concurrency checks.

- `internal/gateway/chat_turn_reasoning_test.go` checks native and translated ordinary thinking blocks, same-owner continuation and refusal counters.
- `internal/gateway/gemini_turn_completion_test.go` checks separate candidate completion, grouping and trailing usage.
- `messages_argument_completion_test.go` in gateway and protocols checks malformed, incomplete and unclosed Messages tools on all client wires and decoder limits.
- `internal/gateway/chat_completion_framing_test.go` checks read errors around incomplete Chat records, exactly one final marker and independently parsed recovery frames.

These focused tests supplement the public grid. Direct SDK snapshots, HTTP loopback receivers and the isolated agent cycle are separate sources of evidence. Check the pull request for the tested revision and job links.
