# Compatibility baseline

2026-12-29 · `db5166b8803bda816153681ea8a1fe75b3109534` · generated from [matrix.json](matrix.json).

[Sources](sources.md) · [Changes and evidence rules](changes.md)

Rows describe test targets, **not available routes**. Capability refers to the specified contract, not the gateway. Unknown is neither support nor denial. Test symbols in the inventory are review anchors only. Prices are unknown unless independently sourced. A cancellation or an expected upstream error does not count as successful delivery.

## Coverage

Set | Phase | Rows | success | fallback | rejected | failed | unknown | deferred
---|---|---|---|---|---|---|---|---
All | before | 130 | 28 | 0 | 0 | 5 | 97 | 0
All | after | 130 | 34 | 0 | 0 | 1 | 89 | 6
Grid | before | 32 | 28 | 0 | 0 | 4 | 0 | 0
Grid | after | 32 | 32 | 0 | 0 | 0 | 0 | 0
Other | before | 98 | 0 | 0 | 0 | 1 | 97 | 0
Other | after | 98 | 2 | 0 | 0 | 1 | 89 | 6

Set | newly evidenced | retained | corrected refusals | lost | not reverified
---|---|---|---|---|---
All | 6 | 28 | 0 | 0 | 0
Grid | 4 | 28 | 0 | 0 | 0
Other | 2 | 0 | 0 | 0 | 0

## Provider research

Profile | Family | Status | Sources | Rows
---|---|---|---|---
openai | OpenAI | documented | oaMD, oa63, oaall, oachat, oar, oamig, audio, video, oalist, oimg, ospeech, oadep | 21
anthropic | Anthropic | documented | ag, am, abeta, clMD, ac, async, opus-5-6, sonnet-5-6, acDep, cstream | 8
google | Google Gemini | documented | go, gvers, ga2, gstream, gm, gsig, inter, sig, gcompat, gdep | 8
azure | Azure OpenAI / Microsoft Foundry | cloud boundary | az, azres | 1
vertex | Vertex AI / Google Cloud | cloud boundary | gcloud, gauth, gvert | 1
bedrock | AWS Bedrock | cloud boundary | aws, awsapi, awscloud, awso | 1
openrouter | OpenRouter | facade | orr | 1
hashrate | Hashrate | unresolved | — | 1
compatible | Other OpenAI / Anthropic facades | unresolved | — | 1
deepseek | DeepSeek | documented | ds, dscompat, dsm, dthink | 2
xai | xAI / Grok | documented | xai | 1
mistral | Mistral | documented | mist | 1
qwen | Qwen / DashScope | documented | qwen, dashi, dashv | 8
moonshot | Moonshot / Kimi | documented | kimi | 1
zhipu | Zhipu / GLM | documented | glm, zs | 2
minimax | MiniMax | documented | mini, mcv, mcs, mv | 7
siliconflow | SiliconFlow | partial | sf, scn | 2
groq | Groq | documented | groq, gchat | 1
together | Together | documented | tog | 1
fireworks | Fireworks | documented | fire | 1
vllm | vLLM | deployment dependent | vllm, vllmd, vtool | 1
ollama | Ollama | deployment dependent | ollama, ol | 1
llama.cpp | llama.cpp | deployment dependent | llama.cpp, ll | 1
kling | Kling | partial | kdocs | 7
volcengine | Volcengine Ark | documented | ark | 5
stepfun | StepFun | documented | stepapi | 1
baichuan | Baichuan | partial | baichuan | 1
yolorouter | YoloRouter Cloud | preset only | — | 1
router | YoloRouter fork | local only | — | 42

## Source inventory

Preset values are UI defaults, not provider attestations.

Preset | Base | Wires | Probe prefill
---|---|---|---
yolorouter | `https://api.yolorouter.com/v1` | openai, anthropic, gemini, responses | glm-5.2
deepseek | `https://api.deepseek.com/v1` | openai | deepseek-v4-flash
moonshot | `https://api.moonshot.cn/v1` | openai | kimi-latest
zhipu | `https://open.bigmodel.cn/api/paas/v4` | openai | glm-5.2
zhipu_coding | `https://open.bigmodel.cn/api/coding/paas/v4` | openai | glm-5.2
qwen | `https://dashscope.aliyuncs.com/compatible-mode/v1` | openai | qwen-plus
siliconflow | `https://api.siliconflow.cn/v1` | openai | deepseek-ai/DeepSeek-V4-Flash
minimax | `https://api.minimaxi.com/v1` | openai | MiniMax-M3
stepfun | `https://api.stepfun.com/v1` | openai | step-3.7-flash
baichuan | `https://api.baichuan-ai.com/v1` | openai | —
volcengine | `https://ark.cn-beijing.volces.com/api/v3` | openai | —

**Routes:** `GET /v1/models`, `GET /v1/models/*model`, `GET /v1/videos/:id`, `GET /v1/videos/:id/content`, `POST /v1/audio/speech`, `POST /v1/chat/completions`, `POST /v1/images/edits`, `POST /v1/images/generations`, `POST /v1/messages`, `POST /v1/models/:modelaction`, `POST /v1/responses`, `POST /v1/videos`, `POST /v1/videos/:id/cancel`, `POST /v1/videos/:id/extensions`, `POST /v1beta/models/:modelaction`

**Provider Types:** `anthropic`, `gemini`, `openai`, `responses`

**Gemini Actions:** `generateContent`, `streamGenerateContent`

**Import Fields:** `ProviderModelName`, `ModelName`, `InputPrice`, `OutputPrice`, `CacheWritePrice`, `CacheReadPrice`, `MaxOutput`, `AudioUnitPrice`, `OutputModalities`, `InputModalities`, `ContextLength`, `SupportsTools`, `SupportsReasoning`, `Temperature`

**Speech:** `siliconflow`, `zhipu`, `openai`, `minimax`

**Video Probes:** `ark`, `dashscope`, `kling`, `minimax`

Media Hosts | Literals in code
---|---
internal/protocols/audio/dialect.go | api.siliconflow.cn, open.bigmodel.cn
internal/protocols/audio/minimax.go | api.minimax.cn
internal/protocols/images/dashscope.go | .dashscope-intl.aliyuncs.com, .dashscope.aliyuncs.com, .maas.aliyuncs.com, dashscope-intl.aliyuncs.com, dashscope.aliyuncs.com
internal/protocols/images/kling.go | .klingai.com
internal/protocols/native_input.go | generativelanguage.googleapis.com
internal/protocols/videos/ark.go | .volces.com
internal/protocols/videos/dashscope.go | .dashscope-intl.aliyuncs.com, .dashscope.aliyuncs.com, .maas.aliyuncs.com, dashscope-intl.aliyuncs.com, dashscope.aliyuncs.com
internal/protocols/videos/kling.go | .klingai.com
internal/protocols/videos/minimax.go | api.minimax.cn
internal/service/providerclient/provider_client.go | dashscope.aliyuncs.com

Video Prefixes | Literals in code
---|---
ark | doubao-seedance-2-5-flash-, doubao-seedance-2-5-, doubao-seedance-2-0-fast-, doubao-seedance-2-0-mini-, doubao-seedance-2-0-
dashscope | wan3.0-video, wan2.7-t2v, wan2.7-i2v
kling | kling-4.0-flash, kling-4.0, kling-3.0-turbo, kling-3.0
minimax | minimax-h3-max, minimax-h3-highspeed, minimax-h3-lite, minimax-h3

