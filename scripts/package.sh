#!/usr/bin/env bash
set -euo pipefail

tag="$1"
output="$2"
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-pre\.[0-9]+)?$ ]]
mkdir -p "$output"
for os in darwin linux; do
  for arch in amd64 arm64; do
    CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath \
      -ldflags "-s -w -X main.version=$tag" -o "$output/bothy" .
    tar -czf "$output/bothy_${os}_${arch}.tar.gz" -C "$output" bothy
  done
done
cd "$output"
shasum -a 256 ./*.tar.gz > checksums.txt
shasum -a 256 -c checksums.txt
