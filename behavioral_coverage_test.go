package gravixlayer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAgentInferenceEdgeCases(t *testing.T) {
	for input, want := range map[string]string{
		"LangChain_core[extra]>=0.3,<0.4":    "langchain-core",
		"crewai~=1.0; python_version>'3.10'": "crewai",
		"openai-agents":                      "openai-agents",
		"  ":                                 "",
	} {
		if got := dependencyName(input); got != want {
			t.Errorf("dependencyName(%q)=%q want %q", input, got, want)
		}
	}
	if got := frameworkFromDependencies(map[string]bool{"crewai": true, "langgraph": true}); got != "langgraph" {
		t.Fatalf("priority=%q", got)
	}
	if got := frameworkFromDependencies(map[string]bool{"langchain-core": true}); got != "langchain" {
		t.Fatalf("langchain fallback=%q", got)
	}
	if got := frameworkFromDependencies(map[string]bool{"fastapi": true}); got != "python" {
		t.Fatalf("python fallback=%q", got)
	}

	root := t.TempDir()
	writeProjectFile(t, root, "pyproject.toml", `dependencies = ["strands-agents"]`)
	writeProjectFile(t, root, "langgraph.json", `{invalid json`)
	inferred := inferAgentSource(root)
	if inferred.framework != "strands" || len(inferred.ports) != 0 {
		t.Fatalf("malformed graph config should not override dependencies: %+v", inferred)
	}
	writeProjectFile(t, root, "langgraph.json", `{"python_version":"3.13.1","graphs":{"other":{"path":"pkg/graph.py:graph"}}}`)
	inferred = inferAgentSource(root)
	if inferred.framework != "langgraph" || inferred.pythonVersion != "3.13" || inferred.target != "pkg/graph.py:graph" {
		t.Fatalf("graph inference=%+v", inferred)
	}

	env := parseDotEnv("\n# comment\nexport A=1\nB='two words'\nC=\"three\"\nNOVALUE\n=bad\n")
	if env["A"] != "1" || env["B"] != "two words" || env["C"] != "three" || len(env) != 3 {
		t.Fatalf("dotenv=%v", env)
	}
	if got := normalizeAgentPorts(nil); len(got) != 1 || got[0] != defaultAgentPort {
		t.Fatalf("default ports=%v", got)
	}
	if got := resolveAgentHTTPPort(0, []int{0, 9000}); got != 9000 {
		t.Fatalf("resolve port=%d", got)
	}
	if entry := autoserveEntrypoint("crewai", []int{8000}, "", nil); entry != "" {
		t.Fatalf("non-self-serving entrypoint=%q", entry)
	}
	entry := autoserveEntrypoint("langchain", []int{8000}, "ignored:target", []string{"HTTP", "http", "", "mcp"})
	if !strings.Contains(entry, "--framework langchain") || !strings.Contains(entry, "--protocols 'http,mcp'") || strings.Contains(entry, "--target") {
		t.Fatalf("langchain entrypoint=%q", entry)
	}

	empty := t.TempDir()
	files, config, err := resolveAgentBuildConfig(AgentSource{Directory: empty}, BuildAgentOptions{})
	if err == nil || len(files) != 0 || config.Framework != "" {
		t.Fatalf("empty source files=%d config=%+v err=%v", len(files), config, err)
	}
}

