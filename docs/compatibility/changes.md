# Contract changes and review procedure

**Review date: 2026-12-29 UTC.** Baseline: `db5166b8803bda816153681ea8a1fe75b3109534`. Short IDs below resolve in the [public source register](sources.md). The [matrix](matrix.md) separates targets from observations. The contract review uses published specifications. The matrix also cites previously recorded [isolated lab results](verification.md), [client observations](clients.md) and local tests. It does not report live provider results. Release pins are comparison targets, not evidence of execution or a dependency update.

## What changes a request on the same path?

### OpenAI

- **Dec 11, 2026** (`oaMD`, `oa63`): `gpt-6.3-astra` is listed for Chat and Responses. Relative to `gpt-6.2-astra`, do not carry over `reasoning.mode: pro` or `service_tier: ultrafast`. Omitted Responses reasoning mode defaults to standard. A requested tier is a cost/latency decision, not a harmless spelling change. Keep smaller coding models separate (`oaall`).
- **Chat → Responses** (`oachat`, `oar`, `oamig`): compare `messages` with `input` plus `instructions`, `max_completion_tokens` with `max_output_tokens`, `response_format` with `text.format`, and tool arguments/results by call ID rather than output item ID. Chat functions default non-strict; Responses attempts strict when omitted and may resolve to `strict: false` if it cannot normalize. Test explicit true and false, missing, null where legal, nested required keys and extra properties. Omitted Chat `store` follows project logging; Responses documents true by default. Never silently enable persistence or replay `previous_response_id` on a different account.
- **Audio** (`audio`, `oar`, `oachat`): at the content-part level Chat uses `type: input_audio` plus nested `input_audio.data` and `input_audio.format` (`wav` or `mp3`). Responses uses that type with a **sibling** `audio_url` containing a base64 data URL **or** `file_id`, exactly one. Remote HTTP audio is not the documented Responses form. Compare source exclusivity, decoded bytes, MIME and order at the receiver. A positive inline test proves nothing about uploaded files or speech generation.
- **Video analysis** (`video`, `oar`): `input_video_reference` and `video_read` must agree on `execution`. Server uses `file_id`; client uses `video_id` and answers the call. Pair `video_read_call` and `video_read_call_output` by `call_id`. Test interval boundaries, frame times and audio start; a read can deliver just frames or just audio. Do not equate compatible-server `video_url` or `input_video` with this tool, enable it implicitly, or treat `/v1/videos` as analysis.
- **Discovery** (`oalist`): OpenAI documents `after` from `last_id` when `has_more`. The baseline shared data-page parser in `internal/service/providerclient/protocol_probe.go` selects `after_id`; test page two per wire before changing it. The Gemini page parser uses `pageToken` instead. A catalogue is not a successful dispatch.

### Anthropic

- `ag`, `am`, `ac`, `abeta`: `/v1/messages` is **not** the complete version. The version guide requires `anthropic-version` despite the generated create reference marking the header optional. Explicitly test both `2023-06-01` (baseline encoder) and `2026-10-21` (Python SDK 2.0.0 and TS SDK 1.0.0 onward per migration guide). Do not globally upgrade a legacy request. On the newer revision, sending `temperature`, `top_p` or `top_k` returns 400 for every model, as do an assistant-level document or user text with nonempty citations, including inside search results. The migration guide describes default temperature 1.0 when omitted; **do not inject it**. Test `anthropic-beta` independently with the corresponding feature. Scope by hosting platform and model.
- `clMD`, `opus-5-6`, `sonnet-5-6`: **Dec 21, 2026** launches. Opus 5.5 thinking/tool settings carry over to 5.6, but review retention and prior-turn edits. Sonnet 5.5 → 5.6 changes default effort from high to medium, disallows disabled thinking and errors on earlier-turn edits by default. With 5.6 keep adaptive thinking, signed blocks and ordering intact. Test tool continuations with delayed summaries independently from visible text. Never reconstruct hidden state.
- `clMD`, `async`, `ac`: **Dec 9, 2026** announcement. A direct custom tool can receive `tool_result.status: running` with `wait_20261101` declared. Keep the call open for later user results. `completed` and `failed` are final. `status` and `is_error` are mutually exclusive; absent status, `is_error: true` means failed, otherwise completed. A destination that can express only a final result cannot accept running as ordinary success.

### Google

