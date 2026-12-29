# Verification and limits

## Scope of proof

The reference router was built at `db5166b` in an isolated worktree with a separate SQLite store. The same synthetic receiver and three-turn grid ran against it and the revised dev router. The base passed all 32 text routes. The revised router at `438f319` passed all 42 Playwright tests on dev and on the embedded Linux ARM64 build, including the same 32 routes. These are retained routes, not 32 newly supported models. The receiver checks path, mapped model, ordered roles and mode before returning its marker. The client checks the marker, terminal and usage, including the late Chat usage chunk.

Both environments passed the isolated SDK suite and the full Hermes run separately. A successful negative control in R12 means a real client limitation was reproduced, not that the attachment arrived. No provider account, billing claim or live model evaluation is involved. The inventory is deliberately larger than the set of measured outcomes. A unit test is not promoted to a positive gateway observation.

## Regression map

| Group | Where to reproduce | What was checked |
|---|---|---|
| R01 | `internal/protocols/agent_refresh_test.go`, `lab/sdk/hermes_smoke.py` | History and stream conversion across the codec pairs, reverse results, exact numbers, interleaving and a single real agent tool cycle. |
| R02 | `lab/e2e/native-input.spec.mjs` | Ordered decoded hashes for mixed Chat and Gemini input, Messages PDF, both Responses audio shapes to Chat. Not every distinct media combination. |
| R03 | `TestRefreshSkipIncompatibleMapping`, `native-input.spec.mjs` | Skip text-only candidate, count dispatches and verify a local refusal. |
| R04 | `TestRefreshMessagesVersion`, `TestGeminiStableActions`, `lab/sdk/official.py` | Native Messages versions, stable and beta Google generation, legacy and standard media representations. |
| R05 | `TestAgentRefreshR05*`, `TestRefreshVideo*`, `TestRefreshRunningTool` | Signatures and native state at codec level; no provider-owned file registry or hosted tool execution. |
| R06 | `TestAgentRefreshR06*` | Portable structured formats, legacy schema boundaries, rejection of incompatible conversions. This is not proof of generated content conforming on a provider. |
| R07 | `TestRefreshCancelWithMedia` | Upstream cancellation before headers and after a visible delta; one attempt, persisted cancellation, no synthetic attachment in request body capture. |
| R08 | `TestRefreshTerminalWithoutEOF`, `internal/gateway/modality_text_stream_test.go` | Persistent connection after completion, multiline JSON, broken and truncated streams. |
| R09 | `internal/gateway/native_input_retry_test.go`, `TestRefreshLimits` | Repair integrity, URL policy, count and aggregate limits. |
| R10 | `internal/gateway/modality_video_e2e_test.go`, image and speech suites listed in the matrix | Existing synthetic image, speech and video dialect tests, settlement and job lifecycle. No external jobs. |
| R11 | `lab/e2e/probes.spec.mjs`, `internal/gateway` and model administration suites | Single Probe progress and failures, discovery, pricing and retry controls. Not a blanket statement about production providers. |
| R12 | `lab/sdk` | SDK receiver controls and installed Hermes serializer versus the original fixture; see [clients](clients.md). |

## Reproduce locally

Use only the [isolated lab](../../lab/README.md). Run `bash lab/lab.sh install` for a fresh checkout. Use the pinned bank from lab preparation. Before staging check disk space in the Docker VM and verify the target architecture. Do not run the SDK suite concurrently with Playwright on the same environment.

```bash
export YOLOROUTER_FINGERPRINT_BANK="$PWD/.scratch/lab/data.bin"
go test -count=1 -p 4 ./...
go vet ./...
golangci-lint run --timeout 5m ./...
go test -race -count=1 -p 3 ./internal/protocols/... ./internal/gateway/... ./internal/middleware ./internal/router
(cd frontend && npx --no-install vue-tsc -b && npx --no-install vitest run --maxWorkers=3 && npx --no-install vite build)
python3 docs/compatibility/check.py
bash lab/lab.sh test dev
bash lab/sdk/smoke.sh dev
bash lab/lab.sh compile arm64
docker build --platform linux/arm64 --pull=false -f lab/Dockerfile -t yolorouter-lab:stage .scratch/lab/image
bash lab/lab.sh stage --prebuilt
bash lab/lab.sh test stage
bash lab/sdk/smoke.sh stage
```

Start dev separately with `bash lab/lab.sh dev`. SDK setup and read-only source paths are in [clients](clients.md). On the application revision: 68 Go packages passed, vet and lint passed, 16 packages passed the selected race run. Frontend type check, build and 1,097 Vitest cases passed. CI checks the derived inventory and SDK suite against the built lab image; it does not install Hermes. Check the PR for the final head SHA, actual CI conclusions and independent review status.
