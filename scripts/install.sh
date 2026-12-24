#!/bin/bash
# GENERATED FILE — do not edit manually.
# Produced by webtyp.com/selfupdate (InstallScriptSh) and kept in sync by a test.
set -euo pipefail

OS=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$(uname -m)" in
  x86_64) ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  *) echo "Unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac
case "$OS-$ARCH" in
  linux-amd64) COSIGN_SHA=318a99ade4156a0c4113aa983b46c0a0830fa7896a096c63121ee47b610a94c6 ;;
  linux-arm64) COSIGN_SHA=bbb2ebc765f483cf9fac42da8763dddc2b55b350ee12ea0c44a520a6d6d52334 ;;
  darwin-amd64) COSIGN_SHA=a91eebd5824c1d40a2f3fb730a65f470ec0acf99e5c63dc7b79c322eeb9b5549 ;;
  darwin-arm64) COSIGN_SHA=0ce6045c42e9f21427b3a8b70d54b130ca35cdd88a38358cc303fc6fec7366ba ;;
  *) echo "Unsupported platform: $OS-$ARCH" >&2; exit 1 ;;
esac

sha256() { if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | cut -d' ' -f1; else shasum -a 256 "$1" | cut -d' ' -f1; fi; }

LATEST=$(curl -fsSLI -o /dev/null -w '%{url_effective}' https://github.com/webtyp/selfupdate/releases/latest)
TAG=${LATEST##*/}
BASE="https://github.com/webtyp/selfupdate/releases/download/$TAG"
BIN="selfupdate-$OS-$ARCH"
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

echo "Downloading $BIN $TAG..."
curl -fsSL -o "$WORK/$BIN" "$BASE/$BIN"
curl -fsSL -o "$WORK/checksums.txt" "$BASE/checksums.txt"
curl -fsSL -o "$WORK/checksums.txt.sigstore.json" "$BASE/checksums.txt.sigstore.json"
curl -fsSL -o "$WORK/cosign" "https://github.com/sigstore/cosign/releases/download/v3.1.6/cosign-$OS-$ARCH"
[ "$(sha256 "$WORK/cosign")" = "$COSIGN_SHA" ] || { echo "cosign does not match its pinned sha256" >&2; exit 1; }
chmod +x "$WORK/cosign"

"$WORK/cosign" verify-blob --bundle "$WORK/checksums.txt.sigstore.json" --certificate-identity "https://github.com/webtyp/selfupdate/.github/workflows/release.yml@refs/tags/$TAG" --certificate-oidc-issuer https://token.actions.githubusercontent.com "$WORK/checksums.txt"
WANT=$(awk -v f="$BIN" '$2 == f {print $1}' "$WORK/checksums.txt")
[ -n "$WANT" ] && [ "$(sha256 "$WORK/$BIN")" = "$WANT" ] || { echo "$BIN does not match the signed checksums" >&2; exit 1; }

chmod +x "$WORK/$BIN"
install -o root -g root -m 0755 "$WORK/$BIN" "/usr/local/bin/selfupdate"
"/usr/local/bin/selfupdate" "$@"
