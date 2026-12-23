package main

import (
	"bytes"
	"strings"
	"testing"
)

type chunkRecorder struct {
	chunks [][]byte
}

func (r *chunkRecorder) Write(p []byte) (int, error) {
	cp := append([]byte(nil), p...)
	r.chunks = append(r.chunks, cp)
	return len(p), nil
}

func TestWriteCSISafeNeverSplitsEscapeOrUTF8(t *testing.T) {
	unit := "\x1b[38;2;246;170;34;48;2;25;22;29m▀"
	payload := []byte(strings.Repeat(unit, 300))

	var rec chunkRecorder
	n, err := writeCSISafe(&rec, payload, 256)
	if err != nil {
		t.Fatalf("writeCSISafe: %v", err)
	}
	if n != len(payload) {
		t.Fatalf("written = %d, want %d", n, len(payload))
	}
	if len(rec.chunks) < 2 {
		t.Fatalf("expected multiple chunks, got %d", len(rec.chunks))
	}

	var joined bytes.Buffer
	for i, ch := range rec.chunks {
		if len(ch) > 256 {
			t.Errorf("chunk %d exceeded maxChunk: %d", i, len(ch))
		}
		// No chunk may start with a UTF-8 continuation byte or stray CSI tail.
		if (ch[0] & 0xC0) == 0x80 {
			t.Errorf("chunk %d starts mid-UTF-8 rune: %q", i, ch[:min(16, len(ch))])
		}
		// If chunk ends with an ESC sequence, it must be complete.
		if idx := bytes.LastIndexByte(ch, 0x1b); idx >= 0 && !ansiSeqComplete(ch[idx:]) {
			t.Errorf("chunk %d ends mid-ANSI escape: %q", i, ch[idx:])
		}
		joined.Write(ch)
	}
	if !bytes.Equal(joined.Bytes(), payload) {
		t.Fatal("reassembled payload does not match input")
	}
}
