// Command 07-metrics demonstrates both metrics planes: the tenant-shaped
// usage gauges and the point-in-time guest snapshot with load averages,
// file descriptors, and per-packet network counters.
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

	// Tenant metrics: the control plane's usage-shaped view.
	metrics, err := client.Runtime.Metrics(ctx, runtime.RuntimeID)
	if err != nil {
		log.Fatalf("metrics: %v", err)
	}
	fmt.Printf("cpu %.1f%%  memory %.0f/%.0f MiB  load %.2f %.2f %.2f\n",
		metrics.CPUUsage, metrics.MemoryUsage, metrics.MemoryTotal,
		metrics.LoadAvg1m, metrics.LoadAvg5m, metrics.LoadAvg15m)

	// Live metrics: one snapshot straight from the guest's own counters.
	live, err := client.Runtime.MetricsLive(ctx, runtime.RuntimeID)
	if err != nil {
		log.Fatalf("live metrics: %v", err)
	}
	fmt.Println("kernel:", live.KernelVersion, "uptime:", live.UptimeSeconds, "s")
	fmt.Println("processes:", live.ProcessCount, "open fds:", live.OpenFDs)
	fmt.Printf("disk %.1f/%.1f GiB used\n",
		float64(live.DiskUsedBytes)/(1<<30), float64(live.DiskTotalBytes)/(1<<30))
	fmt.Println("network rx packets:", live.NetworkRxPackets, "tx packets:", live.NetworkTxPackets, "egress drops:", live.NetworkEgressDrops)
}
