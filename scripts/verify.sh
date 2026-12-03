#!/usr/bin/env bash
# verify.sh — the single source of truth for the SDK's verification gates.
#
# Every gate that must pass before a merge or release lives here and nowhere
# else: CI calls this script, the release workflow calls this script, and
# maintainers can run the exact release-equivalent verification locally with
# no cloud credentials:
#
#   ./scripts/verify.sh
#
# The script is intentionally dependency-free beyond the Go toolchain itself;
# staticcheck and govulncheck execute through pinned `go run` invocations so
# no repository dependency or binary installation is required.
set -euo pipefail

cd "$(dirname "$0")/.."

COVERAGE_MINIMUM="85.0"
STATICCHECK_VERSION="v0.8.2"
GOVULNCHECK_VERSION="v1.1.4"

step() {
    printf '\n==> %s\n' "$1"
}

step "gofmt"
unformatted="$(gofmt -l .)"
if [ -n "$unformatted" ]; then
    echo "gofmt required for:" >&2
    echo "$unformatted" >&2
    exit 1
fi

step "go vet"
go vet ./...

step "go test"
go test ./...

step "go test -race"
go test -race ./...

step "coverage >= ${COVERAGE_MINIMUM}%"
go test -coverprofile=cover.out ./...
coverage="$(go tool cover -func=cover.out | awk '/^total:/ { gsub(/%/, "", $3); print $3 }')"
echo "total coverage: ${coverage}%"
awk -v coverage="$coverage" -v minimum="$COVERAGE_MINIMUM" \
    'BEGIN { if ((coverage + 0) < (minimum + 0)) exit 1 }'

step "cross-compilation (linux, darwin, windows)"
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
    GOOS="${target%/*}" GOARCH="${target#*/}" go build ./...
done

step "examples: vet and compile"
(
    cd examples
    go vet ./...
    go test ./...
)

step "staticcheck ${STATICCHECK_VERSION}"
go run "honnef.co/go/tools/cmd/staticcheck@${STATICCHECK_VERSION}" ./...

step "govulncheck ${GOVULNCHECK_VERSION}"
go run "golang.org/x/vuln/cmd/govulncheck@${GOVULNCHECK_VERSION}" ./...

printf '\nALL VERIFICATION GATES PASSED (coverage %s%%)\n' "$coverage"
