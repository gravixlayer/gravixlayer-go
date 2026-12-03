// Command 14-terminal-sessions demonstrates interactive terminals: a real
// PTY inside the runtime with input, output streaming, resize, and signals —
// the substrate for shells, editors, and REPLs.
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

	// The shell defaults to /bin/bash; Cols/Rows shape the initial window.
	session, err := client.Runtime.PTY.Create(ctx, runtime.RuntimeID, gravixlayer.CreatePtyOptions{
		Cols: 100,
		Rows: 30,
	})
	if err != nil {
		log.Fatalf("create pty: %v", err)
	}
	fmt.Println("pty session:", session.SessionID)
	defer client.Runtime.PTY.Kill(context.Background(), runtime.RuntimeID, session.SessionID)

	// Output streams as the terminal produces it.
	stream, err := client.Runtime.PTY.Stream(ctx, runtime.RuntimeID, session.SessionID)
	if err != nil {
		log.Fatalf("stream pty: %v", err)
	}
	defer stream.Close()
	// Drain output in the background; terminals block on a full pipe.
	go func() {
		for {
			event, err := stream.Recv()
			if err != nil {
				return
			}
			if event.Type == "output" {
				fmt.Print(string(event.Data))
			}
		}
	}()

	// Input is bytes: terminal control sequences work exactly as typed.
	if _, err := client.Runtime.PTY.SendText(ctx, runtime.RuntimeID, session.SessionID, "echo hello-from-pty\n"); err != nil {
		log.Fatalf("send input: %v", err)
	}
	time.Sleep(time.Second) // let the shell echo back before resizing

	if _, err := client.Runtime.PTY.Resize(ctx, runtime.RuntimeID, session.SessionID, 120, 40); err != nil {
		log.Fatalf("resize: %v", err)
	}
	fmt.Println("resized to 120x40")
}
