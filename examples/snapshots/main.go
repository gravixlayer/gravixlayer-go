// Command snapshots demonstrates capturing a runtime and forking isolated
// children from that point-in-time state.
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

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	runtime, err := client.Runtime.Create(ctx, gravixlayer.CreateRuntimeOptions{Template: "base-small"})
	if err != nil {
		log.Fatalf("create runtime: %v", err)
	}
	defer killRuntime(client, runtime.RuntimeID)

	if _, err := client.Runtime.Files.Write(ctx, runtime.RuntimeID, "/workspace/state.txt", "snapshot state", gravixlayer.WriteFileOptions{}); err != nil {
		log.Fatalf("write state: %v", err)
	}
	snapshot, err := client.Snapshots.Create(ctx, runtime.RuntimeID, "go-sdk-example", gravixlayer.CreateSnapshotOptions{Kind: "cold"})
	if err != nil {
		log.Fatalf("create snapshot: %v", err)
	}
	fmt.Println("snapshot:", snapshot.ID)
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		if _, err := client.Snapshots.Delete(cleanup, snapshot.ID); err != nil {
			log.Printf("delete snapshot %s: %v", snapshot.ID, err)
		}
	}()

	fork, err := client.Snapshots.Fork(ctx, snapshot.ID, gravixlayer.ForkSnapshotOptions{Count: 2})
	if err != nil {
		log.Fatalf("fork snapshot: %v", err)
	}
	for _, child := range fork.Children {
		if child.Error != nil {
			log.Printf("fork child failed: %s", child.Error.Error)
			continue
		}
		fmt.Println("child:", child.Runtime.RuntimeID)
		defer killRuntime(client, child.Runtime.RuntimeID)
	}
}

func killRuntime(client *gravixlayer.Client, runtimeID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := client.Runtime.Kill(ctx, runtimeID); err != nil {
		log.Printf("kill runtime %s: %v", runtimeID, err)
	}
}
