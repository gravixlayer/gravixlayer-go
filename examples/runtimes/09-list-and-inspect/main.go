// Command 09-list-and-inspect demonstrates listing the account's runtimes
// with pagination, and re-reading one runtime's live record — including
// whether wallet enforcement paused it.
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

	// List pages with limit/offset; Total counts every match across pages.
	page, err := client.Runtime.List(ctx, 10, 0)
	if err != nil {
		log.Fatalf("list runtimes: %v", err)
	}
	fmt.Println("total runtimes on account:", page.Total)
	for _, item := range page.Runtimes {
		fmt.Printf("  %s  %-9s  %s/%s  %s\n", item.RuntimeID, item.Status, item.Cloud, item.Region, item.Template)
	}

	info, err := client.Runtime.Get(ctx, runtime.RuntimeID)
	if err != nil {
		log.Fatalf("get runtime: %v", err)
	}
	fmt.Println("inspect:", info.RuntimeID, "status", info.Status,
		"started", info.StartedAt, "wallet-paused", info.WalletPaused)
}
