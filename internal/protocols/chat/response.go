package chat

import (
	"encoding/json"
	"fmt"
	"github.com/yolorouter/yolorouter/internal/protocols"
	"github.com/yolorouter/yolorouter/internal/protocols/chat/agent"
	"strings"
)

// ResponseDecoder decodes OpenAI Chat Completions responses into IR.
type ResponseDecoder struct{}

func (ResponseDecoder) DecodeResponse(body json.RawMessage) (*protocols.IRResponse, error) {
	var resp struct {
		ID      string `json:"id"`
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Role             string           `json:"role"`
				Content          string           `json:"content"`
				ReasoningContent string           `json:"reasoning_content,omitempty"`
				ToolCalls        []map[string]any `json:"tool_calls,omitempty"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage *struct {
			PromptTokens        int `json:"prompt_tokens"`
			CompletionTokens    int `json:"completion_tokens"`
			TotalTokens         int `json:"total_tokens"`
			PromptTokensDetails *struct {
				CachedTokens int `json:"cached_tokens"`
				// OpenRouter documents a cache-WRITE count nested here, beside
				// cached_tokens: "Number of tokens written to the cache. This
				// appears on the first request when establishing a new cache
				// entry." It is the standard spelling and takes precedence over
				// the top-level alias below.
				//
				// A pointer so "field absent" is distinguishable from "field
				// present and 0". An explicit zero is an assertion that there
				// was no cache write, and it must win over a stale non-zero
				// alias — an int would read it as absent and bill the alias.
				CacheWriteTokens *int `json:"cache_write_tokens"`
			} `json:"prompt_tokens_details,omitempty"`
			CompletionTokensDetails *struct {
				ReasoningTokens int `json:"reasoning_tokens"`
			} `json:"completion_tokens_details,omitempty"`
			PromptCacheHitTokens  int `json:"prompt_cache_hit_tokens,omitempty"`
			PromptCacheMissTokens int `json:"prompt_cache_miss_tokens,omitempty"`
			// Non-standard cache-write breakdown; see
			// protocols.CacheWriteAliasField. Set by gateways fronting an
			// Anthropic model (this one included, see openAIWireUsage). Like
			// cached_tokens it sits INSIDE prompt_tokens, so it is recorded,
			// never added.
			CacheCreationInputTokens int `json:"cache_creation_input_tokens,omitempty"`
		} `json:"usage,omitempty"`
	}

	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("parse openai response: %w", err)
	}

	irResp := protocols.NewIRResponse(resp.ID, resp.Model)

	sigs := map[string]string{}
	if len(resp.Choices) > 0 {
		choice := resp.Choices[0]
		irResp.Content = choice.Message.Content
		irResp.ReasoningContent = choice.Message.ReasoningContent
		irResp.StopReason = mapToIRStopReason(choice.FinishReason)

		for _, tc := range choice.Message.ToolCalls {
			fn, _ := tc["function"].(map[string]interface{})
			if fn == nil {
				continue
			}
			id, _ := tc["id"].(string)
			name, _ := fn["name"].(string)
			args, _ := fn["arguments"].(string)
			if sig := agent.Signature(tc); sig != "" {
				sigs[id] = sig
			}
			irResp.ToolCalls = append(irResp.ToolCalls, protocols.IRToolCall{
				ID: id, Name: name, Arguments: args,
			})
		}
	}

	if len(sigs) > 0 {
		irResp.Vendor = protocols.NewVendorBag()
		irResp.Vendor.Set(agent.Signatures, sigs)
	}
	if resp.Usage != nil {
		irResp.Usage = protocols.IRUsage{
			PromptTokens:          resp.Usage.PromptTokens,
			CompletionTokens:      resp.Usage.CompletionTokens,
			TotalTokens:           resp.Usage.TotalTokens,
			CacheIncludedInPrompt: true,
		}
		if resp.Usage.PromptTokensDetails != nil && resp.Usage.PromptTokensDetails.CachedTokens > 0 {
			irResp.Usage.CacheReadTokens = resp.Usage.PromptTokensDetails.CachedTokens
		}
		// reasoning_tokens is a breakdown OF completion_tokens (OpenAI counts
		// reasoning inside the output total), so it is recorded but NOT added.
		if resp.Usage.CompletionTokensDetails != nil {
			irResp.Usage.ReasoningTokens = resp.Usage.CompletionTokensDetails.ReasoningTokens
		}
		if resp.Usage.PromptCacheHitTokens > 0 {
			// DeepSeek uses prompt_cache_hit_tokens instead of prompt_tokens_details.cached_tokens
			irResp.Usage.CacheReadTokens = resp.Usage.PromptCacheHitTokens
		}
		// prompt_cache_miss_tokens is deliberately NOT mapped to CacheWriteTokens.
		// DeepSeek splits the prompt into hit + miss (hit + miss == prompt_tokens);
		// "miss" is the part that was NOT served from cache, not a cache-creation
		// charge — DeepSeek has no cache-write concept. Mapping it made
		// NetPromptTokens compute prompt - hit - miss == 0 for every DeepSeek
		// request, so the entire input was billed at cache-write price (unset, i.e.
		// free, on most non-Anthropic models). The miss portion is already covered
		// by PromptTokens - CacheReadTokens.
		//
		// Cache WRITE has two spellings in the wild and they mean the same
		// breakdown of prompt_tokens, so exactly one is taken — never summed.
		// OpenRouter's nested cache_write_tokens is the documented contract and
		// wins; the top-level alias is what new-api-style gateways (including
		// this one's own egress) emit and serves as the fallback.
		//
		// Precedence is by field PRESENCE, not by value: an explicitly reported
		// 0 asserts "no cache write" and must beat a stale non-zero alias. A
		// negative value is likewise carried through rather than masked, so the
		// billing gate can refuse the whole record.
		irResp.Usage.CacheWriteTokens = resp.Usage.CacheCreationInputTokens
		if resp.Usage.PromptTokensDetails != nil && resp.Usage.PromptTokensDetails.CacheWriteTokens != nil {
			irResp.Usage.CacheWriteTokens = *resp.Usage.PromptTokensDetails.CacheWriteTokens
		}
		// Set the verdict at the IR exit so every consumer reads Invalid instead
		// of re-judging on data the conversion has since distorted. See
		// IRUsage.IsIncoherent.
		irResp.Usage.Invalid = irResp.Usage.IsIncoherent()
	}

	return irResp, nil
}

// StreamDecoder decodes OpenAI SSE stream chunks into IR deltas.
type StreamDecoder struct {
	buffer        string
	started       bool
	done          bool
	calls         map[int]*streamCall
	pending       []pendingToolDelta
	toolErr       error
	argumentBytes int
}

type streamCall struct {
	start           protocols.DeltaToolCallStart
	signature       string
	args            strings.Builder
	sentBytes       int
	emitted         bool
	streamingHeader bool
}

// Keep starts and fragments in wire order, even across parallel calls. Zero
// marks a start; each nonempty fragment ends at a byte offset in the call's
// validation buffer, so waiting for metadata doesn't require a second copy.
type pendingToolDelta struct {
	call *streamCall
	end  int
}

func NewStreamDecoder() *StreamDecoder {
	return &StreamDecoder{calls: make(map[int]*streamCall)}
}

// Starts are immutable on the client wire. A split header may be followed by
// a signature even after its arguments; hold it and any calls behind it in
// first-seen order. A conventional ID + name + empty arguments header can
// be released when the object closes; retain split headers until signed
// or terminal so a trailing signature can still precede the start.
func (d *StreamDecoder) toolDelta(out []protocols.IRStreamDelta, tc map[string]any) []protocols.IRStreamDelta {
	if d.toolErr != nil || d.done {
		return out
	}
	idx, hasIndex := tc["index"].(float64)
	fn, _ := tc["function"].(map[string]any)
	id, _ := tc["id"].(string)
	name, _ := fn["name"].(string)
	args, ok := fn["arguments"].(string)
	sig := agent.Signature(tc)
	if idx < 0 || float64(int(idx)) != idx || (tc["index"] != nil && !hasIndex) || (!ok && fn["arguments"] != nil) {
		d.toolErr = fmt.Errorf("invalid chat tool delta")
		return out
	}
	i := int(idx)
	c := d.calls[i]
	if c == nil {
		c = &streamCall{
			start:           protocols.DeltaToolCallStart{Index: i},
			streamingHeader: id != "" && name != "" && ok && args == "",
		}
		d.calls[i] = c
		d.pending = append(d.pending, pendingToolDelta{call: c})
	}
	if !mergeToolField(&c.start.ID, id) || !mergeToolField(&c.start.Name, name) ||
		(c.emitted && sig != "" && c.signature != sig) || !mergeToolField(&c.signature, sig) {
		d.toolErr = fmt.Errorf("conflicting chat tool metadata at index %d", i)
		return out
	}
	// Bound aggregate validation state across fragments and parallel calls
	// to the same budget as a non-stream IR response.
	d.argumentBytes += len(args)
	if d.argumentBytes > 32<<20 {
		d.toolErr = fmt.Errorf("chat tool arguments exceed stream limit")
		return out
	}
	if args != "" {
		c.args.WriteString(args)
		if c.emitted && len(d.pending) == 0 {
			c.sentBytes = c.args.Len()
			return append(out, protocols.DeltaToolCallArgs{Index: i, Arguments: args})
		}
		d.pending = append(d.pending, pendingToolDelta{call: c, end: c.args.Len()})
	}
	return d.flushCalls(out, false)
}

func mergeToolField(field *string, value string) bool {
	if value == "" {
		return true
	}
	if *field != "" && *field != value {
		return false
	}
	*field = value
	return true
}

func (d *StreamDecoder) flushCalls(out []protocols.IRStreamDelta, final bool) []protocols.IRStreamDelta {
	for len(d.pending) > 0 {
		next := d.pending[0]
		c := next.call
		if next.end != 0 {
			fragment := c.args.String()[c.sentBytes:next.end]
			out = append(out, protocols.DeltaToolCallArgs{Index: c.start.Index, Arguments: fragment})
			c.sentBytes = next.end
			d.pending = d.pending[1:]
			continue
		}
		ready := c.signature != ""
		if !ready && c.streamingHeader && !final {
			args := strings.TrimSpace(c.args.String())
			ready = strings.HasSuffix(args, "}") && json.Valid([]byte(args))
		}
		if !final && (!ready || c.start.Name == "" || c.start.ID == "") {
			break
		}
		if c.start.ID == "" {
			c.start.ID = "call_" + protocols.RandomString(12)
		}
		if c.signature != "" {
			out = append(out, agent.SignatureDelta{Index: c.start.Index, Signature: c.signature})
		}
		out = append(out, c.start)
		c.emitted = true
		d.pending = d.pending[1:]
	}
	if len(d.pending) == 0 {
		d.pending = nil
	}
	return out
}

func (d *StreamDecoder) complete(out []protocols.IRStreamDelta, reason string) []protocols.IRStreamDelta {
	if d.done || d.toolErr != nil {
		return out
	}
	d.done = true
	for _, c := range d.calls {
		args := strings.TrimSpace(c.args.String())
		badArgs := c.args.Len() != 0 && (!strings.HasPrefix(args, "{") || !json.Valid([]byte(c.args.String())))
		if strings.TrimSpace(c.start.Name) == "" || (badArgs && !protocols.IRStopReasonIsAbnormal(reason)) {
			d.toolErr = fmt.Errorf("incomplete or malformed chat tool call at index %d", c.start.Index)
			return out
		}
	}
	out = d.flushCalls(out, true)
	d.calls = nil
	return append(out, protocols.DeltaDone{StopReason: reason})
}

func (d *StreamDecoder) DecodeChunk(raw string) ([]protocols.IRStreamDelta, error) {
	d.buffer += raw
	var deltas []protocols.IRStreamDelta

	for {
		pos, sepLen := protocols.SSEFrameEnd(d.buffer)
		if pos < 0 {
			break
		}
		block := d.buffer[:pos]
		d.buffer = d.buffer[pos+sepLen:]

		for _, line := range strings.Split(block, "\n") {
			data, ok := protocols.SSEDataPayload(line)
			if !ok {
				continue
			}
			if data == "[DONE]" {
				deltas = d.complete(deltas, "stop")
				continue
			}
			chunk := json.RawMessage(data)
			deltas = append(deltas, d.parseChunk(chunk)...)
		}
	}

	return deltas, nil
}

func (d *StreamDecoder) Finish() ([]protocols.IRStreamDelta, error) {
	var out []protocols.IRStreamDelta
	if strings.TrimSpace(d.buffer) != "" {
		remaining := d.buffer
		d.buffer = ""
		out, _ = d.DecodeChunk(remaining + "\n\n")
	}
	if d.toolErr == nil && len(d.calls) > 0 && !d.done {
		d.toolErr = fmt.Errorf("unterminated chat tool stream")
	}
	return out, d.toolErr
}

func (d *StreamDecoder) parseChunk(raw json.RawMessage) []protocols.IRStreamDelta {
	var chunk struct {
		ID      string `json:"id"`
		Model   string `json:"model"`
		Choices []struct {
			Delta struct {
				Content          string           `json:"content"`
				ReasoningContent string           `json:"reasoning_content"`
				ToolCalls        []map[string]any `json:"tool_calls,omitempty"`
				Role             string           `json:"role"`
			} `json:"delta"`
			FinishReason *string `json:"finish_reason"`
		} `json:"choices"`
		Usage *struct {
			PromptTokens        int `json:"prompt_tokens"`
			CompletionTokens    int `json:"completion_tokens"`
			TotalTokens         int `json:"total_tokens"`
			PromptTokensDetails *struct {
				CachedTokens int `json:"cached_tokens"`
				// OpenRouter documents a cache-WRITE count nested here, beside
				// cached_tokens: "Number of tokens written to the cache. This
				// appears on the first request when establishing a new cache
				// entry." It is the standard spelling and takes precedence over
				// the top-level alias below.
				//
				// A pointer so "field absent" is distinguishable from "field
				// present and 0". An explicit zero is an assertion that there
				// was no cache write, and it must win over a stale non-zero
				// alias — an int would read it as absent and bill the alias.
				CacheWriteTokens *int `json:"cache_write_tokens"`
			} `json:"prompt_tokens_details,omitempty"`
			CompletionTokensDetails *struct {
				ReasoningTokens int `json:"reasoning_tokens"`
			} `json:"completion_tokens_details,omitempty"`
			PromptCacheHitTokens  int `json:"prompt_cache_hit_tokens,omitempty"`
			PromptCacheMissTokens int `json:"prompt_cache_miss_tokens,omitempty"`
			// Non-standard cache-write breakdown; see
			// protocols.CacheWriteAliasField. Set by gateways fronting an
			// Anthropic model (this one included, see openAIWireUsage). Like
			// cached_tokens it sits INSIDE prompt_tokens, so it is recorded,
			// never added.
			CacheCreationInputTokens int `json:"cache_creation_input_tokens,omitempty"`
		} `json:"usage,omitempty"`
	}

	if json.Unmarshal(raw, &chunk) != nil {
		return nil
	}

	var deltas []protocols.IRStreamDelta

	// Message start
	if !d.started && chunk.ID != "" {
		d.started = true
		deltas = append(deltas, protocols.DeltaMessageStart{ID: chunk.ID, Model: chunk.Model})
	}

	// Content
	if len(chunk.Choices) > 0 {
		choice := chunk.Choices[0]

		if choice.Delta.ReasoningContent != "" {
			deltas = append(deltas, protocols.DeltaThinking{Text: choice.Delta.ReasoningContent})
		}
		if choice.Delta.Content != "" {
			deltas = append(deltas, protocols.DeltaText{Text: choice.Delta.Content})
		}

		for _, tc := range choice.Delta.ToolCalls {
			deltas = d.toolDelta(deltas, tc)
		}
		if choice.FinishReason != nil && *choice.FinishReason != "" {
			deltas = d.complete(deltas, mapToIRStopReason(*choice.FinishReason))
		}
	}

	// Usage.
	//
	// The gate deliberately does NOT require prompt/completion to be non-zero: a
	// fully cache-hit request legitimately reports prompt_tokens:0 with
	// prompt_cache_hit_tokens:N, and some gateways report only total_tokens.
	// Dropping those chunks left encoder.Usage() at zero — nothing billed, the
	// client's include_usage frame suppressed, and a benign post-DONE read error
	// no longer excused, turning a complete response into a 502.
	if chunk.Usage != nil {
		usage := protocols.IRUsage{
			PromptTokens:          chunk.Usage.PromptTokens,
			CompletionTokens:      chunk.Usage.CompletionTokens,
			TotalTokens:           chunk.Usage.TotalTokens,
			CacheIncludedInPrompt: true,
		}
		if chunk.Usage.PromptTokensDetails != nil {
			usage.CacheReadTokens = chunk.Usage.PromptTokensDetails.CachedTokens
		}
		// Breakdown of completion_tokens, not an addition — see the
		// non-streaming decoder above.
		if chunk.Usage.CompletionTokensDetails != nil {
			usage.ReasoningTokens = chunk.Usage.CompletionTokensDetails.ReasoningTokens
		}
		if chunk.Usage.PromptCacheHitTokens > 0 {
			// DeepSeek uses prompt_cache_hit_tokens instead of prompt_tokens_details.cached_tokens
			usage.CacheReadTokens = chunk.Usage.PromptCacheHitTokens
		}
		// prompt_cache_miss_tokens is deliberately NOT mapped to CacheWriteTokens
		// — see the non-streaming decoder above for the full rationale. The
		// cache_creation_input_tokens alias, by contrast, IS a genuine
		// cache-write count. OpenRouter's nested cache_write_tokens is the
		// documented spelling and wins over the top-level alias; exactly one is
		// taken, never summed. See the non-streaming decoder above.
		usage.CacheWriteTokens = chunk.Usage.CacheCreationInputTokens
		if chunk.Usage.PromptTokensDetails != nil && chunk.Usage.PromptTokensDetails.CacheWriteTokens != nil {
			usage.CacheWriteTokens = *chunk.Usage.PromptTokensDetails.CacheWriteTokens
		}
		// Marked rather than dropped: IRUsage.Merge folds frames into one
		// accumulated record, so dropping this one would leave the previous
		// frame's counts standing and a finish_reason in the same chunk would
		// still complete the stream and bill them. Merge propagates Invalid
		// one-way, so the verdict travels with the record. IsIncoherent (not
		// HasNegativeCount) so the cache-exceeds-prompt impossibility is caught
		// here too, matching what the billing gate decides.
		usage.Invalid = usage.IsIncoherent()
		deltas = append(deltas, protocols.DeltaUsage{Usage: usage})
	}

	return deltas
}

// mapToIRStopReason normalises OpenAI's finish_reason onto the IR vocabulary
// (stop | length | tool_calls | content_filter).
func mapToIRStopReason(reason string) string {
	switch strings.ToLower(strings.TrimSpace(reason)) {
	case "function_call":
		// Deprecated alias of tool_calls, still legal in OpenAI's enum and
		// emitted by some compatible upstreams.
		return "tool_calls"
	case "max_tokens", "model_length", "max_output_tokens":
		// OpenAI's own word is "length", but compat gateways routinely echo the
		// Anthropic / vendor spelling. These are KNOWN synonyms, so folding them
		// in is what new-api's reasonmap does too — and it matters: leaving them
		// verbatim kept IRStopReasonIsAbnormal from recognising a truncation, so
		// a run cut off mid-tool-call was re-encoded as a clean "tool_calls" and
		// the client was told the partial arguments were safe to execute.
		return "length"
	case "safety", "recitation":
		return "content_filter"
	}
	// Genuinely unknown values still pass through verbatim: minting a synthetic
	// marker would oblige every egress encoder to invent a representation, and
	// OpenAI's enum has none. Only established synonyms are normalised.
	return reason
}