- `gvers`, `ga2`, `gstream`: the **November 2026 major SDK releases** changed the default from `v1beta` to `v1`. Stable and beta are not interchangeable. The REST examples still show `v1beta`, including `:streamGenerateContent?alt=sse`. At the baseline the registered ingress is `/v1beta/models/:modelaction`; `internal/protocols/upstream_url.go` treats a final segment starting with `v` + digit as versioned, but for Gemini substitutes `v1beta` for literal `v1` and inserts beta if absent. Exercise absolute, prefixed, versioned and trailing-slash bases and explicit SDK overrides. The compatible `/v1beta/openai/` example (`gcompat`) is a **Chat** interface; check the resulting suffix rather than assuming a second `/v1` is wanted.
- `go`, `gm`: `gemini-helium` announced GA **Dec 18, 2026**, succeeding `gemini-4-hydrogen`. Keep that control and a separate `gemini-4-neon` multimodal target. A list of modalities does not define permitted mixtures.
- `gsig`, `ga2`: for Gemini 3/4 function calling, replay the returned `thoughtSignature` on the original part. In a parallel step the **first** function call carries the signature; repeat for each sequential step in the turn. Do not merge parts or fabricate missing signatures. Test multiple candidates, blocked responses, usage and ordered `functionResponse` replay. The generic signatures landing page (`sig`) describes **Interactions**, not this wire. `inter` distinguishes stored state via `previous_interaction_id` from stateless thought steps.

## Lifecycle watch

Announcement or notice | Effective date | Scope and action | Source
---|---|---|---
2026-03-24 | 2026-09-24 | Sora 2 IDs listed as shut down. Keep the router video job API distinct from those model IDs. | oadep
2026-10-01 | 2027-01-06 | `tts-1`, `tts-1-hd` and listed `gpt-4o-mini-tts` variants: retain legacy tests; do not silently substitute a realtime model. | oadep
2026-12-22 | 2027-01-15 | Managed `Agent.base_environment` scheduled removal; migration to `environment` or `template`, not both old and new on one create. | go
2026-11-23 | 2027-01-22 (tentative) | `claude-opus-4-5-20251101`; distinguish a tentative retirement from an active model’s earliest possible date. | acDep
2026-08-26 | 2027-02-26 | `/v1/audio/translations` deprecated; realtime translation is a different contract. | oadep, stt
Not established | 2027-05-07 | `gemini-3.1-flash-lite` shutdown listed; replacement `gemini-3.5-flash-lite`. May 7, 2026 was release, not necessarily notice. | gdep

## Scope and provider boundaries

**A — preserve existing operations.** See the generated route, preset, host, probe, capability-prefix and import inventories. Chat, Responses, Messages and Gemini are the provider vocabulary, not four vendor allowlists. Image, audio and video protocol IDs are not additional `provider_type` values. Include model discovery, alias and price overrides, native pass-through, both translation directions, model selection, shared limits, controlled repair, opt-in vision fallback, terminal handling, error dialects and accounting. Public video create/status/content/cancel/extensions are A even when only some dialects can perform an operation. Test `input_reference`, first/last frame and reference image/video/audio independently. Reserve, poll, callback, cancel and settle against one owner and task; never retry an uncertain create as a fresh paid operation.

**B — compatible extensions.** Versioned prefixes, supported fields, new opaque events and provider differences on existing transports stay B, not C just because a translation is hard. Check the exact backend for `require_parameters` (OpenRouter defaults false, `orr`). `deepseek-flash` changed underneath a stable alias on Dec 14 (`ds`); tool history requires previous `reasoning_content` when tools are supplied, not when absent (`dthink`). Kimi preserved thinking is model-specific (`kimi`). Match each model and region independently. Local server release pins do not pin served templates, parsers or discovery. `lit` describes optional parameter dropping, while `new` exposes both token caps and streaming options; neither proves how this router should translate or what those gateways tested. Compare a preserved field, explicit refusal, selected route and receiver capture rather than copying defaults.

**Regional and media differences.** Dot-prefixed host literals in the matrix are suffix checks, not arbitrary brand matches. DashScope distinguishes compatible text from native regional origins including workspace `*.maas.aliyuncs.com`; verify path rebuilding and legacy Wan vs typed media (`dashi`, `dashv`). Ark documents a 2.6 task example (`ark`); the baseline capability prefixes list 2.0/2.5. Absence from the table alone does not prove refusal. Check preset `api.minimaxi.com` separately from `api.minimax.cn` TTS and H3 v2, and the international Hailuo v1 example (`mini`, `mcs`, `mcv`, `mv`). Zhipu speech’s local WAV default differs from documented PCM (`zs`); check omitted vs explicit format and response MIME. Verify actual cache/read/write, reasoning and media units separately from totals. Matrix units describe test meters, not authoritative vendor pricing. Unknown rates are not zero.

