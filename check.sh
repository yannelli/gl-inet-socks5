#!/bin/sh
set -eu
cd "$(dirname "$0")"

unformatted=$(gofmt -l ./*.go ./tools/*.go)
if [ -n "$unformatted" ]; then
    printf 'Run gofmt on:\n%s\n' "$unformatted" >&2
    exit 1
fi
go vet ./...
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go vet ./...
go test -race -timeout 30s ./...
node --check view.js
luac -p rpc.lua
sh -n autosocks.init
python3 build.py
