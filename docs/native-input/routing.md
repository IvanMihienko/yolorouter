# Native input routing

Send the agent request to the public alias, not the upstream ID. Use JSON message content, not a local path, a separate generation route or multipart upload. In this example replace the uppercase placeholders with actual standard base64 (not a second data URI).

```json
{
  "model": "lab",
  "messages": [{"role": "user", "content": [
    {"type": "text", "text": "Compare the recording with the document and clip."},
    {"type": "input_audio", "input_audio": {"format": "wav", "data": "WAV_BYTES"}},
    {"type": "file", "file": {"filename": "note.pdf", "file_data": "data:application/pdf;base64,PDF_BYTES"}},
    {"type": "video_url", "video_url": {"url": "data:video/mp4;base64,MP4_BYTES"}}
  ]}]
}
```

## Conversion matrix

Rows describe representations, **not a claim that every model or every compatible server accepts them**. Chat and Responses video are extensions; target a compatible backend. Direct protocol matches retain wire options. For ordinary user parts, read across a row to translate. A dash requires a different candidate. Never strip a part and retry as text.

| Input | Chat | Responses | Messages | Gemini |
|---|---|---|---|---|
| WAV/MP3 bytes | `input_audio.input_audio` (data + format) | `input_audio.audio_url` (data URI); optional nested dialect | — | `inlineData` audio MIME |
| Video bytes | `video_url.url` data URI | `input_video.video_url` data URI | — | `inlineData` video MIME |
| PDF | `file.file_data` | `input_file.file_data` | `document.source` base64 | `inlineData` application/pdf |
| UTF-8 text document | `file.file_data` | `input_file.file_data` | `document.source` text | `inlineData` text/plain |
| Remote reference | URL-capable extensions | `file_url` or video URL | PDF URL | `fileData` with usable MIME |
| Provider-owned file ID | — | — | — | — |

A URL stays a reference. The gateway does not fetch, publicly host, transcode, or upload files. The receiver must support the reference. Send inline data when the provider cannot retrieve a URL. No ownership registry exists for provider file IDs; use inline bytes instead. Nested tool media and parts carrying non-portable processing options require native passthrough. Provider-specific metadata and filenames are not injected as prompt text; filename fields are emitted where available.

## Optional deployment settings

```yaml
gateway:
  max_request_bytes: 20971520
  max_attachment_bytes: 8388608
  candidate_inputs:
    42:
      modalities: [text, image, audio, video, file]
      mime: [image/jpeg, image/png, audio/wav, audio/mpeg, video/mp4, application/pdf]
      inline_only: true
      max_bytes: 4194304
```

Use local **mapping IDs**, not provider IDs. The example numbers are illustrative. `max_request_bytes` applies to the public gateway body including JSON/base64 overhead, default 20 MiB. The per-attachment limits count decoded inline bytes; zero means no additional restriction beyond the request cap. Remote object size and codecs cannot be verified without fetching. JSON is buffered under the wire limit, not streamed from the client into the provider. Response streaming remains independent.

A nonempty candidate modality list overrides the public model declaration. Without either, capability is unknown: permit representable parts, not unsupported conversions. Use explicit policies for endpoints that lack extensions, have a restricted MIME set or disallow URLs. No capability is inferred from an alias. Public `input_modalities` is a declaration, omitted when unknown, not proof that every candidate is routable. Output declarations remain separate.

Invalid or unbound inputs are refused locally. Oversized uploads receive 413. Incompatible candidates are skipped before dispatch; an entirely incompatible chain returns a client error. Inline attachments follow normal failover. After an upstream attempt, another candidate may receive a remote reference only if its own mapping has `allow_url_fallback: true`. Enable this only when the original URLs are known to be usable by that destination. `inline_only: true` still takes precedence. This opt-in never permits provider-owned IDs. A retry with a repaired body is discarded if it drops or replaces an attachment. No new attachment storage or independent token pricing is introduced. The pre-existing operator-enabled image-only vision fallback remains separate from mixed audio/video/document requests.
