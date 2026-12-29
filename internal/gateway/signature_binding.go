package gateway

import (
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
type signedPart struct{ token, block signatureDigest }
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
	client, upstream signatureDigest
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
		if p.token != upstream[i].token {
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
		proof := signatureProof{owner, p.block, upstream[i].block}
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
		if !ok || !now.Before(v.until) || v.ambiguous || v.proof.client != p.block || i > 0 && owner != v.proof.owner {
			return signatureOwner{}, nil, false
		}
		owner = v.proof.owner
		out[i] = signedPart{p.token, v.proof.upstream}
	}
	return owner, out, len(parts) > 0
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
	parts   []signedPart
	invalid bool
}

func (w *signatureStream) Flush() error {
	if signatureMarker(w.pending) {
		// ginClientResponse.Flush appends pending to the audit file. Detach it
		// before that write, not just when the final log policy is applied.
		w.rc.bodies.DropStream()
		w.rc.suppressSignedBodies()
		if !w.invalid && w.rc.ingress == protocols.ProtocolGemini && w.rc.signed.protocol == protocols.ProtocolGemini {
			w.collectGemini(w.pending)
		}
	}
	return w.ginClientResponse.Flush()
}

func (w *signatureStream) collectGemini(frame []byte) {
	start, ok := protocols.SSEDataPayloadStart(frame)
	if !ok {
		w.invalid = true
		return
	}
	parts, valid := signedFields(protocols.ProtocolGemini, frame[start:], true)
	if !valid || len(parts)+len(w.parts) > maxSignedParts {
		w.invalid = true
		return
	}
	w.parts = append(w.parts, parts...)
}
