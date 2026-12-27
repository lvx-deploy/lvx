#!/usr/bin/env bash
# Build and verify a native CLI from the single release tag at HEAD.
set -euo pipefail
cd "$(dirname "$0")/.."

fail() {
    printf 'build-release: %s\n' "$1" >&2
    exit 1
}

require_clean_tree() {
    local changes
    changes=$(git status --porcelain=v1 --untracked-files=normal --ignore-submodules=none)
    [[ -z "$changes" ]] || fail "Commit or set aside all changes and untracked files before building."
}

[[ $# == 0 ]] || fail "Usage: ./scripts/build-release.sh (the version comes from the Git tag)"
require_clean_tree
commit=$(git rev-parse --verify HEAD)
tag=$(git tag --points-at "$commit" --list 'v[0-9]*')
number='(0|[1-9][0-9]*)'
[[ $tag =~ ^v${number}\.${number}\.${number}$ ]] ||
    fail "Expected exactly one vMAJOR.MINOR.PATCH tag at HEAD."
version=${tag#v}
built=$(date -u '+%Y-%m-%dT%H:%M:%SZ')
host_os=$(go env GOHOSTOS)
host_arch=$(go env GOHOSTARCH)
out="dist/$tag/$host_os-$host_arch"
mkdir -p "$out"
bundle=internal/lvxauth/build/bundle
sidecar="$bundle/lvx-auth-linux-amd64"
# Go embeds files relative to the package. Never reuse a previous or concurrent build's input.
mkdir "$bundle" || fail "Cannot create $bundle. Check for another release build or stale files."
cleanup() {
    rm -f "$sidecar"
    rmdir "$bundle"
    if [[ -n ${stage:-} ]]; then
        rm -f "$stage/lvx" "$stage/deps.json" "$stage/THIRD_PARTY_NOTICES.txt"
        rmdir "$stage"
    fi
}
stage=
trap cleanup EXIT
stage=$(mktemp -d "$out/.build.XXXXXXXX")

# The sidecar runs on the service instance, independently of the operator's platform.
GOOS=linux GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=0 GOWORK=off go build \
    -mod=readonly -trimpath -ldflags="-s -w" -o "$sidecar" ./cmd/lvx-auth
if command -v sha256sum >/dev/null; then
    digest=$(sha256sum "$sidecar")
else
    digest=$(shasum -a 256 "$sidecar")
fi
digest=${digest%% *}
[[ $digest =~ ^[0-9a-f]{64}$ ]] || fail "Could not verify the lvx-auth SHA-256."

pkg=lvx-deploy/internal/version
GOOS="$host_os" GOARCH="$host_arch" GOWORK=off go build \
    -mod=readonly -trimpath -buildvcs=true -tags lvx_embedded_auth \
    -ldflags "-X $pkg.CurrentCLIVer=$version -X $pkg.GitCommit=$commit -X $pkg.BuildTime=$built -X lvx-deploy/internal/lvxauth/build.linuxAMD64SHA256=$digest" \
    -o "$stage/lvx" .

# Collect each target's package graph while the embedded sidecar is still available.
GOOS=linux GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=0 GOWORK=off go list \
    -mod=readonly -deps -json=Dir,Module,Standard ./cmd/lvx-auth > "$stage/deps.json"
GOOS="$host_os" GOARCH="$host_arch" GOWORK=off go list \
    -mod=readonly -deps -json=Dir,Module,Standard -tags lvx_embedded_auth . >> "$stage/deps.json"
GOOS="$host_os" GOARCH="$host_arch" GOWORK=off go run -mod=readonly ./scripts/release-notices \
    "$stage/lvx" < "$stage/deps.json" > "$stage/THIRD_PARTY_NOTICES.txt"

require_clean_tree
[[ $(git rev-parse HEAD) == "$commit" && $(git rev-parse "refs/tags/$tag^{commit}") == "$commit" ]] ||
    fail "HEAD or the release tag changed during the build."
report=$(NO_COLOR=1 "$stage/lvx" version)
for field in "Version:    $version" "Commit:     ${commit:0:8}" "Built:      $built"; do
    grep -Fxq "$field" <<< "$report" || fail "Unexpected version output. Expected $field"
done
mv "$stage/THIRD_PARTY_NOTICES.txt" "$out/THIRD_PARTY_NOTICES.txt"
mv "$stage/lvx" "$out/lvx"
printf '%s\nlvx-auth linux/amd64 SHA-256: %s\nBuilt %s/lvx\n' "$report" "$digest" "$out"
