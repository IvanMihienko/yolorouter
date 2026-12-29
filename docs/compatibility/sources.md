# Public contract register

Snapshot **2026-12-29 UTC**. [Delta and refresh procedure](changes.md) · [Baseline](matrix.md).
IDs link to first-party pages or tagged releases. Checked is retrieval, not publication, applicability or removal. A rolling guide with no revision is pinned by ID, fact and review date, not guaranteed immutable. Documented means described there, **not** generally available on every deployment. Area is the local review target, not a claim that the file implements the feature. R01–R12 are planned regression IDs (see changes), not results.

## Review targets

- `wire` → `internal/protocols/decode.go`
- `routes` → `internal/router/router.go`
- `input` → `internal/protocols/native_input.go`
- `responses` → `internal/protocols/responses/request_encoder.go`
- `chat` → `internal/protocols/chat/codec.go`
- `messages` → `internal/protocols/claude/encoder.go`
- `gemini` → `internal/protocols/gemini/encoder.go`
- `url` → `internal/protocols/upstream_url.go`
- `catalog` → `internal/service/providerclient/protocol_probe.go`
- `stream` → `internal/gateway/stream.go`
- `image` → `internal/gateway/modality_image.go`
- `video` → `internal/gateway/modality_video.go`
- `speech` → `internal/gateway/modality_audio.go`

## References

