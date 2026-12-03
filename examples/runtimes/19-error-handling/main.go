// Command 19-error-handling demonstrates the SDK's single error type:
// kind classification, HTTP status, the API error code, and the server
// request id for support correlation.
package main

import (
	"context"
	"errors"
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

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	// Get on a runtime that does not exist produces the API error shape.
	_, err = client.Runtime.Get(ctx, "runtime-that-does-not-exist")
	if err == nil {
		log.Fatal("expected an error for a missing runtime")
	}

	var apiErr *gravixlayer.Error
	if errors.As(err, &apiErr) {
		fmt.Println("kind:", apiErr.Kind)
		fmt.Println("http status:", apiErr.Status)
		fmt.Println("api code:", apiErr.Code)
		fmt.Println("request id:", apiErr.RequestID)
	}

	// Kind checks classify without string matching.
	if gravixlayer.IsKind(err, gravixlayer.ErrorKindBadRequest) ||
		gravixlayer.IsKind(err, gravixlayer.ErrorKindAPI) {
		fmt.Println("classified as a request/api error — the id was simply unknown")
	}

	// Client-side validation fails before any network call: empty command.
	runtime := "any-id"
	_, err = client.Runtime.RunCommand(ctx, runtime, gravixlayer.RunCommandOptions{})
	if gravixlayer.IsKind(err, gravixlayer.ErrorKindInvalidArgument) {
		fmt.Println("invalid argument rejected client-side, zero network cost")
	}
}
