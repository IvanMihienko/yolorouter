# Choosing a media and tool route

Prefer the API the client speaks. An alias identifies a set of possible routes, not the union of their capabilities. The gateway applies mapping input declarations when present and falls back to public declarations otherwise. Unknown declarations do not establish support. A wire-compatible candidate can still fail at inference. Keep output generation capabilities separate from input analysis.

## Responses audio

For Chat send `{"type":"input_audio","input_audio":{"format":"mp3","data":"..."}}`. For Responses send `{"type":"input_audio","audio_url":"data:audio/mpeg;base64,..."}`. Replace the dots with actual base64. Native requests retain their original dialect. On translated audio requests targeting Responses the data URI is now the default. For a compatible server that expects Chat-style nested audio under `/responses`, opt in on that mapping before upgrading:

```yaml
gateway:
  candidate_inputs:
    42:
      modalities: [text, audio, video, file, image]
      legacy_responses_audio: true
      max_parts: 8
      max_total_bytes: 8388608
```

Here 42 is a synthetic **candidate ID**, not a model or provider ID. Part and aggregate limits default to zero (disabled) and supplement `max_bytes` per attachment and the existing request cap. Rejected candidates do not spend an upstream attempt. A URL is a reference, not decoded bytes. Use `inline_only` when limits must cover all underlying data. The compatibility flag applies to translated requests, not native passthrough or administrative probes. Do not retry on a different dialect after an ambiguous failure.

## Client-owned video

Use a native Responses mapping, a `video_read` tool with `execution: client` and an `input_video_reference` part with `execution: client` and a client-owned `video_id`. Send the returned call and the matching `video_metadata_call_output` or `video_read_call_output` in the next request. The application reads its own media and is responsible for matching call IDs, intervals, dimensions and requested modalities. The router neither invokes tools nor infers these results. It binds the complete native item to the request manifest. One read output is one part; its size is the sum of decoded frames and audio. No URL fetch or Files upload occurs. Unbound provider file IDs are still refused. This is not a Files implementation or a server-side video read. `input_video` with `video_url` remains a separate provider extension.

## State and retries

A mapping does not identify the owner of a remote resource. Without a registry binding the caller, upstream account, project, provider and expiry, the gateway refuses `previous_response_id`, conversation and item references, hosted prompt references, file-search resources, existing code containers and Gemini cached content before dispatch. Send inline history, including the original call and its matching client-owned `call_id`, when supported instead. A schema property named `conversation` is not a resource handle. Existing video job records have their own ownership rules.

Explicit Responses `include` and `store` controls remain native-only. They are not discarded to make a conversion succeed. Local candidate refusals remain in attempt detail, but only actual dispatches count towards the persisted attempt total. With Messages `2026-10-21` the gateway does not inject a sampling temperature, even under a forced default.

## Turn and stream boundaries

A Claude `tool_result` with `status: running` leaves a call pending; a translated ordinary result would close it. Use Messages passthrough instead. For Chat passthrough, a usage report followed by a framed `[DONE]` is sufficient even with an open connection. A finish reason alone is not the sentinel. JSON spread over consecutive SSE data fields is reassembled before alias rewriting. This does not change the separate Probe streaming or numeric fingerprint protocols.

See [native input policy](../native-input/routing.md) for URL fallback and MIME restrictions. No database migration is needed for these settings. To roll back, remove new mapping options and revert the implementation commits together with their associated expectations. Existing uploads and profiles are not migrated.
