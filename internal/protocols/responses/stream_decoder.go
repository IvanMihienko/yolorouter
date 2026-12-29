package responses

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"github.com/yolorouter/yolorouter/internal/protocols"
	"strings"
)

// Sentinel error for an explicit failure declared mid-stream by the upstream Responses SSE.
// Deliberately carries no raw payload: prompt fragments, tool arguments and other sensitive
// content must not leak into application logs. The handler only needs the error to route
var (
	errResponsesTool             = errors.New("invalid or conflicting responses function call")
	errResponsesStreamFailed     = errors.New("upstream responses stream failed (response.failed event)")
	errResponsesStreamErrorEvent = errors.New("upstream responses stream error event")
)

// StreamDecoder parses an OpenAI Responses API SSE event stream into IR stream deltas.
// Upstream SSE event types follow the ResponsesEvent* constants (see the OpenAI Responses
//
// A small state machine tracks the current message / reasoning / function_call item and
// emits the corresponding IR delta per event type.
// upstreamErr records an explicit upstream error (response.failed / top-level error event);
// Finish() returns it so the IR pipeline can route the in-stream failure back to the handler
type StreamDecoder struct {
	// whether message_start was already emitted
	startEmitted bool
	// Wire positions include non-tool items. IR indices count only calls.
	calls         []*functionCallState
	byOutput      map[int]*functionCallState
	byItem        map[string]*functionCallState
	byCall        map[string]*functionCallState
	argumentBytes int
	usage         protocols.IRUsage
	usageEmitted  bool
	doneEmitted   bool
	upstreamErr   error
}

type functionCallState struct {
	start      protocols.DeltaToolCallStart
	output     *int
	itemID     string
	args       strings.Builder
	final      bool
	valid      bool
	incomplete bool
	digest     [sha256.Size]byte
}

func NewStreamDecoder() *StreamDecoder {
	return &StreamDecoder{
		byOutput: make(map[int]*functionCallState),
		byItem:   make(map[string]*functionCallState),
		byCall:   make(map[string]*functionCallState),
	}
}

// responsesStreamEventWire parses the JSON of a single SSE data frame.
type responsesStreamEventWire struct {
	Type     string            `json:"type"`
	Response *responsesRespMin `json:"response,omitempty"`
	Item     *responsesItemMin `json:"item,omitempty"`
	Delta    string            `json:"delta,omitempty"`
	Text     string            `json:"text,omitempty"`
	// index fields (used by events such as function_call_arguments.delta)
	OutputIndex *int            `json:"output_index,omitempty"`
	ItemID      string          `json:"item_id,omitempty"`
	CallID      string          `json:"call_id,omitempty"`
	Name        string          `json:"name,omitempty"`
	Arguments   json.RawMessage `json:"arguments,omitempty"`
}

type responsesRespMin struct {
	Output []responsesItemMin `json:"output,omitempty"`
	ID     string             `json:"id,omitempty"`
	Model  string             `json:"model,omitempty"`
	Status string             `json:"status,omitempty"`
	Usage  *responsesUsage    `json:"usage,omitempty"`
	Error  *struct {
		Code    string `json:"code,omitempty"`
		Message string `json:"message,omitempty"`
	} `json:"error,omitempty"`
	IncompleteDetails *struct {
		Reason string `json:"reason,omitempty"`
	} `json:"incomplete_details,omitempty"`
}

type responsesItemMin struct {
	Arguments json.RawMessage `json:"arguments,omitempty"`
	Status    string          `json:"status,omitempty"`
	Type      string          `json:"type,omitempty"`
	ID        string          `json:"id,omitempty"`
	CallID    string          `json:"call_id,omitempty"`
	Name      string          `json:"name,omitempty"`
}