func TestTemplateBuilderRemainingBehavior(t *testing.T) {
	b := mustTemplateBuilderForTest("base")
	if b.Name() != "base" {
		t.Fatalf("name=%q", b.Name())
	}
	b.TemplateID("tpl-existing").Description("new description").ReadyPort(8080, 2)
	payload, err := b.Payload()
	if err != nil {
		t.Fatal(err)
	}
	if payload["template_id"] != "tpl-existing" || payload["description"] != "new description" || payload["ready_port"] != 8080 || payload["ready_timeout_secs"] != defaultReadyTimeoutSeconds {
		t.Fatalf("payload=%v", payload)
	}
	b.VCPU(0).Memory(0).Disk(0)
	payload, err = b.Payload()
	if err != nil {
		t.Fatal(err)
	}
	if payload["vcpu_count"] != 1 || payload["memory_mb"] != 1 || payload["disk_mb"] != 1 {
		t.Fatalf("minimum resources=%v", payload)
	}
	b.AddFile("/bin/x", []byte{0, 1, 2}, 0, "")
	step := b.buildSteps[len(b.buildSteps)-1]
	if step.Content != "AAEC" || step.Options != nil {
		t.Fatalf("binary copy=%+v", step)
	}
	b.ReadyPort(70000, 1)
	if _, err := b.Payload(); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("invalid ready port err=%v", err)
	}
	if _, err := TemplateBuilderPayload(42); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("invalid payload source err=%v", err)
	}
	source := map[string]any{"name": "x"}
	payloadMap, err := TemplateBuilderPayload(source)
	if err != nil {
		t.Fatal(err)
	}
	payloadMap["name"] = "changed"
	if source["name"] != "x" {
		t.Fatal("template payload must be a defensive copy")
	}
	if got := shellQuote("abcXYZ_+-./:=@%09"); got != "abcXYZ_+-./:=@%09" {
		t.Fatalf("safe quote=%q", got)
	}
	if got := shellQuote("a'b"); got != "'a'\\''b'" {
		t.Fatalf("quoted=%q", got)
	}
	if got := WaitForFileCommand("/tmp/has space"); got != "test -f '/tmp/has space'" {
		t.Fatalf("file wait=%q", got)
	}
}

func TestClientHelpersAndErrorMetadata(t *testing.T) {
	if _, err := NewClient(WithAPIKey("k"), WithTimeout(-time.Second)); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("negative timeout err=%v", err)
	}
	if _, err := NewClient(WithAPIKey("k"), WithMaxRetries(-1)); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("negative retries err=%v", err)
	}
	if _, err := NewClient(WithAPIKey("k"), WithHTTPClient(nil)); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("nil client err=%v", err)
	}
	if _, err := NewClient(WithAPIKey("k"), WithTransport(nil)); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("nil transport err=%v", err)
	}
	if _, err := NewClient(WithAPIKey("k"), WithHeader(" ", "x")); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("empty header err=%v", err)
	}
	if _, err := normalizeBaseURL("ftp://example.com"); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("scheme err=%v", err)
	}
	u, err := normalizeBaseURL("https://example.com/api/?x=1#frag")
	if err != nil || u.Path != "/api" || u.RawQuery != "" || u.Fragment != "" {
		t.Fatalf("normalized=%v err=%v", u, err)
	}

	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) { writeJSON(t, w, 200, map[string]any{}) })
	defer closeServer()
	endpoint, err := client.endpoint("v1/agents", "runtime?limit=1")
	if err != nil || !strings.HasSuffix(endpoint, "/v1/agents/runtime?limit=1") {
		t.Fatalf("endpoint=%q err=%v", endpoint, err)
	}
	endpoint, err = client.endpoint("", "?a=b")
	if err != nil || !strings.Contains(endpoint, "?a=b") {
		t.Fatalf("query endpoint=%q err=%v", endpoint, err)
	}

	e := &Error{Headers: map[string]string{"retry-after": "2.5"}}
	if seconds, ok := e.RetryAfterSeconds(); !ok || seconds != 2.5 {
		t.Fatalf("retry seconds=%v %v", seconds, ok)
	}
	e.Headers["retry-after"] = time.Now().Add(time.Second).UTC().Format(http.TimeFormat)
	if seconds, ok := e.RetryAfterSeconds(); !ok || seconds < 0 || seconds > 1.1 {
		t.Fatalf("retry date=%v %v", seconds, ok)
	}
	e.Headers["retry-after"] = "not-a-date"
	if _, ok := e.RetryAfterSeconds(); ok {
		t.Fatal("invalid retry-after accepted")
	}
	if d := retryDelay(&Error{Headers: map[string]string{"retry-after-ms": "1"}}, 1); d != time.Millisecond {
		t.Fatalf("retry ms=%s", d)
	}
	if d := retryDelay(errors.New("x"), 2); d < 2*time.Second || d >= 3*time.Second {
		t.Fatalf("retry exponential jitter=%s", d)
	}

	var execErr ExecutionError
	if err := json.Unmarshal([]byte(`"plain failure"`), &execErr); err != nil || execErr.Value != "plain failure" {
		t.Fatalf("execution error=%+v err=%v", execErr, err)
	}
	if err := json.Unmarshal([]byte(`{"name":"E","value":"v","traceback":"t"}`), &execErr); err != nil || execErr.Name != "E" {
		t.Fatalf("structured execution error=%+v err=%v", execErr, err)
	}
}

