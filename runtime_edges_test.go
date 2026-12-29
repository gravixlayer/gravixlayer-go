package gravixlayer

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestRuntimeRequestBodySerialization(t *testing.T) {
	mount := MountInput{Kind: "bucket", Path: "/mnt/data", Bucket: "bucket", Mode: "rw", Required: Ptr(true)}
	o := CreateRuntimeOptions{Cloud: "c", Region: "r", Template: "tpl", TimeoutSeconds: Ptr(30), EnvVars: map[string]string{"A": "B"}, Metadata: map[string]any{"x": 1}, InternetAccess: Ptr(false), Providers: []string{"p"}, NetworkPolicyIDs: []string{"np"}, Mounts: []MountInput{mount}}
	body, err := o.body("dc", "dr")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"cloud", "region", "template", "timeout", "env_vars", "metadata", "internet_access", "providers", "network_policy_ids", "mounts"} {
		if _, ok := body[key]; !ok {
			t.Errorf("missing key %s in %v", key, body)
		}
	}
	if body["cloud"] != "c" || body["timeout"] != 30 || body["internet_access"] != false {
		t.Fatalf("body=%v", body)
	}
	// A missing cloud is valid input — the same contract region follows:
	// the key is simply absent from the body and placement resolves
	// server-side to the platform default.
	nocloud, err := (&CreateRuntimeOptions{}).body("", "r")
	if err != nil {
		t.Fatalf("missing cloud rejected: %v", err)
	}
	if _, ok := nocloud["cloud"]; ok {
		t.Fatalf("cloudless body carries the key: %v", nocloud)
	}
	withcloud, err := (&CreateRuntimeOptions{Cloud: "aws"}).body("", "")
	if err != nil {
		t.Fatalf("explicit cloud rejected: %v", err)
	}
	if withcloud["cloud"] != "aws" {
		t.Fatalf("explicit cloud not carried: %v", withcloud)
	}
	// A missing region is valid input: the key is simply absent from the
	// body and placement resolves server-side to the platform default.
	noregin, err := (&CreateRuntimeOptions{}).body("c", "")
	if err != nil {
		t.Fatalf("missing region rejected: %v", err)
	}
	if _, ok := noregin["region"]; ok {
		t.Fatalf("regionless body carries the key: %v", noregin)
	}
	withregion, err := (&CreateRuntimeOptions{Region: "eu-west-1"}).body("c", "")
	if err != nil {
		t.Fatalf("explicit region rejected: %v", err)
	}
	if withregion["region"] != "eu-west-1" {
		t.Fatalf("explicit region not carried: %v", withregion)
	}
	if _, err := (&CreateRuntimeOptions{Template: "x", Snapshot: "s"}).body("c", "r"); err == nil {
		t.Fatal("template+snapshot accepted")
	}
	if _, err := (&CreateRuntimeOptions{Mounts: make([]MountInput, 9)}).body("c", "r"); err == nil {
		t.Fatal("9 mounts accepted")
	}
	if _, err := (&CreateRuntimeOptions{Mounts: []MountInput{{Kind: "bad", Path: "/mnt/x"}}}).body("c", "r"); err == nil {
		t.Fatal("invalid mount accepted")
	}

	cmd := RunCommandOptions{Command: "echo", Args: []string{"x"}, WorkingDir: "/workspace", Environment: map[string]string{"A": "B"}, TimeoutSeconds: Ptr(2), User: "root"}
	cb, err := cmd.body()
	if err != nil {
		t.Fatal(err)
	}
	if cb["timeout"] != 2000 || cb["working_dir"] != "/workspace" || cb["user"] != "root" {
		t.Fatalf("command body=%v", cb)
	}
	if _, err := (RunCommandOptions{}).body(); err == nil {
		t.Fatal("empty command accepted")
	}
	if got := commandCallOptions(Ptr(2), nil); len(got) != 1 {
		t.Fatal("timeout call option missing")
	}
	if got := commandCallOptions(Ptr(0), nil); len(got) != 0 {
		t.Fatal("zero timeout created call option")
	}

	code := RunCodeOptions{Code: "print(1)", Language: "python", ContextID: "ctx", Environment: map[string]string{"A": "B"}, TimeoutSeconds: Ptr(2)}
	xb, err := code.body()
	if err != nil {
		t.Fatal(err)
	}
	if xb["timeout"] != 2 || xb["context_id"] != "ctx" {
		t.Fatalf("code body=%v", xb)
	}
	if _, err := (RunCodeOptions{}).body(); err == nil {
		t.Fatal("empty code accepted")
	}
}

