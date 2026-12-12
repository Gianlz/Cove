#!/bin/sh
# Build the React app, then the single cove binary.
# Binaries are written to ./release/.
#   ./build.sh            host platform  -> release/cove
#   ./build.sh linux      linux amd64+arm64
#   ./build.sh windows    windows amd64
#   ./build.sh macos      macOS arm64+amd64
#   ./build.sh all        every target above
set -e
cd "$(dirname "$0")"

if command -v go >/dev/null 2>&1; then
  :
elif [ -x "$HOME/.local/go/bin/go" ]; then
  export PATH="$HOME/.local/go/bin:$PATH"
else
  echo "error: go not found (install Go or add it to PATH)" >&2
  exit 1
fi

target="${1:-host}"
case "$target" in
  host | linux | windows | macos | all) ;;
  *)
    echo "usage: $0 [host|linux|windows|macos|all]" >&2
    exit 1
    ;;
esac

( cd web && npm install && npm run build )
mkdir -p release

# The binary updates itself to newer GitHub releases, but only if it knows its
# own version: an exact tag like v0.2.1 (tag first, then build). Anything else
# (untagged, dirty) is a dev build that never self-updates.
VERSION="${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}"
LDFLAGS="-X cove/internal/update.Version=$VERSION"
echo "version: $VERSION"

BUILT=""
# build <goos> <goarch> <output>; CGO is off so cross-compiles need no C toolchain
build() {
  CGO_ENABLED=0 GOOS="$1" GOARCH="$2" go build -ldflags "$LDFLAGS" -o "release/$3" .
  BUILT="$BUILT $3"
  echo "built ./release/$3"
}

if [ "$target" = host ]; then
  go build -ldflags "$LDFLAGS" -o release/cove .
  echo "built ./release/cove — run it, then open the URL it prints (includes your UI key)"
fi
if [ "$target" = linux ] || [ "$target" = all ]; then
  build linux amd64 cove-linux-amd64
  build linux arm64 cove-linux-arm64
fi
if [ "$target" = windows ] || [ "$target" = all ]; then
  build windows amd64 cove.exe
fi
if [ "$target" = macos ] || [ "$target" = all ]; then
  build darwin arm64 cove-darwin-arm64
  build darwin amd64 cove-darwin-amd64
fi

# SHA256SUMS for exactly the binaries built in this run: the updater verifies
# downloads against it, so it must be uploaded with the release.
if [ -n "$BUILT" ]; then
  (
    cd release
    if command -v sha256sum >/dev/null 2>&1; then sha256sum $BUILT; else shasum -a 256 $BUILT; fi > SHA256SUMS
  )
  echo "wrote ./release/SHA256SUMS"
fi
