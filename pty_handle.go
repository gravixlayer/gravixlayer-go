package gravixlayer

import (
	"bytes"
	"context"
	"io"
	"sync"
	"time"
)

const ptyBufferLimitBytes = 1_048_576
const ptyPollInterval = 500 * time.Millisecond

// PtyHandleCallbacks receives output observed by an attached PtyHandle.
type PtyHandleCallbacks struct {
	OnData  func([]byte)
	OnExit  func(exitCode int, status string)
	OnError func(message string)
}

// PtyHandle is a connected view of one terminal session. It keeps a bounded
// output buffer, tracks exit state, and can wait without requiring callers to
// drive the raw SSE stream themselves.
type PtyHandle struct {
	pty       *RuntimePTYService
	RuntimeID string
	SessionID string

	mu         sync.Mutex
	buffer     [][]byte
	buffered   int
	connected  bool
	stream     *PtyStream
	exitCode   *int
	exitStatus string
	streamErr  string
	wake       chan struct{}
}

// Handle returns a stateful handle for one PTY session.
func (s *RuntimePTYService) Handle(runtimeID, sessionID string) (*PtyHandle, error) {
	if err := validateRuntimeID(runtimeID); err != nil {
		return nil, err
	}
	if err := validateNonEmpty(sessionID, "session_id"); err != nil {
		return nil, err
	}
	return &PtyHandle{pty: s, RuntimeID: runtimeID, SessionID: sessionID, wake: make(chan struct{})}, nil
}

func (h *PtyHandle) IsConnected() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.connected
}

func (h *PtyHandle) ExitCode() (int, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.exitCode == nil {
		return 0, false
	}
	return *h.exitCode, true
}

func (h *PtyHandle) Error() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.streamErr
}

// Output returns a copy of the retained terminal output.
func (h *PtyHandle) Output() []byte {
	h.mu.Lock()
	defer h.mu.Unlock()
	return bytes.Join(h.buffer, nil)
}

// Text returns the retained terminal output interpreted as UTF-8 bytes.
func (h *PtyHandle) Text() string { return string(h.Output()) }

// Connect attaches to the output stream and returns immediately. The stream
// is consumed in the background; callbacks run on that consumer goroutine.
func (h *PtyHandle) Connect(ctx context.Context, callbacks PtyHandleCallbacks, options ...CallOption) error {
	h.mu.Lock()
	if h.connected {
		h.mu.Unlock()
		return nil
	}
	h.connected = true
	h.wake = make(chan struct{})
	h.mu.Unlock()

	stream, err := h.pty.Stream(ctx, h.RuntimeID, h.SessionID, options...)
	if err != nil {
		h.mu.Lock()
		h.connected = false
		h.mu.Unlock()
		return err
	}
	h.mu.Lock()
	h.stream = stream
	h.mu.Unlock()

	go func() {
		for {
			event, err := stream.Recv()
			if err != nil {
				var message string
				h.mu.Lock()
				current := h.stream == stream
				if current {
					if err != io.EOF {
						h.streamErr = err.Error()
						message = h.streamErr
					}
					h.connected = false
					h.stream = nil
					h.notifyLocked()
				}
				h.mu.Unlock()
				if current && message != "" && callbacks.OnError != nil {
					callbacks.OnError(message)
				}
				_ = stream.Close()
				return
			}
			switch event.Type {
			case "data":
				h.append(event.Data)
				if callbacks.OnData != nil {
					callbacks.OnData(append([]byte(nil), event.Data...))
				}
			case "exit":
				code := event.ExitCode
				h.mu.Lock()
				h.exitCode = &code
				h.exitStatus = event.Status
				h.notifyLocked()
				h.mu.Unlock()
				if callbacks.OnExit != nil {
					callbacks.OnExit(event.ExitCode, event.Status)
				}
			case "error":
				h.mu.Lock()
				h.streamErr = event.Message
				h.notifyLocked()
				h.mu.Unlock()
				if callbacks.OnError != nil {
					callbacks.OnError(event.Message)
				}
			}
		}
	}()
	return nil
}

func (h *PtyHandle) notifyLocked() {
	close(h.wake)
	h.wake = make(chan struct{})
}

func (h *PtyHandle) append(chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	// Keep the newest bytes when one frame is larger than the whole retention
	// budget; otherwise a single frame could defeat the documented bound.
	if len(chunk) > ptyBufferLimitBytes {
		chunk = chunk[len(chunk)-ptyBufferLimitBytes:]
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.buffer = append(h.buffer, append([]byte(nil), chunk...))
	h.buffered += len(chunk)
	for h.buffered > ptyBufferLimitBytes {
		h.buffered -= len(h.buffer[0])
		h.buffer = h.buffer[1:]
	}
}

// Disconnect detaches from the output stream. The terminal keeps running.
func (h *PtyHandle) Disconnect() {
	h.mu.Lock()
	stream := h.stream
	h.stream = nil
	h.connected = false
	h.notifyLocked()
	h.mu.Unlock()
	if stream != nil {
		_ = stream.Close()
	}
}

func (h *PtyHandle) SendInput(ctx context.Context, data []byte, options ...CallOption) (*PtyInputResponse, error) {
	return h.pty.SendInput(ctx, h.RuntimeID, h.SessionID, data, options...)
}
func (h *PtyHandle) SendText(ctx context.Context, data string, options ...CallOption) (*PtyInputResponse, error) {
	return h.pty.SendText(ctx, h.RuntimeID, h.SessionID, data, options...)
}
func (h *PtyHandle) Resize(ctx context.Context, cols, rows int, options ...CallOption) (bool, error) {
	return h.pty.Resize(ctx, h.RuntimeID, h.SessionID, cols, rows, options...)
}
func (h *PtyHandle) Signal(ctx context.Context, signal string, options ...CallOption) (bool, error) {
	return h.pty.Signal(ctx, h.RuntimeID, h.SessionID, signal, options...)
}
func (h *PtyHandle) Refresh(ctx context.Context, options ...CallOption) (*PtySession, error) {
	return h.pty.Get(ctx, h.RuntimeID, h.SessionID, options...)
}
func (h *PtyHandle) Kill(ctx context.Context, options ...CallOption) (bool, error) {
	ok, err := h.pty.Kill(ctx, h.RuntimeID, h.SessionID, options...)
	if err == nil {
		h.Disconnect()
	}
	return ok, err
}

// WaitForExit waits for the shell to exit. An attached handle reacts to the
// exit frame without polling; a detached handle polls the control plane at the
// reference SDK's interval.
func (h *PtyHandle) WaitForExit(ctx context.Context, timeout time.Duration, options ...CallOption) (*PtySession, error) {
	if ctx == nil {
		return nil, invalidf("context must not be nil")
	}
	var deadline <-chan time.Time
	if timeout > 0 {
		deadline = time.After(timeout)
	}
	for {
		h.mu.Lock()
		exitCode := h.exitCode
		connected := h.connected
		wake := h.wake
		h.mu.Unlock()
		if exitCode != nil {
			session, err := h.Refresh(ctx, options...)
			if session != nil {
				session.Status = "exited"
				session.ExitCode = *exitCode
			}
			return session, err
		}
		if !connected {
			session, err := h.Refresh(ctx, options...)
			if err != nil {
				return nil, err
			}
			if session.Status != "running" {
				return session, nil
			}
		}
		timer := time.NewTimer(ptyPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, connectionError(ctx.Err())
		case <-deadline:
			timer.Stop()
			return nil, timeoutError(nil, timeout)
		case <-wake:
			timer.Stop()
		case <-timer.C:
		}
	}
}
