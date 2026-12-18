#!/bin/bash
set -e
export PATH=$HOME/workspace/toolchain/go/bin:$HOME/workspace/toolchain/root/usr/bin:$PATH
export LD_LIBRARY_PATH=$HOME/workspace/toolchain/root/usr/lib/x86_64-linux-gnu:$HOME/workspace/toolchain/root/lib/x86_64-linux-gnu
export GOPATH=$HOME/workspace/toolchain/gopath GOCACHE=$HOME/workspace/toolchain/gocache GOPROXY=off
cd "$(dirname "$0")/src"
x86_64-w64-mingw32-windres -O coff -o rsrc_windows_amd64.syso app.rc
GOOS=windows GOARCH=amd64 CGO_ENABLED=1 CC=x86_64-w64-mingw32-gcc go vet ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=1 CC=x86_64-w64-mingw32-gcc go build -ldflags "-H windowsgui -s -w" -o ../yousj-installer.exe .
# linux pack CLI for CI/testing
# linux GUI build needs vulkan headers; pack CLI tested via windows binary logic tests
echo BUILD_OK
ls -la ../yousj-installer.exe
