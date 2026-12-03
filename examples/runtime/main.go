// Command runtime demonstrates lifecycle, command execution, filesystem I/O,
// background commands, and cleanup with caller-owned contexts.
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
	if err := client.Connect(ctx); err != nil {
		log.Fatalf("connect: %v", err)
	}

	runtime, err := client.Runtime.Create(ctx, gravixlayer.CreateRuntimeOptions{Template: "base-small"})
	if err != nil {
		log.Fatalf("create runtime: %v", err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		if _, err := client.Runtime.Kill(cleanup, runtime.RuntimeID); err != nil {
			log.Printf("kill runtime %s: %v", runtime.RuntimeID, err)
		}
	}()
	fmt.Println("runtime:", runtime.RuntimeID)

	result, err := client.Runtime.RunCommand(ctx, runtime.RuntimeID, gravixlayer.RunCommandOptions{
		Command: "sh",
		Args:    []string{"-c", "printf 'hello from runtime\\n'"},
	})
	if err != nil {
		log.Fatalf("run command: %v", err)
	}
	fmt.Print(result.Stdout)

	if _, err := client.Runtime.Files.Write(ctx, runtime.RuntimeID, "/workspace/message.txt", "persisted by the API", gravixlayer.WriteFileOptions{}); err != nil {
		log.Fatalf("write file: %v", err)
	}
	file, err := client.Runtime.Files.Read(ctx, runtime.RuntimeID, "/workspace/message.txt", 0, 0)
	if err != nil {
		log.Fatalf("read file: %v", err)
	}
	fmt.Println("file:", file.Content)

	background, err := client.Runtime.StartCommand(ctx, runtime.RuntimeID, gravixlayer.StartCommandOptions{
		RunCommandOptions: gravixlayer.RunCommandOptions{
			Command: "sh",
			Args:    []string{"-c", "printf done"},
		},
	})
	if err != nil {
		log.Fatalf("start background command: %v", err)
	}
	finished, err := background.Wait(ctx, gravixlayer.CommandHandlers{})
	if err != nil {
		log.Fatalf("wait for command: %v", err)
	}
	fmt.Println("background exit:", finished.ExitCode)
}