// DecodeChunk parses one SSE data line (with any "data: " prefix already stripped) into IR
//
// deltas. Upstream Responses SSE frames have the form "event: <type>\ndata: <json>\n\n";
// callers hand us the data line, and the event type is already carried in the JSON "type"
func (d *StreamDecoder) DecodeChunk(raw string) ([]protocols.IRStreamDelta, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	// tolerate an upstream that still has a glued-on "data:" prefix
	if payload, ok := protocols.SSEDataPayload(raw); ok {
		raw = payload
	}
	if raw == "[DONE]" || raw == "" {
		return nil, nil
	}

	var evt responsesStreamEventWire
	if err := json.Unmarshal([]byte(raw), &evt); err != nil {
		// A vendor-specific field shape (e.g. a numeric error code) must not
		// turn an explicit failure into a pass-through DeltaUnknown. Decode
		// only the discriminator and accounting in that case.
		var failure struct {
			Type     string          `json:"type"`
			Response json.RawMessage `json:"response"`
		}
		if json.Unmarshal([]byte(raw), &failure) != nil || (failure.Type != "error" && failure.Type != "response.failed") {
			return []protocols.IRStreamDelta{protocols.DeltaUnknown{Raw: json.RawMessage(raw)}}, nil
		}
		evt = responsesStreamEventWire{Type: failure.Type}
		var accounting struct {
			Usage *responsesUsage `json:"usage"`
		}
		if json.Unmarshal(failure.Response, &accounting) == nil {
			evt.Response = &responsesRespMin{Usage: accounting.Usage}
		}
	}

	var out []protocols.IRStreamDelta

	// Once the upstream has explicitly failed (response.failed / error event), stop emitting any
	// further deltas — this prevents a later "success terminator" frame such as response.done
	if d.upstreamErr != nil {
		// Keep terminal accounting even if an earlier tool event failed.
		if d.upstreamErr == errResponsesTool {
			switch evt.Type {
			case "response.completed", "response.done", "response.failed", "response.incomplete", "error":
				return d.appendUsageDelta(nil, evt.Response), nil
			}
		}
		return nil, nil
	}

	switch evt.Type {
	case "response.created", "response.in_progress":
		if !d.startEmitted && evt.Response != nil {
			out = append(out, protocols.DeltaMessageStart{ID: evt.Response.ID, Model: evt.Response.Model})
			d.startEmitted = true
		}
	case "response.output_item.added", "response.output_item.done":
		if evt.Item != nil && evt.Item.Type == "function_call" && !d.doneEmitted {
			item := *evt.Item
			if (evt.ItemID != "" && item.ID != "" && evt.ItemID != item.ID) || (evt.CallID != "" && item.CallID != "" && evt.CallID != item.CallID) {
				d.failStreamWith(errResponsesTool)
				break
			}
			if item.ID == "" {
				item.ID = evt.ItemID
			}
			if item.CallID == "" {
				item.CallID = evt.CallID
			}
			out = d.functionItem(out, evt.OutputIndex, item, evt.Type == "response.output_item.done")
		}
	case "response.output_text.delta":
		if evt.Delta != "" {
			out = append(out, protocols.DeltaText{Text: evt.Delta})
		}
	case "response.reasoning_summary_text.delta":
		if evt.Delta != "" {
			out = append(out, protocols.DeltaThinking{Text: evt.Delta})
		}
	case "response.function_call_arguments.delta", "response.function_call_arguments.done":
		if d.doneEmitted {
			break
		}
		item := responsesItemMin{ID: evt.ItemID, CallID: evt.CallID, Name: evt.Name, Arguments: evt.Arguments}
		call := d.lookupCall(evt.OutputIndex, item)
		if call == nil {
			d.failStreamWith(errResponsesTool)
			break
		}
		if evt.Type == "response.function_call_arguments.done" {
			out = d.snapshot(out, call, evt.Arguments)
		} else if evt.Delta != "" {
			// Bound buffered fragments to the non-stream IR response budget.
			d.argumentBytes += len(evt.Delta)
			if call.final || d.argumentBytes > 32<<20 {
				d.failStreamWith(errResponsesTool)
				break
			}
			call.args.WriteString(evt.Delta)
			out = append(out, protocols.DeltaToolCallArgs{Index: call.start.Index, Arguments: evt.Delta})
		}
	case "response.completed":
		out = d.appendUsageDelta(out, evt.Response)
		out = d.appendTerminal(out, evt.Response)
	case "response.failed":
		// Keep whatever usage the failed response carries: the user is not
		// charged (Finish returns an error, so the handler settles as failure),
		// but provider_cost / account_cost and dispatch analytics must still
		// reflect the tokens the upstream actually consumed. The non-streaming
		// ResponseDecoder already preserves failure usage; this path used to
		// drop it. Still deliberately NO DeltaDone — see below.
		out = d.appendUsageDelta(out, evt.Response)
		// Upstream explicit failure: record the type only, never raw content
		// (avoids leaking prompt fragments / tool args into application logs).
		// **Do not emit protocols.DeltaDone**: emitting Done would make the ingress encoder write a
		// "looks successful" terminator frame (the counterpart of Claude message_stop / Chat
		// finish_reason=stop / Gemini finishReason=STOP), so the client would treat a failed
		// request as a complete response, inconsistent with the server settling it as a 502.
		// upstreamErr is
		d.failStream()
	case "response.incomplete":
		// A run truncated by max_output_tokens ends with response.incomplete
		// instead of response.completed, and that event carries the full usage
		// too. Skipping it left the priciest requests (output limit fully
		// consumed) with zero usage: unbilled, no token counts for the client,
		// and hasMeaningfulUsage=false in the relay, which also stops benign
		// post-DONE read errors from being excused and mislabels healthy
		// providers as 502.
		out = d.appendUsageDelta(out, evt.Response)
		out = d.appendDone(out, responsesIncompleteReason(evt.Response))
	case "response.done":
		// Fallback DONE: usage is still merged (this frame may be richer than the
		// previous terminal event); the terminator itself is deduped by appendDone.
		out = d.appendUsageDelta(out, evt.Response)
		out = d.appendTerminal(out, evt.Response)
	case "error":
		// Never forward the vendor payload as DeltaUnknown. Native passthrough
		// already carries it; translation leaves framing to the gateway.
		out = d.appendUsageDelta(out, evt.Response)
		d.failStreamWith(errResponsesStreamErrorEvent)
	}

	return out, nil
}

