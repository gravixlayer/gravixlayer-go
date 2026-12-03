// Command 20-web-service demonstrates running an HTTP service inside the
// runtime: start it in the background, then reach it through the runtime's
// own network — the pattern for testing servers, previewing apps, and
// exercising integration suites.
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

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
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

	// Write the service source and start it detached.
	service := `from http.server import BaseHTTPRequestHandler, HTTPServer
class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        body = b"hello from inside the runtime\n"
        self.send_response(200)
        self.send_header("content-type", "text/plain")
        self.send_header("content-length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def log_message(self, *args):
        pass
HTTPServer(("0.0.0.0", 8080), Handler).serve_forever()
`
	if _, err := client.Runtime.Files.Write(ctx, runtime.RuntimeID, "/tmp/service.py", service, gravixlayer.WriteFileOptions{}); err != nil {
		log.Fatalf("write service: %v", err)
	}
	handle, err := client.Runtime.StartCommand(ctx, runtime.RuntimeID, gravixlayer.StartCommandOptions{
		RunCommandOptions: gravixlayer.RunCommandOptions{Command: "python3", Args: []string{"/tmp/service.py"}},
	})
	if err != nil {
		log.Fatalf("start service: %v", err)
	}
	fmt.Println("service pid:", handle.PID)
	defer handle.Kill(context.Background(), "SIGTERM")

	// Reach it through the runtime's own loopback — proof the process serves.
	time.Sleep(time.Second) // one beat for the listener to bind
	probe, err := client.Runtime.RunCommand(ctx, runtime.RuntimeID, gravixlayer.RunCommandOptions{
		Command: "sh",
		Args:    []string{"-c", "wget -qO- http://127.0.0.1:8080/ || curl -fsS http://127.0.0.1:8080/"},
	})
	if err != nil {
		log.Fatalf("probe service: %v", err)
	}
	fmt.Print("service answered: ", probe.Stdout)
}
