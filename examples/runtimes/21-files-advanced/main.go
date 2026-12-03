// Command 21-files-advanced demonstrates the transfer and organization
// plane beyond basic read/write: batch writes, byte-uploads, downloads,
// copy/move, permissions, and content search-and-replace.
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

	files := client.Runtime.Files

	// WriteMany persists a batch in one call — the right shape when seeding
	// a project tree rather than round-tripping per file.
	if _, err := files.WriteMany(ctx, runtime.RuntimeID, []gravixlayer.WriteEntry{
		{Path: "/tmp/proj/main.txt", Data: []byte("entrypoint")},
		{Path: "/tmp/proj/lib/util.txt", Data: []byte("helpers")},
		{Path: "/tmp/proj/README.md", Data: []byte("# demo project")},
	}, gravixlayer.WriteManyOptions{}); err != nil {
		log.Fatalf("write many: %v", err)
	}
	fmt.Println("batch wrote 3 files")

	// Upload writes raw bytes — binary-safe, unlike the string-oriented Write.
	if _, err := files.Upload(ctx, runtime.RuntimeID, "/tmp/proj/blob.bin", []byte{0x00, 0x01, 0x02, 0xff}, gravixlayer.UploadOptions{}); err != nil {
		log.Fatalf("upload: %v", err)
	}

	// Download reads bytes back; offset/length enable ranged reads.
	data, err := files.Download(ctx, runtime.RuntimeID, "/tmp/proj/main.txt", 0, 0)
	if err != nil {
		log.Fatalf("download: %v", err)
	}
	fmt.Println("downloaded:", string(data))

	// Copy duplicates trees server-side; Move relocates them. Both avoid
	// downloading and re-uploading through the client.
	if _, err := files.Copy(ctx, runtime.RuntimeID, "/tmp/proj", "/tmp/proj-copy", true, false); err != nil {
		log.Fatalf("copy: %v", err)
	}
	if _, err := files.Move(ctx, runtime.RuntimeID, "/tmp/proj-copy/README.md", "/tmp/proj-copy/INTRO.md", false); err != nil {
		log.Fatalf("move: %v", err)
	}
	fmt.Println("copied tree, moved README to INTRO")

	// Permissions follow unix mode strings.
	if _, err := files.SetPermissions(ctx, runtime.RuntimeID, "/tmp/proj/main.txt", "0755"); err != nil {
		log.Fatalf("chmod: %v", err)
	}

	// Find searches by glob or content pattern; Replace rewrites in place —
	// DryRun previews the change set without committing it.
	found, err := files.Find(ctx, runtime.RuntimeID, "/tmp/proj-copy", gravixlayer.FindOptions{Glob: "*.txt"})
	if err != nil {
		log.Fatalf("find: %v", err)
	}
	fmt.Println("find *.txt hits:", len(found.Matches))

	preview, err := files.Replace(ctx, runtime.RuntimeID, "/tmp/proj-copy", "helpers", "utilities", gravixlayer.ReplaceOptions{Glob: "*.txt", DryRun: true})
	if err != nil {
		log.Fatalf("replace preview: %v", err)
	}
	fmt.Println("replace preview matches:", preview.TotalReplacements)
	if _, err := files.Replace(ctx, runtime.RuntimeID, "/tmp/proj-copy", "helpers", "utilities", gravixlayer.ReplaceOptions{Glob: "*.txt"}); err != nil {
		log.Fatalf("replace: %v", err)
	}
	fmt.Println("replace applied")
}