// An explicit output_index and both IDs must agree. Never collapse unrelated
// index-less calls into one sentinel slot, or bind an argument by name alone.
func (d *StreamDecoder) lookupCall(idx *int, item responsesItemMin) *functionCallState {
	c := d.byItem[item.ID]
	if c == nil {
		c = d.byCall[item.CallID]
	}
	if c == nil && idx != nil {
		c = d.byOutput[*idx]
	}
	if c == nil {
		return nil
	}
	if idx != nil {
		existing := d.byOutput[*idx]
		if (c.output != nil && *idx != *c.output) || (existing != nil && existing != c) {
			d.failStreamWith(errResponsesTool)
			return nil
		}
	}
	if (item.ID != "" && c.itemID != "" && item.ID != c.itemID) ||
		(item.CallID != "" && item.CallID != c.start.ID) || (item.Name != "" && item.Name != c.start.Name) {
		d.failStreamWith(errResponsesTool)
		return nil
	}
	if idx != nil {
		c.output = idx
		d.byOutput[*idx] = c
	}
	if item.ID != "" {
		c.itemID = item.ID
		d.byItem[item.ID] = c
	}
	return c
}

func (d *StreamDecoder) functionItem(out []protocols.IRStreamDelta, idx *int, item responsesItemMin, done bool) []protocols.IRStreamDelta {
	c := d.lookupCall(idx, item)
	if d.upstreamErr != nil {
		return out
	}
	if c == nil {
		if item.CallID == "" || strings.TrimSpace(item.Name) == "" {
			d.failStreamWith(errResponsesTool)
			return out
		}
		c = &functionCallState{start: protocols.DeltaToolCallStart{Index: len(d.calls), ID: item.CallID, Name: item.Name}, output: idx, itemID: item.ID}
		d.calls = append(d.calls, c)
		if idx != nil {
			d.byOutput[*idx] = c
		}
		if item.ID != "" {
			d.byItem[item.ID] = c
		}
		d.byCall[item.CallID] = c
		out = append(out, c.start)
	}
	if done && item.Status != "" && item.Status != "completed" {
		c.incomplete = true
	}
	if done && item.Arguments != nil {
		out = d.snapshot(out, c, item.Arguments)
	}
	return out
}

