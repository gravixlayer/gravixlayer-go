package gravixlayer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testRuntimeID = "123e4567-e89b-42d3-a456-426614174000"

func testClient(t *testing.T, handler http.HandlerFunc, options ...ClientOption) (*Client, func()) {
	t.Helper()
	server := httptest.NewServer(handler)
	base := append([]ClientOption{WithAPIKey("test-key"), WithBaseURL(server.URL), WithRequestZeroRetry()}, options...)
	client, err := NewClient(base...)
	if err != nil {
		server.Close()
		t.Fatalf("NewClient: %v", err)
	}
	return client, server.Close
}

// WithRequestZeroRetry is test-local configuration expressed through public
// options, keeping retry tests fast without changing production defaults.
func WithRequestZeroRetry() ClientOption { return WithMaxRetries(0) }

func decodeBody(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	data, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if len(data) == 0 {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("body json: %v\n%s", err, data)
	}
	return out
}

func writeJSON(t *testing.T, w http.ResponseWriter, status int, value any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if value != nil {
		if err := json.NewEncoder(w).Encode(value); err != nil {
			t.Fatalf("encode response: %v", err)
		}
	}
}

func TestClientConfigurationAndEndpointSecurity(t *testing.T) {
	t.Run("missing api key", func(t *testing.T) {
		t.Setenv("GRAVIXLAYER_API_KEY", "")
		if _, err := NewClient(WithAPIKey(""), WithBaseURL("http://127.0.0.1:1")); !IsKind(err, ErrorKindInvalidArgument) {
			t.Fatalf("expected invalid argument, got %v", err)
		}
	})
	t.Run("plaintext non-loopback rejected", func(t *testing.T) {
		_, err := NewClient(WithAPIKey("k"), WithBaseURL("http://example.com"))
		if !IsKind(err, ErrorKindInvalidArgument) {
			t.Fatalf("expected invalid argument, got %v", err)
		}
	})
	t.Run("invalid base url", func(t *testing.T) {
		if _, err := NewClient(WithAPIKey("k"), WithBaseURL("notaurl")); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("default headers and close", func(t *testing.T) {
		seen := make(chan http.Header, 1)
		client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			seen <- r.Header.Clone()
			writeJSON(t, w, 200, map[string]any{"runtimes": []any{}, "total": 0})
		}, WithHeader("X-Test", "yes"))
		defer closeServer()
		if err := client.Connect(context.Background()); err != nil {
			t.Fatalf("Connect: %v", err)
		}
		h := <-seen
		if h.Get("X-Test") != "yes" || h.Get("X-Api-Key") != "test-key" || h.Get("Authorization") != "Bearer test-key" || !strings.HasPrefix(h.Get("User-Agent"), "gravixlayer-go/") {
			t.Fatalf("headers = %#v", h)
		}
		if err := client.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	})
	t.Run("foreign absolute endpoint omits api credentials", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { writeJSON(t, w, 200, map[string]any{"ok": true}) }))
		defer server.Close()
		foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-API-Key") != "" || r.Header.Get("Authorization") != "" {
				t.Errorf("api credentials leaked to foreign origin")
			}
			writeJSON(t, w, 200, map[string]any{"ok": true})
		}))
		defer foreign.Close()
		client, err := NewClient(WithAPIKey("secret"), WithBaseURL(server.URL), WithMaxRetries(0))
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		if err := client.do(context.Background(), http.MethodPost, "", foreign.URL+"/invoke", jsonBody{map[string]any{"x": 1}}, &out); err != nil {
			t.Fatal(err)
		}
	})
}

func TestRetrySemantics(t *testing.T) {
	tests := []struct {
		name         string
		method       string
		status       int
		wantAttempts int32
	}{
		{"get server error retried", http.MethodGet, 503, 2},
		{"post server error not retried", http.MethodPost, 503, 1},
		{"post rate limit retried", http.MethodPost, 429, 2},
		{"bad request not retried", http.MethodGet, 400, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var attempts int32
			client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				n := atomic.AddInt32(&attempts, 1)
				if n == 1 && tt.status != 400 {
					w.Header().Set("Retry-After", "0")
					writeJSON(t, w, tt.status, map[string]any{"message": "try again"})
					return
				}
				if tt.status == 400 {
					writeJSON(t, w, 400, map[string]any{"message": "bad"})
					return
				}
				writeJSON(t, w, 200, map[string]any{"ok": true})
			}, WithMaxRetries(1))
			defer closeServer()
			var out map[string]any
			err := client.do(context.Background(), tt.method, "v1/agents", "runtime", jsonBody{map[string]any{}}, &out)
			if tt.status == 400 {
				if !IsKind(err, ErrorKindBadRequest) {
					t.Fatalf("expected bad request, got %v", err)
				}
			} else if tt.method == http.MethodPost && tt.status == 503 {
				if !IsKind(err, ErrorKindServer) {
					t.Fatalf("expected server error, got %v", err)
				}
			} else if err != nil {
				t.Fatalf("request: %v", err)
			}
			if got := atomic.LoadInt32(&attempts); got != tt.wantAttempts {
				t.Fatalf("attempts=%d want %d", got, tt.wantAttempts)
			}
		})
	}
}

