#!/usr/bin/env bash
# Cross-compile dbuildi for all platforms and package release archives.
# Usage: scripts/dist.sh [version]      (default: git describe, else "dev")
# Output: dist/*.tar.gz, dist/*.zip, dist/SHA256SUMS
set -euo pipefail

cd "$(dirname "$0")/.."
VERSION="${1:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}"
NAME=dbuildi
TARGETS=(
  "linux   amd64"
  "linux   arm64"
  "darwin  amd64"
  "darwin  arm64"
  "windows amd64"
  "windows arm64"
)

rm -rf dist && mkdir -p dist/stage
export CGO_ENABLED=0

for t in "${TARGETS[@]}"; do
  read -r os arch <<<"$t"
  base="${NAME}_${VERSION}_${os}_${arch}"
  dir="dist/stage/${base}"
  mkdir -p "$dir"
  bin="$NAME"; [ "$os" = windows ] && bin="${NAME}.exe"
  GOOS="$os" GOARCH="$arch" go build -trimpath \
    -ldflags "-s -w -X main.version=${VERSION}" -o "${dir}/${bin}" .
  cp README.md README.id.md "$dir"/
  if [ "$os" = windows ]; then
    (cd dist/stage && zip -qr "../${base}.zip" "${base}")
  else
    tar -C dist/stage -czf "dist/${base}.tar.gz" "${base}"
  fi
  echo "built ${base}"
done

rm -rf dist/stage
(cd dist && { sha256sum ./*.tar.gz ./*.zip 2>/dev/null || shasum -a 256 ./*.tar.gz ./*.zip; } | sed 's# \./# #' > SHA256SUMS)
echo; cat dist/SHA256SUMS