func TestRuntimeCreatePayloadAndListFallback(t *testing.T) {
	var body map[string]any
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			body = decodeBody(t, r)
			writeJSON(t, w, 200, map[string]any{"runtime_id": testRuntimeID, "status": "running"})
			return
		}
		writeJSON(t, w, 200, map[string]any{"runtimes": []any{map[string]any{"runtime_id": testRuntimeID, "status": "running"}}})
	})
	defer closeServer()
	internet := false
	timeout := 10
	mounts := []MountInput{{Kind: "bucket", Bucket: "bucket", Path: "/data", Mode: "ro"}}
	created, err := client.Runtime.Create(context.Background(), CreateRuntimeOptions{
		Template: "custom", TimeoutSeconds: &timeout, EnvVars: map[string]string{"A": "B"}, Metadata: map[string]any{"team": "x"}, InternetAccess: &internet,
		Providers: []string{"secrets"}, NetworkPolicyIDs: []string{"policy"}, Mounts: mounts,
	})
	if err != nil || created.RuntimeID != testRuntimeID {
		t.Fatalf("created=%+v err=%v", created, err)
	}
	for key, want := range map[string]any{"template": "custom", "timeout": float64(10), "internet_access": false} {
		if body[key] != want {
			t.Errorf("body[%s]=%v want %v (body %v)", key, body[key], want, body)
		}
	}
	if len(body["mounts"].([]any)) != 1 || body["env_vars"].(map[string]any)["A"] != "B" {
		t.Fatalf("body=%v", body)
	}
	list, err := client.Runtime.List(context.Background(), 0, -1)
	if err != nil || list.Total != 1 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	badTimeout := 0
	if _, err := client.Runtime.Create(context.Background(), CreateRuntimeOptions{TimeoutSeconds: &badTimeout}); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("bad timeout err=%v", err)
	}
	if _, err := client.Runtime.Create(context.Background(), CreateRuntimeOptions{Template: "custom", Snapshot: "snap"}); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("conflict err=%v", err)
	}
	manyMounts := make([]MountInput, 9)
	if _, err := client.Runtime.Create(context.Background(), CreateRuntimeOptions{Mounts: manyMounts}); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("mount limit err=%v", err)
	}
}

func TestFileReadAndParsingFallbacks(t *testing.T) {
	ctx := context.Background()
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/files/read") {
			body := decodeBody(t, r)
			if body["offset"] != nil {
				writeJSON(t, w, 200, map[string]any{"content_base64": "AAEC"})
			} else {
				writeJSON(t, w, 200, map[string]any{"content": "abcde"})
			}
			return
		}
		writeJSON(t, w, 200, map[string]any{})
	})
	defer closeServer()
	text, err := client.Runtime.Files.Read(ctx, testRuntimeID, "/workspace/a", 0, 0)
	if err != nil || text.Size != 5 {
		t.Fatalf("text size=%+v err=%v", text, err)
	}
	binary, err := client.Runtime.Files.Read(ctx, testRuntimeID, "/workspace/a", 1, 2)
	if err != nil || binary.Size != 3 {
		t.Fatalf("binary size=%+v err=%v", binary, err)
	}
	for _, args := range [][2]int64{{-1, 0}, {0, -1}} {
		if _, err := client.Runtime.Files.Read(ctx, testRuntimeID, "/workspace/a", args[0], args[1]); !IsKind(err, ErrorKindInvalidArgument) {
			t.Fatalf("range err=%v", err)
		}
	}

	if got := parseFirstUploadedFile([]byte(`not-json`), "/p", "n", 7); got.Size != 7 || got.Path != "/p" {
		t.Fatalf("malformed upload parse=%+v", got)
	}
	if got := parseFirstUploadedFile([]byte(`[{"path":"/x","name":"x","type":"file","size":2}]`), "/p", "n", 7); got.Path != "/x" || got.Size != 2 {
		t.Fatalf("array upload parse=%+v", got)
	}
	if got := parseFirstUploadedFile([]byte(`{"files":[{"path":"/y","name":"y","type":"file","size":3}]}`), "/p", "n", 7); got.Path != "/y" || got.Size != 3 {
		t.Fatalf("wrapped upload parse=%+v", got)
	}
}