func validArguments(args string) bool {
	return strings.HasPrefix(strings.TrimSpace(args), "{") && json.Valid([]byte(args))
}

// The three final snapshot sources all seal the same byte stream. Keep the
// unfinished JSON for validation on delta-only streams, then only a digest.
func (d *StreamDecoder) snapshot(out []protocols.IRStreamDelta, c *functionCallState, raw json.RawMessage) []protocols.IRStreamDelta {
	var args string
	if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &args) != nil {
		d.failStreamWith(errResponsesTool)
		return out
	}
	digest := sha256.Sum256([]byte(args))
	if c.final {
		if digest != c.digest {
			d.failStreamWith(errResponsesTool)
		}
		return out
	}
	suffix, ok := strings.CutPrefix(args, c.args.String())
	if !ok {
		d.failStreamWith(errResponsesTool)
		return out
	}
	c.final = true
	c.digest = digest
	c.valid = validArguments(args)
	d.argumentBytes -= c.args.Len()
	c.args.Reset()
	if suffix != "" {
		out = append(out, protocols.DeltaToolCallArgs{Index: c.start.Index, Arguments: suffix})
	}
	return out
}

// A declared truncation may contain partial JSON; a clean completion may not.
func (d *StreamDecoder) validCalls() bool {
	for _, c := range d.calls {
		if !c.final {
			c.valid = validArguments(c.args.String())
		}
		if c.incomplete || !c.valid {
			return false
		}
	}
	return true
}

func (d *StreamDecoder) Finish() ([]protocols.IRStreamDelta, error) {
	if !d.doneEmitted && d.upstreamErr == nil && !d.validCalls() {
		d.failStreamWith(errResponsesTool)
	}
	return nil, d.upstreamErr
}

// appendUsageDelta merges usage from any terminal event and emits a DeltaUsage
// when that actually added information.
//
// Merges instead of first-wins: a run can send response.completed carrying only
// token counts and then response.done carrying the cached / reasoning
// breakdown (or the reverse). Latching onto whichever arrived first would throw
// the richer one away and under-report billing. IRUsage.Merge only overwrites
// non-zero fields, so a later sparser frame can never blank out counts already
// collected.
func (d *StreamDecoder) appendUsageDelta(out []protocols.IRStreamDelta, resp *responsesRespMin) []protocols.IRStreamDelta {
	if resp == nil || resp.Usage == nil {
		return out
	}
	before := d.usage
	d.collectUsage(resp.Usage)
	if d.usageEmitted && d.usage == before {
		// Nothing new — do not emit a duplicate usage frame.
		return out
	}
	d.usageEmitted = true
	// Marked rather than dropped — see the chat decoder: IRUsage.Merge would
	// otherwise leave an earlier frame's counts standing and let a terminal
	// event bill them as coherent.
	//
	// Merge judges each incoming src frame on its own, but the ACCUMULATED
	// record can still be impossible once frames combine (one frame's prompt,
	// another's oversized cache). Re-weighing the merged result here is what
	// catches that.
	//
	// IsIncoherentMidStream, not IsIncoherent: this record is stitched from
	// every frame seen so far and more may follow, so only the rules that hold
	// on a half-finished stream may be applied. The reasoning-subset rule is
	// excluded because both reasoning and completion counts grow, and latching
	// a verdict on the intermediate state would condemn a stream whose final
	// counts turn out coherent.
	if d.usage.IsIncoherentMidStream() {
		d.usage.Invalid = true
	}
	return append(out, protocols.DeltaUsage{Usage: d.usage})
}