func TestErrorTaxonomy(t *testing.T) {
	tests := []struct {
		status  int
		kind    ErrorKind
		message string
	}{
		{401, ErrorKindAuthentication, "Authentication failed."},
		{429, ErrorKindRateLimit, "slow"},
		{500, ErrorKindServer, "server"},
		{422, ErrorKindBadRequest, "invalid"},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprint(tt.status), func(t *testing.T) {
			client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Request-ID", "req-1")
				if tt.status == 429 {
					w.Header().Set("Retry-After", "2")
				}
				writeJSON(t, w, tt.status, map[string]any{"message": tt.message, "code": "x"})
			})
			defer closeServer()
			err := client.do(context.Background(), http.MethodGet, "v1/agents", "runtime", nil, nil)
			if !IsKind(err, tt.kind) {
				t.Fatalf("kind: %v", err)
			}
			var apiErr *Error
			if !errors.As(err, &apiErr) {
				t.Fatal("not SDK error")
			}
			if apiErr.Status != tt.status || apiErr.RequestID != "req-1" || apiErr.Code != "x" {
				t.Fatalf("error=%+v", apiErr)
			}
			if apiErr.Message != tt.message {
				t.Fatalf("message %q want %q", apiErr.Message, tt.message)
			}
			if tt.status == 429 {
				seconds, ok := apiErr.RetryAfterSeconds()
				if !ok || seconds != 2 {
					t.Fatalf("retry-after %v %v", seconds, ok)
				}
			}
		})
	}
}

func TestTimeoutAndCancellation(t *testing.T) {
	t.Run("timeout", func(t *testing.T) {
		client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
		defer closeServer()
		err := client.do(context.Background(), http.MethodGet, "v1/agents", "runtime", nil, nil, WithRequestTimeout(10*time.Millisecond))
		if !IsKind(err, ErrorKindTimeout) {
			t.Fatalf("expected timeout, got %T %v", err, err)
		}
	})
	t.Run("cancel", func(t *testing.T) {
		client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
		defer closeServer()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := client.do(ctx, http.MethodGet, "v1/agents", "runtime", nil, nil)
		if !IsKind(err, ErrorKindAbort) {
			t.Fatalf("expected abort, got %T %v", err, err)
		}
	})
}

func TestSSEDecoderSpec(t *testing.T) {
	input := "\ufeff: comment\nevent: one\ndata: first\ndata: second\nid: 7\r\nretry: 25\r\r\ndata:done\n\n"
	d := NewSSEDecoder(strings.NewReader(input))
	e, err := d.Next()
	if err != nil {
		t.Fatal(err)
	}
	if e.Event != "one" || e.Data != "first\nsecond" || e.ID != "7" || e.Retry != 25 {
		t.Fatalf("event=%+v", e)
	}
	e, err = d.Next()
	if err != nil {
		t.Fatal(err)
	}
	if e.Data != "done" {
		t.Fatalf("data=%q", e.Data)
	}
	if _, err = d.Next(); err != io.EOF {
		t.Fatalf("end err=%v", err)
	}
}

func TestValidation(t *testing.T) {
	if err := validateRuntimeID("not-a-uuid"); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("uuid validation: %v", err)
	}
	if err := validateRuntimeID(testRuntimeID); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"", "../x", "a\x00b"} {
		if err := validateRemotePath(p); err == nil {
			t.Fatalf("path %q accepted", p)
		}
	}
	if err := validateRemotePath("/workspace/../workspace/file"); err != nil {
		t.Fatal(err)
	}
	if err := validatePort(0); err == nil {
		t.Fatal("port 0 accepted")
	}
	if err := validatePort(65535); err != nil {
		t.Fatal(err)
	}
}

