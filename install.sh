#!/bin/sh
# Download the latest ContextPort release binary for this machine.
set -eu

repo="${CONTEXTPORT_REPO:-zloeber/contextport}"

target_for() {
  os=$1
  arch=$2
  case "$os" in
    Linux|linux) goos=linux ;;
    Darwin|darwin) goos=darwin ;;
    *)
      echo "unsupported OS: $os" >&2
      return 1
      ;;
  esac
  case "$arch" in
    x86_64|amd64) goarch=amd64 ;;
    aarch64|arm64) goarch=arm64 ;;
    *)
      echo "unsupported architecture: $arch" >&2
      return 1
      ;;
  esac
  printf '%s-%s\n' "$goos" "$goarch"
}

file_sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
    return
  fi
  if command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
    return
  fi
  echo "sha256sum or shasum is required" >&2
  return 1
}

if [ "${CONTEXTPORT_INSTALL_LIB:-}" = 1 ]; then
  return 0 2>/dev/null || exit 0
fi

command -v curl >/dev/null 2>&1 || {
  echo "curl is required" >&2
  exit 1
}

target=$(target_for "$(uname -s)" "$(uname -m)")
asset="contextport-${target}"
base="https://github.com/${repo}/releases/latest/download"
workdir=$(mktemp -d)
trap 'rm -rf "$workdir"' EXIT

curl -fsSL -A contextport-install -o "${workdir}/${asset}" "${base}/${asset}"
curl -fsSL -A contextport-install -o "${workdir}/SHA256SUMS" "${base}/SHA256SUMS"

expected=$(awk -v name="$asset" '$2 == name { print $1; exit }' "${workdir}/SHA256SUMS")
actual=$(file_sha256 "${workdir}/${asset}")
if [ -z "$expected" ] || [ "$expected" != "$actual" ]; then
  echo "checksum mismatch for ${asset}" >&2
  exit 1
fi

if [ -n "${CONTEXTPORT_INSTALL_DIR:-}" ]; then
  dest=$CONTEXTPORT_INSTALL_DIR
elif [ -w /usr/local/bin ] || [ -w /usr/local ]; then
  dest=/usr/local/bin
else
  dest=${HOME}/.local/bin
fi
mkdir -p "$dest"
install -m 755 "${workdir}/${asset}" "${dest}/contextport"

echo "installed ${dest}/contextport"
case ":$PATH:" in
  *":${dest}:"*) ;;
  *) echo "add ${dest} to PATH" ;;
esac
