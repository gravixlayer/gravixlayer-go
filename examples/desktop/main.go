// Command desktop demonstrates the desktop plane: component lifecycle,
// status inspection, and direct input control — mouse movement, clicks,
// and keyboard typing at the display level. Requires a desktop template.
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

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	runtime, err := client.Runtime.Create(ctx, gravixlayer.CreateRuntimeOptions{Template: "desktop-small"})
	if err != nil {
		log.Fatalf("create runtime: %v", err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		client.Runtime.Kill(cleanup, runtime.RuntimeID)
	}()

	// Components reports whether the desktop stack is present and which
	// pieces (display, input, window manager) are alive.
	status, err := client.Runtime.Desktop.Components(ctx, runtime.RuntimeID)
	if err != nil {
		log.Fatalf("desktop components: %v", err)
	}
	fmt.Println("desktop present:", status.Present)
	for _, component := range status.Components {
		fmt.Printf("  %-12s %s/%s\n", component.Name, component.Active, component.Sub)
	}

	// Input is accepted only after the display pipeline is enabled — the
	// server rejects input before that with a validation error.
	if _, err := client.Runtime.Display.Enable(ctx, runtime.RuntimeID, nil); err != nil {
		log.Fatalf("enable display: %v", err)
	}
	fmt.Println("display enabled")

	// Input control operates at the display level: what a human at the
	// machine would do, the API does.
	if err := client.Runtime.Desktop.MoveMouse(ctx, runtime.RuntimeID, 400, 300); err != nil {
		log.Fatalf("move mouse: %v", err)
	}
	if err := client.Runtime.Desktop.LeftClick(ctx, runtime.RuntimeID, 400, 300); err != nil {
		log.Fatalf("click: %v", err)
	}
	fmt.Println("clicked at 400,300")

	// Write types text with an optional per-key delay in milliseconds.
	if err := client.Runtime.Desktop.Write(ctx, runtime.RuntimeID, "typed by the desktop API", 0); err != nil {
		log.Fatalf("write: %v", err)
	}
	fmt.Println("typed text")

	// Component lifecycle: restart a piece of the desktop stack by name.
	if len(status.Components) > 0 {
		name := status.Components[0].Name
		if _, err := client.Runtime.Desktop.RestartComponent(ctx, runtime.RuntimeID, name); err != nil {
			log.Printf("restart %s: %v", name, err)
		} else {
			fmt.Println("restarted component:", name)
		}
	}
}
