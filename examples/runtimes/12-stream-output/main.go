// Command 12-stream-output demonstrates streaming command output: stdout
// and stderr arrive as the process produces them instead of in one batch
// at exit — the right shape for long-running work.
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

	// The handlers fire as chunks arrive; the returned result still carries
	// the final exit code and aggregated output.
	result, err := client.Runtime.RunCommandStreaming(ctx, runtime.RuntimeID, gravixlayer.RunCommandOptions{
		Command: "sh",
		Args:    []string{"-c", "for i in 1 2 3; do echo tick-$i; sleep 1; done; echo boom >&2"},
	}, gravixlayer.CommandHandlers{
		OnStdout: func(chunk string) { fmt.Println("live stdout:", chunk) },
		OnStderr: func(chunk string) { fmt.Println("live stderr:", chunk) },
		OnExit:   func(code int) { fmt.Println("exited with", code) },
	})
	if err != nil {
		log.Fatalf("stream command: %v", err)
	}
	fmt.Println("final exit code:", result.ExitCode)
}
