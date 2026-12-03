# Gravix Layer Go SDK

`github.com/gravixlayer/gravixlayer-go` is the official Go client for Gravix Layer. It provides context-first, concurrency-safe access to runtimes, command and code execution, filesystem operations, PTYs, Git, published services, browser/display/desktop automation, templates, snapshots, agents, secret providers, network policies, and storage mounts.

The SDK is intentionally lean: it uses the Go standard library, a shared HTTP/2-capable transport, explicit contexts, typed errors, and no generated RPC or reflection-heavy abstraction layer.

## Install

```bash
go get github.com/gravixlayer/gravixlayer-go
```

Go 1.25 or newer is required. The repository verification image builds with the latest patched Go toolchain while preserving that minimum language-version requirement.

## Configure

The client reads these environment variables by default:

| Variable | Purpose | Default |
| --- | --- | --- |
| `GRAVIXLAYER_API_KEY` | API key | required unless `WithAPIKey` is supplied |
| `GRAVIXLAYER_BASE_URL` | API base URL | `https://api.gravixlayer.ai` |
| `GRAVIXLAYER_CLOUD` | default cloud | `gravix` |
| `GRAVIXLAYER_REGION` | default region | `us-central-1` |

```go
client, err := gravixlayer.NewClient(
    gravixlayer.WithAPIKey("..."),
    gravixlayer.WithTimeout(60*time.Second),
    gravixlayer.WithMaxRetries(3),
)
if err != nil {
    log.Fatal(err)
}
defer client.Close()
```

Plaintext HTTP base URLs are accepted only for loopback development endpoints. Authentication headers are never attached to cross-origin absolute URLs.

## Quick start

```go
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

    runtime, err := client.Runtime.Create(ctx, gravixlayer.CreateRuntimeOptions{
        Template: "base-small",
    })
    if err != nil {
        log.Fatal(err)
    }
    defer client.Runtime.Kill(context.Background(), runtime.RuntimeID)

    result, err := client.Runtime.RunCommand(ctx, runtime.RuntimeID, gravixlayer.RunCommandOptions{
        Command: "echo",
        Args:    []string{"hello"},
    })
    if err != nil {
        log.Fatal(err)
    }
    fmt.Print(result.Stdout)
}
```

Use a separate cleanup context in production applications so expiration of the operation context does not prevent resource cleanup; the complete examples demonstrate that pattern.

## Runtimes, commands, and code

```go
runtime, err := client.Runtime.Create(ctx, gravixlayer.CreateRuntimeOptions{
    Template:         "base-small",
    EnvVars:          map[string]string{"MODE": "batch"},
    Metadata:         map[string]any{"job": "example"},
    NetworkPolicyIDs: []string{"policy-id"},
})
```

Runtime lifecycle operations include `Get`, `List`, `Connect`, `Kill`, `Pause`, `Resume`, `Fork`, `SetTimeout`, `Metrics`, `EnableSSH`, `DisableSSH`, and `SSHStatus`.

Commands support foreground, streaming, and background execution:

```go
result, err := client.Runtime.RunCommand(ctx, runtime.RuntimeID, gravixlayer.RunCommandOptions{
    Command: "sh",
    Args:    []string{"-c", "printf hello"},
})

stream, err := client.Runtime.StreamCommand(ctx, runtime.RuntimeID, opts)
defer stream.Close()
event, err := stream.Recv()

handle, err := client.Runtime.StartCommand(ctx, runtime.RuntimeID,
    gravixlayer.StartCommandOptions{RunCommandOptions: opts})
finished, err := handle.Wait(ctx, gravixlayer.CommandHandlers{
    OnStdout: func(chunk string) { fmt.Print(chunk) },
})
```

Code execution supports Python by default, persistent contexts, streaming results, rich output values, and execution errors:

```go
code, err := client.Runtime.RunCode(ctx, runtime.RuntimeID, gravixlayer.RunCodeOptions{
    Code:     "print('hello')",
    Language: "python",
})
```

## Filesystem, PTY, Git, and services

Filesystem operations include `Read`, `Write`, `Delete`, `List`, chunked `Upload`/`UploadFile`, ranged and whole-file `Download`, ordered concurrent `WriteMany`, directories, metadata, permissions, move/copy/chown, find/replace, and watch streams.

```go
_, err = client.Runtime.Files.Write(ctx, id, "/workspace/input.txt", "data", gravixlayer.WriteFileOptions{})
file, err := client.Runtime.Files.Read(ctx, id, "/workspace/input.txt", 0, 0)
```

PTY sessions can be driven directly or through a stateful `PtyHandle` with bounded output buffering, input/resize/signal helpers, detach semantics, and exit waiting:

```go
session, err := client.Runtime.PTY.Create(ctx, id, gravixlayer.CreatePtyOptions{})
pty, err := client.Runtime.PTY.Handle(id, session.SessionID)
err = pty.Connect(ctx, gravixlayer.PtyHandleCallbacks{
    OnData: func(data []byte) { fmt.Print(string(data)) },
})
```

Guest Git operations include clone, status, branch list, checkout, pull, fetch, push, add, commit, and branch create/delete. Published services expose guest ports through token-aware `ServiceHandle` values with same-origin credential confinement and first-class HTTP verb helpers.

## Browser, display, and desktop automation

`client.Runtime.Browser` supports browser lifecycle, navigation, actions, selectors/references/coordinates, screenshots, snapshots, evaluation, scrolling, dialogs, targets, downloads, PDF generation, live view control, event streams, isolated contexts, storage state, emulation, interception, authentication, extensions, CDP endpoints, approvals, cookies, recordings, profiles, replay, and browser fork operations.

