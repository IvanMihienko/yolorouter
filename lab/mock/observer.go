package main

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"sync/atomic"
)

// Only return evidence for synthetic lab inputs. Parse the wire independently
// of the router codecs so a matching encoder/decoder bug cannot pass the test.
var observed atomic.Int64

type chatTurn struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

func wireEvidence(messages []chatTurn) string {
	var evidence []string
	for _, msg := range messages {
		evidence = append(evidence, msg.Role)
		if text, ok := msg.Content.(string); ok {
			evidence = append(evidence, fmt.Sprintf("text:%x", sha256.Sum256([]byte(text))))
			continue
		}
		parts, ok := msg.Content.([]any)
		if !ok {
			return "invalid"
		}
		for _, raw := range parts {
			part, _ := raw.(map[string]any)
			kind, _ := part["type"].(string)
			if kind == "text" {
				text, _ := part["text"].(string)
				evidence = append(evidence, fmt.Sprintf("text:%x", sha256.Sum256([]byte(text))))
				continue
			}
			src, _ := part[kind].(map[string]any)
			var mime, data string
			switch kind {
			case "input_audio":
				data, _ = src["data"].(string)
				format, _ := src["format"].(string)
				mime = "audio/" + format
				if format == "mp3" {
					mime = "audio/mpeg"
				}
			case "video_url", "image_url", "file":
				key := "url"
				if kind == "file" {
					key = "file_data"
				}
				uri, _ := src[key].(string)
				if strings.HasPrefix(uri, "https://") {
					evidence = append(evidence, fmt.Sprintf("%s:url:%x", kind, sha256.Sum256([]byte(uri))))
					continue
				}
				prefix, b64, found := strings.Cut(uri, ";base64,")
				if !found || !strings.HasPrefix(prefix, "data:") {
					return "invalid"
				}
				mime = strings.TrimPrefix(prefix, "data:")
				data = b64
			default:
				return "invalid"
			}
			b, err := base64.StdEncoding.DecodeString(data)
			if err != nil || len(b) == 0 {
				return "invalid"
			}
			evidence = append(evidence, fmt.Sprintf("%s:%s:%x", kind, mime, sha256.Sum256(b)))
		}
	}
	return strings.Join(evidence, "|")
}

func fixtureAnswer(messages []chatTurn) string {
	evidence := wireEvidence(messages)
	for marker, answer := range map[string]string{
		"|input_audio:audio/wav:552c3a54bd1b0a05374a0ea3ef435882648287254642e79afa60c3c110c23e2c": "7429",
		"|video_url:video/mp4:d05b9e1a287154b89fb3934f094d436194152feaf1432520376f80c5e29704bb":   "3856",
		"|file:application/pdf:80ceea03c795bf922eae73b2837246ed9583f51d64702c615b4df5998d4f5363":  "6193",
	} {
		if strings.HasSuffix(evidence, marker) {
			return answer
		}
	}
	return "red"
}