func TestHTTPErrorPropagationAcrossResources(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-ID", "req-test")
		writeJSON(t, w, 500, map[string]any{"message": "upstream failed", "code": "failed"})
	}))
	defer server.Close()
	client, err := NewClient(WithAPIKey("k"), WithBaseURL(server.URL), WithMaxRetries(0))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	assertServerError := func(name string, err error) {
		t.Helper()
		var apiErr *Error
		if !errors.As(err, &apiErr) || apiErr.Kind != ErrorKindServer || apiErr.Status != 500 || apiErr.RequestID != "req-test" || apiErr.Code != "failed" {
			t.Errorf("%s error=%v", name, err)
		}
	}

	calls := map[string]func() error{
		"runtime get":     func() error { _, e := client.Runtime.Get(ctx, testRuntimeID); return e },
		"runtime kill":    func() error { _, e := client.Runtime.Kill(ctx, testRuntimeID); return e },
		"runtime pause":   func() error { return client.Runtime.Pause(ctx, testRuntimeID) },
		"runtime resume":  func() error { return client.Runtime.Resume(ctx, testRuntimeID) },
		"runtime metrics": func() error { _, e := client.Runtime.Metrics(ctx, testRuntimeID); return e },
		"runtime ssh":     func() error { _, e := client.Runtime.EnableSSH(ctx, testRuntimeID, false); return e },
		"file read":       func() error { _, e := client.Runtime.Files.Read(ctx, testRuntimeID, "/a", 0, 0); return e },
		"file write": func() error {
			_, e := client.Runtime.Files.Write(ctx, testRuntimeID, "/a", "x", WriteFileOptions{})
			return e
		},
		"file delete": func() error { _, e := client.Runtime.Files.Delete(ctx, testRuntimeID, "/a", false); return e },
		"file list":   func() error { _, e := client.Runtime.Files.List(ctx, testRuntimeID, "/"); return e },
		"pty create":  func() error { _, e := client.Runtime.PTY.Create(ctx, testRuntimeID, CreatePtyOptions{}); return e },
		"pty input":   func() error { _, e := client.Runtime.PTY.SendText(ctx, testRuntimeID, "s", "x"); return e },
		"git status":  func() error { _, e := client.Runtime.Git.Status(ctx, testRuntimeID, "/repo"); return e },
		"services publish": func() error {
			_, e := client.Runtime.Services.Publish(ctx, testRuntimeID, 80, PublishOptions{})
			return e
		},
		"browser open":      func() error { _, e := client.Runtime.Browser.Open(ctx, testRuntimeID, BrowserOpenOptions{}); return e },
		"display windows":   func() error { _, e := client.Runtime.Display.Windows(ctx, testRuntimeID, ""); return e },
		"desktop status":    func() error { _, e := client.Runtime.Desktop.Components(ctx, testRuntimeID); return e },
		"templates list":    func() error { _, e := client.Templates.List(ctx, ListTemplatesOptions{Limit: 1}); return e },
		"snapshots list":    func() error { _, e := client.Snapshots.List(ctx, ListSnapshotsOptions{Limit: 1}); return e },
		"agents get":        func() error { _, e := client.Agents.Get(ctx, "agent"); return e },
		"provider get":      func() error { _, e := client.Identity.Providers.Get(ctx, "provider"); return e },
		"network policy":    func() error { _, e := client.NetworkPolicies.Get(ctx, "policy", true); return e },
		"bucket get":        func() error { _, e := client.Storage.Buckets.Get(ctx, "bucket"); return e },
		"mount list":        func() error { _, e := client.Runtime.Mounts.List(ctx, testRuntimeID); return e },
		"command reconnect": func() error { _, e := client.Runtime.Commands.Get(ctx, testRuntimeID, 1); return e },
	}
	for name, call := range calls {
		assertServerError(name, call())
	}
}

