package gravixlayer

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func mustTemplateBuilderForTest(name string, description ...string) *TemplateBuilder {
	b, err := NewTemplateBuilder(name, description...)
	if err != nil {
		panic(err)
	}
	return b
}

func TestTemplateBuilderPayloadParity(t *testing.T) {
	if _, err := NewTemplateBuilder(" "); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("empty name err=%v", err)
	}
	b := mustTemplateBuilderForTest("data-science", "analysis image").
		FromImage("python:3.12-slim").
		VCPU(2).Memory(2048).Disk(8192).
		StartCmd("python /app/server.py").StartUser("root").
		ReadyCmd(WaitForFileCommand("/opt/ready"), 10).
		Env("A", "B").Envs(map[string]string{"C": "D"}).
		Tags(map[string]string{"team": "ml"}).
		Run("echo setup").
		PipInstall("pandas", "matplotlib").
		NpmInstall("typescript").
		AptInstall("git", "curl").
		BunInstall("zod").
		AddTextFile("/app/server.py", "print(1)", 0o755, "root").
		GitClone("https://example.invalid/repo.git", TemplateGitCloneOptions{Destination: "/opt/repo", Branch: "main", Depth: 1, AuthToken: "token"}).
		Mkdir("/opt/data", 0o755)
	payload, err := b.Payload()
	if err != nil {
		t.Fatal(err)
	}
	if payload["name"] != "data-science" || payload["docker_image"] != "python:3.12-slim" || payload["ready_timeout_secs"] != defaultReadyTimeoutSeconds {
		t.Fatalf("payload=%v", payload)
	}
	steps, ok := payload["build_steps"].([]TemplateBuildStep)
	if !ok || len(steps) != 8 {
		t.Fatalf("steps=%T %v", payload["build_steps"], payload["build_steps"])
	}
	if steps[5].Type != "copy_file" || steps[5].Options["mode"] != "0755" || steps[5].Content == "" {
		t.Fatalf("copy step=%+v", steps[5])
	}
	if steps[6].Type != "git_clone" || steps[6].Options["auth_token"] != "token" {
		t.Fatalf("git step=%+v", steps[6])
	}
	b.Dockerfile("FROM scratch")
	if _, err := b.Payload(); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("conflicting base err=%v", err)
	}
	if got := WaitForURLCommand("https://service/health", 204); !strings.Contains(got, "https://service/health") || !strings.Contains(got, "204") {
		t.Fatalf("url check=%q", got)
	}
	if got := WaitForProcessCommand("my server"); !strings.Contains(got, "'my server'") {
		t.Fatalf("process check=%q", got)
	}
}

func TestTemplateBuildAcceptsBuilder(t *testing.T) {
	client, closeServer := testClient(t, controlPlaneMock(t))
	defer closeServer()
	builder := mustTemplateBuilderForTest("x").FromImage("python:3.12-slim")
	resp, err := client.Templates.Build(context.Background(), builder, "", "")
	if err != nil || resp.BuildID != "b" {
		t.Fatalf("build=%+v err=%v", resp, err)
	}
	status, err := client.Templates.BuildAndWait(context.Background(), builder, "", "", time.Millisecond, time.Second, nil)
	if err != nil || status.Status == "" {
		t.Fatalf("wait=%+v err=%v", status, err)
	}
}