// responsesIncompleteReason maps response.incomplete's incomplete_details.reason
// onto the IR stop-reason vocabulary.
//
// The schema allows more than truncation here — content_filter is equally
// valid. Hardcoding "length" reported a safety block as a token cut-off. The
// IR values are the ones every other decoder uses, so egress encoders can map
// them onto each protocol's own enum: leaking the wire word through would make
// the Chat encoder emit a finish_reason outside OpenAI's enum
// (stop|length|tool_calls|content_filter) and make the Gemini encoder fall
// through to "STOP", presenting a truncated answer as cleanly finished.
//
// Defaults to "length": max_output_tokens is the overwhelmingly common cause,
// and mislabelling an unknown reason as truncation is far safer than letting it
// look like a clean stop.
func responsesIncompleteReason(resp *responsesRespMin) string {
	reason := ""
	if resp != nil && resp.IncompleteDetails != nil {
		reason = resp.IncompleteDetails.Reason
	}
	return normalizeResponsesIncompleteReason(reason)
}

// normalizeResponsesIncompleteReason maps incomplete_details.reason onto the IR
// vocabulary, shared by the streaming and non-streaming decoders so the two can
// never drift apart.
//
// Unknown reasons map to "length", NOT passed through verbatim. This looks like
// it contradicts the project-wide rule that unknown upstream values are
// forwarded as-is (mapFromGeminiFinishReason etc.), but the two situations carry
// different information:
//
//   - An unknown finishReason tells us nothing about whether the run ended
//     abnormally, so inventing a classification would be a guess.
//   - response.incomplete has ALREADY declared the run unfinished. Only the
//     sub-reason is unknown, and abnormality is not in question.
//
// Forwarding the raw sub-reason lost exactly that: IRStopReasonIsAbnormal
// recognises only length / content_filter, so a `server_error` incomplete became
// a non-abnormal stop reason — the Gemini egress encoded it as STOP and the Chat
// egress let a tool-call inference overwrite it with "tool_calls", telling the
// client that arguments from an unfinished run were safe to execute.
//
// Between the two failure modes the choice is not close: mislabelling a
// server_error as truncation costs an inaccurate log line and possibly a futile
// retry with a higher max_tokens; losing abnormality costs a client executing
// half-written tool calls. "length" is also the overwhelmingly common real cause
// and the one value every target protocol can express (MAX_TOKENS / max_tokens).
func normalizeResponsesIncompleteReason(reason string) string {
	if strings.ToLower(strings.TrimSpace(reason)) == "content_filter" {
		return "content_filter"
	}
	return "length"
}

// responsesDoneStatus reports the status carried by a terminal event, if any.
func responsesDoneStatus(resp *responsesRespMin) string {
	if resp == nil {
		return ""
	}
	// Only an error with actual content counts. A compat relay declaring
	// `Error ErrorObj` as a value type (to satisfy the schema, where `error` is
	// required-but-nullable) serialises `"error":{"code":"","message":""}` on a
	// perfectly successful response; treating that as a failure would retroactively
	// fail a fully delivered stream.
	if resp.Error != nil && (resp.Error.Code != "" || resp.Error.Message != "") {
		return "failed"
	}
	return strings.ToLower(strings.TrimSpace(resp.Status))
}

