package protocols

import (
	"encoding/base64"
	"errors"
	"io"
	"net/url"
	"path"
	"strings"
	"unicode/utf8"
)

// BlockMedia is a user input, not a generation request. Data is standard
// base64 without a URI prefix, or an opaque URL; no gateway fetch is needed.
type BlockMedia struct {
	Kind, MIME, Data, Filename string
	URL                        bool
	LegacyAudio                bool // nested Chat shape on explicitly configured Responses mappings
	NativeOnly                 bool // options that cannot be represented by other codecs
}

func (BlockMedia) irContentBlock() {}

func asString(x any) string       { s, _ := x.(string); return s }
func object(x any) map[string]any { v, _ := x.(map[string]any); return v }
func first(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v := asString(m[k]); v != "" {
			return v
		}
	}
	return ""
}
func mediaKind(mt string) string {
	switch {
	case strings.HasPrefix(mt, "image/"):
		return "image"
	case strings.HasPrefix(mt, "video/"):
		return "video"
	case strings.HasPrefix(mt, "audio/"):
		return "audio"
	}
	return "file"
}
func fileMIME(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".pdf":
		return "application/pdf"
	case ".txt":
		return "text/plain"
	case ".csv":
		return "text/csv"
	case ".md":
		return "text/markdown"
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".wav":
		return "audio/wav"
	case ".mp3":
		return "audio/mpeg"
	case ".png":
		return "image/png"
	case ".jpeg", ".jpg":
		return "image/jpeg"
	}
	return ""
}
func (m *BlockMedia) reference(v string) {
	if head, data, ok := strings.Cut(v, ","); ok && strings.HasPrefix(head, "data:") && strings.HasSuffix(head, ";base64") {
		m.MIME = strings.TrimSuffix(head[5:], ";base64")
		m.Data = data
		return
	}
	m.URL = true
	m.Data = v
	if u, e := url.Parse(v); e == nil && m.MIME == "" {
		m.MIME = fileMIME(u.Path)
	}
}

// InputPart recognizes the wire shape, including the OpenRouter extensions
// to Chat / Responses. Validation belongs to admission, before key selection.
func InputPart(proto ProtocolID, p map[string]any) (BlockMedia, bool) {
	var m BlockMedia
	typ := asString(p["type"])
	switch proto {
	case ProtocolGemini:
		b := object(p["inlineData"])
		if b == nil {
			b = object(p["inline_data"])
		}
		if b != nil {
			m.Data = asString(b["data"])
		} else {
			b = object(p["fileData"])
			if b == nil {
				b = object(p["file_data"])
			}
			if b == nil {
				return m, false
			}
			m.Data = first(b, "fileUri", "file_uri")
			m.URL = true
		}
		m.MIME = first(b, "mimeType", "mime_type")
		m.Kind = mediaKind(m.MIME)
		m.NativeOnly = len(p) > 1 || len(b) > 2
	case ProtocolClaude:
		if typ != "document" && typ != "image" {
			return m, false
		}
		m.Kind = "file"
		if typ == "image" {
			m.Kind = "image"
		}
		b := object(p["source"])
		m.MIME = asString(b["media_type"])
		m.NativeOnly = len(p) > 2
		switch asString(b["type"]) {
		case "url":
			m.reference(asString(b["url"]))
			if typ == "document" && m.MIME == "" {
				m.MIME = "application/pdf"
			}
		case "text":
			m.Data = base64.StdEncoding.EncodeToString([]byte(asString(b["data"])))
		case "base64":
			m.Data = asString(b["data"])
		}
	case ProtocolOpenAI, ProtocolResponses:
		switch typ {
		case "video_url", "input_video", "input_image", "image_url":
			m.Kind = "video"
			if typ == "image_url" || typ == "input_image" {
				m.Kind = "image"
			}
			key := m.Kind + "_url"
			u := asString(p[key])
			if b := object(p[key]); b != nil {
				u = asString(b["url"])
				m.NativeOnly = len(b) > 1
			}
			m.reference(u)
			m.NativeOnly = m.NativeOnly || len(p) > 2
		case "input_audio":
			m.Kind = "audio"
			b := object(p["input_audio"])
			if b == nil {
				m.reference(asString(p["audio_url"]))
				m.NativeOnly = len(p) > 2
			} else {
				m.Data = asString(b["data"])
				f := asString(b["format"])
				if f == "mp3" {
					f = "mpeg"
				}
				if f != "" {
					m.MIME = "audio/" + f
				}
				m.NativeOnly = len(b) > 2 || len(p) > 2
			}
		case "file", "input_file":
			m.Kind = "file"
			b := p
			if typ == "file" {
				b = object(p["file"])
			}
			m.Filename = asString(b["filename"])
			d := first(b, "file_data", "file_url")
			if strings.HasPrefix(d, "data:") || strings.Contains(d, "://") || b["file_url"] != nil {
				m.reference(d)
			} else {
				m.Data = d
				m.MIME = fileMIME(m.Filename)
			}
			for k := range b {
				switch k {
				case "type", "filename", "file_data", "file_url":
				default:
					m.NativeOnly = true
				}
			}
		default:
			return m, false
		}
	default:
		return m, false
	}
	return m, true
}

