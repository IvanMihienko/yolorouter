# Native input: audit and implementation plan

Baseline: fork `5251de5` (upstream `e8df676`, 2026-12-29). [Upstream #9](https://github.com/yolorouter/yolorouter/issues/9) discusses model capabilities. Model-level input declarations exist but do not establish provider-specific compatibility. Generation routes are not chat input routes.

## Reproduction and gaps

Pass one user message with text, Chat `video_url`, `file.file_data` (PDF) and WAV `input_audio` through `NewTextModality().Admit`, `Supports`, `PrepareUpstream` and POST the resulting body to a loopback observer. With four distinct markers, same-protocol Chat preserved all four. Gemini, Claude and Responses each received **only text**. This is a transport test, not evidence of model comprehension.

| Baseline path under internal/ | Why it fails | Required check / change |
|---|---|---|
| gateway/ingress.go `validateIngressBody`, gateway/modality_text.go `Admit` | Decode validates syntax but a successful decode does not establish retention. | Validate parts before dispatch, including unsupported and scoped references. |
| protocols/chat/request_decoder.go `decodeOpenAIUserContent` | Only text and image URL appended. | Decode typed media, retain sequence; mixed input test. |
| protocols/responses/encoder.go | User lists flattened to text; tool media can become omission markers. | Ordered user parts; never translate unsupported nested media as text. |
| protocols/gemini/codec.go, types.go | Every inline MIME becomes an image; URI and snake_case forms need handling. | Distinguish audio/video/files and images, retain metadata on native routes. |
| protocols/claude/request_decoder.go | No native document mapping in translated messages. | Map compatible document sources; reject unrepresentable options. |
| gateway/negotiate.go, modality_text.go, relay.go | Direct rewrite preserves more than IR conversion; `Supports` unconditionally accepts candidates. | Preflight all parts against negotiated protocol and declarations before provider attempts. Rebuild from original per candidate. |
| gateway/log_policy.go, log.go, relay.go | Raw bodies can be retained even on pre-admission failure. | Suppress attachment captures including failures and streams. Keep bounded reads and cancellation. |
| model/model.go, frontend model controls | Input vocabulary lacks file. | Separate input declarations from output and actual per-probe observations. |

## Sequence and verification

1. Add failing gateway transport cases, then extend the sealed IR and existing request codecs. Preserve direct wire data; refuse incompatible conversions before sending. No downloads, new storage, token estimation or media synthesis by the gateway.
2. Cover local refusal, route fallback, privacy and limits in gateway tests. Keep `safehttp` and provider/key accounting intact.
3. Extend existing model controls and single Probe, not bulk jobs. Test content-specific answers and negative results separately from transport.
4. Exercise synthetic fixtures through the application and a strict mock. Run Go, frontend and `lab/lab.sh test` on dev and rebuilt staging. Review, publish only the feature branch and verify CI for the PR head.
