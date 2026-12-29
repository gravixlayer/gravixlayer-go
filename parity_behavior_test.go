package gravixlayer

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCommandWaitAndRuntimeTemplateAliases(t *testing.T) {
	baseMock := runtimeMock(t)
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/agents/template" && r.Method == http.MethodGet {
			writeJSON(t, w, 200, map[string]any{"templates": []any{}, "limit": 100, "offset": 0})
			return
		}
		baseMock(w, r)
	})
	defer closeServer()
	ctx := context.Background()
	var stderr strings.Builder
	var exit = -1
	result, err := client.Runtime.Commands.Wait(ctx, testRuntimeID, 42, CommandHandlers{
		OnStderr: func(s string) { stderr.WriteString(s) },
		OnExit:   func(code int) { exit = code },
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.ExitCode != 1 || !result.TimedOut || result.Success || result.Stderr != "bye" || stderr.String() != "bye" || exit != 1 {
		t.Fatalf("result=%+v stderr=%q exit=%d", result, stderr.String(), exit)
	}
	if _, err := client.Runtime.Commands.Kill(ctx, testRuntimeID, 42, "USR1"); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("invalid signal err=%v", err)
	}
	if templates, err := client.Runtime.Templates.List(ctx, 0, 0); err != nil {
		t.Fatalf("runtime templates: %v", err)
	} else if templates == nil {
		t.Fatal("nil templates")
	}
	if client.Runtime.Mounts == nil {
		t.Fatal("runtime mounts alias missing")
	}
}

func TestServiceHandleOriginTokenAndJSON(t *testing.T) {
	ctx := context.Background()
	var sawToken, sawPath atomic.Value
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawToken.Store(r.Header.Get("X-Gravix-Web-Service-Token"))
		sawPath.Store(r.URL.Path)
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/echo") {
			var in map[string]any
			_ = json.NewDecoder(r.Body).Decode(&in)
			writeJSON(t, w, 200, map[string]any{"ok": true, "input": in["x"]})
			return
		}
		writeJSON(t, w, 200, map[string]any{"ok": true})
	}))
	defer service.Close()

	control := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/services") || r.Method != http.MethodPost {
			t.Errorf("unexpected control request %s %s", r.Method, r.URL.Path)
		}
		writeJSON(t, w, 200, map[string]any{"runtime_id": testRuntimeID, "port": 8000, "service_url": service.URL + "/prefix", "url": service.URL + "/prefix", "token": "service-token"})
	})
	client, closeServer := testClient(t, control)
	defer closeServer()
	handle, err := client.Runtime.Services.Connect(ctx, testRuntimeID, 8000, PublishOptions{})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := handle.Get(ctx, "/health", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if sawToken.Load() != "service-token" || sawPath.Load() != "/prefix/health" {
		t.Fatalf("token=%v path=%v", sawToken.Load(), sawPath.Load())
	}
	var out struct {
		OK    bool `json:"ok"`
		Input int  `json:"input"`
	}
	if err := handle.PostJSON(ctx, "echo", map[string]any{"x": 7}, &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK || out.Input != 7 {
		t.Fatalf("out=%+v", out)
	}
	for name, call := range map[string]func() (*http.Response, error){
		"put":    func() (*http.Response, error) { return handle.Put(ctx, "x", nil, nil) },
		"patch":  func() (*http.Response, error) { return handle.Patch(ctx, "x", nil, nil) },
		"delete": func() (*http.Response, error) { return handle.Delete(ctx, "x", nil) },
	} {
		response, err := call()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		_ = response.Body.Close()
	}
	if _, err := handle.Get(ctx, "https://evil.example/steal", nil); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("cross-origin err=%v", err)
	}
	req, err := http.NewRequest(http.MethodGet, "http://evil.example/", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := handle.Do(req); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("raw cross-origin err=%v", err)
	}
}

