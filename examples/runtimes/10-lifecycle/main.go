// Command 10-lifecycle demonstrates the full state machine: async creation
// with polling, pause, resume, and kill — plus fork, which clones a running
// runtime's exact disk and memory state.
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

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	// Wait=false opts into the async contract: creation returns as soon as
	// the durable creating row exists, and the caller polls for running.
	wait := false
	runtime, err := client.Runtime.Create(ctx, gravixlayer.CreateRuntimeOptions{
		Template: "base-small",
		Wait:     &wait,
	})
	if err != nil {
		log.Fatalf("create runtime: %v", err)
	}
	fmt.Println("accepted:", runtime.RuntimeID, "status", runtime.Status)
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		client.Runtime.Kill(cleanup, runtime.RuntimeID)
	}()

	for runtime.Status != "running" {
		time.Sleep(2 * time.Second)
		runtime, err = client.Runtime.Get(ctx, runtime.RuntimeID)
		if err != nil {
			log.Fatalf("poll runtime: %v", err)
		}
	}
	fmt.Println("running")

	// Pause freezes the guest; resume continues it with memory intact.
	if err := client.Runtime.Pause(ctx, runtime.RuntimeID); err != nil {
		log.Fatalf("pause: %v", err)
	}
	fmt.Println("paused")
	if err := client.Runtime.Resume(ctx, runtime.RuntimeID); err != nil {
		log.Fatalf("resume: %v", err)
	}
	fmt.Println("resumed")

	// Fork clones the runtime's exact state into independent children.
	fork, err := client.Runtime.Fork(ctx, runtime.RuntimeID, gravixlayer.ForkRuntimeOptions{Count: 2})
	if err != nil {
		log.Fatalf("fork: %v", err)
	}
	for _, child := range fork.Children {
		if child.Error != nil {
			fmt.Println("fork child failed:", child.Error.Error)
			continue
		}
		fmt.Println("forked child:", child.Runtime.RuntimeID, child.Runtime.Status)
	}
}
