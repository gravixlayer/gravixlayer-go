// Command templates demonstrates the fluent template builder and waiting for
// a reproducible image build.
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

	spec, err := gravixlayer.NewTemplateBuilder("go-sdk-example", "Example image built through the Go SDK")
	if err != nil {
		log.Fatal(err)
	}
	spec.FromImage("python:3.12-slim")
	spec.VCPU(2).Memory(2048).Disk(4096)
	spec.Run("python --version")
	spec.AddTextFile("/workspace/example.txt", "created at image build time\n", 0o644, "root")
	spec.Env("EXAMPLE", "true")
	spec.ReadyCmd(gravixlayer.WaitForFileCommand("/workspace/example.txt"), 30)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	status, err := client.Templates.BuildAndWait(ctx, spec, "", "", 5*time.Second, 14*time.Minute, func(update *gravixlayer.TemplateBuildStatus) {
		fmt.Printf("build %s: %s %d%%\n", update.BuildID, update.Phase, update.ProgressPercent)
	})
	if err != nil {
		log.Fatalf("build template: %v", err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		if _, err := client.Templates.Delete(cleanup, status.TemplateID); err != nil {
			log.Printf("delete template %s: %v", status.TemplateID, err)
		}
	}()
	fmt.Println("template ready:", status.TemplateID)
}
