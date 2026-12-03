// Command 04-run-python-code demonstrates the code execution plane: source
// text in, structured results and captured logs out — no shell quoting,
// no temp files.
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

	result, err := client.Runtime.RunCode(ctx, runtime.RuntimeID, gravixlayer.RunCodeOptions{
		Language: "python",
		Code: `
import sys
print("python", sys.version.split()[0])
total = sum(range(100))
print("sum(0..99) =", total)
`,
	})
	if err != nil {
		log.Fatalf("run code: %v", err)
	}

	// Logs carry the captured print output line by line, split by stream.
	for _, line := range result.Logs.Stdout {
		fmt.Println("stdout:", line)
	}
	for _, line := range result.Logs.Stderr {
		fmt.Println("stderr:", line)
	}
	if result.Error != nil {
		if result.Error != nil {
			fmt.Println("error:", result.Error)
		} else {
			fmt.Println("completed without error")
		}
	} else {
		fmt.Println("completed without error")
	}
}
