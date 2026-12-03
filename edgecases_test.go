package gravixlayer

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestClientOptionsErrorHelpersAndEndpoint(t *testing.T) {
	c, err := NewClient(WithAPIKey("k"),
		WithBaseURL("https://api.example.test/base"),
		WithCloud("cloud"), WithRegion("region"), WithTimeout(time.Second), WithMaxRetries(0),
		WithHeader("X-Test", "a"), WithHTTPClient(http.DefaultClient), WithTransport(http.DefaultTransport),
	)
	if err != nil {
		t.Fatal(err)
	}
	if c.cloud != "cloud" || c.region != "region" || c.timeout != time.Second || c.maxRetries != 0 {
		t.Fatalf("client=%+v", c)
	}
	got, err := c.endpoint("v1/agents", "runtime/x?y=z")
	if err != nil || got != "https://api.example.test/base/v1/agents/runtime/x?y=z" {
		t.Fatalf("endpoint=%q err=%v", got, err)
	}
	if _, err := NewClient(WithAPIKey("")); err == nil {
		t.Fatal("empty key accepted")
	}
	t.Setenv("GRAVIXLAYER_API_KEY", "env-key")
	t.Setenv("GRAVIXLAYER_BASE_URL", "https://env.example")
	t.Setenv("GRAVIXLAYER_CLOUD", "env-cloud")
	t.Setenv("GRAVIXLAYER_REGION", "env-region")
	ec, err := NewClient()
	if err != nil {
		t.Fatal(err)
	}
	if ec.apiKey != "env-key" || ec.cloud != "env-cloud" || ec.region != "env-region" || ec.baseURL.String() != "https://env.example" {
		t.Fatalf("env client=%+v", ec)
	}

	e := errorFromResponse(400, []byte(`{"error":{"message":"nested"},"code":"bad"}`), http.Header{"X-Request-ID": {"r"}})
	if e.Kind != ErrorKindBadRequest || e.Message != "nested" || e.Code != "bad" || e.RequestID != "r" || e.Error() != "nested" || e.Unwrap() != nil {
		t.Fatalf("error=%+v", e)
	}
	e = errorFromResponse(401, []byte(`{"message":"secret"}`), nil)
	if e.Message != "Authentication failed." || !IsKind(e, ErrorKindAuthentication) {
		t.Fatalf("auth=%+v", e)
	}
	e = errorFromResponse(429, []byte("rate"), http.Header{"Retry-After": {"2"}})
	if sec, ok := e.RetryAfterSeconds(); !ok || sec != 2 {
		t.Fatalf("retry after=%v %v", sec, ok)
	}
	if IsKind(fmt.Errorf("wrap: %w", e), ErrorKindRateLimit) != true {
		t.Fatal("IsKind unwrap failed")
	}
	if got := errorMessage("", nil); got != "Request failed." {
		t.Fatal(got)
	}
	if got := stringField(map[string]any{"message": " x "}); got != "x" {
		t.Fatal(got)
	}
	var nilErr *Error
	if nilErr.Error() != "" {
		t.Fatal("nil error message")
	}
	if !errors.Is(connectionError(context.Canceled), context.Canceled) || !IsKind(connectionError(context.Canceled), ErrorKindAbort) {
		t.Fatal("cancel classification")
	}
	if !IsKind(connectionError(context.DeadlineExceeded), ErrorKindTimeout) {
		t.Fatal("deadline classification")
	}
}

