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

## Wire revisions and unknown fields

Use a dedicated mapping whose backend has been checked for the requested extension. **Native means the router can carry the wire shape, not that the selected provider honors it.** A Chat endpoint does not identify OpenRouter. An alias with unrelated native fallbacks is not a safe way to require a specific intermediary or storage policy: these guards do not authenticate the destination or discover extension support.

- On Chat the intermediary instruction is `{"provider":{"require_parameters":true}}`, not a top-level `require_parameters` or a literal `extra_body` wrapper. The entire provider object stays native. On Responses, `{"storage_routing":{"routing_key":"lab-only"}}` stays native independently of `store`. Messages `speed` also has no portable equivalent. The gateway disallows rewrites or failure repairs that add, remove or change these controls.
- Chat → Responses sets `store: false` for omitted or false Chat storage. A Responses function without an explicit strictness decision is not silently converted to a non-strict Chat tool. Gemini `ANY` plus multiple allowed names must not widen to “any declared function.” Snake-case tool configuration, including mixed spellings of `tool_config`, `function_calling_config` or `allowed_function_names`, is conservatively native-only.
- Native passthrough keeps opaque fields and well-framed unknown JSON events in the tested Messages flow. Normal model masking, declared policies, error handling and terminal rules still apply. Translation rebuilds the request from recognized fields; arbitrary unknown fields or events have no general forwarding or rejection guarantee. Do not rely on an unrecognized key for mandatory behavior. Add an explicit mapping or native-only guard with a receiver test first. Schema property names and function arguments are not envelope controls.

See [receiver evidence](verification.md#receiver-evidence-and-boundaries) for exact cases. Responses storage routing and Messages speed are guarded at gateway selection; do not assume a standalone codec round trip enforces gateway policy.

## Turn and stream boundaries

A Claude `tool_result` with `status: running` leaves a call pending; a translated ordinary result would close it. Use Messages passthrough instead. For Chat passthrough, a usage report followed by a framed `[DONE]` is sufficient even with an open connection. A finish reason alone is not the sentinel. JSON spread over consecutive SSE data fields is reassembled before alias rewriting. This does not change the separate Probe streaming or numeric fingerprint protocols.

See [native input policy](../native-input/routing.md) for URL fallback and MIME restrictions. No database migration is needed for these settings. To roll back, remove new mapping options and revert the implementation commits together with their associated expectations. Existing uploads and profiles are not migrated.

## Signed continuations and stream completion

A matching dialect is insufficient to identify an upstream account. A process-local registry associates digests of observed signed parts with the caller, alias, actual model, route, destination version and credential identity. It retains at most 4,096 entries for ten minutes, with a limit of 128 signed parts. This is a routing check, not signature verification. The gateway does not mint signatures. Unknown, ambiguous, expired or changed bindings fail closed. Restarting or switching instances may require a fresh conversation. Retries may not move a signed continuation to another account. Signed bodies are excluded from persistence.

The registry records the original client and upstream turn layouts separately.
Each layout covers the entire ordered assistant turn, including ordinary
neighbors, positions of signed blocks, and the boundary between messages.
Continuation must preserve the complete corresponding turn on each wire.
Unrelated history may precede it, and several independently observed complete
turns can be included. This does not validate global conversation chronology.
Only Gemini `contents` can carry signed model history. Neither
`systemInstruction` nor `system_instruction` is a history container, regardless
of a role supplied inside it. Ordinary system instructions remain supported.

Complete native Gemini stream parts can establish provenance. Do not assume fragmented Chat or Messages signatures, or signatures translated during streaming, can establish a new binding. A signature received after an unsigned tool has already been emitted cannot amend that tool; the stream fails rather than claiming a signed success.

The explicit Chat and Messages relays require `[DONE]` and `message_stop` respectively. Usage or a stop reason alone cannot complete the wire. A translated Responses error does not forward a raw vendor event: before commitment the gateway can reject the attempt, and after commitment it reports one caller-protocol error. Invalid native event data must not lend its event name to a recovery frame.

## Continuation and completion constraints

For Chat, a nonempty `reasoning_content` is an ordinary thinking block before text and tool calls. Whitespace is content. Null, absent and empty values contribute no block. For native Gemini streaming, each observed candidate must independently finish with `STOP` before the registry can learn the turn. Incomplete or ambiguous candidates withhold the entire snapshot, including finished siblings. This conservative rule governs future continuation, not billing.

A normal Messages tool needs a closed block and one complete JSON object. The decoder bounds a turn to 1,024 tool blocks and 4 MiB of aggregate argument input. Limit and filtering stops are distinct from normal tool completion. A hard read failure cannot turn a partial Chat terminator into a success frame. Before commitment, an attempt may be replaced; after commitment, the gateway reports a protocol error. Reported usage for a committed partial stream is still accounted for under the existing pricing policy. A failure outcome does not imply a zero debit.
