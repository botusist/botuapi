#!/usr/bin/env sh
set -eu

mkdir -p bin
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
  -trimpath \
  -ldflags "-s -w" \
  -o bin/botuapi-linux-amd64 ./cmd/botuapi
sha256sum bin/botuapi-linux-amd64 > bin/botuapi-linux-amd64.sha256
