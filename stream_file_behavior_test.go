package gravixlayer

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestRunCommandStreamingEventsAndCompletion(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.RawQuery, "stream=true") {
			t.Errorf("stream query=%q", r.URL.RawQuery)
		}
		body := decodeBody(t, r)
		if body["command"] != "printf hi" {
			t.Errorf("command body=%v", body)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		fmt.Fprint(w, ": keepalive\n\n")
		fmt.Fprint(w, "data: not-json\n\n")
		fmt.Fprint(w, "data: {\"type\":\"stdout\",\"data\":\"hello\"}\n\n")
		fmt.Fprint(w, "data: {\"type\":\"stderr\",\"data\":\"warn\"}\n\n")
		fmt.Fprintf(w, "data: {\"type\":\"end\",\"exit_code\":3,\"timed_out\":true,\"duration_ms\":7}\n\n")
	})
	defer closeServer()
	var stdout, stderr strings.Builder
	exits := make([]int, 0, 1)
	result, err := client.Runtime.RunCommandStreaming(context.Background(), testRuntimeID, RunCommandOptions{Command: "printf hi"}, CommandHandlers{
		OnStdout: func(s string) { stdout.WriteString(s) },
		OnStderr: func(s string) { stderr.WriteString(s) },
		OnExit:   func(code int) { exits = append(exits, code) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Stdout != "hello" || result.Stderr != "warn" || result.ExitCode != 3 || !result.TimedOut || result.DurationMS != 7 {
		t.Fatalf("result=%+v", result)
	}
	if stdout.String() != "hello" || stderr.String() != "warn" || len(exits) != 1 || exits[0] != 3 {
		t.Fatalf("callbacks stdout=%q stderr=%q exits=%v", stdout.String(), stderr.String(), exits)
	}
}

func TestCommandStreamDetectsPrematureEOF(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		fmt.Fprint(w, "data: {\"type\":\"stdout\",\"data\":\"partial\"}\n\n")
	})
	defer closeServer()
	stream, err := client.Runtime.StreamCommand(context.Background(), testRuntimeID, RunCommandOptions{Command: "sleep 1"})
	if err != nil {
		t.Fatal(err)
	}
	event, err := stream.Recv()
	if err != nil || event.Type != "stdout" {
		t.Fatalf("event=%+v err=%v", event, err)
	}
	if _, err := stream.Recv(); !IsKind(err, ErrorKindConnection) {
		t.Fatalf("premature EOF err=%v", err)
	}
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}
	var nilStream *CommandStream
	if _, err := nilStream.Recv(); !IsKind(err, ErrorKindConnection) {
		t.Fatalf("nil stream err=%v", err)
	}
	if err := nilStream.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestLargeWriteFallsBackToMultipartUpload(t *testing.T) {
	var contentType string
	var multipartSize int64
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/files") {
			t.Errorf("large write path=%s", r.URL.Path)
		}
		contentType = r.Header.Get("Content-Type")
		n, err := io.Copy(io.Discard, r.Body)
		multipartSize = n
		if err != nil {
			t.Errorf("read multipart: %v", err)
		}
		writeJSON(t, w, 200, map[string]any{"files": []any{map[string]any{"path": r.URL.Query().Get("path"), "name": "big", "type": "file", "size": writeJSONMaxBytes + 1}}})
	})
	defer closeServer()
	large := strings.Repeat("x", writeJSONMaxBytes+1)
	result, err := client.Runtime.Files.Write(context.Background(), testRuntimeID, "/workspace/big", large, WriteFileOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(contentType, "multipart/form-data") || multipartSize <= int64(len(large)) {
		t.Fatalf("contentType=%q multipartSize=%d", contentType, multipartSize)
	}
	if result.BytesWritten != int64(len(large)) || result.Path != "/workspace/big" {
		t.Fatalf("result=%+v", result)
	}
}

func TestBrowserStorageAndInterceptWireCompatibility(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		body := decodeBody(t, r)
		switch {
		case strings.HasSuffix(r.URL.Path, "/storage/export"):
			if body["context_id"] != "" {
				t.Errorf("export body=%v", body)
			}
			writeJSON(t, w, 200, map[string]any{"storage_state": map[string]any{"cookies": []any{}}})
		case strings.HasSuffix(r.URL.Path, "/storage/import"):
			if body["context_id"] != "" || body["storage_state"] == nil {
				t.Errorf("import body=%v", body)
			}
			writeJSON(t, w, 200, map[string]any{"ok": true})
		case strings.HasSuffix(r.URL.Path, "/intercept/clear"):
			if _, exists := body["target_id"]; exists {
				t.Errorf("empty target should be omitted: %v", body)
			}
			if _, exists := body["rule_ids"]; exists {
				t.Errorf("empty rules should be omitted: %v", body)
			}
			writeJSON(t, w, 200, map[string]any{"cleared": true})
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			writeJSON(t, w, 404, map[string]any{"message": "not found"})
		}
	})
	defer closeServer()
	ctx := context.Background()
	state, err := client.Runtime.Browser.StorageExport(ctx, testRuntimeID, "browser", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := state["cookies"]; !ok {
		t.Fatalf("state=%v", state)
	}
	if err := client.Runtime.Browser.StorageImport(ctx, testRuntimeID, "browser", map[string]any{"cookies": []any{}}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Runtime.Browser.InterceptClear(ctx, testRuntimeID, "browser", nil, ""); err != nil {
		t.Fatal(err)
	}
}