func TestEndpointCollectionRootNoTrailingSlash(t *testing.T) {
	client, err := NewClient(WithAPIKey("test-key"), WithBaseURL("https://api.example.com"))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	tests := []struct {
		service, path, want string
	}{
		{"v1/network-policies", "", "https://api.example.com/v1/network-policies"},
		{"v1/network-policies", "abc/rules", "https://api.example.com/v1/network-policies/abc/rules"},
		{"v1/buckets", "", "https://api.example.com/v1/buckets"},
		{"v1/network-policies", "?limit=5", "https://api.example.com/v1/network-policies?limit=5"},
		{"v1/runtimes", "id-1/files/read", "https://api.example.com/v1/runtimes/id-1/files/read"},
	}
	for _, tc := range tests {
		got, err := client.endpoint(tc.service, tc.path)
		if err != nil {
			t.Fatalf("endpoint(%q, %q): %v", tc.service, tc.path, err)
		}
		if got != tc.want {
			t.Errorf("endpoint(%q, %q) = %q, want %q", tc.service, tc.path, got, tc.want)
		}
	}
}

func TestRuntimeMetricsFractionalDecode(t *testing.T) {
	var m RuntimeMetrics
	data := []byte(`{"timestamp":"2024-01-01T00:00:00Z","cpu_usage":12.5,"memory_usage":1991.87109375,"memory_total":2048.5,"disk_read":1024,"disk_write":0,"network_rx":100,"network_tx":200}`)
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("fractional metrics must decode: %v", err)
	}
	if m.MemoryUsage != 1991.87109375 {
		t.Errorf("memory_usage = %v", m.MemoryUsage)
	}
	if m.MemoryTotal != 2048.5 {
		t.Errorf("memory_total = %v", m.MemoryTotal)
	}
}

func TestRegionDrivesTheEndpoint(t *testing.T) {
	// A supplied region derives the endpoint — transport and placement
	// agree by construction. The env vars are scrubbed so only the option
	// speaks.
	t.Setenv("GRAVIXLAYER_BASE_URL", "")
	t.Setenv("GRAVIXLAYER_REGION", "")
	client, err := NewClient(WithAPIKey("k"), WithRegion("eu-west-1"))
	if err != nil {
		t.Fatalf("regional client: %v", err)
	}
	if got := client.baseURL.String(); got != "https://api.eu-west-1.gravixlayer.ai" {
		t.Fatalf("derived endpoint = %q", got)
	}

	// An explicit base URL wins over derivation.
	client, err = NewClient(WithAPIKey("k"), WithRegion("eu-west-1"), WithBaseURL("https://api.example.test"))
	if err != nil {
		t.Fatalf("explicit client: %v", err)
	}
	if got := client.baseURL.String(); got != "https://api.example.test" {
		t.Fatalf("explicit endpoint = %q", got)
	}
	if client.region != "eu-west-1" {
		t.Fatalf("region dropped: %q", client.region)
	}

	// Regionless clients keep the well-known endpoint and carry no region.
	client, err = NewClient(WithAPIKey("k"))
	if err != nil {
		t.Fatalf("regionless client: %v", err)
	}
	if got := client.baseURL.String(); got != "https://api.gravixlayer.ai" {
		t.Fatalf("well-known endpoint = %q", got)
	}
	if client.region != "" {
		t.Fatalf("region defaulted client-side: %q", client.region)
	}

	// The shape guard fires only on the derivation path — the name
	// interpolates into the endpoint authority.
	if _, err = NewClient(WithAPIKey("k"), WithRegion("evil.com/x")); err == nil {
		t.Fatal("hostile region accepted on the derivation path")
	}
	// …but an explicit endpoint bypasses derivation entirely.
	if _, err = NewClient(WithAPIKey("k"), WithRegion("custom_Region"), WithBaseURL("https://api.example.test")); err != nil {
		t.Fatalf("operator-defined region rejected behind an explicit endpoint: %v", err)
	}

	// The environment supplies region identically.
	t.Setenv("GRAVIXLAYER_REGION", "ap-south-1")
	client, err = NewClient(WithAPIKey("k"))
	if err != nil {
		t.Fatalf("env regional client: %v", err)
	}
	if got := client.baseURL.String(); got != "https://api.ap-south-1.gravixlayer.ai" {
		t.Fatalf("env-derived endpoint = %q", got)
	}
}

func TestWrongRegionErrorSurface(t *testing.T) {
	body := []byte(`{"code":"region_mismatch","message":"object belongs to another region","region":"eu-west-1","api_base":"https://api.eu-west-1.gravixlayer.ai"}`)
	err := errorFromResponse(421, body, nil)
	if err.Status != 421 || err.Code != "region_mismatch" {
		t.Fatalf("status/code = %d/%q", err.Status, err.Code)
	}
	if err.Region() != "eu-west-1" {
		t.Fatalf("region = %q", err.Region())
	}
	if err.APIBase() != "https://api.eu-west-1.gravixlayer.ai" {
		t.Fatalf("api_base = %q", err.APIBase())
	}
	plain := errorFromResponse(404, []byte(`{"message":"not found"}`), nil)
	if plain.Region() != "" || plain.APIBase() != "" {
		t.Fatal("fields leaked onto a plain error")
	}
}
