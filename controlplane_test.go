package gravixlayer

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func controlPlaneMock(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			_ = decodeBody(t, r)
		}
		switch {
		// identity
		case strings.HasPrefix(path, "/v1/identity/providers") && strings.HasSuffix(path, "/secrets") && r.Method == http.MethodPost:
			writeJSON(t, w, 200, map[string]any{"secret": map[string]any{"id": "sec", "key": "K", "value_set": true, "masked": "x"}})
		case strings.HasPrefix(path, "/v1/identity/providers") && strings.Contains(path, "/secrets/"):
			writeJSON(t, w, 200, map[string]any{"secret": map[string]any{"id": "sec", "key": "K", "value_set": true}, "success": true})
		case strings.HasPrefix(path, "/v1/identity/providers") && strings.HasSuffix(path, "/secrets"):
			writeJSON(t, w, 200, map[string]any{"secrets": []any{map[string]any{"id": "sec", "key": "K"}}})
		case strings.HasPrefix(path, "/v1/identity/runtimes/"):
			writeJSON(t, w, 200, map[string]any{"providers": []any{map[string]any{"id": "p", "name": "n"}}})
		case strings.HasPrefix(path, "/v1/identity/providers"):
			writeJSON(t, w, 200, map[string]any{"provider": map[string]any{"id": "p", "name": "n", "provider_type": "api_key", "is_active": true}, "providers": []any{map[string]any{"id": "p", "name": "n"}}, "total": 1, "success": true})
		// network policies
		case strings.HasPrefix(path, "/v1/network-policies/runtimes/"):
			writeJSON(t, w, 200, map[string]any{"policies": []any{map[string]any{"id": "np", "name": "n"}}, "total": 1})
		case strings.Contains(path, "/rules") && r.Method == http.MethodPost:
			writeJSON(t, w, 200, map[string]any{"rule": map[string]any{"id": "r", "policy_id": "np", "destination": "x", "port": 443, "protocol": "tcp"}})
		case strings.Contains(path, "/rules/") || strings.HasSuffix(path, "/rules"):
			writeJSON(t, w, 200, map[string]any{"rule": map[string]any{"id": "r", "policy_id": "np", "destination": "x"}, "rules": []any{map[string]any{"id": "r", "policy_id": "np"}}, "success": true})
		case strings.HasPrefix(path, "/v1/network-policies"):
			writeJSON(t, w, 200, map[string]any{"policy": map[string]any{"id": "np", "name": "n", "egress_mode": "allowlist", "is_active": true}, "policies": []any{map[string]any{"id": "np", "name": "n"}}, "total": 1, "success": true})
		// storage
		case strings.HasPrefix(path, "/v1/agents/buckets"):
			writeJSON(t, w, 200, map[string]any{"bucket": map[string]any{"id": "b", "name": "n", "provider": "s3", "bucket": "x", "status": "ready"}, "buckets": []any{map[string]any{"id": "b", "name": "n"}}, "total": 1, "deleted": true})
		case strings.Contains(path, "/mounts"):
			writeJSON(t, w, 200, map[string]any{"attachment": map[string]any{"id": "m", "runtime_id": testRuntimeID, "kind": "bucket", "mount_path": "/mnt/x", "mode": "ro", "state": "attached"}, "mounts": []any{map[string]any{"id": "m", "runtime_id": testRuntimeID, "kind": "bucket", "mount_path": "/mnt/x", "mode": "ro", "state": "attached"}}, "detached": true})
		// templates/snapshots/agents control plane
		case strings.Contains(path, "/template/builds/b/events"):
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			fmt.Fprint(w, "data: {\"seq\":1,\"kind\":\"phase\",\"status\":\"building\"}\n\n")
		case strings.Contains(path, "/template/builds/b/status"):
			writeJSON(t, w, 200, map[string]any{"build_id": "b", "template_id": "tpl", "status": "ready", "phase": "done", "progress_percent": 100})
		case strings.HasSuffix(path, "/template/build") || strings.HasSuffix(path, "/template/build-agent"):
			writeJSON(t, w, 200, map[string]any{"build_id": "b", "template_id": "tpl", "status": "queued", "message": "accepted"})
		case strings.HasSuffix(path, "/template"):
			writeJSON(t, w, 200, map[string]any{"templates": []any{map[string]any{"id": "tpl", "name": "base"}}, "limit": 100, "offset": 0})
		case strings.HasSuffix(path, "/template/tpl/snapshot"):
			writeJSON(t, w, 200, map[string]any{"template_id": "tpl", "name": "base", "has_snapshot": true})
		case strings.HasSuffix(path, "/template/tpl"):
			if r.Method == http.MethodDelete {
				w.WriteHeader(204)
				return
			}
			writeJSON(t, w, 200, map[string]any{"id": "tpl", "name": "base"})
		case strings.HasPrefix(path, "/v1/agents/snapshots"):
			writeJSON(t, w, 200, map[string]any{"id": "snap", "name": "s", "kind": "cold", "state": "ready", "snapshots": []any{map[string]any{"id": "snap", "name": "s"}}, "children": []any{map[string]any{"runtime": map[string]any{"runtime_id": testRuntimeID, "status": "running"}}}})
		case path == "/v1/agents/deploy":
			writeJSON(t, w, 200, map[string]any{"agent_id": "a", "runtime_id": testRuntimeID, "endpoint": "http://" + r.Host + "/agent", "status": "running", "name": "n"})
		case path == "/v1/agents/a/endpoint":
			writeJSON(t, w, 200, map[string]any{"agent_id": "a", "endpoint": "http://" + r.Host + "/agent", "health": "healthy", "status": "running"})
		case path == "/v1/agents/a" && r.Method == http.MethodDelete:
			writeJSON(t, w, 200, map[string]any{"agent_id": "a", "status": "deleted"})
		case path == "/agent/invoke":
			writeJSON(t, w, 200, map[string]any{"answer": 42})
		case path == "/agent/stream":
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			fmt.Fprint(w, "data: {\"answer\":42}\n\ndata: [DONE]\n\n")
		default:
			t.Errorf("unhandled %s %s", r.Method, path)
			writeJSON(t, w, 404, map[string]any{"message": "not found"})
		}
	}
}

