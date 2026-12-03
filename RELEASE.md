# Release process

This document is the complete release lifecycle for the SDK. Releases are
immutable once published — read the retraction section before tagging.

## Versioning policy

- Semantic versioning, tags with a `v` prefix: `v0.1.0`, `v1.2.3`.
- While the major version is `0`, minor releases may add surface and patch
  releases are strictly backwards-compatible fixes. Breaking changes before
  `v1.0.0` are batched and called out at the top of the changelog section.
- The `Version` constant in `client.go` must always equal the version being
  tagged; `scripts/release.sh` and the release workflow both refuse to
  proceed on a mismatch.
- If the module ever reaches `v2.0.0`, Go requires the module path to gain a
  `/v2` suffix. That is a deliberate, separate decision — never tag `v2.0.0`
  without it.

## How to cut a release

Two valid paths, same guarantees — the tag always drives
`.github/workflows/release.yml`, which re-runs the complete verification
suite on the exact tagged commit, validates that the tag, the `Version`
constant, and the changelog agree, creates the GitHub release with notes
extracted mechanically from the changelog section (prerelease tags publish
as GitHub prereleases), confirms module-proxy indexing, and then builds a
clean consumer module against the published version straight from the proxy
— proof the release is consumable, not just visible.

### Automated (normal path)

Push to `main` with a release-prefixed commit message, or dispatch the
**Auto Release** workflow manually:

| Commit prefix | Effect |
|---|---|
| `patch: <notes>` | bump patch (`0.1.0` → `0.1.1`) and release |
| `minor: <notes>` | bump minor (`0.1.0` → `0.2.0`) and release |
| `release: <notes>` | release the current version constant as-is |

The automation updates the `Version` constant, moves the changelog's
`## [Unreleased]` content into a dated `## [X.Y.Z]` section, commits the
bump, tags `vX.Y.Z`, and pushes both. It refuses to bump across the major
boundary — `v2.0.0` requires the `/v2` module-path suffix, which is a
deliberate migration, not a version edit. Its own `Bump version:` commits
never retrigger it.

### Manual (fallback path)

1. Finalize `CHANGELOG.md`: rename the `## [Unreleased]` section to
   `## [X.Y.Z] - YYYY-MM-DD` and add a fresh empty `## [Unreleased]` above it.
2. Set `const Version` in `client.go` to `X.Y.Z`.
3. Commit everything; the tree must be clean.
4. Run:

   ```bash
   ./scripts/release.sh vX.Y.Z
   ```

   The script enforces every precondition, runs the full verification suite
   (formatting, vet, unit tests, race detector, the 85% coverage gate,
   cross-compilation for Linux/macOS/Windows, examples, Staticcheck, and
   govulncheck), pushes the branch, creates the annotated tag, pushes it,
   and triggers Go module proxy indexing.

Nothing else is a valid release path. Do not create tags or GitHub releases
through the web UI — the workflow accepts tags from any source, but the
automation exists so no precondition can be skipped by mistake.

## How pkg.go.dev publishing works

There is no publishing step. `pkg.go.dev` mirrors the Go module proxy:
once the public repository has a semver tag and anyone (normally the release
automation) fetches that version through `proxy.golang.org`, indexing happens
automatically and documentation renders within minutes at
`https://pkg.go.dev/github.com/gravixlayer/gravixlayer-go`.

The Apache-2.0 `LICENSE` file is required for documentation rendering —
pkg.go.dev hides documentation for modules without a recognized license.

## Immutability and retraction

- A published version is **permanent**. The module proxy is append-only: a
  tag can never be changed, moved, or truly withdrawn. Deleting the tag on
  GitHub does not remove the version from the proxy.
- Never force-push or re-tag a released version.
- If a release is genuinely broken, publish a new patch version and add a
  `retract` directive to `go.mod` in that release, for example:

  ```
  retract v0.2.0 // broken streaming deadline handling
  ```

  Retraction hides the version from `go get` resolution and pkg.go.dev
  version listings while keeping the ecosystem reproducible.

## Verification gates

`./scripts/verify.sh` is the single source of truth. CI on every pull
request, the release workflow on every tag, and maintainers locally all run
the identical script. If a gate needs to change, it changes in that one file.

The Docker verification image (`docker build .`) reproduces the same gates in
a pristine, network-isolated-from-credentials container and runs in CI as a
separate job.

## Support policy

- The latest minor release line receives fixes.
- Security-relevant fixes are released as patch versions promptly and noted
  at the top of the changelog section.
