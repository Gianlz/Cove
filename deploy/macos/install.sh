#!/bin/sh
# Build Cove and install it as a Mac app, with self-updates on.
#
#   ./deploy/macos/install.sh
#
# Installs /Applications/Cove.app (starts and stops Cove) and ~/.local/bin/cove
# (Cove itself). The build is stamped with the newest release tag, so it
# replaces itself as soon as a newer release is published. Set VERSION to
# stamp something else; anything but vX.Y.Z turns self-updates off.
set -e
cd "$(dirname "$0")/../.."

ID=com.github.gianlz.cove
APP=/Applications/Cove.app
BIN="$HOME/.local/bin/cove"
PLIST="$APP/Contents/Info.plist"

if pgrep -f "^$BIN" >/dev/null; then
  echo "error: Cove is running. Quit it first." >&2
  exit 1
fi
if [ -e "$APP" ] && [ "$(plutil -extract CFBundleIdentifier raw "$PLIST" 2>/dev/null)" != "$ID" ]; then
  echo "error: $APP is a different app, leaving it alone" >&2
  exit 1
fi

# the plain host build: it leaves the files of a published release alone
VERSION="${VERSION:-$(git describe --tags --abbrev=0)}" CGO_ENABLED=0 ./build.sh

mkdir -p "$(dirname "$BIN")"
cp release/cove "$BIN.new"
mv "$BIN.new" "$BIN"

TMP="$(mktemp -d)/Cove.app"
osacompile -s -o "$TMP" deploy/macos/Cove.applescript
cp deploy/macos/cove.icns "$TMP/Contents/Resources/applet.icns"
P="$TMP/Contents/Info.plist"
plutil -remove CFBundleIconName "$P" 2>/dev/null || true # it would win over our icon
plutil -replace CFBundleIdentifier -string "$ID" "$P"
plutil -replace CFBundleName -string Cove "$P"
codesign --force --sign - "$TMP"
ditto "$TMP" "$APP"
touch "$APP" # so Finder notices the icon

echo "installed $APP and $BIN ($("$BIN" --version))"
