package gravixlayer

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestFinalCoverageBehavioralBranches(t *testing.T) {
	var agentRequests int
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if strings.HasSuffix(path, "/code/run") && r.URL.Query().Get("stream") == "true" {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			fmt.Fprint(w, "data: {\"type\":\"error\",\"error\":\"boom\"}\n\ndata: {\"type\":\"end\"}\n\n")
			return
		}
		if strings.HasSuffix(path, "/commands/run") && r.URL.Query().Get("stream") == "true" {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			fmt.Fprint(w, "data: {\"type\":\"error\",\"message\":\"failed\"}\n\n")
			return
		}
		if strings.HasSuffix(path, "/a/endpoint") {
			agentRequests++
			if agentRequests == 1 {
				writeJSON(t, w, 200, map[string]any{"agent_id": "a", "endpoint": ""})
				return
			}
			writeJSON(t, w, 200, map[string]any{"agent_id": "a", "endpoint": "http://" + r.Host + "/agent", "status": "running"})
			return
		}
		if strings.HasPrefix(path, "/agent/") {
			writeJSON(t, w, 200, map[string]any{"ok": true})
			return
		}
		if strings.HasSuffix(path, "/files") || strings.Contains(path, "/files?") {
			writeJSON(t, w, 200, map[string]any{"files": []any{map[string]any{"path": r.URL.Query().Get("path"), "name": "x", "type": "file", "size": float64(3)}}})
			return
		}
		if strings.HasSuffix(path, "/files/read") {
			writeJSON(t, w, 200, map[string]any{"content_base64": "YWJj"})
			return
		}
		writeJSON(t, w, 200, map[string]any{"ok": true})
	})
	defer closeServer()
	ctx := context.Background()
	// Code and command stream error folding, including legacy string execution errors.
	code, err := client.Runtime.RunCodeStreaming(ctx, testRuntimeID, RunCodeOptions{Code: "x"}, CodeHandlers{})
	if err != nil || code.Error == nil || code.Error.Value != "boom" {
		t.Fatalf("code=%+v err=%v", code, err)
	}
	cmd, err := client.Runtime.RunCommandStreaming(ctx, testRuntimeID, RunCommandOptions{Command: "x"}, CommandHandlers{})
	if err != nil || cmd.ExitCode != 1 || cmd.Stderr != "failed" {
		t.Fatalf("cmd=%+v err=%v", cmd, err)
	}
	// Missing endpoint is a connection error; populated endpoint is cached and invoked.
	var out map[string]any
	if err = client.Agents.Invoke(ctx, "a", AgentInvokeParams{}, &out); !IsKind(err, ErrorKindConnection) {
		t.Fatalf("missing endpoint=%v", err)
	}
	client.Agents.forget("a")
	if err = client.Agents.Invoke(ctx, "a", AgentInvokeParams{}, &out); err != nil {
		t.Fatal(err)
	}
	if err = client.Agents.Invoke(ctx, "a", AgentInvokeParams{}, &out); err != nil {
		t.Fatal(err)
	}
	if agentRequests != 2 {
		t.Fatalf("endpoint requests=%d", agentRequests)
	}
	// Parsing fallbacks and optional file inputs.
	fr, err := client.Runtime.Files.Read(ctx, testRuntimeID, "/x", 1, 2)
	if err != nil || fr.Size != 3 {
		t.Fatalf("read=%+v err=%v", fr, err)
	}
	if _, err = client.Runtime.Files.WriteMany(ctx, testRuntimeID, nil, WriteManyOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err = client.Runtime.Files.WriteMany(ctx, testRuntimeID, []WriteEntry{{Path: "/x", Data: []byte("abc"), Mode: "0644", User: "root"}}, WriteManyOptions{Concurrency: -1, User: "u", Mode: "0600", Append: Ptr(true)}); err != nil {
		t.Fatal(err)
	}
	// Context error mapping and option merge.
	if ctxErr(context.Canceled, time.Second) == nil || classifyNetError(fmt.Errorf("x"), time.Second) == nil {
		t.Fatal("classify helpers")
	}
	co := client.mergeCallOptions([]CallOption{WithRequestTimeout(time.Second), WithCallMaxRetries(0), WithCallHeader("X", "y")})
	if co.timeout != time.Second || co.maxRetries != 0 || co.headers.Get("X") != "y" {
		t.Fatalf("call options=%+v", co)
	}
	// Constructors are pure and produce the documented selector wire shapes.
	if BrowserRef("e").By != "ref" || BrowserSelector("css", "x").Value != "x" || BrowserCoords(1, 2).Attrs["x"] != "1" {
		t.Fatal("browser selectors")
	}
}
