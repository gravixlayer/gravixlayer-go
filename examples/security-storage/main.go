// Command security-storage demonstrates network policies, managed buckets,
// runtime attachment, and mount lifecycle. Resource names are made unique by
// the caller through the environment when account policy requires it.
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

	// Named control-plane resources get a per-run suffix: a failed run can
	// leave orphans behind, and fixed names would collide with them.
	suffix := fmt.Sprintf("%d", time.Now().UnixNano()%1000000)
	policyName := "go-sdk-example-policy-" + suffix
	bucketName := "go-sdk-example-bucket-" + suffix

	policy, err := client.NetworkPolicies.Create(ctx, policyName, gravixlayer.CreateNetworkPolicyOptions{
		EgressMode:  "allowlist",
		Description: "Allow HTTPS to one documentation host",
		Rules: []gravixlayer.NetworkPolicyRuleInput{{
			Destination: "example.com",
			Port:        443,
			Protocol:    "tcp",
		}},
	})
	if err != nil {
		log.Fatalf("create network policy: %v", err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		if _, err := client.NetworkPolicies.Delete(cleanup, policy.ID, ""); err != nil {
			log.Printf("delete policy %s: %v", policy.ID, err)
		}
	}()
	fmt.Println("policy:", policy.ID)

	bucket, err := client.Storage.Buckets.Create(ctx, bucketName, gravixlayer.CreateBucketOptions{})
	if err != nil {
		log.Fatalf("create bucket: %v", err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		if _, err := client.Storage.Buckets.Delete(cleanup, bucket.ID); err != nil {
			log.Printf("delete bucket %s: %v", bucket.ID, err)
		}
	}()
	fmt.Println("bucket:", bucket.ID)

	// Buckets provision asynchronously: creation returns before the backend
	// storage is verified, and mounting requires the active state. Poll the
	// bucket until it reaches it.
	for {
		current, err := client.Storage.Buckets.Get(ctx, bucket.ID)
		if err != nil {
			log.Fatalf("poll bucket: %v", err)
		}
		if current.Status == "active" {
			break
		}
		if current.Status == "error" {
			log.Fatalf("bucket failed to provision: %s", current.Error)
		}
		select {
		case <-ctx.Done():
			log.Fatalf("bucket did not become active: %v", ctx.Err())
		case <-time.After(2 * time.Second):
		}
	}
	fmt.Println("bucket active")

	runtime, err := client.Runtime.Create(ctx, gravixlayer.CreateRuntimeOptions{
		Template:         "base-small",
		NetworkPolicyIDs: []string{policy.ID},
		Mounts: []gravixlayer.MountInput{{
			Kind:   "bucket",
			Bucket: bucket.ID,
			Path:   "/data",
			Mode:   "rw",
		}},
	})
	if err != nil {
		log.Fatalf("create runtime: %v", err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		if _, err := client.Runtime.Kill(cleanup, runtime.RuntimeID); err != nil {
			log.Printf("kill runtime %s: %v", runtime.RuntimeID, err)
		}
	}()
	mounts, err := client.Storage.Mounts.List(ctx, runtime.RuntimeID)
	if err != nil {
		log.Fatalf("list mounts: %v", err)
	}
	fmt.Println("mounts:", len(mounts.Mounts))
}
