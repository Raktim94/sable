#!/bin/sh
# Build the Sable compiler from this checkout and install it. Needs Go 1.26+ (only to build the compiler;
# programs compiled by Sable need nothing). Usage: sh install.sh [prefix]   (default prefix: ~/.local)
set -eu
prefix="${1:-$HOME/.local}"
cd "$(dirname "$0")"
command -v go >/dev/null 2>&1 || { echo "error: Go 1.26+ is required to build the compiler (https://go.dev/dl/)" >&2; exit 1; }
version="$(git describe --tags --always 2>/dev/null || echo dev)"
mkdir -p "$prefix/bin"
go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$prefix/bin/sable" ./cmd/sable
echo "installed $prefix/bin/sable ($version)"
case ":$PATH:" in *":$prefix/bin:"*) ;; *) echo "add $prefix/bin to your PATH" ;; esac
