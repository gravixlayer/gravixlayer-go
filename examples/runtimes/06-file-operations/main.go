// Command 06-file-operations demonstrates the filesystem plane: write,
// read, list, inspect, move, copy, and delete — all path-addressed,
// no shell required.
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

	files := client.Runtime.Files

	if _, err := files.CreateDirectory(ctx, runtime.RuntimeID, "/tmp/demo/sub", true, ""); err != nil {
		log.Fatalf("mkdir: %v", err)
	}
	if _, err := files.Write(ctx, runtime.RuntimeID, "/tmp/demo/hello.txt", "hello from the files API", gravixlayer.WriteFileOptions{}); err != nil {
		log.Fatalf("write: %v", err)
	}

	file, err := files.Read(ctx, runtime.RuntimeID, "/tmp/demo/hello.txt", 0, 0)
	if err != nil {
		log.Fatalf("read: %v", err)
	}
	fmt.Println("read:", file.Content)

	info, err := files.GetInfo(ctx, runtime.RuntimeID, "/tmp/demo/hello.txt")
	if err != nil {
		log.Fatalf("info: %v", err)
	}
	fmt.Println("size:", info.Info.Size, "bytes, mode:", info.Info.Mode)

	listing, err := files.List(ctx, runtime.RuntimeID, "/tmp/demo")
	if err != nil {
		log.Fatalf("list: %v", err)
	}
	for _, entry := range listing.Files {
		fmt.Printf("  %s %8d %s\n", entry.Mode, entry.Size, entry.Name)
	}

	if _, err := files.Copy(ctx, runtime.RuntimeID, "/tmp/demo/hello.txt", "/tmp/demo/sub/copy.txt", false, false); err != nil {
		log.Fatalf("copy: %v", err)
	}
	if _, err := files.Move(ctx, runtime.RuntimeID, "/tmp/demo/sub/copy.txt", "/tmp/demo/moved.txt", true); err != nil {
		log.Fatalf("move: %v", err)
	}
	if _, err := files.Delete(ctx, runtime.RuntimeID, "/tmp/demo/moved.txt", false); err != nil {
		log.Fatalf("delete: %v", err)
	}
	fmt.Println("copy, move, and delete all applied")
}
