package gateway

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yolorouter/yolorouter/internal/protocols"
)

const (
	signatureTTL      = 10 * time.Minute
	signatureCapacity = 4096
	maxSignedParts    = 128
	signatureRefusal  = "signed history requires its original route and account"
)

type signatureDigest = [sha256.Size]byte

// The signature alone is not enough: moving it onto another function or
// editing a thinking block is not a replay of the observed signed part.
type signedPart struct {
	token  signatureDigest
	layout partLayout
}

// Position includes ordinary blocks. Ordinal and last count only the opaque
// members of this message, so independent turns need no history offset.
type partLayout struct {
	block, turn             signatureDigest
	position, ordinal, last int
}

type signatureNamespace struct {
	user, caller uint
	alias        signatureDigest
}
type signatureIndex struct {
	signatureNamespace
	token signatureDigest
}
type signatureOwner struct {
	candidate, provider, key uint
	destination, generation  int
	route                    signatureDigest
}
type signatureProof struct {
	owner            signatureOwner
	client, upstream partLayout
}
type signatureRecord struct {
	proof     signatureProof
	until     time.Time
	ambiguous bool
}

// A service restart, expiry or saturation costs availability, never affinity.
// Do not evict live conflicts or let a second issuer take over an entry.
type signatureRegistry struct {
	mu      sync.Mutex
	entries map[signatureIndex]signatureRecord
}