func TestValidationAndSerializationEdges(t *testing.T) {
	for _, id := range []string{"", "x", strings.Repeat("0", 36)} {
		if err := validateRuntimeID(id); err == nil {
			t.Errorf("accepted runtime id %q", id)
		}
	}
	for _, p := range []string{"", "a/../../x", "../x", "/a\x00b"} {
		if err := validateRemotePath(p); err == nil {
			t.Errorf("accepted path %q", p)
		}
	}
	if err := validateRemotePath("/workspace/x"); err != nil {
		t.Fatal(err)
	}
	if err := validatePort(0); err == nil {
		t.Fatal("port zero accepted")
	}
	if err := validatePort(8000); err != nil {
		t.Fatal(err)
	}

	for input, want := range map[string]string{"openai": "openai-agents", "claude_agent_sdk": "anthropic", "strands-agents": "strands", "custom": "custom"} {
		got, err := normalizeFramework(input)
		if err != nil || got != want {
			t.Errorf("framework %q=%q err=%v want %q", input, got, err, want)
		}
	}
	if _, err := normalizeFramework("a2a"); !IsKind(err, ErrorKindInvalidArgument) {
		t.Errorf("a2a framework err=%v", err)
	}
	cfg, err := serializeAgentBuildConfig(AgentBuildConfig{Name: "n", Description: "d", Entrypoint: "main:app", PythonVersion: "3.12", Framework: "openai", Ports: []int{1}, VCPUCount: 2, MemoryMB: 512, DiskMB: 1024, Environment: map[string]string{"A": "B"}, StartCmd: "run", StartUser: "u", ReadyCmd: "ok", ReadyTimeoutSeconds: 3, Tags: map[string]string{"x": "y"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"name", "description", "entrypoint", "python_version", "framework", "ports", "vcpu_count", "memory_mb", "disk_mb", "environment", "start_cmd", "start_user", "ready_cmd", "ready_timeout_secs", "tags"} {
		if _, ok := cfg[key]; !ok {
			t.Errorf("missing build key %s", key)
		}
	}
	dep, err := serializeAgentDeploy("tpl", AgentDeployConfig{Framework: "claude", EntryPoint: "e", HTTPPort: 1, A2APort: 2, MCPPort: 3, Protocols: []string{"http"}, IsPublic: true, Environment: map[string]string{"A": "B"}, TimeoutSeconds: 4, AgentCard: map[string]any{"x": 1}})
	if err != nil {
		t.Fatal(err)
	}
	if dep["template_id"] != "tpl" || dep["framework"] != "anthropic" || dep["is_public"] != true {
		t.Fatalf("deploy=%v", dep)
	}

	for i, tc := range []struct {
		pid  any
		want bool
	}{{float64(2), true}, {json.Number("3"), true}, {" 4 ", true}, {"0", false}, {"", false}, {true, false}} {
		if got := positivePID(tc.pid); (got != nil) != tc.want {
			t.Errorf("pid case %d got=%v", i, got)
		}
	}
}

func TestAgentSourceArchiveAndValidation(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.py"), []byte("print(1)"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "node_modules", "x.js"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	files, err := readProjectDirectory(root)
	if err != nil || len(files) != 1 || files[0].Name != "main.py" || files[0].Mode != 0o755 {
		t.Fatalf("files=%+v err=%v", files, err)
	}
	if _, err := readAgentSource(AgentSource{Files: []AgentFile{{Name: "../x"}}}); err == nil {
		t.Fatal("invalid archive name accepted")
	}
	archive, err := createTarGz(files)
	if err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	hdr, err := tr.Next()
	if err != nil || hdr.Name != "main.py" || hdr.Mode != 0o755 {
		t.Fatalf("tar hdr=%+v err=%v", hdr, err)
	}
	body, ct, err := multipartArchive(map[string]any{"name": "n"}, archive)
	if err != nil || !strings.Contains(ct, "multipart/form-data") || !bytes.Contains(body, []byte("metadata")) {
		t.Fatalf("multipart ct=%q err=%v", ct, err)
	}

	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) { writeJSON(t, w, 500, map[string]any{"message": "no"}) })
	defer closeServer()
	if _, err := client.Agents.Deploy(context.Background(), DeployAgentOptions{}); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("deploy err=%v", err)
	}
	if _, err := client.Agents.Deploy(context.Background(), DeployAgentOptions{TemplateID: "t", Source: AgentSource{Files: []AgentFile{{Name: "x"}}}}); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("deploy both err=%v", err)
	}
	if _, err := client.Agents.GetBuildStatus(context.Background(), ""); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatal(err)
	}
	if _, err := client.Agents.Get(context.Background(), ""); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatal(err)
	}
	if _, err := client.Agents.Build(context.Background(), AgentSource{}, BuildAgentOptions{}); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatal(err)
	}
}