**Cloud review.** Azure v1 resource and deployment names, region, key or Entra auth differ from a generic model (`az`, `azres`). Vertex project/location, access-token scope, cached resources and Chat facade are distinct (`gauth`, `gcloud`, `gvert`). Bedrock Converse/ConverseStream use model or inference profile IDs and AWS authorization; Bedrock keys and separate Responses endpoints exist (`aws`, `awsapi`, `awscloud`, `awso`). Compatible JSON does not establish direct cloud support. Keep working compatible HTTP subsets in A/B; only missing cloud identity, transport and state infrastructure belongs in C.

### New surface assessment at the baseline

No separate public registrations for the following were found in `internal/router/router.go`. These are demand signals from documentation, not measured usage. Require a concrete client trace before declaring a new route necessary. Do not add a catch-all proxy.

Surface | Reuse or evaluate in B | Additional mechanism if needed in C
---|---|---
Gemini Interactions (`inter`, `sig`) | Stateless HTTP request, typed steps, usage | Bind stored interaction IDs to tenant/project/account, retain expiry and background handles.
OpenAI Responses continuation and Agents (`oar`, `agent`) | Existing Responses is A; validate inline replay and explicit storage policy | Durable session ownership, action deduplication and recovery for agent sessions.
Realtime / Live (`oliv`, `live`) | Reuse admission, limits and usage semantics only | WebSocket/WebRTC session lifecycle, backpressure, cancellation and time-based metering.
Embeddings and rerank (`embed`, `cembed`) | Separate bounded JSON endpoints if a client needs them | Vector dimensions, document batches and new price units require explicit limits and accounting.
Transcription / translation (`stt`, `oadep`) | Reuse multipart limits and binary validation; check shutdown first | Duration billing, retention and any realtime replacement require separate review.
Files / Uploads (`oafiles`, `audio`) | Validate inline data separately; never auto-upload | Tenant-scoped handles, part integrity, quotas, expiry and deletion before accepting portable IDs.
Batches / long operations (`batch`, `inter`) | Existing video task lifecycle stays A | Persist per-item ownership and results, reconcile uncertain submits and idempotent billing.

## Evidence and refresh

`matrix.json` is authoritative. `client`, `ingress`, `operation`, `mode`, `profile`, `model`, `egress`, `feature` form the unique key. Wire tokens are review labels, not promised endpoints; `rolling` means no immutable revision established. An unknown model or synthetic fixture explicitly marks a research gap. SDK pins are targets; the historical Hermes `v1.0.2` observation in [native-input](../native-input/hermes.md) does not establish behavior in the `v1.1.2` release (`hermes-agent`, `herm`, `hv`). Compare Claude Code, Codex, Gemini CLI and OpenCode at their own release pins, not by inferring behavior from SDK versions.

- **Capability**: yes/no/conditional/unknown for the stated contract only. Inputs, outputs, mixtures, hosted tools and job operations are independent. Unknown details remain open, including provider-specific usage, schema subsets, cache, errors and region restrictions.
- **Before / after**: record `result`, `route`, `evidence` and `test` per phase. Initial `unknown` is not a failed test. Use `path#TestName` for Go, or `path#literal marker` for other local evidence. Attach the exact case, not an adjacent test. Test symbols attached to adapters are related existing checks only. The checker validates references, not executions or correctness. No live verification is authorized by this document.
- **Results**: `success` requires native or lossless translation and receiver proof. Record `fallback` separately for explicit opt-in. `rejected` means a verified intentional refusal, not successful support. Unexpected rejection or corruption is `failed`; use `deferred` with the reason in `limitation`. Never promote a release, SDK serialization or unit observation to gateway proof. Keep `none`, `documentation`, `sdk`, `unit`, `gateway`, `live` distinct. `unknown` route is unassessed; `not_implemented` needs an explicit scope finding.
- **Deltas**: newly evidenced = non-success → success (including previously untested); retained = success → success; corrected refusals = failed → verified rejection only; lost = success → failure, rejection or fallback; not reverified = success → unknown/deferred. The updated text grid requires 32 successes independent of the other rows. The reference must match its measured 28 successes and four failures. A single observed phase is not proof of both dev and staging. Keep environment results separately.
- **Test targets**: R01 parallel tools; R02 mixed inputs; R03 pre-dispatch selection; R04 wire revisions; R05 state and signatures; R06 schema; R07 cancellation; R08 stream termination; R09 repair and limits; R10 media jobs; R11 alias, capability and cost; R12 serializer boundary. Grid IDs expand the Playwright test name template with ingress, forced egress and mode.

### Evidence boundaries for this snapshot

