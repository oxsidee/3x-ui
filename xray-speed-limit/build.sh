#!/usr/bin/env bash
set -euo pipefail

XRAY_TAG=v26.11.9
XRAY_COMMIT=676eaf66f8f05d4d558ee7a74b4736623d3feeb9

if [[ $# -ne 1 ]]; then
    echo "usage: $0 <output-binary>" >&2
    exit 2
fi

here=$(cd "$(dirname "$0")" && pwd)
output=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

git clone --quiet --depth 1 --branch "$XRAY_TAG" https://github.com/XTLS/Xray-core "$work/src"
cd "$work/src"
actual=$(git rev-parse HEAD)
if [[ "$actual" != "$XRAY_COMMIT" ]]; then
    echo "unexpected commit for $XRAY_TAG: $actual" >&2
    exit 1
fi
git apply "$here/speed-limit.patch"

GOOS='' GOARCH='' CC='' go test ./app/dispatcher/ -count=1
GOOS='' GOARCH='' CC='' go test ./transport/internet/splithttp/ -run UplinkCanBePaced -count=1

CGO_ENABLED=0 go build -o "$output" -trimpath -buildvcs=false -gcflags="all=-l=4" \
    -ldflags="-X github.com/xtls/xray-core/core.build=${XRAY_COMMIT:0:7}-speed -s -w -buildid=" ./main
