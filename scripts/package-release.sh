#!/usr/bin/env bash
# Build on the target host and smoke-test the exact archive intended for distribution.
set -euo pipefail
cd "$(dirname "$0")/.."
os=$(go env GOHOSTOS)
arch=$(go env GOHOSTARCH)
[[ "${1:-}" == "$os-$arch" ]] || { echo "Expected target $os-$arch" >&2; exit 1; }

./scripts/build-release.sh
tag=$(git tag --points-at HEAD --list 'v[0-9]*')
out="dist/$tag/$os-$arch"
mkdir -p dist/packages
archive="dist/packages/lvx_${tag#v}_${os}_${arch}.tar.gz"
COPYFILE_DISABLE=1 tar -czf "$archive" LICENSE -C "$out" lvx THIRD_PARTY_NOTICES.txt

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
tar -xzf "$archive" -C "$work"
cmp "$work/LICENSE" LICENSE
cmp "$work/lvx" "$out/lvx"
cmp "$work/THIRD_PARTY_NOTICES.txt" "$out/THIRD_PARTY_NOTICES.txt"
cd "$work"
digest=$(shasum -a 256 lvx)
grep -Fxq "lvx SHA-256: ${digest%% *}" THIRD_PARTY_NOTICES.txt
# Use only the extracted executable, without Go, a checkout or cloud access.
export NO_COLOR=1
PATH="$work" ./lvx version
PATH="$work" ./lvx project init --name release-check --region us-west-2
[[ -s lvx-plan.yaml ]]
