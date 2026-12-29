# Native input verification and remaining work

## What was exercised

Tested on the isolated development and Linux ARM64 staging stacks, 2026-12-29. See the [lab instructions](../../lab/README.md) for setup. No production accounts, operator credentials or paid inference are required. The lab provider is a deterministic test double, not an LLM.

| Check | Evidence | What it establishes |
|---|---|---|
| Chat → Chat | [Relay test](../../lab/e2e/native-input.spec.mjs), [wire observer](../../lab/mock/observer.go) | In a multi-turn request, the receiver reports ordered roles, text hashes, native part types, MIME and SHA-256 of decoded JPEG, PNG, WAV, MP3, MP4, WebM, PDF and TXT bytes. A synthetic URL is compared as a string, not fetched. Both JSON and SSE replies carry the expected observations. |
| Gemini → Chat → Gemini | Same relay test, `checkTranslatedInput` | The public Gemini actions use a Chat-only provider, forcing decoder → IR → encoder. The receiver observes MP4, PDF, PNG and WAV interleaved with text. The client verifies the resulting hashes and a Gemini STOP finish reason for both JSON and SSE. |
| Rejections | Same relay test, `lab-observe` counter | Unknown parts and unbound file references are rejected locally. A valid text-only control increments the counter. Declaring every requested modality except video then yields HTTP 400 naming video, with no new dispatch. The control matters: a counter limited to array content would miss a request stripped to text. |
| Other conversions and failover | [Gateway tests](../../internal/gateway/native_input_test.go) | Synthetic markers check Chat ↔ Responses, Chat → Gemini, Messages → Gemini and Gemini → Chat. Tests also cover incompatible conversions, policy skips, retry after 502, attachment limits and request-body capture. These are not full external provider integrations. |
| Single Probe | [Provider tests](../../internal/service/providerclient/native_probe_test.go), [browser tests](../../lab/e2e/probes.spec.mjs) | The model-import dialog sends three additional checks for eligible single-model probes. Only the expected digits in the response count as confirmation. The mock selects its reply from fixture hashes. Numeric fingerprint rounds and errors are tested separately. |

The [baseline analysis](design.md) describes the original loss. The [routing matrix](routing.md) describes implementation limits; the [provider matrix](protocols.md) distinguishes extensions from official fields. See [Hermes](hermes.md) for separate offline client observations.

## Reproduce

With the lab dependencies installed, run `bash lab/lab.sh dev` and keep it running. In another terminal run `bash lab/lab.sh test dev`. Build the isolated staging image with `bash lab/lab.sh stage`, then run `bash lab/lab.sh test stage`. Do not use the production Compose project. The native-input test creates a temporary mapping and model-scoped lab token, revokes the token and deletes the model in cleanup. Run one suite at a time per stack because the observer counts calls to a shared test model.

The expanded lab tests at `62c1ffa` passed 10/10 on development and 10/10 on rebuilt ARM64 staging. `go vet ./...` and the Go suite with the local fingerprint bank passed (68 packages reporting tests). The frontend suite passed 1,097 tests on the preceding implementation; the follow-up changed the lab only. For current branch and PR CI results use the checks on [PR #1](https://github.com/IvanMihienko/yolorouter/pull/1), not this historical snapshot.

## Boundaries and next steps

- A fixture hash proves transport for that representation. It does not prove the audiovisual decoder, duration limits, usage accounting or comprehension of a real upstream. Verify each mapping with approved synthetic inputs and an explicitly authorized budget before treating it as confirmed.
- Extend independent wire observation to additional target dialects and measure memory at the configured body cap. The existing slow mock cancellation check is not evidence of cancellation during every phase of a large media upload.
- Do not enable provider-hosted file IDs until tenant, provider, credential/project binding, expiry and deletion are defined and tested. Do not silently fetch a URL to work around provider restrictions.
- Test future Hermes serializers against the same fixtures before relying on native delivery through an alias. Client-side omissions cannot be repaired by the gateway.
