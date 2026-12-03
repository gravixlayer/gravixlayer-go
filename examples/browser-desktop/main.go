// Command browser-desktop demonstrates browser control, screenshots, browser
// events, desktop status, and input convenience methods.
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
	runtime, err := client.Runtime.Create(ctx, gravixlayer.CreateRuntimeOptions{Template: "desktop"})
	if err != nil {
		log.Fatalf("create desktop runtime: %v", err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		if _, err := client.Runtime.Kill(cleanup, runtime.RuntimeID); err != nil {
			log.Printf("kill runtime %s: %v", runtime.RuntimeID, err)
		}
	}()

	browser, err := client.Runtime.Browser.Open(ctx, runtime.RuntimeID, gravixlayer.BrowserOpenOptions{URL: "https://example.com"})
	if err != nil {
		log.Fatalf("open browser: %v", err)
	}
	fmt.Println("browser:", browser.BrowserID)
	navigation, err := client.Runtime.Browser.Navigate(ctx, runtime.RuntimeID, browser.BrowserID, "https://example.com", gravixlayer.NavigateOptions{WaitUntil: "load"})
	if err != nil {
		log.Fatalf("navigate: %v", err)
	}
	fmt.Println("page:", navigation.Title, navigation.URL)

	screenshot, err := client.Runtime.Browser.Screenshot(ctx, runtime.RuntimeID, browser.BrowserID, gravixlayer.BrowserScreenshotOptions{Format: "png", FullPage: true})
	if err != nil {
		log.Fatalf("screenshot: %v", err)
	}
	fmt.Println("screenshot:", screenshot.Format, screenshot.Width, "x", screenshot.Height)

	status, err := client.Runtime.Desktop.Components(ctx, runtime.RuntimeID)
	if err != nil {
		log.Fatalf("desktop status: %v", err)
	}
	fmt.Println("desktop present:", status.Present, "components:", len(status.Components))
	if err := client.Runtime.Desktop.MoveMouse(ctx, runtime.RuntimeID, 100, 100); err != nil {
		log.Fatalf("move mouse: %v", err)
	}
}
