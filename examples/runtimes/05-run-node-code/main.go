// Command 05-run-node-code demonstrates JavaScript execution through the
// same code plane the Python example uses — only the language changes.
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
		Language: "javascript",
		Code: `
console.log("node " + process.version);
const total = Array.from({length: 100}, (_, i) => i).reduce((a, b) => a + b, 0);
console.log("sum(0..99) =", total);
`,
	})
	if err != nil {
		log.Fatalf("run code: %v", err)
	}

	for _, line := range result.Logs.Stdout {
		fmt.Println("stdout:", line)
	}
	if result.Error != nil {
		fmt.Println("error:", result.Error)
	} else {
		fmt.Println("completed without error")
	}
}
