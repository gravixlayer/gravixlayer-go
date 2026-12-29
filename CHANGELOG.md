# Changelog

## [Unreleased]

## [0.1.15] - 2026-12-29

- Wrong-region errors expose their correction contract: `region` and `api_base`/`apiBase` are readable on the SDK error type whenever the server names them, so a misconfigured client sees exactly which endpoint to use. No automatic repin or retry — the error tells the truth once and the user fixes the configuration once.
- Region-aware endpoint selection: passing `WithRegion` now derives the endpoint — `https://api.<region>.gravixlayer.ai` — so transport and placement always agree, and creates in that client carry the region. An explicit `WithBaseURL` still wins for custom deployments. Region names are validated on the derivation path, where the name interpolates into the endpoint authority.
- Regionless clients no longer hardcode a placement default: `NewClient()` keeps the well-known endpoint and create bodies omit `region` entirely, so the server resolves the platform default — the default lives in one place and can never drift client-side. A missing region is no longer a client-side error; it never needed to be.
- Cloud now follows the identical contract as region: `NewClient()` no longer defaults cloud to `"gravix"` — runtime and template create bodies omit `cloud` entirely when none was chosen, so the server resolves the platform default placement (empty cloud means the platform's own cloud today) in exactly one place. A missing cloud is no longer a client-side error for the same reason a missing region is not one. Passing `WithCloud` or `GRAVIXLAYER_CLOUD` explicitly is carried into bodies exactly as before. Behavior only changes for callers who relied on the implicit cloud pin, and explicit-cloud callers are byte-identical.


## [0.1.14] - 2026-12-12

## [0.1.13] - 2026-12-12
### Added
- Runtime file upload parallel ranges now run over connection-isolated transports: HTTP/2 coalesces concurrent streams onto a single connection per pool — one ordered byte stream — so disjoint-range writers each own their wire. The client encodes no assumption about server throughput; how far disjoint-range parallelism scales is the platform's property to answer.
- `AnthropicComputerDriver` / `OpenAIComputerDriver` (`computer_use.go`) — computer-use drivers adapting model-native tool schemas onto the display surface: `MapAnthropicAction` / `MapOpenAIAction` pure mapping, `Tool()` provider schemas in capture geometry, `Execute` one `Act` round trip per step with `coordinate_space: "screenshot"` inverse-mapping.
- Recording archives: `ArchiveRecording` copies a recording's artifacts into durable platform storage; `RecordingArchives` lists the account inventory; `ArchiveVideo` / `ArchiveTrajectory` download artifacts after the runtime is destroyed.
- `Type` documents `secret_ref` — pass empty text with `params["secret_ref"]` and the secret resolves server-side.
- Streaming artifact downloads: `DownloadRecordVideo` / `DownloadRecordTrajectory` / `DownloadArchiveVideo` / `DownloadArchiveTrajectory` write to a local file in constant memory — artifacts run to multiple gigabytes at the encoder's bitrate ceiling over the recording duration cap, so prefer these over the bytes-returning variants for anything but small clips. Parent directories are created; a failed download removes the partial file rather than leaving an incomplete artifact masquerading as complete.

## [0.1.12] - 2026-12-08

- `ServiceOptions.ExpiresInSeconds`: the zero value now means the service never expires instead of defaulting to one hour — matching the server contract, where absent and zero are identical. Positive values are exact seconds, uncapped.

### Changed
- `RecordingStart` takes `BrowserRecordingOptions{Fps, Quality, Format}` instead of a bare params map — typed per the pre-1.0 refinement precedent, with `format` absent from the wire when unset.

### Fixed
- `BrowserDownloadResult` no longer drops the server's `sha256` — the digest is now on the result when `BrowserDownloadGetOptions.WantChecksum` is set, so callers can actually verify integrity. Previously the field was requested on the wire and silently discarded by typed parsing.

## [0.1.10] - 2026-12-08

### Added
- `BrowserOpenOptions` completeness: `Stealth` (automation-surface hygiene init script on every document), `AllowedDomains` (comma-separated main-frame navigation allowlist), `IgnoreCertErrors` (test environments only), and `Metadata` (operator key-value labels) — sent only when set, so default calls are wire-identical to before.
- `Downloads` takes `BrowserDownloadsOptions{WaitName, TimeoutMS, Filter, State, Limit, Offset}` — the server's listing controls (substring filter on filename/url, state selection, pagination). Pre-1.0 breaking refinement, following the `BrowserDownloadGetOptions` precedent: positional parameter lists do not scale.
- Wave-2 browser surfaces now carry wire-shape test coverage: open hardening fields, downloads filters, checksum threading, captcha-solver configuration, and the async-execution control plane.

## [0.1.9] - 2026-12-07

## [0.1.8] - 2026-12-07

### Added
- Browser surface completeness: `BrowserFingerprint` is now a typed struct carrying the full hardware-coherence block (`ScreenWidth`/`ScreenHeight`/`DevicePixelRatio`/`HardwareConcurrency`/`DeviceMemoryGB`/`WebGLVendor`/`WebGLRenderer`/`ColorDepth` plus the UA/geo/mobile claims), with omitempty wire semantics that are correct because a zero claim is never a valid persona. `CaptchaSolverConfig` types the solver-arming object (`KeySecretRef` required, vendor preset or explicit endpoint). Both replace the pass-through `map[string]any` fields on `BrowserOpenOptions` — a pre-1.0 breaking refinement toward typed-first-class surfaces.
- `Download` takes `BrowserDownloadGetOptions{MetaOnly, WantChecksum}` instead of a bare bool — `WantChecksum` returns the server's SHA-256 for integrity verification.

### Fixed
- Browser platform depth surface: `ActionCancel` cooperatively cancels a
  running command with truthful terminal replay; `Fetch` issues HTTP GET
  through the browser's own network stack; `PauseRules` sets declarative
  human-handoff triggers.
- Credential collection (`Identity.Collections`): mint one-time collection
  links so a human can type portal credentials into the hosted form —
  values land in a provider without ever crossing the agent's context.

## [0.1.7] - 2026-12-07

### Fixed
- `browser.go` rustfmt-equivalent drift corrected: the file shipped in the browser extraction surface was never passed through gofmt, which the release workflow correctly refused. No behavioral change.

## [0.1.6] - 2026-12-07

### Added
- Custom domains surface on `Client.Domains` — the full eleven-endpoint
  contract: `Create` / `List` / `Get` / `Verify` / `Delete` manage ownership
  challenges (the TXT record is presented verbatim in `Verification`, the
  exact name/value pair to publish); `Attach` / `ListRoutes` / `GetRoute` /
  `Repoint` / `Detach` / `Refresh` manage hostname routes (each route
  carries its CNAME instructions in `Dns`). `VerifyResult` embeds the
  verification object flat — the wire shape is one object — and parses
  `CheckError` as a nil-preserving pointer so the incomplete branch
  distinguishes "the authoritative check itself failed, retry" (true) from
  "the token is genuinely absent, fix the DNS" (false). `RouteTargetInput`
  enforces exactly-one-target client-side — `RuntimeID`+`Port` for a web
  service or `AgentID` for an agent endpoint — before any HTTP call, since
  the wire contract rejects a body carrying both or neither.
- Browser extraction/enterprise surface on `Runtime.Browser`: `WaitControl`
  blocks until the control mode completes a human handoff; `CaptchaSolve`
  injects a solver-issued challenge token into the detected widget;
  `ActionStatus` polls or long-polls an async command handle; `BiDiEndpoint`
  / `BiDiEndpointStop` manage the WebDriver-BiDi attach endpoint; `FillForm`
  fills many fields in one call with per-field outcomes. Actions accept
  exactly-once/async execution controls — `BrowserActionOptions` gains
  `IdempotencyKey` (browser-scoped dedupe with parameter-mismatch refusal)
  and `Wait` (a nil-preserving pointer: nil keeps synchronous behavior,
  explicit false opts into async acceptance whose outcome is collected
  through `ActionStatus`). `Fill` accepts `TotpSeed` for point-of-use
  RFC 6238 codes. `BrowserOpenOptions` gains `BlockResources` bandwidth
  policy, `Persona` seeded coherent fingerprints, and `SignAgentURL` /
  `SignKeySeed` request-signing identity.
- `BrowserActionResult` carries the full outcome shape: `InterruptedBy` /
  `Progress` / `ProgressTotal` for dialog-interrupted input, `FieldResults`
  for batch fills, and `CommandID` / `State` for async execution.


## [0.1.5] - 2026-12-06

### Performance
- Large whole-file uploads parallelize: `Upload` with a payload of 16 MiB or more writes disjoint absolute ranges four ways concurrently — the first range lands serially so no writer races the file's creation, every later range carries its own position, completion order is irrelevant because the ranges never overlap, and retrying a range is idempotent because an absolute write always lands the same bytes. Range sizing is `min(64 MiB, size/4)` so mid-large files use the full writer count. Appending keeps its exact serial chained shape, and small uploads stay a single round trip unchanged. Writes are context-cancellable at every range boundary.
- File uploads are raw streaming now: `Upload` / `UploadFile` send payload bytes directly as the request body instead of a multipart frame; the dead multipart encoder is gone.
- Whole-file downloads parallelize: `Download` probes with the first range, pins the exact size with one metadata call only when the probe comes back full, fetches the remaining exact ranges four ways concurrently, and assembles in order with a single exact-size allocation — the repeated append-copy growth of the serial loop is gone. Small files still complete in one round trip, explicit offset/length reads are unchanged. Measured against production: 512 MiB downloads at 79-97 MiB/s versus the ~55-65 MiB/s single-stream ceiling, checksum-verified.


### Fixed
- `AutoPause` documentation corrected: nil applies the platform posture, which is off — auto-pause is opt-in.

## [0.1.4] - 2026-12-04

### Added
- Idle auto-pause lifecycle surface: `CreateRuntimeOptions` accepts `AutoPause` / `IdlePauseSeconds`, `RuntimeInfo` reads back `AutoPause` / `IdlePauseSeconds` / `IdlePaused`, and `RuntimeService.SetIdleConfig(ctx, id, IdleConfig{...})` updates a live runtime — nil fields keep current values, an all-nil config fails client-side; `ForkRuntimeOptions` accepts `AutoPause` / `IdlePauseSeconds` overrides — nil inherits the parent's posture.

## [0.1.3] - 2026-12-03

### Performance

- Mutation stream pacing: POST/PUT/PATCH/DELETE request fires are spaced at a
  2ms per-client token bucket so a concurrent burst does not reach the server
  as one simultaneous clump. Reads (GET/HEAD/OPTIONS) are exempt, the first
  fire and any fire after the gap has elapsed never wait. Measured against
  the production API over 10 interleaved randomized rounds at n=100 creates:
  create p50 improved ~22ms median and p90 ~25ms in 8/10 rounds with wall
  time even or slightly better. `GRAVIXLAYER_H2_STREAM_GAP_US` overrides the
  gap in microseconds; 0 disables.
- Redundant DNS racing: when the primary resolver server has not answered
  within 25ms, a second server is queried concurrently and the first answer
  wins. Sequential failover only helps when a resolver fails outright — a
  merely-slow resolver is otherwise paid in full by every lookup. Measured:
  identical distributions with healthy resolvers (zero common-case cost),
  121ms to 26ms per lookup with a 120ms-delayed primary.
  `GRAVIXLAYER_DNS_RACE_MS` overrides the delay; 0 disables.
## [0.1.2] - 2026-12-03

### Added
- Removed the agents documentation section and example program: the agents API is not live, so the public surface must not advertise it. The README examples list now reflects the shipped structure (the runtime series, browser, desktop, templates, snapshots, security-storage) rather than superseded programs.
- Example 20-web-service now publishes the service port and probes it over the public service URL through the token-bound `Services.Connect` handle; new example 21-files-advanced covers batch writes, binary upload/download, server-side copy/move, permissions, and find/replace.
- Example corrections from live verification: the PTY example uses the default shell (the server validates the shell path), the browser and desktop examples use the size-tiered template names (`browser-small`, `desktop-small`), browser element targeting uses the `css` vocabulary, and the desktop example enables the display pipeline before input — the server rejects display input before enablement.
- Runnable examples now mirror the TypeScript and Python series: twenty numbered runtime programs under `examples/runtimes/` covering creation, environment and metadata, shell commands, the code execution plane for Python and JavaScript, file operations, both metrics planes, timeouts, listing, the full lifecycle including async creation and fork, git operations, streaming output, background commands, interactive terminals, code contexts, SSH management, reconnection, error handling, and in-guest web services — plus dedicated `browser` and `desktop` examples for the browser and display planes. The consolidated `runtime` and `browser-desktop` tours are superseded by the series and removed.

## [0.1.1] - 2026-12-03

### Added
- Client construction now primes TLS in the background: the process's first handshake otherwise pays one-time initialization (system root pool parse, crypto first-use, resolver setup) inside the first measured request. The prime runs once per process, never blocks construction, and touches no network for the handshake itself.

- `CreateRuntimeOptions` accepts `Wait` and `MCP`. With `Wait` false the API acknowledges creation immediately and the runtime boots asynchronously — the response reports status `creating` until provisioning finishes. `MCP` passes an MCP attach spec through at boot.
- `RuntimeInfo` carries `OS`, `Arch`, and `ErrorMessage`; the last holds the failure detail when a runtime enters the `error` state.
- `RuntimeInfo` carries `WalletPaused`, true when the runtime was paused by wallet enforcement rather than by an explicit lifecycle call. `RuntimeLiveMetrics` carries `NetworkEgressDrops`, the count of packets dropped on egress by the guest network stack.
- `RuntimeService.MetricsLive` reads a single point-in-time system snapshot straight from the guest: load averages, file-descriptor usage, process count, kernel version, per-packet network counters, and disk operation counts alongside the core usage gauges.
- `RuntimeMetrics` additionally decodes load averages, uptime, process count, and I/O-wait percentage when the API reports them.
- `AgentsService.GetQuota` reads the account's tier limits and live consumption across vCPU, memory, disk, and the API rate limits.
- `TemplatesService.RetryBuild` starts a fresh build from the same definition as a previous one, returning the new build's id.
- `SecretProvidersService.ListByType` lists the account's providers of one type (`oauth2`, `oidc`, or `api_key`).
- `SecretProvidersService.ListAPIKeys` lists a provider's or project's redacted API-key credentials — metadata, usage counters, and revocation state; key material is never returned.

- `AgentsService.GetBillingSummary` reads the account's usage and cost rollup for one billing period — cpu/ram/storage hours and costs, runtime counts, and per-cloud/per-region breakdowns.
- `AgentsService.GetBillingHistory` reads pages of metered runtime sessions.
- `AgentsService.GetUsageChart` reads time-bucketed usage series for the `runtimes`, `cpu-hours`, `ram-hours`, `storage`, and `costs` kinds.

## [0.2.1] - 2026-12-03

Retraction vehicle only: exists so the module proxy learns the retraction of v0.2.0. No user-facing changes — do not use.

## [0.2.0] - 2026-12-03

Accidentally tagged with a minor bump that should have been a patch. Retracted — use v0.1.1, which carries identical content.

## [0.1.0] - 2026-12-02

### Fixed

- Runtime metrics decoding now uses float64 for all numeric fields. Live
  production validation showed the platform reports fractional memory values
  (for example `1991.87109375`), which integer-typed fields could not decode.
- Collection-root requests no longer append a trailing slash to the URL.
  API routes are registered on exact collection paths and a trailing slash
  produces a 404, which previously broke network-policy creation and any
  other operation addressing a bare collection endpoint.

### Added

- Initial production-grade Go SDK for Gravix Layer.
- Context-first client construction with environment configuration, API-key authentication, custom base URLs, headers, timeouts, retry limits, and HTTP transport injection.
- High-throughput HTTP/2-capable transport with connection reuse, retry semantics aligned with the existing SDKs, `Retry-After` handling, exponential backoff with jitter, and bounded error-body processing.
- Typed error taxonomy covering API, authentication, rate-limit, server, bad-request, connection, timeout, abort, and invalid-argument failures.
- Runtime lifecycle, connect, timeout, metrics, pause/resume, fork, SSH, command execution, streaming commands, background command handles, code execution, streaming code execution, and persistent code contexts.
- Filesystem read/write/upload/download, batch writes, metadata, directories, permissions, move/copy/chown, watch streams, find, and replace.
- PTY creation, input, resize, signals, termination, and output streams.
- Guest Git clone, status, branch, checkout, fetch, pull, push, add, and commit operations.
- Published runtime services with token-authenticated service handles.
- Browser open/control/navigation/actions/snapshots/screenshots/evaluation/downloads/PDF/live view/events/contexts/storage/emulation/interception/authentication/extensions/CDP/approvals/recording/profile/replay/fork operations.
- Display and desktop automation, accessibility snapshots/actions, clipboard, windows, applications, view control, and recordings.
- Template build, build status/event streaming, list/get/snapshot/delete, and polling helpers.
- Snapshot create/list/get/activate/deactivate/delete/fork operations.
- Agent source archiving/building, deployment, endpoint discovery/caching, invocation, streaming, template listing, and destruction.
- Secret provider, secret, and runtime attachment management.
- Network policy/rule management and runtime attachment with transactional rule-create rollback behavior.
- Managed and external bucket registration plus runtime mount validation/attach/list/detach.
- Comprehensive `httptest` coverage for wire paths, request bodies, retries, error mapping, validation, streaming termination behavior, multipart uploads, concurrency behavior, command handles, and control-plane resources.
- Fluent template builder with validated image/Dockerfile exclusivity, resource minimums, readiness checks, build steps, in-memory and host file copies, recursive directory copies, Git clones, tags, and exact wire serialization.
- Agent project inference for framework, interpreter version, ports, serving target, project environment files, deterministic source archiving, and serving entrypoints.
- Typed desktop component status, component lifecycle results, and journal pages.
- Runnable examples for runtime operations, templates, snapshots, agents, browser/desktop automation, security, and storage.
- Reproducible Docker verification image and Docker ignore rules for credential-safe container builds.

### Fixed

- Command execution converts SDK timeout seconds to the command endpoint's milliseconds; code execution retains seconds.
- Streaming command and code requests use a 30-second response margin beyond guest deadlines and do not impose the unary total deadline on established streams.
- Established streams use a read-idleness watchdog so long-running active streams can continue while dead connections are cancelled.
- Background command responses accept numeric or string process IDs and reject malformed finished responses without exit state.
- Detached background command stream failures surface as transport errors rather than being misreported as process output.
- Batch file writes propagate transport/timeout/cancellation failures as batch failures while retaining per-file API failures in ordered results.
- Git operation wire paths and field names match the existing SDK contract.
- Template builds now inherit client cloud/region placement, expose SSE sequence IDs, and report failed builds as errors; snapshot capture/list timing and project filtering match the reference wire contract.
- Desktop component and journal operations now use the API's `name`, `op`, `max`, `priority`, and `cursor` fields.
- Published-service handles confine service tokens to the service origin and provide first-class verb and JSON helpers.
- PTY sessions have stateful buffered handles with exit waiting and detach semantics.
- Agent framework normalization rejects protocol names as frameworks, and empty agent sources are rejected before upload.
- Browser, file-range, command-signal, runtime-timeout, and code-timeout validation now reject malformed input before network I/O.
- Browser direct download, event, context, and raw operations validate runtime/browser/resource identifiers before network I/O.
- Runtime connection now performs the connect operation and returns fresh runtime state, matching the established client contract.
- Secret provider and network policy resource identifiers are validated consistently before network I/O; network policy paging and rule updates validate bounds and protocols.
- Runtime network-policy listing now hides the system-default policy client-side unless explicitly requested, matching the established SDK behavior.
- Published-service calls use the reference 60-second default deadline and refuse to follow cross-origin redirects that could disclose private service tokens.
- Browser storage export now unwraps the storage-state envelope, storage import/export wire bodies retain explicit empty context IDs, intercept clearing omits absent optional fields, and download deletion returns the API result.
- Agent source archives now use the complete reference exclusion set for secret dotenv files, caches, build outputs, bytecode, and metadata while preserving actual permission bits and refusing symlinks.
- SSE decoding now handles BOM only at stream start, CRLF/LF/CR line endings, comments, multi-line data, malformed retry fields, and final unterminated events without dropping data.
- Retry-After millisecond precedence now matches the reference clients; Retry-After values are clamped without floating-point overflow, backoff exponents are bounded, and jitter uses the lock-free `math/rand/v2` runtime source.
- SSH enable responses preserve an explicit server-provided disabled state instead of treating it as a missing field.
- PTY output retention is strictly bounded even when one output frame is larger than the retention budget.
- Browser PDF generation uses typed options/results with explicit boolean presence and exact reference wire defaults; browser raw-path escape hatches reject directory traversal.
- Command timeout and process-ID decoding reject values that cannot be represented safely on the host architecture.
- Removed panic-based template-builder construction; production construction is error-returning through `NewTemplateBuilder`.
- The verification image pins its patched Go base image by digest, and repository development uses the patched Go toolchain while retaining the documented Go 1.25 minimum language requirement.
- Release lifecycle automation: `scripts/verify.sh` as the single source of truth for all verification gates, `scripts/release.sh` enforcing preconditions and tagging, CI and tag-driven release workflows with pinned actions, automatic GitHub release notes extracted from the changelog, Go module proxy indexing, cross-compilation checks, and a documented release process in `RELEASE.md`.

