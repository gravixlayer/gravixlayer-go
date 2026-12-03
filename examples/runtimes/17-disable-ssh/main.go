// Command 17-disable-ssh demonstrates turning SSH off: the daemon stops and
// the runtime answers shell access only through the API again.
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

	if _, err := client.Runtime.EnableSSH(ctx, runtime.RuntimeID, false); err != nil {
		log.Fatalf("enable ssh: %v", err)
	}
	fmt.Println("ssh enabled")

	if err := client.Runtime.DisableSSH(ctx, runtime.RuntimeID); err != nil {
		log.Fatalf("disable ssh: %v", err)
	}
	fmt.Println("ssh disabled")

	status, err := client.Runtime.SSHStatus(ctx, runtime.RuntimeID)
	if err != nil {
		log.Fatalf("ssh status: %v", err)
	}
	fmt.Println("ssh enabled:", status.Enabled)
}