func writeProjectFile(t *testing.T, root, name, contents string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAgentSourceInferenceParity(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "requirements.txt", "langgraph>=0.2\nfastapi\n")
	writeProjectFile(t, root, "langgraph.json", `{"python_version":"3.12.7","graphs":{"agent":"graph.py:app"}}`)
	writeProjectFile(t, root, ".env", "A=one\nQUOTED='two'\nexport EXPORTED=three\n")
	writeProjectFile(t, root, "gravixlayer/.env.local", "A=override\nLOCAL=yes\n")
	writeProjectFile(t, root, "app.py", "print('ok')\n")

	inferred := inferAgentSource(root)
	if inferred.framework != "langgraph" || inferred.pythonVersion != "3.12" || inferred.target != "graph.py:app" || len(inferred.ports) != 1 || inferred.ports[0] != 8000 {
		t.Fatalf("inferred=%+v", inferred)
	}
	env := loadProjectEnv(root)
	if env["A"] != "override" || env["QUOTED"] != "two" || env["EXPORTED"] != "three" || env["LOCAL"] != "yes" {
		t.Fatalf("env=%v", env)
	}
	entry := autoserveEntrypoint("langgraph", []int{8010}, "graph.py:app", []string{"HTTP", "a2a", "http"})
	for _, part := range []string{"--framework langgraph", "--port 8010", "--protocols 'http,a2a'", "--target graph.py:app"} {
		if !strings.Contains(entry, part) {
			t.Errorf("entrypoint %q missing %q", entry, part)
		}
	}
	files, config, err := resolveAgentBuildConfig(AgentSource{Directory: root}, BuildAgentOptions{Config: AgentBuildConfig{Name: "agent", Environment: map[string]string{"EXPLICIT": "1"}}, Protocols: []string{"http"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 || config.Framework != "langgraph" || config.Entrypoint == "" || config.Environment["EXPLICIT"] != "1" || config.Environment["A"] != "override" {
		t.Fatalf("files=%d config=%+v", len(files), config)
	}
	for _, file := range files {
		if strings.HasPrefix(file.Name, ".env") || strings.Contains(file.Name, "/.env") {
			t.Fatalf("secret env file archived: %s", file.Name)
		}
	}
}

func TestDisplayDesktopConveniencesAndWarmup(t *testing.T) {
	client, closeServer := testClient(t, browserDisplayMock(t))
	defer closeServer()
	ctx := context.Background()
	display := client.Runtime.Display
	if err := display.ClickWithOptions(ctx, testRuntimeID, 1, 2, "left", ClickOptions{ClickCount: 2, PointerOptions: PointerOptions{Modifiers: []string{"Shift"}, CoordinateSpace: "screen"}}); err != nil {
		t.Fatal(err)
	}
	for name, call := range map[string]func() error{
		"focus":  func() error { _, e := display.FocusWindow(ctx, testRuntimeID, 1); return e },
		"close":  func() error { _, e := display.CloseWindow(ctx, testRuntimeID, 1); return e },
		"move":   func() error { _, e := display.MoveWindow(ctx, testRuntimeID, 1, 2, 3); return e },
		"resize": func() error { _, e := display.ResizeWindow(ctx, testRuntimeID, 1, 200, 100); return e },
	} {
		if err := call(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	desktop := client.Runtime.Desktop
	for name, call := range map[string]func() error{
		"left":    func() error { return desktop.LeftClick(ctx, testRuntimeID, 1, 2) },
		"double":  func() error { return desktop.DoubleClick(ctx, testRuntimeID, 1, 2) },
		"right":   func() error { return desktop.RightClick(ctx, testRuntimeID, 1, 2) },
		"middle":  func() error { return desktop.MiddleClick(ctx, testRuntimeID, 1, 2) },
		"press":   func() error { return desktop.MousePress(ctx, testRuntimeID, 1, 2, "left") },
		"release": func() error { return desktop.MouseRelease(ctx, testRuntimeID, 1, 2, "left") },
		"move":    func() error { return desktop.MoveMouse(ctx, testRuntimeID, 3, 4) },
		"write":   func() error { return desktop.Write(ctx, testRuntimeID, "hello", 1) },
	} {
		if err := call(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestWarmupUsesMinimalRuntimeList(t *testing.T) {
	called := false
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		called = true
		if r.URL.Path != "/v1/agents/runtime" || r.URL.Query().Get("limit") != "1" {
			t.Errorf("warmup request %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		writeJSON(t, w, 200, map[string]any{"runtimes": []any{}, "total": 0})
	})
	defer closeServer()
	if err := client.Warmup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("warmup did not issue request")
	}
}

func TestCommandConnectAlias(t *testing.T) {
	client, closeServer := testClient(t, runtimeMock(t))
	defer closeServer()
	result, err := client.Runtime.Commands.Connect(context.Background(), testRuntimeID, 42, CommandHandlers{})
	if err != nil || result.ExitCode != 1 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestAgentDeployPropagatesResolvedConfig(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "requirements.txt", "langgraph\n")
	writeProjectFile(t, root, "langgraph.json", `{"graphs":{"agent":"graph.py:app"}}`)
	writeProjectFile(t, root, "graph.py", "# graph\n")
	writeProjectFile(t, root, ".env", "SECRET=value\n")
	var deployBody map[string]any
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/template/build-agent"):
			_, _ = io.Copy(io.Discard, r.Body)
			writeJSON(t, w, 200, map[string]any{"build_id": "b", "template_id": "tpl", "status": "queued", "message": "accepted"})
		case strings.HasSuffix(r.URL.Path, "/status"):
			writeJSON(t, w, 200, map[string]any{"build_id": "b", "template_id": "tpl", "status": "ready", "phase": "done"})
		case strings.HasSuffix(r.URL.Path, "/deploy"):
			deployBody = decodeBody(t, r)
			writeJSON(t, w, 200, map[string]any{"agent_id": "a", "endpoint": "http://" + r.Host + "/agent", "status": "running"})
		default:
			writeJSON(t, w, 200, map[string]any{})
		}
	})
	defer closeServer()
	_, err := client.Agents.Deploy(context.Background(), DeployAgentOptions{
		Source:       AgentSource{Directory: root},
		Build:        AgentBuildConfig{Name: "agent"},
		Deploy:       AgentDeployConfig{Protocols: []string{"http"}},
		PollInterval: time.Millisecond,
		BuildTimeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if deployBody["framework"] != "langgraph" || deployBody["http_port"] != float64(8000) || deployBody["entry_point"] == "" {
		data, _ := json.Marshal(deployBody)
		t.Fatalf("deploy body=%s", data)
	}
	env, _ := deployBody["environment"].(map[string]any)
	if env["SECRET"] != "value" {
		t.Fatalf("environment=%v", deployBody["environment"])
	}
}

func TestTemplateBuilderAddFilesAndCopyDir(t *testing.T) {
	b := mustTemplateBuilderForTest("copy-test")
	b.AddFiles([]TemplateFileEntry{
		{Path: "/a.txt", Content: []byte("a"), Mode: 0o600, User: "root"},
		{Path: "/b.txt", Content: []byte("b")},
	})
	payload, err := b.Payload()
	if err != nil {
		t.Fatal(err)
	}
	steps := payload["build_steps"].([]TemplateBuildStep)
	if len(steps) != 2 || steps[0].Args[0] != "/a.txt" || steps[0].Options["mode"] != "0600" || steps[1].Args[0] != "/b.txt" {
		t.Fatalf("add files steps=%+v", steps)
	}

	root := t.TempDir()
	writeProjectFile(t, root, "nested/z.txt", "z")
	writeProjectFile(t, root, "a.txt", "a")
	builder := mustTemplateBuilderForTest("copy-dir-test")
	if err := builder.CopyDir(root, "/app dir", 0o644, "root"); err != nil {
		t.Fatal(err)
	}
	payload, err = builder.Payload()
	if err != nil {
		t.Fatal(err)
	}
	steps = payload["build_steps"].([]TemplateBuildStep)
	if len(steps) != 2 || steps[0].Args[0] != "/app dir/a.txt" || steps[1].Args[0] != "/app dir/nested/z.txt" {
		t.Fatalf("copy dir steps=%+v", steps)
	}
	if err := builder.CopyDir(filepath.Join(root, "missing"), "/x", 0, ""); err == nil {
		t.Fatal("missing directory accepted")
	}
	fileSource := filepath.Join(root, "a.txt")
	if err := builder.CopyDir(fileSource, "/x", 0, ""); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("file source err=%v", err)
	}
	before := len(builder.buildSteps)
	if err := builder.AddLocalFile(fileSource, "/single.txt", 0o644, ""); err != nil {
		t.Fatal(err)
	}
	if len(builder.buildSteps) != before+1 || builder.buildSteps[before].Args[0] != "/single.txt" {
		t.Fatalf("local file steps=%+v", builder.buildSteps)
	}
	if err := builder.AddLocalFile(filepath.Join(root, "missing"), "/x", 0, ""); err == nil {
		t.Fatal("missing local file accepted")
	}
}
