package gravixlayer

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func runtimeMock(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		body := decodeBody(t, r)
		switch {
		case path == "/v1/agents/runtime" && r.Method == http.MethodPost:
			// The test client chose neither dimension — the body carries
			// neither; the server resolves the platform default.
			if body["template"] != "base-small" {
				t.Errorf("create body=%v", body)
			}
			if _, ok := body["cloud"]; ok {
				t.Errorf("cloudless client carried cloud: %v", body)
			}
			if _, ok := body["region"]; ok {
				t.Errorf("regionless client carried region: %v", body)
			}
			writeJSON(t, w, 200, map[string]any{"id": testRuntimeID, "status": "running", "compute_provider": "gravix", "compute_region": "us-central-1", "tags": map[string]any{"a": "b"}})
		case path == "/v1/agents/runtime" && r.Method == http.MethodGet:
			writeJSON(t, w, 200, map[string]any{"runtimes": []any{map[string]any{"runtime_id": testRuntimeID, "status": "running"}}, "total": 1})
		case path == "/v1/agents/runtime/"+testRuntimeID && r.Method == http.MethodGet:
			writeJSON(t, w, 200, map[string]any{"runtime_id": testRuntimeID, "status": "running", "cpu_count": 2, "memory_mb": 1024})
		case path == "/v1/agents/runtime/"+testRuntimeID && r.Method == http.MethodDelete:
			writeJSON(t, w, 200, map[string]any{"message": "killed"})
		case strings.HasSuffix(path, "/connect"):
			writeJSON(t, w, 200, map[string]any{"runtime_id": testRuntimeID, "status": "running"})
		case strings.HasSuffix(path, "/timeout"):
			if body["timeout"] != float64(30) {
				t.Errorf("timeout body=%v", body)
			}
			writeJSON(t, w, 200, map[string]any{"message": "updated", "timeout": 30})
		case strings.HasSuffix(path, "/metrics"):
			writeJSON(t, w, 200, map[string]any{"timestamp": "now", "cpu_usage": 1.5, "memory_usage": 2, "memory_total": 4})
		case strings.HasSuffix(path, "/pause") || strings.HasSuffix(path, "/resume") || strings.HasSuffix(path, "/ssh/disable"):
			writeJSON(t, w, 200, map[string]any{"success": true})
		case strings.HasSuffix(path, "/ssh/enable"):
			writeJSON(t, w, 200, map[string]any{"enabled": true, "port": 22, "username": "root", "connect_cmd": "ssh x"})
		case strings.HasSuffix(path, "/ssh/status"):
			writeJSON(t, w, 200, map[string]any{"enabled": true, "port": 22, "username": "root", "daemon_running": true})
		case strings.HasSuffix(path, "/fork"):
			writeJSON(t, w, 200, map[string]any{"snapshot_id": "s", "children": []any{map[string]any{"runtime": map[string]any{"runtime_id": testRuntimeID, "status": "running"}}, map[string]any{"error": "no capacity", "code": "capacity"}}})
		case strings.HasSuffix(path, "/commands/run") && !r.URL.Query().Has("stream"):
			if body["command"] == "" {
				t.Errorf("empty command body")
			}
			if body["background"] == true {
				writeJSON(t, w, 200, map[string]any{"pid": 42})
				return
			}
			writeJSON(t, w, 200, map[string]any{"stdout": "ok", "stderr": "", "exit_code": 0, "duration_ms": 3})
		case strings.HasSuffix(path, "/commands/run") && r.URL.Query().Get("stream") == "true":
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			fmt.Fprint(w, "data: {\"type\":\"stdout\",\"data\":\"hello\"}\n\ndata: {\"type\":\"end\",\"exit_code\":0,\"duration_ms\":2}\n\n")
		case path == "/v1/agents/runtime/"+testRuntimeID+"/commands":
			writeJSON(t, w, 200, map[string]any{"commands": []any{map[string]any{"pid": 42, "command": "sleep", "status": "running"}}})
		case strings.HasSuffix(path, "/commands/42") && r.Method == http.MethodGet:
			writeJSON(t, w, 200, map[string]any{"pid": 42, "command": "sleep", "status": "running"})
		case strings.HasSuffix(path, "/commands/42") && r.Method == http.MethodDelete:
			if r.URL.Query().Get("signal") != "TERM" {
				t.Errorf("signal query=%s", r.URL.RawQuery)
			}
			writeJSON(t, w, 200, map[string]any{"pid": 42, "command": "sleep", "status": "exited"})
		case strings.HasSuffix(path, "/commands/42/stream"):
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			fmt.Fprint(w, "data: {\"type\":\"stderr\",\"data\":\"bye\"}\n\ndata: {\"type\":\"end\",\"exit_code\":1,\"timed_out\":true}\n\n")
		case strings.HasSuffix(path, "/code/run") && !r.URL.Query().Has("stream"):
			writeJSON(t, w, 200, map[string]any{"results": []any{map[string]any{"text": "1"}}, "logs": map[string]any{"stdout": []string{"x"}, "stderr": []string{}}})
		case strings.HasSuffix(path, "/code/run") && r.URL.Query().Get("stream") == "true":
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			fmt.Fprint(w, "data: {\"type\":\"stdout\",\"text\":\"x\"}\n\ndata: {\"type\":\"result\",\"result\":{\"text\":\"1\"}}\n\ndata: {\"type\":\"end\"}\n\n")
		case strings.Contains(path, "/code/contexts"):
			if r.Method == http.MethodDelete {
				writeJSON(t, w, 200, map[string]any{"success": true, "message": "deleted"})
			} else {
				writeJSON(t, w, 200, map[string]any{"id": "ctx", "language": "python", "cwd": "/workspace"})
			}
		default:
			t.Errorf("unhandled %s %s", r.Method, path)
			writeJSON(t, w, 404, map[string]any{"message": "not found"})
		}
	}
}

