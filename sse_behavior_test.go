package gravixlayer

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func TestSSEDecoderSpecBehavior(t *testing.T) {
	stream := "\ufeff: comment\nevent: first\ndata: one\ndata: two\r\nid: 42\rretry: 1500\n\n" +
		"event: second\ndata: final\r\n\r\n" +
		"retry: nope\ndata: eof-without-blank"
	decoder := NewSSEDecoder(strings.NewReader(stream))
	first, err := decoder.Next()
	if err != nil {
		t.Fatal(err)
	}
	if first.Event != "first" || first.Data != "one\ntwo" || first.ID != "42" || first.Retry != 1500 {
		t.Fatalf("first=%+v", first)
	}
	second, err := decoder.Next()
	if err != nil {
		t.Fatal(err)
	}
	if second.Event != "second" || second.Data != "final" {
		t.Fatalf("second=%+v", second)
	}
	third, err := decoder.Next()
	if err != nil {
		t.Fatal(err)
	}
	if third.Data != "eof-without-blank" || third.Retry != 0 {
		t.Fatalf("third=%+v", third)
	}
	if _, err := decoder.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("final err=%v", err)
	}
}

func TestSSEDecoderRejectsNilAndUndispatchedComments(t *testing.T) {
	if _, err := (*SSEDecoder)(nil).Next(); err == nil {
		t.Fatal("nil decoder accepted")
	}
	decoder := NewSSEDecoder(strings.NewReader(": only a comment\n\n"))
	if _, err := decoder.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("comment-only err=%v", err)
	}
	if err := decodeSSEJSON(nil, &struct{}{}); err == nil {
		t.Fatal("nil SSE event accepted")
	}
	var value string
	if err := decodeSSEJSON(&SSEEvent{Data: "[DONE]"}, &value); !errors.Is(err, io.EOF) {
		t.Fatalf("done err=%v", err)
	}
	if err := decodeSSEJSON(&SSEEvent{Data: `"ok"`}, &value); err != nil || value != "ok" {
		t.Fatalf("json value=%q err=%v", value, err)
	}
}
