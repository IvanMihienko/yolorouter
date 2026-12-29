# Native input: protocol evidence

Checked 2026-12-29. These are published API and SDK contracts, not live inference results. The [routing guide](routing.md) describes what this fork implements. A public alias, a file upload, an HTTP 200 and an accurate answer are four different observations.

## Wire matrix

| Endpoint and primary source | Inputs and wire representation | Bounds and conversion implications |
|---|---|---|
| OpenAI `/v1/chat/completions` [content union][chat], [audio][wav], [documents][pdf] | `messages[].content[]`: `text`, `image_url`, `input_audio` with raw base64 `data` and `format` (`wav` or `mp3`), `file` with nested `file_data` and `filename` or `file_id`. | Official Chat file input is PDF only. No `file_url` in that contract. Do not infer video, arbitrary documents or remote audio support from Chat compatibility. Inline audio maps to Gemini bytes, PDF to a document or file block. |
| OpenAI `/v1/responses` [input union][resp], [documents][pdf] | `input[].content[]`: `input_text`, `input_image`, `input_file` with `file_data`, `file_url` or `file_id`. | More document formats than Chat. Multiple files allowed, each under 50 MB, aggregate 50 MB per request. PDF text and page images consume context. No `input_video` or `input_audio` in the inspected OpenAI SDK union; those require an extension-capable endpoint. |
| OpenAI [Files][files] | Separate multipart upload to `/v1/files`, then use the returned ID on an eligible endpoint. | 512 MB upload limit per file is **not** the inference limit. Expiry depends on purpose and `expires_after`. IDs are not portable between arbitrary projects. No automatic upload or ID rebinding here. |
| Anthropic `/v1/messages` [PDF and document support][anth] | `messages[].content[]`: `image` or `document` with a `source`. PDF as `base64` + `media_type: application/pdf`, a URL where supported, or an eligible file reference. Plain text can use a text document source. | First-party guide: 128 MB total request, 600 pages (100 for context windows under 1M tokens); hosting platform limits differ. PDF text plus visual input is billed. A native PDF can be translated; an audio/video request must not become a text-only message. |
| Anthropic [Files][anthfile] | Upload separately; `source.type: file` and `file_id` on supported deployments. | 500 MB per upload; workspace scoped, not conversation scoped. Retention until deletion or configured expiration. Reject unbound IDs, including IDs embedded in a source. |
| Google Gemini `v1beta` [generateContent][goog], [video][gvid], [audio][gaud] | Ordered `contents[].parts[]` with `text`, `inlineData: {mimeType, data}` or `fileData: {mimeType, fileUri}`. REST examples also use snake case. Includes images, audio, video, PDF and text. | Base64 is raw, not a data URI. Preserve `videoMetadata` and processing options on the native path. Do not convert a URL into bytes without retrieval. The video guide lists one video before Gemini 2.5, up to ten from 2.5; verify actual model context. The guide's inline table and examples use different thresholds (100 MB vs 20 MB); use a conservative body cap, not a universal guarantee. |
| Google [Files][gfile] | Separate upload and processing step; reference the resulting URI. | Guide lists 2 GB/file, 20 GB/project and 48 hours retention. Project-bound URIs cannot be transferred between unrelated credentials. PDF and inference limits are separate. |
| OpenRouter `/api/v1/responses` and compatible Chat routes [audio][oraud], [video][orvid], [PDF][orfile] | Responses `input_video.video_url` as URL or data URI; `input_audio` uses one of nested data/format or `audio_url`; `input_file` for documents. Chat extensions may accept `video_url.url`, `input_audio` and `file.file_data`. | MP4/WebM are examples, not promises about every codec. URL eligibility is provider-specific (e.g. YouTube-only video URLs on the documented Google AI Studio route). OpenRouter may parse PDFs if native input is unavailable: configure a native-capable route when native handling is required. Parser costs differ from native input token charges. |
| Alibaba [DashScope / Qwen Omni][qwen] | OpenAI-compatible content parts including `input_audio`; support and joint inputs depend on the specific Omni generation and region. | The guide distinguishes mixed text/image/audio/video models from text plus only one other modality, with examples of 20 minutes audio or 150 seconds video. These are not global Qwen limits. A text-output route is not proof of video understanding. |

## Operational interpretation

* Upload protocols are separate from JSON inference. This fork is not a Files API or a remote fetch service. For inline bytes, decode the transport wrapper only; do not transcribe, sample frames or extract text. A file ID is not a URL, and a URL is not proof of access. Decline unbound references rather than sending them to the next key.
* Streaming concerns the response. An SSE request still needs complete input content and the same candidate checks as a non-streaming request. `streamGenerateContent` uses Gemini content parts. Audio **output**, transcription, image generation and video generation endpoints are not substitutes for message input.
* The exact file count, duration, codec profile, allowed combinations, billing units and MIME limits not specified above are **unknown for an arbitrary mapping**. Check the named model and deployment. A MIME declaration cannot prove a container codec. Use provider usage reports; do not count base64 characters as text tokens or assume a flat cost per file.
* [LiteLLM document handling][lite] demonstrates the difference between inline `file_data` and hosted references. [New API's Gemini adapter][new] delegates Chat, Claude and Responses conversion to the target-format converter. Neither library's shape guarantees compatibility with another provider. YoloRouter must test the final wire request itself: see [baseline and gap analysis](design.md).

## Representative individual parts

The following are structural examples, not playable fixtures. Substitute actual encoded bytes for the capitalized values.

```json
[
  {"type":"input_audio","input_audio":{"format":"wav","data":"WAV_BYTES"}},
  {"type":"input_video","video_url":"data:video/mp4;base64,MP4_BYTES"},
  {"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"PDF_BYTES"}},
  {"inlineData":{"mimeType":"video/webm","data":"WEBM_BYTES"}}
]
```

These parts belong to different protocols; do not post this array as a single message. For a mixed Chat example see [routing](routing.md).

[chat]: https://raw.githubusercontent.com/openai/openai-python/main/src/openai/types/chat/chat_completion_content_part_param.py
[wav]: https://raw.githubusercontent.com/openai/openai-python/main/src/openai/types/chat/chat_completion_content_part_input_audio_param.py
[resp]: https://raw.githubusercontent.com/openai/openai-python/main/src/openai/types/responses/response_input_content_param.py
[files]: https://platform.openai.com/docs/api-reference/files/create
[pdf]: https://platform.openai.com/docs/guides/pdf-files
[anth]: https://platform.claude.com/docs/en/build-with-claude/pdf-support
[anthfile]: https://platform.claude.com/docs/en/build-with-claude/files
[goog]: https://ai.google.dev/api/generate-content
[gfile]: https://ai.google.dev/gemini-api/docs/files
[gvid]: https://ai.google.dev/gemini-api/docs/video-understanding
[gaud]: https://ai.google.dev/gemini-api/docs/audio
[orvid]: https://openrouter.ai/docs/guides/overview/multimodal/videos
[oraud]: https://openrouter.ai/docs/guides/overview/multimodal/audio
[orfile]: https://openrouter.ai/docs/guides/overview/multimodal/pdfs
[qwen]: https://www.alibabacloud.com/help/en/model-studio/qwen-omni
[lite]: https://docs.litellm.ai/docs/completion/document_understanding
[new]: https://raw.githubusercontent.com/QuantumNous/new-api/main/relay/channel/gemini/adaptor.go
