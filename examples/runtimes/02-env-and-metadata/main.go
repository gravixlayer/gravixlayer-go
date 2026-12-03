// Command 02-env-and-metadata demonstrates environment variables and
// metadata: env vars land in the guest's command execution environment,
// metadata travels with the control-plane record for later inspection.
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

	runtime, err := client.Runtime.Create(ctx, gravixlayer.CreateRuntimeOptions{
		Template: "base-small",
		EnvVars: map[string]string{
			"APP_ENV":   "example",
			"GREETING":  "hello from env",
			"CACHE_DIR": "/tmp/cache",
		},
		Metadata: map[string]any{
			"owner":   "examples",
			"purpose": "env-and-metadata",
		},
	})
	if err != nil {
		log.Fatalf("create runtime: %v", err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		client.Runtime.Kill(cleanup, runtime.RuntimeID)
	}()

	// Env vars are visible to every command the runtime executes.
	result, err := client.Runtime.RunCommand(ctx, runtime.RuntimeID, gravixlayer.RunCommandOptions{
		Command: "sh",
		Args:    []string{"-c", "echo \"$GREETING ($APP_ENV)\""},
	})
	if err != nil {
		log.Fatalf("run command: %v", err)
	}
	fmt.Print(result.Stdout)

	// Metadata is control-plane data: read it back with Get.
	info, err := client.Runtime.Get(ctx, runtime.RuntimeID)
	if err != nil {
		log.Fatalf("get runtime: %v", err)
	}
	fmt.Println("metadata:", info.Metadata)
}