Adapter or shared surface | Boundary | Related tests (not results)
---|---|---
registry | provider_type and protocol_endpoints use the four text IDs. Empty extra URL reuses base. Unknown read defaults to openai; invalid writes rejected. Check prefixed joins and version overrides. | `TestSupportedSet`<br>`TestValidateEndpoints`<br>`TestJoinUpstreamURL`
catalog | OpenAI-like data/after_id vs Gemini models/pageToken. Models response dialect also checks anthropic-version. Separate alias, upstream ID, declarations, overrides and price slots. | `TestModelObjectsCarryOutputModalities`<br>`TestImportProviderModelsCapabilityAdjudication`<br>`TestEveryProbeSpecIsFullyPopulated`
probe | Check text, stream (dashscope.aliyuncs.com max_tokens=32 branch), functions, vision, edit name heuristic and standalone fingerprint transport. No bulk paid checks. | `TestProbeProviderModelShapeFollowsTheDeclaration`<br>`TestNativeProbeRequiresContent`<br>`TestFingerprintTransport`
media-probe | Video submit/first query, speech voices and Kling image polling are not conversation probes. | `TestVideoGenerationProbeRecordsSubmitAndFirstQuery`<br>`TestSpeechGenerationProbeOmitsVoiceWhereTheDialectDefaults`<br>`TestKlingImageProbePassesOnSucceedTask`
chat | Chat messages, function calls, response and usage chunks. | `TestOpenAIWireUsage_AnthropicUpstreamEmitsGross`
responses | Ordered input and output items, call_id and typed stream events. | `TestEncodeResponsesInput_MultipleToolResults`
messages | Message blocks, tool_use_id, x-api-key, version and selected beta headers. | `TestClaudeStreamEncoder_ToolCalls`<br>`TestDecodeToolResult_ProducesBlockToolResult`
gemini | Action in path; x-goog-api-key; verify alt=sse and part identity. | `TestParseGeminiPathGenerateContent`<br>`TestParseGeminiPathStreamGenerateContent`<br>`TestGeminiDecodeRequest_BasicChat`
native | Check generativelanguage.googleapis.com /files/ guard, mixtures, repair, URL policies and separate opt-in image description. | `TestNativeInputTranslation`<br>`TestNativeInputNoPartial`<br>`TestNativeInputLocalGuards`<br>`TestUndeclaredModelPassesThroughUntouched`
delivery | Receiver, terminal, usage, policy, cancellation and error envelopes; recheck every attempt. | `TestClassifyUpstreamStatus`<br>`TestReportedUsageGate`<br>`TestNativeInputRetryAndRefusal`
image | Generic generations and edits; verify mask and multipart, SSE partials, qwen-image-/wanx-/wan2. size spelling. | `TestImageGenerationPassthroughEndToEnd`<br>`TestImageEditPassthroughEndToEnd`<br>`TestImageStreamGenerationEndToEnd`
dash-image | Regional origin /api/v1/services/aigc/multimodal-generation/generation. Generation and edits; test URL-only, no mask and no stream gates. | `TestDashScopeImageEndToEnd`<br>`TestImageEditDashScopeEndToEnd`
kling-image | kling-v3 → /v1/images/generations; kling-v3-omni and kling-image-o1 → /v1/images/omni-image. Poll, URL result; reject edits and streaming. | `TestKlingImageEndToEnd`<br>`TestKlingOmniImageEndToEnd`<br>`TestKlingImagePerCandidateRefusals`
speech | Generic mp3 default; gateway character meter, not a quote. | `TestSpeechServesBytesAndSettlesByCharacter`
zhipu-speech | open.bigmodel.cn wav default locally, pcm option; character meter. | `TestSpeechZhipuDialectServesWavByDefault`
silicon-speech | api.siliconflow.cn mp3/opus/wav/pcm, prefixed voice, UTF-8 bytes locally. | `TestSpeechSiliconFlowMeterCountsBytes`<br>`TestSpeechGenerationProbeSendsTheSiliconFlowPrefixedVoice`
mini-speech | api.minimax.cn /v1/t2a_v2 hex; MiniMax characters, distinguish estimate and returned usage. | `TestSpeechMiniMaxHexHappyPathBillsOfficialCharacters`
video | No generic OpenAI video egress. Check slot, duration, resolution, option gates, create once, content ownership and settlement. | `TestDialectModelListsHaveCapabilityRows`<br>`TestMultipartSlotsAsFileParts`
cancel | DashScope POST cancel, Ark and MiniMax DELETE; no corresponding Kling branch here. | `TestCancelRouting`<br>`TestCancelRaceUpstreamTerminal`
extend | Ark and DashScope only; source-specific restrictions apply. | `TestExtensionSubmit`<br>`TestExtensionPinsSourceCandidate`
dash-video | Origin /api/v1/services/aigc/video-generation/video-synthesis then /api/v1/tasks/. Legacy flat vs typed media, wan2.2 duration exception. | `TestVideoSubmitAndPollEndToEnd`<br>`TestVideoLegacyFamilySubmitsFlatForm`<br>`TestEncodeDashScopeSubmitWan22DropsDuration`
ark-video | /api/v3/contents/generations/tasks; typed content; video-token billing mode on import. | `TestArkVideoSubmitAndPollEndToEnd`<br>`TestArkVideoReferenceAndFailurePaths`
kling-video | /text-to-video/ or /image-to-video/ plus selected model, /tasks?task_ids= poll. Local paths, not confirmed by index. | `TestKlingVideoSubmitAndPollEndToEnd`<br>`TestKling40SubmitsWithinItsRange`<br>`TestKlingVideoReferenceRidesContents`
mini-video | CN H3 /v2/video_generation then /v2/query/video_generation/{id}. Do not conflate international v1. | `TestMiniMaxVideoSubmitAndPollEndToEnd`<br>`TestMiniMaxVideoReferenceRidesFirstFrame`

## Text grid

Phase cells: result / route / evidence / test if recorded.

ID | Tier / target | Client | Ingress | Operation / mode | Profile | Model | Egress | Feature | Capability | Before | After
---|---|---|---|---|---|---|---|---|---|---|---
grid-chat-chat-json | A / grid | HTTP/1.1 | openai:v1 | generate / json | router | lab-grid-openai | openai:v1 | text | unknown | success / native / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / native / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-chat-chat-stream | A / grid | HTTP/1.1 | openai:v1 | generate / stream | router | lab-grid-openai | openai:v1 | text | unknown | success / native / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / native / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-chat-responses-json | A / grid | HTTP/1.1 | openai:v1 | generate / json | router | lab-grid-responses | responses:v1 | text | unknown | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-chat-responses-stream | A / grid | HTTP/1.1 | openai:v1 | generate / stream | router | lab-grid-responses | responses:v1 | text | unknown | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-chat-messages-json | A / grid | HTTP/1.1 | openai:v1 | generate / json | router | lab-grid-anthropic | anthropic:v1@2023-06-01 | text | unknown | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-chat-messages-stream | A / grid | HTTP/1.1 | openai:v1 | generate / stream | router | lab-grid-anthropic | anthropic:v1@2023-06-01 | text | unknown | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-chat-gemini-json | A / grid | HTTP/1.1 | openai:v1 | generate / json | router | lab-grid-gemini | gemini:v1beta | text | unknown | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-chat-gemini-stream | A / grid | HTTP/1.1 | openai:v1 | generate / stream | router | lab-grid-gemini | gemini:v1beta | text | unknown | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-responses-chat-json | A / grid | HTTP/1.1 | responses:v1 | generate / json | router | lab-grid-openai | openai:v1 | text | unknown | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-responses-chat-stream | A / grid | HTTP/1.1 | responses:v1 | generate / stream | router | lab-grid-openai | openai:v1 | text | unknown | failed / unknown / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-responses-responses-json | A / grid | HTTP/1.1 | responses:v1 | generate / json | router | lab-grid-responses | responses:v1 | text | unknown | success / native / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / native / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-responses-responses-stream | A / grid | HTTP/1.1 | responses:v1 | generate / stream | router | lab-grid-responses | responses:v1 | text | unknown | success / native / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / native / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-responses-messages-json | A / grid | HTTP/1.1 | responses:v1 | generate / json | router | lab-grid-anthropic | anthropic:v1@2023-06-01 | text | unknown | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-responses-messages-stream | A / grid | HTTP/1.1 | responses:v1 | generate / stream | router | lab-grid-anthropic | anthropic:v1@2023-06-01 | text | unknown | failed / unknown / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-responses-gemini-json | A / grid | HTTP/1.1 | responses:v1 | generate / json | router | lab-grid-gemini | gemini:v1beta | text | unknown | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-responses-gemini-stream | A / grid | HTTP/1.1 | responses:v1 | generate / stream | router | lab-grid-gemini | gemini:v1beta | text | unknown | failed / unknown / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-messages-chat-json | A / grid | HTTP/1.1 | anthropic:v1@2023-06-01 | generate / json | router | lab-grid-openai | openai:v1 | text | unknown | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-messages-chat-stream | A / grid | HTTP/1.1 | anthropic:v1@2023-06-01 | generate / stream | router | lab-grid-openai | openai:v1 | text | unknown | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-messages-responses-json | A / grid | HTTP/1.1 | anthropic:v1@2023-06-01 | generate / json | router | lab-grid-responses | responses:v1 | text | unknown | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-messages-responses-stream | A / grid | HTTP/1.1 | anthropic:v1@2023-06-01 | generate / stream | router | lab-grid-responses | responses:v1 | text | unknown | failed / unknown / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-messages-messages-json | A / grid | HTTP/1.1 | anthropic:v1@2023-06-01 | generate / json | router | lab-grid-anthropic | anthropic:v1@2023-06-01 | text | unknown | success / native / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / native / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-messages-messages-stream | A / grid | HTTP/1.1 | anthropic:v1@2023-06-01 | generate / stream | router | lab-grid-anthropic | anthropic:v1@2023-06-01 | text | unknown | success / native / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / native / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-messages-gemini-json | A / grid | HTTP/1.1 | anthropic:v1@2023-06-01 | generate / json | router | lab-grid-gemini | gemini:v1beta | text | unknown | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-messages-gemini-stream | A / grid | HTTP/1.1 | anthropic:v1@2023-06-01 | generate / stream | router | lab-grid-gemini | gemini:v1beta | text | unknown | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-gemini-chat-json | A / grid | HTTP/1.1 | gemini:v1beta | generate / json | router | lab-grid-openai | openai:v1 | text | unknown | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-gemini-chat-stream | A / grid | HTTP/1.1 | gemini:v1beta | generate / stream | router | lab-grid-openai | openai:v1 | text | unknown | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-gemini-responses-json | A / grid | HTTP/1.1 | gemini:v1beta | generate / json | router | lab-grid-responses | responses:v1 | text | unknown | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-gemini-responses-stream | A / grid | HTTP/1.1 | gemini:v1beta | generate / stream | router | lab-grid-responses | responses:v1 | text | unknown | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-gemini-messages-json | A / grid | HTTP/1.1 | gemini:v1beta | generate / json | router | lab-grid-anthropic | anthropic:v1@2023-06-01 | text | unknown | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-gemini-messages-stream | A / grid | HTTP/1.1 | gemini:v1beta | generate / stream | router | lab-grid-anthropic | anthropic:v1@2023-06-01 | text | unknown | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / lossless_translation / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-gemini-gemini-json | A / grid | HTTP/1.1 | gemini:v1beta | generate / json | router | lab-grid-gemini | gemini:v1beta | text | unknown | success / native / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / native / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}
grid-gemini-gemini-stream | A / grid | HTTP/1.1 | gemini:v1beta | generate / stream | router | lab-grid-gemini | gemini:v1beta | text | unknown | success / native / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'} | success / native / gateway / lab/e2e/grid.spec.mjs#grid-${ingress}-${out}-${stream ? 'stream' : 'json'}

