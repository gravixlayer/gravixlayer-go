package gravixlayer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBrowserWave2WireShape(t *testing.T) {
	ctx := context.Background()

	t.Run("open sends hardening fields when set", func(t *testing.T) {
		srv, body := captureBody(t, map[string]any{"browser_id": "b1"})
		defer srv.Close()
		c, err := NewClient(WithBaseURL(srv.URL), WithAPIKey("k"), WithRequestZeroRetry())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Runtime.Browser.Open(ctx, testRuntimeID, BrowserOpenOptions{
			Stealth:          true,
			AllowedDomains:   "example.com,cdn.example.com",
			IgnoreCertErrors: true,
			Metadata:         map[string]string{"team": "qa"},
		}); err != nil {
			t.Fatal(err)
		}
		if (*body)["stealth"] != true {
			t.Fatalf("stealth missing: %v", *body)
		}
		if (*body)["allowed_domains"] != "example.com,cdn.example.com" {
			t.Fatalf("allowed_domains: %v", *body)
		}
		if (*body)["ignore_cert_errors"] != true {
			t.Fatalf("ignore_cert_errors: %v", *body)
		}
		md, ok := (*body)["metadata"].(map[string]any)
		if !ok || md["team"] != "qa" {
			t.Fatalf("metadata: %v", *body)
		}
	})

	t.Run("open omits absent hardening fields", func(t *testing.T) {
		srv, body := captureBody(t, map[string]any{"browser_id": "b1"})
		defer srv.Close()
		c, err := NewClient(WithBaseURL(srv.URL), WithAPIKey("k"), WithRequestZeroRetry())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Runtime.Browser.Open(ctx, testRuntimeID, BrowserOpenOptions{}); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"stealth", "allowed_domains", "ignore_cert_errors", "metadata"} {
			if _, present := (*body)[key]; present {
				t.Fatalf("%s must stay absent: %v", key, *body)
			}
		}
	})

	t.Run("open captcha solver wire shape", func(t *testing.T) {
		srv, body := captureBody(t, map[string]any{"browser_id": "b1"})
		defer srv.Close()
		c, err := NewClient(WithBaseURL(srv.URL), WithAPIKey("k"), WithRequestZeroRetry())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Runtime.Browser.Open(ctx, testRuntimeID, BrowserOpenOptions{
			CaptchaSolver: &CaptchaSolverConfig{
				KeySecretRef: "vault://solver-key",
				Vendor:       "preset-x",
				Endpoint:     "https://solver",
			},
		}); err != nil {
			t.Fatal(err)
		}
		solver, ok := (*body)["captcha_solver"].(map[string]any)
		if !ok {
			t.Fatalf("captcha_solver missing: %v", *body)
		}
		if solver["key_secret_ref"] != "vault://solver-key" || solver["vendor"] != "preset-x" || solver["endpoint"] != "https://solver" {
			t.Fatalf("solver: %v", solver)
		}
	})

	t.Run("downloads send filter state limit offset", func(t *testing.T) {
		srv, body := captureBody(t, map[string]any{"downloads": []any{}})
		defer srv.Close()
		c, err := NewClient(WithBaseURL(srv.URL), WithAPIKey("k"), WithRequestZeroRetry())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Runtime.Browser.Downloads(ctx, testRuntimeID, "b", BrowserDownloadsOptions{
			Filter: "report",
			State:  "completed",
			Limit:  10,
			Offset: 20,
		}); err != nil {
			t.Fatal(err)
		}
		if (*body)["filter"] != "report" || (*body)["state"] != "completed" {
			t.Fatalf("body=%v", *body)
		}
		if (*body)["limit"] != float64(10) || (*body)["offset"] != float64(20) {
			t.Fatalf("pagination: %v", *body)
		}
	})

	t.Run("downloads omit absent filters", func(t *testing.T) {
		srv, body := captureBody(t, map[string]any{"downloads": []any{}})
		defer srv.Close()
		c, err := NewClient(WithBaseURL(srv.URL), WithAPIKey("k"), WithRequestZeroRetry())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Runtime.Browser.Downloads(ctx, testRuntimeID, "b", BrowserDownloadsOptions{}); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"filter", "state", "limit", "offset"} {
			if _, present := (*body)[key]; present {
				t.Fatalf("%s must stay absent: %v", key, *body)
			}
		}
	})

	t.Run("action cancel posts command id and grace", func(t *testing.T) {
		srv, body := captureBody(t, map[string]any{"ok": true, "canceled": true})
		defer srv.Close()
		c, err := NewClient(WithBaseURL(srv.URL), WithAPIKey("k"), WithRequestZeroRetry())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Runtime.Browser.ActionCancel(ctx, testRuntimeID, "b", "op-9", 1500); err != nil {
			t.Fatal(err)
		}
		if (*body)["command_id"] != "op-9" || (*body)["grace_ms"] != float64(1500) {
			t.Fatalf("body=%v", *body)
		}
	})

	t.Run("fetch posts the url", func(t *testing.T) {
		srv, body := captureBody(t, map[string]any{"status": 200, "body": "OK"})
		defer srv.Close()
		c, err := NewClient(WithBaseURL(srv.URL), WithAPIKey("k"), WithRequestZeroRetry())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Runtime.Browser.Fetch(ctx, testRuntimeID, "b", "https://example.com/api", "", 0, 0, false); err != nil {
			t.Fatal(err)
		}
		if (*body)["url"] != "https://example.com/api" {
			t.Fatalf("body=%v", *body)
		}
	})

	t.Run("pause rules roundtrip", func(t *testing.T) {
		srv, body := captureBody(t, map[string]any{"ok": true})
		defer srv.Close()
		c, err := NewClient(WithBaseURL(srv.URL), WithAPIKey("k"), WithRequestZeroRetry())
		if err != nil {
			t.Fatal(err)
		}
		rules := []BrowserPauseRule{{Kind: "url", Pattern: "checkout"}}
		if err := c.Runtime.Browser.PauseRules(ctx, testRuntimeID, "b", rules); err != nil {
			t.Fatal(err)
		}
		got, ok := (*body)["rules"].([]any)
		if !ok || len(got) != 1 {
			t.Fatalf("rules: %v", *body)
		}
	})

	t.Run("download threads want checksum", func(t *testing.T) {
		var query string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			query = r.URL.RawQuery
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"entry":{"download_id":"d1"},"data":"","sha256":"abc"}`))
		}))
		defer srv.Close()
		c, err := NewClient(WithBaseURL(srv.URL), WithAPIKey("k"), WithRequestZeroRetry())
		if err != nil {
			t.Fatal(err)
		}
		out, err := c.Runtime.Browser.Download(ctx, testRuntimeID, "b", "d1", BrowserDownloadGetOptions{WantChecksum: true})
		if err != nil {
			t.Fatal(err)
		}
		if out == nil || query == "" || !strings.Contains(query, "want_checksum=true") {
			t.Fatalf("query=%q", query)
		}
		// The digest must survive typed parsing — integrity verification is
		// the entire point of asking for it.
		if out.Sha256 != "abc" {
			t.Fatalf("sha256=%q", out.Sha256)
		}
	})

	t.Run("recording start threads format and omits it when unset", func(t *testing.T) {
		// captureBody merges keys across requests, so the unset case needs
		// its own server — presence and absence each get a clean capture.
		t.Run("present", func(t *testing.T) {
			srv, body := captureBody(t, map[string]any{"recording_id": "trec-1", "path": "/x", "started": true})
			defer srv.Close()
			c, err := NewClient(WithBaseURL(srv.URL), WithAPIKey("k"), WithRequestZeroRetry())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := c.Runtime.Browser.RecordingStart(ctx, testRuntimeID, "b", "t", BrowserRecordingOptions{Fps: 15, Format: "hls"}); err != nil {
				t.Fatal(err)
			}
			if (*body)["format"] != "hls" || (*body)["fps"] != float64(15) {
				t.Fatalf("body: %v", *body)
			}
		})
		t.Run("absent", func(t *testing.T) {
			srv, body := captureBody(t, map[string]any{"recording_id": "trec-1", "path": "/x", "started": true})
			defer srv.Close()
			c, err := NewClient(WithBaseURL(srv.URL), WithAPIKey("k"), WithRequestZeroRetry())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := c.Runtime.Browser.RecordingStart(ctx, testRuntimeID, "b", "t", BrowserRecordingOptions{}); err != nil {
				t.Fatal(err)
			}
			if _, present := (*body)["format"]; present {
				t.Fatalf("format must be absent when unset: %v", *body)
			}
		})
	})
}