func (r *signatureRegistry) observe(ns signatureNamespace, owner signatureOwner, client, upstream []signedPart, now time.Time) {
	if ns.caller == 0 || owner.key == 0 || len(client) == 0 || len(client) != len(upstream) {
		return
	}
	for i, p := range client {
		// Different codecs can place blocks differently, but must agree on
		// which opaque members belong to each turn.
		u := upstream[i]
		if p.token != u.token || p.layout.ordinal != u.layout.ordinal || p.layout.last != u.layout.last {
			return
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.entries == nil {
		r.entries = make(map[signatureIndex]signatureRecord)
	}
	if len(r.entries)+len(client) > signatureCapacity {
		for k, v := range r.entries {
			if !now.Before(v.until) {
				delete(r.entries, k)
			}
		}
	}
	for i, p := range client {
		idx := signatureIndex{ns, p.token}
		proof := signatureProof{owner, p.layout, upstream[i].layout}
		old, ok := r.entries[idx]
		if !ok && len(r.entries) >= signatureCapacity {
			continue
		}
		conflict := ok && now.Before(old.until) && (old.ambiguous || old.proof != proof)
		r.entries[idx] = signatureRecord{proof, now.Add(signatureTTL), conflict}
	}
}

// Resolve the entire history under one lock. Mixing two individually valid
// signatures from different accounts cannot authorize either destination.
func (r *signatureRegistry) resolve(ns signatureNamespace, parts []signedPart, now time.Time) (signatureOwner, []signedPart, bool) {
	var owner signatureOwner
	out := make([]signedPart, len(parts))
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, p := range parts {
		v, ok := r.entries[signatureIndex{ns, p.token}]
		if !ok || !now.Before(v.until) || v.ambiguous || v.proof.client != p.layout || i > 0 && owner != v.proof.owner {
			return signatureOwner{}, nil, false
		}
		owner = v.proof.owner
		out[i] = signedPart{p.token, v.proof.upstream}
	}
	return owner, out, len(parts) > 0 && completeTurns(out)
}

// Check group boundaries even when a caller has only a slice of the parts.
func completeTurns(parts []signedPart) bool {
	for len(parts) > 0 {
		first := parts[0].layout
		if first.last < 0 || first.last >= len(parts) {
			return false
		}
		for i, p := range parts[:first.last+1] {
			if p.layout.ordinal != i || p.layout.last != first.last || p.layout.turn != first.turn {
				return false
			}
		}
		parts = parts[first.last+1:]
	}
	return true
}

func (rc *Exchange) signatureNamespace() signatureNamespace {
	return signatureNamespace{rc.userID, rc.apiKeyID, sha256.Sum256([]byte(rc.originalModel))}
}

// Bind the actual HTTP target and credential, not just mutable row IDs.
// Gemini uses a different RPC suffix for streaming on the same model.
func (rc *Exchange) signatureOwner(req *http.Request, protocol protocols.ProtocolID, body []byte) signatureOwner {
	c, p, k := rc.attempt.Candidate(), rc.attempt.Provider(), rc.attempt.Key()
	if c == nil || p == nil || k == nil || c.ProviderID != p.ID || k.ProviderID != p.ID {
		return signatureOwner{}
	}
	if !signatureProtocol(protocol) {
		return signatureOwner{}
	}
	// An intermediary selection or project override in the payload cannot
	// be resolved to an immutable account by this gateway. Do not learn or
	// replay provenance on that route, even with an unchanged provider key.
	var envelope struct {
		Model        string          `json:"model"`
		Provider     json.RawMessage `json:"provider"`
		Routing      json.RawMessage `json:"storage_routing"`
		Project      json.RawMessage `json:"project"`
		ProjectID    json.RawMessage `json:"project_id"`
		ProjectCamel json.RawMessage `json:"projectId"`
		Organization json.RawMessage `json:"organization"`
		Account      json.RawMessage `json:"account"`
	}
	if json.Unmarshal(body, &envelope) != nil || envelope.Provider != nil || envelope.Routing != nil ||
		envelope.Project != nil || envelope.ProjectID != nil || envelope.ProjectCamel != nil || envelope.Organization != nil || envelope.Account != nil {
		return signatureOwner{}
	}
	// Gemini selects the model in the URL, not in the request body.
	if protocol == protocols.ProtocolGemini && envelope.Model != "" || protocol != protocols.ProtocolGemini && envelope.Model != c.ProviderModelName {
		return signatureOwner{}
	}
	target := req.URL.String()
	if protocol == protocols.ProtocolGemini {
		target = strings.TrimSuffix(target, ":streamGenerateContent?alt=sse")
		target = strings.TrimSuffix(target, ":generateContent")
	}
	// The encoded tuple is transient. Include effective headers (project,
	// version, auth), configured proxy stance and both model identities.
	data, _ := json.Marshal([]any{
		rc.ingress, protocol, target, req.Header, c.ModelID, c.ProviderModelName,
		p.ProviderType, p.ProxyMode, p.ProxyURL, sha256.Sum256([]byte(k.EncryptedKey)),
	})
	return signatureOwner{c.ID, p.ID, k.ID, p.DestinationVersion, k.ConfigVersion, sha256.Sum256(data)}
}

type signatureHistory struct {
	parts    []signedPart
	owner    signatureOwner
	protocol protocols.ProtocolID
}

func (s *Service) signedCandidates(rc *Exchange, candidates []ModelCandidate) []ModelCandidate {
	if len(rc.signed.parts) == 0 {
		return candidates
	}
	owner, _, ok := s.signatures.resolve(rc.signatureNamespace(), rc.signed.parts, time.Now())
	if ok {
		for i, c := range candidates {
			if c.ID == owner.candidate && c.ProviderID == owner.provider {
				rc.signed.owner = owner
				return candidates[i : i+1]
			}
		}
	}
	return nil
}

// Final check after all rewriters and codec headers, including repaired
// requests. A previously unsigned request cannot acquire a signature either.
func (s *Service) allowSignedDispatch(rc *Exchange, protocol protocols.ProtocolID, body []byte, owner signatureOwner) bool {
	actual, valid := signedFields(protocol, body, false)
	if !valid {
		return false
	}
	if len(rc.signed.parts) == 0 {
		return len(actual) == 0
	}
	bound, expected, ok := s.signatures.resolve(rc.signatureNamespace(), rc.signed.parts, time.Now())
	return ok && owner == bound && owner == rc.signed.owner && slices.Equal(actual, expected)
}

func (rc *Exchange) suppressSignedBodies() { rc.payloadLog = &payloadLogView{} }

func (s *Service) observeSignedReply(rc *Exchange, protocol protocols.ProtocolID, owner signatureOwner, complete bool) {
	upstream, client := rc.UpstreamResponseBody(), rc.ResponseBody()
	if !signatureMarker(upstream) && !signatureMarker(client) {
		return
	}
	rc.suppressSignedBodies()
	if !complete {
		return
	}
	a, ok := signedFields(protocol, upstream, true)
	b, visible := signedFields(rc.ingress, client, true)
	if ok && visible {
		s.signatures.observe(rc.signatureNamespace(), owner, b, a, time.Now())
	}
}

// Inspect the framing the gateway is about to flush, not arbitrary socket
// reads. Native Gemini delivers whole signed parts. Chat and Messages may
// split a call/signature over deltas: suppress their capture too, but never
// treat a fragment as evidence. Nothing is published until successful EOF
// or protocol termination, and the observer retains only bounded digests.
type signatureStream struct {
	*ginClientResponse
	parts       []signedPart // publishable snapshot, never an open turn
	turns       []*geminiStreamTurn
	signedCount int // includes open turns
	implicit    bool
	done        bool
	invalid     bool
}

type geminiStreamTurn struct {
	turnLayout
	stopped bool
}

func (w *signatureStream) Flush() error {
	if signatureMarker(w.pending) {
		// ginClientResponse.Flush appends pending to the audit file. Detach it
		// before that write, not just when the final log policy is applied.
		w.rc.bodies.DropStream()
		w.rc.suppressSignedBodies()
	}
	// An ordinary frame can precede or follow the first opaque block.
	if !w.invalid && w.rc.ingress == protocols.ProtocolGemini && w.rc.signed.protocol == protocols.ProtocolGemini {
		w.collectGemini(w.pending)
	}
	return w.ginClientResponse.Flush()
}

func (w *signatureStream) collectGemini(frame []byte) {
	if w.invalid {
		return
	}
	// ScanJSON has already joined multiline events. A flush can also carry
	// preamble directives, a blank line or a terminal without any parts.
	for line := range bytes.Lines(frame) {
		start, ok := protocols.SSEDataPayloadStart(line)
		if !ok {
			continue
		}
		data := bytes.TrimSpace(line[start:])
		if len(data) == 0 {
			continue
		}
		if string(data) == "[DONE]" {
			// The transport sentinel cannot close a candidate.
			w.done = true
			continue
		}
		root, valid := signatureEnvelope(data, true)
		if !valid || !w.collectGeminiEvent(root) {
			w.invalid = true
			w.parts, w.turns = nil, nil
			return
		}
	}
}

func (w *signatureStream) collectGeminiEvent(root map[string]any) bool {
	raw, present := root["candidates"]
	candidates, ok := raw.([]any)
	if present && !ok {
		return false
	}
	if len(candidates) == 0 {
		return signatureObject(root["usageMetadata"]) != nil
	}
	if w.done || len(candidates) > maxSignedParts {
		return false
	}
	var seen [maxSignedParts]bool
	for _, v := range candidates {
		candidate := signatureObject(v)
		index, ok := w.geminiIndex(candidate, len(candidates))
		if !ok || seen[index] || !w.appendGemini(index, candidate) {
			return false
		}
		seen[index] = true
	}

	// Delivery success is stream-wide. Withhold the entire snapshot while
	// any observed candidate is open, including one first seen after a STOP.
	w.parts = w.parts[:0]
	for _, turn := range w.turns {
		if turn != nil && !turn.stopped {
			return true
		}
	}
	for _, turn := range w.turns {
		if turn != nil {
			w.parts = append(w.parts, turn.finish()...)
		}
	}
	return true
}

// Array position is not a stable identifier. An omitted index can only
// denote zero in a single-candidate stream, never a subset of alternatives.
func (w *signatureStream) geminiIndex(candidate map[string]any, count int) (int, bool) {
	raw, exists := candidate["index"]
	if !exists {
		w.implicit = true
		return 0, count == 1 && len(w.turns) <= 1
	}
	n, ok := raw.(json.Number)
	id, err := n.Int64()
	return int(id), ok && err == nil && id >= 0 && id < maxSignedParts && (!w.implicit || id == 0)
}

func (w *signatureStream) appendGemini(index int, candidate map[string]any) bool {
	for len(w.turns) <= index {
		w.turns = append(w.turns, nil)
	}
	if w.turns[index] == nil {
		w.turns[index] = &geminiStreamTurn{}
	}
	turn := w.turns[index]
	// Truncation, filtering and unknown finish reasons are not clean turns.
	reason, final := candidate["finishReason"]
	if turn.stopped || final && reason != "STOP" {
		return false
	}
	turn.stopped = final
	raw, exists := candidate["content"]
	if !exists {
		return final
	}
	message := signatureObject(raw)
	// Validate ordinary neighbors too, even before the first signed part.
	if role, set := message["role"]; set && role != "model" {
		return false
	}
	parts, ok := message["parts"].([]any)
	if !ok {
		return false
	}
	for _, part := range parts {
		if len(signatureObject(part)) == 0 {
			return false
		}
	}
	before := len(turn.parts)
	if !turn.gemini(message, true) {
		return false
	}
	w.signedCount += len(turn.parts) - before
	return w.signedCount <= maxSignedParts
}