## Feature and provider targets

Phase cells: result / route / evidence / test if recorded.

ID | Tier / target | Client | Ingress | Operation / mode | Profile | Model | Egress | Feature | Capability | Before | After
---|---|---|---|---|---|---|---|---|---|---|---
tools-chat-json | A / R01 | openai-python@v3.76.1 | openai:v1 | generate / json | openai | gpt-6.3-astra | openai:v1 | parallel tools | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/protocols/agent_refresh_test.go#TestAgentRefreshR01History
tools-chat-stream | A / R01 | openai-python@v3.76.1 | openai:v1 | generate / stream | openai | gpt-6.3-astra | openai:v1 | parallel tools | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/protocols/agent_refresh_test.go#TestAgentRefreshR01Stream
tools-responses-json | A / R01 | openai-python@v3.76.1 | responses:v1 | generate / json | openai | gpt-6.3-astra | responses:v1 | parallel tools | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/protocols/agent_refresh_test.go#TestAgentRefreshR01History
tools-responses-stream | A / R01 | openai-python@v3.76.1 | responses:v1 | generate / stream | openai | gpt-6.3-astra | responses:v1 | parallel tools | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/protocols/agent_refresh_test.go#TestAgentRefreshR01Stream
tools-messages-json | A / R01 | anthropic-sdk-python@v2.25.0 | anthropic:v1@2026-10-21 | generate / json | anthropic | claude-opus-5-6 | anthropic:v1@2026-10-21 | parallel tools | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/protocols/agent_refresh_test.go#TestAgentRefreshR01History
tools-messages-stream | A / R01 | anthropic-sdk-python@v2.25.0 | anthropic:v1@2026-10-21 | generate / stream | anthropic | claude-opus-5-6 | anthropic:v1@2026-10-21 | parallel tools | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/protocols/agent_refresh_test.go#TestAgentRefreshR01Stream
tools-gemini-json | A / R01 | python-genai@v3.12.0 | gemini:v1beta | generate / json | google | gemini-helium | gemini:v1beta | parallel tools | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/protocols/agent_refresh_test.go#TestAgentRefreshR01History
tools-gemini-stream | A / R01 | python-genai@v3.12.0 | gemini:v1beta | generate / stream | google | gemini-helium | gemini:v1beta | parallel tools | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/protocols/agent_refresh_test.go#TestAgentRefreshR01Stream
chat-audio | B / R02 | HTTP/1.1 | openai:v1 | generate / json | openai | Chat audio-capable family | openai:v1 | audio part | conditional | unknown / unknown / documentation | unknown / unknown / documentation
responses-audio-inline | B / R02 | HTTP/1.1 | responses:v1 | generate / json | openai | gpt-6.3-astra | responses:v1 | audio inline | yes | unknown / unknown / documentation | unknown / unknown / unit / internal/gateway/refresh_test.go#TestRefreshResponsesAudio
responses-audio-file | B / R02 | HTTP/1.1 | responses:v1 | generate / json | openai | gpt-6.3-astra | responses:v1 | audio file | yes | unknown / unknown / documentation | unknown / unknown / documentation
read-client | B / R05 | HTTP/1.1 | responses:v1 | generate / json | openai | gpt-6.3-astra | responses:v1 | video read client | yes | unknown / unknown / documentation | unknown / unknown / unit / internal/gateway/refresh_test.go#TestRefreshVideo
read-server | B / R05 | HTTP/1.1 | responses:v1 | generate / json | openai | gpt-6.3-astra | responses:v1 | video read server | yes | unknown / unknown / documentation | unknown / unknown / documentation
strict | B / R06 | HTTP/1.1 | openai:v1 | generate / json | openai | GPT family | responses:v1 | strict schema | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/protocols/agent_refresh_test.go#TestAgentRefreshR06Schema
astra-prev | B / R04 | HTTP/1.1 | responses:v1 | generate / json | openai | gpt-6.2-astra | responses:v1 | migration control | unknown | unknown / unknown / documentation | unknown / unknown / documentation
fast | B / R04 | HTTP/1.1 | responses:v1 | generate / json | openai | gpt-5.4-mini | responses:v1 | coding control | unknown | unknown / unknown / documentation | unknown / unknown / documentation
state | B / R05 | HTTP/1.1 | responses:v1 | generate / json | openai | GPT family | responses:v1 | continuation | unknown | unknown / unknown / documentation | unknown / unknown / documentation
opus-5-5 | B / R05 | HTTP/1.1 | anthropic:v1@2023-06-01 | generate / json | anthropic | claude-opus-5-5 | anthropic:v1@2023-06-01 | thinking + history | unknown | unknown / unknown / documentation | unknown / unknown / documentation
opus-5-6 | B / R05 | HTTP/1.1 | anthropic:v1@2026-10-21 | generate / json | anthropic | claude-opus-5-6 | anthropic:v1@2026-10-21 | thinking + history | unknown | unknown / unknown / documentation | unknown / unknown / documentation
sonnet-5-5 | B / R05 | HTTP/1.1 | anthropic:v1@2023-06-01 | generate / json | anthropic | claude-sonnet-5-5 | anthropic:v1@2023-06-01 | thinking + history | unknown | unknown / unknown / documentation | unknown / unknown / documentation
sonnet-5-6 | B / R05 | HTTP/1.1 | anthropic:v1@2026-10-21 | generate / json | anthropic | claude-sonnet-5-6 | anthropic:v1@2026-10-21 | thinking + history | unknown | unknown / unknown / documentation | unknown / unknown / documentation
async | B / R05 | HTTP/1.1 | anthropic:v1@2026-10-21 | generate / json | anthropic | Claude Messages family | anthropic:v1@2026-10-21 | async results | conditional | unknown / unknown / documentation | unknown / unknown / unit / internal/gateway/refresh_test.go#TestRefreshRunningTool
pdf | B / R02 | HTTP/1.1 | anthropic:v1@2026-10-21 | generate / json | anthropic | Claude Messages family | anthropic:v1@2026-10-21 | PDF | unknown | unknown / unknown / documentation | unknown / unknown / documentation
gemini-helium | B / R05 | HTTP/1.1 | gemini:v1 | generate / json | google | gemini-helium | gemini:v1 | version and signature | unknown | unknown / unknown / documentation | unknown / unknown / documentation
gemini-control | B / R05 | HTTP/1.1 | gemini:v1 | generate / json | google | gemini-4-hydrogen | gemini:v1 | version and signature | unknown | unknown / unknown / documentation | unknown / unknown / documentation
gemini-neon | B / R05 | HTTP/1.1 | gemini:v1 | generate / json | google | gemini-4-neon | gemini:v1 | version and signature | unknown | unknown / unknown / documentation | unknown / unknown / documentation
gemini-openai | B / R04 | HTTP/1.1 | openai:v1 | generate / json | google | gemini-helium | openai:v1beta/openai | OpenAI facade | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-azure-responses | B / R11 | HTTP/1.1 | responses:v1 | generate / json | azure | Azure deployment ID | azure-openai:v1 | candidate contract | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-vertex-gemini | C / R11 | HTTP/1.1 | gemini:v1beta | generate / json | vertex | Gemini on Google Cloud | vertex:v1 | candidate contract | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-bedrock-messages | C / R11 | HTTP/1.1 | anthropic:v1@2026-10-21 | generate / json | bedrock | foundation model or inference profile | Converse:runtime | candidate contract | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-openrouter-chat | B / R11 | HTTP/1.1 | openai:v1 | generate / json | openrouter | openai/gpt-5-mini | openrouter:v1 | candidate contract | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-hashrate-chat | B / R11 | HTTP/1.1 | openai:v1 | generate / json | hashrate | unknown | unknown:unknown | candidate contract | unknown | unknown / unknown / none | unknown / unknown / none
family-compatible-messages | B / R11 | HTTP/1.1 | anthropic:v1@2026-10-21 | generate / json | compatible | unknown | unknown:unknown | candidate contract | unknown | unknown / unknown / none | unknown / unknown / none
family-deepseek-chat | B / R11 | HTTP/1.1 | openai:v1 | generate / json | deepseek | deepseek-flash | openai:rolling | candidate contract | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-deepseek-messages | B / R11 | HTTP/1.1 | anthropic:v1@2026-10-21 | generate / json | deepseek | deepseek-v4-pro | anthropic:rolling | candidate contract | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-xai-responses | B / R11 | HTTP/1.1 | responses:v1 | generate / json | xai | grok-4.7 | responses:v1 | candidate contract | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-mistral-chat | B / R11 | HTTP/1.1 | openai:v1 | generate / json | mistral | mistral-large-latest | openai:v1 | candidate contract | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-qwen-chat | B / R11 | HTTP/1.1 | openai:v1 | generate / json | qwen | Qwen Plus | openai:compatible-mode/v1 | candidate contract | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-moonshot-chat | B / R11 | HTTP/1.1 | openai:v1 | generate / json | moonshot | kimi-k3.2-flash | openai:rolling | candidate contract | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-zhipu-chat | B / R11 | HTTP/1.1 | openai:v1 | generate / json | zhipu | glm-5.4 | openai:rolling | candidate contract | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-minimax-chat | B / R11 | HTTP/1.1 | openai:v1 | generate / json | minimax | MiniMax-M4 | openai:v1 | candidate contract | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-siliconflow-chat | B / R11 | HTTP/1.1 | openai:v1 | generate / json | siliconflow | Qwen/Qwen3-32B | openai:v1 | candidate contract | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-groq-chat | B / R11 | HTTP/1.1 | openai:v1 | generate / json | groq | llama-3.1-8b-instant | openai:openai/v1 | candidate contract | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-together-chat | B / R11 | HTTP/1.1 | openai:v1 | generate / json | together | Together function-calling models | openai:rolling | candidate contract | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-fireworks-chat | B / R11 | HTTP/1.1 | openai:v1 | generate / json | fireworks | accounts/fireworks/models/kimi-k2-instruct-0905 | openai:rolling | candidate contract | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-vllm-chat | B / R11 | HTTP/1.1 | openai:v1 | generate / json | vllm | template-selected model | openai:v1@v0.36.0 | candidate contract | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-ollama-responses | B / R11 | HTTP/1.1 | responses:v1 | generate / json | ollama | gpt-oss:20b | responses:v1@v0.40.26 | candidate contract | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-llama.cpp-chat | B / R11 | HTTP/1.1 | openai:v1 | generate / json | llama.cpp | GGUF chat model | openai:v1@v1.2.0 | candidate contract | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-stepfun-chat | B / R11 | HTTP/1.1 | openai:v1 | generate / json | stepfun | step-3.7-flash | openai:v1 | candidate contract | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-baichuan-chat | B / R11 | HTTP/1.1 | openai:v1 | generate / json | baichuan | unknown | openai:v1 | candidate contract | unknown | unknown / unknown / documentation | unknown / unknown / documentation
family-yolorouter-chat | B / R11 | HTTP/1.1 | openai:v1 | generate / json | yolorouter | unknown | openai:v1 | candidate contract | unknown | unknown / unknown / none | unknown / unknown / none
image-gpt-image-2.5-sunburst-generate | A / R10 | HTTP/1.1 | images:v1 | generations / json | openai | gpt-image-2.5-sunburst | images:v1 | image generate | unknown | unknown / unknown / documentation | unknown / unknown / documentation
image-gpt-image-2.5-sunburst-edit | A / R10 | HTTP/1.1 | images:v1 | edits / multipart | openai | gpt-image-2.5-sunburst | images:v1 | image edit | unknown | unknown / unknown / documentation | unknown / unknown / documentation
image-gpt-image-2.5-sunburst-stream | A / R10 | HTTP/1.1 | images:v1 | generations / stream | openai | gpt-image-2.5-sunburst | images:v1 | image stream | unknown | unknown / unknown / documentation | unknown / unknown / documentation
dash-image-qwen-image-2.0-pro-generate | A / R10 | HTTP/1.1 | images:v1 | generations / json | qwen | qwen-image-2.0-pro | multimodal-generation:api/v1 | image generate | unknown | unknown / unknown / documentation | unknown / unknown / documentation
dash-image-qwen-image-2.0-pro-edit | A / R10 | HTTP/1.1 | images:v1 | edits / multipart | qwen | qwen-image-2.0-pro | multimodal-generation:api/v1 | image edit | unknown | unknown / unknown / documentation | unknown / unknown / documentation
kling-image-kling-v3-generate | A / R10 | HTTP/1.1 | images:v1 | generations / json | kling | kling-v3 | images:v1 | image generate | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/gateway/modality_image_kling_test.go#TestKlingImageEndToEnd
kling-image-kling-image-o1-generate | A / R10 | HTTP/1.1 | images:v1 | generations / json | kling | kling-image-o1 | omni-image:v1 | image generate | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/protocols/images/kling_test.go#TestKlingImageModelAndPathRouting
speech | A / R10 | HTTP/1.1 | audio:v1 | speech / binary | openai | tts-1 | audio:v1 | speech output | unknown | unknown / unknown / documentation | unknown / unknown / documentation
mini-speech | A / R10 | HTTP/1.1 | audio:v1 | speech / binary | minimax | MiniMax speech | t2a_v2:v1 | speech output | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/gateway/modality_audio_e2e_test.go#TestSpeechMiniMaxHexHappyPathBillsOfficialCharacters
zhipu-speech | A / R10 | HTTP/1.1 | audio:v1 | speech / binary | zhipu | glm-tts | audio:paas/v4 | speech output | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/service/providerclient/speech_probe_test.go#TestSpeechGenerationProbeOmitsVoiceWhereTheDialectDefaults
silicon-speech | A / R10 | HTTP/1.1 | audio:v1 | speech / binary | siliconflow | SiliconFlow speech | audio:v1 | speech output | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/gateway/modality_audio_e2e_test.go#TestSpeechSiliconFlowMeterCountsBytes
dash-video-create | A / R10 | HTTP/1.1 | videos:v1 | create / job | qwen | wan2.7-t2v | DashScope:api/v1 | job create | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/gateway/modality_video_e2e_test.go#TestVideoSubmitAndPollEndToEnd
dash-video-status | A / R10 | HTTP/1.1 | videos:v1 | status / job | qwen | wan2.7-t2v | DashScope:api/v1 | job status | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/gateway/modality_video_e2e_test.go#TestVideoSubmitAndPollEndToEnd
dash-video-content | A / R10 | HTTP/1.1 | videos:v1 | content / job | qwen | wan2.7-t2v | DashScope:api/v1 | job content | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/gateway/modality_video_e2e_test.go#TestVideoSubmitAndPollEndToEnd
dash-video-cancel | A / R10 | HTTP/1.1 | videos:v1 | cancel / job | qwen | wan2.7-t2v | DashScope:api/v1 | job cancel | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/gateway/video_cancel_test.go#TestCancelForwarding
dash-video-extensions | A / R10 | HTTP/1.1 | videos:v1 | extensions / job | qwen | wan2.7-i2v | DashScope:api/v1 | job extensions | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/gateway/video_extension_test.go#TestExtensionRowAndReserve
ark-video-create | A / R10 | HTTP/1.1 | videos:v1 | create / job | volcengine | doubao-seedance-2-5-260628 | Ark:api/v3 | job create | unknown | unknown / unknown / documentation | unknown / unknown / documentation
ark-video-status | A / R10 | HTTP/1.1 | videos:v1 | status / job | volcengine | doubao-seedance-2-5-260628 | Ark:api/v3 | job status | unknown | unknown / unknown / documentation | unknown / unknown / documentation
ark-video-content | A / R10 | HTTP/1.1 | videos:v1 | content / job | volcengine | doubao-seedance-2-5-260628 | Ark:api/v3 | job content | unknown | unknown / unknown / documentation | unknown / unknown / documentation
ark-video-cancel | A / R10 | HTTP/1.1 | videos:v1 | cancel / job | volcengine | doubao-seedance-2-5-260628 | Ark:api/v3 | job cancel | unknown | unknown / unknown / documentation | unknown / unknown / documentation
ark-video-extensions | A / R10 | HTTP/1.1 | videos:v1 | extensions / job | volcengine | doubao-seedance-2-5-260628 | Ark:api/v3 | job extensions | unknown | unknown / unknown / documentation | unknown / unknown / documentation
kling-video-create | A / R10 | HTTP/1.1 | videos:v1 | create / job | kling | kling-4.0 | Kling:unversioned | job create | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/gateway/modality_video_e2e_test.go#TestKling40SubmitsWithinItsRange
kling-video-status | A / R10 | HTTP/1.1 | videos:v1 | status / job | kling | kling-4.0 | Kling:unversioned | job status | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/gateway/modality_video_e2e_test.go#TestKling40SubmitsWithinItsRange
kling-video-content | A / R10 | HTTP/1.1 | videos:v1 | content / job | kling | kling-4.0 | Kling:unversioned | job content | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/gateway/modality_video_e2e_test.go#TestKlingSlotsE2E
kling-video-cancel | A / R10 | HTTP/1.1 | videos:v1 | cancel / job | kling | kling-4.0 | Kling:unversioned | job cancel | unknown | unknown / unknown / documentation | unknown / unknown / documentation
kling-video-extensions | A / R10 | HTTP/1.1 | videos:v1 | extensions / job | kling | kling-4.0 | Kling:unversioned | job extensions | unknown | unknown / unknown / documentation | unknown / unknown / documentation
mini-video-create | A / R10 | HTTP/1.1 | videos:v1 | create / job | minimax | MiniMax-H3 | MiniMax:v2 | job create | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/gateway/modality_video_e2e_test.go#TestMiniMaxVideoSubmitAndPollEndToEnd
mini-video-status | A / R10 | HTTP/1.1 | videos:v1 | status / job | minimax | MiniMax-H3 | MiniMax:v2 | job status | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/gateway/modality_video_e2e_test.go#TestMiniMaxVideoSubmitAndPollEndToEnd
mini-video-content | A / R10 | HTTP/1.1 | videos:v1 | content / job | minimax | MiniMax-H3 | MiniMax:v2 | job content | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/gateway/modality_video_e2e_test.go#TestMiniMaxVideoSubmitAndPollEndToEnd
mini-video-cancel | A / R10 | HTTP/1.1 | videos:v1 | cancel / job | minimax | MiniMax-H3 | MiniMax:v2 | job cancel | unknown | unknown / unknown / documentation | unknown / unknown / unit / internal/gateway/video_cancel_test.go#TestCancelForwarding
mini-video-extensions | A / R10 | HTTP/1.1 | videos:v1 | extensions / job | minimax | MiniMax-H3 | MiniMax:v2 | job extensions | unknown | unknown / unknown / documentation | unknown / unknown / documentation
local-catalog | A / R11 | HTTP/1.1 | models:v1 | catalog / json | router | synthetic fixture | models:v1 | alias and override | unknown | unknown / unknown / none | unknown / unknown / unit / internal/gateway/models_test.go#TestRetrieveModel_Found
local-probe | A / R11 | HTTP/1.1 | admin:db5166b | probe / json | router | synthetic fixture | openai:v1 | single probe vs bulk | unknown | unknown / unknown / none | unknown / unknown / unit / internal/service/modeladmin/provider_model_probe_test.go#TestProbeProviderModelShapeFollowsTheDeclaration
local-mix | A / R02 | HTTP/1.1 | openai:v1 | mix / json | router | lab-observe | openai:v1 | mixed input integrity | unknown | unknown / unknown / none | success / native / gateway / lab/e2e/native-input.spec.mjs#public relay preserves ordered mixed attachments and refuses unknown references locally
local-skip | A / R03 | HTTP/1.1 | openai:v1 | skip / json | router | compatible-only | openai:v1 | skip incompatible candidate | unknown | unknown / unknown / none | success / native / gateway / internal/gateway/refresh_relay_test.go#TestRefreshSkipIncompatibleMapping
local-cancel | A / R07 | HTTP/1.1 | openai:v1 | cancel / stream | router | actual | openai:v1 | client cancellation | unknown | unknown / unknown / none | unknown / unknown / gateway / internal/gateway/refresh_relay_test.go#TestRefreshCancelWithMedia
local-terminal | A / R08 | HTTP/1.1 | openai:v1 | terminal / stream | router | private | openai:v1 | terminal without EOF and multiline alias rewrite | unknown | failed / native / unit / internal/gateway/refresh_stream_test.go#TestRefreshTerminalWithoutEOF | unknown / unknown / unit / internal/gateway/refresh_stream_test.go#TestRefreshTerminalWithoutEOF
local-repair | A / R09 | HTTP/1.1 | openai:v1 | repair / json | router | actual → fallback | openai:v1 | video URL failover policy | unknown | unknown / unknown / none | unknown / unknown / gateway / internal/gateway/native_input_retry_test.go#TestNativeInputURLFailover
local-fallback | A / R09 | HTTP/1.1 | openai:v1 | fallback / json | router | synthetic fixture | openai:v1 | opt-in image description | unknown | unknown / unknown / none | unknown / unknown / none
local-usage | A / R11 | HTTP/1.1 | openai:v1 | usage / json | router | synthetic fixture | openai:v1 | cost, cache, error and retry | unknown | unknown / unknown / none | unknown / unknown / unit / internal/gateway/price_snapshot_test.go#TestPriceSnapshotComesFromTheAttemptThatPriced
local-client | A / R12 | hermes-agent@v1.0.2 | responses:v1 | client / json | router | lab-observe | openai:v1 | Hermes attachment serialization | unknown | unknown / unknown / none | failed / unknown / sdk / lab/sdk/hermes_smoke.py#def adapters(
scope-interactions | C / R05 | HTTP/1.1 | interactions:v1beta | interactions / assessment | google | Gemini | interactions:v1beta | interactions | unknown | unknown / unknown / documentation | deferred / not_implemented / documentation
scope-agents | C / R05 | HTTP/1.1 | agents:beta | sessions / assessment | openai | Agents | agents:beta | sessions | unknown | unknown / unknown / documentation | deferred / not_implemented / documentation
scope-realtime | C / R05 | HTTP/1.1 | realtime:v1 | session / assessment | openai | Realtime | realtime:v1 | session | unknown | unknown / unknown / documentation | deferred / not_implemented / documentation
scope-live | C / R05 | HTTP/1.1 | live:v1beta | session / assessment | google | Gemini Live | live:v1beta | session | unknown | unknown / unknown / documentation | deferred / not_implemented / documentation
scope-upload | C / R05 | HTTP/1.1 | uploads:v1 | upload / assessment | openai | file resource | uploads:v1 | upload | unknown | unknown / unknown / documentation | deferred / not_implemented / documentation
scope-batch | C / R05 | HTTP/1.1 | batches:v1 | batch / assessment | openai | batch eligible models | batches:v1 | batch | unknown | unknown / unknown / documentation | deferred / not_implemented / documentation

