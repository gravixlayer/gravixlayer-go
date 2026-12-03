package gravixlayer

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// SSEEvent is one Server-Sent Events block.
type SSEEvent struct {
	Event string
	Data  string
	ID    string
	Retry int64
}

// SSEDecoder implements the WHATWG SSE event-stream parsing rules needed by
// the API: LF/CR/CRLF termination, comments, BOM stripping, optional space
// after the field colon, multi-line data, and event/id/retry fields.
type SSEDecoder struct {
	reader    *bufio.Reader
	line      strings.Builder
	eof       bool
	firstLine bool
}

func NewSSEDecoder(r io.Reader) *SSEDecoder {
	return &SSEDecoder{reader: bufio.NewReaderSize(r, 64*1024), firstLine: true}
}

// Next returns the next complete event. It returns io.EOF when the stream is
// exhausted. Events with no data are not dispatched, matching the SSE spec.
func (d *SSEDecoder) Next() (*SSEEvent, error) {
	if d == nil || d.reader == nil {
		return nil, errors.New("nil SSE decoder")
	}
	var event SSEEvent
	var data bytes.Buffer
	haveData := false
	dispatch := func() *SSEEvent {
		event.Data = strings.TrimSuffix(data.String(), "\n")
		return &event
	}
	for {
		line, eof, err := d.readLine()
		if err != nil {
			return nil, err
		}
		if d.firstLine {
			line = strings.TrimPrefix(line, "\ufeff")
			d.firstLine = false
		}
		if eof {
			d.eof = true
			if line == "" {
				if !haveData {
					return nil, io.EOF
				}
				return dispatch(), nil
			}
		} else if line == "" {
			if haveData {
				return dispatch(), nil
			}
			continue
		}
		if line != "" && !strings.HasPrefix(line, ":") {
			field, value, ok := strings.Cut(line, ":")
			if !ok {
				value = ""
			} else {
				value = strings.TrimPrefix(value, " ")
			}
			switch field {
			case "data":
				data.WriteString(value)
				data.WriteByte('\n')
				haveData = true
			case "event":
				event.Event = value
			case "id":
				event.ID = value
			case "retry":
				var n int64
				for _, r := range value {
					if r < '0' || r > '9' {
						n = -1
						break
					}
					n = n*10 + int64(r-'0')
				}
				if n >= 0 {
					event.Retry = n
				}
			}
		}
		if eof {
			if !haveData {
				return nil, io.EOF
			}
			return dispatch(), nil
		}
	}
}

func (d *SSEDecoder) readLine() (string, bool, error) {
	if d.eof {
		return "", true, nil
	}
	d.line.Reset()
	for {
		b, err := d.reader.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				if d.line.Len() == 0 {
					return "", true, nil
				}
				return d.line.String(), true, nil
			}
			return "", false, err
		}
		switch b {
		case '\n':
			return d.line.String(), false, nil
		case '\r':
			if next, err := d.reader.Peek(1); err == nil && len(next) == 1 && next[0] == '\n' {
				_, _ = d.reader.ReadByte()
			}
			return d.line.String(), false, nil
		default:
			d.line.WriteByte(b)
		}
	}
}

func decodeSSEJSON(event *SSEEvent, out any) error {
	if event == nil {
		return errors.New("nil SSE event")
	}
	if event.Data == "[DONE]" {
		return io.EOF
	}
	return json.Unmarshal([]byte(event.Data), out)
}
