package gravixlayer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestServiceHandleDoesNotLeakTokenAcrossRedirectOrigins(t *testing.T) {
	var crossOriginToken atomic.Value
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		crossOriginToken.Store(r.Header.Get("X-Gravix-Web-Service-Token"))
		writeJSON(t, w, 200, map[string]any{"reached": true})
	}))
	defer target.Close()
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/landing", http.StatusFound)
	}))
	defer service.Close()

	client, closeControl := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{
			"runtime_id": testRuntimeID, "port": 8000, "url": service.URL, "service_url": service.URL + "/", "is_public": false, "token": "private-token",
		})
	})
	defer closeControl()
	handle, err := client.Runtime.Services.Connect(context.Background(), testRuntimeID, 8000, PublishOptions{})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := handle.Get(context.Background(), "/start", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("cross-origin redirect was followed: status=%d", resp.StatusCode)
	}
	if value := crossOriginToken.Load(); value != nil && value.(string) != "" {
		t.Fatalf("token leaked cross-origin: %q", value)
	}
}

func TestServiceHandleFollowsSameOriginRedirectWithToken(t *testing.T) {
	seenToken := make(chan string, 1)
	var service *httptest.Server
	service = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, service.URL+"/final", http.StatusFound)
			return
		}
		seenToken <- r.Header.Get("X-Gravix-Web-Service-Token")
		writeJSON(t, w, 200, map[string]any{"ok": true})
	}))
	defer service.Close()
	client, closeControl := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{
			"runtime_id": testRuntimeID, "port": 8000, "url": service.URL, "service_url": service.URL + "/", "is_public": false, "token": "private-token",
		})
	})
	defer closeControl()
	handle, err := client.Runtime.Services.Connect(context.Background(), testRuntimeID, 8000, PublishOptions{})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := handle.Get(context.Background(), "/start", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("same-origin redirect status=%d", resp.StatusCode)
	}
	if token := <-seenToken; token != "private-token" {
		t.Fatalf("same-origin token=%q", token)
	}
}
