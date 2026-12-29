package protocols

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// This file is the single source for how this codebase recognises SSE
// framing and data lines. Every reader of a stream must share one answer:
// one reader requiring a space after "data:" while another accepts its
// absence reads the same delivered stream as two different streams, and
// the stricter side silently drops frames that were already paid for.

// SSEFrameEnd returns the offset and length of the first blank-line frame
// separator in buf, or (-1, 0) when no complete frame has arrived yet. SSE
// permits "\n", "\r\n", or "\r" line endings, so the separator is "\n\n",
// "\n\r\n", or — for a stream using CRLF throughout — "\r\n\r\n", which is
// a shape with no two consecutive newlines in it: a framer scanning for
// "\n\n" alone never finds a frame and drops the whole stream. The scan
// keys on a newline followed by an optional carriage return and another
// newline, which covers the LF and CRLF spellings (a bare-CR stream would
// need "\r\r", and nothing in this stack splits lines on bare CR); a
// partial separator at the end of buf deliberately does not match, so a
// frame split across reads is held until its tail arrives. The bytes
// before the returned offset are the frame's block, with each line's own
// trailing "\r" left for the per-line TrimSpace that already exists at
// every caller.
func SSEFrameEnd(buf string) (index, sepLen int) {
	for i := 0; i+1 < len(buf); i++ {
		if buf[i] != '\n' {
			continue
		}
		if buf[i+1] == '\n' {
			return i, 2
		}
		if i+2 < len(buf) && buf[i+1] == '\r' && buf[i+2] == '\n' {
			return i, 3
		}
	}
	return -1, 0
}

// SSEDataPayload reports whether line is an SSE data line, and hands back
// its payload with surrounding whitespace removed. The space after the
// colon is optional — the SSE grammar says so, and upstreams exist that
// send `data:{...}` — so a reader that requires it drops every frame of a
// delivered, billed stream. Leading whitespace on the line itself is
// tolerated.
//
// An empty payload returns ("", true): the line WAS a data line, and
// whether an empty one means anything is the caller's question, not this
// function's.
//
// This is the parsing-side reading; it normalises whitespace because its
// callers hand the payload to a JSON decoder. The prefix rule itself is
// SSEDataPayloadStart's — one definition, both readings. A forwarder that
// must reproduce the caller's framing byte-for-byte uses
// SSEDataPayloadStart directly.
func SSEDataPayload(line string) (payload string, ok bool) {
	trimmed := strings.TrimSpace(line)
	start, ok := SSEDataPayloadStart([]byte(trimmed))
	if !ok {
		return "", false
	}
	return strings.TrimSpace(trimmed[start:]), true
}

// SSEDataPayloadStart returns the offset where an SSE data line's payload
// starts — after "data:" and at most one optional space — or ok=false for
// a line that is not a data line. It applies the same prefix rule as
// SSEDataPayload but normalises nothing, and in particular does NOT trim
// the line: a verbatim forwarder must not silently reframe a line it did
// not recognise, so leading whitespace means "not a data line" here while
// the parsing-side reading trims it away first. The bytes from start
// onward, and the prefix before it, are exactly the caller's, so a
// forwarder can rewrite the payload and put the provider's own framing
// back untouched.
func SSEDataPayloadStart(line []byte) (start int, ok bool) {
	// Without a colon the whole line is the field name and the value is empty.
	if string(line) == "data" || string(line) == "data\n" || string(line) == "data\r\n" {
		return len("data"), true
	}
	const prefix = "data:"
	if len(line) < len(prefix) || string(line[:len(prefix)]) != prefix {
		return 0, false
	}
	start = len(prefix)
	if start < len(line) && line[start] == ' ' {
		start++
	}
	return start, true
}

// SSEScanner returns LF-terminated lines, including directives and blank lines.
// Use Scan for immediate lines or ScanJSON for event-validated JSON relays.
// Both the physical lines and the accumulated event are bounded.
type SSEScanner struct {
	lines         *bufio.Scanner
	onLine        func([]byte) // upstream capture, before joining data fields
	protocol      ProtocolID
	limit, size   int
	line, pending []byte
	first, fields []byte // reusable scratch for the current event
	terminal      sseTerminal
	stopped       bool
	err           error
}

func NewSSEScanner(r io.Reader, protocol ProtocolID, limit int) *SSEScanner {
	lines := bufio.NewScanner(r)
	lines.Buffer(make([]byte, 0, min(64<<10, limit)), limit)
	return &SSEScanner{lines: lines, protocol: protocol, limit: limit}
}

// Bytes is valid until the next Scan or ScanJSON.
func (s *SSEScanner) Bytes() []byte { return s.line }
func (s *SSEScanner) Err() error    { return s.err }

func (s *SSEScanner) readLine() []byte {
	if !s.lines.Scan() {
		s.err = s.lines.Err()
		return nil
	}
	line := s.lines.Bytes()
	if len(line) == 0 {
		s.size = 0
	} else {
		s.size += len(line) + 1
		if s.size > s.limit {
			s.err = bufio.ErrTooLong
			return nil
		}
	}
	line = append(line, '\n')
	if s.onLine != nil {
		s.onLine(bytes.Clone(line))
	}
	return line
}

// Scan preserves the line-oriented API for non-relay readers: return complete
// lines immediately and replay malformed fragments as received.
func (s *SSEScanner) Scan() bool { return s.scan(false) }

// ScanJSON returns lines for a JSON relay. Wait for the event boundary before
// exposing any data: even a complete JSON object can be just the first field
// of an invalid event. Never decode, bill or forward fragments independently.
func (s *SSEScanner) ScanJSON() bool { return s.scan(true) }

