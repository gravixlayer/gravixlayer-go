// Command 08-timeouts demonstrates the runtime's own time-to-live: set at
// creation, extended or shortened later, and independent of the caller's
// context deadlines.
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

	// The runtime dies by itself 300 seconds after boot unless killed first —
	// the TTL is the safety net when a caller crashes without cleanup.
	ttl := 300
	runtime, err := client.Runtime.Create(ctx, gravixlayer.CreateRuntimeOptions{
		Template:       "base-small",
		TimeoutSeconds: &ttl,
	})
	if err != nil {
		log.Fatalf("create runtime: %v", err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		client.Runtime.Kill(cleanup, runtime.RuntimeID)
	}()
	fmt.Println("timeout at:", runtime.TimeoutAt)

	// SetTimeout replaces the deadline absolutely — it is not additive.
	updated, err := client.Runtime.SetTimeout(ctx, runtime.RuntimeID, 600)
	if err != nil {
		log.Fatalf("set timeout: %v", err)
	}
	fmt.Println("extended to:", updated.TimeoutAt)
}
