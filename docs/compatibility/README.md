# Agent compatibility guide

Choose the API the client actually serializes. A successful text call does not establish support for a tool, a signed continuation, or a media combination. The [matrix](matrix.md) distinguishes on-wire tests from published model capabilities. Its [JSON source](matrix.json) is checked against the repository inventory.

| Client contract | Entry point | Important boundary |
|---|---|---|
| Chat | `POST /v1/chat/completions` | Keep call IDs when returning tool results. Use `stream_options.include_usage` for final usage. |
| Responses | `POST /v1/responses` | For audio send `audio_url` beside `type`. Do not pass a provider file ID without a binding. |
| Messages | `POST /v1/messages` | On native routes the caller version is preserved. A pending tool result is not a completion. |
| Google Gen AI | `POST /v1/models/{alias}:generateContent` or `/v1beta/models/{alias}:generateContent` | Both accept `:streamGenerateContent?alt=sse`. Stable ingress does not automatically change the upstream version. |

Example for a synthetic alias on the isolated lab, with the caller grant supplied by the harness, not stored in this document:

```json
{"model":"lab-chat","stream":true,"messages":[{"role":"user","content":"What is the weather?"}],"tools":[{"type":"function","function":{"name":"get_weather","parameters":{"type":"object","properties":{"location":{"type":"string"}},"required":["location"],"additionalProperties":false}}}]}
```

After the tool runs, append the original assistant message and a tool message with the returned ID. Do not retry an already executed action merely because the stream closed. For signed Gemini calls, preserve the exact returned signature on the corresponding part. A client that discards additional fields cannot guarantee that round trip.

## Operator references

- [Performance measurements](performance.md): first-event timing, allocations and the follow-up optimization.

- [Clients and isolated SDK checks](clients.md): Hermes, Python SDKs, CLI test designs and reproduction commands.
- [Wire formats and mapping policy](design.md): legacy Responses audio, attachment limits and rollback.
- [Defects](bugs.md) and [verification](verification.md): red and green cases, evidence and outstanding boundaries.
- [Protocol changes](changes.md) and [primary sources](sources.md): versioned comparison and migration watchlist.

For the next refresh, keep the old matrix, diff official releases against the watchlist and add independent receiver fixtures. Run `python3 docs/compatibility/check.py --write` and then `python3 docs/compatibility/check.py`. Do not replace an unknown provider outcome with the result of a different mock route.