func TestArchiveExcludesSecretAndVolatileFiles(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "app.py", "print('ok')\n")
	writeProjectFile(t, root, ".env", "SECRET=x\n")
	writeProjectFile(t, root, ".env.local", "SECRET=x\n")
	writeProjectFile(t, root, "node_modules/pkg/index.js", "x")
	writeProjectFile(t, root, "__pycache__/x.pyc", "x")
	writeProjectFile(t, root, ".git/config", "x")
	writeProjectFile(t, root, "venv/bin/python", "x")
	writeProjectFile(t, root, ".DS_Store", "x")
	writeProjectFile(t, root, ".envrc", "x")
	writeProjectFile(t, root, ".env.production", "x")
	writeProjectFile(t, root, "pkg.egg-info/PKG-INFO", "x")
	writeProjectFile(t, root, "dist/out.js", "x")
	writeProjectFile(t, root, "build/out.o", "x")
	writeProjectFile(t, root, ".pytest_cache/v", "x")
	files, err := readProjectDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Name != "app.py" {
		names := make([]string, len(files))
		for i, file := range files {
			names[i] = file.Name
		}
		t.Fatalf("archived names=%v", names)
	}
}

func TestBrowserDirectMethodsValidateIdentifiersBeforeNetwork(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		writeJSON(t, w, 500, map[string]any{"message": "unexpected"})
	})
	defer closeServer()
	ctx := context.Background()
	browser := client.Runtime.Browser
	cases := map[string]error{}
	_, cases["list runtime"] = browser.List(ctx, "")
	_, cases["download runtime"] = browser.Download(ctx, "", "browser", "download", BrowserDownloadGetOptions{})
	_, cases["download browser"] = browser.Download(ctx, testRuntimeID, "", "download", BrowserDownloadGetOptions{})
	_, cases["download id"] = browser.Download(ctx, testRuntimeID, "browser", "", BrowserDownloadGetOptions{})
	_, cases["delete download id"] = browser.DeleteDownload(ctx, testRuntimeID, "browser", "", false)
	_, cases["events runtime"] = browser.Events(ctx, "", "browser", 0, "", 0)
	_, cases["events browser"] = browser.Events(ctx, testRuntimeID, "", 0, "", 0)
	_, cases["contexts browser"] = browser.Contexts(ctx, testRuntimeID, "")
	cases["context delete id"] = browser.ContextDelete(ctx, testRuntimeID, "browser", "")
	cases["raw runtime"] = browser.Raw(ctx, http.MethodGet, "", "browser", "/status", nil, nil)
	for name, err := range cases {
		if !IsKind(err, ErrorKindInvalidArgument) {
			t.Errorf("%s err=%v", name, err)
		}
	}
}

func TestNetworkPolicyValidationAndSystemDefaultFiltering(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{"policies": []any{
			map[string]any{"id": "system", "name": "System Default", "is_system": true, "is_default": true},
			map[string]any{"id": "user", "name": "user policy"},
		}, "total": 2})
	})
	defer closeServer()
	ctx := context.Background()
	if _, err := client.NetworkPolicies.List(ctx, ListNetworkPoliciesOptions{Limit: 101}); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("limit err=%v", err)
	}
	if _, err := client.NetworkPolicies.List(ctx, ListNetworkPoliciesOptions{Offset: -1}); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("offset err=%v", err)
	}
	badPort := 65536
	if _, err := client.NetworkPolicies.UpdateRule(ctx, "policy", "rule", UpdateRuleOptions{Port: &badPort}); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("update rule port err=%v", err)
	}
	if _, err := client.NetworkPolicies.UpdateRule(ctx, "", "rule", UpdateRuleOptions{}); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("update rule policy err=%v", err)
	}
	if _, err := client.NetworkPolicies.AddRule(ctx, "", "example.com", AddRuleOptions{}); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("add rule policy err=%v", err)
	}
	visible, err := client.NetworkPolicies.ListForRuntime(ctx, testRuntimeID, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(visible.Policies) != 1 || visible.Policies[0].ID != "user" || visible.Total != 1 {
		t.Fatalf("filtered=%+v", visible)
	}
	all, err := client.NetworkPolicies.ListForRuntime(ctx, testRuntimeID, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Policies) != 2 || all.Total != 2 {
		t.Fatalf("unfiltered=%+v", all)
	}
}

