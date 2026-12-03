package gravixlayer

import (
	"context"
	"net/http"
	"testing"
)

func TestOptionMatrix(t *testing.T) {
	client, closeServer := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]any{"success": true, "ok": true, "exit_code": 0, "files": []any{}, "sessions": []any{}, "services": []any{}, "commands": []any{}, "children": []any{}, "results": []any{}, "logs": map[string]any{}, "context_id": "c", "message": "ok"})
	})
	defer closeServer()
	ctx := context.Background()
	// Exercise every optional request-field branch; the mock only needs to accept the calls.
	_, _ = client.Runtime.Fork(ctx, testRuntimeID, ForkRuntimeOptions{Count: 2, TimeoutSeconds: Ptr(9), PersistSnapshot: true, Name: "n", EnvVars: map[string]string{"A": "B"}, Metadata: map[string]any{"x": 1}})
	_, _ = client.Runtime.PTY.Create(ctx, testRuntimeID, CreatePtyOptions{Shell: "sh", Args: []string{"-l"}, WorkingDir: "/workspace", Environment: map[string]string{"A": "B"}, Cols: 100, Rows: 30, User: "root"})
	_, _ = client.Runtime.Git.Clone(ctx, testRuntimeID, "https://x", "/workspace/r", GitCloneOptions{Branch: "main", Depth: 1, AuthToken: "t", TimeoutSeconds: 3})
	_, _ = client.Runtime.Git.Pull(ctx, testRuntimeID, "/workspace/r", GitFetchOptions{Remote: "o", Branch: "b", AuthToken: "t", TimeoutSeconds: 3})
	_, _ = client.Runtime.Git.Push(ctx, testRuntimeID, "/workspace/r", GitPushOptions{Remote: "o", Refspec: "HEAD:main", Username: "u", Password: "p", AuthToken: "t", TimeoutSeconds: 3})
	_, _ = client.Runtime.Git.Commit(ctx, testRuntimeID, "/workspace/r", "m", GitCommitOptions{AuthorName: "n", AuthorEmail: "e", AllowEmpty: true})
	_, _ = client.Runtime.Services.Publish(ctx, testRuntimeID, 8000, PublishOptions{ExpiresInSeconds: 10, IsPublic: true, RotateToken: true})
	_, _ = client.NetworkPolicies.List(ctx, ListNetworkPoliciesOptions{ProjectID: "p", Limit: 10, Offset: 1, Search: "s"})
	_, _ = client.NetworkPolicies.Update(ctx, "p", UpdateNetworkPolicyOptions{Name: "n", EgressMode: "allowlist", Description: "d", IsDefault: Ptr(true), IsActive: Ptr(true)})
	_, _ = client.NetworkPolicies.UpdateRule(ctx, "p", "r", UpdateRuleOptions{Destination: "d", Port: Ptr(443), Protocol: "udp", Description: "d"})
	_, _ = client.Identity.Providers.Update(ctx, "p", UpdateProviderOptions{Name: "n", ProviderType: "api_key", IsActive: Ptr(true)})
	_, _ = client.Identity.Providers.UpdateSecret(ctx, "p", "s", UpdateSecretOptions{Key: "k", Value: "v", AllowedOrigins: []string{"https://x"}})
	_, _ = client.Storage.Buckets.Connect(ctx, "n", "b", ConnectBucketOptions{Provider: "s3_compatible", Prefix: "p", Region: "r", Endpoint: "https://e", PathStyle: Ptr(true), SecretProviderID: "sp", AccessKeySecret: "a", SecretKeySecret: "s", SessionTokenSecret: "t"})
	_, _ = client.Runtime.CreateCodeContext(ctx, testRuntimeID, "python", "/workspace")

}
