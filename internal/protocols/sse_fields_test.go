package protocols

import (
	"bufio"
	"errors"
	"strings"
	"testing"
	"testing/iotest"
)

func TestSSEEmptyDataFields(t *testing.T) {
	// Inspect before JSON compaction: empty fields contribute LFs too.
	const wire = "data:\r\ndata:  a\r\n: ping\r\ndata\r\ndata: \r\ndata:b\r\ndata:\r\n\r\n"
	s := NewSSEScanner(iotest.OneByteReader(strings.NewReader(wire)), ProtocolOpenAI, 128)
	s.line = s.readLine()
	start, ok := SSEDataPayloadStart(s.line)
	if !ok {
		t.Fatal("missed initial empty field")
	}
	data, _, multi := s.collectData(start, true)
	if s.Err() != nil || !multi || string(data) != "\n a\n\n\nb\n" {
		t.Fatalf("payload=%q multiline=%v err=%v", data, multi, s.Err())
	}
}

func TestSSEMultilineLimit(t *testing.T) {
	const event = "data:\ndata:{\nid: 3\ndata: \ndata:}\n"
	for _, end := range []string{"\n", "\r\n"} {
		for _, limit := range []int{len(event) - 1, len(event)} {
			wire := strings.ReplaceAll(event+"\n", "\n", end)
			s := NewSSEScanner(iotest.OneByteReader(strings.NewReader(wire)), ProtocolOpenAI, limit)
			var got strings.Builder
			for s.ScanJSON() {
				got.Write(s.Bytes())
			}
			if limit == len(event) && got.String() != "data:{}\nid: 3\n\n" || limit < len(event) && got.Len() != 0 {
				t.Errorf("limit=%d line ending=%q got=%q", limit, end, got.String())
			}
			if limit < len(event) && !errors.Is(s.Err(), bufio.ErrTooLong) || limit == len(event) && s.Err() != nil {
				t.Errorf("limit=%d line ending=%q err=%v", limit, end, s.Err())
			}
		}
	}
}