func TestControlPlaneResourceIDsValidateBeforeNetwork(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		writeJSON(t, w, 500, map[string]any{"message": "unexpected"})
	})
	defer closeServer()
	ctx := context.Background()
	providers := client.Identity.Providers
	policies := client.NetworkPolicies
	cases := map[string]error{}
	_, cases["update secret provider"] = providers.UpdateSecret(ctx, "", "secret", UpdateSecretOptions{})
	_, cases["update secret id"] = providers.UpdateSecret(ctx, "provider", "", UpdateSecretOptions{})
	_, cases["delete secret provider"] = providers.DeleteSecret(ctx, "", "secret", "")
	_, cases["delete secret id"] = providers.DeleteSecret(ctx, "provider", "", "")
	_, cases["attach provider"] = providers.Attach(ctx, "", testRuntimeID, "")
	_, cases["detach provider"] = providers.Detach(ctx, "", testRuntimeID, "")
	_, cases["update policy"] = policies.Update(ctx, "", UpdateNetworkPolicyOptions{})
	_, cases["delete policy"] = policies.Delete(ctx, "", "")
	_, cases["list rules policy"] = policies.ListRules(ctx, "")
	_, cases["delete rule policy"] = policies.DeleteRule(ctx, "", "rule", "")
	_, cases["delete rule id"] = policies.DeleteRule(ctx, "policy", "", "")
	_, cases["attach policy"] = policies.Attach(ctx, "", testRuntimeID, "")
	_, cases["detach policy"] = policies.Detach(ctx, "", testRuntimeID, "")
	for name, err := range cases {
		if !IsKind(err, ErrorKindInvalidArgument) {
			t.Errorf("%s err=%v", name, err)
		}
	}
}

func TestPublicInputHardeningAndPositivePID(t *testing.T) {
	if _, err := NewClient(WithAPIKey("key"), WithBaseURL("https://user:password@example.com")); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("userinfo base URL err=%v", err)
	}
	if pid := positivePID(float64(1.5)); pid != nil {
		t.Fatalf("fractional pid=%v", *pid)
	}
	if pid := positivePID(float64(2)); pid == nil || *pid != 2 {
		t.Fatalf("integer pid=%v", pid)
	}
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		writeJSON(t, w, 500, map[string]any{"message": "unexpected"})
	})
	defer closeServer()
	if _, err := client.Runtime.Files.Download(context.Background(), testRuntimeID, "/x", -1, 0); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("download offset err=%v", err)
	}
	if _, err := client.Runtime.Files.Download(context.Background(), testRuntimeID, "/x", 0, -1); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("download length err=%v", err)
	}
}

func TestPtyReconnectDoesNotLetDetachedConsumerClobberNewStream(t *testing.T) {
	var streamCount atomic.Int32
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/pty/s/stream") {
			writeJSON(t, w, 200, map[string]any{"session_id": "s", "status": "running"})
			return
		}
		streamCount.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-r.Context().Done()
	})
	defer closeServer()
	ctx := context.Background()
	handle, err := client.Runtime.PTY.Handle(testRuntimeID, "s")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 12; i++ {
		if err := handle.Connect(ctx, PtyHandleCallbacks{}); err != nil {
			t.Fatal(err)
		}
		handle.Disconnect()
		if err := handle.Connect(ctx, PtyHandleCallbacks{}); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) && streamCount.Load() < 24 {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	if !handle.IsConnected() {
		t.Fatal("detached consumer clobbered the active reconnection")
	}
	handle.Disconnect()
}

func TestPtyKillFailureKeepsAttachment(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/pty/s/stream"):
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			<-r.Context().Done()
		case strings.HasSuffix(r.URL.Path, "/pty/s") && r.Method == http.MethodDelete:
			writeJSON(t, w, 500, map[string]any{"message": "kill failed"})
		default:
			writeJSON(t, w, 200, map[string]any{"session_id": "s", "status": "running"})
		}
	})
	defer closeServer()
	handle, err := client.Runtime.PTY.Handle(testRuntimeID, "s")
	if err != nil {
		t.Fatal(err)
	}
	if err := handle.Connect(context.Background(), PtyHandleCallbacks{}); err != nil {
		t.Fatal(err)
	}
	if _, err := handle.Kill(context.Background()); !IsKind(err, ErrorKindServer) {
		t.Fatalf("kill err=%v", err)
	}
	if !handle.IsConnected() {
		t.Fatal("failed kill detached the stream")
	}
	handle.Disconnect()
}