// appendTerminal classifies a terminal event (response.completed /
// response.done) by the status it carries.
//
// Both go through here so the two can never disagree about identical data: a
// compat implementation that puts all terminal state on one event sends
// response.completed with status=incomplete, and classifying only response.done
// would emit DeltaDone("stop") for it — latching doneEmitted and permanently
// discarding the real truncation reason that arrives on the later
// response.incomplete.
//
// A blacklist, matching the non-streaming decoder: only an explicit
// failed/cancelled fails the stream, and only when the stream had not already
// finished — a bookkeeping frame trailing a successful completion must never
// retroactively fail it, which would skip EncodeDone and leave the client with
// no terminator, the user unbilled and a healthy provider circuit-broken.
func (d *StreamDecoder) appendTerminal(out []protocols.IRStreamDelta, resp *responsesRespMin) []protocols.IRStreamDelta {
	status := responsesDoneStatus(resp)
	switch {
	case StatusIsNonServed(status):
		d.failStream()
		return out
	case status == "incomplete":
		return d.appendDone(out, responsesIncompleteReason(resp))
	default:
		// completed / absent / unknown. Absent is the common case: most
		// upstreams' terminal event carries no status, and the field is not in
		// the Response schema's required list.
		if d.doneEmitted {
			return out
		}
		if resp != nil {
			for i, item := range resp.Output {
				if item.Type != "function_call" {
					continue
				}
				// The terminal array may omit earlier non-tool items. Its position
				// is only a fallback when the item carries no identifying IDs.
				var idx *int
				if item.ID == "" && item.CallID == "" {
					idx = &i
				}
				out = d.functionItem(out, idx, item, true)
				if d.upstreamErr != nil {
					return out
				}
			}
		}
		if !d.validCalls() {
			d.failStreamWith(errResponsesTool)
			return out
		}
		return d.appendDone(out, "stop")
	}
}

// failStream marks the stream as failed, but never retroactively: once a
// terminal frame has already been forwarded the client holds a complete answer,
// and failing then would skip EncodeDone — leaving that answer without a
// terminator while the user goes unbilled and a healthy provider is
// circuit-broken. Bookkeeping frames that trail a successful completion are
// therefore ignored.
func (d *StreamDecoder) failStream() { d.failStreamWith(errResponsesStreamFailed) }

func (d *StreamDecoder) failStreamWith(err error) {
	if d.doneEmitted {
		return
	}
	d.upstreamErr = err
}

// appendDone emits at most one DeltaDone per stream and keeps the FIRST stop
// reason.
//
// A truncated run ends with response.incomplete (max_tokens) and may still be
// followed by a generic response.done. The previous guard only scanned the
// deltas produced by the current DecodeChunk call, and each SSE line is a
// separate call, so it could never see across events: the client received two
// terminal frames and the "max_tokens" truncation reason was overwritten by a
// later "stop", making a cut-off answer look cleanly finished.
func (d *StreamDecoder) appendDone(out []protocols.IRStreamDelta, reason string) []protocols.IRStreamDelta {
	if d.doneEmitted {
		return out
	}
	d.doneEmitted = true
	return append(out, protocols.DeltaDone{StopReason: reason})
}

func (d *StreamDecoder) collectUsage(u *responsesUsage) {
	if u == nil {
		return
	}
	// The FRAME gets the full verdict before it is folded in. This is the only
	// place holding one upstream snapshot: Merge deliberately applies the
	// weaker mid-stream verdict, because by the time a record reaches it the
	// caller may be handing over a running total rather than a frame (this
	// decoder does exactly that on the way out). Settling the frame here and
	// letting Invalid propagate is what keeps a self-contradicting snapshot
	// from being waved through.
	frame := responsesUsageToIR(u)
	frame.Invalid = frame.IsIncoherent()
	// Field-level merge so a later, sparser terminal event cannot zero out
	// counts an earlier one already provided. Shares responsesUsageToIR with the
	// non-streaming decoder so neither path can drift on which fields it copies.
	d.usage.Merge(frame)
}
