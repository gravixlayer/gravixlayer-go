// Command 18-reconnect demonstrates reattaching to an existing runtime by
// id: state survives client restarts, so a fresh process resumes control
// exactly where the last one left off.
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

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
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

	if _, err := client.Runtime.Files.Write(ctx, runtime.RuntimeID, "/tmp/persisted.txt", "written before reconnect", gravixlayer.WriteFileOptions{}); err != nil {
		log.Fatalf("write: %v", err)
	}

	// Simulate a process restart: the only thing carried over is the id.
	reconnected, err := client.Runtime.Connect(ctx, runtime.RuntimeID)
	if err != nil {
		log.Fatalf("connect: %v", err)
	}
	fmt.Println("reconnected to:", reconnected.RuntimeID, "status", reconnected.Status)

	file, err := client.Runtime.Files.Read(ctx, runtime.RuntimeID, "/tmp/persisted.txt", 0, 0)
	if err != nil {
		log.Fatalf("read: %v", err)
	}
	fmt.Println("state survived:", file.Content)
}