`client.Runtime.Display` provides screen input/output, clipboard, windows, applications, accessibility snapshots/actions, actions batches, view control, and recordings. `client.Runtime.Desktop` exposes typed desktop component status/log paging plus concise mouse and keyboard conveniences.

## Templates and snapshots

The fluent builder serializes the exact image specification while retaining idiomatic Go chaining:

```go
spec := gravixlayer.MustTemplateBuilder("analytics", "Reproducible analytics image").
    FromImage("python:3.12-slim").
    VCPU(2).Memory(2048).Disk(4096).
    PipInstall("pandas").
    AddTextFile("/workspace/ready", "ok\n", 0644, "root").
    ReadyCmd(gravixlayer.WaitForFileCommand("/workspace/ready"), 30)

status, err := client.Templates.BuildAndWait(ctx, spec, "", "",
    5*time.Second, 15*time.Minute, func(update *gravixlayer.TemplateBuildStatus) {
        fmt.Println(update.Phase, update.ProgressPercent)
    })
```

Templates also support raw map specifications, Dockerfile-based builds, in-place template rebuilds, build event streams, inspection, listing, snapshot metadata, and deletion.

Snapshots support cold/hot capture, listing filters, activation state, deletion, and bounded fan-out forks. Runtime creation can boot directly from a snapshot through `CreateRuntimeOptions.Snapshot`.

## Agents

Agent deployment reads a source directory deterministically, excludes secrets and volatile local files, infers supported Python agent frameworks and interpreter configuration, loads project environment files without mutating process state, builds an image, waits for completion, deploys it, invokes it, and streams events.

```go
deployment, err := client.Agents.Deploy(ctx, gravixlayer.DeployAgentOptions{
    Source: gravixlayer.AgentSource{Directory: "./agent"},
    Build:  gravixlayer.AgentBuildConfig{Name: "my-agent"},
    Deploy: gravixlayer.AgentDeployConfig{Protocols: []string{"http"}},
})
```

Explicit source files can be supplied instead of a directory. Endpoint resolution is cached, invalidated on invocation failure, and protected by a mutex for concurrent use.

## Identity, network policies, and storage

- `client.Identity.Providers` manages secret providers, secrets, and runtime attachment.
- `client.NetworkPolicies` manages policies/rules and runtime attachment. Multi-rule creation rolls back the policy if a rule is rejected, avoiding a partially configured policy.
- `client.Storage.Buckets` manages managed and external buckets; `client.Storage.Mounts` validates and manages runtime mounts.

Bucket and Git mounts are validated before network I/O, including normalized absolute mount paths, mode compatibility, credential pair requirements, HTTPS Git clone URLs, and field combinations.

## Errors, retries, and deadlines

All SDK failures use `*gravixlayer.Error`:

```go
if gravixlayer.IsKind(err, gravixlayer.ErrorKindRateLimit) {
    var apiErr *gravixlayer.Error
    if errors.As(err, &apiErr) {
        seconds, ok := apiErr.RetryAfterSeconds()
        _, _ = seconds, ok
    }
}
```

Error kinds cover API, authentication, rate-limit, server, bad-request, connection, timeout, abort, and invalid-argument failures. Authentication failures use a fixed public message rather than echoing sensitive response material.

Retry behavior is deliberate:

- `429` responses are retried according to the retry budget.
- `502`, `503`, and `504` are retried only for replayable methods.
- Backoff is exponential with jitter and honors `Retry-After` within a bounded maximum.
- Unary deadlines cover the entire exchange including retries.
- Established streams are not killed by the unary deadline; a read-idleness watchdog detects dead peers while allowing legitimate long-running streams.

## Concurrency and performance posture

The `Client` is safe for concurrent use. The transport reuses connections across high fan-out workloads, negotiates HTTP/2 where available, uses keepalives, bounds error bodies, and avoids unnecessary request/response copies. Batch file writes use bounded concurrency and preserve input order. PTY output buffers are bounded. Agent endpoint caches are mutex-protected and size-bounded.

The SDK has no third-party runtime dependencies.

## Examples

Runnable examples live in [`examples/`](examples/):

- `examples/runtime` — lifecycle, command execution, filesystem I/O, background commands
- `examples/templates` — fluent template builder and build waiting
- `examples/snapshots` — capture and fork snapshots
- `examples/agents` — source inference, deploy, invoke, stream, cleanup
- `examples/browser-desktop` — browser and desktop automation
- `examples/security-storage` — network policy, bucket, mount, and cleanup

The examples are a nested module so documentation programs do not dilute the library's coverage gate. Compile them with:

```bash
cd examples
go test ./...
```

Set `GRAVIXLAYER_API_KEY` before running an example against the live API. `examples/agents` also requires `AGENT_SOURCE_DIR`.

## Verification

`./scripts/verify.sh` runs every gate — formatting, vet, tests, race detector, the 85% coverage minimum, cross-compilation, examples, Staticcheck, and govulncheck — and is the single source of truth shared by local development, CI, and the release workflow:

```bash
./scripts/verify.sh
```

The repository also includes a reproducible Docker verification build:

```bash
docker build .
```

The Docker build executes the same gates in a pristine container without requiring cloud credentials. The final scratch image contains `/coverage.out` as a verification artifact. The release process is documented in [RELEASE.md](RELEASE.md).

## Design notes

Go receives one context-first API rather than separate synchronous/asynchronous surfaces: goroutines and cancellation are native to the language. Service methods take explicit runtime IDs instead of duplicating every method on a large bound object; stateful entities that benefit from connection state, such as commands and PTYs, have first-class handles. This keeps the API idiomatic and small while preserving the same operations and wire outcomes.

## License

Copyright 2026 Gravix Layer Inc. Licensed under the [Apache License, Version 2.0](LICENSE).