## Feature details

Grid defaults: stateless text → text, single modality, JSON or SSE, no tools requested. Grid model IDs are the mapped receiver fixtures, not the random public aliases. See JSON for all fields and adapter paths.

id | inputs | outputs | combination | formats | limits | tools | reasoning | streaming | state | price | units | sources | checked | limitation
---|---|---|---|---|---|---|---|---|---|---|---|---|---|---
tools-chat-json | text + results | calls + text | multi-turn | JSON | unknown | two client functions | unknown | not requested | replayed history | unknown | unknown | oachat oaMD openai-python | 2026-12-29 | Require parsed next turn with reversed results, distinct IDs and fragmented arguments.
tools-chat-stream | text + results | calls + text | multi-turn | SSE | unknown | two client functions | unknown | SSE | replayed history | unknown | unknown | oachat oaMD openai-python | 2026-12-29 | Require parsed next turn with reversed results, distinct IDs and fragmented arguments.
tools-responses-json | text + results | calls + text | multi-turn | JSON | unknown | two client functions | unknown | not requested | replayed history | unknown | unknown | oar oaMD openai-python | 2026-12-29 | Require parsed next turn with reversed results, distinct IDs and fragmented arguments.
tools-responses-stream | text + results | calls + text | multi-turn | SSE | unknown | two client functions | unknown | SSE | replayed history | unknown | unknown | oar oaMD openai-python | 2026-12-29 | Require parsed next turn with reversed results, distinct IDs and fragmented arguments.
tools-messages-json | text + results | calls + text | multi-turn | JSON | unknown | two client functions | unknown | not requested | replayed history | unknown | unknown | ac ag anthropic-sdk-python | 2026-12-29 | Require parsed next turn with reversed results, distinct IDs and fragmented arguments.
tools-messages-stream | text + results | calls + text | multi-turn | SSE | unknown | two client functions | unknown | SSE | replayed history | unknown | unknown | ac ag anthropic-sdk-python | 2026-12-29 | Require parsed next turn with reversed results, distinct IDs and fragmented arguments.
tools-gemini-json | text + results | calls + text | multi-turn | JSON | unknown | two client functions | unknown | not requested | replayed history | unknown | unknown | ga2 go gvers python-genai | 2026-12-29 | Require parsed next turn with reversed results, distinct IDs and fragmented arguments.
tools-gemini-stream | text + results | calls + text | multi-turn | SSE | unknown | two client functions | unknown | SSE | replayed history | unknown | unknown | ga2 go gvers python-genai | 2026-12-29 | Require parsed next turn with reversed results, distinct IDs and fragmented arguments.
chat-audio | audio | text | single | nested data + format | wav or mp3 | unknown | unknown | not requested | unknown | unknown | unknown | oachat | 2026-12-29 | Do not infer model support from Chat part schema.
responses-audio-inline | text + audio | text | interleaved | audio_url data URL | unknown | unknown | unknown | not requested | inline | unknown | unknown | audio oar oaMD | 2026-12-29 | Not remote HTTP. Require exactly one source; file ownership is independent of audio decoding.
responses-audio-file | text + audio | text | interleaved | file_id | unknown | unknown | unknown | not requested | uploaded file | unknown | unknown | audio oar oaMD | 2026-12-29 | Not remote HTTP. Require exactly one source; file ownership is independent of audio decoding.
read-client | text + video reference | tool items + text | reference + tool | input_video_reference + video_id | unknown | video_read client | unknown | not requested | video_id | unknown | unknown | video oar | 2026-12-29 | Match execution and call_id; validate requested interval and actual returned tracks. Not a video job.
read-server | text + video reference | tool items + text | reference + tool | input_video_reference + file_id | unknown | video_read server | unknown | not requested | file_id | unknown | unknown | video oar | 2026-12-29 | Match execution and call_id; validate requested interval and actual returned tracks. Not a video job.
strict | text | text | single | JSON | unknown | strict function | unknown | not requested | unknown | unknown | unknown | oamig | 2026-12-29 | Keep original required keys and additionalProperties; do not rely on destination default.
astra-prev | text | text | single | JSON | unknown | unknown | mode and effort | not requested | unknown | unknown | unknown | oa63 | 2026-12-29 | Do not copy pro or ultrafast settings onto 6.3.
fast | text | text | single | JSON | unknown | unknown | unknown | not requested | unknown | unknown | unknown | oaall | 2026-12-29 | Model index only; verify tools and usage independently.
state | text | text | single | JSON | unknown | unknown | unknown | not requested | previous_response_id | unknown | unknown | oar | 2026-12-29 | Prove owner, project and credential scope before forwarding.
opus-5-5 | text | text | single | JSON | unknown | unknown | previous generation control | not requested | signed history | unknown | unknown | am acDep | 2026-12-29 | Separate header and model rules; replay opaque blocks unchanged.
opus-5-6 | text | text | single | JSON | unknown | unknown | adaptive | not requested | signed history | unknown | unknown | ag opus-5-6 | 2026-12-29 | Separate header and model rules; replay opaque blocks unchanged.
sonnet-5-5 | text | text | single | JSON | unknown | unknown | previous generation control | not requested | signed history | unknown | unknown | am acDep | 2026-12-29 | Separate header and model rules; replay opaque blocks unchanged.
sonnet-5-6 | text | text | single | JSON | unknown | unknown | adaptive | not requested | signed history | unknown | unknown | ag sonnet-5-6 | 2026-12-29 | Separate header and model rules; replay opaque blocks unchanged.
async | text | text | single | JSON | unknown | wait_20261101 | unknown | not requested | running → completed or failed | unknown | unknown | async ac | 2026-12-29 | Direct custom tool and wait required. Do not equate running with completion.
pdf | PDF + text | text | user blocks | document | unknown | unknown | unknown | not requested | unknown | unknown | unknown | ag ac | 2026-12-29 | Check citations and block role; assistant document invalid on this revision.
gemini-helium | text | text | single | JSON | unknown | functionCall | opaque signature | not requested | thoughtSignature | unknown | unknown | gsig gm go gvers | 2026-12-29 | Stable path distinct from registered beta ingress. Validate every signed part across turns.
gemini-control | text | text | single | JSON | unknown | functionCall | opaque signature | not requested | thoughtSignature | unknown | unknown | gsig gm go gvers | 2026-12-29 | Stable path distinct from registered beta ingress. Validate every signed part across turns.
gemini-neon | text | text | single | JSON | unknown | functionCall | opaque signature | not requested | thoughtSignature | unknown | unknown | gsig gm go gvers | 2026-12-29 | Stable path distinct from registered beta ingress. Validate every signed part across turns.
gemini-openai | text | text | single | JSON | unknown | unknown | unknown | not requested | unknown | unknown | unknown | gcompat | 2026-12-29 | Check final path; not the native generateContent codec.
family-azure-responses | text | text | single | JSON | unknown | unknown | unknown | not requested | unknown | unknown | unknown | az azres | 2026-12-29 | Deployment in model slot; validate resource, region and key or Entra scope before routing.
family-vertex-gemini | text | text | single | JSON | unknown | unknown | unknown | not requested | unknown | unknown | unknown | gcloud gauth gvert | 2026-12-29 | Require project, location and authorization; compatible Chat facade is separate.
family-bedrock-messages | text | text | single | JSON | unknown | unknown | unknown | not requested | unknown | unknown | unknown | aws awsapi awscloud awso | 2026-12-29 | Check AWS regional endpoint, modelId, IAM or Bedrock key and stream transport. Responses is separate.
family-openrouter-chat | text | text | single | JSON | provider.require_parameters defaults false | unknown | unknown | not requested | unknown | unknown | unknown | orr | 2026-12-29 | Pin backend and parameter requirements; an alias can change provider, cost and errors.
family-hashrate-chat | text | text | single | JSON | unknown | unknown | unknown | not requested | unknown | unknown | unknown |  | 2026-12-29 | No verified public contract. Candidate under investigation only.
family-compatible-messages | text | text | single | JSON | unknown | unknown | unknown | not requested | unknown | unknown | unknown |  | 2026-12-29 | Require an independent Messages contract, beta and error envelope per intermediary.
family-deepseek-chat | text | text | single | JSON | unknown | function replay target | reasoning_content replay with tools | not requested | unknown | unknown | unknown | ds dsm dthink | 2026-12-29 | Check reasoning_content replay with tools vs no tools, effort and cache counters.
family-deepseek-messages | text | text | single | JSON | unknown | function replay target | unknown | not requested | unknown | unknown | unknown | dscompat dsm | 2026-12-29 | Check /anthropic prefix, unsupported blocks and stop reasons separately.
family-xai-responses | text | text | single | JSON | unknown | function replay target | unknown | not requested | unknown | unknown | unknown | xai | 2026-12-29 | Correlate function_call_output by call_id, not message ID.
family-mistral-chat | text | text | single | JSON | unknown | function replay target | unknown | not requested | unknown | unknown | unknown | mist | 2026-12-29 | Moving alias; verify call IDs, parallelism and schema subset per release.
family-qwen-chat | text | text | single | JSON | unknown | function replay target | unknown | not requested | unknown | unknown | unknown | qwen | 2026-12-29 | Verify region, function history and thinking mode by model, not image host.
family-moonshot-chat | text | text | single | JSON | unknown | function replay target | preserved | not requested | unknown | unknown | unknown | kimi | 2026-12-29 | Preserved Thinking always on; do not strip history. Check reasoning-token accounting.
family-zhipu-chat | text | text | single | JSON | unknown | function replay target | unknown | not requested | unknown | unknown | unknown | glm | 2026-12-29 | Z.AI function example does not validate CN coding or speech endpoints.
family-minimax-chat | text | text | single | JSON | unknown | unknown | reasoning_effort | not requested | unknown | unknown | unknown | mini | 2026-12-29 | Check effort and US eligibility; text preset is not the CN media host.
family-siliconflow-chat | text | text | single | JSON | unknown | function replay target | unknown | not requested | unknown | unknown | unknown | sf | 2026-12-29 | Function tool schema only; verify served model and region independently.
family-groq-chat | text | text | single | JSON | unknown | unknown | unknown | not requested | unknown | unknown | unknown | groq gchat | 2026-12-29 | Check unsupported messages[].name; listing does not grant model access.
family-together-chat | text | text | single | JSON | unknown | function replay target | unknown | not requested | unknown | unknown | unknown | tog | 2026-12-29 | Validate tool_calls, history and streamed arguments on selected model.
family-fireworks-chat | text | text | single | JSON | unknown | function replay target | unknown | not requested | unknown | unknown | unknown | fire | 2026-12-29 | Guide example, not current availability or general strict-schema support.
family-vllm-chat | text | text | single | JSON | unknown | function replay target | unknown | not requested | unknown | unknown | unknown | vllm vllmd vtool | 2026-12-29 | Pin served name, task, parser, template and automatic tool choice.
family-ollama-responses | text | text | single | JSON | unknown | unknown | unknown | not requested | stateless control | unknown | unknown | ol ollama | 2026-12-29 | Check local vs cloud; do not assume server-side conversation replay.
family-llama.cpp-chat | text | text | single | JSON | unknown | unknown | unknown | not requested | unknown | unknown | unknown | ll llama.cpp | 2026-12-29 | Pin server build, Jinja template and reasoning format; test SSE parser.
family-stepfun-chat | text | text | single | JSON | unknown | unknown | unknown | not requested | unknown | unknown | unknown | stepapi | 2026-12-29 | Preset example; verify requested tools and usage independently.
family-baichuan-chat | text | text | single | JSON | unknown | unknown | unknown | not requested | unknown | unknown | unknown | baichuan | 2026-12-29 | Preset only; no verified schema for this URL.
family-yolorouter-chat | text | text | single | JSON | unknown | unknown | unknown | not requested | unknown | unknown | unknown |  | 2026-12-29 | Preset declares extra wires; no hosted behavior inferred.
image-gpt-image-2.5-sunburst-generate | text | image | single | JSON | unknown | unknown | unknown | not requested | unknown | unknown | unknown | oimg | 2026-12-29 | Generic generations and edits; verify mask and multipart, SSE partials, qwen-image-/wanx-/wan2. size spelling.
image-gpt-image-2.5-sunburst-edit | text + image | image | edit with reference | multipart | unknown | unknown | unknown | not requested | unknown | unknown | unknown | oimg | 2026-12-29 | Generic generations and edits; verify mask and multipart, SSE partials, qwen-image-/wanx-/wan2. size spelling.
image-gpt-image-2.5-sunburst-stream | text | image | single | SSE | unknown | unknown | unknown | SSE | unknown | unknown | unknown | oimg | 2026-12-29 | Generic generations and edits; verify mask and multipart, SSE partials, qwen-image-/wanx-/wan2. size spelling.
dash-image-qwen-image-2.0-pro-generate | text | image | single | JSON | unknown | unknown | unknown | not requested | unknown | unknown | unknown | dashi | 2026-12-29 | Regional origin /api/v1/services/aigc/multimodal-generation/generation. Generation and edits; test URL-only, no mask and no stream gates.
dash-image-qwen-image-2.0-pro-edit | text + image | image | edit with reference | multipart | unknown | unknown | unknown | not requested | unknown | unknown | unknown | dashi | 2026-12-29 | Regional origin /api/v1/services/aigc/multimodal-generation/generation. Generation and edits; test URL-only, no mask and no stream gates.
kling-image-kling-v3-generate | text | image | single | JSON | unknown | unknown | unknown | not requested | unknown | unknown | unknown | kdocs | 2026-12-29 | Synthetic kling-v3 generations submit, poll, URL result and cost. Not an edit or stream test.
kling-image-kling-image-o1-generate | text | image | single | JSON | unknown | unknown | unknown | not requested | unknown | unknown | unknown | kdocs | 2026-12-29 | Model recognition and omni-image submit/poll path selection only. The gateway omni image test uses kling-v3-omni, not kling-image-o1.
speech | text | audio | single | JSON → binary | unknown | unknown | unknown | not requested | unknown | unknown | characters | ospeech oadep | 2026-12-29 | Generic mp3 default; gateway character meter, not a quote.
mini-speech | text | audio | single | JSON → binary | unknown | unknown | unknown | not requested | unknown | unknown | MiniMax characters | mcs | 2026-12-29 | Forced MiniMax dialect: hex audio decoding and returned character usage on a synthetic mapping. No host or model verification.
zhipu-speech | text | audio | single | JSON → binary | unknown | unknown | unknown | not requested | unknown | unknown | characters | zs | 2026-12-29 | Forced Zhipu probe for glm-tts: omits voice and requests WAV. Not a gateway relay, PCM or billing check.
silicon-speech | text | audio | single | JSON → binary | unknown | unknown | unknown | not requested | unknown | unknown | UTF-8 bytes | scn | 2026-12-29 | Forced SiliconFlow dialect: UTF-8 byte meter and settlement only. No voice or format coverage inferred.
dash-video-create | prompt | job status | single | JSON | unknown | unknown | unknown | not requested | provider task | unknown | video seconds | dashv | 2026-12-29 | Synthetic job: prompt submit and mapped model or path. No external job or provider availability claim.
dash-video-status | job ID | job status | single | JSON | unknown | unknown | unknown | not requested | provider task | unknown | video seconds | dashv | 2026-12-29 | Synthetic job: poll for completed status. No external job or provider availability claim.
dash-video-content | job ID | video | single | binary | unknown | unknown | unknown | not requested | provider task | unknown | video seconds | dashv | 2026-12-29 | Synthetic job: proxy returned MP4 bytes. No external job or provider availability claim.
dash-video-cancel | job ID | job status | single | JSON | unknown | unknown | unknown | not requested | provider task | unknown | video seconds | dashv | 2026-12-29 | Synthetic job: POST to the pending task cancel endpoint. No general retry or settlement claim.
dash-video-extensions | source job + prompt | job status | single | JSON | unknown | unknown | unknown | not requested | provider task | unknown | video seconds | dashv | 2026-12-29 | Synthetic wan2.7-i2v extension: source job, capped output duration and reservation. Not a completed job.
ark-video-create | prompt | job status | single | JSON | unknown | unknown | unknown | not requested | provider task | unknown | video tokens | ark | 2026-12-29 | Check task ownership, exact upstream path, retries and single settlement. Documentation does not establish every operation.
ark-video-status | job ID | job status | single | JSON | unknown | unknown | unknown | not requested | provider task | unknown | video tokens | ark | 2026-12-29 | Check task ownership, exact upstream path, retries and single settlement. Documentation does not establish every operation.
ark-video-content | job ID | video | single | binary | unknown | unknown | unknown | not requested | provider task | unknown | video tokens | ark | 2026-12-29 | Check task ownership, exact upstream path, retries and single settlement. Documentation does not establish every operation.
ark-video-cancel | job ID | job status | single | JSON | unknown | unknown | unknown | not requested | provider task | unknown | video tokens | ark | 2026-12-29 | Check task ownership, exact upstream path, retries and single settlement. Documentation does not establish every operation.
ark-video-extensions | source job + prompt | job status | single | JSON | unknown | unknown | unknown | not requested | provider task | unknown | video tokens | ark | 2026-12-29 | Check task ownership, exact upstream path, retries and single settlement. Documentation does not establish every operation.
kling-video-create | prompt | job status | single | JSON | unknown | unknown | unknown | not requested | provider task | unknown | video seconds | kdocs | 2026-12-29 | Synthetic job: prompt submit and mapped model or path. No external job or provider availability claim.
kling-video-status | job ID | job status | single | JSON | unknown | unknown | unknown | not requested | provider task | unknown | video seconds | kdocs | 2026-12-29 | Synthetic job: poll for completed status. No external job or provider availability claim.
kling-video-content | job ID | video | single | binary | unknown | unknown | unknown | not requested | provider task | unknown | video seconds | kdocs | 2026-12-29 | Synthetic job: proxy returned MP4 bytes. No external job or provider availability claim.
kling-video-cancel | job ID | job status | single | JSON | unknown | unknown | unknown | not requested | provider task | unknown | video seconds | kdocs | 2026-12-29 | No corresponding upstream branch identified; test local behavior.
kling-video-extensions | source job + prompt | job status | single | JSON | unknown | unknown | unknown | not requested | provider task | unknown | video seconds | kdocs | 2026-12-29 | No corresponding upstream branch identified; test local behavior.
mini-video-create | prompt | job status | single | JSON | unknown | unknown | unknown | not requested | provider task | unknown | video seconds | mcv | 2026-12-29 | Synthetic job: prompt submit and mapped model or path. No external job or provider availability claim.
mini-video-status | job ID | job status | single | JSON | unknown | unknown | unknown | not requested | provider task | unknown | video seconds | mcv | 2026-12-29 | Synthetic job: poll for completed status. No external job or provider availability claim.
mini-video-content | job ID | video | single | binary | unknown | unknown | unknown | not requested | provider task | unknown | video seconds | mcv | 2026-12-29 | Synthetic job: proxy returned MP4 bytes. No external job or provider availability claim.
mini-video-cancel | job ID | job status | single | JSON | unknown | unknown | unknown | not requested | provider task | unknown | video seconds | mcv | 2026-12-29 | Synthetic job: DELETE of the queued task. No general retry or settlement claim.
mini-video-extensions | source job + prompt | job status | single | JSON | unknown | unknown | unknown | not requested | provider task | unknown | video seconds | mcv | 2026-12-29 | No corresponding upstream branch identified; test local behavior.
local-catalog | model ID | metadata | single | JSON | unknown | unknown | unknown | not requested | unknown | unknown | unknown |  | 2026-12-29 | Public model ID alpha in the authorized JSON lookup. Does not establish upstream alias mapping or price overrides.
local-probe | model ID | metadata | single | JSON | unknown | unknown | unknown | not requested | unknown | unknown | unknown |  | 2026-12-29 | Single-model service probe: text declaration selects basic and vision checks on a fake client. No bulk comparison or HTTP transport verified.
local-mix | text + image + audio + video + file + video URL | text | mixed | JSON: PNG, WAV, MP4, PDF, MP3, TXT, JPEG, WebM, HTTPS reference | unknown | unknown | unknown | not requested | replayed history | unknown | unknown |  | 2026-12-29 | Chat JSON case: ordered roles, text and attachment hashes; URL compared as a string, not fetched. No matching baseline run attributed.
local-skip | text + video + file + audio + text | text | interleaved | JSON: inline MP4, PDF, WAV | unknown | unknown | unknown | not requested | unknown | unknown | unknown |  | 2026-12-29 | Chat alias lab: skip text-only first-only; one dispatch with the video marker to compatible-only, HTTP 200 and OK. Not a full payload comparison.
local-cancel | text + video + file + audio + text | no headers or first text delta; logged 499 | interleaved | JSON: inline MP4, PDF, WAV → SSE | unknown | unknown | unknown | SSE | unknown | unknown | unknown |  | 2026-12-29 | Chat alias lab: mock observes the video marker and cancellation before headers or after the first delta. One attempt, persisted 499, marker absent from body logs. Not a completed stream.
local-terminal | text | text | single | SSE | unknown | unknown | unknown | SSE | unknown | unknown | unknown |  | 2026-12-29 | Chat stream pump only: rewrite private to lab, preserve usage, one sentinel, no read past completion. Baseline failures G06/G07; no provider timing claim.
local-repair | video URL | HTTP 502 | single | JSON: video_url (HTTPS) | unknown | unknown | unknown | not requested | unknown | unknown | unknown |  | 2026-12-29 | Chat alias lab: mock returns 502 on every attempt and checks the original URL. Unknown and inline-only policies send once; confirmed URL fallback sends twice. Final 502 in all cases, not a successful retry or a local refusal.
local-fallback | text + image | text | mixed | JSON | unknown | unknown | unknown | not requested | unknown | unknown | unknown |  | 2026-12-29 | Compare against independent receiver; distinguish upstream refusal, local rejection and missing client content.
local-usage | text | text | single | JSON | unknown | unknown | unknown | not requested | unknown | unknown | unknown |  | 2026-12-29 | Chat JSON: first candidate returns 502; settled prices are those of the serving candidate. Cache accounting is not exercised here.
local-client | text + WAV or text + PDF | input_text only before HTTP; text-only reply | two separate turns | Chat input_audio (WAV) or file (PDF) → Responses input | unknown | unknown | unknown | not requested | unknown | unknown | unknown |  | 2026-12-29 | Installed v1.0.2 (750c82d): the Responses converter drops WAV and PDF separately before HTTP. The lab maps Responses to Chat. Chat PDF survives as a control. Release v1.1.2 was not run.
scope-interactions | unknown | unknown | single | operation specific | unknown | unknown | unknown | not requested | resource binding required | unknown | unknown | inter sig | 2026-12-29 | Separate lifecycle and state ownership.
scope-agents | unknown | unknown | single | operation specific | unknown | unknown | unknown | not requested | resource binding required | unknown | unknown | agent | 2026-12-29 | Persist session and action ownership.
scope-realtime | unknown | unknown | single | operation specific | unknown | unknown | unknown | not requested | resource binding required | unknown | unknown | oliv | 2026-12-29 | New transport and metering.
scope-live | unknown | unknown | single | operation specific | unknown | unknown | unknown | not requested | resource binding required | unknown | unknown | live gvers | 2026-12-29 | Bidirectional session, not SSE.
scope-upload | unknown | unknown | single | operation specific | unknown | unknown | unknown | not requested | resource binding required | unknown | unknown | oafiles | 2026-12-29 | Owner-scoped parts, storage and cleanup.
scope-batch | unknown | unknown | single | operation specific | unknown | unknown | unknown | not requested | resource binding required | unknown | unknown | batch | 2026-12-29 | Durable execution and settlement.
