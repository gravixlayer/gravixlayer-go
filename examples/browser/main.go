// Command browser demonstrates the browser automation plane: open a headed
// or headless browser inside the runtime, navigate, read the page, drive
// elements, and capture evidence. Requires a browser-capable template.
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

	// The desktop template carries the browser and display components.
	runtime, err := client.Runtime.Create(ctx, gravixlayer.CreateRuntimeOptions{Template: "browser-small"})
	if err != nil {
		log.Fatalf("create runtime: %v", err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		client.Runtime.Kill(cleanup, runtime.RuntimeID)
	}()

	// Open launches the browser itself; headless skips the display pipeline.
	headless := true
	browser, err := client.Runtime.Browser.Open(ctx, runtime.RuntimeID, gravixlayer.BrowserOpenOptions{
		Headless: &headless,
		URL:      "https://example.com",
	})
	if err != nil {
		log.Fatalf("open browser: %v", err)
	}
	fmt.Println("browser:", browser.BrowserID)
	defer client.Runtime.Browser.Close(context.Background(), runtime.RuntimeID, browser.BrowserID)

	// Navigate with explicit wait semantics.
	nav, err := client.Runtime.Browser.Navigate(ctx, runtime.RuntimeID, browser.BrowserID, "https://example.com", gravixlayer.NavigateOptions{WaitUntil: "load"})
	if err != nil {
		log.Fatalf("navigate: %v", err)
	}
	fmt.Println("page:", nav.Title, "at", nav.URL)

	// Snapshot is the accessibility tree — the agent-native page reading.
	snapshot, err := client.Runtime.Browser.Snapshot(ctx, runtime.RuntimeID, browser.BrowserID, gravixlayer.BrowserSnapshotOptions{})
	if err != nil {
		log.Fatalf("snapshot: %v", err)
	}
	fmt.Println("snapshot:", len(snapshot.Elements), "interactive elements")

	// Evaluate runs JavaScript in the page and returns the value.
	eval, err := client.Runtime.Browser.Evaluate(ctx, runtime.RuntimeID, browser.BrowserID, "document.title + ' — ' + document.links.length + ' links'", gravixlayer.EvaluateOptions{})
	if err != nil {
		log.Fatalf("evaluate: %v", err)
	}
	fmt.Println("evaluated:", eval.Value)

	// Element actions address nodes by selector, text, or attributes.
	if _, err := client.Runtime.Browser.Click(ctx, runtime.RuntimeID, browser.BrowserID, gravixlayer.ElementTarget{By: "css", Value: "a"}, gravixlayer.BrowserActionOptions{}); err != nil {
		log.Printf("click: %v (page may have no visible link focus)", err)
	}

	// Screenshots return encoded image bytes plus dimensions.
	shot, err := client.Runtime.Browser.Screenshot(ctx, runtime.RuntimeID, browser.BrowserID, gravixlayer.BrowserScreenshotOptions{Format: "png", FullPage: true})
	if err != nil {
		log.Fatalf("screenshot: %v", err)
	}
	fmt.Println("screenshot:", shot.Format, shot.Width, "x", shot.Height)
}
