#!/bin/sh
# Cross-compiles the Windows executable.
set -e
cd "$(dirname "$0")"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-H windowsgui -s -w" -o LocalAICodingManager.exe .
echo "Built LocalAICodingManager.exe"