func TestStorageAndPolicyValidationEdges(t *testing.T) {
	ctx := context.Background()
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) { writeJSON(t, w, 500, map[string]any{"message": "no"}) })
	defer closeServer()
	valid := MountInput{Kind: "git", Path: "/mnt/repo", URL: "https://example.com/r.git", Depth: Ptr(1), RefreshSeconds: Ptr(2), CredentialProvider: "p", CredentialSecret: "s"}
	body, err := valid.body()
	if err != nil || body["git_ref"] != nil || body["refresh_seconds"] != 2 || body["credential_provider"] != "p" {
		t.Fatalf("mount body=%v err=%v", body, err)
	}
	invalidMounts := []MountInput{
		{Path: "/mnt/x"}, {Kind: "x", Path: "/mnt/x"}, {Kind: "git", Path: "/mnt/x", URL: "http://x"}, {Kind: "git", Path: "/mnt/x/", URL: "https://x"}, {Kind: "git", Path: "/mnt/x", URL: "https://x", Mode: "rw"}, {Kind: "bucket", Path: "/mnt/x"}, {Kind: "bucket", Path: "/mnt/x", Bucket: "b", URL: "https://x"}, {Kind: "git", Path: "/mnt/x", URL: "https://x", Depth: Ptr(-1)}, {Kind: "git", Path: "/mnt/x", URL: "https://x", CredentialProvider: "p"},
	}
	for i, mount := range invalidMounts {
		if _, err := mount.body(); err == nil {
			t.Errorf("invalid mount %d accepted", i)
		}
	}
	if _, err := client.Storage.Buckets.Connect(ctx, "n", "b", ConnectBucketOptions{Provider: "bad"}); err == nil {
		t.Fatal("bad provider accepted")
	}
	if _, err := client.Storage.Buckets.Connect(ctx, "n", "b", ConnectBucketOptions{Provider: "s3", Endpoint: "https://x", SecretProviderID: "p", AccessKeySecret: "a", SecretKeySecret: "s"}); err == nil {
		t.Fatal("s3 endpoint accepted")
	}
	if _, err := client.Storage.Buckets.Connect(ctx, "n", "b", ConnectBucketOptions{Provider: "s3_compatible", SecretProviderID: "p", AccessKeySecret: "a", SecretKeySecret: "s"}); err == nil {
		t.Fatal("missing compatible endpoint accepted")
	}
	if _, err := client.Storage.Buckets.Connect(ctx, "n", "b", ConnectBucketOptions{Provider: "s3_compatible", Endpoint: "https://x", AuthMode: "oidc", RoleARN: "r", ExternalID: "e"}); err == nil {
		t.Fatal("oidc non-s3 accepted")
	}
	if _, err := client.Storage.Buckets.Connect(ctx, "n", "b", ConnectBucketOptions{AuthMode: "oidc", RoleARN: "r"}); err == nil {
		t.Fatal("oidc missing external accepted")
	}
	if _, err := client.Storage.Buckets.Connect(ctx, "n", "b", ConnectBucketOptions{Prefix: "/bad", SecretProviderID: "p", AccessKeySecret: "a", SecretKeySecret: "s"}); err == nil {
		t.Fatal("bad prefix accepted")
	}

	if _, err := client.NetworkPolicies.Create(ctx, "n", CreateNetworkPolicyOptions{EgressMode: "bad"}); err == nil {
		t.Fatal("bad egress accepted")
	}
	if _, err := client.NetworkPolicies.AddRule(ctx, "p", "", AddRuleOptions{}); err == nil {
		t.Fatal("empty destination accepted")
	}
	if _, err := client.NetworkPolicies.AddRule(ctx, "p", "x", AddRuleOptions{Port: -1}); err == nil {
		t.Fatal("bad port accepted")
	}
	if _, err := client.NetworkPolicies.AddRule(ctx, "p", "x", AddRuleOptions{Protocol: "bad"}); err == nil {
		t.Fatal("bad protocol accepted")
	}
	if _, err := client.NetworkPolicies.AddRule(ctx, "", "x", AddRuleOptions{}); err == nil {
		t.Fatal("empty policy accepted")
	}
}

func TestStreamFailureSemanticsAndPIDString(t *testing.T) {
	var calls atomic.Int32
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		if strings.Contains(r.URL.RawQuery, "pid-string") {
			return
		}
		if strings.HasSuffix(r.URL.Path, "/commands/run") && r.URL.Query().Get("stream") == "true" {
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		if strings.Contains(r.URL.Path, "/commands/") && strings.HasSuffix(r.URL.Path, "/stream") {
			fmt.Fprint(w, "data: {\"type\":\"error\",\"message\":\"lost\"}\n\n")
			return
		}
		if strings.HasSuffix(r.URL.Path, "/commands/run") {
			writeJSON(t, w, 200, map[string]any{"pid": "42"})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/code/run") {
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		writeJSON(t, w, 404, map[string]any{"message": "not found"})
	})
	defer closeServer()
	ctx := context.Background()
	stream, err := client.Runtime.StreamCommand(ctx, testRuntimeID, RunCommandOptions{Command: "x"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = stream.Recv()
	stream.Close()
	if !IsKind(err, ErrorKindConnection) {
		t.Fatalf("done command err=%v", err)
	}
	cs, err := client.Runtime.StreamCode(ctx, testRuntimeID, RunCodeOptions{Code: "1"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = cs.Recv()
	cs.Close()
	if !IsKind(err, ErrorKindConnection) {
		t.Fatalf("done code err=%v", err)
	}
	h, err := client.Runtime.StartCommand(ctx, testRuntimeID, StartCommandOptions{RunCommandOptions: RunCommandOptions{Command: "x"}})
	if err != nil || h.PID == nil || *h.PID != 42 {
		t.Fatalf("handle=%+v err=%v", h, err)
	}
	_, err = h.Wait(ctx, CommandHandlers{})
	if !IsKind(err, ErrorKindConnection) || !strings.Contains(err.Error(), "lost") {
		t.Fatalf("detached err=%v", err)
	}
	h.Disconnect()
}

func TestSSEDecoderMultilineAndIDs(t *testing.T) {
	d := NewSSEDecoder(strings.NewReader(": comment\nid: 9\nretry: 100\nevent: x\ndata: one\ndata: two\n\n"))
	e, err := d.Next()
	if err != nil {
		t.Fatal(err)
	}
	if e.ID != "9" || e.Event != "x" || e.Retry != 100 || e.Data != "one\ntwo" {
		t.Fatalf("event=%+v", e)
	}
	if _, err := d.Next(); err != io.EOF {
		t.Fatalf("next err=%v", err)
	}
	var target map[string]int
	if err := decodeSSEJSON(&SSEEvent{Data: `{"x":1}`}, &target); err != nil || target["x"] != 1 {
		t.Fatalf("decode=%v err=%v", target, err)
	}
	if err := decodeSSEJSON(&SSEEvent{Data: `[DONE]`}, &target); err != io.EOF {
		t.Fatalf("done err=%v", err)
	}
}
