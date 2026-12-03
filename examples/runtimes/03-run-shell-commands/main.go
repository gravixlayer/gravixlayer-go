// Command 03-run-shell-commands demonstrates foreground command execution:
// arguments, working directory, environment, exit codes, and stderr capture.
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

	// Command is the executable; Args pass through without shell re-quoting.
	result, err := client.Runtime.RunCommand(ctx, runtime.RuntimeID, gravixlayer.RunCommandOptions{
		Command:    "sh",
		Args:       []string{"-c", "pwd && echo out && echo err >&2 && exit 3"},
		WorkingDir: "/tmp",
		Environment: map[string]string{
			"EXAMPLE_ONLY": "visible to this command alone",
		},
	})
	if err != nil {
		log.Fatalf("run command: %v", err)
	}

	fmt.Println("exit code:", result.ExitCode)
	fmt.Println("success:", result.Success) // false here: the script exits 3
	fmt.Println("duration:", result.DurationMS, "ms")
	fmt.Println("stdout:", result.Stdout)
	fmt.Println("stderr:", result.Stderr)
}