ID / link | Checked | API, revision or scope | Status | Observed fact | Area | Test targets
---|---|---|---|---|---|---
[oaMD](https://developers.openai.com/api/docs/changelog.md) | 2026-12-29 | v1 · 2026-12-11 | documented | Astra 6.3 listed for Chat and Responses; native audio highlighted for Responses. | input | R02 R04
[oa63](https://developers.openai.com/api/docs/guides/latest-model/gpt-6.3-astra.md) | 2026-12-29 | 6.2 → 6.3 Astra | documented | No Pro or Ultrafast mode on 6.3; standard reasoning is the Responses default. | responses | R04
[oaall](https://developers.openai.com/api/docs/models.md) | 2026-12-29 | model index | documented | GPT-5.4 mini is a smaller coding and subagent control, not a feature-equivalence guarantee. | chat | R04
[oachat](https://developers.openai.com/api/reference/resources/chat/subresources/completions/methods/create.md) | 2026-12-29 | Chat v1 | documented | messages; input_audio wraps data and format (wav or mp3); omitted store follows project logging. | chat | R01 R02 R04
[oar](https://developers.openai.com/api/reference/resources/responses/methods/create.md) | 2026-12-29 | Responses v1 | documented | input items; store defaults true; audio_url data URL XOR file_id; match video execution. | responses | R02 R04 R05
[oamig](https://developers.openai.com/api/docs/guides/migrate-to-responses.md) | 2026-12-29 | Chat → Responses v1 | documented | Omitted function strictness differs; Responses attempts strict then may resolve false. | responses | R06
[audio](https://developers.openai.com/api/docs/guides/audio-understanding.md) | 2026-12-29 | Responses v1 | documented | Embedded audio data URL or uploaded file; not the nested Chat shape. | input | R02 R12
[video](https://developers.openai.com/api/docs/guides/tools-video-understanding.md) | 2026-12-29 | Responses v1 | documented | video_read with input_video_reference; server file_id or client video_id, correlate by call_id. | input | R02 R05
[chatstream](https://developers.openai.com/api/docs/guides/streaming-responses.md) | 2026-12-29 | Responses v1 SSE | documented | Semantic events include response.completed; output text deltas alone do not prove completion. | stream | R07 R08
[oalist](https://developers.openai.com/api/reference/resources/models/methods/list.md) | 2026-12-29 | Models v1 | documented | List cursor after uses last_id when has_more. | catalog | R11
[oimg](https://developers.openai.com/api/docs/guides/image-generation.md) | 2026-12-29 | Images v1 | documented | GPT Image 2.5 Sunburst and Flare generation and editing. | image | R10
[ospeech](https://developers.openai.com/api/docs/guides/text-to-speech.md) | 2026-12-29 | speech v1 | documented | Speech generation produces audio; see separate retirement schedule. | speech | R10
[oadep](https://developers.openai.com/api/docs/deprecations.md) | 2026-12-29 | v1 lifecycle | mixed lifecycle | Sora 2 shutdown listed for Sep 24, 2026; speech and translation deadlines differ. | video | R10
[ag](https://platform.claude.com/docs/en/api/versioning.md) | 2026-12-29 | 2026-10-21 | documented | Version header required; this revision removes sampling parameters and restricts assistant documents and user citations. | messages | R04
[am](https://platform.claude.com/docs/en/api/migration-2026-10-21.md) | 2026-12-29 | 2023-06-01 → 2026-10-21 | documented | First new defaults: Python 2.0.0, TypeScript 1.0.0. | messages | R04
[abeta](https://platform.claude.com/docs/en/api/beta-headers.md) | 2026-12-29 | anthropic-beta | beta | Select beta features explicitly; independent of API revision. | messages | R04 R05
[clMD](https://platform.claude.com/docs/en/release-notes/overview.md) | 2026-12-29 | 2026-12-09 / 21 | documented | Async tools announcement; Opus and Sonnet 5.6 releases. | messages | R04 R05
[ac](https://platform.claude.com/docs/en/api/messages/create.md) | 2026-12-29 | Messages v1 | documented | Custom direct call: running requires wait_20261101; completed and failed are final; status excludes is_error. | messages | R01 R05
[async](https://platform.claude.com/docs/en/agents-and-tools/tool-use/async-tools) | 2026-12-29 | wait_20261101 | documented | Additional results may follow a running tool result. | messages | R05
[opus-5-6](https://platform.claude.com/docs/en/models/opus-5-6/migration-guide.md) | 2026-12-29 | claude-opus-5-6 | documented | Adaptive thinking even if omitted; disabled returns 400. | messages | R05
[sonnet-5-6](https://platform.claude.com/docs/en/models/sonnet-5-6/migration-guide.md) | 2026-12-29 | claude-sonnet-5-6 | documented | Migration from 5.5 changes thinking and history editing rules. | messages | R05
[acDep](https://platform.claude.com/docs/en/about-claude/model-deprecations.md) | 2026-12-29 | Claude lifecycle | mixed lifecycle | Opus 4.5 retirement is tentative; do not convert not-before dates into deadlines. | messages | R04
[cstream](https://platform.claude.com/docs/en/build-with-claude/streaming.md) | 2026-12-29 | Messages SSE | documented | Block events and message_stop have different scope. | stream | R07 R08
[go](https://ai.google.dev/gemini-api/docs/changelog) | 2026-12-29 | 2026-12-18 / 22 | GA + beta | Helium GA on both APIs; managed Agent.base_environment is deprecated. | gemini | R04 R05
[gvers](https://ai.google.dev/gemini-api/docs/api-versions) | 2026-12-29 | v1 / v1beta | documented | November major SDKs default to stable v1 rather than beta; feature sets differ. | url | R04
[ga2](https://aistudio.google.com/api-reference/generate-content/generate-content.md) | 2026-12-29 | generateContent v1beta | documented | contents and parts, thoughtSignature is opaque. | gemini | R01 R02 R05
[gstream](https://aistudio.google.com/api-reference/generate-content/stream-generate-content.md) | 2026-12-29 | streamGenerateContent v1beta | documented | REST SSE example selects alt=sse. | stream | R07 R08
[gm](https://ai.google.dev/gemini-api/docs/models) | 2026-12-29 | model index | documented | Gemini 4 Neon lists audio, video and documents; this is not proof of any combination. | gemini | R02
[gsig](https://aistudio.google.com/docs/thought-signatures.md?generate-content=true) | 2026-12-29 | Gemini 3 / 4 | documented | Replay first parallel call signature in each step, on its own part. | gemini | R01 R05
[inter](https://ai.google.dev/gemini-api/docs/interactions) | 2026-12-29 | Interactions | documented | Separate input, previous_interaction_id and background execution. | routes | R05
[sig](https://ai.google.dev/gemini-api/docs/thought-signatures) | 2026-12-29 | Interactions | documented | Stateful signature management vs stateless thought steps. | gemini | R05
[gcompat](https://ai.google.dev/gemini-api/docs/openai) | 2026-12-29 | v1beta/openai | documented | Compatible Chat example with gemini-helium; base ends in openai, not v1. | url | R04
[gdep](https://ai.google.dev/gemini-api/docs/deprecations) | 2026-12-29 | Gemini lifecycle | lifecycle | 3.1 Flash-Lite lists a shutdown date and 3.5 Flash-Lite replacement. | gemini | R04
[az](https://learn.microsoft.com/en-us/azure/ai-foundry/openai/api-version-lifecycle) | 2026-12-29 | v1 GA | documented | Resource-specific /openai/v1/; api-version no longer required for v1 GA. | url | R04 R11
[azres](https://learn.microsoft.com/en-us/azure/ai-foundry/openai/how-to/responses) | 2026-12-29 | Responses v1 | documented | Configure resource and deployment; Entra token option. | url | R04 R11
[gcloud](https://cloud.google.com/vertex-ai/generative-ai/docs/model-reference/inference) | 2026-12-29 | generateContent | documented | Project/location scoped cachedContents; contents required. | url | R04 R11
[gauth](https://cloud.google.com/vertex-ai/generative-ai/docs/start/quickstart) | 2026-12-29 | v1 | documented | Project/location path and access-token example. | url | R04 R11
[gvert](https://cloud.google.com/vertex-ai/generative-ai/docs/migrate/openai/overview) | 2026-12-29 | Chat facade | documented | OpenAI library access is a separate interface. | url | R04 R11
[aws](https://docs.aws.amazon.com/bedrock/latest/userguide/conversation-inference.html) | 2026-12-29 | Converse | documented | Converse and ConverseStream are distinct from InvokeModel. | url | R04 R11
[awsapi](https://docs.aws.amazon.com/bedrock/latest/APIReference/API_runtime_Converse.html) | 2026-12-29 | runtime | documented | modelId can identify a foundation model or inference profile. | url | R04 R11
[awscloud](https://docs.aws.amazon.com/bedrock/latest/userguide/api-keys.html) | 2026-12-29 | Bedrock | documented | Bedrock API keys are a documented authentication option. | url | R04 R11
[awso](https://docs.aws.amazon.com/bedrock/latest/userguide/bedrock-mantle.html) | 2026-12-29 | Responses | documented | Bedrock runtime and mantle endpoints documented separately from Converse. | url | R04 R11
[orr](https://openrouter.ai/docs/guides/routing/provider-selection) | 2026-12-29 | routing | documented | provider.require_parameters defaults false; backend selection matters. | wire | R04 R11
[ds](https://api-docs.deepseek.com/updates/) | 2026-12-29 | 2026-12-14 | documented | deepseek-flash moved to V4.1-Flash-1214 without changing the calling method. | wire | R04 R11
[dscompat](https://api-docs.deepseek.com/guides/anthropic_api) | 2026-12-29 | Anthropic facade | documented | Separate /anthropic base; not evidence of full Messages parity. | url | R04 R11
[dsm](https://api-docs.deepseek.com/quick_start/pricing) | 2026-12-29 | model table | documented | Lists deepseek-flash and deepseek-v4-pro and two API formats. | wire | R04 R11
[dthink](https://api-docs.deepseek.com/guides/thinking_mode) | 2026-12-29 | Chat | documented | Pass back previous reasoning_content with tools; without tools it is ignored. | wire | R01 R05
[xai](https://docs.x.ai/docs/guides/function-calling) | 2026-12-29 | Responses | documented | grok-4.7 example returns function_call_output correlated by call_id. | wire | R01 R05
[mist](https://docs.mistral.ai/capabilities/function_calling/) | 2026-12-29 | function calling | documented | Function-calling guide lists mistral-large-latest; moving alias. | wire | R01 R05
[qwen](https://www.alibabacloud.com/help/en/model-studio/qwen-function-calling) | 2026-12-29 | Model Studio | documented | Function calling is model-specific; Qwen Plus and Max series listed. | wire | R01 R05
[kimi](https://platform.moonshot.ai/docs/guide/use-kimi-k2-thinking-model) | 2026-12-29 | Kimi K3 | documented | kimi-k3.2-flash has Preserved Thinking always on and supports reasoning_effort. | wire | R01 R05
[glm](https://docs.z.ai/guides/capabilities/function-calling) | 2026-12-29 | Z.AI | documented | glm-5.4 chat.completions example with functions; separate from China speech. | wire | R01 R05
[mini](https://platform.minimax.io/docs/api-reference/text-openai-api) | 2026-12-29 | Chat | documented | MiniMax-M4 example sets reasoning_effort; US routing has eligibility limits. | wire | R01 R05
[sf](https://docs.siliconflow.com/en/api-reference/chat-completions/chat-completions) | 2026-12-29 | Chat | documented | tools described as functions; Qwen/Qwen3-32B example. | wire | R01 R05
[groq](https://console.groq.com/docs/openai) | 2026-12-29 | OpenAI facade | documented | Lists unsupported fields including messages[].name; do not assume passthrough. | wire | R04 R11
[gchat](https://console.groq.com/docs/models) | 2026-12-29 | model list | documented | Lists llama-3.1-8b-instant; access tier not inferred. | wire | R04 R11
[tog](https://docs.together.ai/docs/function-calling) | 2026-12-29 | function calling | documented | Client executes functions and may return results for follow-up. | wire | R01 R05
[fire](https://docs.fireworks.ai/guides/function-calling) | 2026-12-29 | function calling | documented | Namespaced Kimi example exposes tool_calls. | wire | R01 R05
[vllmd](https://docs.vllm.ai/en/stable/serving/online_serving/) | 2026-12-29 | stable docs | documented | OpenAI-compatible APIs depend on task. | wire | R04 R11
[vtool](https://docs.vllm.ai/en/stable/features/tool_calling/) | 2026-12-29 | stable docs | documented | Automatic tool choice example selects parser and chat template. | wire | R01 R05
[ol](https://docs.ollama.com/api/openai-compatibility) | 2026-12-29 | compatibility guide | documented | Local and cloud surfaces differ; stateless Responses is not conversation storage. | wire | R01 R05
[ll](https://raw.githubusercontent.com/ggml-org/llama.cpp/v1.2.0/tools/server/README.md) | 2026-12-29 | v1.2.0 server README | documented | Jinja and reasoning format are server options. | wire | R01 R05
[stepapi](https://platform.stepfun.com/docs/zh/api-reference/chat/chat-completion-create.md) | 2026-12-29 | Chat | documented | Model field examples include step-3.7-flash. | wire | R04 R11
[baichuan](https://platform.baichuan-ai.com/docs/api) | 2026-12-29 | public landing | limited | M3Plus is mentioned; no wire schema recovered. | wire | R04 R11
[dashi](https://www.alibabacloud.com/help/en/model-studio/qwen-image-api) | 2026-12-29 | Qwen Image | documented | Workspace regional origin and multimodal generation path. | image | R10
[dashv](https://www.alibabacloud.com/help/en/model-studio/text-to-video-api-reference) | 2026-12-29 | Wan 2.7 T2V | documented | Async submit then poll; Singapore and Beijing endpoints. | video | R10
[ark](https://www.volcengine.com/docs/82379/1520757) | 2026-12-29 | Ark v3 | documented | Video task examples include Seedance 2.5 and 2.6. | video | R10
[kdocs](https://klingai.com/llms.txt) | 2026-12-29 | Kling index | limited | Image and video families listed; index does not establish task paths. | video | R10
[mcv](https://platform.minimaxi.com/docs/api-reference/video-generation-v2-create.md) | 2026-12-29 | CN v2 | documented | MiniMax-H3 video_generation accepts typed content; separate task query. | video | R10
[mcs](https://platform.minimaxi.com/docs/api-reference/speech-t2a-http.md) | 2026-12-29 | CN v1 | documented | t2a_v2 on api.minimax.cn; mp3 default. | speech | R10
[mv](https://platform.minimax.io/docs/api-reference/video-generation-t2v) | 2026-12-29 | international v1 | documented | Hailuo text-to-video example on minimax.io is not H3 v2. | video | R10
[scn](https://docs.siliconflow.com/cn/api-reference/audio/create-speech.md) | 2026-12-29 | speech v1 | limited | Reference names .com even in this edition; no proof of .cn metering. | speech | R10
[zs](https://docs.bigmodel.cn/api-reference/%E6%A8%A1%E5%9E%8B-api/%E6%96%87%E6%9C%AC%E8%BD%AC%E8%AF%AD%E9%9F%B3.md) | 2026-12-29 | paas v4 | documented | glm-tts defaults to pcm; wav option, streaming pcm only. | speech | R10
[herm](https://hermes-agent.nousresearch.com/docs/developer-guide/provider-runtime) | 2026-12-29 | Hermes runtime | reference only | Provider plugins declare api_mode and base URL. | input | R12
[hv](https://hermes-agent.nousresearch.com/docs/user-guide/features/vision) | 2026-12-29 | Hermes attachments | reference only | Route-specific video handling; voice notes distinct from audio files. | input | R12
[lit](https://docs.litellm.ai/docs/completion/drop_params) | 2026-12-29 | LiteLLM | reference only | Explicit drop_params can discard unsupported options instead of raising. | routes | R04
[new](https://docs.newapi.pro/en/api/openai-chat/) | 2026-12-29 | New API | reference only | Chat reference lists stream_options and both token caps. | routes | R04
[agent](https://developers.openai.com/api/docs/guides/agents-api.md) | 2026-12-29 | Agents | reference only | Separate agent and session lifecycle. | routes | R04
[live](https://ai.google.dev/gemini-api/docs/live) | 2026-12-29 | Gemini Live | reference only | Live session interface, not SSE generation. | routes | R04
[oliv](https://developers.openai.com/api/docs/guides/realtime.md) | 2026-12-29 | Realtime | reference only | Realtime speech sessions use a separate transport. | routes | R04
[embed](https://developers.openai.com/api/docs/guides/embeddings.md) | 2026-12-29 | Embeddings | reference only | Vector result, not a chat message. | routes | R04
[cembed](https://docs.cohere.com/reference/rerank) | 2026-12-29 | Rerank v2 | reference only | Document ranking, not embedding generation. | routes | R04
[stt](https://developers.openai.com/api/docs/guides/speech-to-text.md) | 2026-12-29 | Audio | reference only | File transcription and deprecated translation endpoint. | routes | R04
[batch](https://developers.openai.com/api/docs/guides/batch.md) | 2026-12-29 | Batch | reference only | Asynchronous processing with file input. | routes | R04
[oafiles](https://developers.openai.com/api/reference/resources/uploads/methods/create.md) | 2026-12-29 | Uploads | reference only | Upload resource assembled from parts. | routes | R04

## Release pins

GitHub public releases/latest at review, linked to the returned tag. RC means a release candidate even if marked latest. Pins are not installations or serializer observations.

ID / link | Checked | Tag | Status | Publication | Area | Test targets
---|---|---|---|---|---|---
[openai-python](https://github.com/openai/openai-python/releases/tag/v3.76.1) | 2026-12-29 | v3.76.1 | release | Published 2026-12-23 UTC; version pin only. | wire | R12
[openai-node](https://github.com/openai/openai-node/releases/tag/v7.82.1) | 2026-12-29 | v7.82.1 | release | Published 2026-12-23 UTC; version pin only. | wire | R12
[anthropic-sdk-python](https://github.com/anthropics/anthropic-sdk-python/releases/tag/v2.25.0) | 2026-12-29 | v2.25.0 | release | Published 2026-12-22 UTC; version pin only. | wire | R12
[anthropic-sdk-typescript](https://github.com/anthropics/anthropic-sdk-typescript/releases/tag/sdk-v1.25.0) | 2026-12-29 | sdk-v1.25.0 | release | Published 2026-12-22 UTC; version pin only. | wire | R12
[python-genai](https://github.com/googleapis/python-genai/releases/tag/v3.12.0) | 2026-12-29 | v3.12.0 | release | Published 2026-12-18 UTC; version pin only. | wire | R12
[js-genai](https://github.com/googleapis/js-genai/releases/tag/v3.12.0) | 2026-12-29 | v3.12.0 | release | Published 2026-12-18 UTC; version pin only. | wire | R12
[hermes-agent](https://github.com/NousResearch/hermes-agent/releases/tag/v1.1.2) | 2026-12-29 | v1.1.2 | release | Published 2026-12-28 UTC; version pin only. | wire | R12
[claude-code](https://github.com/anthropics/claude-code/releases/tag/v2.1.358) | 2026-12-29 | v2.1.358 | release | Published 2026-12-24 UTC; version pin only. | wire | R12
[codex](https://github.com/openai/codex/releases/tag/rust-v0.180.0) | 2026-12-29 | rust-v0.180.0 | release | Published 2026-12-23 UTC; version pin only. | wire | R12
[gemini-cli](https://github.com/google-gemini/gemini-cli/releases/tag/v0.74.1) | 2026-12-29 | v0.74.1 | release | Published 2026-12-17 UTC; version pin only. | wire | R12
[opencode](https://github.com/anomalyco/opencode/releases/tag/v2.7.0) | 2026-12-29 | v2.7.0 | release | Published 2026-12-29 UTC; version pin only. | wire | R12
[vllm](https://github.com/vllm-project/vllm/releases/tag/v0.36.0) | 2026-12-29 | v0.36.0 | release | Published 2026-12-25 UTC; version pin only. | wire | R12
[ollama](https://github.com/ollama/ollama/releases/tag/v0.40.26) | 2026-12-29 | v0.40.26 | release | Published 2026-12-24 UTC; version pin only. | wire | R12
[llama.cpp](https://github.com/ggml-org/llama.cpp/releases/tag/v1.2.0) | 2026-12-29 | v1.2.0 | release | Published 2026-12-16 UTC; version pin only. | wire | R12
[litellm](https://github.com/BerriAI/litellm/releases/tag/v1.115.1) | 2026-12-29 | v1.115.1 | release | Published 2026-12-25 UTC; version pin only. | wire | R12
[new-api](https://github.com/QuantumNous/new-api/releases/tag/v1.0.0-rc.53) | 2026-12-29 | v1.0.0-rc.53 | RC | Published 2026-12-17 UTC; version pin only. | wire | R12

## Limits of this snapshot

No published contract was verified for Hashrate. Do not assign it another gateway’s semantics. A local preset is not a vendor statement. Kling’s public index establishes model families, not the exact codec paths; Baichuan’s landing page did not expose a usable request schema. SiliconFlow’s linked speech schema names a different host from the local CN branch. Retain these as unresolved until a matching public reference or approved sanitized contract exists. Release notes and API schemas do not establish installed versions or actual SDK serialization. No provider traffic, installation inspection or credentialed discovery was used.
