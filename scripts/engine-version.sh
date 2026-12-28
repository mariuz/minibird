#!/usr/bin/env bash
# Prints the version of a downloadable Firebird engine (by major version)
# from engines.go, e.g. scripts/engine-version.sh 4 -> 4.0.6.3221.
set -euo pipefail
cd "$(dirname "$0")/.."
v=$(sed -n "s/^[[:space:]]*$1: {Version: \"\([0-9][0-9.]*\)\".*/\1/p" engines.go)
[ -n "$v" ] || { echo "no Firebird $1 in engines.go" >&2; exit 1; }
echo "$v"
