#!/usr/bin/env bash
# release.sh — tag and publish a release of the SDK.
#
# Usage:
#
#   ./scripts/release.sh v0.2.0
#
# The script enforces every precondition before anything leaves the machine:
#
#   1. the argument is a valid semver tag (vX.Y.Z, optional pre-release)
#   2. the working tree is clean and the tag does not already exist
#   3. the `Version` constant in client.go matches the tag
#   4. CHANGELOG.md has a finalized `## [X.Y.Z]` section for the release
#   5. the full verification gate suite passes (./scripts/verify.sh)
#
# It then creates an annotated tag, pushes the current branch and the tag,
# and triggers Go module proxy indexing so pkg.go.dev renders the new version
# within minutes. GitHub release notes are created by the tag-driven release
# workflow in .github/workflows/release.yml — never by hand.
set -euo pipefail

cd "$(dirname "$0")/.."

MODULE="github.com/gravixlayer/gravixlayer-go"

fail() {
    echo "release: $*" >&2
    exit 1
}

tag="${1:-}"
[ -n "$tag" ] || fail "usage: ./scripts/release.sh vX.Y.Z"

# Semver with v prefix: vMAJOR.MINOR.PATCH with optional -pre.release and +build.
echo "$tag" | grep -qE '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$' \
    || fail "'$tag' is not a valid semantic version tag (expected vX.Y.Z)"

version="${tag#v}"

git rev-parse --is-inside-work-tree >/dev/null 2>&1 || fail "not inside a git repository"
[ -z "$(git status --porcelain)" ] || fail "working tree is not clean — commit everything first"
! git rev-parse -q --verify "refs/tags/$tag" >/dev/null 2>&1 || fail "tag $tag already exists locally"
if git ls-remote --exit-code --tags origin "$tag" >/dev/null 2>&1; then
    fail "tag $tag already exists on origin — Go module versions are immutable, pick a new version"
fi

# The Version constant is the runtime-reported SDK version and must agree with
# the tag exactly; a mismatch means the release metadata was not updated.
constant="$(grep -E '^const Version = "' client.go | sed -E 's/^const Version = "([^"]+)".*/\1/')"
[ "$constant" = "$version" ] \
    || fail "client.go Version is '$constant' but the tag is '$tag' — update the constant first"

grep -qE "^## \[${version}\]" CHANGELOG.md \
    || fail "CHANGELOG.md has no '## [${version}]' section — finalize the changelog before tagging"

echo "==> running full verification gates"
./scripts/verify.sh

branch="$(git rev-parse --abbrev-ref HEAD)"
echo "==> pushing branch ${branch}"
git push origin "$branch"

echo "==> tagging ${tag}"
git tag -a "$tag" -m "Release ${tag}"
git push origin "$tag"

# Trigger module proxy indexing immediately rather than waiting for the first
# consumer fetch. The proxy can take a moment to observe the new tag, so poll
# bounded; failure here is not fatal because indexing is lazy and automatic.
echo "==> triggering Go module proxy indexing for ${tag}"
indexed=""
for _ in $(seq 1 24); do
    if GOPROXY="https://proxy.golang.org" GOFLAGS=-mod=mod \
        go list -m "${MODULE}@${tag}" >/dev/null 2>&1; then
        indexed="yes"
        break
    fi
    sleep 5
done
if [ -n "$indexed" ]; then
    echo "==> ${tag} is live on the module proxy; pkg.go.dev will render it shortly"
    echo "    https://pkg.go.dev/${MODULE}@${tag}"
else
    echo "==> proxy indexing did not complete within two minutes; it happens lazily" >&2
    echo "    on first fetch — no action needed, the release itself is complete" >&2
fi

echo "==> release ${tag} published; the GitHub release notes are created by the release workflow"
