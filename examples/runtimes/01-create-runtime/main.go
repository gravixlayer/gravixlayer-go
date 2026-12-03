// Command 01-create-runtime demonstrates the smallest complete lifecycle:
// create a runtime, inspect its record, and kill it. Every later example
// builds on this shape.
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

	// Create blocks until the runtime is running. The template selects the
	// machine image; TimeoutSeconds is the runtime's own time-to-live.
	runtime, err := client.Runtime.Create(ctx, gravixlayer.CreateRuntimeOptions{
		Template: "base-small",
	})
	if err != nil {
		log.Fatalf("create runtime: %v", err)
	}
	// The cleanup context is independent of ctx: the runtime must die even
	// when the example's own deadline already expired.
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		if _, err := client.Runtime.Kill(cleanup, runtime.RuntimeID); err != nil {
			log.Printf("kill runtime %s: %v", runtime.RuntimeID, err)
		}
	}()

	fmt.Println("id:", runtime.RuntimeID)
	fmt.Println("status:", runtime.Status)
	fmt.Println("template:", runtime.Template, "cloud:", runtime.Cloud, "region:", runtime.Region)
	fmt.Println("shape:", runtime.CPUCount, "vcpu /", runtime.MemoryMB, "MiB /", runtime.DiskSizeMB, "MiB disk")
	fmt.Println("guest:", runtime.OS, runtime.Arch, "ip:", runtime.IPAddress)
}
