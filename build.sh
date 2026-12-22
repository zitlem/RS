#!/usr/bin/env bash
# Builds every release file into dist/. Usage: ./build.sh v1.0.0
set -euo pipefail
cd "$(dirname "$0")"
version=${1:-dev}
mkdir -p dist
for target in linux/amd64 linux/arm64 linux/arm darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
    os=${target%/*} arch=${target#*/}
    name="rsd-$os-$arch"
    if [ "$os" = windows ]; then name="$name.exe"; fi
    CGO_ENABLED=0 GOOS=$os GOARCH=$arch GOARM=6 go build -trimpath -ldflags "-s -w -X main.version=$version" -o "dist/$name" .
done
cp rsd.sh rsd.ps1 dist/
cd dist
if command -v sha256sum >/dev/null; then sha256sum rsd-* >checksums.txt; else shasum -a 256 rsd-* >checksums.txt; fi
