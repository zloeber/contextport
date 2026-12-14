#!/bin/sh
set -eu
root=$(CDPATH= cd -- "$(dirname "$0")/../.." && pwd)
CONTEXTPORT_INSTALL_LIB=1
. "$root/install.sh"

expect() {
  got=$(target_for "$1" "$2")
  if [ "$got" != "$3" ]; then
    echo "target_for $1 $2: got $got, want $3" >&2
    exit 1
  fi
}

expect Linux x86_64 linux-amd64
expect linux aarch64 linux-arm64
expect Darwin arm64 darwin-arm64
expect Darwin x86_64 darwin-amd64

if target_for Windows x86_64 >/dev/null 2>&1; then
  echo "Windows should be rejected" >&2
  exit 1
fi
if target_for Linux ppc64le >/dev/null 2>&1; then
  echo "ppc64le should be rejected" >&2
  exit 1
fi
