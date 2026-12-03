package gravixlayer

import (
	"context"
	"net/http"
	"testing"
)

func validationClient(t *testing.T) (*Client, func()) {
	return testClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 500, map[string]any{"message": "must not reach network"})
	})
}

func TestValidationMatrix(t *testing.T) {
	client, closeServer := validationClient(t)
	defer closeServer()
	ctx := context.Background()
	bad := "bad"
	calls := map[string]error{}
	add := func(name string, err error) { calls[name] = err }
	_, err := client.Runtime.PTY.Create(ctx, bad, CreatePtyOptions{})
	add("pty create runtime", err)
	_, err = client.Runtime.PTY.Create(ctx, testRuntimeID, CreatePtyOptions{Cols: -1})
	add("pty cols", err)
	_, err = client.Runtime.PTY.List(ctx, bad)
	add("pty list", err)
	_, err = client.Runtime.PTY.Get(ctx, testRuntimeID, "")
	add("pty get", err)
	_, err = client.Runtime.PTY.SendInput(ctx, testRuntimeID, "", []byte("x"))
	add("pty input", err)
	_, err = client.Runtime.PTY.Resize(ctx, testRuntimeID, "s", 0, 24)
	add("pty resize", err)
	_, err = client.Runtime.PTY.Signal(ctx, testRuntimeID, "s", "")
	add("pty signal", err)
	_, err = client.Runtime.PTY.Stream(ctx, testRuntimeID, "")
	add("pty stream", err)

	_, err = client.Runtime.Git.Clone(ctx, testRuntimeID, "", "/workspace/r", GitCloneOptions{})
	add("git clone url", err)
	_, err = client.Runtime.Git.Clone(ctx, testRuntimeID, "https://x", "", GitCloneOptions{})
	add("git clone path", err)
	_, err = client.Runtime.Git.Status(ctx, testRuntimeID, "")
	add("git status", err)
	_, err = client.Runtime.Git.BranchList(ctx, testRuntimeID, "/workspace/r", "bad")
	add("git scope", err)
	_, err = client.Runtime.Git.Checkout(ctx, testRuntimeID, "/workspace/r", "")
	add("git checkout", err)
	_, err = client.Runtime.Git.Commit(ctx, testRuntimeID, "/workspace/r", "", GitCommitOptions{})
	add("git commit", err)
	_, err = client.Runtime.Git.CreateBranch(ctx, testRuntimeID, "/workspace/r", "", "")
	add("git create branch", err)
	_, err = client.Runtime.Git.DeleteBranch(ctx, testRuntimeID, "/workspace/r", "", true)
	add("git delete branch", err)

	_, err = client.Runtime.Services.Publish(ctx, testRuntimeID, 0, PublishOptions{})
	add("publish port", err)
	_, err = client.Runtime.Services.Publish(ctx, bad, 80, PublishOptions{})
	add("publish runtime", err)
	err = client.Runtime.Services.Revoke(ctx, testRuntimeID, 0)
	add("revoke port", err)

	_, err = client.Runtime.Files.Read(ctx, bad, "/x", 0, 0)
	add("read runtime", err)
	_, err = client.Runtime.Files.Write(ctx, testRuntimeID, "", "x", WriteFileOptions{})
	add("write path", err)
	_, err = client.Runtime.Files.SetPermissions(ctx, testRuntimeID, "/x", "")
	add("mode", err)
	_, err = client.Runtime.Files.Chown(ctx, testRuntimeID, "/x", "", "", false)
	add("chown", err)
	_, err = client.Runtime.Files.Find(ctx, testRuntimeID, "/x", FindOptions{})
	add("find", err)
	_, err = client.Runtime.Files.Replace(ctx, testRuntimeID, "/x", "", "y", ReplaceOptions{})
	add("replace", err)
	_, err = client.Runtime.Files.WriteMany(ctx, testRuntimeID, []WriteEntry{{Path: "", Data: []byte("x")}}, WriteManyOptions{})
	add("writeMany path", err)

	_, err = client.Templates.GetBuildStatus(ctx, "")
	add("template build id", err)
	_, err = client.Templates.Get(ctx, "")
	add("template id", err)
	_, err = client.Templates.Build(ctx, map[string]any{}, "", "")
	add("template placement", err)
	_, err = client.Snapshots.Create(ctx, bad, "x", CreateSnapshotOptions{})
	add("snapshot runtime", err)
	_, err = client.Snapshots.Create(ctx, testRuntimeID, "", CreateSnapshotOptions{})
	add("snapshot name", err)
	_, err = client.Snapshots.Get(ctx, "")
	add("snapshot id", err)
	_, err = client.Snapshots.Fork(ctx, "s", ForkSnapshotOptions{Count: 101})
	add("snapshot fork count", err)

	_, err = client.Identity.Providers.Create(ctx, "", CreateProviderOptions{})
	add("provider name", err)
	_, err = client.Identity.Providers.Create(ctx, "n", CreateProviderOptions{Secrets: []SecretInput{{Key: "", Value: "v"}}})
	add("secret key", err)
	_, err = client.Identity.Providers.AddSecret(ctx, "p", "", "v", nil, "")
	add("add secret", err)
	_, err = client.Identity.Providers.Attach(ctx, "p", bad, "")
	add("provider attach runtime", err)
	_, err = client.NetworkPolicies.Create(ctx, "", CreateNetworkPolicyOptions{})
	add("policy name", err)
	_, err = client.NetworkPolicies.Create(ctx, "n", CreateNetworkPolicyOptions{Rules: []NetworkPolicyRuleInput{{Destination: ""}}})
	add("rule destination", err)
	_, err = client.NetworkPolicies.Attach(ctx, "p", bad, "")
	add("policy attach runtime", err)
	_, err = client.Storage.Buckets.Create(ctx, "", CreateBucketOptions{})
	add("bucket name", err)
	_, err = client.Storage.Mounts.Attach(ctx, bad, MountInput{Kind: "bucket", Path: "/mnt/x", Bucket: "b"})
	add("mount runtime", err)
	for name, err := range calls {
		if !IsKind(err, ErrorKindInvalidArgument) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestClientContextAndCancellationBehavior(t *testing.T) {
	client, closeServer := validationClient(t)
	defer closeServer()
	var nilContext context.Context
	if _, err := client.Runtime.Get(nilContext, testRuntimeID); !IsKind(err, ErrorKindInvalidArgument) {
		t.Fatalf("nil ctx=%v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := client.Runtime.Get(ctx, testRuntimeID)
	if !IsKind(err, ErrorKindAbort) {
		t.Fatalf("cancel err=%v", err)
	}
}