func TestIdentityNetworkStorageTemplatesSnapshotsAgents(t *testing.T) {
	client, closeServer := testClient(t, controlPlaneMock(t))
	defer closeServer()
	ctx := context.Background()
	p := client.Identity.Providers
	if x, err := p.Create(ctx, "n", CreateProviderOptions{Secrets: []SecretInput{{Key: "K", Value: "V"}}}); err != nil || x.ID != "p" {
		t.Fatalf("provider=%+v err=%v", x, err)
	}
	if x, err := p.List(ctx, ListProvidersOptions{}); err != nil || x.Total != 1 {
		t.Fatalf("providers=%+v err=%v", x, err)
	}
	if _, err := p.Get(ctx, "p"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Update(ctx, "p", UpdateProviderOptions{Name: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.AddSecret(ctx, "p", "K", "V", nil, ""); err != nil {
		t.Fatal(err)
	}
	if x, err := p.ListSecrets(ctx, "p"); err != nil || len(x.Secrets) != 1 {
		t.Fatalf("secrets=%+v err=%v", x, err)
	}
	if _, err := p.UpdateSecret(ctx, "p", "sec", UpdateSecretOptions{Key: "K2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.DeleteSecret(ctx, "p", "sec", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Attach(ctx, "p", testRuntimeID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Detach(ctx, "p", testRuntimeID, ""); err != nil {
		t.Fatal(err)
	}
	if x, err := p.ListForRuntime(ctx, testRuntimeID); err != nil || x.Total != 1 {
		t.Fatalf("runtime providers=%+v err=%v", x, err)
	}
	if _, err := p.Delete(ctx, "p", ""); err != nil {
		t.Fatal(err)
	}

	np := client.NetworkPolicies
	if x, err := np.Create(ctx, "n", CreateNetworkPolicyOptions{Rules: []NetworkPolicyRuleInput{{Destination: "x", Port: 443}}}); err != nil || x.RuleCount != 1 {
		t.Fatalf("policy=%+v err=%v", x, err)
	}
	if x, err := np.List(ctx, ListNetworkPoliciesOptions{}); err != nil || x.Total != 1 {
		t.Fatalf("policies=%+v err=%v", x, err)
	}
	if x, err := np.Get(ctx, "np", true); err != nil || x.RuleCount != 1 {
		t.Fatalf("policy=%+v err=%v", x, err)
	}
	if _, err := np.Update(ctx, "np", UpdateNetworkPolicyOptions{Name: "n2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := np.AddRule(ctx, "np", "x", AddRuleOptions{Port: 443}); err != nil {
		t.Fatal(err)
	}
	if x, err := np.ListRules(ctx, "np"); err != nil || len(x.Rules) != 1 {
		t.Fatalf("rules=%+v err=%v", x, err)
	}
	if _, err := np.UpdateRule(ctx, "np", "r", UpdateRuleOptions{Destination: "y"}); err != nil {
		t.Fatal(err)
	}
	if _, err := np.DeleteRule(ctx, "np", "r", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := np.Attach(ctx, "np", testRuntimeID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := np.Detach(ctx, "np", testRuntimeID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := np.ListForRuntime(ctx, testRuntimeID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := np.Delete(ctx, "np", ""); err != nil {
		t.Fatal(err)
	}

	st := client.Storage
	if x, err := st.Buckets.Create(ctx, "n", CreateBucketOptions{}); err != nil || x.ID != "b" {
		t.Fatalf("bucket=%+v err=%v", x, err)
	}
	if _, err := st.Buckets.Connect(ctx, "n", "bucket", ConnectBucketOptions{SecretProviderID: "p", AccessKeySecret: "a", SecretKeySecret: "s"}); err != nil {
		t.Fatal(err)
	}
	if x, err := st.Buckets.List(ctx, ""); err != nil || x.Total != 1 {
		t.Fatalf("buckets=%+v err=%v", x, err)
	}
	if _, err := st.Buckets.Get(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Buckets.Verify(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.Buckets.Delete(ctx, "b"); err != nil || !ok {
		t.Fatalf("delete bucket=%v err=%v", ok, err)
	}
	mount := MountInput{Kind: "bucket", Path: "/mnt/x", Bucket: "b"}
	if x, err := st.Mounts.Attach(ctx, testRuntimeID, mount); err != nil || x.ID != "m" {
		t.Fatalf("mount=%+v err=%v", x, err)
	}
	if x, err := st.Mounts.List(ctx, testRuntimeID); err != nil || len(x.Mounts) != 1 {
		t.Fatalf("mounts=%+v err=%v", x, err)
	}
	if ok, err := st.Mounts.Detach(ctx, testRuntimeID, "m"); err != nil || !ok {
		t.Fatalf("detach=%v err=%v", ok, err)
	}

	tpl := client.Templates
	if x, err := tpl.Build(ctx, map[string]any{"name": "x"}, "", ""); err != nil || x.BuildID != "b" {
		t.Fatalf("build=%+v err=%v", x, err)
	}
	if x, err := tpl.GetBuildStatus(ctx, "b"); err != nil || x.Status != "ready" {
		t.Fatalf("status=%+v err=%v", x, err)
	}
	es, err := tpl.StreamBuildEvents(ctx, "b", 0)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := es.Recv()
	if err != nil || ev.Seq != 1 {
		t.Fatalf("event=%+v err=%v", ev, err)
	}
	es.Close()
	if x, err := tpl.BuildAndWait(ctx, map[string]any{"name": "x"}, "", "", time.Millisecond, time.Second, nil); err != nil || x.Status != "ready" {
		t.Fatalf("wait=%+v err=%v", x, err)
	}
	if x, err := tpl.List(ctx, ListTemplatesOptions{}); err != nil || len(x.Templates) != 1 {
		t.Fatalf("templates=%+v err=%v", x, err)
	}
	if _, err := tpl.Get(ctx, "tpl"); err != nil {
		t.Fatal(err)
	}
	if x, err := tpl.GetSnapshot(ctx, "tpl"); err != nil || !x.HasSnapshot {
		t.Fatalf("template snapshot=%+v err=%v", x, err)
	}
	if x, err := tpl.Delete(ctx, "tpl"); err != nil || !x.Deleted {
		t.Fatalf("delete template=%+v err=%v", x, err)
	}

	sn := client.Snapshots
	if x, err := sn.Create(ctx, testRuntimeID, "s", CreateSnapshotOptions{}); err != nil || x.ID != "snap" {
		t.Fatalf("snapshot=%+v err=%v", x, err)
	}
	if x, err := sn.List(ctx, ListSnapshotsOptions{}); err != nil || len(x.Snapshots) != 1 {
		t.Fatalf("snapshots=%+v err=%v", x, err)
	}
	if _, err := sn.Get(ctx, "snap"); err != nil {
		t.Fatal(err)
	}
	if _, err := sn.Activate(ctx, "snap"); err != nil {
		t.Fatal(err)
	}
	if _, err := sn.Deactivate(ctx, "snap"); err != nil {
		t.Fatal(err)
	}
	if x, err := sn.Fork(ctx, "snap", ForkSnapshotOptions{Count: 1}); err != nil || x.Succeeded() != 1 {
		t.Fatalf("snapshot fork=%+v err=%v", x, err)
	}
	if x, err := sn.Delete(ctx, "snap"); err != nil || !x.Deleted {
		t.Fatalf("delete snapshot=%+v err=%v", x, err)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.py"), []byte("print('x')"), 0o644); err != nil {
		t.Fatal(err)
	}
	ag := client.Agents
	if x, err := ag.Build(ctx, AgentSource{Directory: dir}, BuildAgentOptions{Config: AgentBuildConfig{Name: "n"}}); err != nil || x.BuildID != "b" {
		t.Fatalf("agent build=%+v err=%v", x, err)
	}
	if x, err := ag.GetBuildStatus(ctx, "b"); err != nil || x.Status != "ready" {
		t.Fatalf("agent build status=%+v err=%v", x, err)
	}
	if x, err := ag.WaitForBuild(ctx, "b", time.Millisecond, time.Second, nil); err != nil || x.Status != "ready" {
		t.Fatalf("wait agent=%+v err=%v", x, err)
	}
	if x, err := ag.Deploy(ctx, DeployAgentOptions{TemplateID: "tpl"}); err != nil || x.AgentID != "a" {
		t.Fatalf("deploy=%+v err=%v", x, err)
	}
	if x, err := ag.ListTemplates(ctx, "", 0, 0); err != nil || len(x.Templates) != 1 {
		t.Fatalf("agent templates=%+v err=%v", x, err)
	}
	if x, err := ag.Get(ctx, "a"); err != nil || x.Health != "healthy" {
		t.Fatalf("agent=%+v err=%v", x, err)
	}
	var answer map[string]any
	if err := ag.Invoke(ctx, "a", AgentInvokeParams{Input: "x"}, &answer); err != nil || answer["answer"] != float64(42) {
		t.Fatalf("invoke=%v err=%v", answer, err)
	}
	stream, err := ag.Stream(ctx, "a", AgentInvokeParams{})
	if err != nil {
		t.Fatal(err)
	}
	event, err := stream.Recv()
	if err != nil || !strings.Contains(event.Data, "42") {
		t.Fatalf("agent event=%+v err=%v", event, err)
	}
	stream.Close()
	if x, err := ag.Destroy(ctx, "a"); err != nil || x.Status != "deleted" {
		t.Fatalf("destroy=%+v err=%v", x, err)
	}
}