func TestRuntimeLifecycleCommandsAndCode(t *testing.T) {
	client, closeServer := testClient(t, runtimeMock(t))
	defer closeServer()
	ctx := context.Background()
	created, err := client.Runtime.Create(ctx, CreateRuntimeOptions{Metadata: map[string]any{"a": "b"}})
	if err != nil {
		t.Fatal(err)
	}
	if created.RuntimeID != testRuntimeID || created.Cloud != "gravix" || created.Region != "us-central-1" || created.Metadata["a"] != "b" {
		t.Fatalf("created=%+v", created)
	}
	list, err := client.Runtime.List(ctx, 0, 0)
	if err != nil || list.Total != 1 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	got, err := client.Runtime.Get(ctx, testRuntimeID)
	if err != nil || got.CPUCount != 2 {
		t.Fatalf("get=%+v err=%v", got, err)
	}
	if _, err := client.Runtime.Connect(ctx, testRuntimeID); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Runtime.SetTimeout(ctx, testRuntimeID, 30); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Runtime.Metrics(ctx, testRuntimeID); err != nil {
		t.Fatal(err)
	}
	if err := client.Runtime.Pause(ctx, testRuntimeID); err != nil {
		t.Fatal(err)
	}
	if err := client.Runtime.Resume(ctx, testRuntimeID); err != nil {
		t.Fatal(err)
	}
	if ssh, err := client.Runtime.EnableSSH(ctx, testRuntimeID, true); err != nil || ssh.Port != 22 {
		t.Fatalf("ssh=%+v err=%v", ssh, err)
	}
	if err := client.Runtime.DisableSSH(ctx, testRuntimeID); err != nil {
		t.Fatal(err)
	}
	if st, err := client.Runtime.SSHStatus(ctx, testRuntimeID); err != nil || !st.DaemonRunning {
		t.Fatalf("status=%+v err=%v", st, err)
	}
	fork, err := client.Runtime.Fork(ctx, testRuntimeID, ForkRuntimeOptions{Count: 2})
	if err != nil || fork.Succeeded() != 1 || fork.Failed() != 1 {
		t.Fatalf("fork=%+v err=%v", fork, err)
	}
	cmd, err := client.Runtime.RunCommand(ctx, testRuntimeID, RunCommandOptions{Command: "echo ok"})
	if err != nil || !cmd.Success || cmd.Stdout != "ok" {
		t.Fatalf("cmd=%+v err=%v", cmd, err)
	}
	events := 0
	streamed, err := client.Runtime.RunCommandStreaming(ctx, testRuntimeID, RunCommandOptions{Command: "echo hello"}, CommandHandlers{OnStdout: func(string) { events++ }})
	if err != nil || !streamed.Success || events != 1 || streamed.Stdout != "hello" {
		t.Fatalf("streamed=%+v events=%d err=%v", streamed, events, err)
	}
	stream, err := client.Runtime.StreamCommand(ctx, testRuntimeID, RunCommandOptions{Command: "echo hello"})
	if err != nil {
		t.Fatal(err)
	}
	ev, err := stream.Recv()
	if err != nil || ev.Type != "stdout" {
		t.Fatalf("event=%+v err=%v", ev, err)
	}
	stream.Close()
	handle, err := client.Runtime.StartCommand(ctx, testRuntimeID, StartCommandOptions{RunCommandOptions: RunCommandOptions{Command: "sleep"}})
	if err != nil || handle.PID == nil {
		t.Fatalf("handle=%+v err=%v", handle, err)
	}
	if info, err := handle.Refresh(ctx); err != nil || info.Status != "running" {
		t.Fatalf("refresh=%+v err=%v", info, err)
	}
	if info, err := handle.Kill(ctx, "TERM"); err != nil || info.Status != "exited" {
		t.Fatalf("kill=%+v err=%v", info, err)
	}
	result, err := handle.Wait(ctx, CommandHandlers{})
	if err != nil || result.TimedOut != true || result.ExitCode != 1 {
		t.Fatalf("wait=%+v err=%v", result, err)
	}
	if commands, err := client.Runtime.Commands.List(ctx, testRuntimeID); err != nil || len(commands) != 1 {
		t.Fatalf("commands=%+v err=%v", commands, err)
	}
	code, err := client.Runtime.RunCode(ctx, testRuntimeID, RunCodeOptions{Code: "1"})
	if err != nil || len(code.Results) != 1 {
		t.Fatalf("code=%+v err=%v", code, err)
	}
	codeStream, err := client.Runtime.RunCodeStreaming(ctx, testRuntimeID, RunCodeOptions{Code: "1"}, CodeHandlers{})
	if err != nil || len(codeStream.Results) != 1 || len(codeStream.Logs.Stdout) != 1 {
		t.Fatalf("codeStream=%+v err=%v", codeStream, err)
	}
	if cctx, err := client.Runtime.CreateCodeContext(ctx, testRuntimeID, "python", ""); err != nil || cctx.ContextID != "ctx" {
		t.Fatalf("ctx=%+v err=%v", cctx, err)
	}
	if _, err := client.Runtime.GetCodeContext(ctx, testRuntimeID, "ctx"); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Runtime.DeleteCodeContext(ctx, testRuntimeID, "ctx"); err != nil {
		t.Fatal(err)
	}
	if kill, err := client.Runtime.Kill(ctx, testRuntimeID); err != nil || kill.RuntimeID != testRuntimeID {
		t.Fatalf("kill runtime=%+v err=%v", kill, err)
	}
}

func TestRuntimeValidationGuards(t *testing.T) {
	client, closeServer := testClient(t, runtimeMock(t))
	defer closeServer()
	ctx := context.Background()
	if _, err := client.Runtime.Get(ctx, "bad"); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("validation=%v", err)
	}
	if _, err := client.Runtime.RunCommand(ctx, testRuntimeID, RunCommandOptions{}); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("command validation=%v", err)
	}
	if _, err := client.Runtime.RunCode(ctx, testRuntimeID, RunCodeOptions{}); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("code validation=%v", err)
	}
	if _, err := client.Runtime.Fork(ctx, testRuntimeID, ForkRuntimeOptions{Count: 101}); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("fork validation=%v", err)
	}
}
