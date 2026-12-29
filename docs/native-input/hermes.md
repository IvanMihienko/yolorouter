# Hermes Agent: where the attachment enters the request

Checked 2026-12-29. This is a client compatibility note, not a change to Hermes. The local source checkout identified itself as `v1.0.2`, revision `750c82d8c6ea29fe0d431cd71d4baef86692eb64`. The working copy had a pre-existing modification in `agent/chat_completion_helpers.py`; it was not edited or treated as pristine upstream. The serializer and video helper tested below were clean. Other installed builds and front ends may behave differently.

## Choosing the client route

1. Use an isolated test profile and a **lab-only** model mapping, with a disposable token restricted to the mapping. Do not copy a working profile. For development use the router API at `http://127.0.0.1:8081/v1`, for staging `http://127.0.0.1:8082/v1`. Never point the agent at the mock directly for an end-to-end test.
2. Use a named custom provider and the exact public alias configured in the lab. Select Chat Completions when sending the Chat example in [routing.md](routing.md). Confirm the effective base URL and `api_mode` for both the main model and any auxiliary media tool. An alias is not necessarily the name used by the upstream capability catalogue. See [runtime resolution](https://hermes-agent.nousresearch.com/docs/developer-guide/provider-runtime) and [provider configuration](https://hermes-agent.nousresearch.com/docs/integrations/providers).
3. Check the **actual outgoing part types**, not the attachment chip in the UI. The gateway can translate only bytes or references that reach it. For synthetic files compare the ordered MIME types and hashes at the mock with those of the bytes emitted by the client. Do not record request bodies or signed URLs. If no native part leaves the client, test the same request directly against the lab router to isolate the two layers.

## Documentation vs installed code

The [current vision and media guide](https://hermes-agent.nousresearch.com/docs/user-guide/features/vision) distinguishes native image delivery from auxiliary descriptions, attached audio from voice-note transcription, and native video from frame-based alternatives. It documents `agent.audio_input_mode` and `agent.video_input_mode` for builds implementing those settings. Do not assume that a setting documented for a newer client changes this particular adapter. A client may re-encode a large clip before sending it; the transport invariant starts at the router boundary.

| Client path in the inspected source | Consequence |
|---|---|
| `agent/image_routing.py`, `_supports_vision_override`, `_lookup_supports_vision` | Provider/model overrides and catalogue information affect pixel routing. A vision override for an alias does not grant native video or file support. |
| `tools/vision_tools.py`, `_media_messages` and `video_analyze` | The auxiliary path can produce a Chat `video_url` data URI. The main model may see the tool result, not the video. |
| `gateway/run_inbound_transcription.py`, `transcribe_one_clip` | A transcribed turn carries words, not necessarily an `input_audio` part. |
| `gateway/run.py`, document note construction near lines 2320–2336 | Inlined text or a cached-path note is not a PDF upload. A path on the agent device is not a remotely accessible file. |
| `agent/codex_responses_adapter.py`, `_iter_content_parts` and `_chat_content_to_responses_parts` | Only the recognized parts below survive this Chat-to-Responses helper. This is not a finding about every Responses-compatible API. |

## Offline verification

Imported the installed Python helpers with a clean environment, temporary home and runtime, bytecode writes disabled and socket connection/DNS audit hooks set to reject network access. A synthetic text part preceded each marker. These are **serializer observations**; no provider was contacted and no model comprehension is claimed.

| Test | Observed result |
|---|---|
| `_media_messages` with a video data URI | Produced `video_url` and retained the supplied marker. |
| Same video part through `_chat_content_to_responses_parts` | Raised `ValueError` before an HTTP request. |
| Chat `input_audio` with WAV marker through that helper | Returned only `input_text`. |
| Chat `file` with a PDF marker through that helper | Returned only `input_text`. |
| Chat `image_url` control | Returned `input_text`, `input_image`. |

## Proposed client patch (not applied)

Preserve ordered typed attachments when constructing a user turn. In the final adapter, map a portable Chat PDF to `input_file` with filename and data; use `input_audio` or `input_video` only for backends explicitly supporting those extensions. Reject unsupported parts before sending rather than filtering them out. Never assume a workspace-owned ID can move between routes. Test the initial turn and replay separately, including a custom alias, a mixed list and an endpoint without video support. Keep auxiliary analysis, transcription and native attachment delivery separately selectable. No change to YoloRouter can recover a file already discarded by this client helper.
