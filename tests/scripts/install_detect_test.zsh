#!/bin/zsh
set -euo pipefail
root=${0:A:h}/../..
CONTEXTPORT_INSTALL_LIB=1 source "$root/install.sh"

expect() {
  local got
  got=$(target_for "$1" "$2")
  if [[ "$got" != "$3" ]]; then
    print -u2 "target_for $1 $2: got $got, want $3"
    exit 1
  fi
}

expect Linux x86_64 linux-amd64
expect linux aarch64 linux-arm64
expect Darwin arm64 darwin-arm64
expect Darwin x86_64 darwin-amd64

if target_for Windows x86_64 >/dev/null 2>&1; then
  print -u2 "Windows should be rejected"
  exit 1
fi
if target_for Linux ppc64le >/dev/null 2>&1; then
  print -u2 "ppc64le should be rejected"
  exit 1
fi
