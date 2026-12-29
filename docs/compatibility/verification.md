# Verification and limits

## Scope of proof

The reference router was built at `db5166b` in an isolated worktree with a separate SQLite store. The same synthetic receiver and three-turn grid ran against it and the revised dev router. The original checks passed 32/32 on both routers but missed invalid client event sequences. With the stricter parser and the same mock, the reference passed **28/32**. Three Responses client streams (Chat, Messages and Gemini upstreams) had missing terminal message output. A Messages client receiving Responses upstream text saw a content block before `message_start`. The revised gateway and fixtures at `9ee200e` and again at `fd1cbb8` passed **32/32** in both dev and Linux ARM64 staging, with **49/49** Playwright tests per environment including parser controls and two additional stable Gemini actions. These are four corrected stream contracts and 28 retained cases, not 32 new models. The receiver checks path, mapped model, ordered roles and mode before returning its marker. The client checks the marker, terminal and usage, including the late Chat usage chunk.

Both environments passed the isolated SDK suite and the full Hermes run separately. A successful negative control in R12 means a real client limitation was reproduced, not that the attachment arrived. No provider account, billing claim or live model evaluation is involved. The inventory is deliberately larger than the set of measured outcomes. A unit test is not promoted to a positive gateway observation.

## Regression map

| Group | Where to reproduce | What was checked |
|---|---|---|
| R01 | `TestRefreshR01Tools`, `internal/protocols/agent_refresh_test.go`, `lab/sdk/hermes_smoke.py` | All 16 pairs: two same-name calls, exact numbers, fragments where supported and reversed results on the second HTTP request. Separate real agent cycle with one tool. |
| R02 | `TestRefreshMedia`, `lab/e2e/native-input.spec.mjs` | 50 JSON/SSE cases across 16 protocol pairs and the additional Responses audio dialect. Ordered hashes, metadata, invalid base64 and unsupported input controls. Messages uses the common image/document subset. |
| R03 | `TestRefreshSkipIncompatibleMapping`, `native-input.spec.mjs` | Skip text-only candidate, count dispatches and verify a local refusal. |
| R04 | `TestRefreshMessagesVersion`, `TestGeminiStableActions`, `lab/sdk/official.py` | Native Messages versions, stable and beta Google generation, legacy and standard media representations. |
| R05 | `TestAgentRefreshR05*`, `TestRefreshVideo*`, `TestRefreshRunningTool`, `TestRefreshUnboundState` | Signatures and native state at codec level; no provider-owned file registry or hosted tool execution. |
| R06 | `TestRefreshR06StrictSchema`, `TestAgentRefreshR06*` | Nested strict schema to Responses and Gemini, independent HTTP receiver and reverse validation; incompatible constraints refused with zero sends. This is not proof of generated content conforming on a provider. |
| R07 | `TestRefreshCancelWithMedia` | Upstream cancellation before headers and after a visible delta; one attempt, persisted cancellation, no synthetic attachment in request body capture. |
| R08 | `TestRefreshTerminalWithoutEOF`, `internal/gateway/modality_text_stream_test.go` | Persistent connection after completion, multiline JSON, broken and truncated streams. |
| R09 | `internal/gateway/native_input_retry_test.go`, `TestRefreshLimits`, `TestRefreshRepairContract` | Repair integrity, URL policy, count and aggregate limits. |
| R10 | `internal/gateway/modality_create_test.go`, `internal/gateway/modality_video_e2e_test.go`, image and speech suites listed in the matrix | Existing synthetic image, speech and video dialect tests, settlement and job lifecycle. No external jobs. |
| R11 | `TestRefreshR11AliasSettlement`, `lab/e2e/probes.spec.mjs` and model administration suites | Five shared-alias cases cover routing, error handling, cache, price snapshots and budget deductions. Single Probe progress and failures, discovery and pricing controls. Not a blanket statement about production providers. |
| R12 | `lab/sdk` | SDK receiver controls and installed Hermes serializer versus the original fixture; see [clients](clients.md). |

The additional receiver tests use `Service.Handle`, temporary SQLite and local
HTTP servers. They supplement, rather than inflate, the public 32-case grid.
The 130-row provider matrix is not a count of these subtests. See the
[performance comparison](performance.md) for timing and allocation limits.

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
bash lab/lab.sh test dev
bash lab/sdk/smoke.sh dev
bash lab/lab.sh compile arm64
docker build --platform linux/arm64 --pull=false -f lab/Dockerfile -t yolorouter-lab:stage .scratch/lab/image
bash lab/lab.sh stage --prebuilt
bash lab/lab.sh test stage
bash lab/sdk/smoke.sh stage
```

Start dev separately with `bash lab/lab.sh dev`. SDK setup and read-only source paths are in [clients](clients.md). On `fd1cbb8`: 68 Go packages passed, vet and lint passed, 17 packages passed the selected race run. Frontend type check, build and 1,097 Vitest cases passed. CI checks the derived inventory and SDK suite against the built lab image; it does not install Hermes. Check the PR for the final head SHA, actual CI conclusions and independent review status.