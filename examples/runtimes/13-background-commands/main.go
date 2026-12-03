// Command 13-background-commands demonstrates detached execution: start a
// command, keep working while it runs, and collect it later — or kill it.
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

	// StartCommand returns immediately with a handle; the process keeps
	// running inside the runtime.
	handle, err := client.Runtime.StartCommand(ctx, runtime.RuntimeID, gravixlayer.StartCommandOptions{
		RunCommandOptions: gravixlayer.RunCommandOptions{
			Command: "sh",
			Args:    []string{"-c", "sleep 2; echo done"},
		},
	})
	if err != nil {
		log.Fatalf("start command: %v", err)
	}
	fmt.Println("background pid:", handle.PID)

	// Wait blocks until exit, streaming any output produced meanwhile.
	result, err := handle.Wait(ctx, gravixlayer.CommandHandlers{
		OnStdout: func(chunk string) { fmt.Println("stdout:", chunk) },
	})
	if err != nil {
		log.Fatalf("wait: %v", err)
	}
	fmt.Println("exit code:", result.ExitCode)
}