// InlineBytes validates without allocating a second, decoded copy of the upload.
func (m BlockMedia) InlineBytes() (int64, error) {
	bad := errors.New("invalid " + m.Kind + " input format")
	if m.Data == "" || strings.ContainsAny(m.MIME, "\r\n\t ,;") || len(m.MIME) > 120 {
		return 0, bad
	}
	if m.MIME != "" && mediaKind(m.MIME) != m.Kind {
		return 0, bad
	}
	if m.URL {
		u, e := url.Parse(m.Data)
		if e != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
			return 0, bad
		}
		if strings.EqualFold(u.Hostname(), "generativelanguage.googleapis.com") && strings.Contains(u.Path, "/files/") {
			return 0, errors.New("unbound provider file URI")
		}
		return 0, nil
	}
	if !strings.Contains(m.MIME, "/") || strings.HasSuffix(m.MIME, "/") {
		return 0, bad
	}
	n, e := io.Copy(io.Discard, base64.NewDecoder(base64.StdEncoding.Strict(), strings.NewReader(m.Data)))
	if e != nil || n == 0 {
		return 0, bad
	}
	return n, nil
}

func (m BlockMedia) CanEncode(to ProtocolID) bool {
	if m.NativeOnly {
		return false
	}
	switch to {
	case ProtocolGemini:
		if m.URL && m.MIME == "" {
			return false
		}
		return m.Kind != "file" || m.MIME == "application/pdf" || strings.HasPrefix(m.MIME, "text/") || m.MIME == "application/json"
	case ProtocolClaude:
		return m.Kind == "image" || m.MIME == "application/pdf" || (!m.URL && m.MIME == "text/plain" && m.validText())
	case ProtocolOpenAI, ProtocolResponses:
		if m.Kind == "audio" {
			return !m.URL && (m.MIME == "audio/wav" || m.MIME == "audio/mpeg" || m.MIME == "audio/mp3")
		}
		return true
	}
	return false
}
func (m BlockMedia) validText() bool {
	b, e := base64.StdEncoding.DecodeString(m.Data)
	return e == nil && utf8.Valid(b)
}
func (m BlockMedia) uri() string {
	if m.URL {
		return m.Data
	}
	return "data:" + m.MIME + ";base64," + m.Data
}

// WirePart is called only after the encoder's compatibility check.
func (m BlockMedia) WirePart(to ProtocolID) map[string]any {
	if to == ProtocolGemini {
		if m.URL {
			return map[string]any{"fileData": map[string]string{"mimeType": m.MIME, "fileUri": m.Data}}
		}
		return map[string]any{"inlineData": map[string]string{"mimeType": m.MIME, "data": m.Data}}
	}
	if to == ProtocolClaude {
		s := map[string]string{"type": "base64", "media_type": m.MIME, "data": m.Data}
		if m.URL {
			s = map[string]string{"type": "url", "url": m.Data}
		} else if m.MIME == "text/plain" {
			b, _ := base64.StdEncoding.DecodeString(m.Data)
			s["type"] = "text"
			s["data"] = string(b)
		}
		return map[string]any{"type": "document", "source": s}
	}
	switch m.Kind {
	case "audio":
		if to == ProtocolResponses && !m.LegacyAudio {
			return map[string]any{"type": "input_audio", "audio_url": m.uri()}
		}
		f := "wav"
		if m.MIME != "audio/wav" {
			f = "mp3"
		}
		return map[string]any{"type": "input_audio", "input_audio": map[string]string{"data": m.Data, "format": f}}
	case "video":
		if to == ProtocolResponses {
			return map[string]any{"type": "input_video", "video_url": m.uri()}
		}
		return map[string]any{"type": "video_url", "video_url": map[string]string{"url": m.uri()}}
	default:
		file := map[string]any{}
		if m.Filename != "" {
			file["filename"] = m.Filename
		} else if !m.URL {
			ext := ".bin"
			switch m.MIME {
			case "application/pdf":
				ext = ".pdf"
			case "text/plain":
				ext = ".txt"
			}
			file["filename"] = "attachment" + ext
		}
		if to == ProtocolResponses {
			file["type"] = "input_file"
			if m.URL {
				file["file_url"] = m.Data
			} else {
				file["file_data"] = m.uri()
			}
			return file
		}
		file["file_data"] = m.uri()
		return map[string]any{"type": "file", "file": file}
	}
}

func ValidateMediaEncoding(ir *IRRequest, to ProtocolID) error {
	if ir == nil {
		return errors.New("nil IR request")
	}
	for _, msg := range ir.Messages {
		for _, block := range msg.Content {
			if m, ok := block.(BlockMedia); ok && (msg.Role != RoleUser || !m.CanEncode(to)) {
				return errors.New("unsupported " + m.Kind + " input conversion")
			}
		}
	}
	return nil
}