- **Grid:** Both phases require all 32 distinct three-turn text cases (including four failing reference streams) with `gateway` evidence from the full `grid.spec.mjs` test template. Same wire means `native`; different wires mean `lossless_translation` for this fixture only. The random public alias maps to `lab-grid-openai`, `lab-grid-responses`, `lab-grid-anthropic` or `lab-grid-gemini` by destination. [Verification](verification.md) records the runs; the checker does not rerun them or retroactively attest later assertion changes.
- **Baseline:** Outside the grid, only `local-terminal` has a recorded baseline result ([G06/G07](bugs.md)). An existing test or a prior lab note without a matching baseline run does not establish `before`. The two non-grid `after` successes are the Chat JSON ordered mix at `lab-observe` and the single dispatch to `compatible-only` after skipping a text-only candidate. Neither establishes newly implemented support.
- **Controls:** Skip and cancellation use `mixedParts` (text, MP4, PDF, WAV, text), not an image request. The cancellation mock sees one attempt and the gateway logs 499. `TestNativeInputURLFailover` sends a single video URL, preserves it on each attempt and ends at 502 with one or two sends depending on policy. These controls establish behavior, not completed delivery, a local refusal or a gateway defect. Their delivery results and routes stay `unknown`.
- **R12:** Installed `hermes-agent@v1.0.2` (`750c82d`) is the sole installed-version exception to the release pins. Separate Chat-style WAV and PDF inputs became text-only in the Responses converter **before HTTP**. The lab used Responses ingress and a Chat destination (`lab-observe`); the direct Chat PDF control retained the file. The failure belongs to the installed serializer, not the gateway or unexecuted `v1.1.2`.
- **R10/R11:** Unit references cover only the named operation or component in `limitation`, never a provider result. For example, `kling-image-o1` has path-selection evidence, not the `kling-v3-omni` generation run. Do not transfer Ark results from a different Seedance revision, generic image or speech fixtures to named models, or a single probe to bulk. The catalog lookup checks the public ID; the retry case checks settled prices, not cache accounting.

The reviewed key changes replace placeholder grid and local model names, correct the terminal and URL-policy targets and identify the installed client and Chat destination. The row IDs, tiers, regression groups and denominator are unchanged.

### Next review, without network-dependent CI

1. Keep this snapshot in version control. Recheck the linked first-party pages, release tags and migration dates manually; note redirects, model, region and preview gates. Do not update behavior from fetched text. Compare SDK releases to the previous pins and independently capture synthetic serializer output only in an authorized offline lab.
2. For each changed contract, compare the normalized rows below by `(wire, kind, path)`. Keep one line per field/event. Additions and removals are separate lines; edit type, presence, default and enum independently. `unspecified` means not established here, never null. Preserve old wire fixtures and add positive plus negative receiver cases. This is a selected change watchlist, not a complete OpenAPI mirror.
3. Review `git diff --word-diff=plain <previous-review> -- docs/compatibility/changes.md docs/compatibility/sources.md` against the prior review commit. Compare both sides of any documentation/serializer discrepancy. If only a public guide is available, retain the lower evidence level. Review source inventory drift and denominator changes explicitly; the scope digest covers sorted IDs, tiers, targets and keys, not observations. Do not change the digest to hide a failure.
4. After editing evidence run `python3 docs/compatibility/check.py --write` to rebuild only the derived view, then `python3 docs/compatibility/check.py` for the offline check. Add `--self-test` to exercise in-memory corruptions of grid coverage, results, routes, evidence, fixture IDs, client attribution and unsupported successes. The inventory reads selected declaration sites, not a full Go/TypeScript parser. Inspect new dispatch branches manually even when the checker passes.

Wire | Kind | Path | Type / variants | Presence | Default | Source
---|---|---|---|---|---|---
Chat | field | input_audio.format | wav, mp3 | required in audio object | unspecified | oachat
Chat | field | tools.function.strict | boolean | optional | non-strict | oamig
Responses | field | tools.strict | boolean | optional | attempt strict | oamig
Responses | field | store | boolean or null | optional | true if omitted | oar
Responses | field | input_audio.audio_url | data URL string | XOR file_id | unspecified | oar
Responses | field | input_video_reference.execution | client, server | match tool | unspecified | video
Responses | item | video_read_call_output | object | correlate by call_id | unspecified | video
Responses | event | response.completed | object | successful completion | unspecified | chatstream
Messages | header | anthropic-version | date string | required by version guide | SDK-major dependent | ag, am
Messages | field | temperature | number | removed in 2026-10-21 | omit | ag
Messages | field | tool_result.status | running, completed, failed | optional | derived from is_error | ac
Messages | event | message_stop | object | message boundary | unspecified | cstream
Gemini | path | API version | v1, v1beta | select per feature | v1 in November major SDKs | gvers
Gemini | field | Part.thoughtSignature | opaque string | conditional replay | unspecified | gsig