func TestRuntimeStreamsAndHandlesCoverage(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if strings.Contains(path, "/commands/run") && r.URL.Query().Get("stream") == "true" {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			fmt.Fprint(w, "data: {\"type\":\"stdout\",\"data\":\"out\"}\n\ndata: {\"type\":\"stderr\",\"data\":\"err\"}\n\ndata: {\"type\":\"end\",\"exit_code\":0,\"duration_ms\":7}\n\n")
			return
		}
		if strings.Contains(path, "/code/run") && r.URL.Query().Get("stream") == "true" {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			fmt.Fprint(w, "data: {\"type\":\"stdout\",\"text\":\"out\"}\n\ndata: {\"type\":\"stderr\",\"text\":\"err\"}\n\ndata: {\"type\":\"result\",\"result\":{\"text\":\"1\"}}\n\ndata: {\"type\":\"end\"}\n\n")
			return
		}
		if strings.Contains(path, "/commands/") && strings.HasSuffix(path, "/stream") {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			fmt.Fprint(w, "data: {\"type\":\"stdout\",\"data\":\"bg\"}\n\ndata: {\"type\":\"end\",\"exit_code\":0,\"duration_ms\":3}\n\n")
			return
		}
		if strings.HasSuffix(path, "/commands/run") {
			writeJSON(t, w, 200, map[string]any{"stdout": "done", "stderr": "e", "exit_code": 0, "duration_ms": 2, "success": true})
			return
		}
		if strings.HasSuffix(path, "/commands") {
			writeJSON(t, w, 200, map[string]any{"commands": []any{map[string]any{"pid": 42, "command": "x", "status": "running"}}})
			return
		}
		if strings.Contains(path, "/commands/42") {
			writeJSON(t, w, 200, map[string]any{"pid": 42, "command": "x", "status": "exited", "exit_code": 0})
			return
		}
		writeJSON(t, w, 404, map[string]any{"message": "not found"})
	})
	defer closeServer()
	ctx := context.Background()
	var stdout, stderr string
	var exits []int
	res, err := client.Runtime.RunCommandStreaming(ctx, testRuntimeID, RunCommandOptions{Command: "x"}, CommandHandlers{OnStdout: func(s string) { stdout += s }, OnStderr: func(s string) { stderr += s }, OnExit: func(code int) { exits = append(exits, code) }})
	if err != nil || res.Stdout != "out" || res.Stderr != "err" || stdout != "out" || len(exits) != 1 || !res.Success {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	var cstdout, cstderr string
	var results int
	code, err := client.Runtime.RunCodeStreaming(ctx, testRuntimeID, RunCodeOptions{Code: "1"}, CodeHandlers{OnStdout: func(s string) { cstdout += s }, OnStderr: func(s string) { cstderr += s }, OnResult: func(r *ExecutionResult) { results++ }})
	if err != nil || cstdout != "out" || cstderr != "err" || results != 1 || len(code.Results) != 1 {
		t.Fatalf("code=%+v err=%v", code, err)
	}
	h, err := client.Runtime.StartCommand(ctx, testRuntimeID, StartCommandOptions{RunCommandOptions: RunCommandOptions{Command: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	if h.result == nil {
		t.Fatal("expected cached finished result because mock returns command result")
	}
	if out, err := h.Wait(ctx, CommandHandlers{}); err != nil || out.Stdout != "done" {
		t.Fatalf("cached wait=%+v err=%v", out, err)
	}
	info, err := h.Refresh(ctx)
	if err != nil || info.Status != "exited" || info.ExitCode == nil {
		t.Fatalf("finished info=%+v err=%v", info, err)
	}
	if _, err := h.Kill(ctx, "KILL"); err != nil {
		t.Fatal(err)
	}
	// Exercise foreground stream teardown and command service methods.
	st, err := client.Runtime.StreamCommand(ctx, testRuntimeID, RunCommandOptions{Command: "x"})
	if err != nil {
		t.Fatal(err)
	}
	for {
		_, err := st.Recv()
		if err != nil {
			break
		}
	}
	st.Close()
	if got, err := client.Runtime.Commands.List(ctx, testRuntimeID); err != nil || len(got) != 1 {
		t.Fatalf("commands=%+v err=%v", got, err)
	}
	if _, err := client.Runtime.Commands.Get(ctx, testRuntimeID, 42); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Runtime.Commands.Kill(ctx, testRuntimeID, 42, "TERM"); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimeInvalidInputsAndParseFork(t *testing.T) {
	ctx := context.Background()
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) { writeJSON(t, w, 200, map[string]any{}) })
	defer closeServer()
	bad := "not-a-runtime"
	calls := []func() error{
		func() error { _, e := client.Runtime.Get(ctx, bad); return e },
		func() error { _, e := client.Runtime.Kill(ctx, bad); return e },
		func() error { _, e := client.Runtime.Connect(ctx, bad); return e },
		func() error { _, e := client.Runtime.SetTimeout(ctx, bad, 1); return e },
		func() error { _, e := client.Runtime.Metrics(ctx, bad); return e },
		func() error { return client.Runtime.Pause(ctx, bad) },
		func() error { return client.Runtime.Resume(ctx, bad) },
		func() error { _, e := client.Runtime.Fork(ctx, bad, ForkRuntimeOptions{}); return e },
		func() error { _, e := client.Runtime.EnableSSH(ctx, bad, false); return e },
		func() error { return client.Runtime.DisableSSH(ctx, bad) },
		func() error { _, e := client.Runtime.SSHStatus(ctx, bad); return e },
		func() error { _, e := client.Runtime.Commands.Get(ctx, testRuntimeID, 0); return e },
	}
	for i, call := range calls {
		if err := call(); !IsKind(err, ErrorKindInvalidArgument) {
			t.Errorf("case %d err=%v", i, err)
		}
	}
	if _, err := client.Runtime.Fork(ctx, testRuntimeID, ForkRuntimeOptions{Count: 101}); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatal(err)
	}
	fork, err := parseForkResponse([]byte(`{"children":[{"runtime":{"runtime_id":"` + testRuntimeID + `","status":"running"}},{"error":"no","code":"x"},"bad"],"snapshot_id":"s","snapshot_persisted":true,"parent_runtime_id":"p"}`))
	if err != nil || fork.Succeeded() != 1 || fork.Failed() != 2 || !fork.SnapshotPersisted {
		t.Fatalf("fork=%+v err=%v", fork, err)
	}
	if _, err := parseForkResponse([]byte(`bad`)); err == nil {
		t.Fatal("bad fork accepted")
	}
	if ctxErr(context.Canceled, time.Second) == nil || ctxErr(context.DeadlineExceeded, time.Second) == nil || ctxErr(nil, time.Second) != nil {
		t.Fatal("ctxErr behavior")
	}
	if d := retryDelay(errorFromResponse(429, nil, http.Header{"Retry-After": {"70"}}), 1); d != 60*time.Second {
		t.Fatalf("retry delay=%v", d)
	}
}

func TestRuntimeIdleSurface(t *testing.T) {
	ctx := context.Background()

	// Create carries the idle config into the request body verbatim.
	o := CreateRuntimeOptions{
		Cloud: "c", Region: "r", Template: "tpl",
		AutoPause: Ptr(false), IdlePauseSeconds: Ptr(900),
	}
	body, err := o.body("c", "r")
	if err != nil {
		t.Fatal(err)
	}
	if body["auto_pause"] != false || body["idle_pause_seconds"] != 900 {
		t.Fatalf("create body=%v", body)
	}
	// Absent config stays absent — the server default rules, never a client-side fiction.
	bare, err := (&CreateRuntimeOptions{Template: "tpl"}).body("c", "r")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := bare["auto_pause"]; ok {
		t.Fatalf("auto_pause serialized without caller intent: %v", bare)
	}
	if _, ok := bare["idle_pause_seconds"]; ok {
		t.Fatalf("idle_pause_seconds serialized without caller intent: %v", bare)
	}

	// Fork carries overrides only when the caller sets them.
	var forkBody map[string]any
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		forkBody = decodeBody(t, r)
		writeJSON(t, w, 200, map[string]any{"children": []any{}})
	})
	defer closeServer()
	if _, err := client.Runtime.Fork(ctx, testRuntimeID, ForkRuntimeOptions{Count: 1, AutoPause: Ptr(true), IdlePauseSeconds: Ptr(1800)}); err != nil {
		t.Fatal(err)
	}
	if forkBody["auto_pause"] != true || forkBody["idle_pause_seconds"] != float64(1800) {
		t.Fatalf("fork body=%v", forkBody)
	}
	if _, err := client.Runtime.Fork(ctx, testRuntimeID, ForkRuntimeOptions{Count: 1}); err != nil {
		t.Fatal(err)
	}
	if _, ok := forkBody["auto_pause"]; ok {
		t.Fatalf("fork override serialized without caller intent: %v", forkBody)
	}

	// SetIdleConfig posts to the idle route, carries exactly the fields given,
	// and decodes the response posture.
	var idlePath, idleMethod string
	var idleBody map[string]any
	client2, close2 := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		idlePath = r.URL.Path
		idleMethod = r.Method
		idleBody = decodeBody(t, r)
		writeJSON(t, w, 200, map[string]any{
			"message":    "Idle configuration updated successfully",
			"auto_pause": false, "idle_pause_seconds": 300,
		})
	})
	defer close2()
	resp, err := client2.Runtime.SetIdleConfig(ctx, testRuntimeID, IdleConfig{AutoPause: Ptr(false)})
	if err != nil {
		t.Fatal(err)
	}
	if idleMethod != http.MethodPost || !strings.HasSuffix(idlePath, "/runtime/"+testRuntimeID+"/idle") {
		t.Fatalf("idle update hit %s %s", idleMethod, idlePath)
	}
	if idleBody["auto_pause"] != false {
		t.Fatalf("idle body=%v", idleBody)
	}
	if _, ok := idleBody["idle_pause_seconds"]; ok {
		t.Fatalf("absent field serialized: %v", idleBody)
	}
	if resp.AutoPause != false || resp.IdlePauseSeconds != 300 || resp.Message == "" {
		t.Fatalf("resp=%+v", resp)
	}

	// Window-only updates carry the window alone.
	if _, err := client2.Runtime.SetIdleConfig(ctx, testRuntimeID, IdleConfig{IdlePauseSeconds: Ptr(43200)}); err != nil {
		t.Fatal(err)
	}
	if idleBody["idle_pause_seconds"] != float64(43200) {
		t.Fatalf("window body=%v", idleBody)
	}
	if _, ok := idleBody["auto_pause"]; ok {
		t.Fatalf("absent auto_pause serialized: %v", idleBody)
	}

	// An all-nil config fails client-side before any wire traffic.
	if _, err := client2.Runtime.SetIdleConfig(ctx, testRuntimeID, IdleConfig{}); err == nil {
		t.Fatal("all-nil idle config accepted")
	}
	// Bad runtime ids fail validation exactly like every other runtime method.
	if _, err := client2.Runtime.SetIdleConfig(ctx, "not-a-uuid", IdleConfig{AutoPause: Ptr(true)}); err == nil {
		t.Fatal("bad runtime id accepted")
	}
}

func TestRuntimeInfoDecodesIdleFields(t *testing.T) {
	ctx := context.Background()
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{
			"runtime_id": testRuntimeID, "status": "paused",
			"auto_pause": true, "idle_pause_seconds": 900, "idle_paused": true,
		})
	})
	defer closeServer()
	info, err := client.Runtime.Get(ctx, testRuntimeID)
	if err != nil {
		t.Fatal(err)
	}
	if !info.AutoPause || info.IdlePauseSeconds != 900 || !info.IdlePaused {
		t.Fatalf("info=%+v", info)
	}
	// Older payloads without the fields decode to zero values, never errors.
	client2, close2 := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{"runtime_id": testRuntimeID, "status": "running"})
	})
	defer close2()
	bare, err := client2.Runtime.Get(ctx, testRuntimeID)
	if err != nil {
		t.Fatal(err)
	}
	if bare.AutoPause || bare.IdlePauseSeconds != 0 || bare.IdlePaused {
		t.Fatalf("bare info=%+v", bare)
	}
}
