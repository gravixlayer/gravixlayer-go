// Command 16-ssh-access demonstrates enabling SSH on a runtime: the API
// provisions the daemon, returns the connection coordinates and the
// private key material once.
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

	// EnableSSH returns the private key exactly once — store it if needed;
	// regenerateKeys=true rotates the pair and invalidates the old one.
	info, err := client.Runtime.EnableSSH(ctx, runtime.RuntimeID, false)
	if err != nil {
		log.Fatalf("enable ssh: %v", err)
	}
	fmt.Println("connect with:", info.ConnectCmd)
	fmt.Println("username:", info.Username, "port:", info.Port)

	status, err := client.Runtime.SSHStatus(ctx, runtime.RuntimeID)
	if err != nil {
		log.Fatalf("ssh status: %v", err)
	}
	fmt.Println("ssh enabled:", status.Enabled)
}
