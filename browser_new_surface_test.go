package gravixlayer

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// captureBody records the JSON body of the first POST it sees, then answers
// with the given payload.
func captureBody(t *testing.T, reply map[string]any) (*httptest.Server, *map[string]any) {
	t.Helper()
	got := map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			b, _ := io.ReadAll(r.Body)
			if len(b) > 0 {
				var decoded map[string]any
				if json.Unmarshal(b, &decoded) == nil {
					for k, v := range decoded {
						got[k] = v
					}
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(reply)
	}))
	return srv, &got
}

func TestBrowserNewSurfaceWireShape(t *testing.T) {
	ctx := context.Background()

	t.Run("wait control carries mode and timeout", func(t *testing.T) {
		srv, body := captureBody(t, map[string]any{"mode": "agent"})
		defer srv.Close()
		c, err := NewClient(WithBaseURL(srv.URL), WithAPIKey("k"), WithRequestZeroRetry())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Runtime.Browser.WaitControl(ctx, testRuntimeID, "b", "agent", 30000); err != nil {
			t.Fatal(err)
		}
		if (*body)["mode"] != "agent" || (*body)["timeout_ms"] != float64(30000) {
			t.Fatalf("body=%v", *body)
		}
	})

	t.Run("captcha solve carries the token", func(t *testing.T) {
		srv, body := captureBody(t, map[string]any{"injected": true, "callback_fired": true, "provider": "turnstile"})
		defer srv.Close()
		c, err := NewClient(WithBaseURL(srv.URL), WithAPIKey("k"), WithRequestZeroRetry())
		if err != nil {
			t.Fatal(err)
		}
		out, err := c.Runtime.Browser.CaptchaSolve(ctx, testRuntimeID, "b", "tok123", "t1")
		if err != nil {
			t.Fatal(err)
		}
		if out["provider"] != "turnstile" || (*body)["token"] != "tok123" || (*body)["target_id"] != "t1" {
			t.Fatalf("out=%v body=%v", out, *body)
		}
	})

	t.Run("action status parses async state", func(t *testing.T) {
		srv, body := captureBody(t, map[string]any{"ok": true, "state": "done", "command_id": "k1", "settled": true})
		defer srv.Close()
		c, err := NewClient(WithBaseURL(srv.URL), WithAPIKey("k"), WithRequestZeroRetry())
		if err != nil {
			t.Fatal(err)
		}
		out, err := c.Runtime.Browser.ActionStatus(ctx, testRuntimeID, "b", "k1", 5000)
		if err != nil {
			t.Fatal(err)
		}
		if out.State != "done" || out.CommandID != "k1" {
			t.Fatalf("out=%+v", out)
		}
		if (*body)["command_id"] != "k1" || (*body)["wait_ms"] != float64(5000) {
			t.Fatalf("body=%v", *body)
		}
	})

	t.Run("bidi endpoint lifecycle", func(t *testing.T) {
		srv, body := captureBody(t, map[string]any{"port": 9333, "path": "/bidi", "token": "bt"})
		defer srv.Close()
		c, err := NewClient(WithBaseURL(srv.URL), WithAPIKey("k"), WithRequestZeroRetry())
		if err != nil {
			t.Fatal(err)
		}
		out, err := c.Runtime.Browser.BiDiEndpoint(ctx, testRuntimeID, "b", 9333, "")
		if err != nil {
			t.Fatal(err)
		}
		if out["token"] != "bt" || (*body)["port"] != float64(9333) {
			t.Fatalf("out=%v body=%v", out, *body)
		}
		if _, present := (*body)["token"]; present {
			t.Fatalf("empty token must not serialize: %v", *body)
		}
		if err := c.Runtime.Browser.BiDiEndpointStop(ctx, testRuntimeID, "b"); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("actions thread idempotency and async wait", func(t *testing.T) {
		srv, body := captureBody(t, map[string]any{"ok": true, "state": "running", "command_id": "k9"})
		defer srv.Close()
		c, err := NewClient(WithBaseURL(srv.URL), WithAPIKey("k"), WithRequestZeroRetry())
		if err != nil {
			t.Fatal(err)
		}
		wait := false
		_, err = c.Runtime.Browser.Click(ctx, testRuntimeID, "b", BrowserRef("e1"), BrowserActionOptions{IdempotencyKey: "k9", Wait: &wait})
		if err != nil {
			t.Fatal(err)
		}
		if (*body)["idempotency_key"] != "k9" || (*body)["wait"] != false {
			t.Fatalf("body=%v", *body)
		}
	})

	t.Run("default actions omit execution flags", func(t *testing.T) {
		srv, body := captureBody(t, map[string]any{"ok": true})
		defer srv.Close()
		c, err := NewClient(WithBaseURL(srv.URL), WithAPIKey("k"), WithRequestZeroRetry())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Runtime.Browser.Click(ctx, testRuntimeID, "b", BrowserRef("e1"), BrowserActionOptions{}); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{"idempotency_key", "wait", "totp_seed"} {
			if _, present := (*body)[k]; present {
				t.Fatalf("%s must stay absent by default: %v", k, *body)
			}
		}
	})

	t.Run("fill passes totp seed", func(t *testing.T) {
		srv, body := captureBody(t, map[string]any{"ok": true})
		defer srv.Close()
		c, err := NewClient(WithBaseURL(srv.URL), WithAPIKey("k"), WithRequestZeroRetry())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Runtime.Browser.Fill(ctx, testRuntimeID, "b", BrowserRef("e2"), "user", BrowserActionOptions{TotpSeed: "JBSWY3DPEHPK3PXP"}); err != nil {
			t.Fatal(err)
		}
		if (*body)["totp_seed"] != "JBSWY3DPEHPK3PXP" {
			t.Fatalf("body=%v", *body)
		}
	})

	t.Run("fill form serializes fields", func(t *testing.T) {
		srv, body := captureBody(t, map[string]any{
			"ok": true, "field_results": []any{map[string]any{"field": 0, "ok": true, "error": ""}},
		})
		defer srv.Close()
		c, err := NewClient(WithBaseURL(srv.URL), WithAPIKey("k"), WithRequestZeroRetry())
		if err != nil {
			t.Fatal(err)
		}
		out, err := c.Runtime.Browser.FillForm(ctx, testRuntimeID, "b", []BrowserFieldFill{
			{Target: BrowserSelector("label", "Email"), Text: "a@b.c"},
			{Target: BrowserRef("e4"), TotpSeed: "JBSWY3DPEHPK3PXP"},
		}, BrowserActionOptions{IdempotencyKey: "f1"})
		if err != nil {
			t.Fatal(err)
		}
		if len(out.FieldResults) != 1 || !out.FieldResults[0].OK {
			t.Fatalf("out=%+v", out)
		}
		if (*body)["verb"] != "fill_form" {
			t.Fatalf("body=%v", *body)
		}
		fields, ok := (*body)["fields"].([]any)
		if !ok || len(fields) != 2 {
			t.Fatalf("fields=%v", (*body)["fields"])
		}
		f0 := fields[0].(map[string]any)
		if f0["target"].(map[string]any)["by"] != "label" {
			t.Fatalf("f0=%v", f0)
		}
		if fields[1].(map[string]any)["totp_seed"] != "JBSWY3DPEHPK3PXP" {
			t.Fatalf("f1=%v", fields[1])
		}
	})

	t.Run("open carries signing persona and blocklist", func(t *testing.T) {
		srv, body := captureBody(t, map[string]any{"browser_id": "b", "sign_public_key": "pk"})
		defer srv.Close()
		c, err := NewClient(WithBaseURL(srv.URL), WithAPIKey("k"), WithRequestZeroRetry())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Runtime.Browser.Open(ctx, testRuntimeID, BrowserOpenOptions{
			BlockResources: []string{"image", "media"},
			SignAgentURL:   "https://keys.example.com/.well-known/http-message-signatures-directory",
			Persona:        "sess-42",
		}); err != nil {
			t.Fatal(err)
		}
		br, _ := (*body)["block_resources"].([]any)
		if len(br) != 2 || (*body)["persona"] != "sess-42" || !strings.Contains((*body)["sign_agent_url"].(string), "keys.example.com") {
			t.Fatalf("body=%v", *body)
		}
	})
}
