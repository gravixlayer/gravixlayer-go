# gravixlayer-go examples

Runnable examples for the Go SDK, mirroring the TypeScript and Python series.
Each directory is a self-contained program; every one creates its own runtime
and cleans it up on exit.

## Running

```sh
export GRAVIXLAYER_API_KEY=...
cd examples
go run ./runtimes/01-create-runtime
```

The module uses a `replace` directive against the parent checkout, so the
examples always exercise the SDK source in this repository.

## Runtimes — the core series

| Example | What it covers |
|---|---|
| `runtimes/01-create-runtime` | create, inspect the record, kill |
| `runtimes/02-env-and-metadata` | environment variables and control-plane metadata |
| `runtimes/03-run-shell-commands` | foreground commands: args, cwd, env, exit codes |
| `runtimes/04-run-python-code` | the code execution plane with Python |
| `runtimes/05-run-node-code` | the code execution plane with JavaScript |
| `runtimes/06-file-operations` | write, read, list, info, copy, move, delete |
| `runtimes/07-metrics` | tenant metrics plus the live guest snapshot |
| `runtimes/08-timeouts` | runtime time-to-live, absolute replacement |
| `runtimes/09-list-and-inspect` | paginated listing and record inspection |
| `runtimes/10-lifecycle` | async create with polling, pause, resume, fork |
| `runtimes/11-git-operations` | clone, branch, stage, commit, status |
| `runtimes/12-stream-output` | streaming stdout/stderr as chunks arrive |
| `runtimes/13-background-commands` | detached commands, wait, handles |
| `runtimes/14-terminal-sessions` | interactive PTY: input, output, resize |
| `runtimes/15-code-contexts` | persistent interpreter state across runs |
| `runtimes/16-ssh-access` | enabling SSH, connection coordinates |
| `runtimes/17-disable-ssh` | turning SSH off again |
| `runtimes/18-reconnect` | reattaching to a runtime by id |
| `runtimes/19-error-handling` | the error type: kind, status, code, request id |
| `runtimes/20-web-service` | serving HTTP inside the runtime, publishing the port externally |
| `runtimes/21-files-advanced` | batch writes, uploads, downloads, copy/move, permissions, find/replace |

## Browser and desktop

| Example | What it covers |
|---|---|
| `browser` | open, navigate, accessibility snapshot, evaluate, element actions, screenshots |
| `desktop` | component status and lifecycle, mouse and keyboard input at the display |

The browser example uses the `browser-small` template, the desktop example
`desktop-small` — the base templates carry no browser or display components.

## Control plane topics

| Example | What it covers |
|---|---|
| `security-storage` | network policies, managed buckets, runtime attachment |
| `snapshots` | snapshot creation, listing, restore |
| `templates` | template inspection and custom builds |