func TestPtyHandleBuffersAndWaits(t *testing.T) {
	client, closeServer := testClient(t, filesMock(t))
	defer closeServer()
	ctx := context.Background()
	handle, err := client.Runtime.PTY.Handle(testRuntimeID, "s")
	if err != nil {
		t.Fatal(err)
	}
	var callbackData strings.Builder
	exited := make(chan struct{})
	if err := handle.Connect(ctx, PtyHandleCallbacks{
		OnData: func(data []byte) { callbackData.Write(data) },
		OnExit: func(int, string) { close(exited) },
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
	case <-time.After(2 * time.Second):
		t.Fatal("exit callback did not fire")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if code, ok := handle.ExitCode(); ok && code == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if code, ok := handle.ExitCode(); !ok || code != 0 {
		t.Fatalf("exit code %d %v", code, ok)
	}
	if handle.Text() != "out" || callbackData.String() != "out" {
		t.Fatalf("output=%q callback=%q", handle.Text(), callbackData.String())
	}
	session, err := handle.WaitForExit(ctx, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if session.Status != "exited" || session.ExitCode != 0 {
		t.Fatalf("session=%+v", session)
	}
	if _, err := handle.SendInput(ctx, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := handle.SendText(ctx, "x"); err != nil {
		t.Fatal(err)
	}
	if ok, err := handle.Resize(ctx, 80, 24); err != nil || !ok {
		t.Fatalf("resize=%v err=%v", ok, err)
	}
	if ok, err := handle.Signal(ctx, "TERM"); err != nil || !ok {
		t.Fatalf("signal=%v err=%v", ok, err)
	}
	_ = handle.Error()
	if killed, err := handle.Kill(ctx); err != nil || !killed {
		t.Fatalf("kill=%v err=%v", killed, err)
	}
	handle.Disconnect()
	if handle.IsConnected() {
		t.Fatal("still connected")
	}
}

func TestTemplateSnapshotParityWire(t *testing.T) {
	var builds atomic.Int32
	var queries []string
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		queries = append(queries, r.URL.RawQuery)
		switch {
		case path == "/v1/agents/template/build":
			body := decodeBody(t, r)
			// The test client chose neither dimension — the body carries
			// neither; placement resolves server-side.
			if _, ok := body["cloud"]; ok {
				t.Errorf("placementless client carried cloud: %v", body)
			}
			if _, ok := body["region"]; ok {
				t.Errorf("regionless client carried region: %v", body)
			}
			writeJSON(t, w, 200, map[string]any{"build_id": "b", "template_id": "t", "status": "pending", "message": "queued"})
		case strings.HasSuffix(path, "/status"):
			n := builds.Add(1)
			status := "running"
			if n >= 2 {
				status = "completed"
			}
			writeJSON(t, w, 200, map[string]any{"build_id": "b", "template_id": "t", "status": status, "phase": "building", "progress_percent": 50})
		case strings.HasSuffix(path, "/events"):
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			fmt.Fprint(w, "id: 12\ndata: {\"kind\":\"stdout\",\"message\":\"line\"}\n\ndata: {\"seq\":13,\"kind\":\"stream_end\"}\n\n")
		case path == "/v1/agents/template" && r.Method == http.MethodGet:
			if r.URL.Query().Get("kind") != "sandbox" || r.URL.Query().Get("project_id") != "p" || r.URL.Query().Get("include_inactive") != "true" {
				t.Errorf("template query %s", r.URL.RawQuery)
			}
			writeJSON(t, w, 200, map[string]any{"templates": []any{}, "limit": 100, "offset": 0})
		case path == "/v1/agents/snapshots" && r.Method == http.MethodGet:
			if r.URL.Query().Get("limit") != "20" || r.URL.Query().Get("project_id") != "p" {
				t.Errorf("snapshot query %s", r.URL.RawQuery)
			}
			writeJSON(t, w, 200, map[string]any{"snapshots": []any{}, "limit": 20, "offset": 0, "total": 0})
		case strings.HasPrefix(path, "/v1/agents/snapshots/name"):
			if r.Method == http.MethodDelete {
				writeJSON(t, w, 204, nil)
			} else {
				writeJSON(t, w, 200, map[string]any{"id": "s", "name": "name", "kind": "cold", "is_active": true})
			}
		case strings.HasPrefix(path, "/v1/agents/template/t"):
			if r.Method == http.MethodDelete {
				writeJSON(t, w, 204, nil)
			} else {
				writeJSON(t, w, 200, map[string]any{"id": "t", "name": "x", "vcpu_count": 1, "memory_mb": 512, "disk_size_mb": 1024})
			}
		case path == "/v1/agents/snapshots" && r.Method == http.MethodPost:
			body := decodeBody(t, r)
			if body["kind"] != "hot" || body["runtime_id"] != testRuntimeID {
				t.Errorf("snapshot create %v", body)
			}
			writeJSON(t, w, 200, map[string]any{"id": "s", "name": body["name"], "kind": "hot", "is_active": true})
		default:
			t.Errorf("unhandled %s %s", r.Method, path)
			writeJSON(t, w, 404, map[string]any{"message": "not found"})
		}
	})
	defer closeServer()
	ctx := context.Background()
	started, err := client.Templates.Build(ctx, map[string]any{"name": "x"}, "", "")
	if err != nil || started.BuildID != "b" {
		t.Fatalf("build=%+v err=%v", started, err)
	}
	status, err := client.Templates.BuildAndWait(ctx, map[string]any{"name": "x"}, "", "", time.Millisecond, time.Second, nil)
	if err != nil || status.Status != "completed" {
		t.Fatalf("wait=%+v err=%v", status, err)
	}
	stream, err := client.Templates.StreamBuildEvents(ctx, "b", 3)
	if err != nil {
		t.Fatal(err)
	}
	event, err := stream.Recv()
	if err != nil || event.Seq != 12 || event.Message != "line" {
		t.Fatalf("event=%+v err=%v", event, err)
	}
	event, err = stream.Recv()
	if err != nil || event.Kind != "stream_end" || event.Seq != 13 {
		t.Fatalf("end=%+v err=%v", event, err)
	}
	_ = stream.Close()
	if _, err := client.Templates.List(ctx, ListTemplatesOptions{ProjectID: "p", IncludeInactive: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Snapshots.List(ctx, ListSnapshotsOptions{ProjectID: "p"}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Snapshots.Create(ctx, testRuntimeID, "name", CreateSnapshotOptions{Kind: "hot"}); err != nil {
		t.Fatal(err)
	}
	for name, call := range map[string]func() error{
		"templateGet":    func() error { _, e := client.Templates.Get(ctx, "t"); return e },
		"templateDelete": func() error { _, e := client.Templates.Delete(ctx, "t"); return e },
		"snapGet":        func() error { _, e := client.Snapshots.Get(ctx, "name"); return e },
		"activate":       func() error { _, e := client.Snapshots.Activate(ctx, "name"); return e },
		"deactivate":     func() error { _, e := client.Snapshots.Deactivate(ctx, "name"); return e },
		"snapDelete":     func() error { _, e := client.Snapshots.Delete(ctx, "name"); return e },
	} {
		if err := call(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	_ = queries
}

func TestTemplateBuildFailureIsError(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/template/build") {
			writeJSON(t, w, 200, map[string]any{"build_id": "b", "template_id": "t", "status": "pending", "message": "queued"})
			return
		}
		writeJSON(t, w, 200, map[string]any{"build_id": "b", "template_id": "t", "status": "failed", "phase": "building", "error": "compile failed"})
	})
	defer closeServer()
	status, err := client.Templates.BuildAndWait(context.Background(), map[string]any{"name": "x"}, "", "", time.Millisecond, time.Second, nil)
	if err == nil || status == nil || status.Status != "failed" || !strings.Contains(err.Error(), "compile failed") {
		t.Fatalf("status=%+v err=%v", status, err)
	}
}

func TestBrowserCookieConveniences(t *testing.T) {
	client, closeServer := testClient(t, browserDisplayMock(t))
	defer closeServer()
	ctx := context.Background()
	b := client.Runtime.Browser
	if _, err := b.SetCookie(ctx, testRuntimeID, "b", "n", "v", BrowserCookieOptions{URL: "https://x", ContextID: "c", Attrs: map[string]any{"secure": true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.DeleteCookie(ctx, testRuntimeID, "b", "n", BrowserCookieOptions{URL: "https://x", ContextID: "c"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.ClearCookies(ctx, testRuntimeID, "b", "c"); err != nil {
		t.Fatal(err)
	}
}

func TestValidationAndMiscCoverage(t *testing.T) {
	ctx := context.Background()
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) { writeJSON(t, w, 200, map[string]any{}) })
	defer closeServer()
	one := 1
	zero := 0
	if _, err := client.Runtime.Create(ctx, CreateRuntimeOptions{TimeoutSeconds: &zero}); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("create timeout err=%v", err)
	}
	if _, err := client.Runtime.SetTimeout(ctx, testRuntimeID, 0); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("set timeout err=%v", err)
	}
	if _, err := client.Runtime.RunCode(ctx, testRuntimeID, RunCodeOptions{Code: "x", TimeoutSeconds: &zero}); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("code timeout err=%v", err)
	}
	body, err := (RunCodeOptions{Code: "x", TimeoutSeconds: &one}).body()
	if err != nil || body["timeout"] != 1 {
		t.Fatalf("body=%v err=%v", body, err)
	}
}

func TestPlatformValidationMatrix(t *testing.T) {
	ctx := context.Background()
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) { writeJSON(t, w, 200, map[string]any{}) })
	defer closeServer()
	rt := client.Runtime
	target := BrowserRef("e1")
	cases := map[string]error{}
	one := 1
	_, cases["runtime empty id"] = rt.Get(ctx, "")
	_, cases["runtime bad id"] = rt.Get(ctx, "not-a-uuid")
	_, cases["kill empty command"] = rt.RunCommand(ctx, testRuntimeID, RunCommandOptions{})
	_, cases["kill bad pid"] = rt.Commands.Get(ctx, testRuntimeID, 0)
	_, cases["bad command signal"] = rt.Commands.Kill(ctx, testRuntimeID, 1, "BAD")
	_, cases["empty code"] = rt.RunCode(ctx, testRuntimeID, RunCodeOptions{})
	_, cases["negative fork"] = rt.Fork(ctx, testRuntimeID, ForkRuntimeOptions{Count: 101})
	_, cases["invalid timeout"] = rt.SetTimeout(ctx, testRuntimeID, 0)
	_, cases["empty context"] = rt.GetCodeContext(ctx, testRuntimeID, "")
	_ = one

	f := rt.Files
	_, cases["file empty path"] = f.Read(ctx, testRuntimeID, "", 0, 0)
	_, cases["file traversal"] = f.Read(ctx, testRuntimeID, "../x", 0, 0)
	_, cases["write many traversal"] = f.WriteMany(ctx, testRuntimeID, []WriteEntry{{Path: "a/../../x", Data: []byte("x")}}, WriteManyOptions{})
	_, cases["negative read offset"] = f.Read(ctx, testRuntimeID, "/x", -1, 0)
	_, cases["replace empty find"] = f.Replace(ctx, testRuntimeID, "/x", "", "y", ReplaceOptions{})

	p := rt.PTY
	_, cases["pty resize cols"] = p.Resize(ctx, testRuntimeID, "s", 0, 24)
	_, cases["pty resize rows"] = p.Resize(ctx, testRuntimeID, "s", 80, 0)
	_, cases["pty empty signal"] = p.Signal(ctx, testRuntimeID, "s", "")
	_, cases["pty empty session"] = p.Get(ctx, testRuntimeID, "")

	g := rt.Git
	_, cases["git empty repo"] = g.Clone(ctx, testRuntimeID, "", "/x", GitCloneOptions{})
	_, cases["git empty path"] = g.Status(ctx, testRuntimeID, "")
	_, cases["git empty branch"] = g.CreateBranch(ctx, testRuntimeID, "/x", "", "")
	_, cases["git empty commit message"] = g.Commit(ctx, testRuntimeID, "/x", "", GitCommitOptions{})

	b := rt.Browser
	_, cases["browser empty id"] = b.Status(ctx, testRuntimeID, "")
	_, cases["browser navigate empty"] = b.Navigate(ctx, testRuntimeID, "b", "", NavigateOptions{})
	_, cases["browser bad target"] = b.Click(ctx, testRuntimeID, "b", ElementTarget{}, BrowserActionOptions{})
	_, cases["browser fill empty"] = b.Fill(ctx, testRuntimeID, "b", target, "", BrowserActionOptions{})
	_, cases["browser press empty key"] = b.Press(ctx, testRuntimeID, "b", "", &target, BrowserActionOptions{})
	_, cases["browser hotkey empty"] = b.Hotkey(ctx, testRuntimeID, "b", nil, BrowserActionOptions{})
	_, cases["browser select empty"] = b.Select(ctx, testRuntimeID, "b", target, "", BrowserActionOptions{})
	_, cases["browser upload empty"] = b.Upload(ctx, testRuntimeID, "b", target, nil, BrowserActionOptions{})

	d := rt.Display
	_, cases["display empty runtime"] = d.Status(ctx, "")
	_, cases["desktop empty runtime"] = rt.Desktop.Components(ctx, "")

	_, cases["template empty build"] = client.Templates.GetBuildStatus(ctx, "")
	_, cases["template stream empty build"] = client.Templates.StreamBuildEvents(ctx, "", 0)
	_, cases["template empty get"] = client.Templates.Get(ctx, "")
	_, cases["snapshot empty name"] = client.Snapshots.Create(ctx, testRuntimeID, "", CreateSnapshotOptions{})
	_, cases["snapshot bad kind"] = client.Snapshots.Create(ctx, testRuntimeID, "x", CreateSnapshotOptions{Kind: "warm"})
	_, cases["snapshot empty ref"] = client.Snapshots.Get(ctx, "")
	_, cases["snapshot bad fork count"] = client.Snapshots.Fork(ctx, "x", ForkSnapshotOptions{Count: 101})

	ag := client.Agents
	_, cases["agent empty name"] = ag.Build(ctx, AgentSource{Files: []AgentFile{{Name: "a.py", Data: []byte("x")}}}, BuildAgentOptions{})
	_, cases["agent empty source"] = ag.Build(ctx, AgentSource{}, BuildAgentOptions{Config: AgentBuildConfig{Name: "x"}})
	_, cases["agent protocol framework"] = ag.Build(ctx, AgentSource{Files: []AgentFile{{Name: "a.py", Data: []byte("x")}}}, BuildAgentOptions{Config: AgentBuildConfig{Name: "x", Framework: "a2a"}})
	_, cases["agent missing deploy"] = ag.Deploy(ctx, DeployAgentOptions{})
	_, cases["agent get empty"] = ag.Get(ctx, "")

	st := client.Storage
	_, cases["bucket empty name"] = st.Buckets.Create(ctx, "", CreateBucketOptions{})
	_, cases["mount empty runtime"] = st.Mounts.Attach(ctx, "", MountInput{Kind: "bucket", Path: "/mnt/x", Bucket: "b"})
	_, cases["mount bad kind"] = st.Mounts.Attach(ctx, testRuntimeID, MountInput{Kind: "bad", Path: "/mnt/x"})
	_, cases["mount relative path"] = st.Mounts.Attach(ctx, testRuntimeID, MountInput{Kind: "bucket", Path: "mnt/x", Bucket: "b"})

	np := client.NetworkPolicies
	_, cases["policy empty name"] = np.Create(ctx, "", CreateNetworkPolicyOptions{})
	_, cases["policy empty id"] = np.Get(ctx, "", false)
	_, cases["policy rule empty destination"] = np.AddRule(ctx, "np", "", AddRuleOptions{})

	sp := client.Identity.Providers
	_, cases["provider empty name"] = sp.Create(ctx, "", CreateProviderOptions{})
	_, cases["provider empty id"] = sp.Get(ctx, "")
	_, cases["secret empty key"] = sp.AddSecret(ctx, "p", "", "v", nil, "")

	for name, err := range cases {
		if err == nil {
			t.Errorf("%s: expected validation error", name)
		} else if !IsKind(err, ErrorKindInvalidArgument) {
			t.Errorf("%s: wrong error kind: %v", name, err)
		}
	}
}

func TestAgentBuildFromSourceDeployAndEndpointLifecycle(t *testing.T) {
	client, closeServer := testClient(t, controlPlaneMock(t))
	defer closeServer()
	ctx := context.Background()
	deployed, err := client.Agents.Deploy(ctx, DeployAgentOptions{
		Source:       AgentSource{Files: []AgentFile{{Name: "app.py", Data: []byte("print(1)")}}},
		Build:        AgentBuildConfig{Name: "agent", Framework: "openai", Ports: []int{8000}},
		Deploy:       AgentDeployConfig{Framework: "openai", HTTPPort: 8000, IsPublic: true},
		PollInterval: time.Millisecond,
		BuildTimeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if deployed.AgentID != "a" || deployed.Endpoint == "" {
		t.Fatalf("deployed=%+v", deployed)
	}
	var invoked map[string]any
	if err := client.Agents.Invoke(ctx, "a", AgentInvokeParams{Input: map[string]any{"x": 1}}, &invoked); err != nil {
		t.Fatal(err)
	}
	stream, err := client.Agents.Stream(ctx, "a", AgentInvokeParams{})
	if err != nil {
		t.Fatal(err)
	}
	event, err := stream.Recv()
	if err != nil || !strings.Contains(event.Data, `"answer":42`) {
		t.Fatalf("event=%v err=%v", event, err)
	}
	_ = stream.Close()
	destroyed, err := client.Agents.Destroy(ctx, "a")
	if err != nil || destroyed.Status != "deleted" {
		t.Fatalf("destroyed=%+v err=%v", destroyed, err)
	}
}