func TestPtyOperationFalseSuccessIsNotUpgraded(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{"success": false})
	})
	defer closeServer()
	ctx := context.Background()
	if ok, err := client.Runtime.PTY.Resize(ctx, testRuntimeID, "s", 80, 24); err != nil || ok {
		t.Fatalf("resize ok=%v err=%v", ok, err)
	}
	if ok, err := client.Runtime.PTY.Signal(ctx, testRuntimeID, "s", "TERM"); err != nil || ok {
		t.Fatalf("signal ok=%v err=%v", ok, err)
	}
}

func TestEnableSSHPreservesExplicitDisabledWireState(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{"enabled": false})
	})
	defer closeServer()
	info, err := client.Runtime.EnableSSH(context.Background(), testRuntimeID, false)
	if err != nil {
		t.Fatal(err)
	}
	if info.Enabled {
		t.Fatalf("explicit disabled state was upgraded: %+v", info)
	}
	if info.RuntimeID != testRuntimeID {
		t.Fatalf("runtime id=%q", info.RuntimeID)
	}
}

func TestRetryDelayPrecedenceAndOverflowSafety(t *testing.T) {
	err := &Error{Headers: map[string]string{"retry-after": "30", "retry-after-ms": "1"}}
	if got := retryDelay(err, 1); got != time.Millisecond {
		t.Fatalf("retry-after-ms precedence got=%s", got)
	}
	huge := &Error{Headers: map[string]string{"retry-after": "1e100"}}
	if got := retryDelay(huge, 1); got != maxRetryAfter {
		t.Fatalf("huge retry-after got=%s", got)
	}
	if got := clampRetryDuration(math.Inf(1), time.Second); got != maxRetryAfter {
		t.Fatalf("infinite retry-after got=%s", got)
	}
	if got := retryDelay(errors.New("x"), 1000); got < 32*time.Second || got >= 33*time.Second {
		t.Fatalf("capped backoff got=%s", got)
	}
}

func TestPtyOutputBufferIsStrictlyBounded(t *testing.T) {
	handle := &PtyHandle{}
	oversized := bytes.Repeat([]byte("x"), ptyBufferLimitBytes+10)
	handle.append(oversized)
	if got := len(handle.Output()); got != ptyBufferLimitBytes {
		t.Fatalf("buffer len=%d", got)
	}
	handle.append([]byte("tail"))
	if got := len(handle.Output()); got > ptyBufferLimitBytes {
		t.Fatalf("buffer len after append=%d", got)
	}
}

func TestBrowserPDFWireDefaultsAndTypedResponse(t *testing.T) {
	var body map[string]any
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		writeJSON(t, w, 200, map[string]any{"data": "pdf-bytes", "format": "pdf"})
	})
	defer closeServer()
	printed := false
	result, err := client.Runtime.Browser.PDF(context.Background(), testRuntimeID, "browser-1", "target-1", BrowserPDFOptions{PrintBackground: &printed})
	if err != nil {
		t.Fatal(err)
	}
	if result.Data != "pdf-bytes" || result.Format != "pdf" {
		t.Fatalf("result=%+v", result)
	}
	for _, key := range []string{"landscape", "print_background", "page_ranges", "paper_width_in", "paper_height_in", "margin_top_in", "margin_bottom_in", "margin_left_in", "margin_right_in"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("missing %s in %#v", key, body)
		}
	}
	if body["print_background"] != false {
		t.Fatalf("explicit print_background false lost: %#v", body)
	}
}

func TestBrowserRawRejectsTraversal(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) { writeJSON(t, w, 200, map[string]any{}) })
	defer closeServer()
	err := client.Runtime.Browser.Raw(context.Background(), http.MethodGet, testRuntimeID, "browser-1", "/../status", nil, nil)
	if !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("err=%v", err)
	}
}

func TestCommandTimeoutAndPIDOverflowValidation(t *testing.T) {
	tooLarge := int(^uint(0)>>1)/1000 + 1
	if err := validateCommandTimeoutSeconds(tooLarge); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("oversized timeout err=%v", err)
	}
	if got := positivePID(math.MaxFloat64); got != nil {
		t.Fatalf("oversized float pid=%d", *got)
	}
	if got := positivePID(json.Number("9223372036854775808")); got != nil {
		t.Fatalf("overflowing numeric pid=%d", *got)
	}
}
