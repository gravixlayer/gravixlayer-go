// Command 15-code-contexts demonstrates persistent execution contexts:
// variables survive across runs inside one context, so multi-step programs
// build state incrementally instead of replaying setup every time.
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

	// A context is a persistent interpreter session inside the runtime.
	session, err := client.Runtime.CreateCodeContext(ctx, runtime.RuntimeID, "python", "/tmp")
	if err != nil {
		log.Fatalf("create context: %v", err)
	}
	fmt.Println("context:", session.ContextID)
	defer client.Runtime.DeleteCodeContext(context.Background(), runtime.RuntimeID, session.ContextID)

	// The first run binds a name; the second reads it — state persists.
	if _, err := client.Runtime.RunCode(ctx, runtime.RuntimeID, gravixlayer.RunCodeOptions{
		ContextID: session.ContextID,
		Code:      "accumulator = 41",
	}); err != nil {
		log.Fatalf("seed run: %v", err)
	}
	result, err := client.Runtime.RunCode(ctx, runtime.RuntimeID, gravixlayer.RunCodeOptions{
		ContextID: session.ContextID,
		Code:      "print('accumulator + 1 =', accumulator + 1)",
	})
	if err != nil {
		log.Fatalf("read run: %v", err)
	}
	for _, line := range result.Logs.Stdout {
		fmt.Println("stdout:", line)
	}
}