func (s *SSEScanner) scan(strict bool) bool {
	if s.stopped {
		return false
	}
	if len(s.pending) > 0 {
		n := bytes.IndexByte(s.pending, '\n') + 1
		s.line, s.pending = s.pending[:n], s.pending[n:]
	} else {
		if s.err != nil {
			return false
		}
		s.line = s.readLine()
		if s.line == nil {
			return false
		}
		if start, ok := SSEDataPayloadStart(s.line); ok {
			payload := bytes.TrimSpace(s.line[start:])
			if strict || len(payload) == 0 || (string(payload) != "[DONE]" && !json.Valid(payload)) {
				s.line = s.joinData(start, strict)
				if s.line == nil {
					return false
				}
			}
		}
	}
	// Never read past a complete terminal, even if the transport has already
	// buffered another event or returned an error alongside these bytes.
	if len(s.line) == 1 {
		s.stopped = s.terminal != sseOpen
	} else if start, ok := SSEDataPayloadStart(s.line); ok {
		data := bytes.TrimSpace(s.line[start:])
		if strict && (s.protocol == ProtocolOpenAI || s.protocol == ProtocolGemini) && streamErrorEnvelope(data) {
			s.pending = nil
			s.err = errors.New("upstream sent a stream error event")
			return false
		}
		s.terminal = classifySSETerminal(s.protocol, data)
	}
	return true
}

// Chat and Gemini do not report an inline error via their stream decoders.
// A later [DONE] must not turn it into a successful completion. Do not copy
// the upstream message into the error returned to the gateway.
func streamErrorEnvelope(data []byte) bool {
	if !bytes.Contains(data, []byte(`"error"`)) && !bytes.Contains(data, []byte(`\u`)) {
		return false
	}
	var event struct {
		Error json.RawMessage `json:"error"`
	}
	return json.Unmarshal(data, &event) == nil && len(event.Error) > 0 && string(event.Error) != "null"
}

// collectData consumes at most the current event. readLine supplies one LF
// per field (even an empty one); remove only the last LF. Keep directives
// for forwarding and, in line mode only, raw fragments for verbatim replay.
func (s *SSEScanner) collectData(start int, strict bool) (data, raw []byte, multiline bool) {
	s.first = append(s.first[:0], s.line...)
	data = s.first[start:]
	s.fields = s.fields[:0]
	for {
		line := s.readLine()
		if line == nil {
			break
		}
		if !strict {
			raw = append(raw, line...)
		}
		if k, ok := SSEDataPayloadStart(line); ok {
			if !multiline {
				data = bytes.Clone(data)
				multiline = true
			}
			data = append(data, line[k:]...)
		} else {
			s.fields = append(s.fields, line...)
		}
		if len(line) == 1 {
			break
		}
	}
	return data[:len(data)-1], raw, multiline
}

func (s *SSEScanner) joinData(start int, strict bool) []byte {
	data, raw, multiline := s.collectData(start, strict)
	if s.err == bufio.ErrTooLong {
		return nil
	}
	s.pending = s.fields
	payload := bytes.TrimSpace(data)
	if !multiline {
		if !strict || len(payload) == 0 || string(payload) == "[DONE]" || json.Valid(data) {
			return s.first
		}
	} else {
		var compact bytes.Buffer
		// A colonless 'data' field is empty; it needs a colon to carry JSON.
		if start == len("data") {
			compact.WriteString("data:")
		} else {
			compact.Write(s.first[:start])
		}
		// Compact only after joining: a literal LF inside a string or number
		// is a syntax error, never an escape sequence or an invitation to splice.
		if len(payload) == 0 || string(payload) == "[DONE]" {
			compact.Write(payload)
			return append(compact.Bytes(), '\n')
		}
		if json.Compact(&compact, data) == nil {
			return append(compact.Bytes(), '\n')
		}
	}
	if !strict {
		s.pending = raw
		return s.first
	}
	s.pending = nil
	if s.err == nil {
		s.err = errors.New("invalid JSON in upstream SSE event")
	}
	return nil
}

type sseTerminal uint8

const (
	sseOpen sseTerminal = iota
	sseSuccess
	sseFailure
)

// FailureEvent reports an explicit error on the wire, independently of
// any local validation error a decoder might return from Finish.
func (s *SSEScanner) FailureEvent() bool { return s.terminal == sseFailure }

// SuccessEvent reports a wire terminal that still needs decoder validation.
func (s *SSEScanner) SuccessEvent() bool { return s.terminal == sseSuccess }

// Complete requires both semantic completion and the protocol's wire terminal.
// A Chat finish_reason or Claude message_delta can precede usage or an error.
// Gemini has no required sentinel; the generic relay also trusts its decoder.
func (s *SSEScanner) Complete(sawDone bool) bool {
	if !sawDone || s.FailureEvent() {
		return false
	}
	switch s.protocol {
	case ProtocolOpenAI, ProtocolClaude, ProtocolResponses:
		return s.SuccessEvent()
	default:
		return true
	}
}

func classifySSETerminal(protocol ProtocolID, data []byte) sseTerminal {
	if string(data) == "[DONE]" && (protocol == "" || protocol == ProtocolOpenAI || protocol == ProtocolGemini) {
		return sseSuccess
	}
	if protocol == ProtocolOpenAI || protocol == ProtocolGemini {
		return sseOpen
	}
	var event struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(data, &event) != nil {
		return sseOpen
	}
	switch event.Type {
	case "message_stop":
		if protocol == "" || protocol == ProtocolClaude {
			return sseSuccess
		}
	case "response.completed", "response.done", "response.incomplete", "response.failed":
		if protocol == "" || protocol == ProtocolResponses {
			if event.Type == "response.failed" {
				return sseFailure
			}
			return sseSuccess
		}
	case "error":
		return sseFailure
	}
	return sseOpen
}
