// Command agents demonstrates source inference, build/deploy, invocation,
// streaming, and deterministic cleanup. Set AGENT_SOURCE_DIR to a Python agent
// project before running it.
package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"time"

	gravixlayer "github.com/gravixlayer/gravixlayer-go"
)

func main() {
	directory := os.Getenv("AGENT_SOURCE_DIR")
	if directory == "" {
		log.Fatal("set AGENT_SOURCE_DIR to an agent project directory")
	}
	client, err := gravixlayer.NewClient()
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	deployment, err := client.Agents.Deploy(ctx, gravixlayer.DeployAgentOptions{
		Source:       gravixlayer.AgentSource{Directory: directory},
		Build:        gravixlayer.AgentBuildConfig{Name: "go-sdk-agent-example"},
		Deploy:       gravixlayer.AgentDeployConfig{Protocols: []string{"http"}},
		PollInterval: 2 * time.Second,
		BuildTimeout: 15 * time.Minute,
	})
	if err != nil {
		log.Fatalf("deploy agent: %v", err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		if _, err := client.Agents.Destroy(cleanup, deployment.AgentID); err != nil {
			log.Printf("destroy agent %s: %v", deployment.AgentID, err)
		}
	}()
	fmt.Println("agent:", deployment.AgentID, deployment.Endpoint)

	var response map[string]any
	if err := client.Agents.Invoke(ctx, deployment.AgentID, gravixlayer.AgentInvokeParams{
		Input: map[string]any{"message": "hello from Go"},
	}, &response); err != nil {
		log.Fatalf("invoke agent: %v", err)
	}
	fmt.Printf("invoke response: %#v\n", response)

	stream, err := client.Agents.Stream(ctx, deployment.AgentID, gravixlayer.AgentInvokeParams{
		Input: map[string]any{"message": "stream a short answer"},
	})
	if err != nil {
		log.Fatalf("stream agent: %v", err)
	}
	defer stream.Close()
	for {
		event, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			log.Fatalf("receive agent event: %v", err)
		}
		fmt.Printf("event %s: %s\n", event.Event, event.Data)
	}
}
