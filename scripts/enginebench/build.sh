#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
test "$(zig version)" = 0.17.1
test "$(uname -sm)" = 'Linux x86_64'
mkdir -p bin
export CGO_ENABLED=0
go build -trimpath -ldflags '-s -w' -o bin/enginebench ./scripts/enginebench
go build -trimpath -ldflags '-s -w' -o bin/engine-go ./scripts/enginebench/goengine
zig build-exe scripts/enginebench/zigengine/main.zig -Osafe -fstrip -target x86_64-linux-musl -mcpu baseline -femit-bin=bin/engine-zig
if grep -qw sha_ni /proc/cpuinfo && grep -qw avx2 /proc/cpuinfo; then
    zig build-exe scripts/enginebench/zigengine/main.zig -Osafe -fstrip -target x86_64-linux-musl -mcpu baseline+sha+avx2 -femit-bin=bin/engine-zig-tuned
fi
