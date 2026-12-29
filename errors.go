package gravixlayer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ErrorKind identifies the class of an SDK failure.
type ErrorKind string

const (
	ErrorKindAPI             ErrorKind = "api"
	ErrorKindAuthentication  ErrorKind = "authentication"
	ErrorKindRateLimit       ErrorKind = "rate_limit"
	ErrorKindServer          ErrorKind = "server"
	ErrorKindBadRequest      ErrorKind = "bad_request"
	ErrorKindConnection      ErrorKind = "connection"
	ErrorKindTimeout         ErrorKind = "timeout"
	ErrorKindAbort           ErrorKind = "abort"
	ErrorKindInvalidArgument ErrorKind = "invalid_argument"
)

// Error is the single error type returned by the SDK. It carries the HTTP
// status, lower-cased response headers, decoded or raw response body, the API
// error code, and the server request identifier when those are available.
type Error struct {
	Kind      ErrorKind
	Message   string
	Status    int
	Headers   map[string]string
	Body      any
	Code      string
	RequestID string
	Cause     error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

func (e *Error) Unwrap() error { return e.Cause }

// Region is the owning region when the server names one — the `region`
// field of the error envelope, present on wrong-region rejections so the
// caller sees exactly which region to configure. Empty otherwise.
func (e *Error) Region() string { return envelopeField(e, "region") }

// APIBase is the endpoint that serves the object — the `api_base` field of
// the error envelope on wrong-region rejections. Empty otherwise.
func (e *Error) APIBase() string { return envelopeField(e, "api_base") }

func envelopeField(e *Error, key string) string {
	if e == nil {
		return ""
	}
	obj, ok := e.Body.(map[string]any)
	if !ok {
		return ""
	}
	if s, ok := obj[key].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

// IsKind reports whether err is an SDK error of kind.
func IsKind(err error, kind ErrorKind) bool {
	var apiErr *Error
	return errors.As(err, &apiErr) && apiErr.Kind == kind
}

func invalidf(format string, args ...any) *Error {
	return &Error{Kind: ErrorKindInvalidArgument, Message: fmt.Sprintf(format, args...)}
}

func connectionError(err error) *Error {
	if err == nil {
		return &Error{Kind: ErrorKindConnection, Message: "connection failed"}
	}
	var existing *Error
	if errors.As(err, &existing) {
		return existing
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Kind: ErrorKindTimeout, Message: "request timed out", Cause: err}
	}
	if errors.Is(err, context.Canceled) {
		return abortError(err)
	}
	msg := err.Error()
	if msg == "" {
		msg = "connection failed"
	}
	return &Error{Kind: ErrorKindConnection, Message: msg, Cause: err}
}

func timeoutError(err error, timeout time.Duration) *Error {
	return &Error{Kind: ErrorKindTimeout, Message: fmt.Sprintf("request timed out after %s", timeout), Cause: err}
}

func abortError(err error) *Error {
	return &Error{Kind: ErrorKindAbort, Message: "request aborted", Cause: err}
}

var messageKeys = []string{"message", "error", "detail", "msg"}

func errorMessage(text string, parsed any) string {
	if obj, ok := parsed.(map[string]any); ok {
		for _, key := range messageKeys {
			if s := stringField(obj[key]); s != "" {
				return s
			}
		}
	}
	if trimmed := strings.TrimSpace(text); trimmed != "" {
		return trimmed
	}
	return "Request failed."
}

func stringField(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case map[string]any:
		if s, ok := x["message"].(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func errorCode(parsed any) string {
	obj, ok := parsed.(map[string]any)
	if !ok {
		return ""
	}
	if s, ok := obj["code"].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func errorFromResponse(status int, body []byte, header http.Header) *Error {
	text := string(body)
	var parsed any
	if len(strings.TrimSpace(text)) != 0 {
		_ = json.Unmarshal(body, &parsed)
	}
	headers := make(map[string]string, len(header))
	for k, values := range header {
		if len(values) > 0 {
			headers[strings.ToLower(k)] = values[0]
		}
	}
	var payload any
	if parsed != nil {
		payload = parsed
	} else if text != "" {
		payload = text
	}
	message := errorMessage(text, parsed)
	if message == "Request failed." {
		message = fmt.Sprintf("Request failed (HTTP %d).", status)
	}
	e := &Error{
		Message: message,
		Status:  status,
		Headers: headers,
		Body:    payload,
		Code:    errorCode(parsed),
	}
	e.RequestID = firstNonEmpty(headers["x-request-id"], headers["x-correlation-id"])
	switch {
	case status == http.StatusUnauthorized:
		e.Kind = ErrorKindAuthentication
		e.Message = "Authentication failed."
	case status == http.StatusTooManyRequests:
		e.Kind = ErrorKindRateLimit
	case status >= 500:
		e.Kind = ErrorKindServer
	case status >= 400:
		e.Kind = ErrorKindBadRequest
	default:
		e.Kind = ErrorKindAPI
	}
	return e
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// RetryAfterSeconds returns the server's Retry-After guidance in seconds.
func (e *Error) RetryAfterSeconds() (float64, bool) {
	if e == nil || e.Headers == nil {
		return 0, false
	}
	raw := e.Headers["retry-after"]
	if raw == "" {
		return 0, false
	}
	if seconds, err := strconv.ParseFloat(raw, 64); err == nil && seconds >= 0 {
		return seconds, true
	}
	if when, err := http.ParseTime(raw); err == nil {
		return max(0, time.Until(when).Seconds()), true
	}
	return 0, false
}
