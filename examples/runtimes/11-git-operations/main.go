// Command 11-git-operations demonstrates the git plane: clone, branch,
// stage, commit, and inspect — executed inside the runtime without a shell.
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	gravixlayer "github.com/gravixlayer/gravixlayer-go"
)

func main() {
	client, err := gravixlayer.NewClient()
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	runtime, err := client.Runtime.Create(ctx, gravixlayer.CreateRuntimeOptions{Template: "base-small"})
	if err != nil {
		log.Fatalf("create runtime: %v", err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		client.Runtime.Kill(cleanup, runtime.RuntimeID)
	}()

	// Clone a small public repository. AuthToken covers private remotes;
	// Depth limits history for speed.
	git := client.Runtime.Git
	clone, err := git.Clone(ctx, runtime.RuntimeID, "https://github.com/octocat/Hello-World.git", "/workspace/hello", gravixlayer.GitCloneOptions{Depth: 1})
	if err != nil {
		log.Fatalf("clone: %v", err)
	}
	if !clone.Success {
		log.Fatalf("clone failed: %s", clone.Stderr)
	}
	fmt.Println("cloned")

	if _, err := git.CreateBranch(ctx, runtime.RuntimeID, "/workspace/hello", "example-branch", ""); err != nil {
		log.Fatalf("create branch: %v", err)
	}
	if _, err := git.Checkout(ctx, runtime.RuntimeID, "/workspace/hello", "example-branch"); err != nil {
		log.Fatalf("checkout: %v", err)
	}

	if _, err := client.Runtime.Files.Write(ctx, runtime.RuntimeID, "/workspace/hello/NEW.txt", "added by the example", gravixlayer.WriteFileOptions{}); err != nil {
		log.Fatalf("write: %v", err)
	}
	if _, err := git.Add(ctx, runtime.RuntimeID, "/workspace/hello", []string{"NEW.txt"}); err != nil {
		log.Fatalf("add: %v", err)
	}
	if _, err := git.Commit(ctx, runtime.RuntimeID, "/workspace/hello", "example commit", gravixlayer.GitCommitOptions{}); err != nil {
		log.Fatalf("commit: %v", err)
	}

	status, err := git.Status(ctx, runtime.RuntimeID, "/workspace/hello")
	if err != nil {
		log.Fatalf("status: %v", err)
	}
	fmt.Println("status:", status.Stdout)
}
