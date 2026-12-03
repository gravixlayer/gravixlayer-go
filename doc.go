// Package gravixlayer provides the official Go client for Gravix Layer.
//
// The client is context-first, safe for concurrent use, and organized by
// product surface: runtimes, files, PTYs, Git, published services, browser
// and desktop automation, templates, snapshots, agents, secret providers,
// network policies, and storage. Construct one client with NewClient, reuse
// it across application goroutines, and use context cancellation and the
// provided per-call options to control deadlines and retries.
//
// Configuration is read from GRAVIXLAYER_API_KEY, GRAVIXLAYER_BASE_URL,
// GRAVIXLAYER_CLOUD, and GRAVIXLAYER_REGION unless explicit ClientOption
// values are supplied. Errors are returned as *Error and can be classified
// with IsKind or inspected with errors.As.
package gravixlayer
